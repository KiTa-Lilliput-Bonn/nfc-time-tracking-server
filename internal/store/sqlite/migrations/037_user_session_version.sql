-- +goose Up
-- Sitzungsstand je Benutzer: Passwort ändern/zurücksetzen und SSO trennen erhöhen ihn,
-- ältere Tokens werden damit ungültig (wie bei Gruppenaccounts).
ALTER TABLE users ADD COLUMN session_version INTEGER NOT NULL DEFAULT 0;

-- +goose Down
SELECT 1;
