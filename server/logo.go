package server

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

const (
	maxLogoBytes   = 16 << 10
	maxLogoLines   = 32
	maxLogoColumns = 256
)

type logoArtwork struct {
	text    string
	lines   []string
	columns int
	ascii   bool
}

func validateBranding(o BannerConfig) error {
	if o.Logo.Text != "" && o.Logo.File != "" {
		return invalid("server.banner.logo: choose text or file")
	}
	if c := o.Logo.Color; c != "" && c != "auto" && c != "gradient" && c != "plain" {
		return invalid("server.banner.logo.color")
	}
	if o.Subtitle != "" {
		if len(o.Subtitle) > 256 || !safeLogoText(o.Subtitle, false) || strings.TrimSpace(o.Subtitle) == "" {
			return invalid("server.banner.subtitle: bounded single-line UTF-8 required")
		}
	}
	if o.Logo.File != "" {
		if _, err := logoName(o.Logo.File); err != nil {
			return err
		}
	}
	if o.Logo.Text != "" {
		_, err := parseLogo(o.Logo.Text)
		return err
	}
	return nil
}

// ASCII controls (including ESC/OSC/CSI, tabs and carriage returns), Unicode
// line separators and invisible formatting controls cannot enter terminal output.
// ZWJ/ZWNJ may occur within a visible grapheme; isolated zero-width clusters fail.
func safeLogoText(s string, multiline bool) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r == '\n' && multiline {
			continue
		}
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || unicode.Is(unicode.Cf, r) && r != '\u200d' && r != '\u200c' {
			return false
		}
	}
	return true
}

func parseLogo(text string) (*logoArtwork, error) {
	if len(text) > maxLogoBytes {
		return nil, invalid("server.banner.logo: exceeds 16 KiB")
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.TrimSuffix(text, "\n")
	if !safeLogoText(text, true) || strings.TrimSpace(text) == "" {
		return nil, invalid("server.banner.logo: printable UTF-8 without terminal controls required")
	}
	lines := strings.Split(text, "\n")
	if len(lines) > maxLogoLines {
		return nil, invalid("server.banner.logo: exceeds 32 lines")
	}
	art := &logoArtwork{text: text, lines: lines, ascii: true}
	for _, line := range lines {
		g := uniseg.NewGraphemes(line)
		columns := 0
		for g.Next() {
			if g.Width() == 0 {
				return nil, invalid("server.banner.logo: isolated zero-width cluster")
			}
			columns += g.Width()
			for _, r := range g.Str() {
				art.ascii = art.ascii && r <= 127
			}
		}
		if columns > maxLogoColumns {
			return nil, invalid("server.banner.logo: exceeds 256 display columns")
		}
		art.columns = max(art.columns, columns)
	}
	return art, nil
}

func logoName(name string) (string, error) {
	name = strings.TrimPrefix(name, "./")
	if len(name) > 1024 || name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") || !safeLogoText(name, false) {
		return "", invalid("server.banner.logo.file: confined relative resource path required")
	}
	return name, nil
}

func readLogo(files fs.FS, name string) (string, error) {
	name, err := logoName(name)
	if err != nil {
		return "", err
	}
	if links, ok := files.(fs.ReadLinkFS); ok {
		parts := strings.Split(name, "/")
		for i := range parts {
			info, err := links.Lstat(strings.Join(parts[:i+1], "/"))
			if err != nil {
				return "", failure("banner.logo.file inspection", err)
			}
			if info.Mode()&fs.ModeSymlink != 0 {
				return "", invalid("server.banner.logo.file: symlinks are unsupported")
			}
		}
	}
	info, err := fs.Stat(files, name)
	if err != nil {
		return "", failure("banner.logo.file inspection", err)
	}
	if !info.Mode().IsRegular() {
		return "", invalid("server.banner.logo.file: regular text file required")
	}
	if info.Size() > maxLogoBytes {
		return "", invalid("server.banner.logo.file: exceeds 16 KiB")
	}
	f, err := files.Open(name)
	if err != nil {
		return "", failure("banner.logo.file open", err)
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return "", failure("banner.logo.file metadata", err)
	}
	if !info.Mode().IsRegular() {
		return "", invalid("server.banner.logo.file: regular text file required")
	}
	b, err := io.ReadAll(io.LimitReader(f, maxLogoBytes+1))
	if err != nil {
		return "", failure("banner.logo.file read", err)
	}
	art, err := parseLogo(string(b))
	if err != nil {
		return "", err
	}
	return art.text, nil
}

