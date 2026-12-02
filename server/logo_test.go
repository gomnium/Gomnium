package server

import (
	"bytes"
	"embed"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/gomnium/gomnium/config/koanf"
	"github.com/rivo/uniseg"
)

//go:embed testdata/banner/acme.txt
var brandingAssets embed.FS

func customBanner(text string) BannerConfig {
	o := bannerOptions("large")
	o.Logo = CustomLogo{Text: text, Color: "gradient"}
	o.Subtitle = "Management Platform"
	return o
}

func TestCustomLogoTextSubtitleAndCredit(t *testing.T) {
	art := "  /ACME/\n /____/ "
	for _, style := range []string{"auto", "large", "compact", "plain"} {
		t.Run(style, func(t *testing.T) {
			o := customBanner(art)
			o.Style = style
			out := renderTest(t, bannerFixture(), o, bannerTerminal{tty: true, unicode: true, width: 80})
			if style != "compact" && !strings.HasPrefix(out, art+"\n") {
				t.Fatal("artwork changed", out)
			}
			credit := "Built with Gomnium · gomnium.dev"
			if style == "plain" {
				credit = "Built with Gomnium - gomnium.dev"
			}
			if strings.Count(out, credit) != 1 || !strings.HasSuffix(out, credit+"\n") {
				t.Fatal("missing/duplicate footer credit", out)
			}
			if !strings.Contains(out, "Management Platform\n") || strings.Contains(out, boldLogo) || strings.Contains(out, "GO APPLICATION FRAMEWORK") {
				t.Fatal(out)
			}
			if strings.Index(out, "Application ready") > strings.Index(out, "Built with") {
				t.Fatal("credit is not after status")
			}
		})
	}
	o := customBanner("ACME")
	o.Subtitle = ""
	if !strings.Contains(renderTest(t, bannerFixture(), o, bannerTerminal{}), "\nGomnium Demo\n") {
		t.Fatal("default subtitle should identify application")
	}
	defaultOutput := renderTest(t, bannerFixture(), bannerOptions("large"), bannerTerminal{})
	if !strings.HasPrefix(defaultOutput, boldLogo) || strings.Contains(defaultOutput, "Built with") {
		t.Fatal("default branding changed")
	}
	var disabled bytes.Buffer
	o.Enabled = false
	must(t, RenderBanner(&disabled, bannerFixture(), o))
	if disabled.Len() != 0 {
		t.Fatal("disabled custom branding printed")
	}
}

func TestCustomLogoGradientWidthAndAtomicClusters(t *testing.T) {
	art := "界e\u0301👩‍💻\nABC"
	parsed, err := parseLogo(art)
	must(t, err)
	if parsed.columns != 5 || parsed.ascii {
		t.Fatal(parsed)
	}
	for _, policy := range []string{"auto", "gradient", "plain"} {
		o := customBanner(art)
		o.Logo.Color = policy
		o.Color = "on"
		colored := renderTest(t, bannerFixture(), o, bannerTerminal{trueColor: true, width: 80})
		o.Color = "off"
		plain := renderTest(t, bannerFixture(), o, bannerTerminal{width: 80})
		if stripANSI(colored) != plain {
			t.Fatal("styling changed visible clusters")
		}
		first := strings.Split(colored, "\n")[0]
		if !strings.Contains(first, "e\u0301") || !strings.Contains(first, "👩‍💻") {
			t.Fatal("gradient split a grapheme", first)
		}
		if policy == "plain" {
			if strings.Contains(first, "\x1b") {
				t.Fatal("plain logo styled")
			}
		} else {
			if !strings.Contains(first, gradient(0, 5, true)+"界") || !strings.Contains(first, gradient(2, 5, true)+"e\u0301") || !strings.Contains(first, gradient(3, 5, true)+"👩‍💻") {
				t.Fatal("not display-column gradient", first)
			}
		}
		if !strings.Contains(colored, "\x1b[36mGomnium\x1b[0m") || !strings.Contains(colored, "\x1b[90m") {
			t.Fatal("missing muted credit/accent", colored)
		}
	}
	o := customBanner("ACME")
	o.Color = "on"
	for _, caps := range []bannerTerminal{{width: 80}, {width: 80, noColor: true, trueColor: true}} {
		out := renderTest(t, bannerFixture(), o, caps)
		if caps.noColor {
			if strings.Contains(out, "\x1b") {
				t.Fatal("NO_COLOR ignored")
			}
		} else if !strings.Contains(out, "\x1b[96m") {
			t.Fatal("ANSI fallback absent")
		}
	}
}

