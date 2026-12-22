package handler

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"nfc-time-tracking-server/internal/api/middleware"
	"nfc-time-tracking-server/internal/api/response"
	"nfc-time-tracking-server/internal/audit"
	"nfc-time-tracking-server/internal/model"
	"nfc-time-tracking-server/internal/service/groupcash"
	"nfc-time-tracking-server/internal/store"
)

// GroupCashHandler serves the cash boxes (Kassen). A box has its own name and Kassenwarte and may be
// linked to a group (Gruppenkasse) or stand alone (e.g. Vorschulkasse). Kassenwarte may book entries,
// receipts and the monthly allowance; Leitung and superadmin create boxes, read all of them and assign
// the Kassenwarte.
type GroupCashHandler struct {
	Cash   store.GroupCashStore
	Groups store.GroupStore
	Users  store.UserStore
	Audit  *audit.Logger
	// Now is overridable in tests; nil means time.Now.
	Now func() time.Time
}

const (
	maxReceiptBytes        = 15 << 20
	maxReceiptsPerUpload   = 10
	maxReceiptUploadBytes  = maxReceiptsPerUpload*maxReceiptBytes + 1<<20
	maxCashAmountCents     = 10_000_000
	maxCashDescriptionRune = 500
)

func (h *GroupCashHandler) now() time.Time {
	if h.Now != nil {
		return h.Now().In(time.Local)
	}
	return time.Now().In(time.Local)
}

func isLeitungRole(role string) bool {
	return role == string(model.RoleLeitung) || role == string(model.RoleSuperadmin)
}

type cashAccess struct {
	box     *model.CashBox
	canEdit bool
}

// boxFromURL loads the box of URL param {boxId}; it writes the error response and returns nil when missing.
func (h *GroupCashHandler) boxFromURL(w http.ResponseWriter, r *http.Request) *model.CashBox {
	boxID, err := strconv.Atoi(chi.URLParam(r, "boxId"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid box id")
		return nil
	}
	b, err := h.Cash.GetBox(r.Context(), boxID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return nil
	}
	if b == nil {
		response.Error(w, http.StatusNotFound, "Kasse nicht gefunden")
		return nil
	}
	return b
}

// access resolves the box of URL param {boxId} and the caller's rights. It writes the error response
// and returns nil when the caller may not read the box. Hidden boxes behave as missing.
func (h *GroupCashHandler) access(w http.ResponseWriter, r *http.Request) *cashAccess {
	b := h.boxFromURL(w, r)
	if b == nil {
		return nil
	}
	if !b.Active {
		response.Error(w, http.StatusNotFound, "Diese Kasse ist ausgeblendet")
		return nil
	}
	keeper, err := h.Cash.IsKeeper(r.Context(), b.ID, middleware.UserID(r))
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return nil
	}
	if !keeper && !isLeitungRole(middleware.Role(r)) {
		response.Error(w, http.StatusForbidden, "Kein Zugriff auf diese Kasse")
		return nil
	}
	return &cashAccess{box: b, canEdit: keeper}
}

func (h *GroupCashHandler) editAccess(w http.ResponseWriter, r *http.Request) *cashAccess {
	a := h.access(w, r)
	if a == nil {
		return nil
	}
	if !a.canEdit {
		response.Error(w, http.StatusForbidden, "Nur Kassenwarte dieser Kasse dürfen buchen")
		return nil
	}
	return a
}

type cashPerson struct {
	ID          int    `json:"id"`
	DisplayName string `json:"display_name"`
}

func (h *GroupCashHandler) userNames(r *http.Request) (map[int]string, error) {
	users, err := h.Users.List(r.Context(), false)
	if err != nil {
		return nil, err
	}
	names := make(map[int]string, len(users))
	for _, u := range users {
		names[u.ID] = u.DisplayName
	}
	return names, nil
}