func (s *Server) initializeLogo() error {
	if !s.c.Server.Banner.Enabled || s.c.Server.Banner.Logo.File == "" {
		return nil
	}
	files := s.o.BannerFS
	if files == nil {
		root, err := os.OpenRoot(".")
		if err != nil {
			return failure("banner.logo resource root", err)
		}
		defer root.Close()
		files = root.FS()
	}
	text, err := readLogo(files, s.c.Server.Banner.Logo.File)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.logoText = text
	s.mu.Unlock()
	return nil
}

// The renderer only accepts prepared text, never a source that would require I/O.
func preparedBranding(o BannerConfig) (*logoArtwork, error) {
	if err := validateBranding(o); err != nil {
		return nil, err
	}
	if o.Logo.File != "" {
		return nil, invalid("server.banner.logo.file: call Server.Init or supply Logo.Text to RenderBanner")
	}
	if o.Logo.Text == "" {
		return nil, nil
	}
	return parseLogo(o.Logo.Text)
}

func logoLine(b *strings.Builder, line string, columns int, color, trueColor bool) {
	g := uniseg.NewGraphemes(line)
	column := 0
	for g.Next() {
		if color && g.Str() != " " {
			b.WriteString(gradient(column, max(1, columns), trueColor))
		}
		b.WriteString(g.Str())
		column += g.Width()
	}
	if color {
		b.WriteString("\x1b[0m")
	}
	b.WriteByte('\n')
}

// A compact name replaces the artwork without truncating any artwork lines.
func applicationLogo(name string, unicode bool, columns int, write func(string, int)) int {
	if !unicode {
		for _, r := range name {
			if r > 127 {
				name = "APPLICATION"
				break
			}
		}
	}
	boxWidth := min(columns, 32)
	if !unicode {
		boxWidth = min(columns, 31)
	}
	if boxWidth < 8 {
		write(name, uniseg.StringWidth(name))
		return max(1, boxWidth)
	}
	// A legal grapheme can contain several spacing marks and exceed the box's
	// content area. Keep it intact in unboxed text rather than computing negative
	// padding or splitting a Unicode cluster. Its physical width cannot be reduced.
	clusters := uniseg.NewGraphemes(name)
	for clusters.Next() {
		if clusters.Width() > boxWidth-4 {
			write(name, uniseg.StringWidth(name))
			return boxWidth
		}
	}
	bar, left, right, top, bottom := "─", "│", "│", [2]string{"╭", "╮"}, [2]string{"╰", "╯"}
	if !unicode {
		bar, left, right = "-", "|", "|"
		top = [2]string{"+", "+"}
		bottom = top
	}
	write(top[0]+strings.Repeat(bar, boxWidth-2)+top[1], boxWidth)
	line := ""
	width := 0
	flush := func() {
		write(left+" "+line+strings.Repeat(" ", boxWidth-4-width)+" "+right, boxWidth)
		line = ""
		width = 0
	}
	g := uniseg.NewGraphemes(name)
	for g.Next() {
		if width+g.Width() > boxWidth-4 {
			flush()
		}
		line += g.Str()
		width += g.Width()
	}
	if line != "" {
		flush()
	}
	write(bottom[0]+strings.Repeat(bar, boxWidth-2)+bottom[1], boxWidth)
	return boxWidth
}

func frameworkCredit(b *strings.Builder, unicode, color bool, columns int) {
	separator := "·"
	if !unicode {
		separator = "-"
	}
	words := []string{"Built", "with", "Gomnium", separator, "gomnium.dev"}
	column := 0
	for _, word := range words {
		w := uniseg.StringWidth(word)
		if column > 0 {
			if column+1+w > columns {
				b.WriteByte('\n')
				column = 0
			} else {
				b.WriteByte(' ')
				column++
			}
		}
		code := "90"
		if word == "Gomnium" {
			code = "36"
		}
		fmt.Fprint(b, styled(word, code, color))
		column += w
	}
	b.WriteByte('\n')
}

func writeSubtitle(b *strings.Builder, text string, columns int) {
	if uniseg.StringWidth(text) <= columns {
		fmt.Fprintln(b, text)
		return
	}
	column := 0
	for _, word := range strings.Fields(text) {
		width := uniseg.StringWidth(word)
		if column > 0 {
			if column+1+width > columns {
				b.WriteByte('\n')
				column = 0
			} else {
				b.WriteByte(' ')
				column++
			}
		}
		b.WriteString(word)
		column += width
	}
	b.WriteByte('\n')
}
