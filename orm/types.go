package orm

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// LogicalType describes semantics independently of Go and database types.
type LogicalType string

const (
	TypeString   LogicalType = "string"
	TypeText     LogicalType = "text"
	TypePassword LogicalType = "password"
	TypeInteger  LogicalType = "integer"
	TypeFloat    LogicalType = "float"
	TypeDecimal  LogicalType = "decimal"
	TypeBoolean  LogicalType = "boolean"
	TypeDate     LogicalType = "date"
	TypeTime     LogicalType = "time"
	TypeDateTime LogicalType = "datetime"
	TypeEnum     LogicalType = "enum"
	TypeSet      LogicalType = "set"
	TypeUUID     LogicalType = "uuid"
	TypeJSON     LogicalType = "json"
)

// Date is a civil date, without a timezone. Use ParseDate for checked input.
type Date string

// Time is a civil clock time with at most six fractional second digits. It has
// no date or timezone; PostgreSQL microsecond precision never silently rounds.
type Time string

// Decimal is a lossless fixed-point string, validated using pgx Numeric. It
// deliberately offers no binary floating-point conversion or implicit rounding.
type Decimal string

// Set is an immutable canonical JSON array of distinct, sorted strings. Empty
// Set is []; a nil *Set represents SQL NULL. It is not a relationship.
type Set string

// JSON is an immutable JSON value. Its zero value is JSON null, whereas a nil
// *JSON represents SQL NULL. Construction and scanning validate JSON syntax.
type JSON string

var ErrValue = errors.New("orm: invalid logical field value")
var ErrCredentialWrite = errors.New("orm: credential writes require the Auth credential service")

func ParseDate(s string) (Date, error) {
	if len(s) != 10 {
		return "", ErrValue
	}
	t, e := time.Parse("2006-01-02", s)
	if e != nil || t.Year() < 1 || t.Format("2006-01-02") != s {
		return "", ErrValue
	}
	return Date(s), nil
}
func ParseTime(s string) (Time, error) {
	if len(s) < 8 || len(s) > 15 || strings.ContainsAny(s, "Z+-") {
		return "", ErrValue
	}
	if len(s) > 8 && (s[8] != '.' || len(s) == 9) {
		return "", ErrValue
	}
	t, e := time.Parse("15:04:05.999999", s)
	if e != nil || t.Format("15:04:05") != s[:8] {
		return "", ErrValue
	}
	return Time(s), nil
}
func ParseDecimal(s string) (Decimal, error) {
	if len(s) == 0 || len(s) > 1002 {
		return "", ErrValue
	}
	digits := strings.TrimPrefix(s, "-")
	parts := strings.Split(digits, ".")
	if len(parts) > 2 || parts[0] == "" || len(parts) == 2 && parts[1] == "" {
		return "", ErrValue
	}
	for _, p := range parts {
		for _, c := range p {
			if c < '0' || c > '9' {
				return "", ErrValue
			}
		}
	}
	var n pgtype.Numeric
	if n.Scan(s) != nil || !n.Valid || n.NaN || n.InfinityModifier != pgtype.Finite {
		return "", ErrValue
	}
	return Decimal(s), nil
}

// ValidateDecimal rejects excess fractional digits rather than rounding. Precision
// includes integer and fractional digits; leading zeroes consume no precision.
func ValidateDecimal(s string, precision, scale int) error {
	if _, e := ParseDecimal(s); e != nil {
		return e
	}
	if precision < 1 || precision > 1000 || scale < 0 || scale > precision {
		return ErrValue
	}
	parts := strings.Split(strings.TrimPrefix(s, "-"), ".")
	whole := len(strings.TrimLeft(parts[0], "0"))
	frac := 0
	if len(parts) == 2 {
		frac = len(parts[1])
	}
	if whole > precision-scale || frac > scale {
		return ErrValue
	}
	return nil
}

// ValidateDecimalRange applies exact optional bounds after precision validation.
func ValidateDecimalRange(s string, precision, scale int, min, max string) error {
	if e := ValidateDecimal(s, precision, scale); e != nil {
		return e
	}
	v, _ := new(big.Rat).SetString(s)
	for _, b := range []struct {
		s     string
		lower bool
	}{{min, true}, {max, false}} {
		if b.s == "" {
			continue
		}
		n, ok := new(big.Rat).SetString(b.s)
		if !ok || b.lower && v.Cmp(n) < 0 || !b.lower && v.Cmp(n) > 0 {
			return ErrValue
		}
	}
	return nil
}

