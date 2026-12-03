// Package server assembles an instance-owned Gomnium application. New validates
// configuration; Init constructs infrastructure; applications register routes and
// jobs before Start or Run freezes routing and begins serving. No global defaults,
// migrations, catalog publication or business endpoints are installed implicitly.
package server

import (
	"fmt"
	"net"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gomnium/gomnium/config"
	"github.com/gomnium/gomnium/config/koanf"
	"github.com/gomnium/gomnium/router/middleware/cors"
)

// Config is private application configuration. Never serialize it to clients.
// Start with DefaultConfig for typed construction. File loads apply the same
// defaults through Config/Koanf; unknown fields and invalid values fail closed.
type Config struct {
	Administration AdministrationConfig `koanf:"administration"`
	Plugins        []string             `koanf:"plugins"`
	Grid           GridConfig           `koanf:"grid"`
	App            AppConfig            `koanf:"app"`
	Server         ServerConfig         `koanf:"server"`
	HTTP           HTTPConfig           `koanf:"http"`
	Database       DatabaseConfig       `koanf:"database"`
	Cache          CacheConfig          `koanf:"cache"`
	Scheduler      SchedulerConfig      `koanf:"scheduler"`
	Mailer         MailerConfig         `koanf:"mailer"`
	Locale         LocaleConfig         `koanf:"locale"`
	Logging        LoggingConfig        `koanf:"logging"`
}

// GridConfig supplies application-wide defaults for grid constructors. Zero uses the grid package default.
type GridConfig struct {
	PageSize int `koanf:"page_size"`
}

type AdministrationConfig struct {
	InactivityDays int `koanf:"inactivity_days"`
}

type AppConfig struct {
	Name        string `koanf:"name"`
	Version     string `koanf:"version"`
	Environment string `koanf:"environment"`
}
type ServerConfig struct {
	Host            string        `koanf:"host"`
	Port            int           `koanf:"port"`
	ShutdownTimeout time.Duration `koanf:"shutdown_timeout"`
	InitTimeout     time.Duration `koanf:"init_timeout"`
	Banner          BannerConfig  `koanf:"banner"`
}

// BannerConfig controls automatic startup output. Empty Style is accepted as
// auto for existing typed configuration. DefaultConfig and Load show components.
type BannerConfig struct {
	Enabled        bool       `koanf:"enabled"`
	Style          string     `koanf:"style"` // auto, large, compact, plain
	Color          string     `koanf:"color"` // auto, on, off; NO_COLOR always wins
	ShowComponents bool       `koanf:"show_components"`
	Logo           CustomLogo `koanf:"logo"`
	Subtitle       string     `koanf:"subtitle"`
}

// CustomLogo selects one application-owned UTF-8 source. File is a confined
// relative resource name, loaded only during Init (using Options.BannerFS when
// supplied). Text works directly with RenderBanner. Empty sources retain Gomnium.
type CustomLogo struct {
	Text  string `koanf:"text"`
	File  string `koanf:"file"`
	Color string `koanf:"color"` // empty/auto, gradient, plain; global color policy wins
}
type HTTPConfig struct {
	ReadHeaderTimeout time.Duration  `koanf:"read_header_timeout"`
	ReadTimeout       time.Duration  `koanf:"read_timeout"`
	WriteTimeout      time.Duration  `koanf:"write_timeout"`
	IdleTimeout       time.Duration  `koanf:"idle_timeout"`
	MaxHeaderBytes    int            `koanf:"max_header_bytes"`
	CORS              CORSConfig     `koanf:"cors"`
	Static            []StaticConfig `koanf:"static"`
	SPA               SPAConfig      `koanf:"spa"`
	Health            HealthConfig   `koanf:"health"`
	PublicConfigPath  string         `koanf:"public_config_path"`
}
type CORSConfig struct {
	Enabled        bool          `koanf:"enabled"`
	Origins        []string      `koanf:"origins"`
	Methods        []string      `koanf:"methods"`
	Headers        []string      `koanf:"headers"`
	ExposedHeaders []string      `koanf:"exposed_headers"`
	Credentials    bool          `koanf:"credentials"`
	MaxAge         time.Duration `koanf:"max_age"`
}

