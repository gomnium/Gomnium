package server

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

func TestNarrowBannerLayout(t *testing.T) {
	for _, width := range []int{4, 8, 20, 40} {
		for _, color := range []string{"on", "off"} {
			for _, custom := range []bool{false, true} {
				for _, style := range []string{"auto", "large", "compact", "plain"} {
					t.Run(fmt.Sprintf("%d/%s/%t/%s", width, color, custom, style), func(t *testing.T) {
						info := bannerFixture()
						info.Application = "Management👩‍💻e\u0301管理ApplicationWithLongName"
						info.Version = "version-with-a-long-build-id"
						info.Environment = "development-environment"
						info.Address = "http://very-long-listener-hostname.example:43210"
						o := bannerOptions(style)
						o.Color = color
						o.Subtitle = "Management👩‍💻e\u0301PlatformWithLongSubtitle"
						if custom {
							o.Logo = CustomLogo{Text: "###" + strings.Repeat("A", 70) + "###", Color: "gradient"}
						}
						out := renderTest(t, info, o, bannerTerminal{tty: true, unicode: true, trueColor: true, width: width})
						plain := stripANSI(out)
						if !utf8.ValidString(out) || strings.Contains(plain, "\x1b") {
							t.Fatal("broken UTF-8 or ANSI")
						}
						for _, line := range strings.Split(plain, "\n") {
							if n := uniseg.StringWidth(line); n > width {
								t.Fatalf("%d columns exceeds %d: %q", n, width, line)
							}
						}
						flat := strings.Join(strings.Fields(plain), "")
						for _, value := range []string{info.Application, o.Subtitle, info.Address} {
							if !strings.Contains(flat, value) {
								t.Fatal("summary lost information", value, plain)
							}
						}
						if !strings.Contains(plain, "👩‍💻") || !strings.Contains(plain, "e\u0301") {
							t.Fatal("split grapheme")
						}
						if custom {
							if strings.Contains(plain, "###") {
								t.Fatal("oversize user art was truncated/wrapped")
							}
							if strings.Count(flat, "BuiltwithGomnium") != 1 || !strings.Contains(flat, "gomnium.dev") {
								t.Fatal("credit lost/duplicated", plain)
							}
						}
						if width < 12 {
							if strings.Contains(plain, "Database") || !strings.Contains(plain, "OK") {
								t.Fatal("extremely narrow summary", plain)
							}
						}
						if color == "off" && strings.Contains(out, "\x1b") {
							t.Fatal("color off")
						}
					})
				}
			}
		}
	}
}

func TestFittingCustomArtworkRemainsUntouched(t *testing.T) {
	for _, art := range []string{"ABCD\n XY ", "界界\ne\u0301👩‍💻"} {
		o := customBanner(art)
		o.Color = "on"
		out := renderTest(t, bannerFixture(), o, bannerTerminal{width: 4, tty: true, unicode: true, trueColor: true})
		if !strings.HasPrefix(stripANSI(out), art+"\n") {
			t.Fatal("custom artwork changed", out)
		}
		for _, line := range strings.Split(stripANSI(out), "\n") {
			if uniseg.StringWidth(line) > 4 {
				t.Fatal(line)
			}
		}
	}
	info := bannerFixture()
	info.State = Failed
	o := customBanner("ACME")
	o.Color = "on"
	out := renderTest(t, info, o, bannerTerminal{width: 4, tty: true, unicode: true})
	if strings.Contains(out, "\x1b[32m") || !strings.Contains(stripANSI(out), "FAIL") {
		t.Fatal("narrow failure reported success")
	}
	unknown := renderTest(t, bannerFixture(), bannerOptions("auto"), bannerTerminal{})
	for _, line := range strings.Split(unknown, "\n") {
		if uniseg.StringWidth(line) > 31 {
			t.Fatal("unknown capabilities overflow", line)
		}
	}
}

func TestSingleWideGraphemeDoesNotPanicOrSplit(t *testing.T) {
	info := bannerFixture()
	info.Application = "क" + strings.Repeat("ा", 12)
	o := customBanner(strings.Repeat("X", 50))
	o.Style = "compact"
	out := renderTest(t, info, o, bannerTerminal{width: 8, tty: true, unicode: true})
	if !strings.Contains(stripANSI(out), info.Application) {
		t.Fatal("indivisible grapheme split")
	}
}
