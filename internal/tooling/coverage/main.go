// Command coverage applies Gomnium's policy to native Go coverage profiles.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const module = "github.com/gomnium/gomnium"

type block struct{ Statements, Count int64 }
type metadata struct {
	Dir, ImportPath   string
	GoFiles, CgoFiles []string
}
type options struct {
	profiles, sources []string
	packages, output  string
	minimum           *float64
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// Arguments may be interspersed with profiles, matching the shell interface.
func parse(args []string) (o options, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			o.profiles = append(o.profiles, a)
			continue
		}
		if i+1 == len(args) {
			return o, fmt.Errorf("missing value for %s", a)
		}
		i++
		v := args[i]
		switch a {
		case "--packages-file":
			o.packages = v
		case "--output":
			o.output = v
		case "--sources-file":
			o.sources = append(o.sources, v)
		case "--minimum":
			n, e := strconv.ParseFloat(v, 64)
			if e != nil || !(n >= 0 && n <= 100) {
				return o, fmt.Errorf("invalid minimum: %s", v)
			}
			o.minimum = &n
		default:
			return o, fmt.Errorf("unknown option: %s", a)
		}
	}
	if len(o.profiles) == 0 || o.packages == "" {
		return o, errors.New("profiles and --packages-file are required")
	}
	return
}
func readBlocks(r io.Reader, blocks map[string]block) error {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 4096), 1024*1024)
	if !s.Scan() || s.Text() != "mode: atomic" {
		return errors.New("expected an atomic Go coverage profile")
	}
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) != 3 {
			return fmt.Errorf("invalid coverage row: %s", s.Text())
		}
		n, e := strconv.ParseInt(f[1], 10, 64)
		c, e2 := strconv.ParseInt(f[2], 10, 64)
		if e != nil || e2 != nil || n < 0 || c < 0 {
			return errors.New("invalid or negative coverage data")
		}
		if !locationPattern.MatchString(f[0]) {
			return fmt.Errorf("invalid coverage location: %s", f[0])
		}
		if prev, ok := blocks[f[0]]; ok {
			if prev.Statements != n {
				return fmt.Errorf("inconsistent statement count: %s", f[0])
			}
			if prev.Count > c {
				c = prev.Count
			}
		}
		blocks[f[0]] = block{n, c}
	}
	return s.Err()
}