func (c CORSConfig) options() cors.Options {
	return cors.Options{AllowedOrigins: c.Origins, AllowedMethods: c.Methods, AllowedHeaders: c.Headers, ExposedHeaders: c.ExposedHeaders, AllowCredentials: c.Credentials, MaxAge: c.MaxAge}
}

// StaticConfig selects exactly one dedicated directory or file. Directory URL
// paths may end in /. Files (including favicons) use exact paths. CacheControl
// defaults to no-cache; choose immutable only for content-addressed assets.
type StaticConfig struct {
	Path         string `koanf:"path"`
	Directory    string `koanf:"directory"`
	File         string `koanf:"file"`
	CacheControl string `koanf:"cache_control"`
}
type SPAConfig struct {
	Enabled         bool     `koanf:"enabled"`
	Directory       string   `koanf:"directory"`
	Index           string   `koanf:"index"`
	Prefix          string   `koanf:"prefix"`
	ExcludePrefixes []string `koanf:"exclude_prefixes"`
}
type HealthConfig struct {
	Enabled   bool          `koanf:"enabled"`
	LivePath  string        `koanf:"live_path"`
	ReadyPath string        `koanf:"ready_path"`
	Timeout   time.Duration `koanf:"timeout"`
}

// ProviderConfig delegates options to the module's existing Registry decoder.
// Database postgres has a Server-local conversion for its typed-only Options;
// keys are snake_case Go field names (url, max_open_conns, connect_timeout, ...).
type ProviderConfig struct {
	Provider string         `koanf:"provider"`
	Options  map[string]any `koanf:"options"`
	Disabled bool           `koanf:"disabled"`
}
type DatabaseConfig struct {
	Default     string                    `koanf:"default"`
	Connections map[string]ProviderConfig `koanf:"connections"`
}
type CacheConfig struct {
	Default   string                    `koanf:"default"`
	Providers map[string]ProviderConfig `koanf:"providers"`
}
type SchedulerConfig struct {
	DatabaseCheckInterval time.Duration  `koanf:"database_check_interval"`
	Enabled               bool           `koanf:"enabled"`
	Provider              string         `koanf:"provider"`
	Options               map[string]any `koanf:"options"`
}
type MailerConfig struct {
	Enabled         bool          `koanf:"enabled"`
	From            string        `koanf:"from"`
	MessageIDDomain string        `koanf:"message_id_domain"`
	Timeout         time.Duration `koanf:"timeout"`
	SMTP            SMTPConfig    `koanf:"smtp"`
}
type SMTPConfig struct {
	Host           string        `koanf:"host"`
	Port           int           `koanf:"port"`
	Username       string        `koanf:"username"`
	Password       string        `koanf:"password"`
	TLSMode        string        `koanf:"tls_mode"`
	AuthMechanism  string        `koanf:"auth_mechanism"`
	ConnectTimeout time.Duration `koanf:"connect_timeout"`
	SendTimeout    time.Duration `koanf:"send_timeout"`
}

// LocaleConfig hosts already published catalogs; it never writes catalogs or
// initializes an administrative store. Inject a Translator for in-process use.
type LocaleConfig struct {
	PublicDirectory string `koanf:"public_directory"`
	Path            string `koanf:"path"`
}
type LoggingConfig struct {
	Level  string `koanf:"level"`
	Format string `koanf:"format"`
}

