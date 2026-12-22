-- +goose Up
-- +goose NO TRANSACTION
-- Kinderkrankentage (§ 45 SGB V): eigene Abwesenheitsart „Kind krank“, eigener Antrag für Mitarbeitende
-- und je Person und Jahr die Angaben, aus denen sich der gesetzliche Anspruch ergibt.

PRAGMA foreign_keys=OFF;

CREATE TABLE absences_new (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id),
    absence_date DATE NOT NULL,
    absence_type TEXT NOT NULL CHECK(absence_type IN ('sick', 'vacation', 'other', 'compensation_day', 'child_sick')),
    half_day BOOLEAN NOT NULL DEFAULT 0,
    created_by INTEGER NOT NULL REFERENCES users(id),
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(user_id, absence_date)
);
INSERT INTO absences_new (id, user_id, absence_date, absence_type, half_day, created_by, created_at)
SELECT id, user_id, absence_date, absence_type, half_day, created_by, created_at FROM absences;
DROP TABLE absences;
ALTER TABLE absences_new RENAME TO absences;

CREATE TABLE change_requests_new (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL REFERENCES users(id),
  kind TEXT NOT NULL CHECK (kind IN ('time_correction', 'time_entry', 'vacation', 'child_sick')),
  status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'withdrawn')),
  work_period_id INTEGER REFERENCES work_periods(id),
  work_date TEXT NOT NULL DEFAULT '',
  original_in TEXT,
  original_out TEXT,
  punch_in TEXT,
  punch_out TEXT,
  date_from TEXT NOT NULL DEFAULT '',
  date_to TEXT NOT NULL DEFAULT '',
  half_day INTEGER NOT NULL DEFAULT 0,
  reason TEXT NOT NULL DEFAULT '',
  decided_by INTEGER REFERENCES users(id),
  decided_at TEXT,
  decision_comment TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
INSERT INTO change_requests_new SELECT * FROM change_requests;
DROP TABLE change_requests;
ALTER TABLE change_requests_new RENAME TO change_requests;
CREATE INDEX idx_change_requests_status ON change_requests(status, created_at);
CREATE INDEX idx_change_requests_user ON change_requests(user_id, created_at);

PRAGMA foreign_keys=ON;

-- Angaben je Person ab einem Jahr (gelten bis zur nächsten Zeile): Kinder unter 12 und alleinerziehend.
CREATE TABLE child_sick_profiles (
  user_id INTEGER NOT NULL REFERENCES users(id),
  year INTEGER NOT NULL,
  children INTEGER NOT NULL DEFAULT 0 CHECK (children >= 0),
  single_parent INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL DEFAULT (datetime('now')),
  PRIMARY KEY (user_id, year)
);

-- +goose Down
-- +goose NO TRANSACTION
DROP TABLE IF EXISTS child_sick_profiles;
UPDATE absences SET absence_type = 'other' WHERE absence_type = 'child_sick';
DELETE FROM change_requests WHERE kind = 'child_sick';
