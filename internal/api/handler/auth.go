package handler

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"nfc-time-tracking-server/internal/api/middleware"
	"nfc-time-tracking-server/internal/audit"
	"nfc-time-tracking-server/internal/api/response"
	"nfc-time-tracking-server/internal/model"
	"nfc-time-tracking-server/internal/store"
	authsvc "nfc-time-tracking-server/internal/service/auth"
)

type AuthHandler struct {
	Users  store.UserStore
	Auth   *authsvc.Service
	// GroupAccounts/Groups: Anmeldung der Gruppenaccounts (Anwesenheitsliste); nil = keine.
	GroupAccounts store.AttendanceStore
	Groups        store.GroupStore
	// PasswordLogin: auth.oidc.password_login ("" bzw. "all" = alle dürfen mit Passwort anmelden).
	PasswordLogin string
	// Guard sperrt einen Benutzernamen nach zu vielen Fehlversuchen; nil = keine Sperre.
	Guard *authsvc.LoginGuard
	// Audit protokolliert Anmeldungen und Fehlversuche; nil = nicht protokollieren.
	Audit *audit.Logger
}

// auditLogin schreibt ein Anmelde-Ereignis (mit Client-IP, wie sie die Proxy-Prüfung ermittelt hat).
func (h *AuthHandler) auditLogin(r *http.Request, result, username string, userID int, role, method string) {
	if h.Audit == nil {
		return
	}
	e := audit.Entry{
		ActorRole:  role,
		Action:     audit.ActionCreate,
		EntityType: audit.EntityLogin,
		Summary: audit.JSONSummary(map[string]any{
			"result": result, "username": username, "ip": r.RemoteAddr, "method": method,
		}),
	}
	if e.ActorRole == "" {
		e.ActorRole = "anonymous"
	}
	if userID != 0 {
		uid := userID
		e.ActorUserID = &uid
		e.TargetUserID = &uid
		e.EntityID = strconv.Itoa(userID)
	}
	h.Audit.Log(r.Context(), e)
}

// loginFailed zählt einen Fehlversuch und protokolliert ihn.
func (h *AuthHandler) loginFailed(r *http.Request, username string, userID int, role string) {
	h.auditLogin(r, audit.LoginFailed, username, userID, role, authsvc.LoginMethodPassword)
	if h.Guard.Fail(username, r.RemoteAddr) {
		log.Printf("auth: Benutzername %q von %s nach %d Fehlversuchen für %s gesperrt",
			username, r.RemoteAddr, authsvc.LockoutMaxFailures, authsvc.LockoutDuration)
		h.auditLogin(r, audit.LoginLocked, username, userID, role, authsvc.LoginMethodPassword)
	}
}

// rejectIfLocked antwortet mit 429, solange Benutzername + Client-IP gesperrt sind. Andernfalls
// wartet es die kontoweite Verzögerung ab (viele Fehlversuche von verschiedenen IPs).
func (h *AuthHandler) rejectIfLocked(w http.ResponseWriter, r *http.Request, username string) bool {
	if d := h.Guard.Delay(username); d > 0 {
		select {
		case <-time.After(d):
		case <-r.Context().Done():
			return true
		}
	}
	locked, d := h.Guard.Locked(username, r.RemoteAddr)
	if !locked {
		return false
	}
	w.Header().Set("Retry-After", strconv.Itoa(int(d.Seconds())+1))
	minutes := int(d.Minutes()) + 1
	response.Error(w, http.StatusTooManyRequests, fmt.Sprintf("Zu viele Fehlversuche. Bitte in %d Minuten erneut versuchen.", minutes))
	return true
}

type loginBody struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type userPublic struct {
	ID                 int         `json:"id"`
	Username           string      `json:"username"`
	DisplayName        string      `json:"display_name"`
	Role               model.Role  `json:"role"`
	MustChangePassword bool        `json:"must_change_password"`
	// GroupID nur bei Gruppenaccounts: die Gruppe, deren Anwesenheitsliste das Konto sieht.
	GroupID *int `json:"group_id,omitempty"`
}

