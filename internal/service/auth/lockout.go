package auth

import (
	"strings"
	"sync"
	"time"
)

// Schutz gegen Passwort-Raten, ohne dass Fremde ein Konto aussperren können:
//   - Sperre nur für die Kombination aus Benutzername und Client-IP. Von einem anderen Gerät
//     kann sich die Person weiter anmelden.
//   - Kommen viele Fehlversuche für ein Konto von verschiedenen IPs, wird jeder weitere
//     Versuch für dieses Konto nur kurz verzögert (AccountDelay), nicht gesperrt.
const (
	LockoutMaxFailures = 10
	LockoutWindow      = 15 * time.Minute
	LockoutDuration    = 15 * time.Minute

	// AccountSlowdownAfter: ab so vielen Fehlversuchen im Fenster (alle IPs) wird verzögert.
	AccountSlowdownAfter = 10
	// AccountDelayStep je weitere 10 Fehlversuche, höchstens AccountDelayMax.
	AccountDelayStep = 1 * time.Second
	AccountDelayMax  = 5 * time.Second
)

type failWindow struct {
	failures    int
	firstFail   time.Time
	lockedUntil time.Time
}

func (w *failWindow) expired(now time.Time) bool {
	return now.After(w.lockedUntil) && now.Sub(w.firstFail) > LockoutWindow
}

// LoginGuard zählt Fehlversuche (nur im Speicher; ein Neustart setzt zurück).
type LoginGuard struct {
	mu       sync.Mutex
	pairs    map[string]*failWindow // Benutzername + IP
	accounts map[string]*failWindow // Benutzername, alle IPs
	now      func() time.Time
}

func NewLoginGuard() *LoginGuard {
	return &LoginGuard{pairs: map[string]*failWindow{}, accounts: map[string]*failWindow{}, now: time.Now}
}

func accountKey(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

func pairKey(username, ip string) string {
	return accountKey(username) + "\x00" + strings.TrimSpace(ip)
}

// Locked liefert, ob Benutzername + IP gerade gesperrt sind, und wie lange noch.
func (g *LoginGuard) Locked(username, ip string) (bool, time.Duration) {
	if g == nil {
		return false, 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	e := g.pairs[pairKey(username, ip)]
	if e == nil {
		return false, 0
	}
	if d := e.lockedUntil.Sub(g.now()); d > 0 {
		return true, d
	}
	return false, 0
}

// Delay liefert die Verzögerung für einen Anmeldeversuch auf dieses Konto
// (0, solange es kontoweit nicht auffällig viele Fehlversuche gab).
func (g *LoginGuard) Delay(username string) time.Duration {
	if g == nil {
		return 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	e := g.accounts[accountKey(username)]
	if e == nil || g.now().Sub(e.firstFail) > LockoutWindow || e.failures < AccountSlowdownAfter {
		return 0
	}
	d := time.Duration(1+(e.failures-AccountSlowdownAfter)/10) * AccountDelayStep
	if d > AccountDelayMax {
		d = AccountDelayMax
	}
	return d
}

func bump(m map[string]*failWindow, k string, now time.Time) *failWindow {
	e := m[k]
	if e == nil || now.Sub(e.firstFail) > LockoutWindow {
		e = &failWindow{firstFail: now, lockedUntil: e.lockedUntilOrZero()}
		m[k] = e
	}
	e.failures++
	return e
}

func (w *failWindow) lockedUntilOrZero() time.Time {
	if w == nil {
		return time.Time{}
	}
	return w.lockedUntil
}

// Fail zählt einen Fehlversuch. Liefert true, wenn Benutzername + IP dadurch gesperrt wurden.
func (g *LoginGuard) Fail(username, ip string) bool {
	if g == nil {
		return false
	}
	now := g.now()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneLocked(now)
	bump(g.accounts, accountKey(username), now)
	e := bump(g.pairs, pairKey(username, ip), now)
	if e.failures >= LockoutMaxFailures {
		e.lockedUntil = now.Add(LockoutDuration)
		e.failures = 0
		e.firstFail = now
		return true
	}
	return false
}

// Success setzt nach erfolgreicher Anmeldung die Zähler für das Konto zurück.
func (g *LoginGuard) Success(username, ip string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.pairs, pairKey(username, ip))
	delete(g.accounts, accountKey(username))
}

// pruneLocked entfernt alte Einträge, damit die Tabellen bei vielen erfundenen Namen nicht wachsen.
func (g *LoginGuard) pruneLocked(now time.Time) {
	for _, m := range []map[string]*failWindow{g.pairs, g.accounts} {
		if len(m) < 1000 {
			continue
		}
		for k, e := range m {
			if e.expired(now) {
				delete(m, k)
			}
		}
	}
}
