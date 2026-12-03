// Package apikey supports role-assigned service accounts and single-display credentials.
package apikey

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gomnium/gomnium/auth"
	"github.com/google/uuid"
)

const (
	Provider         = "api-key"
	Issuer           = "gomnium"
	ReadPermission   = "api-keys:read"
	ManagePermission = "api-keys:manage"
	DefaultLimit     = 60
	MaxLimit         = 10000
	MaxLifetimeDays  = 365
)

var ErrInvalid = errors.New("api key: invalid configuration")
var ErrNotFound = errors.New("api key: service account not found")

// Issue secrets have 256 random bits. Only the digest is stored or used for lookup.
func Generate() (string, [sha256.Size]byte, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", [sha256.Size]byte{}, err
	}
	token := "gmk_" + base64.RawURLEncoding.EncodeToString(secret[:])
	return token, sha256.Sum256(secret[:]), nil
}
func Digest(token string) ([sha256.Size]byte, error) {
	var secret [32]byte
	encoded, ok := strings.CutPrefix(token, "gmk_")
	if !ok || len(encoded) != base64.RawURLEncoding.EncodedLen(len(secret)) || strings.ContainsAny(encoded, "\r\n") {
		return [sha256.Size]byte{}, auth.ErrCredentials
	}
	n, err := base64.RawURLEncoding.Strict().Decode(secret[:], []byte(encoded))
	if err != nil || n != len(secret) {
		return [sha256.Size]byte{}, auth.ErrCredentials
	}
	return sha256.Sum256(secret[:]), nil
}

type Limits struct {
	PerMinute int `json:"perMinute"`
}

func (l Limits) Valid() bool { return l.PerMinute >= 1 && l.PerMinute <= MaxLimit }

type Create struct {
	Name         string    `json:"name"`
	RoleID       uuid.UUID `json:"roleId"`
	NeverExpires bool      `json:"neverExpires"`
	LifetimeDays int       `json:"lifetimeDays"`
	Limits
}

func (c Create) Valid() bool {
	return strings.TrimSpace(c.Name) == c.Name && len(c.Name) > 0 && len(c.Name) <= 128 && utf8.ValidString(c.Name) && strings.IndexFunc(c.Name, unicode.IsControl) < 0 && c.RoleID != uuid.Nil && c.Limits.Valid() && ValidLifetime(c.LifetimeDays, c.NeverExpires)
}

func ValidLifetime(days int, never bool) bool {
	if never {
		return days == 0
	}
	return days >= 1 && days <= MaxLifetimeDays
}

type Issued struct {
	ID    uuid.UUID `json:"id"`
	Token string    `json:"token"`
}
type Account struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	Role       string     `json:"role"`
	Status     string     `json:"status"`
	ExpiresAt  *time.Time `json:"expiresAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	PerMinute  int        `json:"perMinute"`
	Used       int        `json:"used"`
}
type Role struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}
type Endpoint struct {
	Method       string    `json:"method"`
	Pattern      string    `json:"pattern"`
	Name         string    `json:"name"`
	Requests     int64     `json:"requests"`
	Limited      int64     `json:"limited"`
	LastCalledAt time.Time `json:"lastCalledAt"`
}
type Report struct {
	Account   Account    `json:"account"`
	Endpoints []Endpoint `json:"endpoints"`
}
type Limited struct{ RetryAfter int }

func (Limited) Error() string { return "api key: rate limit reached" }
