-- +goose Up
-- Kassen werden eigenständig: eigener Name und eigene Kassenwarte; die Gruppe ist nur noch eine optionale
-- Zuordnung (z. B. eine Vorschulkasse ohne eigene Gruppe). Bestehende Gruppenkassen behalten ihre ID, sodass
-- Buchungen, Belege, Anspruch, Anfangsbestand und Kassenwarte unverändert übernommen werden.
-- active = 0 blendet eine Kasse aus (ersetzt user_groups.has_cash_box); die Daten bleiben erhalten.
CREATE TABLE cash_boxes (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL UNIQUE COLLATE NOCASE,
  group_id INTEGER REFERENCES user_groups(id),
  active INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
  updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

INSERT INTO cash_boxes (id, name, group_id, active)
SELECT id, name, id, has_cash_box FROM user_groups
WHERE has_cash_box = 1 OR id IN (
  SELECT group_id FROM cash_keepers
  UNION SELECT group_id FROM cash_allowances
  UNION SELECT group_id FROM cash_openings
  UNION SELECT group_id FROM cash_entries
);

CREATE TABLE cash_keepers_new (
  box_id INTEGER NOT NULL REFERENCES cash_boxes(id),
  user_id INTEGER NOT NULL REFERENCES users(id),
  created_at TEXT NOT NULL,
  PRIMARY KEY (box_id, user_id)
);
INSERT INTO cash_keepers_new (box_id, user_id, created_at) SELECT group_id, user_id, created_at FROM cash_keepers;

CREATE TABLE cash_allowances_new (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  box_id INTEGER NOT NULL REFERENCES cash_boxes(id),
  valid_from TEXT NOT NULL,
  amount_cents INTEGER NOT NULL CHECK (amount_cents >= 0),
  created_by INTEGER REFERENCES users(id),
  created_at TEXT NOT NULL,
  UNIQUE (box_id, valid_from)
);
INSERT INTO cash_allowances_new (id, box_id, valid_from, amount_cents, created_by, created_at)
SELECT id, group_id, valid_from, amount_cents, created_by, created_at FROM cash_allowances;

CREATE TABLE cash_openings_new (
  box_id INTEGER PRIMARY KEY REFERENCES cash_boxes(id),
  opening_date TEXT NOT NULL,
  cash_cents INTEGER NOT NULL,
  savings_cents INTEGER NOT NULL,
  updated_by INTEGER REFERENCES users(id),
  updated_at TEXT NOT NULL
);
INSERT INTO cash_openings_new (box_id, opening_date, cash_cents, savings_cents, updated_by, updated_at)
SELECT group_id, opening_date, cash_cents, savings_cents, updated_by, updated_at FROM cash_openings;

CREATE TABLE cash_entries_new (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  box_id INTEGER NOT NULL REFERENCES cash_boxes(id),
  kind TEXT NOT NULL CHECK (kind IN ('expense', 'income')),
  source TEXT NOT NULL DEFAULT '' CHECK (source IN ('', 'allowance', 'savings', 'other')),
  for_month TEXT NOT NULL DEFAULT '',
  entry_date TEXT NOT NULL,
  amount_cents INTEGER NOT NULL CHECK (amount_cents > 0),
  description TEXT NOT NULL DEFAULT '',
  created_by INTEGER REFERENCES users(id),
  created_at TEXT NOT NULL,
  updated_by INTEGER REFERENCES users(id),
  updated_at TEXT NOT NULL
);
INSERT INTO cash_entries_new (id, box_id, kind, source, for_month, entry_date, amount_cents, description,
  created_by, created_at, updated_by, updated_at)
SELECT id, group_id, kind, source, for_month, entry_date, amount_cents, description,
  created_by, created_at, updated_by, updated_at FROM cash_entries;

-- Belege werden mit umgezogen, damit ihr Fremdschlüssel auf die neue Buchungstabelle zeigt.
CREATE TABLE cash_receipts_new (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  entry_id INTEGER NOT NULL REFERENCES cash_entries_new(id),
  filename TEXT NOT NULL,
  content_type TEXT NOT NULL,
  size_bytes INTEGER NOT NULL,
  data BLOB NOT NULL,
  uploaded_by INTEGER REFERENCES users(id),
  created_at TEXT NOT NULL
);
INSERT INTO cash_receipts_new (id, entry_id, filename, content_type, size_bytes, data, uploaded_by, created_at)
SELECT id, entry_id, filename, content_type, size_bytes, data, uploaded_by, created_at FROM cash_receipts;

DROP TABLE cash_receipts;
DROP TABLE cash_entries;
DROP TABLE cash_openings;
DROP TABLE cash_allowances;
DROP TABLE cash_keepers;

ALTER TABLE cash_keepers_new RENAME TO cash_keepers;
ALTER TABLE cash_allowances_new RENAME TO cash_allowances;
ALTER TABLE cash_openings_new RENAME TO cash_openings;
ALTER TABLE cash_entries_new RENAME TO cash_entries;
ALTER TABLE cash_receipts_new RENAME TO cash_receipts;

CREATE INDEX idx_cash_keepers_user ON cash_keepers(user_id);
CREATE INDEX idx_cash_entries_box ON cash_entries(box_id, entry_date);
CREATE INDEX idx_cash_receipts_entry ON cash_receipts(entry_id);

-- +goose Down
SELECT 1;
