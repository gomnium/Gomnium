package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/gomnium/gomnium/config/koanf"
	"github.com/gomnium/gomnium/mailer"
	"github.com/gomnium/gomnium/scheduler"
)

func bannerFixture() BannerInfo {
	return BannerInfo{Application: "Gomnium Demo", Version: "v1.2.3", Environment: "development", Address: "http://127.0.0.1:43210", State: Running, Components: []BannerComponent{{"Database", "initialized"}, {"Cache", "initialized"}, {"Router", "ready"}, {"Auth", "configured"}, {"Locale", "configured"}, {"Mailer", "disabled"}, {"Scheduler", "running"}}}
}
func bannerOptions(style string) BannerConfig {
	return BannerConfig{Enabled: true, Style: style, Color: "off", ShowComponents: true}
}
func renderTest(t *testing.T, info BannerInfo, o BannerConfig, caps bannerTerminal) string {
	t.Helper()
	var b bytes.Buffer
	must(t, renderBanner(&b, info, o, caps))
	return b.String()
}
func stripANSI(s string) string { return regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(s, "") }

func TestApprovedLogoSpellingAndAlignment(t *testing.T) {
	// An independent exact copy guards against accidental changes to the approved
	// G/O/M/N/I/U/M glyphs and their six baseline-aligned rows.
	expected := ` ██████╗  ██████╗ ███╗   ███╗███╗   ██╗██╗██╗   ██╗███╗   ███╗
██╔════╝ ██╔═══██╗████╗ ████║████╗  ██║██║██║   ██║████╗ ████║
██║  ███╗██║   ██║██╔████╔██║██╔██╗ ██║██║██║   ██║██╔████╔██║
██║   ██║██║   ██║██║╚██╔╝██║██║╚██╗██║██║██║   ██║██║╚██╔╝██║
╚██████╔╝╚██████╔╝██║ ╚═╝ ██║██║ ╚████║██║╚██████╔╝██║ ╚═╝ ██║
 ╚═════╝  ╚═════╝ ╚═╝     ╚═╝╚═╝  ╚═══╝╚═╝ ╚═════╝ ╚═╝     ╚═╝`
	if boldLogo != expected {
		t.Fatal("approved artwork changed")
	}
	rows := strings.Split(boldLogo, "\n")
	if len(rows) != 6 {
		t.Fatal(len(rows))
	}
	for _, row := range rows {
		if utf8.RuneCountInString(row) != 62 || strings.Contains(row, "\t") {
			t.Fatal("not 62 monospaced cells", row)
		}
	}
	// Read the seven glyph boundaries explicitly, including I (3 cells) and U.
	tops := []string{" ██████╗ ", " ██████╗ ", "███╗   ███╗", "███╗   ██╗", "██╗", "██╗   ██╗", "███╗   ███╗"}
	offset := 0
	for glyph, top := range tops {
		cells := utf8.RuneCountInString(top)
		if string([]rune(rows[0])[offset:offset+cells]) != top {
			t.Fatal("GOMNIUM glyph", glyph)
		}
		offset += cells
	}
	if offset != logoWidth {
		t.Fatal("glyph boundaries", offset)
	}
}

func TestBannerGoldenStyles(t *testing.T) {
	for _, style := range []string{"large", "compact", "plain"} {
		t.Run(style, func(t *testing.T) {
			actual := renderTest(t, bannerFixture(), bannerOptions(style), bannerTerminal{})
			golden, err := os.ReadFile(filepath.Join("testdata", "banner", style+".txt"))
			must(t, err)
			if actual != string(golden) {
				t.Fatalf("%s banner differs from golden:\n%s", style, actual)
			}
			if strings.Contains(actual, "\t") || strings.Contains(actual, "\x1b") {
				t.Fatal("uncolored alignment")
			}
			if style == "plain" {
				for _, r := range actual {
					if r > 127 {
						t.Fatal("non-ASCII plain output", r)
					}
				}
			}
		})
	}
}

func TestBannerAutomaticWidthAndCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name   string
		caps   bannerTerminal
		prefix string
	}{
		{"wide", bannerTerminal{tty: true, unicode: true, width: 100}, " ██████╗"},
		{"exact", bannerTerminal{tty: true, unicode: true, width: 62}, " ██████╗"},
		{"narrow", bannerTerminal{tty: true, unicode: true, width: 61}, "╭"},
		{"unknown-width", bannerTerminal{tty: true, unicode: true}, "╭"},
		{"redirected", bannerTerminal{unicode: true, width: 100}, "+"},
		{"unknown-encoding", bannerTerminal{tty: true, width: 100}, "+"},
		{"tiny", bannerTerminal{tty: true, unicode: true, width: 20}, "GOMNIUM\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := bannerOptions("auto")
			got := renderTest(t, bannerFixture(), o, tc.caps)
			if !strings.HasPrefix(got, tc.prefix) {
				t.Fatal(got)
			}
			if tc.name == "tiny" && !strings.Contains(got, "GO APPLICATION\nFRAMEWORK") {
				t.Fatal(got)
			}
		})
	}
	for _, style := range []string{"compact", "plain"} {
		got := renderTest(t, bannerFixture(), bannerOptions(style), bannerTerminal{width: 28})
		for _, row := range strings.Split(got, "\n")[:4] {
			if utf8.RuneCountInString(row) != 28 {
				t.Fatal(style, row)
			}
		}
	}
	if strings.HasPrefix(renderTest(t, bannerFixture(), bannerOptions("large"), bannerTerminal{width: 20}), boldLogo) {
		t.Fatal("large artwork overflowed measured width")
	}
}

func TestBannerHorizontalGradient(t *testing.T) {
	for _, trueColor := range []bool{false, true} {
		o := bannerOptions("large")
		o.Color = "on"
		colored := renderTest(t, bannerFixture(), o, bannerTerminal{trueColor: trueColor})
		o.Color = "off"
		plain := renderTest(t, bannerFixture(), o, bannerTerminal{})
		if stripANSI(colored) != plain {
			t.Fatal("ANSI changed visible content/alignment")
		}
		if trueColor {
			if !strings.Contains(colored, "\x1b[38;2;") {
				t.Fatal("no truecolor")
			}
			for _, anchor := range []struct {
				column int
				want   string
			}{{0, "\x1b[38;2;103;232;249m"}, {31, "\x1b[38;2;96;165;250m"}, {62, "\x1b[38;2;167;139;250m"}} {
				if got := gradient(anchor.column, 63, true); got != anchor.want {
					t.Fatal(got, anchor.want)
				}
			}
		} else {
			for _, code := range []string{"96", "94", "95"} {
				if !strings.Contains(colored, "\x1b["+code+"m") {
					t.Fatal(code)
				}
			}
			if strings.Contains(colored, "38;2") {
				t.Fatal("ANSI fallback used truecolor")
			}
		}
		rows := strings.Split(colored, "\n")[:6]
		for _, row := range rows {
			if utf8.RuneCountInString(stripANSI(row)) != 62 {
				t.Fatal("gradient counted bytes instead of cells")
			}
		}
	}
	for _, caps := range []bannerTerminal{{noColor: true, tty: true}, {}} {
		o := bannerOptions("compact")
		o.Color = "auto"
		if strings.Contains(renderTest(t, bannerFixture(), o, caps), "\x1b") {
			t.Fatal("auto emitted ANSI without support")
		}
	}
}

func TestBannerEnvironmentDetection(t *testing.T) {
	for _, key := range []string{"TERM", "COLORTERM", "LC_ALL", "LC_CTYPE", "LANG", "NO_COLOR", "COLUMNS"} {
		t.Setenv(key, "")
	}
	must(t, os.Unsetenv("NO_COLOR"))
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("LANG", "en_US.UTF-8")
	t.Setenv("COLORTERM", "truecolor")
	t.Setenv("COLUMNS", "999")
	caps := detectBannerTerminal(io.Discard)
	if caps.tty || caps.width != 0 || !caps.unicode || !caps.trueColor {
		t.Fatal(caps)
	}
	o := bannerOptions("auto")
	o.Color = "auto"
	var b bytes.Buffer
	must(t, RenderBanner(&b, bannerFixture(), o))
	if !strings.HasPrefix(b.String(), "+") || strings.Contains(b.String(), "\x1b") {
		t.Fatal("redirected output", b.String())
	}
	o.Style = "large"
	o.Color = "on"
	b.Reset()
	must(t, RenderBanner(&b, bannerFixture(), o))
	if !strings.Contains(b.String(), "\x1b[38;2;") {
		t.Fatal("explicit truecolor")
	}
	t.Setenv("NO_COLOR", "")
	b.Reset()
	must(t, RenderBanner(&b, bannerFixture(), o))
	if strings.Contains(b.String(), "\x1b") {
		t.Fatal("NO_COLOR")
	}
	must(t, os.Unsetenv("NO_COLOR"))
	t.Setenv("TERM", "dumb")
	b.Reset()
	must(t, RenderBanner(&b, bannerFixture(), o))
	if strings.Contains(b.String(), "\x1b") {
		t.Fatal("dumb color")
	}
	t.Setenv("TERM", "xterm")
	t.Setenv("COLORTERM", "")
	t.Setenv("LC_ALL", "C")
	if detectBannerTerminal(io.Discard).unicode {
		t.Fatal("LC_ALL precedence")
	}
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_CTYPE", "C.UTF8")
	if !detectBannerTerminal(io.Discard).unicode {
		t.Fatal("LC_CTYPE")
	}
	for _, locale := range []string{"ja_JP.UTF-8", "zh-CN.utf8", "ko.KR.utf8"} {
		t.Setenv("LC_ALL", locale)
		if detectBannerTerminal(io.Discard).unicode {
			t.Fatal("ambiguous wide locale", locale)
		}
	}
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_CTYPE", "")
	t.Setenv("TERM", "xterm-direct")
	if !detectBannerTerminal(io.Discard).trueColor {
		t.Fatal("direct color")
	}
	t.Setenv("TERM", "")
	if detectBannerTerminal(io.Discard).tty {
		t.Fatal("unknown terminal")
	}
	devnull, err := os.Open(os.DevNull)
	must(t, err)
	defer devnull.Close()
	caps = detectBannerTerminal(devnull)
	if caps.tty || caps.width != 0 {
		t.Fatal("nonterminal character device", caps)
	}
}

