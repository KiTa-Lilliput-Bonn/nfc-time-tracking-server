package handler

import (
	"context"
	"net/http"
	"sort"
	"time"

	"nfc-time-tracking-server/internal/api/middleware"
	"nfc-time-tracking-server/internal/api/response"
	"nfc-time-tracking-server/internal/model"
	"nfc-time-tracking-server/internal/service/attention"
)

// Attention liefert Hinweise für die eigene Startseite: geplante Tage ohne Stempel
// und Tage ohne „Gehen“ in den letzten Wochen (GET /me/attention).
func (h *MeHandler) Attention(w http.ResponseWriter, r *http.Request) {
	uid := middleware.UserID(r)
	if uid == 0 {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	u, err := h.Users.GetByID(r.Context(), uid)
	if err != nil || u == nil {
		response.Error(w, http.StatusNotFound, "not found")
		return
	}
	res, err := attention.ForUser(r.Context(), attention.Deps{
		Users: h.Users, Schedules: h.Schedules, WorkPeriods: h.WorkPeriods,
		Absences: h.Absences, WeeklyHours: h.WeeklyHours, Corrections: h.Corrections,
	}, *u, time.Now())
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	response.JSON(w, http.StatusOK, res)
}

// colleagueShift ist eine Schicht von jemandem aus der eigenen Gruppe (nur Name und Zeiten).
type colleagueShift struct {
	UserID       int    `json:"user_id"`
	DisplayName  string `json:"display_name"`
	ScheduleDate string `json:"schedule_date"`
	ShiftStart   string `json:"shift_start"`
	ShiftEnd     string `json:"shift_end"`
}

type namedDay struct {
	Date string `json:"date"`
	Name string `json:"name"`
}

// scheduleContext ergänzt /me/schedule um Kolleg*innen der eigenen Gruppe sowie Feiertage und Schließtage.
// Abwesende Kolleg*innen werden weggelassen, ohne den Grund zu nennen.
func (h *MeHandler) scheduleContext(ctx context.Context, uid int, from, to string) ([]colleagueShift, []namedDay, []namedDay) {
	colleagues := []colleagueShift{}
	holidays := []namedDay{}
	closures := []namedDay{}

	fromT, err1 := time.Parse("2006-01-02", from)
	toT, err2 := time.Parse("2006-01-02", to)
	if err1 != nil || err2 != nil || toT.Sub(fromT) > 62*24*time.Hour {
		return colleagues, holidays, closures
	}

	if h.Holidays != nil {
		for y := fromT.Year(); y <= toT.Year(); y++ {
			list, err := h.Holidays.ListByYear(ctx, y)
			if err != nil {
				continue
			}
			for _, hd := range list {
				d := normDateStr(hd.HolidayDate)
				if d >= from && d <= to {
					holidays = append(holidays, namedDay{Date: d, Name: hd.Name})
				}
			}
		}
	}
	if h.ClosureDays != nil {
		if list, err := h.ClosureDays.List(ctx); err == nil {
			for _, c := range list {
				d := normDateStr(c.ClosureDate)
				if d >= from && d <= to {
					closures = append(closures, namedDay{Date: d, Name: c.Name})
				}
			}
		}
	}

	me, err := h.Users.GetByID(ctx, uid)
	if err != nil || me == nil || me.GroupID == nil || h.Schedules == nil {
		return colleagues, holidays, closures
	}
	users, err := h.Users.List(ctx, true)
	if err != nil {
		return colleagues, holidays, closures
	}
	mates := map[int]model.User{}
	for _, u := range users {
		if u.ID != uid && u.Role != model.RoleSuperadmin && u.GroupID != nil && *u.GroupID == *me.GroupID {
			mates[u.ID] = u
		}
	}
	if len(mates) == 0 {
		return colleagues, holidays, closures
	}
	absent := map[int]map[string]bool{}
	if h.Absences != nil {
		types := []model.AbsenceType{model.AbsenceSick, model.AbsenceVacation, model.AbsenceOther, model.AbsenceCompensationDay, model.AbsenceChildSick}
		if list, err := h.Absences.ListByDateRangeTypes(ctx, from, to, types); err == nil {
			for _, a := range list {
				if a.HalfDay {
					continue
				}
				if absent[a.UserID] == nil {
					absent[a.UserID] = map[string]bool{}
				}
				absent[a.UserID][normDateStr(a.AbsenceDate)] = true
			}
		}
	}
	for id, u := range mates {
		list, err := h.Schedules.ListByUserDateRange(ctx, id, from, to)
		if err != nil {
			continue
		}
		for _, s := range list {
			d := normDateStr(s.ScheduleDate)
			if s.ShiftStart == "" || s.ShiftEnd == "" || absent[id][d] {
				continue
			}
			colleagues = append(colleagues, colleagueShift{
				UserID: id, DisplayName: u.DisplayName, ScheduleDate: d, ShiftStart: s.ShiftStart, ShiftEnd: s.ShiftEnd,
			})
		}
	}
	sort.Slice(colleagues, func(i, j int) bool {
		if colleagues[i].ScheduleDate != colleagues[j].ScheduleDate {
			return colleagues[i].ScheduleDate < colleagues[j].ScheduleDate
		}
		if colleagues[i].ShiftStart != colleagues[j].ShiftStart {
			return colleagues[i].ShiftStart < colleagues[j].ShiftStart
		}
		return colleagues[i].DisplayName < colleagues[j].DisplayName
	})
	return colleagues, holidays, closures
}
