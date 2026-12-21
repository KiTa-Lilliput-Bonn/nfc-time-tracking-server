package childsick

import (
	"testing"

	"nfc-time-tracking-server/internal/model"
)

func TestEntitlementDefaults(t *testing.T) {
	cases := []struct {
		year     int
		children int
		single   bool
		want     float64
	}{
		{2026, 1, false, 15},
		{2026, 2, false, 30},
		{2026, 3, false, 35},
		{2026, 1, true, 30},
		{2026, 3, true, 70},
		{2027, 1, false, 10},
		{2027, 3, false, 25},
		{2027, 2, true, 40},
		{2027, 3, true, 50},
		{2023, 1, false, 15}, // vor der ersten Regel gilt die erste
		{2026, 0, false, 0},
	}
	for _, c := range cases {
		got := Entitlement(RuleForYear(DefaultRules, c.year), c.children, c.single)
		if got != c.want {
			t.Errorf("%d %d %v: got %v want %v", c.year, c.children, c.single, got, c.want)
		}
	}
}

func TestBuildUsesLatestProfileAndCountsHalfDays(t *testing.T) {
	profiles := []model.ChildSickProfile{{Year: 2025, Children: 1}, {Year: 2026, Children: 2}, {Year: 2028, Children: 3}}
	abs := []model.Absence{
		{AbsenceDate: "2026-03-02", AbsenceType: model.AbsenceChildSick},
		{AbsenceDate: "2026-03-03", AbsenceType: model.AbsenceChildSick, HalfDay: true},
		{AbsenceDate: "2026-03-04", AbsenceType: model.AbsenceSick},
	}
	b := Build(DefaultRules, profiles, abs, 2026)
	if b.Children != 2 || b.ProfileYear != 2026 || b.Entitlement != 30 || b.Taken != 1.5 || b.Remaining != 28.5 || len(b.Dates) != 2 {
		t.Fatalf("unexpected %+v", b)
	}
	b = Build(DefaultRules, profiles, nil, 2027)
	if b.Children != 2 || b.ProfileYear != 2026 || b.Entitlement != 20 {
		t.Fatalf("2027 carries 2026 profile: %+v", b)
	}
	b = Build(DefaultRules, nil, nil, 2026)
	if b.ProfileYear != 0 || b.Entitlement != 0 {
		t.Fatalf("no profile: %+v", b)
	}
}

func TestValidateRules(t *testing.T) {
	if _, err := ValidateRules(nil); err == nil {
		t.Fatal("empty must fail")
	}
	if _, err := ValidateRules([]model.ChildSickRule{{FromYear: 2026}, {FromYear: 2026}}); err == nil {
		t.Fatal("duplicate year must fail")
	}
	if _, err := ValidateRules([]model.ChildSickRule{{FromYear: 2026, DaysPerChild: -1}}); err == nil {
		t.Fatal("negative must fail")
	}
	r, err := ValidateRules([]model.ChildSickRule{{FromYear: 2027, DaysPerChild: 10}, {FromYear: 2024, DaysPerChild: 15}})
	if err != nil || r[0].FromYear != 2024 {
		t.Fatalf("sort: %v %+v", err, r)
	}
}