func NewSet(values ...string) (Set, error) {
	v := slices.Clone(values)
	if v == nil {
		v = []string{}
	}
	slices.Sort(v)
	for i, s := range v {
		if i > 0 && s == v[i-1] {
			return "", ErrValue
		}
	}
	b, e := json.Marshal(v)
	return Set(b), e
}
func (s Set) Values() ([]string, error) {
	var v []string
	if s == "" {
		return []string{}, nil
	}
	if json.Unmarshal([]byte(s), &v) != nil || v == nil {
		return nil, ErrValue
	}
	return v, nil
}
func ValidateSet(s string, values []string, min, max int) error {
	v, e := Set(s).Values()
	if e != nil || len(v) < min || max >= 0 && len(v) > max {
		return ErrValue
	}
	canonical, e := NewSet(v...)
	if e != nil || s != "" && string(canonical) != s {
		return ErrValue
	}
	for _, x := range v {
		if !slices.Contains(values, x) {
			return ErrValue
		}
	}
	return nil
}
func ValidateEnum(s string, values []string) error {
	if !slices.Contains(values, s) {
		return ErrValue
	}
	return nil
}
func ParseJSON(s string) (JSON, error) {
	if !json.Valid([]byte(s)) {
		return "", ErrValue
	}
	return JSON(s), nil
}
func (d Date) Validate() error    { _, e := ParseDate(string(d)); return e }
func (t Time) Validate() error    { _, e := ParseTime(string(t)); return e }
func (d Decimal) Validate() error { _, e := ParseDecimal(string(d)); return e }
func (s Set) Validate() error {
	v, e := s.Values()
	if e != nil {
		return e
	}
	c, e := NewSet(v...)
	if e != nil || s != "" && c != s {
		return ErrValue
	}
	return nil
}
func (j JSON) Validate() error {
	if j != "" && !json.Valid([]byte(j)) {
		return ErrValue
	}
	return nil
}

func scalarJSON(s string, validate func() error) ([]byte, error) {
	if e := validate(); e != nil {
		return nil, e
	}
	return json.Marshal(s)
}
func (d Date) MarshalJSON() ([]byte, error)    { return scalarJSON(string(d), d.Validate) }
func (t Time) MarshalJSON() ([]byte, error)    { return scalarJSON(string(t), t.Validate) }
func (d Decimal) MarshalJSON() ([]byte, error) { return scalarJSON(string(d), d.Validate) }
func (s Set) MarshalJSON() ([]byte, error) {
	if e := s.Validate(); e != nil {
		return nil, e
	}
	if s == "" {
		return []byte("[]"), nil
	}
	return []byte(s), nil
}
func (j JSON) MarshalJSON() ([]byte, error) {
	if e := j.Validate(); e != nil {
		return nil, e
	}
	if j == "" {
		return []byte("null"), nil
	}
	return []byte(j), nil
}
func unmarshalScalar(b []byte, parse func(string) error) error {
	var s string
	if string(b) == "null" || json.Unmarshal(b, &s) != nil {
		return ErrValue
	}
	return parse(s)
}
func (d *Date) UnmarshalJSON(b []byte) error {
	return unmarshalScalar(b, func(s string) error {
		v, e := ParseDate(s)
		if e == nil {
			*d = v
		}
		return e
	})
}
func (t *Time) UnmarshalJSON(b []byte) error {
	return unmarshalScalar(b, func(s string) error {
		v, e := ParseTime(s)
		if e == nil {
			*t = v
		}
		return e
	})
}
func (d *Decimal) UnmarshalJSON(b []byte) error {
	return unmarshalScalar(b, func(s string) error {
		v, e := ParseDecimal(s)
		if e == nil {
			*d = v
		}
		return e
	})
}
func (s *Set) UnmarshalJSON(b []byte) error {
	var v []string
	if string(b) == "null" || json.Unmarshal(b, &v) != nil {
		return ErrValue
	}
	c, e := NewSet(v...)
	if e == nil {
		*s = c
	}
	return e
}
func (j *JSON) UnmarshalJSON(b []byte) error {
	v, e := ParseJSON(string(b))
	if e == nil {
		*j = v
	}
	return e
}
func scalarValue(s string, validate func() error) (driver.Value, error) {
	if e := validate(); e != nil {
		return nil, e
	}
	return s, nil
}
func (d Date) Value() (driver.Value, error)    { return scalarValue(string(d), d.Validate) }
func (t Time) Value() (driver.Value, error)    { return scalarValue(string(t), t.Validate) }
func (d Decimal) Value() (driver.Value, error) { return scalarValue(string(d), d.Validate) }
func (s Set) Value() (driver.Value, error)     { b, e := s.MarshalJSON(); return string(b), e }
func (j JSON) Value() (driver.Value, error)    { b, e := j.MarshalJSON(); return string(b), e }
func scanString(v any) (string, error) {
	switch v := v.(type) {
	case string:
		return v, nil
	case []byte:
		return string(v), nil
	default:
		return "", fmt.Errorf("%w: unsupported SQL value", ErrValue)
	}
}
func (d *Date) Scan(v any) error {
	if t, ok := v.(time.Time); ok {
		v = t.Format("2006-01-02")
	}
	s, e := scanString(v)
	if e != nil {
		return e
	}
	x, e := ParseDate(s)
	if e == nil {
		*d = x
	}
	return e
}
func (t *Time) Scan(v any) error {
	if x, ok := v.(time.Time); ok {
		v = x.Format("15:04:05.999999")
	}
	s, e := scanString(v)
	if e != nil {
		return e
	}
	x, e := ParseTime(s)
	if e == nil {
		*t = x
	}
	return e
}
func (d *Decimal) Scan(v any) error {
	s, e := scanString(v)
	if e != nil {
		return e
	}
	x, e := ParseDecimal(s)
	if e == nil {
		*d = x
	}
	return e
}
func (s *Set) Scan(v any) error {
	x, e := scanString(v)
	if e != nil {
		return e
	}
	return s.UnmarshalJSON([]byte(x))
}
func (j *JSON) Scan(v any) error {
	x, e := scanString(v)
	if e != nil {
		return e
	}
	return j.UnmarshalJSON([]byte(x))
}
