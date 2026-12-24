package auth

import (
	"testing"
	"time"
)

func TestLoginGuard_LockIsPerIPAndAccountOnlySlowsDown(t *testing.T) {
	g := NewLoginGuard()
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return now }

	for i := 0; i < LockoutMaxFailures-1; i++ {
		if g.Fail("Anna", "10.0.0.1") {
			t.Fatalf("locked too early at %d", i+1)
		}
	}
	if !g.Fail("anna", "10.0.0.1") {
		t.Fatal("expected lock after max failures from one IP")
	}
	if locked, _ := g.Locked("anna", "10.0.0.1"); !locked {
		t.Fatal("pair not locked")
	}
	if locked, _ := g.Locked("anna", "10.0.0.2"); locked {
		t.Fatal("other IP must not be locked")
	}
	if d := g.Delay("anna"); d != AccountDelayStep {
		t.Fatalf("delay after 10 account failures: got %v", d)
	}

	// Viele IPs: nie gesperrt, Verzögerung steigt bis zum Höchstwert.
	for i := 0; i < 100; i++ {
		g.Fail("anna", "172.16.0."+string(rune('a'+i%26)))
	}
	if d := g.Delay("anna"); d != AccountDelayMax {
		t.Fatalf("delay capped: got %v", d)
	}

	now = now.Add(LockoutDuration + time.Second)
	if locked, _ := g.Locked("anna", "10.0.0.1"); locked {
		t.Fatal("lock did not expire")
	}
	g.Success("anna", "10.0.0.2")
	if d := g.Delay("anna"); d != 0 {
		t.Fatalf("delay after success: got %v", d)
	}
}