func TestBannerValidationAndDisabledOutput(t *testing.T) {
	if err := RenderBanner(errorWriter{}, BannerInfo{}, BannerConfig{}); err != nil {
		t.Fatal("disabled renderer touched output", err)
	}
	if err := RenderBanner(nil, bannerFixture(), bannerOptions("plain")); err == nil {
		t.Fatal("nil writer")
	}
	if err := RenderBanner(errorWriter{}, bannerFixture(), bannerOptions("plain")); err == nil {
		t.Fatal("writer error")
	}
	for _, mutate := range []func(*BannerInfo){
		func(i *BannerInfo) { i.Application = "\x1b[31msecret" }, func(i *BannerInfo) { i.Version = "" }, func(i *BannerInfo) { i.State = "unknown" },
		func(i *BannerInfo) { i.Address = "http://name:password@host:80" }, func(i *BannerInfo) { i.Address = "http://host:80?token=secret" }, func(i *BannerInfo) { i.Address = "http://%bad" }, func(i *BannerInfo) { i.Address = "secret:0" }, func(i *BannerInfo) { i.Address = "missing-port" },
		func(i *BannerInfo) { i.Components = make([]BannerComponent, 33) }, func(i *BannerInfo) { i.Components = []BannerComponent{{"Bad\n", "ready"}} }, func(i *BannerInfo) { i.Components = []BannerComponent{{"", "ready"}} }, func(i *BannerInfo) { i.Components = []BannerComponent{{"Router", "password-secret"}} },
	} {
		i := bannerFixture()
		mutate(&i)
		var b bytes.Buffer
		err := RenderBanner(&b, i, bannerOptions("plain"))
		if err == nil || b.Len() != 0 || strings.Contains(err.Error(), "secret") {
			t.Fatal(err, b.String())
		}
	}
	for _, o := range []BannerConfig{{Enabled: true, Style: "bad"}, {Enabled: true, Color: "bad"}} {
		if err := RenderBanner(io.Discard, bannerFixture(), o); err == nil {
			t.Fatal(o)
		}
	}
	// Empty new style preserves complete pre-existing typed banner literals.
	o := BannerConfig{Enabled: true, Color: "off"}
	must(t, RenderBanner(io.Discard, bannerFixture(), o))
	for _, mutate := range []func(*BannerInfo){func(i *BannerInfo) { i.State = Failed }, func(i *BannerInfo) { i.State = Starting }, func(i *BannerInfo) { i.Address = "" }, func(i *BannerInfo) { i.Components = []BannerComponent{{"Cache", "failed"}} }} {
		i := bannerFixture()
		mutate(&i)
		o := bannerOptions("large")
		o.ShowComponents = false
		o.Color = "on"
		out := renderTest(t, i, o, bannerTerminal{})
		if strings.Contains(out, "Application ready") {
			t.Fatal("false readiness", out)
		}
	}
}

