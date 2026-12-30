package panel

import (
	"errors"

	"github.com/mrjvadi/products/kit/outgoing"
)

// The failure classes a caller acts on. Drivers wrap them with the operation
// that failed, e.g. fmt.Errorf("marzban GET /api/user/x: %w", ErrNotFound).
var (
	// ErrNotFound: the account (or the stock entry) does not exist.
	ErrNotFound = errors.New("panel: not found")
	// ErrExists: an account with that username already exists.
	ErrExists = errors.New("panel: already exists")
	// ErrAuth: the panel refused our credentials (also after a fresh login).
	ErrAuth = errors.New("panel: authentication failed")
	// ErrRejected: the panel understood the request and refused it (bad input,
	// a limit reached). Retrying the same request will not help.
	ErrRejected = errors.New("panel: request rejected")
	// ErrUnavailable: the panel could not be reached or failed on its side
	// (timeout, connection error, 5xx, an unreadable reply). Safe to retry
	// later; the panel must not be sold from until Health passes again.
	ErrUnavailable = errors.New("panel: unavailable")
	// ErrOutOfStock: a manual panel has no free config left.
	ErrOutOfStock = errors.New("panel: out of stock")
	// ErrOutgoing: no outgoing server could take the request, so the panel was
	// not asked. It comes with ErrUnavailable and says nothing about the panel.
	ErrOutgoing = outgoing.ErrNoExit
)
