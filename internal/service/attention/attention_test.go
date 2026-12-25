package attention

import (
	"context"
	"testing"
	"time"

	"nfc-time-tracking-server/internal/model"
	"nfc-time-tracking-server/internal/store/sqlite"
)

func TestForUser_GapsAndOpenPunches(t *testing.T) {
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	us := sqlite.NewUserStore(db)
	d := Deps{
		Users: us, Schedules: sqlite.NewScheduleStore(db), WorkPeriods: sqlite.NewWorkPeriodStore(db),
		Absences: sqlite.NewAbsenceStore(db), WeeklyHours: sqlite.NewWeeklyHoursStore(db),
		Corrections: sqlite.NewCorrectionStore(db),
	}
	u := &model.User{Username: "a", PasswordHash: "x", DisplayName: "Anne", Role: model.RoleUser, Active: true}
	if err := us.Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 12, 10, 0, 0, 0, time.Local)
	if err := d.WeeklyHours.Set(ctx, &model.WeeklyHours{UserID: u.ID, HoursPerWeek: 39, ValidFrom: "2026-01-01"}); err != nil {
		t.Fatal(err)
	}
	// Geplant, nicht gestempelt (vorgestern) → Lücke.
	if err := d.Schedules.Set(ctx, &model.Schedule{UserID: u.ID, ScheduleDate: "2026-03-10", ShiftStart: "08:00", ShiftEnd: "14:00"}); err != nil {
		t.Fatal(err)
	}
	// Geplant und Urlaub → keine Lücke.
	if err := d.Schedules.Set(ctx, &model.Schedule{UserID: u.ID, ScheduleDate: "2026-03-09", ShiftStart: "08:00", ShiftEnd: "14:00"}); err != nil {
		t.Fatal(err)
	}
	if err := d.Absences.Create(ctx, &model.Absence{UserID: u.ID, AbsenceDate: "2026-03-09", AbsenceType: model.AbsenceVacation, CreatedBy: u.ID}); err != nil {
		t.Fatal(err)
	}
	// Gestern gekommen, nicht gegangen → offenes Gehen.
	in := time.Date(2026, 3, 11, 7, 30, 0, 0, time.Local)
	if err := d.WorkPeriods.ReplaceForUserDate(ctx, u.ID, "2026-03-11", []model.WorkPeriod{{UserID: u.ID, WorkDate: "2026-03-11", PunchIn: in, Source: "nfc"}}); err != nil {
		t.Fatal(err)
	}
	// Heute offen zählt nicht.
	if err := d.WorkPeriods.ReplaceForUserDate(ctx, u.ID, "2026-03-12", []model.WorkPeriod{{UserID: u.ID, WorkDate: "2026-03-12", PunchIn: now.Add(-2 * time.Hour), Source: "nfc"}}); err != nil {
		t.Fatal(err)
	}
	// Älter als das Fenster zählt nicht.
	if err := d.Schedules.Set(ctx, &model.Schedule{UserID: u.ID, ScheduleDate: "2026-02-02", ShiftStart: "08:00", ShiftEnd: "14:00"}); err != nil {
		t.Fatal(err)
	}

	res, err := ForUser(ctx, d, *u, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Gaps) != 1 || res.Gaps[0].ScheduleDate != "2026-03-10" {
		t.Fatalf("gaps = %+v", res.Gaps)
	}
	if len(res.OpenPunches) != 1 || res.OpenPunches[0].WorkDate != "2026-03-11" {
		t.Fatalf("open punches = %+v", res.OpenPunches)
	}
	if res.Through != "2026-03-11" || res.From != "2026-02-26" {
		t.Fatalf("window %s..%s", res.From, res.Through)
	}

	team, err := ForTeam(ctx, d, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(team.Gaps) != 1 || len(team.OpenPunches) != 1 || team.OpenPunches[0].DisplayName != "Anne" {
		t.Fatalf("team = %+v", team)
	}
}
