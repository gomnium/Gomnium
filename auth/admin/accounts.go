// Package admin provides authorized inspection and management of application accounts.
package admin

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/google/uuid"
)

const (
	CreatePermission     = "accounts:create"
	ReadPermission       = "accounts:read"
	StatusPermission     = "accounts:status"
	RevokePermission     = "accounts:revoke-sessions"
	ProfilePermission    = "accounts:edit-profile"
	PasswordPermission   = "accounts:reset-password"
	InactivityPermission = "accounts:inactivity"
)

var ErrInvalid = errors.New("account administration: invalid request")

type Account struct {
	ID                  string     `json:"id"`
	Name                string     `json:"name"`
	Login               string     `json:"login,omitempty"`
	Status              string     `json:"status"`
	CreatedAt           time.Time  `json:"createdAt"`
	LastAuthenticatedAt *time.Time `json:"lastAuthenticatedAt"`
	ActiveSessions      int        `json:"activeSessions"`
}

type Profile struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}
type ProviderProfile struct {
	Provider string `json:"provider"`
	Name     string `json:"name,omitempty"`
	Email    string `json:"email,omitempty"`
}
type BrowserSession struct {
	Browser    string    `json:"browser"`
	SignedInAt time.Time `json:"signedInAt"`
	LastSeenAt time.Time `json:"lastSeenAt"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

type Totals struct {
	All      int `json:"all"`
	Enabled  int `json:"enabled"`
	Disabled int `json:"disabled"`
}

type Summary struct {
	Totals            Totals `json:"totals"`
	UnindexedSessions bool   `json:"unindexedSessions"`
}

type Detail struct {
	Profile         Profile           `json:"profile"`
	Providers       []ProviderProfile `json:"providers"`
	EditableProfile bool              `json:"editableProfile"`
	LocalPassword   bool              `json:"localPassword"`
	Account         Account           `json:"account"`
	Sessions        []BrowserSession  `json:"sessions"`
}

type Directory interface {
	Summary(context.Context) (Summary, error)
	InactivityStore
	Detail(context.Context, uuid.UUID) (Detail, error)
}

type PasswordHasher interface {
	Hash(context.Context, string) (string, error)
}
type AccountStore interface {
	UpdateLocalProfile(context.Context, string, string, string) error
	ResetLocalPassword(context.Context, string, string) error
	RevokeSessions(context.Context, string) error
	SetDisabled(context.Context, string, bool) error
}

type Service struct {
	hasher        PasswordHasher
	directory     Directory
	accounts      AccountStore
	authorization *rbac.Authorizer
	log           *slog.Logger
}

func New(directory Directory, accounts AccountStore, authorization *rbac.Authorizer, hasher PasswordHasher, logger *slog.Logger) (*Service, error) {
	if auth.Nil(directory) || auth.Nil(accounts) || authorization == nil || auth.Nil(hasher) {
		return nil, auth.ErrConfiguration
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{hasher: hasher, directory: directory, accounts: accounts, authorization: authorization, log: logger}, nil
}

func (s *Service) require(ctx context.Context, actor auth.Principal, keys ...string) error {
	ok, err := s.authorization.CheckAll(ctx, actor, keys...)
	if err != nil {
		return err
	}
	if !ok {
		return rbac.ErrDenied
	}
	return nil
}

func (s *Service) Summary(ctx context.Context, actor auth.Principal) (Summary, error) {
	if err := s.require(ctx, actor, ReadPermission); err != nil {
		return Summary{}, err
	}
	return s.directory.Summary(ctx)
}

func (s *Service) Detail(ctx context.Context, actor auth.Principal, target uuid.UUID) (Detail, error) {
	if err := s.require(ctx, actor, ReadPermission); err != nil {
		return Detail{}, err
	}
	if target == uuid.Nil {
		return Detail{}, ErrInvalid
	}
	return s.directory.Detail(ctx, target)
}

// CreateLocal provisions a native user without granting any roles.
func (s *Service) CreateLocal(ctx context.Context, actor auth.Principal, login, password string) error {
	if err := s.require(ctx, actor, ReadPermission, CreatePermission); err != nil {
		return err
	}
	store, ok := s.accounts.(interface {
		CreateLocal(context.Context, string, string) (auth.User, error)
	})
	if !ok {
		return auth.ErrConfiguration
	}
	login = strings.TrimSpace(login)
	if login == "" || len(login) > 512 || strings.ContainsAny(login, "\x00\r\n") {
		return ErrInvalid
	}
	hash, err := s.hasher.Hash(ctx, password)
	if errors.Is(err, auth.ErrCredentials) {
		return ErrInvalid
	}
	if err != nil {
		return err
	}
	user, err := store.CreateLocal(ctx, login, hash)
	if err == nil {
		s.log.InfoContext(ctx, "account administration", "action", "create_local", "actor", actor.User().ID, "target", user.ID)
	}
	return err
}

func (s *Service) UpdateProfile(ctx context.Context, actor auth.Principal, target uuid.UUID, profile Profile) error {
	return s.change(ctx, actor, target, ProfilePermission, "update_profile", func() error {
		return s.accounts.UpdateLocalProfile(ctx, target.String(), strings.TrimSpace(profile.Name), strings.TrimSpace(profile.Email))
	})
}

func (s *Service) ResetPassword(ctx context.Context, actor auth.Principal, target uuid.UUID, password string) error {
	return s.change(ctx, actor, target, PasswordPermission, "reset_local_password", func() error {
		hash, err := s.hasher.Hash(ctx, password)
		if errors.Is(err, auth.ErrCredentials) {
			return ErrInvalid
		}
		if err != nil {
			return err
		}
		return s.accounts.ResetLocalPassword(ctx, target.String(), hash)
	})
}

func (s *Service) RevokeSessions(ctx context.Context, actor auth.Principal, target uuid.UUID) error {
	return s.change(ctx, actor, target, RevokePermission, "sign_out_everywhere", func() error {
		return s.accounts.RevokeSessions(ctx, target.String())
	})
}

func (s *Service) SetDisabled(ctx context.Context, actor auth.Principal, target uuid.UUID, disabled bool) error {
	action := "enable"
	if disabled {
		action = "disable"
	}
	return s.change(ctx, actor, target, StatusPermission, action, func() error {
		// Avoid accidentally removing the operator's own means of recovery.
		if disabled && actor.User().ID == target.String() {
			return auth.ErrConflict
		}
		return s.accounts.SetDisabled(ctx, target.String(), disabled)
	})
}

func (s *Service) change(ctx context.Context, actor auth.Principal, target uuid.UUID, permission, action string, apply func() error) error {
	err := s.require(ctx, actor, ReadPermission, permission)
	if err == nil {
		if target == uuid.Nil {
			return ErrInvalid
		}
		err = apply()
	}
	outcome := "succeeded"
	if err != nil {
		outcome = "failed"
	}
	s.log.InfoContext(ctx, "account administration", "action", action, "actor", actor.User().ID, "target", target.String(), "outcome", outcome)
	return err
}
