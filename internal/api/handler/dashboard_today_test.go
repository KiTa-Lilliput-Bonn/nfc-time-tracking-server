package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	apimw "nfc-time-tracking-server/internal/api/middleware"
	"nfc-time-tracking-server/internal/model"
	authsvc "nfc-time-tracking-server/internal/service/auth"
	"nfc-time-tracking-server/internal/store/sqlite"
)

func TestDashboardToday_PresentAbsentChildren(t *testing.T) {
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	auth := authsvc.New("test-secret-key-for-jwt-dashboard-today", 1)
	users := sqlite.NewUserStore(db)
	groups := sqlite.NewGroupStore(db)
	att := sqlite.NewAttendanceStore(db)
	wps := sqlite.NewWorkPeriodStore(db)
	abs := sqlite.NewAbsenceStore(db)

	g := &model.Group{Name: "Käfer"}
	if err := groups.Create(ctx, g); err != nil {
		t.Fatal(err)
	}
	lead := &model.User{Username: "lead", PasswordHash: "x", DisplayName: "Lead", Role: model.RoleLeitung, Active: true}
	anne := &model.User{Username: "anne", PasswordHash: "x", DisplayName: "Anne", Role: model.RoleUser, Active: true, GroupID: &g.ID}
	katja := &model.User{Username: "katja", PasswordHash: "x", DisplayName: "Katja", Role: model.RoleUser, Active: true, GroupID: &g.ID}
	for _, u := range []*model.User{lead, anne, katja} {
		if err := users.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().In(time.Local)
	today := now.Format("2006-01-02")
	if err := wps.ReplaceForUserDate(ctx, anne.ID, today, []model.WorkPeriod{{UserID: anne.ID, WorkDate: today, PunchIn: now.Add(-time.Hour), Source: "nfc"}}); err != nil {
		t.Fatal(err)
	}
	if err := abs.Create(ctx, &model.Absence{UserID: katja.ID, AbsenceDate: today, AbsenceType: model.AbsenceSick, CreatedBy: lead.ID}); err != nil {
		t.Fatal(err)
	}
	c1 := &model.Child{GroupID: g.ID, FirstName: "Finn", LastName: "D", Active: true}
	c2 := &model.Child{GroupID: g.ID, FirstName: "Ella", LastName: "E", Active: true}
	for _, c := range []*model.Child{c1, c2} {
		if err := att.CreateChild(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	arr := "07:45"
	if err := att.PutAttendance(ctx, model.ChildAttendance{ChildID: c1.ID, Date: today, ArrivedAt: &arr}); err != nil {
		t.Fatal(err)
	}

	dh := &DashboardHandler{
		Users: users, WorkPeriods: wps, Corrections: sqlite.NewCorrectionStore(db), Absences: abs,
		WeeklyHours: sqlite.NewWeeklyHoursStore(db), Schedules: sqlite.NewScheduleStore(db),
		Attendance: att, Groups: groups,
	}
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(apimw.AuthJWT(auth))
		r.Use(apimw.RequireRole(string(model.RoleLeitung), string(model.RoleSuperadmin)))
		r.Get("/dashboard/today", dh.Today)
		r.Get("/team-absences", dh.TeamAbsences)
	})
	token, err := auth.IssueToken(lead.ID, lead.Username, string(lead.Role))
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string, out interface{}) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rr := httptest.NewRecorder()
		r.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rr.Code, rr.Body.String())
		}
		if err := json.NewDecoder(rr.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
	var body struct {
		Present []struct {
			DisplayName string `json:"display_name"`
		} `json:"present"`
		Absent []struct {
			DisplayName string `json:"display_name"`
			AbsenceType string `json:"absence_type"`
			Until       string `json:"until"`
		} `json:"absent"`
		Groups []struct {
			Name            string `json:"name"`
			ChildrenTotal   int    `json:"children_total"`
			ChildrenPresent int    `json:"children_present"`
		} `json:"groups"`
		Attention struct {
			Gaps        []interface{} `json:"gaps"`
			OpenPunches []interface{} `json:"open_punches"`
		} `json:"attention"`
	}
	get("/dashboard/today", &body)
	if len(body.Present) != 1 || body.Present[0].DisplayName != "Anne" {
		t.Fatalf("present = %+v", body.Present)
	}
	if len(body.Absent) != 1 || body.Absent[0].AbsenceType != "sick" || body.Absent[0].Until != today {
		t.Fatalf("absent = %+v", body.Absent)
	}
	if len(body.Groups) != 1 || body.Groups[0].ChildrenTotal != 2 || body.Groups[0].ChildrenPresent != 1 {
		t.Fatalf("groups = %+v", body.Groups)
	}
	if body.Attention.Gaps == nil || body.Attention.OpenPunches == nil {
		t.Fatalf("attention lists must not be null")
	}

	var ta struct {
		Absences []struct {
			DisplayName string `json:"display_name"`
			AbsenceDate string `json:"absence_date"`
		} `json:"absences"`
	}
	get("/team-absences?from="+today+"&to="+today, &ta)
	if len(ta.Absences) != 1 || ta.Absences[0].DisplayName != "Katja" {
		t.Fatalf("team absences = %+v", ta.Absences)
	}
}

