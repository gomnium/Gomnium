package koanf

import (
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/go-viper/mapstructure/v2"
	"github.com/gomnium/gomnium/config"
)

// File selects an exact JSON/TOML/YAML path. Empty Format infers the extension;
// an explicit format is case-insensitive. Optional ignores absence only.
type File struct {
	Path     string `mapstructure:"path"`
	Format   string `mapstructure:"format"`
	Optional bool   `mapstructure:"optional"`
	// MaxBytes limits bytes read from this file. Zero means unlimited.
	MaxBytes int64 `mapstructure:"max_bytes"`
}

// Options configures a Koanf provider. New snapshots maps and slices without
// reading sources. Each Load reads selected files/environment anew and uses
// fresh local merge/decode state. LookupEnv is retained and must be concurrency
// safe. Validation of application values belongs to config.Load's callback.
type Options struct {
	Defaults map[string]any    `mapstructure:"defaults"`
	Files    []File            `mapstructure:"files"`
	Env      map[string]string `mapstructure:"env"`
	// EnvPrefix enables schema-derived names with uppercase path segments joined
	// by __. A nonempty prefix gets a trailing _ if one is missing. Explicit Env
	// bindings suppress overlapping automatic paths, even when absent.
	EnvPrefix string                      `mapstructure:"env_prefix"`
	LookupEnv func(string) (string, bool) `mapstructure:"-"`
	Overrides map[string]any              `mapstructure:"overrides"`
	// AllowUnknownFields lets Load decode into a subset of the configuration.
	// Sources still have to parse, and matched fields are decoded strictly.
	AllowUnknownFields bool `mapstructure:"allow_unknown_fields"`
}

// New constructs an independent provider and snapshots its options. It validates
// configuration of sources without reading files or environment variables. Load
// performs source I/O and destination-specific decoding. No Close is needed.
func New(options Options) (config.Provider, error) {
	o := options
	if strings.ContainsAny(options.EnvPrefix, "=\x00") {
		return nil, failure(config.ErrInvalidOptions, "env", "")
	}
	if o.EnvPrefix != "" && !strings.HasSuffix(o.EnvPrefix, "_") {
		o.EnvPrefix += "_"
	}
	if options.Defaults != nil {
		data, err := copyData(reflect.ValueOf(options.Defaults), 0)
		if err != nil {
			return nil, failure(config.ErrInvalidOptions, "defaults", "")
		}
		o.Defaults = data.(map[string]any)
	}
	if options.Overrides != nil {
		data, err := copyData(reflect.ValueOf(options.Overrides), 0)
		if err != nil {
			return nil, failure(config.ErrInvalidOptions, "overrides", "")
		}
		o.Overrides = data.(map[string]any)
	}
	if _, err := bindings(options.Env); err != nil {
		return nil, err
	}
	o.Env = maps.Clone(options.Env)
	o.Files = slices.Clone(options.Files)
	for i := range o.Files {
		f := &o.Files[i]
		f.Format = strings.ToLower(f.Format)
		if f.Format == "" {
			f.Format = strings.ToLower(strings.TrimPrefix(filepath.Ext(f.Path), "."))
		}
		if f.Format == "yml" {
			f.Format = "yaml"
		}
		if f.Path == "" || f.MaxBytes < 0 || f.Format != "json" && f.Format != "toml" && f.Format != "yaml" {
			return nil, failure(config.ErrInvalidOptions, fmt.Sprintf("file[%d]", i), "")
		}
	}
	return &provider{options: o}, nil
}

func decodeOptions(data map[string]any) (Options, error) {
	var o Options
	d, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		Result: &o, TagName: "mapstructure", ErrorUnused: true, DisableUnmarshaler: true,
		MatchName: func(a, b string) bool { return a == b },
		DecodeHook: func(from, to reflect.Type, value any) (any, error) {
			// JSON option maps commonly carry numbers as float64. Refuse a
			// lossy conversion: e.g. 0.5 bytes would become 0 (unlimited).
			if to.Kind() == reflect.Int64 && (from.Kind() == reflect.Float32 || from.Kind() == reflect.Float64) {
				n := reflect.ValueOf(value).Float()
				if n != math.Trunc(n) || n < 0 || n >= 1<<63 {
					return nil, config.ErrInvalidOptions
				}
			}
			return value, nil
		},
	})
	if err != nil {
		return Options{}, failure(config.ErrInvalidOptions, "options", "")
	}
	if err := d.Decode(data); err != nil {
		return Options{}, failure(config.ErrInvalidOptions, "options", "")
	}
	return o, nil
}
