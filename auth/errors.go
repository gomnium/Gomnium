package auth

import "errors"

var (
	ErrInvalidProvider = errors.New("auth: invalid provider")
	ErrConfiguration   = errors.New("auth: invalid configuration")
	ErrCredentials     = errors.New("auth: invalid credentials")
	ErrUnknownIdentity = errors.New("auth: unknown identity")
	ErrDisabled        = errors.New("auth: account disabled")
	ErrUnavailable     = errors.New("auth: provider unavailable")
	ErrState           = errors.New("auth: invalid callback state")
	ErrExpired         = errors.New("auth: expired transaction")
	ErrToken           = errors.New("auth: invalid token")
	ErrConflict        = errors.New("auth: account conflict")
	ErrLinkRequired    = errors.New("auth: explicit account linking required")
	ErrProvisioning    = errors.New("auth: provisioning denied")
	ErrRecent          = errors.New("auth: recent authentication required")
	ErrLastMethod      = errors.New("auth: last authentication method")
	ErrInternal        = errors.New("auth: internal failure")
)

// safe discards raw provider/store errors which can contain secrets or usernames.
func safe(err error) error {
	for _, e := range []error{ErrCredentials, ErrUnknownIdentity, ErrDisabled, ErrUnavailable, ErrState, ErrExpired, ErrToken, ErrConflict, ErrLinkRequired, ErrProvisioning, ErrRecent, ErrLastMethod, ErrConfiguration} {
		if errors.Is(err, e) {
			return e
		}
	}
	return ErrInternal
}