func (h *GroupCashHandler) keepers(r *http.Request, groupID int, names map[int]string) ([]cashPerson, error) {
	ids, err := h.Cash.ListKeepers(r.Context(), groupID)
	if err != nil {
		return nil, err
	}
	out := make([]cashPerson, 0, len(ids))
	for _, id := range ids {
		out = append(out, cashPerson{ID: id, DisplayName: names[id]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DisplayName < out[j].DisplayName })
	return out, nil
}

// boxData is everything stored for one box except receipts.
type boxData struct {
	opening    *model.CashOpening
	allowances []model.CashAllowance
	entries    []model.CashEntry
}

func (h *GroupCashHandler) loadBox(r *http.Request, groupID int) (*boxData, error) {
	opening, err := h.Cash.GetOpening(r.Context(), groupID)
	if err != nil {
		return nil, err
	}
	allowances, err := h.Cash.ListAllowances(r.Context(), groupID)
	if err != nil {
		return nil, err
	}
	entries, err := h.Cash.ListEntries(r.Context(), groupID)
	if err != nil {
		return nil, err
	}
	return &boxData{opening: opening, allowances: allowances, entries: entries}, nil
}

func (h *GroupCashHandler) summary(r *http.Request, groupID int) (groupcash.Summary, *boxData, error) {
	b, err := h.loadBox(r, groupID)
	if err != nil {
		return groupcash.Summary{}, nil, err
	}
	return groupcash.Compute(b.opening, b.allowances, b.entries, groupcash.MonthOf(h.now())), b, nil
}

// cashBoxInfo describes a box for lists and the detail view.
type cashBoxInfo struct {
	ID        int          `json:"id"`
	Name      string       `json:"name"`
	GroupID   *int         `json:"group_id"`
	GroupName string       `json:"group_name,omitempty"`
	Active    bool         `json:"active"`
	Keepers   []cashPerson `json:"keepers"`
	CanEdit   bool         `json:"can_edit"`
}

type cashBoxListItem struct {
	cashBoxInfo
	// Summary fehlt bei ausgeblendeten Kassen.
	Summary *groupcash.Summary `json:"summary,omitempty"`
}

func (h *GroupCashHandler) groupName(r *http.Request, id *int) (string, error) {
	if id == nil {
		return "", nil
	}
	g, err := h.Groups.GetByID(r.Context(), *id)
	if err != nil || g == nil {
		return "", nil
	}
	return g.Name, nil
}

func (h *GroupCashHandler) boxInfo(r *http.Request, b *model.CashBox, names map[int]string, canEdit bool) (cashBoxInfo, error) {
	ks, err := h.keepers(r, b.ID, names)
	if err != nil {
		return cashBoxInfo{}, err
	}
	gn, err := h.groupName(r, b.GroupID)
	if err != nil {
		return cashBoxInfo{}, err
	}
	return cashBoxInfo{ID: b.ID, Name: b.Name, GroupID: b.GroupID, GroupName: gn, Active: b.Active, Keepers: ks, CanEdit: canEdit}, nil
}

// List returns the boxes the caller may see: for Leitung/superadmin all boxes (hidden ones included,
// marked inactive, without figures), otherwise the active boxes they keep.
func (h *GroupCashHandler) List(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := middleware.UserID(r)
	kept, err := h.Cash.ListKeeperBoxes(ctx, uid)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	keeperOf := make(map[int]bool, len(kept))
	for _, id := range kept {
		keeperOf[id] = true
	}
	boxes, err := h.Cash.ListBoxes(ctx)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	names, err := h.userNames(r)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	lead := isLeitungRole(middleware.Role(r))
	out := []cashBoxListItem{}
	for i := range boxes {
		b := &boxes[i]
		if !lead && (!b.Active || !keeperOf[b.ID]) {
			continue
		}
		info, err := h.boxInfo(r, b, names, keeperOf[b.ID] && b.Active)
		if err != nil {
			response.Error(w, http.StatusInternalServerError, "query failed")
			return
		}
		item := cashBoxListItem{cashBoxInfo: info}
		if b.Active {
			sum, _, err := h.summary(r, b.ID)
			if err != nil {
				response.Error(w, http.StatusInternalServerError, "query failed")
				return
			}
			sum.Months = nil
			item.Summary = &sum
		}
		out = append(out, item)
	}
	response.JSON(w, http.StatusOK, map[string]any{"cash_boxes": out})
}

// cashBoxBody: nur gesetzte Felder werden geändert. group_id 0 löst die Zuordnung zu einer Gruppe.
type cashBoxBody struct {
	Name    *string `json:"name"`
	GroupID *int    `json:"group_id"`
	Active  *bool   `json:"active"`
}

func (h *GroupCashHandler) applyBoxBody(w http.ResponseWriter, r *http.Request, b *model.CashBox, body cashBoxBody) bool {
	if body.Name != nil {
		name := strings.TrimSpace(*body.Name)
		if name == "" || utf8.RuneCountInString(name) > 100 {
			response.Error(w, http.StatusBadRequest, "Bitte einen Namen (höchstens 100 Zeichen) angeben")
			return false
		}
		b.Name = name
	}
	if body.GroupID != nil {
		if *body.GroupID == 0 {
			b.GroupID = nil
		} else {
			g, err := h.Groups.GetByID(r.Context(), *body.GroupID)
			if err != nil || g == nil {
				response.Error(w, http.StatusBadRequest, "Gruppe nicht gefunden")
				return false
			}
			id := g.ID
			b.GroupID = &id
		}
	}
	if body.Active != nil {
		b.Active = *body.Active
	}
	return true
}

func (h *GroupCashHandler) saveBoxError(w http.ResponseWriter, err error) {
	if strings.Contains(err.Error(), "UNIQUE") {
		response.Error(w, http.StatusConflict, "Es gibt schon eine Kasse mit diesem Namen")
		return
	}
	response.Error(w, http.StatusInternalServerError, "save failed")
}

// CreateBox legt eine Kasse an (Leitung/superadmin).
func (h *GroupCashHandler) CreateBox(w http.ResponseWriter, r *http.Request) {
	var body cashBoxBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid json")
		return
	}
	if body.Name == nil {
		response.Error(w, http.StatusBadRequest, "Bitte einen Namen angeben")
		return
	}
	b := &model.CashBox{Active: true}
	if !h.applyBoxBody(w, r, b, body) {
		return
	}
	if err := h.Cash.CreateBox(r.Context(), b); err != nil {
		h.saveBoxError(w, err)
		return
	}
	logAudit(h.Audit, r.Context(), audit.Entry{
		Action: audit.ActionCreate, EntityType: audit.EntityCashBox, EntityID: auditID(b.ID),
		Summary: audit.JSONSummary(map[string]any{"name": b.Name, "group_id": b.GroupID}),
	})
	response.JSON(w, http.StatusCreated, b)
}

