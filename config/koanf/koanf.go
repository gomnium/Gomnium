// Package koanf implements and registers the "koanf" Config provider.
package koanf

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"reflect"
	"sort"
	"strings"

	"github.com/go-viper/mapstructure/v2"
	"github.com/gomnium/gomnium/config"
	"github.com/knadh/koanf/providers/confmap"
	lib "github.com/knadh/koanf/v2"
)

// Name is the provider's case-insensitive registration name.
const Name = "koanf"

func init() { config.MustRegister(Name, New, decodeOptions) }

type provider struct{ options Options }

func (p *provider) Load(destination any) error {
	value := reflect.ValueOf(destination)
	if !value.IsValid() || value.Kind() != reflect.Pointer || value.IsNil() || value.Elem().Kind() != reflect.Struct {
		return failure(config.ErrInvalidType, "type", "")
	}
	t := value.Elem().Type()
	options := p.options
	fields := make(map[string]struct{})
	if !schema(t, "", fields, make(map[reflect.Type]bool)) {
		return failure(config.ErrInvalidType, "type", "")
	}
	environment, err := environmentBindings(t, options)
	if err != nil {
		return err
	}
	names, err := bindings(environment)
	if err != nil {
		return err
	}
	targets := make(map[string]reflect.Type, len(names))
	for _, name := range names {
		target := pathType(t, environment[name])
		if target == nil {
			return failure(config.ErrInvalidOptions, "env", safeField(environment[name], fields))
		}
		targets[name] = target
	}
	k := lib.New(".")
	if err := merge(k, options.Defaults, config.ErrInvalidOptions, "defaults"); err != nil {
		return err
	}
	for i, file := range options.Files {
		source := fmt.Sprintf("file[%d]", i)
		format := file.Format
		data, err := readFile(file)
		if err != nil {
			if file.Optional && errors.Is(err, fs.ErrNotExist) {
				continue
			}
			failed := failure(config.ErrRead, source, "")
			for _, kind := range []error{fs.ErrNotExist, fs.ErrPermission} {
				if errors.Is(err, kind) {
					failed.Kind = errors.Join(config.ErrRead, kind)
				}
			}
			return failed
		}
		values, err := parse(data, format)
		if err != nil {
			return failure(config.ErrParse, source, "")
		}
		if options.AllowUnknownFields {
			// Ignore unrelated file sections before merge validates their values.
			for name := range values {
				if _, selected := fields[name]; !selected || !keyName(name) {
					delete(values, name)
				}
			}
		}
		if err := merge(k, values, config.ErrParse, source); err != nil {
			return err
		}
	}
	dynamicNames, dynamic, err := configuredMapBindings(t, k.Keys(), options, environment)
	if err != nil {
		return err
	}
	lookup := options.LookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}
	env := make(map[string]any)
	for _, name := range names {
		if value, present := lookup(name); present {
			converted, err := environmentValue(targets[name], value)
			if err != nil {
				return failure(config.ErrDecode, "env", safeField(environment[name], fields))
			}
			env[environment[name]] = converted
		}
	}
	for _, name := range dynamicNames {
		path := dynamic[name]
		covered := false
		for existing := range env {
			if pathsOverlap(path, existing) {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		if raw, present := lookup(name); present {
			value, err := environmentValue(pathType(t, path), raw)
			if err != nil {
				return failure(config.ErrDecode, "env", safeField(path, fields))
			}
			env[path] = value
		}
	}
	// Paths are validated and non-overlapping, so unflattening is unambiguous.
	if err := k.Load(confmap.Provider(env, "."), nil); err != nil {
		return failure(config.ErrDecode, "env", "")
	}
	if err := merge(k, options.Overrides, config.ErrInvalidOptions, "overrides"); err != nil {
		return err
	}
	candidate := reflect.New(t)
	err = k.UnmarshalWithConf("", candidate.Interface(), lib.UnmarshalConf{
		DecoderConfig: &mapstructure.DecoderConfig{
			TagName: "koanf", ErrorUnused: !options.AllowUnknownFields, ZeroFields: true,
			MatchName:  func(a, b string) bool { return a == b },
			DecodeHook: strictHook, DisableUnmarshaler: true,
		},
	})
	if err != nil {
		var decoded *mapstructure.DecodeError
		field := ""
		if errors.As(err, &decoded) {
			field = safeField(decoded.Name(), fields)
		}
		return failure(config.ErrDecode, "decode", field)
	}
	value.Elem().Set(candidate.Elem())
	return nil
}

func readFile(file File) ([]byte, error) {
	if file.MaxBytes == 0 {
		return os.ReadFile(file.Path)
	}
	f, err := os.Open(file.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, file.MaxBytes))
	if err != nil || int64(len(data)) < file.MaxBytes {
		return data, err
	}
	// Probe one byte to distinguish an exact-size file from an oversized file.
	var extra [1]byte
	if _, err := io.ReadFull(f, extra[:]); errors.Is(err, io.EOF) {
		return data, nil
	} else if err != nil {
		return nil, err
	}
	return nil, config.ErrRead
}

func merge(k *lib.Koanf, data map[string]any, kind error, source string) error {
	if data == nil {
		return nil
	}
	values, err := copyData(reflect.ValueOf(data), 0)
	if err != nil {
		return failure(kind, source, "")
	}
	// The pinned Confmap/default merge currently cannot fail, but retain a safe
	// guard rather than discard an external library error.
	if err := k.Load(confmap.Provider(values.(map[string]any), ""), nil); err != nil {
		return failure(kind, source, "")
	}
	return nil
}

func bindings(env map[string]string) ([]string, error) {
	names := make([]string, 0, len(env))
	paths := make([]string, 0, len(env))
	for name, path := range env {
		if name == "" || strings.ContainsAny(name, "=\x00") {
			return nil, failure(config.ErrInvalidOptions, "env", "")
		}
		for _, part := range strings.Split(path, ".") {
			if !keyName(part) {
				return nil, failure(config.ErrInvalidOptions, "env", "")
			}
		}
		for _, existing := range paths {
			if pathsOverlap(path, existing) {
				return nil, failure(config.ErrInvalidOptions, "env", "")
			}
		}
		names = append(names, name)
		paths = append(paths, path)
	}
	sort.Strings(names)
	return names, nil
}

func safeField(name string, fields map[string]struct{}) string {
	best := ""
	for field := range fields {
		if (name == field || strings.HasPrefix(name, field+".") || strings.HasPrefix(name, field+"[")) && len(field) > len(best) {
			best = field
		}
	}
	return best
}

// Resolve exact schema paths before reading variables. Maps explicitly allow
// dynamic entry names; only map[string]any permits arbitrary further nesting.
func pathType(t reflect.Type, path string) reflect.Type {
	for _, part := range strings.Split(path, ".") {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		switch t.Kind() {
		case reflect.Struct:
			var next reflect.Type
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
				if name == part {
					next = f.Type
					break
				}
			}
			if next == nil {
				return nil
			}
			t = next
		case reflect.Map:
			t = t.Elem()
		case reflect.Interface:
			return t
		default:
			return nil
		}
	}
	return t
}

func failure(kind error, source, field string) *config.Error {
	return &config.Error{Kind: kind, Source: source, Field: field}
}
