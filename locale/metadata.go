// Package locale provides explicit localization metadata, immutable catalogs and
// administrative workflows. It performs no import-time I/O or registration.
package locale

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"sync"
	"unicode/utf8"

	"golang.org/x/text/language"
)

var (
	ErrInvalid     = errors.New("locale: invalid input")
	ErrConflict    = errors.New("locale: conflict")
	ErrNotFound    = errors.New("locale: message or language not found")
	ErrDenied      = errors.New("locale: access denied")
	ErrUnavailable = errors.New("locale: storage or provider unavailable")
	ErrLimit       = errors.New("locale: limit exceeded")
	ErrStale       = errors.New("locale: source or catalog revision changed")
)

const (
	MaxMessages     = 10000
	MaxLanguages    = 64
	MaxTranslations = 100000
	MaxText         = 8192
)

// Forms uses CLDR category names. Other is mandatory. Templates accept only
// literal text and simple named scalar substitutions: {{.Name}}.
type Forms struct {
	Zero  string `json:"zero,omitempty"`
	One   string `json:"one,omitempty"`
	Two   string `json:"two,omitempty"`
	Few   string `json:"few,omitempty"`
	Many  string `json:"many,omitempty"`
	Other string `json:"other"`
}

type Origin string

const (
	Model       Origin = "model"
	Controller  Origin = "controller"
	Application Origin = "application"
	System      Origin = "system"
	Plugin      Origin = "plugin"
)

// Descriptor is shared by generated models, future Controllers and applications.
// Owner is a stable model/controller/component ID, independent of Go/SQL names.
// Public explicitly permits publication; External permits sending this source
// definition to an injected machine provider. Neither authorizes record values.
type Descriptor struct {
	Key            string `json:"key"`
	SourceLanguage string `json:"source_language"`
	Source         Forms  `json:"source"`
	Description    string `json:"description,omitempty"`
	Origin         Origin `json:"origin"`
	Owner          string `json:"owner"`
	Public         bool   `json:"public"`
	External       bool   `json:"external"`
}

var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-z][a-z0-9_-]*)*$`)

// CanonicalTag accepts a single BCP 47 tag, never an Accept-Language header.
func CanonicalTag(s string) (string, error) {
	if len(s) == 0 || len(s) > 64 {
		return "", ErrInvalid
	}
	t, e := language.Parse(s)
	if e != nil || t == language.Und {
		return "", ErrInvalid
	}
	return t.String(), nil
}

func (d Descriptor) Validate() error {
	tag, e := CanonicalTag(d.SourceLanguage)
	if e != nil || tag != d.SourceLanguage || len(d.Key) > 240 || !keyPattern.MatchString(d.Key) || len(d.Owner) > 128 || !keyPattern.MatchString(d.Owner) || len(d.Description) > 2048 || !utf8.ValidString(d.Description) {
		return ErrInvalid
	}
	switch d.Origin {
	case Model, Controller, Application, System, Plugin:
	default:
		return ErrInvalid
	}
	return ValidateForms(d.Source)
}

// Revision fingerprints the source definition and translator context, never a
// database record. A context change deliberately requires renewed approval.
func (d Descriptor) Revision() string {
	b, _ := json.Marshal(struct {
		Language string
		Forms    Forms
		Context  string
	}{d.SourceLanguage, d.Source, d.Description})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Metadata is application-owned, concurrency-safe, and separate from the factory
// Registry. Register atomically rejects all duplicate identifiers, even equal ones.
type Metadata struct {
	mu      sync.RWMutex
	entries map[string]Descriptor
}

func (m *Metadata) Register(descriptors ...Descriptor) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	seen := map[string]bool{}
	if len(m.entries)+len(descriptors) > MaxMessages {
		return ErrLimit
	}
	for _, d := range descriptors {
		if e := d.Validate(); e != nil {
			return e
		}
		if seen[d.Key] {
			return ErrConflict
		}
		if _, ok := m.entries[d.Key]; ok {
			return ErrConflict
		}
		seen[d.Key] = true
	}
	if m.entries == nil {
		m.entries = map[string]Descriptor{}
	}
	for _, d := range descriptors {
		m.entries[d.Key] = d
	}
	return nil
}
func (m *Metadata) Descriptors() []Descriptor {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Descriptor, 0, len(m.entries))
	for _, d := range m.entries {
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b Descriptor) int { return compare(a.Key, b.Key) })
	return out
}
func compare(a, b string) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}