// PatchBox ändert Name, Gruppe oder Sichtbarkeit einer Kasse (Leitung/superadmin). Ausblenden löscht nichts.
func (h *GroupCashHandler) PatchBox(w http.ResponseWriter, r *http.Request) {
	b := h.boxFromURL(w, r)
	if b == nil {
		return
	}
	var body cashBoxBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid json")
		return
	}
	if !h.applyBoxBody(w, r, b, body) {
		return
	}
	if err := h.Cash.UpdateBox(r.Context(), b); err != nil {
		h.saveBoxError(w, err)
		return
	}
	logAudit(h.Audit, r.Context(), audit.Entry{
		Action: audit.ActionUpdate, EntityType: audit.EntityCashBox, EntityID: auditID(b.ID),
		Summary: audit.JSONSummary(map[string]any{"name": b.Name, "group_id": b.GroupID, "active": b.Active}),
	})
	response.JSON(w, http.StatusOK, b)
}

// DeleteBox löscht eine Kasse ohne Buchungen (Leitung/superadmin).
func (h *GroupCashHandler) DeleteBox(w http.ResponseWriter, r *http.Request) {
	b := h.boxFromURL(w, r)
	if b == nil {
		return
	}
	if err := h.Cash.DeleteBox(r.Context(), b.ID); err != nil {
		if errors.Is(err, store.ErrCashBoxHasEntries) {
			response.Error(w, http.StatusConflict, "Die Kasse hat Buchungen und kann nicht gelöscht werden. Sie lässt sich stattdessen ausblenden.")
			return
		}
		response.Error(w, http.StatusInternalServerError, "delete failed")
		return
	}
	logAudit(h.Audit, r.Context(), audit.Entry{
		Action: audit.ActionDelete, EntityType: audit.EntityCashBox, EntityID: auditID(b.ID),
		Summary: audit.JSONSummary(map[string]any{"name": b.Name}),
	})
	w.WriteHeader(http.StatusNoContent)
}

type cashEntryResponse struct {
	model.CashEntry
	BalanceAfterCents int64               `json:"balance_after_cents"`
	CreatedByName     string              `json:"created_by_name,omitempty"`
	UpdatedByName     string              `json:"updated_by_name,omitempty"`
	Receipts          []model.CashReceipt `json:"receipts"`
}

type cashBoxDetail struct {
	cashBoxInfo
	CanManageKeepers bool                  `json:"can_manage_keepers"`
	Allowances       []model.CashAllowance `json:"allowances"`
	Summary          groupcash.Summary     `json:"summary"`
	// Entries: newest first, each with the cash balance after the entry.
	Entries []cashEntryResponse `json:"entries"`
}

