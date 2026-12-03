package admin

import (
	"context"

	"github.com/gomnium/gomnium/auth"
	"github.com/google/uuid"
)

// Days zero disables enforcement. The administrator who enables the policy is
// exempt so an unused installation retains an account that can recover access.
type InactivityPolicy struct {
	DefaultDays      int    `json:"defaultDays"`
	Overridden       bool   `json:"overridden"`
	Days             int    `json:"days"`
	ProtectedAccount string `json:"protectedAccount,omitempty"`
}
type InactivityStore interface {
	Policy(context.Context) (InactivityPolicy, error)
	ResetPolicy(context.Context) error
	SavePolicy(context.Context, int, uuid.UUID) error
	DisableInactive(context.Context) ([]uuid.UUID, error)
}

func (s *Service) Inactivity(ctx context.Context, actor auth.Principal) (InactivityPolicy, error) {
	if err := s.require(ctx, actor, ReadPermission, InactivityPermission); err != nil {
		return InactivityPolicy{}, err
	}
	return s.directory.Policy(ctx)
}
func (s *Service) ResetInactivity(ctx context.Context, actor auth.Principal) error {
	if err := s.require(ctx, actor, ReadPermission, InactivityPermission); err != nil {
		return err
	}
	return s.directory.ResetPolicy(ctx)
}
func (s *Service) SetInactivity(ctx context.Context, actor auth.Principal, days int) error {
	if err := s.require(ctx, actor, ReadPermission, InactivityPermission); err != nil {
		return err
	}
	if days < 0 || days > 3650 {
		return ErrInvalid
	}
	id, err := uuid.Parse(actor.User().ID)
	if err != nil {
		return ErrInvalid
	}
	if err = s.directory.SavePolicy(ctx, days, id); err != nil {
		return err
	}
	s.log.InfoContext(ctx, "account inactivity policy updated", "actor", id, "days", days)
	return nil
}

// EnforceInactivity is a trusted scheduler task. It processes one bounded batch.
func (s *Service) EnforceInactivity(ctx context.Context) error {
	ids, err := s.directory.DisableInactive(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		s.log.InfoContext(ctx, "account disabled for inactivity", "target", id)
	}
	return nil
}
