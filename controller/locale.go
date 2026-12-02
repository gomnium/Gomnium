package controller

import (
	"net/http"

	"github.com/gomnium/gomnium/locale"
	"golang.org/x/text/language"
)

// LanguageSelector negotiates an enabled catalog language from a trusted request
// policy and the request's pinned snapshot. Controller verifies its result is an
// exact canonical enabled tag. Never return unchecked query/header strings.
type LanguageSelector func(*http.Request, *locale.Snapshot) (string, error)

// NegotiateLanguage validates a bounded Accept-Language header and matches only
// enabled Locale languages, using the default language when absent/unmatched.
// Malformed/oversized headers return a safe 400. No language is created or loaded.
func NegotiateLanguage(r *http.Request, s *locale.Snapshot) (string, error) {
	if s == nil {
		return "", ErrLocaleUnavailable
	}
	header := r.Header.Get("Accept-Language")
	if len(header) > 8192 {
		return "", &HTTPError{Status: 400, Code: "invalid_language"}
	}
	requested, _, err := language.ParseAcceptLanguage(header)
	if err != nil || len(requested) > locale.MaxLanguages {
		return "", &HTTPError{Status: 400, Code: "invalid_language"}
	}
	langs := s.Languages()
	if len(langs) == 0 {
		return "", ErrLocaleUnavailable
	}
	// Matcher's first language is its default. Locale returns sorted languages.
	for i, l := range langs {
		if l.Default {
			langs[0], langs[i] = langs[i], langs[0]
			break
		}
	}
	tags := make([]language.Tag, len(langs))
	for i, l := range langs {
		tags[i] = language.MustParse(l.Tag)
	}
	_, i, _ := language.NewMatcher(tags).Match(requested...)
	return langs[i].Tag, nil
}

func (c *Context) selectLanguage() error {
	if c.options.Locale == nil {
		return nil
	}
	c.snapshot = c.options.Locale.Snapshot()
	tag, err := c.options.Language(c.Request, c.snapshot)
	if err != nil {
		return err
	}
	canonical, err := locale.CanonicalTag(tag)
	if err != nil || tag != canonical {
		return invalid("selected language")
	}
	for _, l := range c.snapshot.Languages() {
		if tag == l.Tag {
			c.language = tag
			return nil
		}
	}
	return invalid("selected language")
}

// Language returns the negotiated enabled tag, or empty when Locale is absent.
func (c *Context) Language() string { return c.language }

// Translate delegates to the pinned Locale snapshot with no plural count.
// Unconfigured Locale returns the key and ErrLocaleUnavailable. Missing keys,
// placeholders and invalid catalog formatting remain explicit errors.
func (c *Context) Translate(key string, data locale.Data) (string, error) {
	return c.TranslatePlural(key, nil, data)
}

// TranslatePlural uses Locale's CLDR forms and scalar interpolation. Count is an
// integer or decimal string; it does not implicitly insert a Count placeholder.
func (c *Context) TranslatePlural(key string, count any, data locale.Data) (string, error) {
	if c.snapshot == nil || c.language == "" {
		return key, ErrLocaleUnavailable
	}
	if err := c.Request.Context().Err(); err != nil {
		return key, err
	}
	return c.snapshot.Translate(c.language, key, data, count)
}
