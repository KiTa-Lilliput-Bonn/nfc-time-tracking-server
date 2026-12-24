package auth

import (
	"strings"
	"sync"
	"time"
)

// Sperre pro Benutzername: ergänzt die Login-Bremse pro IP, damit verteilte Versuche
// gegen ein einzelnes Konto nicht unbegrenzt weiterlaufen.
const (
	LockoutMaxFailures = 10
	LockoutWindow      = 15 * time.Minute
	LockoutDuration    = 15 * time.Minute
)

type lockoutEntry struct {
	failures    int
	firstFail   time.Time
	lockedUntil time.Time
}

// LoginGuard zählt Fehlversuche je Benutzername (nur im Speicher; ein Neustart setzt zurück).
type LoginGuard struct {
	mu  sync.Mutex
	m   map[string]*lockoutEntry
	now func() time.Time
}

func NewLoginGuard() *LoginGuard {
	return &LoginGuard{m: map[string]*lockoutEntry{}, now: time.Now}
}

func lockoutKey(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// Locked liefert, ob das Konto gerade gesperrt ist, und wie lange noch.
func (g *LoginGuard) Locked(username string) (bool, time.Duration) {
	if g == nil {
		return false, 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	e := g.m[lockoutKey(username)]
	if e == nil {
		return false, 0
	}
	if d := e.lockedUntil.Sub(g.now()); d > 0 {
		return true, d
	}
	return false, 0
}

// Fail zählt einen Fehlversuch. Liefert true, wenn das Konto dadurch gesperrt wurde.
func (g *LoginGuard) Fail(username string) bool {
	if g == nil {
		return false
	}
	now := g.now()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneLocked(now)
	k := lockoutKey(username)
	e := g.m[k]
	if e == nil || now.Sub(e.firstFail) > LockoutWindow {
		e = &lockoutEntry{firstFail: now}
		g.m[k] = e
	}
	e.failures++
	if e.failures >= LockoutMaxFailures {
		e.lockedUntil = now.Add(LockoutDuration)
		e.failures = 0
		e.firstFail = now
		return true
	}
	return false
}

// Success setzt den Zähler nach erfolgreicher Anmeldung zurück.
func (g *LoginGuard) Success(username string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.m, lockoutKey(username))
}

// pruneLocked entfernt alte Einträge, damit die Tabelle bei vielen erfundenen Namen nicht wächst.
func (g *LoginGuard) pruneLocked(now time.Time) {
	if len(g.m) < 1000 {
		return
	}
	for k, e := range g.m {
		if now.After(e.lockedUntil) && now.Sub(e.firstFail) > LockoutWindow {
			delete(g.m, k)
		}
	}
}