func (h *GroupCashHandler) Get(w http.ResponseWriter, r *http.Request) {
	a := h.access(w, r)
	if a == nil {
		return
	}
	names, err := h.userNames(r)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	info, err := h.boxInfo(r, a.box, names, a.canEdit)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	sum, b, err := h.summary(r, a.box.ID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	receipts, err := h.Cash.ListReceipts(r.Context(), a.box.ID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	byEntry := map[int][]model.CashReceipt{}
	for _, rc := range receipts {
		byEntry[rc.EntryID] = append(byEntry[rc.EntryID], rc)
	}
	entries, allowances := b.entries, b.allowances
	out := make([]cashEntryResponse, len(entries))
	bal := sum.OpeningCashCents
	for i, e := range entries {
		bal += e.SignedCents()
		er := cashEntryResponse{CashEntry: e, BalanceAfterCents: bal, Receipts: byEntry[e.ID]}
		if er.Receipts == nil {
			er.Receipts = []model.CashReceipt{}
		}
		if e.CreatedBy != nil {
			er.CreatedByName = names[*e.CreatedBy]
		}
		if e.UpdatedBy != nil {
			er.UpdatedByName = names[*e.UpdatedBy]
		}
		// Neueste zuerst.
		out[len(entries)-1-i] = er
	}
	if allowances == nil {
		allowances = []model.CashAllowance{}
	}
	response.JSON(w, http.StatusOK, cashBoxDetail{
		cashBoxInfo:      info,
		CanManageKeepers: isLeitungRole(middleware.Role(r)),
		Allowances:       allowances, Summary: sum, Entries: out,
	})
}

type putKeepersBody struct {
	UserIDs []int `json:"user_ids"`
}

// PutKeepers replaces the Kassenwarte of a box (Leitung/superadmin only, enforced by the router).
func (h *GroupCashHandler) PutKeepers(w http.ResponseWriter, r *http.Request) {
	a := h.access(w, r)
	if a == nil {
		return
	}
	var body putKeepersBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid json")
		return
	}
	seen := map[int]bool{}
	ids := []int{}
	for _, id := range body.UserIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		u, err := h.Users.GetByID(r.Context(), id)
		if err != nil || u == nil {
			response.Error(w, http.StatusBadRequest, "Unbekannte Person")
			return
		}
		if !u.Active || u.Role == model.RoleSuperadmin {
			response.Error(w, http.StatusBadRequest, fmt.Sprintf("%s kann nicht Kassenwart sein", u.DisplayName))
			return
		}
		ids = append(ids, id)
	}
	if err := h.Cash.SetKeepers(r.Context(), a.box.ID, ids); err != nil {
		response.Error(w, http.StatusInternalServerError, "Speichern fehlgeschlagen")
		return
	}
	logAudit(h.Audit, r.Context(), audit.Entry{
		Action: audit.ActionUpdate, EntityType: audit.EntityCashKeepers, EntityID: auditID(a.box.ID),
		Summary: audit.JSONSummary(map[string]any{"box_id": a.box.ID, "user_ids": ids}),
	})
	names, _ := h.userNames(r)
	ks, _ := h.keepers(r, a.box.ID, names)
	response.JSON(w, http.StatusOK, map[string]any{"keepers": ks})
}

type openingBody struct {
	Date         string `json:"date"`
	CashCents    int64  `json:"cash_cents"`
	SavingsCents int64  `json:"savings_cents"`
}

// PutOpening sets the opening balance (cash and savings account) as of date. Entries must not be older.
func (h *GroupCashHandler) PutOpening(w http.ResponseWriter, r *http.Request) {
	a := h.editAccess(w, r)
	if a == nil {
		return
	}
	var body openingBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid json")
		return
	}
	d, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(body.Date), time.Local)
	if err != nil {
		response.Error(w, http.StatusBadRequest, "Bitte den Stichtag angeben")
		return
	}
	if d.After(h.now()) {
		response.Error(w, http.StatusBadRequest, "Der Stichtag darf nicht in der Zukunft liegen")
		return
	}
	if body.CashCents < 0 || body.CashCents > maxCashAmountCents || body.SavingsCents < 0 || body.SavingsCents > maxCashAmountCents {
		response.Error(w, http.StatusBadRequest, "Ungültiger Betrag")
		return
	}
	date := d.Format("2006-01-02")
	entries, err := h.Cash.ListEntries(r.Context(), a.box.ID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	if len(entries) > 0 && entries[0].EntryDate < date {
		response.Error(w, http.StatusConflict, fmt.Sprintf(
			"Es gibt schon Buchungen ab dem %s. Der Stichtag darf nicht danach liegen.", groupcash.GermanDate(entries[0].EntryDate)))
		return
	}
	uid := middleware.UserID(r)
	o := &model.CashOpening{BoxID: a.box.ID, Date: date, CashCents: body.CashCents, SavingsCents: body.SavingsCents, UpdatedBy: &uid}
	if err := h.Cash.SetOpening(r.Context(), o); err != nil {
		response.Error(w, http.StatusInternalServerError, "Speichern fehlgeschlagen")
		return
	}
	logAudit(h.Audit, r.Context(), audit.Entry{
		Action: audit.ActionUpdate, EntityType: audit.EntityCashOpening, EntityID: auditID(a.box.ID),
		Summary: audit.JSONSummary(map[string]any{"date": o.Date, "cash_cents": o.CashCents, "savings_cents": o.SavingsCents}),
	})
	response.JSON(w, http.StatusOK, o)
}

func (h *GroupCashHandler) DeleteOpening(w http.ResponseWriter, r *http.Request) {
	a := h.editAccess(w, r)
	if a == nil {
		return
	}
	if err := h.Cash.DeleteOpening(r.Context(), a.box.ID); err != nil {
		response.Error(w, http.StatusInternalServerError, "Löschen fehlgeschlagen")
		return
	}
	logAudit(h.Audit, r.Context(), audit.Entry{
		Action: audit.ActionDelete, EntityType: audit.EntityCashOpening, EntityID: auditID(a.box.ID),
	})
	w.WriteHeader(http.StatusNoContent)
}

