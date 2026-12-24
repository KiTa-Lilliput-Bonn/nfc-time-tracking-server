package handler

import (
	"net/http"
	"sort"
	"time"

	"nfc-time-tracking-server/internal/api/response"
	"nfc-time-tracking-server/internal/model"
	"nfc-time-tracking-server/internal/service/attention"
)

type todayPerson struct {
	UserID      int    `json:"user_id"`
	DisplayName string `json:"display_name"`
	GroupID     *int   `json:"group_id"`
}

type todayPresent struct {
	todayPerson
	// Since: erstes Kommen heute (da seit).
	Since *time.Time `json:"since"`
}

type todayAbsence struct {
	todayPerson
	AbsenceType model.AbsenceType `json:"absence_type"`
	HalfDay     bool              `json:"half_day"`
	// Until: letzter zusammenhängender Tag dieser Abwesenheit (gleiche Art), höchstens 6 Wochen voraus.
	Until string `json:"until"`
}

type todayGroup struct {
	ID              int    `json:"id"`
	Name            string `json:"name"`
	ChildrenTotal   int    `json:"children_total"`
	ChildrenPresent int    `json:"children_present"`
	// ChildrenReported: Kinder mit ganztägiger Meldung (krank, Urlaub …) für heute.
	ChildrenReported int `json:"children_reported"`
}

func (h *DashboardHandler) attentionDeps() attention.Deps {
	return attention.Deps{
		Users: h.Users, Schedules: h.Schedules, WorkPeriods: h.WorkPeriods,
		Absences: h.Absences, WeeklyHours: h.WeeklyHours, Corrections: h.Corrections,
	}
}

// Today liefert die Startseite der Leitung: wer ist im Haus, wer fehlt, Kinder je Gruppe
// und offene Stempel der letzten Tage (GET /dashboard/today).
func (h *DashboardHandler) Today(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now()
	today := now.In(time.Local).Format("2006-01-02")

	users, err := h.Users.List(ctx, true)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	byID := map[int]model.User{}
	for _, u := range users {
		if u.Role == model.RoleSuperadmin {
			continue
		}
		byID[u.ID] = u
	}
	person := func(u model.User) todayPerson {
		return todayPerson{UserID: u.ID, DisplayName: u.DisplayName, GroupID: u.GroupID}
	}

	present := []todayPresent{}
	if h.Attendance != nil {
		ids, err := h.Attendance.ListPresentStaff(ctx, today)
		if err != nil {
			response.Error(w, http.StatusInternalServerError, "query failed")
			return
		}
		for _, id := range ids {
			u, ok := byID[id]
			if !ok {
				continue
			}
			p := todayPresent{todayPerson: person(u)}
			if h.WorkPeriods != nil {
				if wps, err := h.WorkPeriods.ListByUserDateRange(ctx, id, today, today); err == nil {
					for _, wp := range wps {
						if wp.IsBreak {
							continue
						}
						t := wp.PunchIn
						if p.Since == nil || t.Before(*p.Since) {
							p.Since = &t
						}
					}
				}
			}
			present = append(present, p)
		}
	}

	// Abwesenheiten heute; „bis“ aus den folgenden Tagen (Wochenenden dazwischen überbrückt).
	horizon := now.In(time.Local).AddDate(0, 0, 42).Format("2006-01-02")
	allTypes := []model.AbsenceType{model.AbsenceSick, model.AbsenceVacation, model.AbsenceOther, model.AbsenceCompensationDay, model.AbsenceChildSick}
	abs, err := h.Absences.ListByDateRangeTypes(ctx, today, horizon, allTypes)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	absent := []todayAbsence{}
	future := map[int]map[string]model.AbsenceType{}
	for _, a := range abs {
		d := normDateStr(a.AbsenceDate)
		if future[a.UserID] == nil {
			future[a.UserID] = map[string]model.AbsenceType{}
		}
		future[a.UserID][d] = a.AbsenceType
	}
	for _, a := range abs {
		if normDateStr(a.AbsenceDate) != today {
			continue
		}
		u, ok := byID[a.UserID]
		if !ok {
			continue
		}
		absent = append(absent, todayAbsence{
			todayPerson: person(u), AbsenceType: a.AbsenceType, HalfDay: a.HalfDay,
			Until: absenceRunUntil(future[a.UserID], a.AbsenceType, now.In(time.Local)),
		})
	}
	sort.Slice(absent, func(i, j int) bool { return absent[i].DisplayName < absent[j].DisplayName })
	sort.Slice(present, func(i, j int) bool { return present[i].DisplayName < present[j].DisplayName })

	groups := []todayGroup{}
	if h.Groups != nil {
		gl, err := h.Groups.List(ctx)
		if err != nil {
			response.Error(w, http.StatusInternalServerError, "query failed")
			return
		}
		idx := map[int]int{}
		for _, g := range gl {
			idx[g.ID] = len(groups)
			groups = append(groups, todayGroup{ID: g.ID, Name: g.Name})
		}
		if h.Attendance != nil {
			children, err := h.Attendance.ListChildren(ctx, false)
			if err != nil {
				response.Error(w, http.StatusInternalServerError, "query failed")
				return
			}
			att, err := h.Attendance.ListAttendance(ctx, today)
			if err != nil {
				response.Error(w, http.StatusInternalServerError, "query failed")
				return
			}
			notices, err := h.Attendance.ListNoticesForDate(ctx, today)
			if err != nil {
				response.Error(w, http.StatusInternalServerError, "query failed")
				return
			}
			reported := map[int]bool{}
			for i := range notices {
				if notices[i].FullDay() {
					reported[notices[i].ChildID] = true
				}
			}
			for _, c := range children {
				gi, ok := idx[c.GroupID]
				if !ok || !c.Active {
					continue
				}
				groups[gi].ChildrenTotal++
				if rec, has := att[c.ID]; has && rec.ArrivedAt != nil && rec.LeftAt == nil {
					groups[gi].ChildrenPresent++
				} else if reported[c.ID] {
					groups[gi].ChildrenReported++
				}
			}
		}
	}

	att, err := attention.ForTeam(ctx, h.attentionDeps(), now)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"date":      today,
		"present":   present,
		"absent":    absent,
		"groups":    groups,
		"attention": att,
	})
}

