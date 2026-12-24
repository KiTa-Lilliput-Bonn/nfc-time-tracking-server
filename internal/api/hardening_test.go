package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nfc-time-tracking-server/internal/api/handler"
	apimw "nfc-time-tracking-server/internal/api/middleware"
	"nfc-time-tracking-server/internal/audit"
	"nfc-time-tracking-server/internal/model"
	authsvc "nfc-time-tracking-server/internal/service/auth"
	"nfc-time-tracking-server/internal/store/sqlite"
)

type hardeningEnv struct {
	h      http.Handler
	users  *sqlite.UserStore
	auth   *authsvc.Service
	audits *sqlite.AuditStore
}

func newHardeningEnv(t *testing.T, trusted ...string) *hardeningEnv {
	t.Helper()
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	users := sqlite.NewUserStore(db)
	auth := authsvc.New("hardening-test-secret", 1)
	auth.SetUserLookup(handler.UserStateLookup(users))
	pt, err := apimw.NewProxyTrust(trusted)
	if err != nil {
		t.Fatal(err)
	}
	audits := sqlite.NewAuditStore(db)
	h := NewRouter(Deps{
		UserStore: users, GroupStore: sqlite.NewGroupStore(db), Auth: auth, ProxyTrust: pt,
		Audit: &audit.Logger{Store: audits}, AuditStore: audits,
	})
	return &hardeningEnv{h: WithSecurityHeaders(h, pt), users: users, auth: auth, audits: audits}
}

func (e *hardeningEnv) addUser(t *testing.T, username, password string, role model.Role, mustChange bool) *model.User {
	t.Helper()
	hash, err := e.auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	u := &model.User{Username: username, PasswordHash: hash, DisplayName: username, Role: role, Active: true, MustChangePassword: mustChange}
	if err := e.users.Create(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	return u
}

func (e *hardeningEnv) do(method, path, body, token, remote string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if remote == "" {
		remote = "192.0.2.50:4000"
	}
	req.RemoteAddr = remote
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, req)
	return rr
}

func (e *hardeningEnv) login(t *testing.T, username, password string) string {
	t.Helper()
	rr := e.do(http.MethodPost, "/api/v1/auth/login", fmt.Sprintf(`{"username":%q,"password":%q}`, username, password), "", "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("login %s: %d %s", username, rr.Code, rr.Body.String())
	}
	var out struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	return out.Token
}

// Ohne eingetragenen Proxy darf ein mitgeschicktes X-Forwarded-For die Login-Bremse nicht aushebeln.
func TestLoginRateLimit_IgnoresSpoofedForwardedFor(t *testing.T) {
	e := newHardeningEnv(t)
	got429 := false
	for i := 0; i < loginRateLimitPerMinute+5; i++ {
		body := fmt.Sprintf(`{"username":"x%d","password":"y"}`, i)
		rr := e.do(http.MethodPost, "/api/v1/auth/login", body, "", "192.0.2.10:5555",
			map[string]string{"X-Forwarded-For": fmt.Sprintf("10.0.0.%d", i+1)})
		if rr.Code == http.StatusTooManyRequests {
			got429 = true
		}
	}
	if !got429 {
		t.Fatal("spoofed X-Forwarded-For bypassed the login rate limit")
	}
}

// Hinter einem eingetragenen Proxy zählt die echte Client-IP aus X-Forwarded-For (rechts).
func TestLoginRateLimit_TrustedProxyUsesClientIP(t *testing.T) {
	e := newHardeningEnv(t, "172.30.80.1")
	for i := 0; i < loginRateLimitPerMinute+5; i++ {
		body := fmt.Sprintf(`{"username":"x%d","password":"y"}`, i)
		// Jede Anfrage kommt von einem anderen Client; der Client fälscht links einen Eintrag dazu.
		rr := e.do(http.MethodPost, "/api/v1/auth/login", body, "", "172.30.80.1:40000",
			map[string]string{"X-Forwarded-For": fmt.Sprintf("1.1.1.1, 198.51.100.%d", i+1)})
		if rr.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d: different clients behind the proxy were limited together", i+1)
		}
	}
	// Derselbe Client hinter dem Proxy wird gebremst, egal was er links einträgt.
	got429 := false
	for i := 0; i < loginRateLimitPerMinute+5; i++ {
		body := fmt.Sprintf(`{"username":"z%d","password":"y"}`, i)
		rr := e.do(http.MethodPost, "/api/v1/auth/login", body, "", "172.30.80.1:40000",
			map[string]string{"X-Forwarded-For": fmt.Sprintf("10.9.9.%d, 203.0.113.7", i+1)})
		if rr.Code == http.StatusTooManyRequests {
			got429 = true
		}
	}
	if !got429 {
		t.Fatal("same client behind trusted proxy was not limited")
	}
}