type allowanceBody struct {
	ValidFrom   string `json:"valid_from"`
	AmountCents int64  `json:"amount_cents"`
}

// PutAllowance sets the monthly allowance from valid_from (YYYY-MM) on.
func (h *GroupCashHandler) PutAllowance(w http.ResponseWriter, r *http.Request) {
	a := h.editAccess(w, r)
	if a == nil {
		return
	}
	var body allowanceBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid json")
		return
	}
	if !groupcash.ValidMonth(body.ValidFrom) {
		response.Error(w, http.StatusBadRequest, "Bitte einen Monat angeben (gültig ab)")
		return
	}
	if body.AmountCents < 0 || body.AmountCents > maxCashAmountCents {
		response.Error(w, http.StatusBadRequest, "Ungültiger Betrag")
		return
	}
	uid := middleware.UserID(r)
	al := &model.CashAllowance{BoxID: a.box.ID, ValidFrom: body.ValidFrom, AmountCents: body.AmountCents, CreatedBy: &uid}
	if err := h.Cash.UpsertAllowance(r.Context(), al); err != nil {
		response.Error(w, http.StatusInternalServerError, "Speichern fehlgeschlagen")
		return
	}
	logAudit(h.Audit, r.Context(), audit.Entry{
		Action: audit.ActionUpdate, EntityType: audit.EntityCashAllowance, EntityID: auditID(al.ID),
		Summary: audit.JSONSummary(map[string]any{"box_id": a.box.ID, "valid_from": al.ValidFrom, "amount_cents": al.AmountCents}),
	})
	response.JSON(w, http.StatusOK, al)
}

func (h *GroupCashHandler) DeleteAllowance(w http.ResponseWriter, r *http.Request) {
	a := h.editAccess(w, r)
	if a == nil {
		return
	}
	id, err := strconv.Atoi(chi.URLParam(r, "allowanceId"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid id")
		return
	}
	ok, err := h.Cash.DeleteAllowance(r.Context(), a.box.ID, id)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "Löschen fehlgeschlagen")
		return
	}
	if !ok {
		response.Error(w, http.StatusNotFound, "not found")
		return
	}
	logAudit(h.Audit, r.Context(), audit.Entry{
		Action: audit.ActionDelete, EntityType: audit.EntityCashAllowance, EntityID: auditID(id),
		Summary: audit.JSONSummary(map[string]any{"box_id": a.box.ID}),
	})
	w.WriteHeader(http.StatusNoContent)
}

type cashEntryBody struct {
	Kind        model.CashEntryKind    `json:"kind"`
	Source      model.CashIncomeSource `json:"source"`
	ForMonth    string                 `json:"for_month"`
	EntryDate   string                 `json:"entry_date"`
	AmountCents int64                  `json:"amount_cents"`
	Description string                 `json:"description"`
}

// normalize validates the body and returns the entry fields; the error text is user-facing.
func (b cashEntryBody) normalize(today time.Time) (model.CashEntry, error) {
	e := model.CashEntry{Kind: b.Kind, Source: b.Source, ForMonth: strings.TrimSpace(b.ForMonth),
		EntryDate: strings.TrimSpace(b.EntryDate), AmountCents: b.AmountCents, Description: strings.TrimSpace(b.Description)}
	d, err := time.ParseInLocation("2006-01-02", e.EntryDate, time.Local)
	if err != nil {
		return e, fmt.Errorf("Bitte ein Datum angeben")
	}
	if d.After(today) {
		return e, fmt.Errorf("Das Datum darf nicht in der Zukunft liegen")
	}
	if e.AmountCents <= 0 || e.AmountCents > maxCashAmountCents {
		return e, fmt.Errorf("Bitte einen Betrag größer 0 angeben")
	}
	if utf8.RuneCountInString(e.Description) > maxCashDescriptionRune {
		return e, fmt.Errorf("Die Beschreibung ist zu lang")
	}
	switch e.Kind {
	case model.CashExpense:
		e.ForMonth = ""
		if e.Source != model.CashSourceSavings {
			e.Source = ""
		}
		if e.Description == "" {
			return e, fmt.Errorf("Bitte angeben, wofür das Geld ausgegeben wurde")
		}
	case model.CashIncome:
		switch e.Source {
		case model.CashSourceAllowance:
			if e.ForMonth == "" {
				e.ForMonth = e.EntryDate[:7]
			}
			if !groupcash.ValidMonth(e.ForMonth) {
				return e, fmt.Errorf("Bitte den Monat des Monatsbetrags angeben")
			}
		case model.CashSourceSavings:
			e.ForMonth = ""
		case model.CashSourceOther:
			e.ForMonth = ""
			if e.Description == "" {
				return e, fmt.Errorf("Bitte angeben, woher das Geld kommt")
			}
		default:
			return e, fmt.Errorf("Bitte die Herkunft der Einnahme wählen")
		}
	default:
		return e, fmt.Errorf("Bitte Ausgabe oder Einnahme wählen")
	}
	return e, nil
}

