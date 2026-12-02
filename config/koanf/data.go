package koanf

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"io"
	"math"
	"reflect"
	"strings"
	"time"

	"github.com/gomnium/gomnium/config"
	"github.com/knadh/koanf/parsers/toml/v2"
	"go.yaml.in/yaml/v3"
)

// Keep JSON integers exact; Koanf's optional JSON parser uses float64.
func jsonValue(data []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	// Check object keys before Decode discards duplicate definitions. Keep the
	// standard decoder responsible for syntax, values and exact JSON numbers.
	if err := uniqueJSONKeys(d, 0); err != nil {
		return nil, err
	}
	d = json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var value any
	if err := d.Decode(&value); err != nil {
		return nil, err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return nil, config.ErrParse
	}
	return value, nil
}

func uniqueJSONKeys(d *json.Decoder, depth int) error {
	if depth > 64 {
		return config.ErrParse
	}
	token, err := d.Token()
	if err != nil {
		return err
	}
	switch token {
	case json.Delim('{'):
		seen := make(map[string]struct{})
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return err
			}
			name, ok := key.(string)
			if !ok {
				return config.ErrParse
			}
			if _, exists := seen[name]; exists {
				return config.ErrParse
			}
			seen[name] = struct{}{}
			if err := uniqueJSONKeys(d, depth+1); err != nil {
				return err
			}
		}
		_, err = d.Token() // Closing delimiter; Token validates JSON grammar.
	case json.Delim('['):
		for d.More() {
			if err := uniqueJSONKeys(d, depth+1); err != nil {
				return err
			}
		}
		_, err = d.Token()
	}
	return err
}

func parse(data []byte, format string) (map[string]any, error) {
	if format == "toml" {
		return toml.Parser().Unmarshal(data)
	}
	var value any
	var err error
	if format == "yaml" {
		// Unmarshal (including Koanf's YAML adapter) accepts only the first
		// document. Decode explicitly so trailing documents cannot be ignored.
		d := yaml.NewDecoder(bytes.NewReader(data))
		err = d.Decode(&value)
		if err == nil {
			var extra any
			if d.Decode(&extra) != io.EOF {
				return nil, config.ErrParse
			}
		}
	} else {
		value, err = jsonValue(data)
	}
	if err != nil {
		return nil, err
	}
	values, ok := value.(map[string]any)
	if !ok {
		return nil, config.ErrParse
	}
	return values, nil
}

func keyName(s string) bool { return s != "" && !strings.ContainsAny(s, ".[],") }

// Normalize containers and detach every mutable reference before Koanf sees it.
// A depth bound also detects cyclic input without retaining object identities.
func copyData(v reflect.Value, depth int) (any, error) {
	if depth > 64 || !v.IsValid() {
		return nil, config.ErrInvalidOptions
	}
	if v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil, config.ErrInvalidOptions
		}
		return copyData(v.Elem(), depth)
	}
	// time.Time is an immutable value, including native TOML/YAML timestamps.
	// Other application objects must enter through text, not shared references.
	if v.Type() == reflect.TypeFor[time.Time]() {
		return v.Interface(), nil
	}
	switch v.Kind() {
	case reflect.Map:
		if v.Type().Key().Kind() != reflect.String || v.IsNil() {
			return nil, config.ErrInvalidOptions
		}
		values := make(map[string]any, v.Len())
		for _, key := range v.MapKeys() {
			if !keyName(key.String()) {
				return nil, config.ErrInvalidOptions
			}
			value, err := copyData(v.MapIndex(key), depth+1)
			if err != nil {
				return nil, err
			}
			values[key.String()] = value
		}
		return values, nil
	case reflect.Slice:
		if v.IsNil() {
			return nil, config.ErrInvalidOptions
		}
		values := make([]any, v.Len())
		for i := range values {
			value, err := copyData(v.Index(i), depth+1)
			if err != nil {
				return nil, err
			}
			values[i] = value
		}
		return values, nil
	case reflect.Float32, reflect.Float64:
		if math.IsInf(v.Float(), 0) || math.IsNaN(v.Float()) {
			return nil, config.ErrInvalidOptions
		}
	case reflect.String, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
	default:
		return nil, config.ErrInvalidOptions
	}
	return v.Interface(), nil
}

func schema(t reflect.Type, path string, fields map[string]struct{}, visiting map[reflect.Type]bool) bool {
	if visiting[t] {
		// A self-referential struct/container is finite in actual input, but a
		// pointer-only cycle has no decodable value or terminal target type.
		return t.Kind() != reflect.Pointer
	}
	visiting[t] = true
	defer delete(visiting, t)
	if t.Kind() == reflect.Struct && textType(t) {
		return true
	}
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice:
		return schema(t.Elem(), path, fields, visiting)
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return false
		}
		if t.Elem().Kind() == reflect.Interface {
			return t.Elem().NumMethod() == 0
		}
		return schema(t.Elem(), path, fields, visiting)
	case reflect.Interface:
		return false
	case reflect.Struct:
		seen := make(map[string]bool)
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if f.PkgPath != "" {
				continue
			}
			name := f.Tag.Get("koanf")
			if name == "-" {
				continue
			}
			if name == "" {
				name = f.Name
			}
			if !keyName(name) || seen[name] {
				return false
			}
			seen[name] = true
			full := name
			if path != "" {
				full = path + "." + name
			}
			fields[full] = struct{}{}
			if !schema(f.Type, full, fields, visiting) {
				return false
			}
		}
		return true
	case reflect.String, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return true
	}
	return false
}

// Keep a hook error deliberately value-free; upstream errors are redacted too.
var errValue = errors.New("unsupported value for field type")

func textType(t reflect.Type) bool {
	return reflect.PointerTo(t).Implements(reflect.TypeFor[encoding.TextUnmarshaler]())
}
