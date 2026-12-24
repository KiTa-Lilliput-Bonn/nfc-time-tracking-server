package model

import "time"

type Role string

const (
	RoleUser       Role = "user"
	RoleLeitung    Role = "leitung"
	RoleSuperadmin Role = "superadmin"
)

type User struct {
	ID                 int       `json:"id"`
	Username           string    `json:"username"`
	PasswordHash       string    `json:"-"`
	DisplayName        string    `json:"display_name"`
	// GroupID: höchstens eine Gruppe pro Benutzer; nil = keiner Gruppe zugeordnet.
	GroupID *int `json:"group_id,omitempty"`
	Role               Role      `json:"role"`
	Active             bool      `json:"active"`
	MustChangePassword bool      `json:"must_change_password"`
	// DefaultTeamMeetingParticipant: bei false nicht per „Alle“/Gruppe/Excel-Import vorausgewählt.
	DefaultTeamMeetingParticipant bool `json:"default_team_meeting_participant"`
	// OpeningHoursBalance: Stundensaldo aus Alt-/Fremdsystem, wird fürs Jahr mit Ist−Soll addiert.
	OpeningHoursBalance float64 `json:"opening_hours_balance"`
	// OpeningVacationDays: Urlaub-Startwert (Tage), addiert zu Anspruch − genommen.
	OpeningVacationDays float64 `json:"opening_vacation_days"`
	// SSOSubject: feste Kennung ("sub") beim Identity Provider; leer = nicht mit SSO verknüpft.
	SSOSubject string `json:"-"`
	// SSOLinked wird beim Laden aus SSOSubject abgeleitet (für die Verwaltung).
	SSOLinked          bool      `json:"sso_linked"`
	// SessionVersion: wird bei Passwortwechsel/-reset und SSO-Trennung erhöht; ältere Tokens werden ungültig.
	SessionVersion int `json:"-"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// RoleMayHaveNFCTag reports whether a user with this role may be assigned an NFC tag
// (employees and Leitung; not superadmin).
func RoleMayHaveNFCTag(role Role) bool {
	return role == RoleUser || role == RoleLeitung
}

// ActorMayManageUser reports whether actorRole may perform management actions on target
// (employee PATCH, time corrections, schedules for that user, etc.).
// Only superadmin may manage accounts whose role is RoleSuperadmin.
func ActorMayManageUser(actorRole string, target *User) bool {
	if target == nil {
		return false
	}
	if target.Role == RoleSuperadmin {
		return actorRole == string(RoleSuperadmin)
	}
	return true
}

// ActorMayResetCredentials: Passwort zurücksetzen und SSO trennen. Strenger als ActorMayManageUser,
// weil das neue Passwort eine Anmeldung als diese Person erlaubt: Leitungskonten darf nur ein
// Superadmin zurücksetzen (oder die Person selbst).
func ActorMayResetCredentials(actorRole string, actorUserID int, target *User) bool {
	if !ActorMayManageUser(actorRole, target) {
		return false
	}
	if target.Role == RoleLeitung && actorRole != string(RoleSuperadmin) {
		return target.ID == actorUserID
	}
	return true
}