// checkAgainstBox validates the entry against allowance and savings, excluding entry excludeID.
func (h *GroupCashHandler) checkAgainstBox(r *http.Request, groupID int, e model.CashEntry, excludeID int) (int, error) {
	b, err := h.loadBox(r, groupID)
	if err != nil {
		return http.StatusInternalServerError, fmt.Errorf("query failed")
	}
	others := b.entries[:0]
	for _, o := range b.entries {
		if o.ID != excludeID {
			others = append(others, o)
		}
	}
	if err := groupcash.CheckEntry(b.opening, b.allowances, others, e, groupcash.MonthOf(h.now())); err != nil {
		return http.StatusConflict, err
	}
	return 0, nil
}

func cashEntryAudit(e *model.CashEntry) string {
	return audit.JSONSummary(map[string]any{
		"box_id": e.BoxID, "kind": e.Kind, "source": e.Source, "for_month": e.ForMonth,
		"entry_date": e.EntryDate, "amount_cents": e.AmountCents, "description": e.Description,
	})
}

func (h *GroupCashHandler) CreateEntry(w http.ResponseWriter, r *http.Request) {
	a := h.editAccess(w, r)
	if a == nil {
		return
	}
	var body cashEntryBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid json")
		return
	}
	e, err := body.normalize(h.now())
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	e.BoxID = a.box.ID
	if status, err := h.checkAgainstBox(r, a.box.ID, e, 0); err != nil {
		response.Error(w, status, err.Error())
		return
	}
	uid := middleware.UserID(r)
	e.CreatedBy = &uid
	if err := h.Cash.CreateEntry(r.Context(), &e); err != nil {
		response.Error(w, http.StatusInternalServerError, "Speichern fehlgeschlagen")
		return
	}
	logAudit(h.Audit, r.Context(), audit.Entry{
		Action: audit.ActionCreate, EntityType: audit.EntityCashEntry, EntityID: auditID(e.ID), Summary: cashEntryAudit(&e),
	})
	response.JSON(w, http.StatusCreated, e)
}

// entryOfBox loads URL param {entryId} and checks it belongs to the box.
func (h *GroupCashHandler) entryOfBox(w http.ResponseWriter, r *http.Request, a *cashAccess) *model.CashEntry {
	id, err := strconv.Atoi(chi.URLParam(r, "entryId"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid id")
		return nil
	}
	e, err := h.Cash.GetEntry(r.Context(), id)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return nil
	}
	if e == nil || e.BoxID != a.box.ID {
		response.Error(w, http.StatusNotFound, "Buchung nicht gefunden")
		return nil
	}
	return e
}

func (h *GroupCashHandler) UpdateEntry(w http.ResponseWriter, r *http.Request) {
	a := h.editAccess(w, r)
	if a == nil {
		return
	}
	old := h.entryOfBox(w, r, a)
	if old == nil {
		return
	}
	var body cashEntryBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid json")
		return
	}
	e, err := body.normalize(h.now())
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	e.ID, e.BoxID, e.CreatedBy, e.CreatedAt = old.ID, old.BoxID, old.CreatedBy, old.CreatedAt
	if status, err := h.checkAgainstBox(r, a.box.ID, e, old.ID); err != nil {
		response.Error(w, status, err.Error())
		return
	}
	uid := middleware.UserID(r)
	e.UpdatedBy = &uid
	if err := h.Cash.UpdateEntry(r.Context(), &e); err != nil {
		response.Error(w, http.StatusInternalServerError, "Speichern fehlgeschlagen")
		return
	}
	logAudit(h.Audit, r.Context(), audit.Entry{
		Action: audit.ActionUpdate, EntityType: audit.EntityCashEntry, EntityID: auditID(e.ID), Summary: cashEntryAudit(&e),
	})
	response.JSON(w, http.StatusOK, e)
}

func (h *GroupCashHandler) DeleteEntry(w http.ResponseWriter, r *http.Request) {
	a := h.editAccess(w, r)
	if a == nil {
		return
	}
	e := h.entryOfBox(w, r, a)
	if e == nil {
		return
	}
	if err := h.Cash.DeleteEntry(r.Context(), e.ID); err != nil {
		response.Error(w, http.StatusInternalServerError, "Löschen fehlgeschlagen")
		return
	}
	logAudit(h.Audit, r.Context(), audit.Entry{
		Action: audit.ActionDelete, EntityType: audit.EntityCashEntry, EntityID: auditID(e.ID), Summary: cashEntryAudit(e),
	})
	w.WriteHeader(http.StatusNoContent)
}

