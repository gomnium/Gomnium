// Package profile stores a signed-in user's application presentation preferences.
package profile

import (
	"context"
	"errors"
	"github.com/gomnium/gomnium/auth"
	"golang.org/x/text/language"
	"slices"
)

var ErrInvalid = errors.New("profile: invalid preference")

type Preferences struct {
	Language   string `json:"language"`
	DateFormat string `json:"dateFormat"`
}

func (p Preferences) Validate(languages []string) error {
	if !slices.Contains([]string{"", "locale", "dd.MM.yyyy", "yyyy-MM-dd", "dd/MM/yyyy", "MM/dd/yyyy"}, p.DateFormat) {
		return ErrInvalid
	}
	if p.Language != "" {
		tag, err := language.Parse(p.Language)
		if err != nil || tag.String() != p.Language || !slices.Contains(languages, p.Language) {
			return ErrInvalid
		}
	}
	return nil
}

type Store interface {
	Read(context.Context, auth.Principal) (Preferences, error)
	Save(context.Context, auth.Principal, Preferences, []string) error
}
