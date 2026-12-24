package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type Claims struct {
	UserID   int    `json:"user_id"`
	Username string `json:"username"`
	Role     string `json:"role"`
	// GroupAccountID ist bei Tokens eines Gruppenaccounts gesetzt (UserID ist dann 0).
	GroupAccountID int `json:"group_account_id,omitempty"`
	// SessionVersion: Sitzungsstand des Kontos beim Anmelden. Passwort ändern oder zurücksetzen,
	// SSO trennen (Benutzer) bzw. Passwort neu setzen (Gruppenaccount) erhöht ihn und meldet so überall ab.
	SessionVersion int `json:"session_version,omitempty"`
	// LoginMethod: "password" oder "sso"; leer bei Tokens von vor dieser Änderung.
	LoginMethod string `json:"login_method,omitempty"`
	// LoginAt: Zeitpunkt der eigentlichen Anmeldung (Unix-Sekunden); bleibt beim Erneuern erhalten.
	LoginAt int64 `json:"login_at,omitempty"`
	// MustChangePassword wird bei jeder Anfrage aus der Datenbank übernommen (nicht im Token).
	MustChangePassword bool `json:"-"`
	jwt.RegisteredClaims
}

// IsGroupAccount ist true für Tokens eines Gruppenaccounts.
func (c *Claims) IsGroupAccount() bool {
	return c.GroupAccountID != 0
}

// GroupTokenExpiry: Gruppengeräte (Tablet im Flur) bleiben länger angemeldet; das Frontend
// erneuert das Token bei jedem Start. Abmelden erzwingt die Leitung über „Passwort neu setzen“.
const GroupTokenExpiry = 30 * 24 * time.Hour

type Service struct {
	jwtSecret   []byte
	expiryHours int
	lookup      UserLookup
	groupLookup GroupAccountLookup
}

// GroupAccountLookup liefert den aktuellen Stand eines Gruppenaccounts (aktiv, Sitzungsstand).
type GroupAccountLookup func(ctx context.Context, id int) (active bool, sessionVersion int, err error)

// SetGroupAccountLookup aktiviert Tokens von Gruppenaccounts. Ohne Lookup werden sie abgewiesen.
func (s *Service) SetGroupAccountLookup(f GroupAccountLookup) {
	s.groupLookup = f
}

// Anmeldewege für Claims.LoginMethod.
const (
	LoginMethodPassword = "password"
	LoginMethodSSO      = "sso"
)

// MaxUserSessionAge: so lange nach der Anmeldung darf ein Benutzer-Token höchstens erneuert werden.
const MaxUserSessionAge = 7 * 24 * time.Hour

// UserState ist der aktuelle Stand eines Benutzers aus der Datenbank.
type UserState struct {
	Active             bool
	Role               string
	SessionVersion     int
	MustChangePassword bool
}

// UserLookup liefert den aktuellen Stand eines Benutzers aus der Datenbank.
type UserLookup func(ctx context.Context, userID int) (UserState, error)

// SetUserLookup aktiviert die Prüfung jedes Tokens gegen den aktuellen Benutzerstand:
// deaktivierte oder gelöschte Konten werden sofort abgewiesen, Rollenänderungen
// greifen sofort statt erst nach Ablauf des Tokens.
func (s *Service) SetUserLookup(f UserLookup) {
	s.lookup = f
}

// ErrUserInactive: Token gültig, aber das Konto ist deaktiviert oder existiert nicht mehr.
var ErrUserInactive = errors.New("user inactive")