// absenceRunUntil sucht den letzten Tag einer zusammenhängenden Abwesenheit gleicher Art ab heute;
// Wochenenden ohne Eintrag unterbrechen die Folge nicht.
func absenceRunUntil(days map[string]model.AbsenceType, t model.AbsenceType, today time.Time) string {
	last := today
	d := today
	for i := 0; i < 42; i++ {
		d = d.AddDate(0, 0, 1)
		ds := d.Format("2006-01-02")
		if days[ds] == t {
			last = d
			continue
		}
		if wd := d.Weekday(); wd == time.Saturday || wd == time.Sunday {
			continue
		}
		break
	}
	return last.Format("2006-01-02")
}

func normDateStr(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

// TeamAbsences listet alle Abwesenheiten aller Mitarbeitenden im Zeitraum (GET /team-absences?from&to),
// z. B. für „Wer fehlt sonst?“ beim Freigeben von Urlaub.
func (h *DashboardHandler) TeamAbsences(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	from, to, err := queryDateRange(r)
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	fromT, _ := time.Parse("2006-01-02", from)
	toT, _ := time.Parse("2006-01-02", to)
	if toT.Sub(fromT) > 400*24*time.Hour {
		response.Error(w, http.StatusBadRequest, "range too long")
		return
	}
	users, err := h.Users.List(ctx, true)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	names := map[int]model.User{}
	for _, u := range users {
		names[u.ID] = u
	}
	allTypes := []model.AbsenceType{model.AbsenceSick, model.AbsenceVacation, model.AbsenceOther, model.AbsenceCompensationDay, model.AbsenceChildSick}
	abs, err := h.Absences.ListByDateRangeTypes(ctx, from, to, allTypes)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	type row struct {
		model.Absence
		DisplayName string `json:"display_name"`
		GroupID     *int   `json:"group_id"`
	}
	out := []row{}
	for _, a := range abs {
		u, ok := names[a.UserID]
		if !ok {
			continue
		}
		a.AbsenceDate = normDateStr(a.AbsenceDate)
		out = append(out, row{Absence: a, DisplayName: u.DisplayName, GroupID: u.GroupID})
	}
	response.JSON(w, http.StatusOK, map[string]interface{}{"from": from, "to": to, "absences": out})
}
