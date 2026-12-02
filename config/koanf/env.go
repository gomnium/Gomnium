package koanf

import (
	"maps"
	"reflect"
	"sort"
	"strings"

	"github.com/gomnium/gomnium/config"
)

// Derive names from the schema, never by enumerating the process environment.
// This pass binds whole maps and lists before file I/O and checks schema ambiguity. Explicit mappings suppress overlapping automatic paths regardless
// of presence, so lookup order never determines precedence.
func environmentBindings(t reflect.Type, options Options) (map[string]string, error) {
	if options.EnvPrefix == "" {
		return options.Env, nil
	}
	automatic := make(map[string]string)
	var walk func(reflect.Type, string, map[reflect.Type]bool) bool
	walk = func(t reflect.Type, path string, visiting map[reflect.Type]bool) bool {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t.Kind() == reflect.Struct && !textType(t) {
			if visiting[t] {
				return true
			}
			visiting[t] = true
			defer delete(visiting, t)
			for i := 0; i < t.NumField(); i++ {
				f := t.Field(i)
				if f.PkgPath != "" || f.Tag.Get("koanf") == "-" {
					continue
				}
				name := f.Tag.Get("koanf")
				if name == "" {
					name = f.Name
				}
				// Restrict only automatic names. Explicit mappings still support
				// all otherwise valid schema keys without normalization.
				if !automaticSegment(name) {
					return false
				}
				full := name
				if path != "" {
					full = path + "." + name
				}
				if !walk(f.Type, full, visiting) {
					return false
				}
			}
			return true
		}
		name := options.EnvPrefix + strings.ToUpper(strings.ReplaceAll(path, ".", "__"))
		if _, exists := automatic[name]; exists {
			return false
		}
		automatic[name] = path
		return true
	}
	if !walk(t, "", make(map[reflect.Type]bool)) {
		return nil, failure(config.ErrInvalidOptions, "env", "")
	}
	result := maps.Clone(automatic)
	for name, path := range automatic {
		for _, explicit := range options.Env {
			if pathsOverlap(path, explicit) {
				delete(result, name)
				break
			}
		}
	}
	for name, path := range options.Env {
		if existing, ok := result[name]; ok && existing != path {
			return nil, failure(config.ErrInvalidOptions, "env", "")
		}
		result[name] = path
	}
	return result, nil
}

func pathsOverlap(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+".") || strings.HasPrefix(b, a+".")
}

// Keep custom text values as text through Koanf's intermediate map copies.
func environmentValue(target reflect.Type, raw string) (any, error) {
	converted, err := strictHook(reflect.TypeFor[envValue](), target, envValue(raw))
	if err != nil {
		return nil, err
	}
	for target.Kind() == reflect.Pointer {
		target = target.Elem()
	}
	if textType(target) {
		return raw, nil
	}
	return converted, nil
}

func automaticSegment(name string) bool {
	if strings.Contains(name, "__") {
		return false
	}
	for _, c := range name {
		if c != '_' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
	}
	return name != ""
}

// Configured map entries can supply additional leaf bindings after defaults and
// files are merged. Environment variables never invent aliases or array indices.
func configuredMapBindings(t reflect.Type, keys []string, options Options, schema map[string]string) ([]string, map[string]string, error) {
	if options.EnvPrefix == "" {
		return nil, nil, nil
	}
	entries := make(map[string]string)
	for _, path := range keys {
		segments := strings.Split(path, ".")
		namedEntry := false
		for i, segment := range segments {
			if !automaticSegment(segment) {
				namedEntry = false
				break
			}
			if i > 0 && !namedEntry {
				parent := pathType(t, strings.Join(segments[:i], "."))
				for parent != nil && parent.Kind() == reflect.Pointer {
					parent = parent.Elem()
				}
				namedEntry = parent != nil && parent.Kind() == reflect.Map
			}
		}
		if !namedEntry || pathType(t, path) == nil {
			continue
		}
		suppressed := false
		for _, explicit := range options.Env {
			if pathsOverlap(path, explicit) {
				suppressed = true
				break
			}
		}
		if suppressed {
			continue
		}
		name := options.EnvPrefix + strings.ToUpper(strings.Join(segments, "__"))
		if existing, ok := entries[name]; ok && existing != path {
			return nil, nil, failure(config.ErrInvalidOptions, "env", "")
		}
		if existing, ok := schema[name]; ok && existing != path {
			return nil, nil, failure(config.ErrInvalidOptions, "env", "")
		}
		entries[name] = path
	}
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, entries, nil
}
