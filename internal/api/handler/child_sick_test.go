package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	apimw "nfc-time-tracking-server/internal/api/middleware"

	"nfc-time-tracking-server/internal/model"
	"nfc-time-tracking-server/internal/service/childsick"
	"nfc-time-tracking-server/internal/service/daycalc"
	"nfc-time-tracking-server/internal/store/sqlite"
)

func TestChildSick_RequestApproveAndCount(t *testing.T) {
	f := newRequestsFixture(t)
	ctx := context.Background()
	cs := &ChildSickHandler{
		ChildSick: sqlite.NewChildSickStore(f.db), Users: f.h.Users, Absences: f.h.Absences,
		Settings: sqlite.NewSettingsStore(f.db),
	}

	// Mo 11.05.–Mi 13.05.2026, Di 12.05. halber Tag geht nur einzeln.
	rr := call(t, f.h.CreateMine, f.emp, 0, map[string]any{"kind": "child_sick", "date_from": "2026-05-11", "date_to": "2026-05-13", "reason": "Kita zu"})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rr.Code, rr.Body.String())
	}
	req := decodeRequest(t, rr)
	if req.VacationDays != 3 {
		t.Fatalf("days %v", req.VacationDays)
	}
	// Überschneidung mit offenem Kind-krank-Antrag wird auch für Urlaub abgelehnt.
	if rr := call(t, f.h.CreateMine, f.emp, 0, map[string]any{"kind": "vacation", "date_from": "2026-05-13", "date_to": "2026-05-13"}); rr.Code != http.StatusConflict {
		t.Fatalf("overlap: %d %s", rr.Code, rr.Body.String())
	}
	// Wochenende allein: kein Arbeitstag.
	if rr := call(t, f.h.CreateMine, f.emp, 0, map[string]any{"kind": "child_sick", "date_from": "2026-05-16", "date_to": "2026-05-17"}); rr.Code != http.StatusBadRequest {
		t.Fatalf("weekend: %d", rr.Code)
	}

	if rr := call(t, f.h.Approve, f.lead, req.ID, nil); rr.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", rr.Code, rr.Body.String())
	}
	abs, _ := f.h.Absences.ListByUserDateRange(ctx, f.emp.ID, "2026-05-11", "2026-05-13")
	if len(abs) != 3 || abs[0].AbsenceType != model.AbsenceChildSick {
		t.Fatalf("absences %+v", abs)
	}
	// Stundenkonto: wie krank voll gutgeschrieben.
	day, _ := time.ParseInLocation("2006-01-02", "2026-05-11", time.Local)
	if got := daycalc.AbsenceCreditHours(day, 8, nil, nil, &abs[0], nil); got != 8 {
		t.Fatalf("credit %v", got)
	}

	// Zähler: ohne Angaben kein Anspruch, 3 genommen.
	rr = callGet(t, cs.Mine, f.emp, "/?year=2026")
	var b childSickResponse
	_ = json.NewDecoder(rr.Body).Decode(&b)
	if b.Taken != 3 || b.Entitlement != 0 {
		t.Fatalf("balance %+v", b)
	}

	// Leitung trägt 2 Kinder ab 2026 ein → 30 Tage Anspruch, Rest 27.
	rr = callWithURL(t, cs.PutProfile, f.lead, f.emp.ID, http.MethodPut, "/", map[string]any{"year": 2026, "children": 2})
	if rr.Code != http.StatusOK {
		t.Fatalf("put profile: %d %s", rr.Code, rr.Body.String())
	}
	_ = json.NewDecoder(rr.Body).Decode(&b)
	if b.Entitlement != 30 || b.Remaining != 27 || len(b.Profiles) != 1 {
		t.Fatalf("balance %+v", b)
	}
	// 2027 (Dauerregel): 2 × 10.
	rr = callGet(t, cs.Mine, f.emp, "/?year=2027")
	_ = json.NewDecoder(rr.Body).Decode(&b)
	if b.Entitlement != 20 || b.Taken != 0 {
		t.Fatalf("2027 %+v", b)
	}

	// Regeln einstellbar.
	rr = callWithURL(t, cs.PutRules, f.lead, 0, http.MethodPut, "/", map[string]any{"rules": []model.ChildSickRule{
		{FromYear: 2026, DaysPerChild: 12, MaxDays: 30, DaysPerChildSingle: 24, MaxDaysSingle: 60},
	}})
	if rr.Code != http.StatusOK {
		t.Fatalf("put rules: %d %s", rr.Code, rr.Body.String())
	}
	if r := childsick.RuleForYear(childsick.ReadRules(ctx, cs.Settings), 2027); r.DaysPerChild != 12 {
		t.Fatalf("rules %+v", r)
	}
}

func TestChildSick_LeitungEntryOnlyOnWorkdays(t *testing.T) {
	err := validateWorkdayAbsenceDate(context.Background(), sqlite.NewHolidayStore(mustDB(t)), nil, nil, "2026-05-16", "Kinderkrankentag")
	if err == nil {
		t.Fatal("weekend must be refused")
	}
	want := "Am Samstag, 16.05.2026, kann kein Kinderkrankentag gebucht werden — das ist ein Wochenende."
	if err.Error() != want {
		t.Fatalf("message %q", err.Error())
	}
}

func callWithURL(t *testing.T, fn http.HandlerFunc, actor *model.User, id int, method, url string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, url, &buf)
	rctx := chi.NewRouteContext()
	if id != 0 {
		rctx.URLParams.Add("id", strconv.Itoa(id))
	}
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	ctx = context.WithValue(ctx, apimw.CtxUserID, actor.ID)
	ctx = context.WithValue(ctx, apimw.CtxRole, string(actor.Role))
	rr := httptest.NewRecorder()
	fn(rr, req.WithContext(ctx))
	return rr
}

func callGet(t *testing.T, fn http.HandlerFunc, actor *model.User, url string) *httptest.ResponseRecorder {
	t.Helper()
	return callWithURL(t, fn, actor, 0, http.MethodGet, url, nil)
}

func mustDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