func TestCustomLogoResponsiveFallbacks(t *testing.T) {
	for _, tc := range []struct {
		name, text, style  string
		width              int
		tty, unicode, full bool
	}{
		{"fits-narrow", "ACME", "auto", 20, true, true, true},
		{"wide", "TOO-WIDE-APPLICATION-ART", "auto", 20, true, true, false},
		{"explicit-wide", "TOO-WIDE-APPLICATION-ART", "large", 20, true, true, false},
		{"unknown", "ACME", "auto", 0, true, true, false},
		{"redirected-unicode", "██ACME██", "auto", 80, false, false, false},
		{"ascii-terminal", "ACME", "auto", 80, true, false, true},
		{"force-plain-unicode", "██ACME██", "plain", 80, true, true, false},
		{"force-compact", "ACME", "compact", 80, true, true, false},
		{"explicit-small-unknown", "ACME", "large", 0, false, false, true},
		{"tiny", "ART_TOO_WIDE", "auto", 5, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := customBanner(tc.text)
			o.Style = tc.style
			out := renderTest(t, bannerFixture(), o, bannerTerminal{width: tc.width, tty: tc.tty, unicode: tc.unicode})
			if strings.HasPrefix(out, tc.text+"\n") != tc.full {
				t.Fatal(out)
			}
			if !tc.full && !strings.Contains(strings.Join(strings.Fields(out), ""), "GomniumDemo") {
				t.Fatal("fallback lost application name")
			}
			if !strings.Contains(strings.Join(strings.Fields(out), ""), "BuiltwithGomnium") {
				t.Fatal("credit lost on narrow terminal")
			}
		})
	}
	info := bannerFixture()
	info.Application = "A very long application name whose compact version wraps safely"
	o := customBanner(strings.Repeat("X", 100))
	o.Style = "compact"
	out := renderTest(t, info, o, bannerTerminal{width: 28, tty: true, unicode: true})
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "│") && uniseg.StringWidth(line) != 28 {
			t.Fatal("compact alignment", line)
		}
	}
	info.Application = "管理システム"
	o.Style = "plain"
	out = renderTest(t, info, o, bannerTerminal{width: 31})
	if !strings.Contains(out, "| APPLICATION") {
		t.Fatal("plain name fallback absent", out)
	}
}

func TestCustomLogoConfigurationValidation(t *testing.T) {
	for _, bad := range []string{" ", "\xff", "A\x1b[31m", "A\x1b]0;spoof\a", "A\u009b31m", "A\tB", "A\rB", "A\u2028B", "A\u2029B", "A\u202eB", "A\u200bB", "\u0301", "\u200d", strings.Repeat("x", maxLogoBytes+1), strings.Repeat("x\n", maxLogoLines+1), strings.Repeat("x", maxLogoColumns+1), strings.Repeat("界", 129)} {
		c := testConfig()
		c.Server.Banner.Logo = CustomLogo{Text: bad}
		if _, err := New(Options{Config: c}); !errors.Is(err, ErrConfiguration) {
			t.Fatal("invalid artwork accepted", err)
		}
		var b bytes.Buffer
		if err := RenderBanner(&b, bannerFixture(), customBanner(bad)); err == nil || b.Len() != 0 {
			t.Fatal("partial/unsafe output", err)
		}
	}
	for _, bad := range []CustomLogo{{Text: "ACME", File: "app.txt"}, {Color: "\x1b[31m"}, {File: "../logo.txt"}, {File: "/logo.txt"}, {File: "a/../logo.txt"}, {File: "https://host/logo.txt"}, {File: `a\logo.txt`}, {File: "."}, {File: "a\nlogo.txt"}, {File: strings.Repeat("a", 1025)}} {
		c := testConfig()
		c.Server.Banner.Logo = bad
		if _, err := New(Options{Config: c}); !errors.Is(err, ErrConfiguration) {
			t.Fatal(bad, err)
		}
	}
	for _, bad := range []string{"\nspoof", "\xff", "\x1b[31m", strings.Repeat("a", 257), " "} {
		c := testConfig()
		c.Server.Banner.Subtitle = bad
		if _, err := New(Options{Config: c}); !errors.Is(err, ErrConfiguration) {
			t.Fatal("subtitle", err)
		}
	}
	valid := strings.Repeat("X", 256)
	for _, text := range []string{valid, strings.Repeat("界", 128), "A\r\nB\r\n", strings.Repeat("x\n", 32), "e\u0301", "👨‍👩‍👧‍👦"} {
		_, err := parseLogo(text)
		must(t, err)
	}
	art, err := parseLogo("A\r\nB\r\n")
	must(t, err)
	if art.text != "A\nB" {
		t.Fatal(art.text)
	}
	c := testConfig()
	c.Server.Banner.Logo = CustomLogo{File: "app.txt"}
	if _, err := New(Options{Config: c, BannerFS: fstest.MapFS(nil)}); err == nil {
		t.Fatal("typed nil FS")
	}
	if _, err := New(Options{Config: testConfig(), BannerFS: brandingAssets}); err == nil {
		t.Fatal("FS without file")
	}
}

func TestCustomLogoFileSnapshotAndFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	must(t, os.Mkdir("assets", 0700))
	must(t, os.WriteFile("assets/logo.txt", []byte("  ACME\n------\n"), 0600))
	c := testConfig()
	c.Server.Banner.Enabled = true
	c.Server.Banner.Style = "large"
	c.Server.Banner.Logo = CustomLogo{File: "./assets/logo.txt"}
	c.Server.Banner.Subtitle = "Management Platform"
	var startup bytes.Buffer
	s := newApp(t, Options{Config: c, Output: &startup})
	if startup.Len() != 0 {
		t.Fatal("construction printed")
	}
	if err := s.WriteBanner(io.Discard); !errors.Is(err, ErrConfiguration) {
		t.Fatal("uninitialized file read by renderer", err)
	}
	must(t, s.Init(t.Context()))
	must(t, os.WriteFile("assets/logo.txt", []byte("DO_NOT_LEAK\x1b"), 0600))
	must(t, s.Start(t.Context()))
	if !strings.Contains(startup.String(), "Built with Gomnium") || strings.Contains(startup.String(), "DO_NOT_LEAK") || !strings.Contains(startup.String(), "Application ready") {
		t.Fatal(startup.String())
	}
	// Configuration file loading uses existing Koanf defaults/tags, not a second loader.
	writeFile(t, ".", "config.yaml", "app:\n  name: ACME\nserver:\n  banner:\n    logo:\n      file: assets/logo.txt\n      color: plain\n    subtitle: Management Platform\n")
	loaded, err := NewFromFile("config.yaml")
	must(t, err)
	if err = loaded.Init(t.Context()); !errors.Is(err, ErrConfiguration) || loaded.State() != Failed || loaded.Ready(t.Context()) {
		t.Fatal("invalid file did not fail initialization", err)
	}
	must(t, loaded.Shutdown(t.Context()))
	for _, file := range []string{"missing.txt", "assets"} {
		c.Server.Banner.Logo.File = file
		app := newApp(t, Options{Config: c})
		if err = app.Init(t.Context()); err == nil {
			t.Fatal("missing/nonregular artwork accepted")
		}
	}
	must(t, os.Symlink("../outside", "assets/alias"))
	c.Server.Banner.Logo.File = "assets/alias"
	app := newApp(t, Options{Config: c})
	if err = app.Init(t.Context()); err == nil {
		t.Fatal("symlink source accepted")
	}
	must(t, os.WriteFile("assets/large.txt", []byte(strings.Repeat("x", maxLogoBytes+1)), 0600))
	c.Server.Banner.Logo.File = "assets/large.txt"
	app = newApp(t, Options{Config: c})
	if err = app.Init(t.Context()); err == nil {
		t.Fatal("large file accepted")
	}
	c.Server.Banner.Enabled = false
	c.Server.Banner.Logo.File = "missing.txt"
	app = newApp(t, Options{Config: c, Output: &startup})
	startup.Reset()
	must(t, app.Init(t.Context()))
	must(t, app.Start(t.Context()))
	if startup.Len() != 0 {
		t.Fatal("disabled banner read/printed logo or credit")
	}
}