var locationPattern = regexp.MustCompile(`^.+:[0-9]+\.[0-9]+,[0-9]+\.[0-9]+$`)
var generatedPattern = regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`)

func generated(text string) bool {
	text = strings.TrimPrefix(text, "\ufeff")
	for {
		text = strings.TrimSpace(text)
		if strings.HasPrefix(text, "//") {
			line, rest, ok := strings.Cut(text, "\n")
			if generatedPattern.MatchString(strings.TrimSuffix(line, "\r")) {
				return true
			}
			if !ok {
				return false
			}
			text = rest
		} else if strings.HasPrefix(text, "/*") {
			_, rest, ok := strings.Cut(text, "*/")
			if !ok {
				return false
			}
			text = rest
		} else {
			return false
		}
	}
}
func production(p metadata, root string) (bool, error) {
	// Resolve symlinks as well as '..'; reject metadata outside the source tree.
	realRoot, e := filepath.EvalSymlinks(root)
	if e != nil {
		return false, e
	}
	dir, e := filepath.EvalSymlinks(p.Dir)
	if e != nil {
		return false, e
	}
	rel, e := filepath.Rel(realRoot, dir)
	if e != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false, fmt.Errorf("package outside root: %s", p.Dir)
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i, part := range parts {
		switch part {
		case "cachetest", "configtest", "schedulertest", "loggertest", "routertest", "authtest", "databasetest", "ormtest":
			return false, nil
		}
		if part == "internal" && i+1 < len(parts) && parts[i+1] == "testing" {
			return false, nil
		}
	}
	if len(parts) > 1 && parts[0] == "internal" {
		switch parts[1] {
		case "tooling", "tools", "reports":
			return false, nil
		}
	}
	return len(p.GoFiles)+len(p.CgoFiles) > 0, nil
}
func discover(args []string, out io.Writer) error {
	if len(args) < 3 {
		return errors.New("packages METADATA --root ROOT [--sources-output FILE]")
	}
	filename := args[0]
	root, output := "", ""
	for i := 1; i < len(args); i += 2 {
		if i+1 >= len(args) {
			return errors.New("missing discovery option value")
		}
		switch args[i] {
		case "--root":
			root = args[i+1]
		case "--sources-output":
			output = args[i+1]
		default:
			return fmt.Errorf("unknown discovery option: %s", args[i])
		}
	}
	if root == "" {
		return errors.New("--root is required")
	}
	root, e := filepath.Abs(root)
	if e != nil {
		return e
	}
	f, e := os.Open(filename)
	if e != nil {
		return e
	}
	defer f.Close()
	d := json.NewDecoder(f)
	packages := map[string]bool{}
	sources := map[string]bool{}
	for {
		var p metadata
		e := d.Decode(&p)
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
		ok, e := production(p, root)
		if e != nil {
			return e
		}
		if !ok {
			continue
		}
		packages[p.ImportPath] = true
		for _, name := range append(p.GoFiles, p.CgoFiles...) {
			if filepath.Base(name) != name {
				return fmt.Errorf("invalid source filename: %s", name)
			}
			b, e := os.ReadFile(filepath.Join(p.Dir, name))
			if e != nil {
				return e
			}
			sources[p.ImportPath+"/"+name] = generated(string(b))
		}
	}
	if output != "" {
		b, e := json.MarshalIndent(sources, "", "  ")
		if e != nil {
			return e
		}
		if e = os.WriteFile(output, append(b, '\n'), 0644); e != nil {
			return e
		}
	}
	for _, p := range keys(packages) {
		if _, e = fmt.Fprintln(out, p); e != nil {
			return e
		}
	}
	return nil
}
func keys[T any](m map[string]T) []string {
	r := make([]string, 0, len(m))
	for k := range m {
		r = append(r, k)
	}
	sort.Strings(r)
	return r
}
func filename(location string) string { return location[:strings.LastIndex(location, ":")] }
func filter(blocks map[string]block, packages map[string]bool, files []string) error {
	sources := map[string]bool{}
	for _, file := range files {
		b, e := os.ReadFile(file)
		if e != nil {
			return e
		}
		var raw map[string]json.RawMessage
		if e = json.Unmarshal(b, &raw); e != nil {
			return e
		}
		if raw == nil {
			return errors.New("invalid source inventory")
		}
		for name, v := range raw {
			if string(v) != "true" && string(v) != "false" {
				return fmt.Errorf("invalid source classification: %s", name)
			}
			g := string(v) == "true"
			if prev, ok := sources[name]; ok && prev != g {
				return fmt.Errorf("source classification changed between profiles: %s", name)
			}
			sources[name] = g
		}
	}
	for loc := range blocks {
		file := filename(loc)
		if !packages[path.Dir(file)] {
			delete(blocks, loc)
			continue
		}
		if len(files) > 0 {
			g, ok := sources[file]
			if !ok {
				return fmt.Errorf("coverage source missing from inventory: %s", file)
			}
			if g {
				delete(blocks, loc)
			}
		}
	}
	if len(files) > 0 {
		hand := map[string]bool{}
		for name, g := range sources {
			if !g {
				hand[path.Dir(name)] = true
			}
		}
		for p := range packages {
			if !hand[p] {
				delete(packages, p)
			}
		}
	}
	return nil
}
func summarize(blocks map[string]block, packages map[string]bool) map[string][2]int64 {
	totals := map[string][2]int64{}
	for p := range packages {
		totals[p] = [2]int64{}
	}
	for loc, b := range blocks {
		p := path.Dir(filename(loc))
		if t, ok := totals[p]; ok {
			t[1] += b.Statements
			if b.Count > 0 {
				t[0] += b.Statements
			}
			totals[p] = t
		}
	}
	return totals
}
func run(args []string, out io.Writer) error {
	if len(args) > 0 {
		switch args[0] {
		case "packages":
			return discover(args[1:], out)
		case "html-index":
			return htmlIndex(args[1:])
		case "publish-file":
			if len(args) != 3 {
				return errors.New("publish-file SOURCE DESTINATION")
			}
			return os.Rename(args[1], args[2])
		}
	}
	o, e := parse(args)
	if e != nil {
		return e
	}
	blocks := map[string]block{}
	for _, file := range o.profiles {
		f, e := os.Open(file)
		if e != nil {
			return e
		}
		e = readBlocks(f, blocks)
		f.Close()
		if e != nil {
			return e
		}
	}
	b, e := os.ReadFile(o.packages)
	if e != nil {
		return e
	}
	packages := map[string]bool{}
	for _, p := range strings.Split(string(b), "\n") {
		if p != "" {
			packages[p] = true
		}
	}
	if e = filter(blocks, packages, o.sources); e != nil {
		return e
	}
	if o.output != "" {
		var s strings.Builder
		s.WriteString("mode: atomic\n")
		for _, loc := range keys(blocks) {
			b := blocks[loc]
			fmt.Fprintf(&s, "%s %d %d\n", loc, b.Statements, b.Count)
		}
		if e = os.WriteFile(o.output, []byte(s.String()), 0644); e != nil {
			return e
		}
	}
	label := "Production package"
	if len(o.sources) > 0 {
		label = "Handwritten production package"
	}
	fmt.Fprintf(out, "| %s | Covered / statements | Coverage |\n| --- | ---: | ---: |\n", label)
	failed := false
	totals := summarize(blocks, packages)
	for _, p := range keys(totals) {
		t := totals[p]
		display := "N/A (no statements)"
		if t[1] > 0 {
			percent := 100 * float64(t[0]) / float64(t[1])
			display = fmt.Sprintf("%.2f%%", percent)
			if o.minimum != nil && percent <= *o.minimum {
				failed = true
			}
		}
		fmt.Fprintf(out, "| %s | %d / %d | %s |\n", strings.TrimPrefix(p, module+"/"), t[0], t[1], display)
	}
	if failed {
		return errors.New("coverage must be strictly greater than the configured minimum for every handwritten production package with statements")
	}
	return nil
}

// htmlIndex links Go's module-local HTML reports from the stable export path.
func htmlIndex(args []string) error {
	if len(args) < 5 {
		return errors.New("html-index OUTPUT FINAL DIRECTORY KIND MODULE...")
	}
	var links strings.Builder
	for i, m := range args[4:] {
		report := filepath.Join(args[2], fmt.Sprintf("%s-%d.html", args[3], i))
		info, e := os.Stat(report)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("not a report file: %s", report)
		}
		url, e := filepath.Rel(filepath.Dir(args[1]), report)
		if e != nil {
			return e
		}
		fmt.Fprintf(&links, `<li><a href="%s">%s</a></li>`, html.EscapeString(filepath.ToSlash(url)), html.EscapeString(m))
	}
	body := "<p>No production statements in this selection.</p>"
	if links.Len() > 0 {
		body = "<ul>" + links.String() + "</ul>"
	}
	return os.WriteFile(args[0], []byte(`<!doctype html><html lang="en"><meta charset="utf-8"><title>Gomnium coverage</title><h1>Gomnium coverage</h1>`+body+"</html>"), 0644)
}
