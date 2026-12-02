package config

import (
	"errors"
	"fmt"
)

var (
	// ErrInvalidProvider reports a nil or typed-nil provider.
	ErrInvalidProvider = errors.New("config: nil provider")
	// ErrInvalidType reports an unsupported root/field type or schema tag.
	ErrInvalidType = errors.New("config: unsupported configuration type")
	// ErrInvalidOptions reports invalid source options, mappings or local data shapes.
	ErrInvalidOptions = errors.New("config: invalid options or source data")
	// ErrRead reports a source read failure.
	ErrRead = errors.New("config: cannot read source")
	// ErrParse reports malformed or unsupported source data.
	ErrParse = errors.New("config: invalid source data")
	// ErrDecode reports unknown fields, conversion failures or incompatible shapes.
	ErrDecode = errors.New("config: unknown field or invalid value")
	// ErrValidation reports application validation failure.
	ErrValidation = errors.New("config: validation failed")
)

// Error identifies a failing source and, where available, a schema field.
// Source is "type", "options", "defaults", "file[N]", "env", "overrides", "decode", or
// "validation" for the built-in provider. Implementations must omit file paths,
// environment values and raw errors from diagnostics. Kind holds safe sentinels.
// Providers use their documented schema paths. Validation uses exported Go field
// names rather than provider-specific tags. Never include source values in errors.
// Use errors.Is for the sentinel and filesystem absence/permission classifications.
// Koanf discards parser/decoder causes; Load and Validate discard arbitrary validator causes.
type Error struct {
	Source string
	Field  string
	Kind   error // Public classification; providers may join safe sentinel errors.
	// Code is an optional value-free validation reason. Load and Validate retain only
	// required, invalid_format, out_of_range and invalid_value.
	Code string
}

func (e *Error) Error() string {
	if code := validationCode(e.Code); code != "" {
		return fmt.Sprintf("%v (%s, field %s, code %s)", e.Kind, e.Source, e.Field, code)
	}
	if e.Field != "" {
		return fmt.Sprintf("%v (%s, field %s)", e.Kind, e.Source, e.Field)
	}
	return fmt.Sprintf("%v (%s)", e.Kind, e.Source)
}

// Unwrap returns the public classification, never a raw source/decoder error.
func (e *Error) Unwrap() error { return e.Kind }

// Invalid returns a value-free field failure for the application validator. Pass only a
// Go field path, never a configuration value. Load and Validate retain only known exported Go field paths;
// arbitrary validator errors become ErrValidation without their text or cause.
func Invalid(field string) error {
	return failure(ErrValidation, "validation", field)
}

// InvalidCode is Invalid with an optional safe, machine-readable reason:
// required, invalid_format, out_of_range or invalid_value. Unknown codes are
// omitted. Load and Validate sanitize field paths and discard arbitrary validator causes.
func InvalidCode(field, code string) error {
	e := failure(ErrValidation, "validation", field)
	e.Code = validationCode(code)
	return e
}

func validationCode(code string) string {
	switch code {
	case "required", "invalid_format", "out_of_range", "invalid_value":
		return code
	}
	return ""
}

func failure(kind error, source, field string) *Error {
	return &Error{Kind: kind, Source: source, Field: field}
}