func TestCustomEmbeddedLogoAndRendererNoIO(t *testing.T) {
	c := testConfig()
	c.Server.Banner.Enabled = true
	c.Server.Banner.Logo = CustomLogo{File: "testdata/banner/acme.txt"}
	s := newApp(t, Options{Config: c, BannerFS: brandingAssets})
	must(t, s.Init(t.Context()))
	var b bytes.Buffer
	must(t, s.WriteBanner(&b))
	if !strings.Contains(b.String(), "Built with Gomnium") {
		t.Fatal(b.String())
	}
	if strings.Contains(b.String(), "Application ready") {
		t.Fatal("Init snapshot falsely ready")
	}
	if err := RenderBanner(io.Discard, bannerFixture(), c.Server.Banner); err == nil {
		t.Fatal("renderer attempted to handle file source")
	}
	c.Server.Banner.Logo.File = "logo.txt"
	counter := &countFS{files: fstest.MapFS{"logo.txt": {Data: []byte("ACME")}}}
	s = newApp(t, Options{Config: c, BannerFS: counter})
	must(t, s.Init(t.Context()))
	calls := counter.calls
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			for range 10 {
				var b bytes.Buffer
				must(t, s.WriteBanner(&b))
			}
		})
	}
	wg.Wait()
	if counter.calls != calls {
		t.Fatal("rendering reopened file")
	}
	textOptions := customBanner("ACME")
	for range 10 {
		wg.Go(func() { must(t, RenderBanner(io.Discard, bannerFixture(), textOptions)) })
	}
	wg.Wait()
	o := koanf.Options{Overrides: map[string]any{"server": map[string]any{"banner": map[string]any{"logo": map[string]any{"text": "ACME", "color": "gradient"}, "subtitle": "Platform"}}}}
	configuration, err := Load(o)
	must(t, err)
	if configuration.Server.Banner.Logo.Text != "ACME" || configuration.Server.Banner.Subtitle != "Platform" {
		t.Fatal("typed logo decode lost")
	}
}

type countFS struct {
	files fs.FS
	calls int
}

func (f *countFS) Open(name string) (fs.File, error) { f.calls++; return f.files.Open(name) }

// Exercise source errors and the bounded read even when trusted FS metadata
// understates size. Raw filesystem errors must not enter public diagnostics.
type faultFS struct{ mode string }

func (f faultFS) Stat(string) (fs.FileInfo, error) {
	if f.mode == "stat" {
		return nil, errors.New("DO_NOT_LEAK")
	}
	return fstest.MapFS{"logo.txt": {Data: []byte("x")}}.Stat("logo.txt")
}
func (f faultFS) Open(string) (fs.File, error) {
	if f.mode == "open" {
		return nil, errors.New("DO_NOT_LEAK")
	}
	return &faultLogoFile{mode: f.mode}, nil
}

type faultLogoFile struct {
	mode     string
	position int
}

func (f *faultLogoFile) Stat() (fs.FileInfo, error) {
	if f.mode == "fstat" {
		return nil, errors.New("DO_NOT_LEAK")
	}
	if f.mode == "directory" {
		return fstest.MapFS{"dir": {Mode: fs.ModeDir}}.Stat("dir")
	}
	return fstest.MapFS{"logo.txt": {Data: []byte("x")}}.Stat("logo.txt")
}
func (f *faultLogoFile) Read(b []byte) (int, error) {
	if f.mode == "read" {
		return 0, errors.New("DO_NOT_LEAK")
	}
	if f.position >= maxLogoBytes+1 {
		return 0, io.EOF
	}
	n := copy(b, strings.Repeat("x", maxLogoBytes+1)[f.position:])
	f.position += n
	return n, nil
}
func (*faultLogoFile) Close() error { return nil }

func TestCustomLogoSourceErrors(t *testing.T) {
	for _, mode := range []string{"stat", "open", "fstat", "directory", "read", "understated"} {
		_, err := readLogo(faultFS{mode}, "logo.txt")
		if err == nil || strings.Contains(err.Error(), "DO_NOT_LEAK") {
			t.Fatal(mode, err)
		}
		if mode == "understated" && !strings.Contains(err.Error(), "16 KiB") {
			t.Fatal("bounded read did not enforce byte limit", err)
		}
	}
	if _, err := readLogo(brandingAssets, "../invalid"); err == nil {
		t.Fatal("traversal")
	}
	if _, err := readLogo(os.DirFS(t.TempDir()), "missing"); err == nil {
		t.Fatal("missing Lstat")
	}
}
