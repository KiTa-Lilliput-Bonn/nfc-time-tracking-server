// Package childsick rechnet Kinderkrankentage (§ 45 SGB V): Anspruch je Kalenderjahr aus den
// einstellbaren gesetzlichen Werten und den Angaben der Person (Kinder unter 12, alleinerziehend),
// genommen = eingetragene Abwesenheiten „Kind krank“ im Jahr.
//
// Der Anspruch besteht je Kind; die App rechnet ihn zusammengefasst (Kinder × Tage, höchstens die
// Obergrenze). Tage, die beim anderen Elternteil oder einem anderen Arbeitgeber genommen wurden,
// kennt die App nicht.
package childsick

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"nfc-time-tracking-server/internal/model"
	"nfc-time-tracking-server/internal/store"
)

// SettingRules ist der Settings-Schlüssel für die gesetzlichen Werte (JSON-Liste von ChildSickRule).
const SettingRules = "child_sick_rules"

// DefaultRules: 2024–2026 befristet 15 Tage je Kind, höchstens 35 (alleinerziehend 30 / 70);
// ab 2027 wieder die Dauerregel 10 / 25 (alleinerziehend 20 / 50), solange der Gesetzgeber nichts ändert.
var DefaultRules = []model.ChildSickRule{
	{FromYear: 2024, DaysPerChild: 15, MaxDays: 35, DaysPerChildSingle: 30, MaxDaysSingle: 70},
	{FromYear: 2027, DaysPerChild: 10, MaxDays: 25, DaysPerChildSingle: 20, MaxDaysSingle: 50},
}

const maxDays = 366

// ValidateRules prüft die Regeln und sortiert sie nach Jahr.
func ValidateRules(rules []model.ChildSickRule) ([]model.ChildSickRule, error) {
	if len(rules) == 0 {
		return nil, errors.New("Bitte mindestens eine Regel angeben.")
	}
	out := append([]model.ChildSickRule(nil), rules...)
	sort.Slice(out, func(i, j int) bool { return out[i].FromYear < out[j].FromYear })
	for i, r := range out {
		if r.FromYear < 2000 || r.FromYear > 2100 {
			return nil, fmt.Errorf("Ungültiges Jahr %d.", r.FromYear)
		}
		if i > 0 && out[i-1].FromYear == r.FromYear {
			return nil, fmt.Errorf("Für %d gibt es zwei Regeln.", r.FromYear)
		}
		for _, v := range []float64{r.DaysPerChild, r.MaxDays, r.DaysPerChildSingle, r.MaxDaysSingle} {
			if v < 0 || v > maxDays || math.IsNaN(v) {
				return nil, fmt.Errorf("Die Tage für %d müssen zwischen 0 und %d liegen.", r.FromYear, maxDays)
			}
		}
	}
	return out, nil
}

// ReadRules liest die Regeln; fehlen sie oder sind sie ungültig, gelten DefaultRules.
func ReadRules(ctx context.Context, s store.SettingsStore) []model.ChildSickRule {
	if s == nil {
		return DefaultRules
	}
	v, err := s.Get(ctx, SettingRules)
	if err != nil || strings.TrimSpace(v) == "" {
		return DefaultRules
	}
	var rules []model.ChildSickRule
	if err := json.Unmarshal([]byte(v), &rules); err != nil {
		return DefaultRules
	}
	rules, err = ValidateRules(rules)
	if err != nil {
		return DefaultRules
	}
	return rules
}

// SaveRules speichert gültige Regeln.
func SaveRules(ctx context.Context, s store.SettingsStore, rules []model.ChildSickRule) ([]model.ChildSickRule, error) {
	rules, err := ValidateRules(rules)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(rules)
	if err != nil {
		return nil, err
	}
	if err := s.Set(ctx, SettingRules, string(b)); err != nil {
		return nil, err
	}
	return rules, nil
}

// RuleForYear liefert die Regel mit dem größten FromYear <= year (vor der ersten Regel: die erste).
func RuleForYear(rules []model.ChildSickRule, year int) model.ChildSickRule {
	if len(rules) == 0 {
		rules = DefaultRules
	}
	best := rules[0]
	for _, r := range rules {
		if r.FromYear <= year && r.FromYear >= best.FromYear {
			best = r
		}
	}
	return best
}

// ProfileForYear liefert die Angaben mit dem größten Year <= year; ok=false, wenn keine gelten.
func ProfileForYear(profiles []model.ChildSickProfile, year int) (model.ChildSickProfile, bool) {
	var best model.ChildSickProfile
	ok := false
	for _, p := range profiles {
		if p.Year <= year && (!ok || p.Year > best.Year) {
			best, ok = p, true
		}
	}
	return best, ok
}

// Entitlement: Kinder × Tage je Kind, höchstens die Obergrenze.
func Entitlement(rule model.ChildSickRule, children int, singleParent bool) float64 {
	if children <= 0 {
		return 0
	}
	per, max := rule.DaysPerChild, rule.MaxDays
	if singleParent {
		per, max = rule.DaysPerChildSingle, rule.MaxDaysSingle
	}
	return math.Min(float64(children)*per, max)
}

// SumDays zählt Kinderkrankentage (halber Tag = 0,5).
func SumDays(absences []model.Absence) (float64, []string) {
	var d float64
	dates := []string{}
	for _, a := range absences {
		if a.AbsenceType != model.AbsenceChildSick {
			continue
		}
		if a.HalfDay {
			d += 0.5
		} else {
			d++
		}
		dates = append(dates, model.NormCalendarDate(a.AbsenceDate))
	}
	sort.Strings(dates)
	return d, dates
}

// Compute rechnet die Kinderkrankentage von userID im Kalenderjahr year.
func Compute(ctx context.Context, cs store.ChildSickStore, absences store.AbsenceStore, settings store.SettingsStore, userID, year int) (*model.ChildSickBalance, error) {
	profiles, err := cs.ListProfiles(ctx, userID)
	if err != nil {
		return nil, err
	}
	abs, err := absences.ListByUserDateRange(ctx, userID, fmt.Sprintf("%04d-01-01", year), fmt.Sprintf("%04d-12-31", year))
	if err != nil {
		return nil, err
	}
	return Build(ReadRules(ctx, settings), profiles, abs, year), nil
}

// Build rechnet aus bereits geladenen Daten.
func Build(rules []model.ChildSickRule, profiles []model.ChildSickProfile, yearAbsences []model.Absence, year int) *model.ChildSickBalance {
	rule := RuleForYear(rules, year)
	b := &model.ChildSickBalance{Year: year, Rule: rule}
	if p, ok := ProfileForYear(profiles, year); ok {
		b.Children, b.SingleParent, b.ProfileYear = p.Children, p.SingleParent, p.Year
	}
	b.Entitlement = Entitlement(rule, b.Children, b.SingleParent)
	b.Taken, b.Dates = SumDays(yearAbsences)
	b.Remaining = b.Entitlement - b.Taken
	return b
}