func DefaultConfig() Config {
	return Config{
		App:       AppConfig{Name: "Gomnium", Environment: "development"},
		Server:    ServerConfig{Host: "127.0.0.1", Port: 8080, ShutdownTimeout: 20 * time.Second, InitTimeout: 30 * time.Second, Banner: BannerConfig{Enabled: true, Style: "auto", Color: "auto", ShowComponents: true}},
		HTTP:      HTTPConfig{ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, Health: HealthConfig{Enabled: true, LivePath: "/health/live", ReadyPath: "/health/ready", Timeout: 2 * time.Second}, SPA: SPAConfig{Index: "index.html", Prefix: "/"}},
		Scheduler: SchedulerConfig{Provider: "gocron"},
		Locale:    LocaleConfig{Path: "/locales"},
		Logging:   LoggingConfig{Level: "info", Format: "text"},
	}
}

// Load reads YAML, TOML or JSON through Config/Koanf. Precedence is Server
// defaults, caller defaults, files, environment, explicit overrides. File paths
// are relative to the process working directory. No ${VAR} interpolation occurs;
// use explicit Env bindings for credentials and named provider maps.
func Load(o koanf.Options) (Config, error) {
	d := DefaultConfig()
	defaults := map[string]any{
		"app":       map[string]any{"name": d.App.Name, "environment": d.App.Environment},
		"server":    map[string]any{"host": d.Server.Host, "port": d.Server.Port, "shutdown_timeout": d.Server.ShutdownTimeout, "init_timeout": d.Server.InitTimeout, "banner": map[string]any{"enabled": true, "style": "auto", "color": "auto", "show_components": true}},
		"http":      map[string]any{"read_header_timeout": d.HTTP.ReadHeaderTimeout, "read_timeout": d.HTTP.ReadTimeout, "write_timeout": d.HTTP.WriteTimeout, "idle_timeout": d.HTTP.IdleTimeout, "health": map[string]any{"enabled": true, "live_path": d.HTTP.Health.LivePath, "ready_path": d.HTTP.Health.ReadyPath, "timeout": d.HTTP.Health.Timeout}, "spa": map[string]any{"index": "index.html", "prefix": "/"}},
		"scheduler": map[string]any{"provider": "gocron"}, "locale": map[string]any{"path": "/locales"}, "logging": map[string]any{"level": "info", "format": "text"},
	}
	mergeDefaults(defaults, o.Defaults)
	o.Defaults = defaults
	p, err := koanf.New(o)
	if err != nil {
		return Config{}, failure("configuration sources", err)
	}
	c, err := config.Load[Config](p, nil)
	if err != nil {
		return Config{}, failure("configuration load", err)
	}
	return c, c.Validate()
}

// NewFromFile is New with Load using GOMNIUM_ schema-derived overrides. For
// custom bindings or injected resources, call Load and then New(Options).
func NewFromFile(name string) (*Server, error) {
	c, err := Load(koanf.Options{Files: []koanf.File{{Path: name}}, EnvPrefix: "GOMNIUM"})
	if err != nil {
		return nil, err
	}
	return New(Options{Config: c})
}

func invalid(field string) error { return fmt.Errorf("%w: %s", ErrConfiguration, field) }
func label(s string) bool {
	return strings.TrimSpace(s) != "" && len(s) <= 128 && utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) })
}
func urlPath(s string) bool {
	return strings.HasPrefix(s, "/") && path.Clean(s) == s && !strings.ContainsAny(s, "{}\\%?#") && !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}
