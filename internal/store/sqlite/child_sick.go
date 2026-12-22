package sqlite

import (
	"context"
	"fmt"

	"nfc-time-tracking-server/internal/model"
)

// ChildSickStore speichert die Angaben je Person und Jahr für Kinderkrankentage.
type ChildSickStore struct {
	db *DB
}

func NewChildSickStore(db *DB) *ChildSickStore {
	return &ChildSickStore{db: db}
}

func (s *ChildSickStore) ListProfiles(ctx context.Context, userID int) ([]model.ChildSickProfile, error) {
	rows, err := s.db.DB.QueryContext(ctx,
		`SELECT user_id, year, children, single_parent FROM child_sick_profiles WHERE user_id = ? ORDER BY year`, userID)
	if err != nil {
		return nil, fmt.Errorf("list child sick profiles: %w", err)
	}
	defer rows.Close()
	out := []model.ChildSickProfile{}
	for rows.Next() {
		var p model.ChildSickProfile
		if err := rows.Scan(&p.UserID, &p.Year, &p.Children, &p.SingleParent); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *ChildSickStore) SetProfile(ctx context.Context, p model.ChildSickProfile) error {
	_, err := s.db.DB.ExecContext(ctx,
		`INSERT INTO child_sick_profiles (user_id, year, children, single_parent, updated_at)
		 VALUES (?, ?, ?, ?, datetime('now'))
		 ON CONFLICT(user_id, year) DO UPDATE SET children = excluded.children,
		   single_parent = excluded.single_parent, updated_at = excluded.updated_at`,
		p.UserID, p.Year, p.Children, p.SingleParent)
	if err != nil {
		return fmt.Errorf("set child sick profile: %w", err)
	}
	return nil
}

func (s *ChildSickStore) DeleteProfile(ctx context.Context, userID, year int) error {
	_, err := s.db.DB.ExecContext(ctx, `DELETE FROM child_sick_profiles WHERE user_id = ? AND year = ?`, userID, year)
	if err != nil {
		return fmt.Errorf("delete child sick profile: %w", err)
	}
	return nil
}
