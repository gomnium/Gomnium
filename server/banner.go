package server

import (
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
)

// Six rows of 62 single-cell block/box characters; immutable approved artwork.
const boldLogo = ` ██████╗  ██████╗ ███╗   ███╗███╗   ██╗██╗██╗   ██╗███╗   ███╗
██╔════╝ ██╔═══██╗████╗ ████║████╗  ██║██║██║   ██║████╗ ████║
██║  ███╗██║   ██║██╔████╔██║██╔██╗ ██║██║██║   ██║██╔████╔██║
██║   ██║██║   ██║██║╚██╔╝██║██║╚██╗██║██║██║   ██║██║╚██╔╝██║
╚██████╔╝╚██████╔╝██║ ╚═╝ ██║██║ ╚████║██║╚██████╔╝██║ ╚═╝ ██║
 ╚═════╝  ╚═════╝ ╚═╝     ╚═╝╚═╝  ╚═══╝╚═╝ ╚═════╝ ╚═╝     ╚═╝`

const logoWidth = 62

// BannerInfo contains only explicitly safe startup information. Address is the
// actual bound socket or HTTP(S) origin, never a DSN/private configured URL.
// The renderer cannot verify external service availability. The caller owns
// classification and must not mutate Components while rendering.
type BannerInfo struct {
	Application, Version, Environment string
	Address                           string
	State                             State
	Components                        []BannerComponent
}

// BannerComponent describes an observed state, not a connectivity probe. Status
// accepts initialized, configured, ready, running, created, stopping, stopped,
// closed, shutting_down, disabled or failed. Arbitrary diagnostics are rejected.
type BannerComponent struct{ Name, Status string }

type bannerTerminal struct {
	tty, unicode, trueColor, noColor bool
	width                            int // zero is unknown, not a guessed 80 columns
}

// RenderBanner writes a presentation to an application-owned writer. It observes
// terminal/environment capabilities but performs no service work, probes,
// listener creation, logging, state mutation or background work. Disabled output
// is a no-op. Concurrent calls with separate writers are safe; callers serialize
// shared writers. Explicit large/compact styles opt into Unicode.
func RenderBanner(w io.Writer, info BannerInfo, options BannerConfig) error {
	if !options.Enabled {
		return nil
	}
	if nilValue(w) {
		return invalid("banner writer")
	}
	return renderBanner(w, info, options, detectBannerTerminal(w))
}

