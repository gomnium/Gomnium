package auth

import (
	"net/mail"
	"net/url"
	"strings"
	"time"
)

// Key is a comparable, case-sensitive external identity key. Provider is a
// canonical ASCII registration namespace; issuer and subject are exact opaque
// values, never email or display names. Store each component separately.
type Key struct{ Provider, Issuer, Subject string }

// Profile contains provider-owned metadata only. Groups never grant roles.
// Slices are copied at trust boundaries. Arbitrary claim objects are excluded.
type Profile struct {
	Email                             string
	EmailVerified                     bool
	DisplayName, Username, PictureURL string
	Groups                            []string
}

// Claims are evidence returned ONLY by trusted provider implementations after
// verification. They are not an authenticated principal and cannot open a session.
type Claims struct {
	Key     Key
	Profile Profile
	Rehash  bool
	// CredentialVersion is optional opaque store evidence from a versioned local
	// credential lookup, never a password/hash or client-supplied value. Sync
	// checks it atomically. It is not persisted in application sessions.
	CredentialVersion string
}

// Validate checks shape and bounds, not provenance; only provider verification
// establishes trust. No normalization is applied to issuer, subject or profile.
func (c Claims) Validate() error {
	if len(c.CredentialVersion) > 128 || strings.ContainsAny(c.CredentialVersion, "\x00\r\n") {
		return ErrToken
	}
	if c.Key.Provider == "" || len(c.Key.Provider) > 64 || len(c.Key.Issuer) == 0 || len(c.Key.Issuer) > 2048 || len(c.Key.Subject) == 0 || len(c.Key.Subject) > 512 {
		return ErrToken
	}
	for i, b := range []byte(c.Key.Provider) {
		if !(b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || i > 0 && (b == '.' || b == '_' || b == '-')) {
			return ErrToken
		}
	}
	for _, s := range []string{c.Key.Issuer, c.Key.Subject, c.Profile.Email, c.Profile.DisplayName, c.Profile.Username, c.Profile.PictureURL} {
		if len(s) > 2048 || strings.ContainsAny(s, "\x00\r\n") {
			return ErrToken
		}
	}
	if c.Profile.Email != "" {
		address, err := mail.ParseAddress(c.Profile.Email)
		if err != nil || address.Address != c.Profile.Email || len(c.Profile.Email) > 254 {
			return ErrToken
		}
	}
	if c.Profile.PictureURL != "" {
		u, err := url.Parse(c.Profile.PictureURL)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
			return ErrToken
		}
	}
	if c.Profile.EmailVerified && c.Profile.Email == "" || len(c.Profile.Groups) > 128 {
		return ErrToken
	}
	for _, g := range c.Profile.Groups {
		if len(g) > 2048 || strings.ContainsAny(g, "\x00\r\n") {
			return ErrToken
		}
	}
	return nil
}
func copyClaims(c Claims) Claims {
	c.Profile.Groups = append([]string(nil), c.Profile.Groups...)
	return c
}

// User contains only account state. Application roles/profile remain store-owned.
// User is the application-owned internal account reference and current status.
type User struct {
	ID       string
	Disabled bool
}

// Principal has no exported constructor or mutable trusted fields. Only Service
// verification/resumption can create one. Accessors return defensive snapshots.
type Principal struct {
	user   User
	claims Claims
	at     time.Time
}

func (p Principal) User() User                 { return p.user }
func (p Principal) Identity() Claims           { return copyClaims(p.claims) }
func (p Principal) AuthenticatedAt() time.Time { return p.at }
func (p Principal) Valid() bool                { return p.user.ID != "" && !p.user.Disabled && !p.at.IsZero() }

// SessionRecord contains safe server-side session references, never provider tokens.
// Session backends are trusted; do not decode these fields from client headers.
type SessionRecord struct {
	UserID          string
	Key             Key
	AuthenticatedAt time.Time
}

func (p Principal) Session() SessionRecord { return SessionRecord{p.user.ID, p.claims.Key, p.at} }