func (c Config) Validate() error {
	if c.Administration.InactivityDays < 0 || c.Administration.InactivityDays > 3650 {
		return invalid("administration.inactivity_days")
	}
	if c.Grid.PageSize < 0 || c.Grid.PageSize > 1000 {
		return invalid("grid.page_size")
	}
	if c.Scheduler.DatabaseCheckInterval < 0 || c.Scheduler.DatabaseCheckInterval > 0 && !c.Scheduler.Enabled {
		return invalid("scheduler.database_check_interval")
	}
	if !label(c.App.Name) || !label(c.App.Environment) || !utf8.ValidString(c.App.Version) || len(c.App.Version) > 128 || strings.ContainsFunc(c.App.Version, unicode.IsControl) {
		return invalid("app identity")
	}
	if c.Server.Host != "" && net.ParseIP(c.Server.Host) == nil && !hostname(c.Server.Host) {
		return invalid("server.host")
	}
	if c.Server.Port < 0 || c.Server.Port > 65535 {
		return invalid("server.port")
	}
	if c.Server.ShutdownTimeout <= 0 || c.Server.InitTimeout <= 0 {
		return invalid("server timeouts")
	}
	if c.HTTP.ReadHeaderTimeout <= 0 || c.HTTP.ReadTimeout < 0 || c.HTTP.WriteTimeout < 0 || c.HTTP.IdleTimeout < 0 || c.HTTP.MaxHeaderBytes < 0 {
		return invalid("http timeouts/headers")
	}
	if style := c.Server.Banner.Style; style != "" && style != "auto" && style != "large" && style != "compact" && style != "plain" {
		return invalid("server.banner.style")
	}
	if c.Server.Banner.Color != "auto" && c.Server.Banner.Color != "on" && c.Server.Banner.Color != "off" {
		return invalid("server.banner.color")
	}
	if err := validateBranding(c.Server.Banner); err != nil {
		return err
	}
	if c.HTTP.CORS.Enabled {
		if _, err := cors.New(c.HTTP.CORS.options()); err != nil {
			return failure("http.cors", err)
		}
	}
	seen := map[string]bool{}
	add := func(p string) error {
		if !urlPath(p) || p == "/" || seen[p] {
			return invalid("duplicate or invalid HTTP mount")
		}
		seen[p] = true
		return nil
	}
	for _, s := range c.HTTP.Static {
		if (s.Directory == "") == (s.File == "") || strings.ContainsFunc(s.CacheControl, unicode.IsControl) {
			return invalid("http.static source/cache_control")
		}
		p := s.Path
		if s.Directory != "" {
			p = strings.TrimSuffix(p, "/")
		} else if strings.HasSuffix(p, "/") && p != "/" {
			return invalid("http.static file path")
		}
		if s.File != "" && p == "/" {
			if seen[p] {
				return invalid("duplicate HTTP mount")
			}
			seen[p] = true
		} else if err := add(p); err != nil {
			return err
		}
	}
	if c.Locale.PublicDirectory != "" {
		if err := add(c.Locale.Path); err != nil {
			return err
		}
	}
	if c.HTTP.Health.Timeout <= 0 {
		return invalid("http.health.timeout")
	}
	if c.HTTP.Health.Enabled {
		if err := add(c.HTTP.Health.LivePath); err != nil {
			return err
		}
		if err := add(c.HTTP.Health.ReadyPath); err != nil {
			return err
		}
	}
	if c.HTTP.PublicConfigPath != "" {
		if err := add(c.HTTP.PublicConfigPath); err != nil {
			return err
		}
	}
	if c.HTTP.SPA.Enabled {
		if !urlPath(c.HTTP.SPA.Prefix) {
			return invalid("http.spa.prefix")
		}
		if !safeName(c.HTTP.SPA.Index) {
			return invalid("http.spa.index")
		}
		for _, p := range c.HTTP.SPA.ExcludePrefixes {
			if !urlPath(p) || p == "/" {
				return invalid("http.spa.exclude_prefixes")
			}
		}
	}
	return nil
}
func hostname(s string) bool {
	if len(s) > 253 {
		return false
	}
	for _, p := range strings.Split(s, ".") {
		if p == "" || len(p) > 63 || p[0] == '-' || p[len(p)-1] == '-' {
			return false
		}
		for _, r := range p {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

// Compose source defaults; all source parsing, environment handling, decoding and
// validation of source shapes remain Config/Koanf responsibilities.
func mergeDefaults(dst, src map[string]any) {
	for k, v := range src {
		a, aok := dst[k].(map[string]any)
		b, bok := v.(map[string]any)
		if aok && bok {
			mergeDefaults(a, b)
		} else {
			dst[k] = v
		}
	}
}
