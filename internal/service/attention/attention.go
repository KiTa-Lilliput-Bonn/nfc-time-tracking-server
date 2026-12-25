// Package attention sammelt Hinweise für die Startseite: geplante Tage ohne Stempel
// und Tage, an denen das „Gehen“ fehlt.
package attention

import (
	"context"
	"sort"
	"strings"
	"time"

	"nfc-time-tracking-server/internal/model"
	"nfc-time-tracking-server/internal/service/schedulegaps"
	"nfc-time-tracking-server/internal/store"
)

// WindowDays: so weit zurück werden Hinweise gezeigt (ältere Fälle stehen unter „Offene Dienstplan-Tage“).
const WindowDays = 14

type Deps struct {
	Users       store.UserStore
	Schedules   store.ScheduleStore
	WorkPeriods store.WorkPeriodStore
	Absences    store.AbsenceStore
	WeeklyHours store.WeeklyHoursStore
	Corrections store.CorrectionStore
}

// OpenPunch ist ein Arbeitsblock vor heute ohne „Gehen“ und ohne Korrektur.
type OpenPunch struct {
	UserID      int       `json:"user_id"`
	DisplayName string    `json:"display_name"`
	WorkDate    string    `json:"work_date"`
	PunchIn     time.Time `json:"punch_in"`
}

type Result struct {
	From        string              `json:"from"`
	Through     string              `json:"through"`
	Gaps        []schedulegaps.Item `json:"gaps"`
	OpenPunches []OpenPunch         `json:"open_punches"`
}

func (d Deps) gapDeps() schedulegaps.Deps {
	return schedulegaps.Deps{
		Users: d.Users, Schedules: d.Schedules, WorkPeriods: d.WorkPeriods,
		Absences: d.Absences, WeeklyHours: d.WeeklyHours,
	}
}

func window(now time.Time) (from, yesterday time.Time) {
	loc := time.Local
	y, m, day := now.In(loc).Date()
	today := time.Date(y, m, day, 0, 0, 0, 0, loc)
	return today.AddDate(0, 0, -WindowDays), today.AddDate(0, 0, -1)
}

// ForUser liefert die Hinweise einer Person für die letzten WindowDays Tage bis gestern.
func ForUser(ctx context.Context, d Deps, u model.User, now time.Time) (Result, error) {
	from, yesterday := window(now)
	res := Result{From: from.Format("2006-01-02"), Through: yesterday.Format("2006-01-02")}
	if err := d.collect(ctx, u, from, yesterday, &res); err != nil {
		return Result{}, err
	}
	res.sort()
	return res, nil
}

// ForTeam liefert die Hinweise aller aktiven Mitarbeitenden (ohne Superadmin).
func ForTeam(ctx context.Context, d Deps, now time.Time) (Result, error) {
	from, yesterday := window(now)
	res := Result{From: from.Format("2006-01-02"), Through: yesterday.Format("2006-01-02")}
	users, err := d.Users.List(ctx, true)
	if err != nil {
		return Result{}, err
	}
	for _, u := range users {
		if u.Role == model.RoleSuperadmin {
			continue
		}
		if err := d.collect(ctx, u, from, yesterday, &res); err != nil {
			return Result{}, err
		}
	}
	res.sort()
	return res, nil
}

func (d Deps) collect(ctx context.Context, u model.User, from, yesterday time.Time, res *Result) error {
	start, err := schedulegaps.RangeStart(ctx, d.gapDeps(), u.ID, yesterday)
	if err != nil {
		return err
	}
	if start.Before(from) {
		start = from
	}
	fromStr, toStr := start.Format("2006-01-02"), yesterday.Format("2006-01-02")
	if fromStr <= toStr {
		gaps, err := schedulegaps.ForUser(ctx, d.gapDeps(), u, fromStr, toStr)
		if err != nil {
			return err
		}
		res.Gaps = append(res.Gaps, gaps...)
	}
	wps, err := d.WorkPeriods.ListByUserDateRange(ctx, u.ID, from.Format("2006-01-02"), toStr)
	if err != nil {
		return err
	}
	for _, wp := range wps {
		if wp.IsBreak || wp.PunchOut != nil {
			continue
		}
		if d.Corrections != nil {
			c, err := d.Corrections.GetLatestForPeriod(ctx, wp.ID)
			if err == nil && c != nil && !c.Disabled {
				continue
			}
		}
		res.OpenPunches = append(res.OpenPunches, OpenPunch{
			UserID: u.ID, DisplayName: u.DisplayName, WorkDate: normDate(wp.WorkDate), PunchIn: wp.PunchIn,
		})
	}
	return nil
}

func (r *Result) sort() {
	if r.Gaps == nil {
		r.Gaps = []schedulegaps.Item{}
	}
	if r.OpenPunches == nil {
		r.OpenPunches = []OpenPunch{}
	}
	sort.SliceStable(r.Gaps, func(i, j int) bool {
		if r.Gaps[i].ScheduleDate != r.Gaps[j].ScheduleDate {
			return r.Gaps[i].ScheduleDate > r.Gaps[j].ScheduleDate
		}
		return r.Gaps[i].DisplayName < r.Gaps[j].DisplayName
	})
	sort.SliceStable(r.OpenPunches, func(i, j int) bool {
		if r.OpenPunches[i].WorkDate != r.OpenPunches[j].WorkDate {
			return r.OpenPunches[i].WorkDate > r.OpenPunches[j].WorkDate
		}
		return r.OpenPunches[i].DisplayName < r.OpenPunches[j].DisplayName
	})
}

func normDate(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}