type loginResponse struct {
	Token   string     `json:"token"`
	User    userPublic `json:"user"`
	Expires int        `json:"expires_in_seconds"`
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.Error(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body loginBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid json")
		return
	}
	if h.rejectIfLocked(w, r, body.Username) {
		return
	}
	u, err := h.Users.GetByUsername(r.Context(), body.Username)
	if err != nil && h.GroupAccounts != nil {
		if ga, gerr := h.GroupAccounts.GetGroupAccountByUsername(r.Context(), body.Username); gerr == nil {
			h.loginGroupAccount(w, r, ga, body.Password)
			return
		}
	}
	if err != nil {
		// Unbekannter Name: trotzdem einen Passwortvergleich rechnen, damit die Antwortzeit nichts verrät.
		h.Auth.SpendPasswordCheck(body.Password)
		h.loginFailed(r, body.Username, 0, "")
		response.Error(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if !h.Auth.CheckPassword(body.Password, u.PasswordHash) || !u.Active {
		h.loginFailed(r, body.Username, u.ID, string(u.Role))
		response.Error(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if !PasswordLoginAllowed(h.PasswordLogin, u.Role) {
		response.Error(w, http.StatusForbidden, "password login disabled")
		return
	}
	h.Guard.Success(body.Username, r.RemoteAddr)
	h.auditLogin(r, audit.LoginOK, u.Username, u.ID, string(u.Role), authsvc.LoginMethodPassword)
	token, err := h.Auth.IssueUserToken(authsvc.TokenParams{
		UserID: u.ID, Username: u.Username, Role: string(u.Role),
		SessionVersion: u.SessionVersion, LoginMethod: authsvc.LoginMethodPassword,
	})
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "token error")
		return
	}
	response.JSON(w, http.StatusOK, loginResponse{
		Token:   token,
		User:    toUserPublic(u),
		Expires: h.Auth.ExpirySeconds(),
	})
}

func toUserPublic(u *model.User) userPublic {
	return userPublic{
		ID:                 u.ID,
		Username:           u.Username,
		DisplayName:        u.DisplayName,
		Role:               u.Role,
		MustChangePassword: u.MustChangePassword,
	}
}

// loginGroupAccount meldet ein Gruppengerät an. Gruppenaccounts haben kein SSO, daher gilt
// auth.oidc.password_login für sie nicht.
func (h *AuthHandler) loginGroupAccount(w http.ResponseWriter, r *http.Request, ga *model.GroupAccount, password string) {
	if !h.Auth.CheckPassword(password, ga.PasswordHash) || !ga.Active {
		h.loginFailed(r, ga.Username, 0, model.RoleGroupAccount)
		response.Error(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	h.Guard.Success(ga.Username, r.RemoteAddr)
	pub, err := h.groupAccountPublic(r, ga)
	if err != nil {
		response.Error(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	token, err := h.Auth.IssueGroupToken(ga.ID, ga.Username, ga.SessionVersion)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "token error")
		return
	}
	response.JSON(w, http.StatusOK, loginResponse{
		Token:   token,
		User:    pub,
		Expires: int(authsvc.GroupTokenExpiry.Seconds()),
	})
}

func (h *AuthHandler) groupAccountPublic(r *http.Request, ga *model.GroupAccount) (userPublic, error) {
	g, err := h.Groups.GetByID(r.Context(), ga.GroupID)
	if err != nil {
		return userPublic{}, err
	}
	gid := ga.GroupID
	return userPublic{
		ID:          ga.ID,
		Username:    ga.Username,
		DisplayName: "Gruppe " + g.Name,
		Role:        model.Role(model.RoleGroupAccount),
		GroupID:     &gid,
	}, nil
}

// Me liefert den angemeldeten Benutzer (z. B. nach SSO-Login, wenn nur das Token bekannt ist).
func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	if gaID := middleware.GroupAccountID(r); gaID != 0 && h.GroupAccounts != nil {
		ga, err := h.GroupAccounts.GetGroupAccount(r.Context(), gaID)
		if err != nil {
			response.Error(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		pub, err := h.groupAccountPublic(r, ga)
		if err != nil {
			response.Error(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		response.JSON(w, http.StatusOK, pub)
		return
	}
	uid := middleware.UserID(r)
	u, err := h.Users.GetByID(r.Context(), uid)
	if uid == 0 || err != nil || !u.Active {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	response.JSON(w, http.StatusOK, toUserPublic(u))
}

type changePasswordBody struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func (h *AuthHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.Error(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if middleware.GroupAccountID(r) != 0 {
		response.Error(w, http.StatusForbidden, "forbidden")
		return
	}
	var body changePasswordBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid json")
		return
	}
	if len(body.NewPassword) < 8 {
		response.Error(w, http.StatusBadRequest, "new password too short")
		return
	}
	uid := middleware.UserID(r)
	if uid == 0 {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	u, err := h.Users.GetByID(r.Context(), uid)
	if err != nil {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if h.rejectIfLocked(w, r, u.Username) {
		return
	}
	if !h.Auth.CheckPassword(body.CurrentPassword, u.PasswordHash) {
		h.loginFailed(r, u.Username, u.ID, string(u.Role))
		response.Error(w, http.StatusUnauthorized, "invalid current password")
		return
	}
	hash, err := h.Auth.HashPassword(body.NewPassword)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "hash error")
		return
	}
	if err := h.Users.SetPassword(r.Context(), uid, hash, false); err != nil {
		response.Error(w, http.StatusInternalServerError, "update failed")
		return
	}
	h.Guard.Success(u.Username, r.RemoteAddr)
	if h.Audit != nil {
		h.Audit.Log(r.Context(), audit.Entry{
			ActorUserID: &uid, ActorRole: string(u.Role), Action: audit.ActionUpdate,
			EntityType: audit.EntityUser, EntityID: strconv.Itoa(uid), TargetUserID: &uid,
			Summary: `{"password_changed":true}`,
		})
	}
	// Der Passwortwechsel erhöht den Sitzungsstand und meldet damit alle anderen Geräte ab.
	// Dieses Gerät bekommt ein neues Token.
	fresh, err := h.Users.GetByID(r.Context(), uid)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "token error")
		return
	}
	method := authsvc.LoginMethodPassword
	if c := middleware.TokenClaims(r); c != nil && c.LoginMethod != "" {
		method = c.LoginMethod
	}
	token, err := h.Auth.IssueUserToken(authsvc.TokenParams{
		UserID: fresh.ID, Username: fresh.Username, Role: string(fresh.Role),
		SessionVersion: fresh.SessionVersion, LoginMethod: method,
	})
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "token error")
		return
	}
	response.JSON(w, http.StatusOK, map[string]interface{}{
		"status":             "ok",
		"token":              token,
		"expires_in_seconds": h.Auth.ExpirySeconds(),
	})
}

func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.Error(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if gaID := middleware.GroupAccountID(r); gaID != 0 && h.GroupAccounts != nil {
		ga, err := h.GroupAccounts.GetGroupAccount(r.Context(), gaID)
		if err != nil || !ga.Active {
			response.Error(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		token, err := h.Auth.IssueGroupToken(ga.ID, ga.Username, ga.SessionVersion)
		if err != nil {
			response.Error(w, http.StatusInternalServerError, "token error")
			return
		}
		response.JSON(w, http.StatusOK, map[string]interface{}{
			"token":              token,
			"expires_in_seconds": int(authsvc.GroupTokenExpiry.Seconds()),
		})
		return
	}
	uid := middleware.UserID(r)
	if uid == 0 {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	u, err := h.Users.GetByID(r.Context(), uid)
	if err != nil || !u.Active {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	// Erneuern verlängert die Anmeldung nicht endlos: nach MaxUserSessionAge ist neu anmelden nötig.
	c := middleware.TokenClaims(r)
	if c == nil {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	loginAt := c.LoginTime()
	if loginAt.IsZero() || time.Since(loginAt) > authsvc.MaxUserSessionAge {
		response.Error(w, http.StatusUnauthorized, "session expired")
		return
	}
	token, err := h.Auth.IssueUserToken(authsvc.TokenParams{
		UserID: u.ID, Username: u.Username, Role: string(u.Role),
		SessionVersion: u.SessionVersion, LoginMethod: c.LoginMethod, LoginAt: loginAt,
	})
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "token error")
		return
	}
	response.JSON(w, http.StatusOK, map[string]interface{}{
		"token":                 token,
		"expires_in_seconds":    h.Auth.ExpirySeconds(),
	})
}