func TestMeSchedule_ColleaguesAndHolidays(t *testing.T) {
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	auth := authsvc.New("test-secret-key-for-jwt-me-schedule-ctx", 1)
	users := sqlite.NewUserStore(db)
	groups := sqlite.NewGroupStore(db)
	sch := sqlite.NewScheduleStore(db)
	abs := sqlite.NewAbsenceStore(db)
	hol := sqlite.NewHolidayStore(db)

	g1 := &model.Group{Name: "Käfer"}
	g2 := &model.Group{Name: "Füchse"}
	for _, g := range []*model.Group{g1, g2} {
		if err := groups.Create(ctx, g); err != nil {
			t.Fatal(err)
		}
	}
	me := &model.User{Username: "me", PasswordHash: "x", DisplayName: "Anne", Role: model.RoleUser, Active: true, GroupID: &g1.ID}
	mate := &model.User{Username: "mate", PasswordHash: "x", DisplayName: "Sven", Role: model.RoleUser, Active: true, GroupID: &g1.ID}
	sick := &model.User{Username: "sick", PasswordHash: "x", DisplayName: "Mia", Role: model.RoleUser, Active: true, GroupID: &g1.ID}
	other := &model.User{Username: "other", PasswordHash: "x", DisplayName: "Lea", Role: model.RoleUser, Active: true, GroupID: &g2.ID}
	for _, u := range []*model.User{me, mate, sick, other} {
		gid := u.GroupID
		if err := users.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		u.GroupID = gid
		if err := users.Update(ctx, u); err != nil {
			t.Fatal(err)
		}
		if err := sch.Set(ctx, &model.Schedule{UserID: u.ID, ScheduleDate: "2026-03-10", ShiftStart: "08:00", ShiftEnd: "15:30"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := abs.Create(ctx, &model.Absence{UserID: sick.ID, AbsenceDate: "2026-03-10", AbsenceType: model.AbsenceSick, CreatedBy: me.ID}); err != nil {
		t.Fatal(err)
	}
	if err := hol.Create(ctx, &model.Holiday{HolidayDate: "2026-03-12", Name: "Testfeiertag"}); err != nil {
		t.Fatal(err)
	}

	mh := &MeHandler{Users: users, Schedules: sch, Absences: abs, Holidays: hol, ClosureDays: sqlite.NewClosureDayStore(db)}
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(apimw.AuthJWT(auth))
		r.Get("/me/schedule", mh.Schedule)
	})
	token, err := auth.IssueToken(me.ID, me.Username, string(me.Role))
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/me/schedule?from=2026-03-09&to=2026-03-13", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("%d %s", rr.Code, rr.Body.String())
	}
	var body struct {
		Colleagues []struct {
			DisplayName string `json:"display_name"`
		} `json:"colleagues"`
		Holidays []struct {
			Date string `json:"date"`
			Name string `json:"name"`
		} `json:"holidays"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Colleagues) != 1 || body.Colleagues[0].DisplayName != "Sven" {
		t.Fatalf("colleagues = %+v (want only Sven: same group, not absent)", body.Colleagues)
	}
	if len(body.Holidays) != 1 || body.Holidays[0].Name != "Testfeiertag" {
		t.Fatalf("holidays = %+v", body.Holidays)
	}
}