func TestBannerSnapshotsAndConcurrentRendering(t *testing.T) {
	s := newApp(t, Options{})
	before := s.State()
	info := s.bannerInfo()
	if info.Components[0].Status != "configured" {
		t.Fatal(info)
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for range 10 {
				var b bytes.Buffer
				must(t, RenderBanner(&b, info, bannerOptions("plain")))
			}
		})
	}
	wg.Wait()
	if s.State() != before {
		t.Fatal("renderer mutated application")
	}
	must(t, s.Init(t.Context()))
	must(t, s.Start(t.Context()))
	info = s.bannerInfo()
	if info.Address != "http://"+s.Address() || strings.HasSuffix(info.Address, ":0") || info.State != Running {
		t.Fatal(info)
	}
	info.Components[0].Status = "failed"
	if s.bannerInfo().Components[0].Status != "ready" {
		t.Fatal("snapshot retained application state")
	}
	if !strings.Contains(renderTest(t, s.bannerInfo(), bannerOptions("plain"), bannerTerminal{}), "Application ready") {
		t.Fatal("successful startup omitted ready")
	}
	// Only an address, not a guessed scheme, is emitted for injected listeners.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	s = newApp(t, Options{Listener: l})
	must(t, s.Init(t.Context()))
	must(t, s.Start(t.Context()))
	if s.bannerInfo().Address != l.Addr().String() {
		t.Fatal("guessed injected listener protocol")
	}
}

func TestBannerDuringInitialization(t *testing.T) {
	c := testConfig()
	c.Cache = CacheConfig{Providers: map[string]ProviderConfig{"main": {Provider: "memory", Options: map[string]any{"gc_interval": "-1s"}}}}
	entered, release := make(chan struct{}), make(chan struct{})
	s := newApp(t, Options{Config: c, Components: []Component{{Name: "wait", Init: func(context.Context, *Server) error { close(entered); <-release; return nil }}}})
	done := make(chan error, 1)
	go func() { done <- s.Init(context.Background()) }()
	<-entered
	info := s.bannerInfo()
	if info.Components[0] != (BannerComponent{"Cache", "configured"}) {
		t.Fatal("partial initialization claimed success", info)
	}
	close(release)
	must(t, <-done)
	if s.bannerInfo().Components[0].Status != "initialized" {
		t.Fatal("successful initialization not reflected")
	}
}

func TestBannerConfigurationAndStartupFailure(t *testing.T) {
	c, err := Load(koanf.Options{Overrides: map[string]any{"server": map[string]any{"banner": map[string]any{"style": "compact", "show_components": false}}}})
	must(t, err)
	if c.Server.Banner.Style != "compact" || c.Server.Banner.ShowComponents {
		t.Fatal(c.Server.Banner)
	}
	defaults := DefaultConfig()
	if defaults.Server.Banner.Style != "auto" || !defaults.Server.Banner.ShowComponents {
		t.Fatal(defaults.Server.Banner)
	}
	for _, style := range []string{"auto", "large", "compact", "plain", ""} {
		c := testConfig()
		c.Server.Banner.Style = style
		must(t, c.Validate())
	}
	c.Server.Banner.Style = "invalid"
	if err = c.Validate(); !errors.Is(err, ErrConfiguration) {
		t.Fatal(err)
	}
	var b bytes.Buffer
	c = testConfig()
	c.Server.Banner.Enabled = true
	s := newApp(t, Options{Config: c, Output: &b, Components: []Component{{Name: "failure", Start: func(context.Context) error { return errors.New("password-secret") }}}})
	must(t, s.Init(t.Context()))
	if b.Len() != 0 {
		t.Fatal("Init printed banner")
	}
	if err = s.Start(t.Context()); err == nil {
		t.Fatal("startup succeeded")
	}
	if b.Len() != 0 {
		t.Fatal("failed startup printed success", b.String())
	}
	// Every optional status is read from actual initialized services; configuration
	// secrets are not part of the immutable presentation snapshot.
	c = testConfig()
	c.Scheduler.Enabled = true
	c.Mailer.Enabled = true
	c.Mailer.SMTP.Password = "DO_NOT_LEAK"
	m, err := mailer.New(mailer.Options{Transport: mailer.TransportFunc(func(context.Context, mailer.Delivery) error { return nil })})
	must(t, err)
	p := &testScheduler{}
	s = newApp(t, Options{Config: c, Mailer: m, Scheduler: p})
	must(t, s.Init(t.Context()))
	got := s.bannerInfo()
	if !reflect.DeepEqual(got.Components, []BannerComponent{{"Router", "configured"}, {"Mailer", "configured"}, {"Scheduler", scheduler.Created.String()}}) {
		t.Fatal(got)
	}
	out := renderTest(t, got, bannerOptions("plain"), bannerTerminal{})
	if strings.Contains(out, "DO_NOT_LEAK") || strings.Contains(out, "Application ready") {
		t.Fatal(out)
	}
	o := bannerOptions("plain")
	o.ShowComponents = false
	out = renderTest(t, bannerFixture(), o, bannerTerminal{})
	if strings.Contains(out, "Database") || strings.Contains(out, "Scheduler") {
		t.Fatal(out)
	}
}