// detectReceiptType returns the media type of an allowed receipt file (PDF or photo), sniffed from content.
func detectReceiptType(data []byte) (string, bool) {
	ct := http.DetectContentType(data)
	switch ct {
	case "application/pdf", "image/jpeg", "image/png", "image/webp", "image/gif":
		return ct, true
	}
	// HEIC/HEIF (iPhone-Fotos) erkennt DetectContentType nicht.
	if len(data) >= 12 && string(data[4:8]) == "ftyp" {
		switch string(data[8:12]) {
		case "heic", "heix", "hevc", "heim", "heis", "mif1", "msf1":
			return "image/heic", true
		}
	}
	return "", false
}

func receiptFilename(name string) string {
	name = strings.TrimSpace(filepath.Base(strings.ReplaceAll(name, "\\", "/")))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == "/" {
		name = "Beleg"
	}
	if utf8.RuneCountInString(name) > 120 {
		name = string([]rune(name)[:120])
	}
	return name
}

func readReceipt(fh *multipart.FileHeader) ([]byte, error) {
	if fh.Size > maxReceiptBytes {
		return nil, fmt.Errorf("%s ist größer als %d MB", fh.Filename, maxReceiptBytes>>20)
	}
	f, err := fh.Open()
	if err != nil {
		return nil, fmt.Errorf("%s konnte nicht gelesen werden", fh.Filename)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxReceiptBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%s konnte nicht gelesen werden", fh.Filename)
	}
	if len(data) > maxReceiptBytes {
		return nil, fmt.Errorf("%s ist größer als %d MB", fh.Filename, maxReceiptBytes>>20)
	}
	return data, nil
}

// UploadReceipts attaches one or more files (multipart field "file", repeatable) to an entry.
func (h *GroupCashHandler) UploadReceipts(w http.ResponseWriter, r *http.Request) {
	a := h.editAccess(w, r)
	if a == nil {
		return
	}
	e := h.entryOfBox(w, r, a)
	if e == nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxReceiptUploadBytes)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		response.Error(w, http.StatusBadRequest, "Upload zu groß oder ungültig")
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	files := r.MultipartForm.File["file"]
	if len(files) == 0 {
		response.Error(w, http.StatusBadRequest, "Bitte mindestens eine Datei auswählen")
		return
	}
	if len(files) > maxReceiptsPerUpload {
		response.Error(w, http.StatusBadRequest, fmt.Sprintf("Höchstens %d Dateien auf einmal", maxReceiptsPerUpload))
		return
	}
	type upload struct {
		name, ct string
		data     []byte
	}
	uploads := make([]upload, 0, len(files))
	for _, fh := range files {
		data, err := readReceipt(fh)
		if err != nil {
			response.Error(w, http.StatusBadRequest, err.Error())
			return
		}
		ct, ok := detectReceiptType(data)
		if !ok {
			response.Error(w, http.StatusBadRequest, fmt.Sprintf("%s ist weder PDF noch Foto", fh.Filename))
			return
		}
		uploads = append(uploads, upload{name: receiptFilename(fh.Filename), ct: ct, data: data})
	}
	uid := middleware.UserID(r)
	out := make([]model.CashReceipt, 0, len(uploads))
	for _, u := range uploads {
		rc := &model.CashReceipt{EntryID: e.ID, Filename: u.name, ContentType: u.ct, UploadedBy: &uid}
		if err := h.Cash.CreateReceipt(r.Context(), rc, u.data); err != nil {
			response.Error(w, http.StatusInternalServerError, "Beleg konnte nicht gespeichert werden")
			return
		}
		logAudit(h.Audit, r.Context(), audit.Entry{
			Action: audit.ActionCreate, EntityType: audit.EntityCashReceipt, EntityID: auditID(rc.ID),
			Summary: audit.JSONSummary(map[string]any{"entry_id": e.ID, "filename": rc.Filename, "size_bytes": rc.SizeBytes}),
		})
		out = append(out, *rc)
	}
	response.JSON(w, http.StatusCreated, map[string]any{"receipts": out})
}

// receiptOfBox loads URL param {receiptId} and checks it belongs to an entry of the box.
func (h *GroupCashHandler) receiptOfBox(w http.ResponseWriter, r *http.Request, a *cashAccess) *model.CashReceipt {
	id, err := strconv.Atoi(chi.URLParam(r, "receiptId"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid id")
		return nil
	}
	rc, err := h.Cash.GetReceipt(r.Context(), id)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return nil
	}
	if rc != nil {
		if e, err := h.Cash.GetEntry(r.Context(), rc.EntryID); err == nil && e != nil && e.BoxID == a.box.ID {
			return rc
		}
	}
	response.Error(w, http.StatusNotFound, "Beleg nicht gefunden")
	return nil
}