func TestProxyTrust_ClientIP(t *testing.T) {
	pt, err := apimw.NewProxyTrust([]string{"172.30.80.0/24", "::1"})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		remote, xff, want string
	}{
		{"203.0.113.5:1", "1.2.3.4", "203.0.113.5"},
		{"172.30.80.1:1", "1.2.3.4", "1.2.3.4"},
		{"172.30.80.1:1", "6.6.6.6, 1.2.3.4", "1.2.3.4"},
		{"172.30.80.1:1", "1.2.3.4, 172.30.80.9", "1.2.3.4"},
		{"172.30.80.1:1", "", "172.30.80.1"},
		{"[::1]:1", "2001:db8::1", "2001:db8::1"},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = c.remote
		if c.xff != "" {
			req.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := pt.ClientIP(req); got != c.want {
			t.Errorf("remote=%s xff=%q: got %s want %s", c.remote, c.xff, got, c.want)
		}
	}
	if _, err := apimw.NewProxyTrust([]string{"not-an-ip"}); err == nil {
		t.Error("invalid entry accepted")
	}
}

func TestLoginLockout_PerUsernameAndIP(t *testing.T) {
	e := newHardeningEnv(t)
	e.addUser(t, "anna", "richtig-geheim", model.RoleUser, false)
	const attacker = "198.51.100.66:1"
	for i := 0; i < authsvc.LockoutMaxFailures; i++ {
		rr := e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"anna","password":"falsch"}`, "", attacker, nil)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: want 401, got %d", i+1, rr.Code)
		}
	}
	rr := e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"Anna","password":"richtig-geheim"}`, "", attacker, nil)
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("same IP after lockout: want 429, got %d %s", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("Retry-After") == "" {
		t.Error("missing Retry-After")
	}
	// Die echte Person an ihrem eigenen Gerät ist nicht ausgesperrt.
	rr = e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"anna","password":"richtig-geheim"}`, "", "192.0.2.80:1", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("other IP: want 200, got %d %s", rr.Code, rr.Body.String())
	}
}

func TestPasswordChange_RevokesOtherSessions(t *testing.T) {
	e := newHardeningEnv(t)
	e.addUser(t, "ben", "altes-passwort", model.RoleUser, false)
	phone := e.login(t, "ben", "altes-passwort")
	laptop := e.login(t, "ben", "altes-passwort")

	rr := e.do(http.MethodPost, "/api/v1/auth/change-password",
		`{"current_password":"altes-passwort","new_password":"neues-passwort"}`, laptop, "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("change-password: %d %s", rr.Code, rr.Body.String())
	}
	var out struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	if out.Token == "" {
		t.Fatal("change-password returned no new token")
	}
	if rr := e.do(http.MethodGet, "/api/v1/auth/me", "", phone, "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("old token on other device: want 401, got %d", rr.Code)
	}
	if rr := e.do(http.MethodGet, "/api/v1/auth/me", "", laptop, "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("old token on this device: want 401, got %d", rr.Code)
	}
	if rr := e.do(http.MethodGet, "/api/v1/auth/me", "", out.Token, "", nil); rr.Code != http.StatusOK {
		t.Fatalf("new token: want 200, got %d", rr.Code)
	}
}

func TestMustChangePassword_EnforcedByServer(t *testing.T) {
	e := newHardeningEnv(t)
	e.addUser(t, "carla", "start-passwort", model.RoleUser, true)
	tok := e.login(t, "carla", "start-passwort")
	if rr := e.do(http.MethodGet, "/api/v1/me/profile", "", tok, "", nil); rr.Code != http.StatusForbidden {
		t.Fatalf("before change: want 403, got %d", rr.Code)
	}
	if rr := e.do(http.MethodGet, "/api/v1/auth/me", "", tok, "", nil); rr.Code != http.StatusOK {
		t.Fatalf("/auth/me must stay reachable: got %d", rr.Code)
	}
	rr := e.do(http.MethodPost, "/api/v1/auth/change-password",
		`{"current_password":"start-passwort","new_password":"eigenes-passwort"}`, tok, "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("change-password: %d %s", rr.Code, rr.Body.String())
	}
	var out struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	if rr := e.do(http.MethodGet, "/api/v1/me/profile", "", out.Token, "", nil); rr.Code == http.StatusForbidden {
		t.Fatalf("after change: still forbidden")
	}
}

func TestLeitungCannotResetOtherLeitung(t *testing.T) {
	e := newHardeningEnv(t)
	e.addUser(t, "lea", "leitung-passwort", model.RoleLeitung, false)
	other := e.addUser(t, "lars", "leitung-passwort2", model.RoleLeitung, false)
	staff := e.addUser(t, "sam", "staff-passwort", model.RoleUser, false)
	tok := e.login(t, "lea", "leitung-passwort")

	if rr := e.do(http.MethodPost, fmt.Sprintf("/api/v1/employees/%d/reset-password", other.ID), "", tok, "", nil); rr.Code != http.StatusForbidden {
		t.Fatalf("reset other Leitung: want 403, got %d", rr.Code)
	}
	if rr := e.do(http.MethodDelete, fmt.Sprintf("/api/v1/employees/%d/sso", other.ID), "", tok, "", nil); rr.Code != http.StatusForbidden {
		t.Fatalf("unlink SSO of other Leitung: want 403, got %d", rr.Code)
	}
	if rr := e.do(http.MethodPost, fmt.Sprintf("/api/v1/employees/%d/reset-password", staff.ID), "", tok, "", nil); rr.Code != http.StatusOK {
		t.Fatalf("reset staff: want 200, got %d %s", rr.Code, rr.Body.String())
	}
}

func TestResetPassword_RevokesSessions(t *testing.T) {
	e := newHardeningEnv(t)
	e.addUser(t, "lea", "leitung-passwort", model.RoleLeitung, false)
	staff := e.addUser(t, "sam", "staff-passwort", model.RoleUser, false)
	staffTok := e.login(t, "sam", "staff-passwort")
	lead := e.login(t, "lea", "leitung-passwort")
	if rr := e.do(http.MethodPost, fmt.Sprintf("/api/v1/employees/%d/reset-password", staff.ID), "", lead, "", nil); rr.Code != http.StatusOK {
		t.Fatalf("reset: %d", rr.Code)
	}
	if rr := e.do(http.MethodGet, "/api/v1/auth/me", "", staffTok, "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("staff token after reset: want 401, got %d", rr.Code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	e := newHardeningEnv(t, "172.30.80.1")
	rr := e.do(http.MethodGet, "/api/v1/health", "", "", "", nil)
	for _, h := range []string{"Content-Security-Policy", "X-Frame-Options", "X-Content-Type-Options", "Referrer-Policy"} {
		if rr.Header().Get(h) == "" {
			t.Errorf("missing %s", h)
		}
	}
	if !strings.Contains(rr.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Error("CSP without frame-ancestors")
	}
	if rr.Header().Get("Strict-Transport-Security") != "" {
		t.Error("HSTS on plain http")
	}
	// X-Forwarded-Proto nur vom eingetragenen Proxy.
	rr = e.do(http.MethodGet, "/api/v1/health", "", "", "203.0.113.9:1", map[string]string{"X-Forwarded-Proto": "https"})
	if rr.Header().Get("Strict-Transport-Security") != "" {
		t.Error("HSTS from untrusted X-Forwarded-Proto")
	}
	rr = e.do(http.MethodGet, "/api/v1/health", "", "", "172.30.80.1:1", map[string]string{"X-Forwarded-Proto": "https"})
	if rr.Header().Get("Strict-Transport-Security") == "" {
		t.Error("no HSTS behind trusted https proxy")
	}
}

func TestBodyLimit(t *testing.T) {
	e := newHardeningEnv(t)
	big := `{"username":"` + strings.Repeat("a", maxJSONBodyBytes+10) + `","password":"x"}`
	rr := e.do(http.MethodPost, "/api/v1/auth/login", big, "", "", nil)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("oversized body: want 400, got %d", rr.Code)
	}
}

func TestRefresh_LimitedToMaxSessionAge(t *testing.T) {
	e := newHardeningEnv(t)
	u := e.addUser(t, "dora", "dora-passwort", model.RoleUser, false)
	fresh, _ := e.auth.IssueUserToken(authsvc.TokenParams{UserID: u.ID, Username: u.Username, Role: string(u.Role), LoginMethod: authsvc.LoginMethodPassword})
	if rr := e.do(http.MethodPost, "/api/v1/auth/refresh", "", fresh, "", nil); rr.Code != http.StatusOK {
		t.Fatalf("fresh session refresh: want 200, got %d", rr.Code)
	}
	old, _ := e.auth.IssueUserToken(authsvc.TokenParams{
		UserID: u.ID, Username: u.Username, Role: string(u.Role), LoginMethod: authsvc.LoginMethodPassword,
		LoginAt: time.Now().Add(-authsvc.MaxUserSessionAge - time.Hour),
	})
	if rr := e.do(http.MethodPost, "/api/v1/auth/refresh", "", old, "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("old session refresh: want 401, got %d", rr.Code)
	}
}

func TestLoginEventsAreAudited(t *testing.T) {
	e := newHardeningEnv(t)
	e.addUser(t, "emil", "emil-passwort", model.RoleUser, false)
	e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"emil","password":"falsch"}`, "", "198.51.100.7:1", nil)
	e.login(t, "emil", "emil-passwort")
	events, err := e.audits.List(context.Background(), audit.ListFilter{EntityType: audit.EntityLogin, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	var failed, ok bool
	for _, ev := range events {
		if strings.Contains(ev.Summary, `"result":"failed"`) && strings.Contains(ev.Summary, "198.51.100.7") {
			failed = true
		}
		if strings.Contains(ev.Summary, `"result":"ok"`) {
			ok = true
		}
	}
	if !failed || !ok {
		t.Fatalf("login events not stored (failed=%v ok=%v): %+v", failed, ok, events)
	}
}