func renderBanner(w io.Writer, info BannerInfo, o BannerConfig, term bannerTerminal) error {
	if o.Style == "" {
		o.Style = "auto"
	}
	if o.Color == "" {
		o.Color = "auto"
	}
	if o.Style != "auto" && o.Style != "large" && o.Style != "compact" && o.Style != "plain" || o.Color != "auto" && o.Color != "on" && o.Color != "off" {
		return invalid("banner style/color")
	}
	if err := validateBannerInfo(info); err != nil {
		return err
	}
	art, err := preparedBranding(o)
	if err != nil {
		return err
	}
	style := o.Style
	if style == "auto" {
		style = "plain"
		if term.tty && term.unicode {
			style = "compact"
			if term.width >= logoWidth {
				style = "large"
			}
		}
	}
	color := !term.noColor && o.Color != "off" && (o.Color == "on" || term.tty)
	unicode := style != "plain"
	budget := term.width
	if budget <= 0 {
		budget = 31
	}
	fullCustom := art != nil && style != "compact" && art.columns <= budget && (art.ascii || unicode)
	if art != nil && o.Style == "auto" {
		unicode = term.tty && term.unicode
		fullCustom = term.width > 0 && art.columns <= term.width && (art.ascii || unicode)
	}
	if art == nil && style == "large" && term.width > 0 && term.width < logoWidth {
		style = "compact"
	}
	var b strings.Builder
	writeLogo := func(line string, width int) {
		logoLine(&b, line, width, color && o.Logo.Color != "plain", term.trueColor)
	}
	writeFallback := func(line string, width int) {
		for _, part := range strings.Split(wrapBannerBody(line, budget), "\n") {
			writeLogo(part, min(width, budget))
		}
	}
	ruleWidth := 31
	if art != nil {
		if fullCustom {
			ruleWidth = min(budget, max(31, art.columns))
			for _, line := range art.lines {
				writeLogo(line, art.columns)
			}
		} else {
			ruleWidth = applicationLogo(info.Application, unicode, budget, writeFallback)
		}
	} else if style == "large" {
		ruleWidth = logoWidth
		for _, line := range strings.Split(boldLogo, "\n") {
			writeLogo(line, logoWidth)
		}
	} else {
		width := 32
		if !unicode {
			width = 31
		}
		if term.width > 0 {
			width = min(width, term.width)
		}
		ruleWidth = width
		if width < 28 {
			writeFallback("GOMNIUM", 7)
		} else {
			left, right, bar := "│", "│", "─"
			corner := [4]string{"╭", "╮", "╰", "╯"}
			if !unicode {
				left, right, bar = "|", "|", "-"
				corner = [4]string{"+", "+", "+", "+"}
			}
			writeLogo(corner[0]+strings.Repeat(bar, width-2)+corner[1], width)
			padding := "  "
			if !unicode {
				padding = " "
			}
			for _, text := range []string{"GOMNIUM", "Go Application Framework"} {
				writeLogo(left+padding+text+strings.Repeat(" ", width-2-len(padding)-len(text))+right, width)
			}
			writeLogo(corner[2]+strings.Repeat(bar, width-2)+corner[3], width)
		}
	}
	headerEnd := b.Len()
	minimal := term.width > 0 && term.width < 12
	b.WriteByte('\n')
	subtitle := o.Subtitle
	if subtitle == "" {
		subtitle = "GO APPLICATION FRAMEWORK"
		if art != nil {
			subtitle = info.Application
		}
	}
	if !minimal {
		writeSubtitle(&b, subtitle, ruleWidth)
	} else {
		fmt.Fprintln(&b, info.Application)
		if o.Subtitle != "" {
			fmt.Fprintln(&b, o.Subtitle)
		}
	}
	rule := "-"
	if unicode {
		rule = "─"
	}
	separator := strings.Repeat(rule, ruleWidth)
	if !minimal {
		fmt.Fprintln(&b, separator)
		fmt.Fprintf(&b, "Application    %s\nVersion        %s\nEnvironment    %s\n", info.Application, info.Version, info.Environment)
	}
	if info.Address != "" {
		if minimal {
			fmt.Fprintln(&b, info.Address)
		} else {
			fmt.Fprintf(&b, "HTTP           %s\n", info.Address)
		}
	}
	failed := false
	if !minimal && o.ShowComponents && len(info.Components) != 0 {
		b.WriteByte('\n')
	}
	for _, c := range info.Components {
		failed = failed || c.Status == "failed"
		if minimal || !o.ShowComponents {
			continue
		}
		text, code := componentText(c.Status, unicode)
		fmt.Fprintf(&b, "%-15s%s\n", c.Name, styled(text, code, color))
	}
	if !minimal {
		fmt.Fprintln(&b, separator)
	}
	status, code := "Application "+string(info.State), "33"
	if info.State == Failed || failed {
		status, code = "Application not ready", "31"
	}
	if info.State == Running && info.Address != "" && !failed {
		status, code = "Application ready", "32"
		if unicode {
			status = "✓ " + status
		} else {
			status = "+ " + status
		}
	}
	if minimal {
		status = "WAIT"
		if info.State == Failed || failed {
			status = "FAIL"
		} else if info.State == Stopping || info.State == Stopped {
			status = "STOP"
		} else if info.State == Running && info.Address != "" {
			status = "+ OK"
			if unicode {
				status = "✓ OK"
			}
		}
	}
	fmt.Fprintln(&b, styled(status, code, color))
	if art != nil {
		b.WriteByte('\n')
		frameworkCredit(&b, unicode, color, budget)
	}
	bodyWidth := term.width
	if bodyWidth <= 0 {
		bodyWidth = ruleWidth
	}
	output := b.String()
	_, err = io.WriteString(w, output[:headerEnd]+wrapBannerBody(output[headerEnd:], bodyWidth))
	return err
}

func componentText(status string, unicode bool) (string, string) {
	mark, code := "- ", ""
	text := strings.ReplaceAll(status, "_", " ")
	text = strings.ToUpper(text[:1]) + text[1:]
	switch status {
	case "initialized", "ready", "running":
		mark, code = "+ ", "32"
		if unicode {
			mark = "✓ "
		}
	case "failed":
		mark, code = "! ", "31"
	case "stopping", "shutting_down", "stopped", "closed", "disabled":
		code = "33"
	}
	return mark + text, code
}

func styled(text, code string, enabled bool) string {
	if !enabled || code == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func gradient(column, width int, trueColor bool) string {
	if !trueColor {
		return []string{"\x1b[96m", "\x1b[94m", "\x1b[95m"}[min(2, column*3/max(1, width))]
	}
	// Two linear segments: exact cyan/blue/purple anchors, interpolated by cell.
	colors := [3][3]int{{103, 232, 249}, {96, 165, 250}, {167, 139, 250}}
	x := column * 2
	denominator := max(1, width-1)
	segment := min(1, x/denominator)
	x -= segment * denominator
	var rgb [3]int
	for i := range rgb {
		rgb[i] = (colors[segment][i]*(denominator-x) + colors[segment+1][i]*x + denominator/2) / denominator
	}
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", rgb[0], rgb[1], rgb[2])
}

func validateBannerInfo(info BannerInfo) error {
	if !label(info.Application) || !label(info.Environment) || !label(info.Version) {
		return invalid("banner identity")
	}
	switch info.State {
	case Created, Initialized, Starting, Running, Stopping, Stopped, Failed:
	default:
		return invalid("banner state")
	}
	if info.Address != "" {
		address := info.Address
		if strings.Contains(address, "://") {
			u, err := url.Parse(address)
			if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
				return invalid("banner address")
			}
			address = u.Host
		}
		host, port, err := net.SplitHostPort(address)
		n, parseErr := strconv.Atoi(port)
		if err != nil || parseErr != nil || n < 1 || n > 65535 || host != "" && net.ParseIP(host) == nil && !hostname(host) {
			return invalid("banner address")
		}
	}
	if len(info.Components) > 32 {
		return invalid("banner component count")
	}
	for _, c := range info.Components {
		// Fixed ASCII column labels cannot confuse bytes, combining marks or
		// double-width glyphs with terminal cells. Metadata values need no padding.
		if len(c.Name) == 0 || len(c.Name) > 14 {
			return invalid("banner component name")
		}
		for _, r := range c.Name {
			if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z') {
				return invalid("banner component name")
			}
		}
		switch c.Status {
		case "initialized", "configured", "ready", "running", "created", "stopping", "stopped", "closed", "shutting_down", "disabled", "failed":
		default:
			return invalid("banner component status")
		}
	}
	return nil
}

