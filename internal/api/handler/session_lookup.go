package handler

import (
	"context"

	authsvc "nfc-time-tracking-server/internal/service/auth"
	"nfc-time-tracking-server/internal/store"
)

// UserStateLookup prüft Tokens gegen den aktuellen Benutzerstand (aktiv, Rolle,
// Sitzungsstand, Passwortwechsel nötig).
func UserStateLookup(users store.UserStore) authsvc.UserLookup {
	return func(ctx context.Context, id int) (authsvc.UserState, error) {
		u, err := users.GetByID(ctx, id)
		if err != nil {
			return authsvc.UserState{}, err
		}
		return authsvc.UserState{
			Active:             u.Active,
			Role:               string(u.Role),
			SessionVersion:     u.SessionVersion,
			MustChangePassword: u.MustChangePassword,
		}, nil
	}
}