func (h *GroupCashHandler) GetReceipt(w http.ResponseWriter, r *http.Request) {
	a := h.access(w, r)
	if a == nil {
		return
	}
	rc := h.receiptOfBox(w, r, a)
	if rc == nil {
		return
	}
	data, err := h.Cash.ReceiptData(r.Context(), rc.ID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	w.Header().Set("Content-Type", rc.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Content-Disposition", "inline; filename*=UTF-8''"+url.PathEscape(rc.Filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (h *GroupCashHandler) DeleteReceipt(w http.ResponseWriter, r *http.Request) {
	a := h.editAccess(w, r)
	if a == nil {
		return
	}
	rc := h.receiptOfBox(w, r, a)
	if rc == nil {
		return
	}
	if err := h.Cash.DeleteReceipt(r.Context(), rc.ID); err != nil {
		response.Error(w, http.StatusInternalServerError, "Löschen fehlgeschlagen")
		return
	}
	logAudit(h.Audit, r.Context(), audit.Entry{
		Action: audit.ActionDelete, EntityType: audit.EntityCashReceipt, EntityID: auditID(rc.ID),
		Summary: audit.JSONSummary(map[string]any{"entry_id": rc.EntryID, "filename": rc.Filename}),
	})
	w.WriteHeader(http.StatusNoContent)
}

// Export returns the ledger (Kassenbuch) of one year as csv, pdf, or zip (PDF, CSV and all receipts).
func (h *GroupCashHandler) Export(w http.ResponseWriter, r *http.Request) {
	a := h.access(w, r)
	if a == nil {
		return
	}
	now := h.now()
	year := now.Year()
	if q := r.URL.Query().Get("year"); q != "" {
		y, err := strconv.Atoi(q)
		if err != nil || y < 2000 || y > 2100 {
			response.Error(w, http.StatusBadRequest, "invalid year")
			return
		}
		year = y
	}
	format := r.URL.Query().Get("format")
	if format != "csv" && format != "pdf" && format != "zip" {
		response.Error(w, http.StatusBadRequest, "format must be csv, pdf or zip")
		return
	}
	sum, b, err := h.summary(r, a.box.ID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	receipts, err := h.Cash.ListReceipts(r.Context(), a.box.ID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "query failed")
		return
	}
	l := groupcash.BuildLedger(a.box.Name, year, b.opening, b.entries, receipts, sum)
	base := fmt.Sprintf("Kassenbuch_%s_%d", receiptFilename(a.box.Name), year)
	disposition := func(ext string) string {
		name := base + "." + ext
		return fmt.Sprintf(`attachment; filename="kassenbuch-%d.%s"; filename*=UTF-8''%s`, year, ext, url.PathEscape(name))
	}

	switch format {
	case "csv":
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", disposition("csv"))
		_ = l.WriteCSV(w, false)
	case "pdf":
		pdf, err := l.PDF(now)
		if err != nil {
			response.Error(w, http.StatusInternalServerError, "PDF konnte nicht erstellt werden")
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", disposition("pdf"))
		_, _ = w.Write(pdf)
	case "zip":
		pdf, err := l.PDF(now)
		if err != nil {
			response.Error(w, http.StatusInternalServerError, "PDF konnte nicht erstellt werden")
			return
		}
		var csvBuf bytes.Buffer
		_ = l.WriteCSV(&csvBuf, true)
		var zipBuf bytes.Buffer
		zw := zip.NewWriter(&zipBuf)
		add := func(name string, data []byte) error {
			f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: now})
			if err != nil {
				return err
			}
			_, err = f.Write(data)
			return err
		}
		if err := add(base+".pdf", pdf); err != nil {
			response.Error(w, http.StatusInternalServerError, "ZIP konnte nicht erstellt werden")
			return
		}
		if err := add(base+".csv", csvBuf.Bytes()); err != nil {
			response.Error(w, http.StatusInternalServerError, "ZIP konnte nicht erstellt werden")
			return
		}
		for _, row := range l.Rows {
			for i, rc := range row.Receipts {
				data, err := h.Cash.ReceiptData(r.Context(), rc.ID)
				if err == nil {
					err = add("Belege/"+groupcash.ReceiptName(row, i), data)
				}
				if err != nil {
					response.Error(w, http.StatusInternalServerError, "ZIP konnte nicht erstellt werden")
					return
				}
			}
		}
		if err := zw.Close(); err != nil {
			response.Error(w, http.StatusInternalServerError, "ZIP konnte nicht erstellt werden")
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", disposition("zip"))
		w.Header().Set("Content-Length", strconv.Itoa(zipBuf.Len()))
		_, _ = w.Write(zipBuf.Bytes())
	}
}