// CurrentClaims gleicht die Claims mit dem aktuellen Benutzerstand ab (falls ein
// UserLookup gesetzt ist) und übernimmt die aktuelle Rolle.
func (s *Service) CurrentClaims(ctx context.Context, c *Claims) (*Claims, error) {
	if c.IsGroupAccount() {
		if s.groupLookup == nil {
			return nil, ErrUserInactive
		}
		active, version, err := s.groupLookup(ctx, c.GroupAccountID)
		if err != nil || !active || version != c.SessionVersion {
			return nil, ErrUserInactive
		}
		out := *c
		out.UserID = 0
		out.Role = groupRole
		return &out, nil
	}
	if s.lookup == nil {
		return c, nil
	}
	st, err := s.lookup(ctx, c.UserID)
	if err != nil || !st.Active || st.SessionVersion != c.SessionVersion {
		return nil, ErrUserInactive
	}
	out := *c
	out.Role = st.Role
	out.MustChangePassword = st.MustChangePassword
	return &out, nil
}

func New(jwtSecret string, expiryHours int) *Service {
	return &Service{
		jwtSecret:   []byte(jwtSecret),
		expiryHours: expiryHours,
	}
}

// ExpirySeconds returns access token lifetime in seconds.
func (s *Service) ExpirySeconds() int {
	if s.expiryHours <= 0 {
		return 8 * 3600
	}
	return s.expiryHours * 3600
}

func (s *Service) HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func (s *Service) CheckPassword(password, hash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// dummyHash dient für gleich lange Antwortzeiten bei unbekannten Benutzernamen.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("nfc-dummy-password-for-timing"), bcrypt.DefaultCost)

// SpendPasswordCheck rechnet einen Passwortvergleich ohne Ergebnis, damit ein unbekannter
// Benutzername nicht an der kürzeren Antwortzeit erkennbar ist.
func (s *Service) SpendPasswordCheck(password string) {
	_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
}

// TokenParams beschreibt ein Benutzer-Token.
type TokenParams struct {
	UserID         int
	Username       string
	Role           string
	SessionVersion int
	LoginMethod    string
	// LoginAt: Zeitpunkt der Anmeldung; zero = jetzt.
	LoginAt time.Time
}

// IssueToken stellt ein Benutzer-Token mit Sitzungsstand 0 und ohne Anmeldeweg aus (Tests, Altaufrufe).
func (s *Service) IssueToken(userID int, username, role string) (string, error) {
	return s.IssueUserToken(TokenParams{UserID: userID, Username: username, Role: role})
}

// IssueUserToken stellt ein Benutzer-Token aus.
func (s *Service) IssueUserToken(p TokenParams) (string, error) {
	now := time.Now()
	loginAt := p.LoginAt
	if loginAt.IsZero() {
		loginAt = now
	}
	claims := &Claims{
		UserID:         p.UserID,
		Username:       p.Username,
		Role:           p.Role,
		SessionVersion: p.SessionVersion,
		LoginMethod:    p.LoginMethod,
		LoginAt:        loginAt.Unix(),
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Duration(s.expiryHours) * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(now),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(s.jwtSecret)
}

// groupRole entspricht model.RoleGroupAccount (hier ohne Import, um Zyklen zu vermeiden).
const groupRole = "gruppe"

// IssueGroupToken stellt ein Token für einen Gruppenaccount aus.
func (s *Service) IssueGroupToken(groupAccountID int, username string, sessionVersion int) (string, error) {
	claims := &Claims{
		Username:       username,
		Role:           groupRole,
		GroupAccountID: groupAccountID,
		SessionVersion: sessionVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(GroupTokenExpiry)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(s.jwtSecret)
}

// LoginTime liefert den Anmeldezeitpunkt eines Tokens (bei alten Tokens: Ausstellungszeit).
func (c *Claims) LoginTime() time.Time {
	if c.LoginAt > 0 {
		return time.Unix(c.LoginAt, 0)
	}
	if c.IssuedAt != nil {
		return c.IssuedAt.Time
	}
	return time.Time{}
}

func (s *Service) VerifyToken(tokenStr string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return s.jwtSecret, nil
	})
	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, fmt.Errorf("invalid token")
	}
	return claims, nil
}

func GenerateRandomPassword(length int) string {
	const charset = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	result := make([]byte, length)
	for i := range result {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(charset))))
		result[i] = charset[n.Int64()]
	}
	return string(result)
}
