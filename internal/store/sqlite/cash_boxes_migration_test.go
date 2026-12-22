package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
)

// Migration 036 macht aus Gruppenkassen eigenständige Kassen und übernimmt alle Daten mit derselben ID.
func TestMigration036_CashBoxesKeepData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("PRAGMA foreign_keys=ON"); err != nil {
		t.Fatal(err)
	}
	goose.SetBaseFS(migrations)
	if err := goose.SetDialect("sqlite3"); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpTo(raw, "migrations", 34); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, username, password_hash, display_name, role, active) VALUES (1, 'kw', 'x', 'Kassenwartin', 'user', 1)`,
		`INSERT INTO user_groups (id, name, has_cash_box) VALUES (1, 'Mäuse', 1), (2, 'Bären', 0), (3, 'Raupen', 0), (4, 'Igel', 0)`,
		`INSERT INTO cash_keepers (group_id, user_id, created_at) VALUES (1, 1, '2026-01-01')`,
		`INSERT INTO cash_allowances (group_id, valid_from, amount_cents, created_at) VALUES (1, '2026-01', 10000, '2026-01-01')`,
		`INSERT INTO cash_openings (group_id, opening_date, cash_cents, savings_cents, updated_at) VALUES (1, '2026-01-01', 500, 0, '2026-01-01')`,
		`INSERT INTO cash_entries (id, group_id, kind, source, entry_date, amount_cents, description, created_at, updated_at)
		 VALUES (7, 1, 'expense', '', '2026-02-01', 1200, 'Bastelmaterial', '2026-02-01', '2026-02-01'),
		        (8, 2, 'income', 'other', '2026-02-01', 300, 'Spende', '2026-02-01', '2026-02-01')`,
		`INSERT INTO cash_receipts (id, entry_id, filename, content_type, size_bytes, data, created_at) VALUES (3, 7, 'b.pdf', 'application/pdf', 4, X'25504446', '2026-02-01')`,
	} {
		if _, err := raw.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := goose.Up(raw, "migrations"); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	cash := NewGroupCashStore(db)
	boxes, err := cash.ListBoxes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Mäuse (eingeschaltet) und Bären (ausgeschaltet, aber mit Buchung); Raupen und Igel ohne Daten fallen weg.
	if len(boxes) != 2 {
		t.Fatalf("boxes: %+v", boxes)
	}
	byName := map[string]int{}
	for _, b := range boxes {
		byName[b.Name] = b.ID
		if b.GroupID == nil || *b.GroupID != b.ID {
			t.Fatalf("box %s must stay linked to its group: %+v", b.Name, b)
		}
		if want := b.Name == "Mäuse"; b.Active != want {
			t.Fatalf("box %s active=%v", b.Name, b.Active)
		}
	}
	if byName["Mäuse"] != 1 || byName["Bären"] != 2 {
		t.Fatalf("ids: %v", byName)
	}
	if ok, _ := cash.IsKeeper(ctx, 1, 1); !ok {
		t.Fatal("keeper lost")
	}
	if al, _ := cash.ListAllowances(ctx, 1); len(al) != 1 || al[0].AmountCents != 10000 {
		t.Fatalf("allowances: %+v", al)
	}
	if o, _ := cash.GetOpening(ctx, 1); o == nil || o.CashCents != 500 {
		t.Fatalf("opening: %+v", o)
	}
	if es, _ := cash.ListEntries(ctx, 1); len(es) != 1 || es[0].ID != 7 || es[0].BoxID != 1 {
		t.Fatalf("entries: %+v", es)
	}
	if rs, _ := cash.ListReceipts(ctx, 1); len(rs) != 1 || rs[0].ID != 3 {
		t.Fatalf("receipts: %+v", rs)
	}
	if data, _ := cash.ReceiptData(ctx, 3); string(data) != "%PDF" {
		t.Fatalf("receipt data: %q", data)
	}
	// Neue Buchungen und Belege funktionieren mit Fremdschlüsseln auf die umbenannten Tabellen.
	if err := cash.DeleteEntry(ctx, 7); err != nil {
		t.Fatal(err)
	}
	var fkErrors int
	if err := db.DB.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&fkErrors); err != nil {
		t.Fatal(err)
	}
	if fkErrors != 0 {
		t.Fatalf("foreign key errors: %d", fkErrors)
	}
	var sqlText string
	_ = db.DB.QueryRow(`SELECT sql FROM sqlite_master WHERE name = 'cash_receipts'`).Scan(&sqlText)
	if !strings.Contains(sqlText, `REFERENCES "cash_entries"`) && !strings.Contains(sqlText, "REFERENCES cash_entries") {
		t.Fatalf("receipts FK must point to cash_entries: %s", sqlText)
	}
}
