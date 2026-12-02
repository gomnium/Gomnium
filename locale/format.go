package locale

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var placeholder = regexp.MustCompile(`\{\{\.[A-Za-z][A-Za-z0-9_]{0,63}\}\}`)

func formValues(f Forms) []string { return []string{f.Zero, f.One, f.Two, f.Few, f.Many, f.Other} }
func variables(f Forms) []string {
	set := map[string]bool{}
	for _, s := range formValues(f) {
		for _, v := range placeholder.FindAllString(s, -1) {
			set[v] = true
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// ValidateForms deliberately restricts go-i18n templates: no functions, loops,
// method calls, nested objects, HTML evaluation or arbitrary template actions.
func ValidateForms(f Forms) error {
	if f.Other == "" {
		return ErrInvalid
	}
	n := 0
	for _, s := range formValues(f) {
		n += len(s)
		rest := placeholder.ReplaceAllString(s, "")
		if !utf8.ValidString(s) || strings.ContainsRune(s, 0) || strings.Contains(rest, "{{") || strings.Contains(rest, "}}") {
			return ErrInvalid
		}
	}
	if n > MaxText {
		return ErrLimit
	}
	return nil
}

// ValidateTranslation preserves the exact union of source placeholder names.
// Additional target-language plural categories may reuse these variables.
func ValidateTranslation(source, target Forms) error {
	if e := ValidateForms(target); e != nil {
		return e
	}
	if !slices.Equal(variables(source), variables(target)) {
		return ErrInvalid
	}
	return nil
}

// Data accepts only the documented scalar types at rendering time. Strings are
// plain text; callers must use contextual escaping when inserting into HTML.
type Data map[string]any

func validateData(d Data) error {
	if len(d) > 64 {
		return ErrLimit
	}
	total := 0
	for k, v := range d {
		if len(k) > 64 {
			return ErrInvalid
		}
		switch x := v.(type) {
		case string:
			total += len(x)
			if !utf8.ValidString(x) {
				return ErrInvalid
			}
		case bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		default:
			return ErrInvalid
		}
	}
	if total > MaxText {
		return ErrLimit
	}
	return nil
}