func detectBannerTerminal(w io.Writer) bannerTerminal {
	var t bannerTerminal
	if f, ok := w.(*os.File); ok {
		t.width, t.tty = terminalSize(f)
	}
	_, t.noColor = os.LookupEnv("NO_COLOR")
	term := strings.ToLower(os.Getenv("TERM"))
	if term == "dumb" {
		t.noColor = true
		return t
	}
	locale := os.Getenv("LC_ALL")
	if locale == "" {
		locale = os.Getenv("LC_CTYPE")
	}
	if locale == "" {
		locale = os.Getenv("LANG")
	}
	locale = strings.ToLower(locale)
	t.unicode = strings.Contains(locale, "utf-8") || strings.Contains(locale, "utf8")
	// Approved blocks/box drawing have ambiguous East Asian width. CJK locales
	// conservatively use ASCII in auto; explicit Unicode styles remain available.
	for _, language := range []string{"ja", "zh", "ko"} {
		if strings.HasPrefix(locale, language+"_") || strings.HasPrefix(locale, language+".") || strings.HasPrefix(locale, language+"-") {
			t.unicode = false
		}
	}
	colorTerm := strings.ToLower(os.Getenv("COLORTERM"))
	t.trueColor = colorTerm == "truecolor" || colorTerm == "24bit" || strings.HasSuffix(term, "-direct")
	if term == "" {
		t.tty = false
	}
	return t
}

// WriteBanner renders a safe snapshot of this Server. As before, this explicit
// operation renders even if automatic output is disabled. RenderBanner itself
// honors Enabled. No dependency checks are performed here.
func (s *Server) WriteBanner(w io.Writer) error {
	info := s.bannerInfo()
	o := s.c.Server.Banner
	if o.Logo.File != "" {
		s.mu.RLock()
		text := s.logoText
		s.mu.RUnlock()
		if text == "" {
			return invalid("server.banner.logo.file: enabled Server.Init required before manual rendering")
		}
		o.Logo.File = ""
		o.Logo.Text = text
	}
	o.Enabled = true
	return RenderBanner(w, info, o)
}

func (s *Server) bannerInfo() BannerInfo {
	s.mu.RLock()
	info := BannerInfo{Application: s.c.App.Name, Version: s.c.App.Version, Environment: s.c.App.Environment, Address: s.address, State: s.state}
	dbs, cs, sched, mail := len(s.dbs), len(s.caches), s.scheduler, s.mailer
	s.mu.RUnlock()
	if info.Version == "" {
		if build, ok := debug.ReadBuildInfo(); ok {
			info.Version = build.Main.Version
		}
		if info.Version == "" {
			info.Version = "(unversioned)"
		}
	}
	if info.Address != "" && s.o.Listener == nil {
		info.Address = "http://" + info.Address
	}
	add := func(name, status string) { info.Components = append(info.Components, BannerComponent{name, status}) }
	resourceStatus := "configured"
	if info.State == Initialized || info.State == Starting || info.State == Running {
		resourceStatus = "initialized"
	}
	if dbs > 0 {
		add("Database", resourceStatus)
	}
	if cs > 0 {
		add("Cache", resourceStatus)
	}
	status := "configured"
	if info.State == Running {
		status = "ready"
	}
	add("Router", status)
	if s.o.Auth != nil {
		add("Auth", "configured")
	}
	if s.o.Locale != nil || s.c.Locale.PublicDirectory != "" {
		add("Locale", "configured")
	}
	if mail != nil {
		add("Mailer", "configured")
	}
	if !nilValue(sched) {
		add("Scheduler", sched.Status().String())
	}
	return info
}

// Native HTTP diagnostics can contain request/certificate details. Log a fixed
// safe event with no banner styling, as before.
type safeHTTPLog struct{ log *slog.Logger }

func (w safeHTTPLog) Write(p []byte) (int, error) {
	w.log.Warn("HTTP protocol diagnostic")
	return len(p), nil
}
