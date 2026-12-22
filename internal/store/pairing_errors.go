package store

import "errors"

var (
	ErrPairingSessionNotFound = errors.New("pairing session not found")
	ErrPairingSessionConsumed = errors.New("pairing session already consumed")
	ErrPairingSessionExpired  = errors.New("pairing session expired")
)

// ErrCashBoxHasEntries: Kasse kann nicht gelöscht werden, weil sie Buchungen hat.
var ErrCashBoxHasEntries = errors.New("cash box has entries")
