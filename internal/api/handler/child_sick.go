package handler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"nfc-time-tracking-server/internal/api/middleware"
	"nfc-time-tracking-server/internal/api/response"
	"nfc-time-tracking-server/internal/audit"
	"nfc-time-tracking-server/internal/model"
	"nfc-time-tracking-server/internal/service/childsick"
	"nfc-time-tracking-server/internal/store"
)

// ChildSickHandler: Kinderkrankentage (§ 45 SGB V) – Zähler genommen / Anspruch je Jahr, Angaben je Person
// (Kinder unter 12, alleinerziehend) und die einstellbaren gesetzlichen Werte.
type ChildSickHandler struct {
	ChildSick store.ChildSickStore
	Users     store.UserStore
	Absences  store.AbsenceStore
	Settings  store.SettingsStore
	Audit     *audit.Logger
}

type childSickResponse struct {
	model.ChildSickBalance
	Profiles []model.ChildSickProfile `json:"profiles,omitempty"`
}

func queryYear(r *http.Request) (int, bool) {
	v := r.URL.Query().Get("year")
	if v == "" {
		return time.Now().In(time.Local).Year(), true
	}
	y, err := strconv.Atoi(v)
	if err != nil || y < 2000 || y > 2100 {
		return 0, false
	}
	return y, true
}

func (h *ChildSickHandler) balance(w http.ResponseWriter, r *http.Request, uid int, withProfiles bool) {
	year, ok := queryYear(r)
	if !ok {
		response.Error(w, http.StatusBadRequest, "invalid year")
		return
	}
	b, err := childsick.Compute(r.Context(), h.ChildSick, h.Absences, h.Settings, uid, year)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	resp := childSickResponse{ChildSickBalance: *b}
	if withProfiles {
		if resp.Profiles, err = h.ChildSick.ListProfiles(r.Context(), uid); err != nil {
			response.Error(w, http.StatusInternalServerError, "query failed")
			return
		}
	}
	response.JSON(w, http.StatusOK, resp)
}

// Mine: GET /me/child-sick?year= – eigene Kinderkrankentage.
func (h *ChildSickHandler) Mine(w http.ResponseWriter, r *http.Request) {
	uid := middleware.UserID(r)
	if uid == 0 {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	h.balance(w, r, uid, false)
}

// employee lädt die Person aus {id}; write prüft, ob die Leitung sie verwalten darf.
func (h *ChildSickHandler) employee(w http.ResponseWriter, r *http.Request, write bool) (int, bool) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid id")
		return 0, false
	}
	u, err := h.Users.GetByID(r.Context(), id)
	if err != nil || u == nil {
		response.Error(w, http.StatusNotFound, "not found")
		return 0, false
	}
	if write && !model.ActorMayManageUser(middleware.Role(r), u) {
		response.Error(w, http.StatusForbidden, "forbidden")
		return 0, false
	}
	return id, true
}

// Employee: GET /employees/{id}/child-sick?year= – Zähler und Angaben einer Person.
func (h *ChildSickHandler) Employee(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.employee(w, r, false)
	if !ok {
		return
	}
	h.balance(w, r, uid, true)
}

type childSickProfileBody struct {
	Year         int  `json:"year"`
	Children     int  `json:"children"`
	SingleParent bool `json:"single_parent"`
}

// PutProfile: PUT /employees/{id}/child-sick-profile – Angaben ab einem Jahr setzen.
func (h *ChildSickHandler) PutProfile(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.employee(w, r, true)
	if !ok {
		return
	}
	var body childSickProfileBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid json")
		return
	}
	if body.Year < 2000 || body.Year > 2100 {
		response.Error(w, http.StatusBadRequest, "Bitte ein gültiges Jahr angeben.")
		return
	}
	if body.Children < 0 || body.Children > 20 {
		response.Error(w, http.StatusBadRequest, "Die Anzahl der Kinder muss zwischen 0 und 20 liegen.")
		return
	}
	p := model.ChildSickProfile{UserID: uid, Year: body.Year, Children: body.Children, SingleParent: body.SingleParent}
	if err := h.ChildSick.SetProfile(r.Context(), p); err != nil {
		response.Error(w, http.StatusInternalServerError, "save failed")
		return
	}
	logAudit(h.Audit, r.Context(), audit.Entry{
		Action: audit.ActionUpdate, EntityType: audit.EntityChildSick, EntityID: strconv.Itoa(body.Year),
		TargetUserID: auditTarget(uid),
		Summary:      audit.JSONSummary(map[string]any{"year": p.Year, "children": p.Children, "single_parent": p.SingleParent}),
	})
	h.balance(w, r, uid, true)
}

// DeleteProfile: DELETE /employees/{id}/child-sick-profile/{year}.
func (h *ChildSickHandler) DeleteProfile(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.employee(w, r, true)
	if !ok {
		return
	}
	year, err := strconv.Atoi(chi.URLParam(r, "year"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid year")
		return
	}
	if err := h.ChildSick.DeleteProfile(r.Context(), uid, year); err != nil {
		response.Error(w, http.StatusInternalServerError, "delete failed")
		return
	}
	logAudit(h.Audit, r.Context(), audit.Entry{
		Action: audit.ActionDelete, EntityType: audit.EntityChildSick, EntityID: strconv.Itoa(year),
		TargetUserID: auditTarget(uid),
		Summary:      audit.JSONSummary(map[string]any{"year": year}),
	})
	w.WriteHeader(http.StatusNoContent)
}

// GetRules: GET /child-sick/rules – gesetzliche Werte je Jahr (mit Standardwerten).
func (h *ChildSickHandler) GetRules(w http.ResponseWriter, r *http.Request) {
	response.JSON(w, http.StatusOK, map[string]any{
		"rules":    childsick.ReadRules(r.Context(), h.Settings),
		"defaults": childsick.DefaultRules,
	})
}

// PutRules: PUT /child-sick/rules {rules:[...]}.
func (h *ChildSickHandler) PutRules(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Rules []model.ChildSickRule `json:"rules"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid json")
		return
	}
	rules, err := childsick.SaveRules(r.Context(), h.Settings, body.Rules)
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	logAudit(h.Audit, r.Context(), audit.Entry{
		Action: audit.ActionUpdate, EntityType: audit.EntitySetting, EntityID: childsick.SettingRules,
		Summary: audit.JSONSummary(map[string]any{"rules": rules}),
	})
	response.JSON(w, http.StatusOK, map[string]any{"rules": rules, "defaults": childsick.DefaultRules})
}
