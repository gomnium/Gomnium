package main

import (
	"context"
	"encoding/csv"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Fixtures exercise the real shell entrypoints. Only Go's expensive phases and
// Docker/scanner access are substituted; coverage tests execute real local Go
// code and never contact a Docker daemon or public dependency service.
type fixture struct {
	t                       *testing.T
	root, temp, log, realGo string
	env                     map[string]string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("repository shell workflows require Unix")
	}
	bash, e := exec.LookPath("bash")
	if e != nil {
		t.Fatal(e)
	}
	v, e := exec.Command(bash, "-c", "(( BASH_VERSINFO[0] > 4 || (BASH_VERSINFO[0] == 4 && BASH_VERSINFO[1] >= 4) ))").CombinedOutput()
	if e != nil {
		t.Fatalf("Bash >=4.4 required for workflow tests: %s %v", v, e)
	}
	realGo, e := exec.LookPath("go")
	if e != nil {
		t.Fatal(e)
	}
	temp := t.TempDir()
	temp, e = filepath.EvalSymlinks(temp)
	if e != nil {
		t.Fatal(e)
	}
	f := &fixture{t: t, temp: temp, root: filepath.Join(temp, "source with spaces"), realGo: realGo, env: map[string]string{}}
	f.log = filepath.Join(f.root, "commands.log")
	for _, pair := range os.Environ() {
		k, v, _ := strings.Cut(pair, "=")
		f.env[k] = v
	}
	// Do not inherit selectors or test fault controls from the developer shell.
	for _, k := range []string{"MODULE", "INTEGRATION", "GOROOT", "GOFLAGS"} {
		delete(f.env, k)
	}
	f.env["GOWORK"] = "off"
	f.env["REAL_GO"] = realGo
	f.env["COMMAND_LOG"] = f.log
	f.env["SCANNER_TEMPLATE"] = filepath.Join(f.root, "scanner-template")
	_, source, _, _ := runtime.Caller(0)
	repo := filepath.Clean(filepath.Join(filepath.Dir(source), "../../.."))
	for _, p := range []string{"Makefile", "LICENSE", ".gitignore", "internal/tooling/verify/report.go", "internal/tooling/coverage/main.go"} {
		b, e := os.ReadFile(filepath.Join(repo, p))
		if e != nil {
			t.Fatal(e)
		}
		f.write(p, string(b), false)
	}
	entries, e := os.ReadDir(filepath.Join(repo, "internal/scripts"))
	if e != nil {
		t.Fatal(e)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		b, e := os.ReadFile(filepath.Join(repo, "internal/scripts", entry.Name()))
		if e != nil {
			t.Fatal(e)
		}
		f.write("internal/scripts/"+entry.Name(), string(b), true)
	}
	f.write("go.mod", "module example.com/fixture\n\ngo 1.26.0\n", false)
	f.write("fixture.go", "package fixture\n\nconst Value = 1\n", false)
	f.write("scanner-template", scannerFixture, true)
	f.write("fake-bin/go", goFixture, true)
	f.cacheScanner("v2.0.1")
	f.env["PATH"] = filepath.Join(f.root, "fake-bin") + string(os.PathListSeparator) + os.Getenv("PATH")
	return f
}
func (f *fixture) write(name, text string, executable bool) string {
	f.t.Helper()
	p := filepath.Join(f.root, name)
	if e := os.MkdirAll(filepath.Dir(p), 0755); e != nil {
		f.t.Fatal(e)
	}
	mode := os.FileMode(0644)
	if executable {
		mode = 0755
	}
	if e := os.WriteFile(p, []byte(text), mode); e != nil {
		f.t.Fatal(e)
	}
	return p
}
func (f *fixture) read(name string) string {
	f.t.Helper()
	b, e := os.ReadFile(filepath.Join(f.root, name))
	if e != nil {
		f.t.Fatal(e)
	}
	return string(b)
}
func (f *fixture) exists(name string) bool {
	_, e := os.Stat(filepath.Join(f.root, name))
	return e == nil
}
func (f *fixture) remove(name string) {
	f.t.Helper()
	if e := os.Remove(filepath.Join(f.root, name)); e != nil && !os.IsNotExist(e) {
		f.t.Fatal(e)
	}
}
func (f *fixture) commands() string { b, _ := os.ReadFile(f.log); return string(b) }
func (f *fixture) cacheScanner(version string) string {
	return f.write("internal/tools/bin/go-licenses", strings.ReplaceAll(scannerFixture, "fixture-version=v2.0.1", "fixture-version="+version), true)
}
func (f *fixture) run(extra map[string]string, args ...string) (string, error) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = f.temp
	env := map[string]string{}
	for k, v := range f.env {
		env[k] = v
	}
	for k, v := range extra {
		env[k] = v
	}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	b, e := cmd.CombinedOutput()
	return string(b), e
}
func (f *fixture) make(target string, extra map[string]string, scope ...string) (string, error) {
	args := []string{"make", "-C", f.root, target}
	args = append(args, scope...)
	return f.run(extra, args...)
}
func good(t *testing.T, out string, e error) {
	t.Helper()
	if e != nil {
		t.Fatalf("%v\n%s", e, out)
	}
}
func bad(t *testing.T, out string, e error, part string) {
	t.Helper()
	if e == nil {
		t.Fatalf("unexpected success\n%s", out)
	}
	has(t, out, part)
}
func has(t *testing.T, text, part string) {
	t.Helper()
	if !strings.Contains(text, part) {
		t.Fatalf("missing %q in\n%s", part, text)
	}
}
func lacks(t *testing.T, text, part string) {
	t.Helper()
	if strings.Contains(text, part) {
		t.Fatalf("unexpected %q in\n%s", part, text)
	}
}
func (f *fixture) coverage() map[string]string {
	f.write("fixture.go", "package fixture\n\nfunc Value() int { return 1 }\n", false)
	f.write("fixture_test.go", "package fixture\nimport \"testing\"\nfunc TestValue(t *testing.T) { if Value()!=1 {t.Fatal(\"wrong value\")} }\n", false)
	f.write("fake-bin/docker", dockerFixture, true)
	f.write("fake-bin/id", idFixture, true)
	return map[string]string{"REAL_COVERAGE": "yes", "INTEGRATION": "0"}
}
func TestGateAliasesAndIndividualTargets(t *testing.T) {
	for _, target := range []string{"verify", "check", "build"} {
		t.Run(target, func(t *testing.T) {
			f := newFixture(t)
			out, e := f.make(target, nil, "MODULE=")
			good(t, out, e)
			has(t, out, "All checks passed.")
			commands := f.commands()
			last := -1
			for _, phase := range []string{"mod tidy -diff", "vet ./...", "test ./... -count=1", "test -race ./... -count=1", "scanner|", "build ./..."} {
				i := strings.Index(commands, phase)
				if i <= last {
					t.Fatalf("wrong gate order: %s", commands)
				}
				last = i
			}
			if strings.Count(commands, "build ./...") != 1 {
				t.Fatal(commands)
			}
			lacks(t, commands, "install ")
		})
	}
	for target, command := range map[string]string{"vet": "vet ./...", "test": "test ./... -count=1", "test-race": "test -race ./... -count=1"} {
		t.Run(target, func(t *testing.T) {
			f := newFixture(t)
			out, e := f.make(target, nil)
			good(t, out, e)
			has(t, f.commands(), command)
		})
	}
}
func TestScopedGates(t *testing.T) {
	f := newFixture(t)
	f.write("config/config.go", "package config\n", false)
	f.write("config/provider/provider.go", "package provider\n", false)
	f.write("unrelated/bad.go", "package unrelated;var Bad=1\n", false)
	for _, target := range []string{"verify", "check", "build"} {
		f.remove("commands.log")
		out, e := f.make(target, nil, "MODULE=config")
		good(t, out, e)
		commands := f.commands()
		for _, phase := range []string{"vet", "test", "test -race", "build"} {
			has(t, commands, phase+" ./config/...")
		}
		if strings.Count(commands, "build ./config/...") != 1 || strings.Count(commands, "scanner|") != 2 {
			t.Fatal(commands)
		}
		lacks(t, commands, "mod tidy")
		lacks(t, commands, " ./...")
		has(t, commands, "-tags=integration")
		has(t, out, "Shared manifest tidy validation requires full-project")
	}
	out, e := f.make("fmt-check", nil)
	bad(t, out, e, "unrelated/bad.go")
	for target, command := range map[string]string{"vet": "vet", "test": "test", "test-race": "test -race", "license-check": ""} {
		out, e := f.make(target, nil, "MODULE=./config/")
		good(t, out, e)
		if command != "" {
			has(t, f.commands(), command+" ./config/...")
		}
	}
	out, e = f.run(map[string]string{"MODULE": "config"}, filepath.Join(f.root, "internal/scripts/check.sh"), "test")
	good(t, out, e)
	has(t, f.commands(), "test ./config/...")
}
func TestFormattingAndFailurePropagation(t *testing.T) {
	for _, scope := range []string{"", "config"} {
		t.Run("format/"+scope, func(t *testing.T) {
			f := newFixture(t)
			name := "bad.go"
			pkg := "fixture"
			if scope != "" {
				name = scope + "/bad.go"
				pkg = "config"
			}
			before := "package " + pkg + ";var Bad=1\n"
			f.write(name, before, false)
			out, e := f.make("verify", nil, "MODULE="+scope)
			bad(t, out, e, "FAIL: Formatting")
			lacks(t, f.commands(), "|vet ")
			lacks(t, out, "All checks passed.")
			if f.read(name) != before {
				t.Fatal("formatting mutated source")
			}
		})
		for _, phase := range []string{"vet", "test", "race", "build"} {
			t.Run(scope+"/"+phase, func(t *testing.T) {
				f := newFixture(t)
				f.write("config/config.go", "package config\n", false)
				out, e := f.make("build", map[string]string{"FAIL_GO": phase}, "MODULE="+scope)
				bad(t, out, e, "controlled "+phase+" failure")
				lacks(t, out, "All checks passed.")
			})
		}
	}
	f := newFixture(t)
	out, e := f.make("verify", map[string]string{"FAIL_LICENSE": "yes"})
	bad(t, out, e, "Not allowed license GPL-3.0")
	has(t, out, "FAIL: Dependency licenses")
	lacks(t, f.commands(), "build ./...")
	f = newFixture(t)
	out, e = f.make("verify", map[string]string{"FAIL_SCANNER_RUNTIME": "yes"})
	bad(t, out, e, "scanner runtime failure")
	lacks(t, out, "PASS: Dependency licenses")
	lacks(t, f.commands(), "build ./...")
}
func TestNestedModulesAndScopeBoundaries(t *testing.T) {
	f := newFixture(t)
	f.write("group/top.go", "package group\n", false)
	for _, m := range []string{"group/child", "other"} {
		f.write(m+"/go.mod", "module example.com/"+filepath.Base(m)+"\n\ngo 1.26.0\n", false)
		f.write(m+"/source.go", "package child\n", false)
	}
	f.write("group/child/sub/sub.go", "package sub\n", false)
	out, e := f.make("verify", nil, "MODULE=group")
	good(t, out, e)
	commands := f.commands()
	has(t, commands, "go|"+f.root+"|test ./group/...")
	has(t, commands, f.root+"/group/child|test ./...")
	has(t, commands, f.root+"/group/child|mod tidy -diff")
	lacks(t, commands, f.root+"|mod tidy")
	lacks(t, commands, "|"+f.root+"/other|")
	if strings.Count(commands, "scanner|") != 4 {
		t.Fatal(commands)
	}
	f.remove("commands.log")
	out, e = f.make("verify", nil, "MODULE=group/child/sub")
	good(t, out, e)
	has(t, f.commands(), f.root+"/group/child|test ./sub/...")
	lacks(t, f.commands(), "mod tidy")
	if strings.Count(f.commands(), "scanner|") != 2 {
		t.Fatal(f.commands())
	}
	f.remove("group/top.go")
	f.remove("commands.log")
	out, e = f.make("test", nil, "MODULE=group")
	good(t, out, e)
	has(t, f.commands(), f.root+"/group/child|test ./...")
	lacks(t, f.commands(), "test ./group/...")
	f.write("a/go.mod", "module example.com/a\n\ngo 1.26.0\n", false)
	f.write("a/sub/sub.go", "package sub\n", false)
	out, e = f.make("test", nil, "MODULE=a/sub")
	good(t, out, e)
	has(t, f.commands(), f.root+"/a|test ./sub/...")
	f.remove("commands.log")
	out, e = f.make("verify", nil)
	good(t, out, e)
	if strings.Count(f.commands(), "scanner|") != 8 {
		t.Fatal(f.commands())
	}
}
func TestIndependentModulesWithoutRootManifest(t *testing.T) {
	f := newFixture(t)
	f.remove("go.mod")
	f.remove("fixture.go")
	f.write("go.work", "invalid workspace must not be used\n", false)
	for _, m := range []string{"group/one", "group/two", "other"} {
		f.write(m+"/go.mod", "module example.com/"+m+"\n\ngo 1.26.0\n", false)
		f.write(m+"/source.go", "package fixture\n", false)
	}
	out, e := f.make("verify", nil, "MODULE=group")
	good(t, out, e)
	for _, m := range []string{"group/one", "group/two"} {
		has(t, f.commands(), f.root+"/"+m+"|mod tidy -diff")
		has(t, f.commands(), f.root+"/"+m+"|test ./...")
	}
	lacks(t, f.commands(), "|"+f.root+"/other|")
	if strings.Count(f.commands(), "scanner|") != 4 {
		t.Fatal(f.commands())
	}
}
func TestInvalidScopesAndLoadingErrors(t *testing.T) {
	f := newFixture(t)
	f.write("config/config.go", "package config\n", false)
	f.write("empty/notes.txt", "not source\n", false)
	f.write("legacy/hidden/hidden.go", "package hidden\n", false)
	for _, scope := range []string{".", "./", "..", "../config", "config/../config", "/tmp", "config//sub", "config/...", "config/*", "-race", "config;echo bad", "config`id`", "config\\sub", "missing", "empty", "legacy/hidden", "internal/tools"} {
		f.remove("commands.log")
		out, e := f.make("verify", nil, "MODULE="+scope)
		bad(t, out, e, "MODULE")
		lacks(t, f.commands(), "scanner|")
		lacks(t, f.commands(), "|test ")
	}
	if e := os.Symlink(filepath.Join(f.root, "config"), filepath.Join(f.root, "link")); e != nil {
		t.Fatal(e)
	}
	for _, scope := range []string{"link", "link/sub"} {
		out, e := f.make("test", nil, "MODULE="+scope)
		bad(t, out, e, "must not traverse symlinks")
	}
	f.write("inactive/inactive.go", "//go:build never_selected_fixture\n\npackage inactive\n", false)
	out, e := f.make("test", nil, "MODULE=inactive")
	bad(t, out, e, "no buildable Go packages")
	f.write("config/other.go", "package conflicting\n", false)
	out, e = f.make("test", nil, "MODULE=config")
	bad(t, out, e, "found packages")
	f.remove("config/other.go")
	f.write(".gitignore", f.read(".gitignore")+"\n/config/\n", false)
	out, e = f.make("test", nil, "MODULE=config")
	bad(t, out, e, "no project-owned Go source")
}
func TestRealGoTestSelectionAndFailure(t *testing.T) {
	f := newFixture(t)
	f.write("config/config.go", "package config\n", false)
	f.write("config/sub/sub_test.go", "package sub\nimport \"testing\"\nfunc TestIncluded(t *testing.T) {}\n", false)
	f.write("child/go.mod", "module example.com/child\n\ngo 1.26.0\n", false)
	f.write("child/failure_test.go", "package child\nimport \"testing\"\nfunc TestFails(t *testing.T) { t.Fatal(\"controlled real test failure\") }\n", false)
	real := map[string]string{"PATH": os.Getenv("PATH")}
	out, e := f.make("test", real, "MODULE=config")
	good(t, out, e)
	has(t, out, "example.com/fixture/config/sub")
	for _, scope := range []string{"", "child"} {
		out, e := f.make("test", real, "MODULE="+scope)
		bad(t, out, e, "controlled real test failure")
		has(t, out, "FAIL: Unit tests")
	}
}
func TestDiscoveryIgnoresAndGitInventory(t *testing.T) {
	f := newFixture(t)
	f.write(".gitignore", f.read(".gitignore")+"\nignored.go\n", false)
	for _, p := range []string{"ignored.go", "internal/tools/cache/go.mod", "internal/tools/cache/bad.go", "legacy/other/go.mod", "legacy/other/bad.go", "docs/src/_sources/bad.go", "testdata/bad.go"} {
		f.write(p, "this is not Go code\n", false)
	}
	out, e := f.make("fmt-check", nil)
	good(t, out, e)
	for _, rule := range []string{"!fixture.go\n", "**/bad.go\n", "src/*.go\n"} {
		f.write(".gitignore", rule, false)
		out, e := f.make("fmt-check", nil)
		bad(t, out, e, "require readable Git metadata")
	}
	f.write("dir with spaces/extra.go", "package extra\n", false)
	f.write("inventory", "go.mod\x00fixture.go\x00deleted.go\x00dir with spaces/extra.go\x00", false)
	f.write("fake-bin/git", gitFixture, true)
	out, e = f.make("fmt-check", nil)
	good(t, out, e)
	lacks(t, out, "source-export")
}
func TestLicensingToolInstallationAndIsolation(t *testing.T) {
	t.Run("pinned and isolated", func(t *testing.T) {
		f := newFixture(t)
		f.write("fake-bin/go-licenses", "#!/bin/sh\necho 'PATH scanner must not run' >&2\nexit 99\n", true)
		out, e := f.make("license-check", nil)
		good(t, out, e)
		f.remove("internal/tools/bin/go-licenses")
		if e = os.Symlink(filepath.Join(f.root, "scanner-template"), filepath.Join(f.root, "internal/tools/bin/go-licenses")); e != nil {
			t.Fatal(e)
		}
		out, e = f.make("license-check", nil)
		bad(t, out, e, "symlinked scanner")
	})
	t.Run("active Go root", func(t *testing.T) {
		f := newFixture(t)
		cmd := exec.Command(f.realGo, "env", "GOROOT")
		b, e := cmd.Output()
		if e != nil {
			t.Fatal(e)
		}
		out, e := f.make("license-check", map[string]string{"EXPECTED_GOROOT": strings.TrimSpace(string(b))})
		good(t, out, e)
	})
	for _, fault := range []string{"install", "replacement"} {
		t.Run(fault, func(t *testing.T) {
			f := newFixture(t)
			f.cacheScanner("v0.0.0")
			before := f.read("internal/tools/bin/go-licenses")
			extra := map[string]string{"FAIL_GO": "install"}
			part := "controlled installation failure"
			if fault == "replacement" {
				p := f.write("wrong-scanner", strings.ReplaceAll(scannerFixture, "fixture-version=v2.0.1", "fixture-version=v99.0.0"), true)
				extra = map[string]string{"SCANNER_TEMPLATE": p}
				part = "old binary preserved"
			}
			out, e := f.make("license-check", extra)
			bad(t, out, e, part)
			if f.read("internal/tools/bin/go-licenses") != before {
				t.Fatal("old binary lost")
			}
			matches, _ := filepath.Glob(filepath.Join(f.root, "internal/tools/.install.*"))
			if len(matches) > 0 {
				t.Fatal(matches)
			}
		})
	}
	t.Run("install and reuse", func(t *testing.T) {
		f := newFixture(t)
		f.remove("internal/tools/bin/go-licenses")
		out, e := f.make("license-check", nil)
		good(t, out, e)
		has(t, f.commands(), "install github.com/google/go-licenses/v2@v2.0.1")
		before, _ := os.Stat(filepath.Join(f.root, "internal/tools/bin/go-licenses"))
		f.remove("commands.log")
		out, e = f.make("license-check", nil)
		good(t, out, e)
		lacks(t, f.commands(), "install ")
		after, _ := os.Stat(filepath.Join(f.root, "internal/tools/bin/go-licenses"))
		if !before.ModTime().Equal(after.ModTime()) {
			t.Fatal("scanner unnecessarily replaced")
		}
	})
}
func TestLicenseReportsAreAtomicAndProjectWide(t *testing.T) {
	f := newFixture(t)
	out, e := f.make("license-report", nil)
	good(t, out, e)
	before := f.read("internal/reports/licenses.csv")
	rows, e := csv.NewReader(strings.NewReader(before)).ReadAll()
	if e != nil || !reflect.DeepEqual(rows, [][]string{{"dep/a", "url,quoted", "BSD-3-Clause"}, {"dep/z", "url", "MIT"}}) {
		t.Fatal(rows, e)
	}
	for _, fault := range []map[string]string{{"FAIL_REPORT": "yes"}, {"UNKNOWN_REPORT": "yes"}} {
		out, e := f.make("license-report", fault)
		if e == nil {
			t.Fatal(out)
		}
		if f.read("internal/reports/licenses.csv") != before {
			t.Fatal("previous report lost")
		}
	}
	matches, _ := filepath.Glob(filepath.Join(f.root, "internal/reports/.licenses.*"))
	if len(matches) > 0 {
		t.Fatal(matches)
	}
	out, e = f.make("license-report", nil, "MODULE=config")
	bad(t, out, e, "project-wide")
	if f.read("internal/reports/licenses.csv") != before {
		t.Fatal("report overwritten")
	}
	for _, script := range []string{"check.sh", "license-check.sh"} {
		out, e := f.run(nil, filepath.Join(f.root, "internal/scripts", script), "unknown")
		bad(t, out, e, "Unknown")
	}
}
func TestUnitCoverageRunsSupportTestsButExcludesTheirStatements(t *testing.T) {
	f := newFixture(t)
	env := f.coverage()
	for _, p := range []string{"internal/noprovider", "internal/registration", "cachetest", "configtest", "schedulertest", "internal/testing/provider", "internal/tooling/helper"} {
		f.write(p+"/source.go", "package fixture\nfunc Value() int {return 1}\n", false)
		f.write(p+"/source_test.go", "package fixture\nimport \"testing\"\nfunc TestValue(t *testing.T) {Value()}\n", false)
	}
	out, e := f.make("coverage", env)
	good(t, out, e)
	commands := f.commands()
	has(t, commands, "-covermode=atomic")
	has(t, commands, "-coverpkg=")
	lacks(t, commands, "docker|")
	lacks(t, commands, "-tags=integration")
	lacks(t, commands, " -race")
	pkgs := f.read("internal/reports/coverage/unit-packages.txt")
	want := "example.com/fixture\nexample.com/fixture/internal/noprovider\nexample.com/fixture/internal/registration\n"
	if pkgs != want {
		t.Fatal(pkgs)
	}
	for _, p := range []string{"cachetest", "configtest", "schedulertest", "internal/testing/provider", "internal/tooling/helper"} {
		has(t, out, "example.com/fixture/"+p)
		lacks(t, f.read("internal/reports/coverage/unit.cover"), "example.com/fixture/"+p)
	}
	if f.read("internal/reports/coverage-unit.out") != f.read("internal/reports/coverage/unit.cover") {
		t.Fatal("stable profile differs")
	}
	has(t, f.read("internal/reports/coverage-unit.html"), `class="cov`)
	if f.exists("internal/reports/coverage/integration.cover") || f.exists("internal/reports/coverage-integration.out") {
		t.Fatal("unit run published integration evidence")
	}
}
func TestGeneratedCodeStillRunsButOnlyHandwrittenStatementsAreEnforced(t *testing.T) {
	f := newFixture(t)
	env := f.coverage()
	f.write("models/model.go", "package models\nfunc Authored() int {return 1}\n", false)
	f.write("models/orm_gen.go", "// Code generated by Gomnium ORM. DO NOT EDIT.\npackage models\nfunc Generated() int {return 2}\n", false)
	f.write("models/model_test.go", "package models\nimport \"testing\"\nfunc TestBoth(t *testing.T) {if Authored()+Generated()!=3{t.Fatal(\"bad model\")}}\n", false)
	f.write("models/ent/client.go", "// Code generated by ent, DO NOT EDIT.\npackage ent\nfunc Value() int{return 1}\n", false)
	f.write("models/ent/client_test.go", "package ent\nimport \"testing\"\nfunc TestNative(t *testing.T){if Value()!=1{t.Fatal(\"bad native\")}}\n", false)
	for _, integration := range []string{"0", "1"} {
		env["INTEGRATION"] = integration
		out, e := f.make("coverage", env)
		good(t, out, e)
		raw := f.read("internal/reports/coverage/raw/unit-0.cover")
		has(t, raw, "/models/orm_gen.go")
		has(t, raw, "/models/ent/client.go")
		kind := "unit"
		if integration == "1" {
			kind = "combined"
		}
		filtered := f.read("internal/reports/coverage/" + kind + ".cover")
		has(t, filtered, "/models/model.go")
		lacks(t, filtered, "orm_gen.go")
		lacks(t, filtered, "/models/ent/")
		summary := f.read("internal/reports/coverage/" + kind + "-summary.md")
		has(t, summary, "models |")
		lacks(t, summary, "models/ent |")
	}
}
func TestScopedCoveragePreservesFullReportsAndNestedModules(t *testing.T) {
	f := newFixture(t)
	env := f.coverage()
	f.write("internal/reports/coverage/unit.cover", "existing full profile\n", false)
	f.write("group/source.go", "package group\nfunc Value() int {return 1}\n", false)
	f.write("group/source_test.go", "package group\nimport \"testing\"\nfunc TestValue(t *testing.T){Value()}\n", false)
	f.write("group/child/go.mod", "module example.com/child\n\ngo 1.26.0\n", false)
	f.write("group/child/child.go", "package child\nfunc Value() int {return 1}\n", false)
	f.write("group/child/child_test.go", "package child\nimport \"testing\"\nfunc TestValue(t *testing.T){Value()}\n", false)
	f.write("unrelated/fail_test.go", "package unrelated\nimport \"testing\"\nfunc TestFail(t *testing.T){t.Fatal(\"must not execute\")}\n", false)
	out, e := f.make("coverage", env, "MODULE=./group/")
	good(t, out, e)
	if f.read("internal/reports/coverage/unit.cover") != "existing full profile\n" {
		t.Fatal("full profile overwritten")
	}
	profile := f.read("internal/reports/coverage/modules/group/unit.cover")
	has(t, profile, "example.com/fixture/group/source.go")
	has(t, profile, "example.com/child/child.go")
	lacks(t, profile, "example.com/fixture/fixture.go")
	has(t, f.commands(), "test ./group/...")
	has(t, f.commands(), f.root+"/group/child|test ./...")
	if f.read("internal/reports/coverage-group.out") != profile {
		t.Fatal("stable profile differs")
	}
	index := f.read("internal/reports/coverage-group.html")
	has(t, index, "coverage/modules/group/unit-0.html")
	has(t, index, "coverage/modules/group/unit-1.html")
}
func TestRestrictedIntegrationAdmissionAndDockerDenial(t *testing.T) {
	t.Run("direct", func(t *testing.T) {
		f := newFixture(t)
		env := f.coverage()
		env["FIXTURE_USER"] = "agent"
		out, e := f.make("integration", env)
		bad(t, out, e, "requires dev or CI")
		lacks(t, f.commands(), "docker|")
		lacks(t, f.commands(), "-tags=integration")
	})
	for _, fault := range []string{"agent", "docker"} {
		t.Run(fault, func(t *testing.T) {
			f := newFixture(t)
			env := f.coverage()
			env["INTEGRATION"] = "1"
			if fault == "agent" {
				env["FIXTURE_USER"] = "agent"
			} else {
				env["FAIL_DOCKER"] = "yes"
			}
			f.write("internal/reports/coverage-integration.out", "previous integration result\n", false)
			out, e := f.make("coverage", env)
			if fault == "agent" {
				bad(t, out, e, "requires dev or CI")
				has(t, out, "no integration tests were executed")
				lacks(t, f.commands(), "docker|")
			} else {
				bad(t, out, e, "permission denied")
				has(t, out, "no integration tests were run")
				has(t, f.commands(), "docker|info")
			}
			lacks(t, f.commands(), "-tags=integration")
			if f.read("internal/reports/coverage-integration.out") != "previous integration result\n" {
				t.Fatal("previous suite lost")
			}
			if !f.exists("internal/reports/coverage-unit.out") {
				t.Fatal("unit profile missing")
			}
		})
	}
}
func TestOptInCoverageUsesLocalFixturesAndCombinesTaggedStatements(t *testing.T) {
	f := newFixture(t)
	env := f.coverage()
	env["INTEGRATION"] = "1"
	f.write("tagged/extra.go", "//go:build integration\n\npackage tagged\nfunc Value() int{return 2}\n", false)
	f.write("tagged/extra_test.go", "//go:build integration\n\npackage tagged\nimport \"testing\"\nfunc TestValue(t *testing.T){Value()}\n", false)
	out, e := f.make("coverage", env)
	good(t, out, e)
	commands := f.commands()
	if strings.Index(commands, "docker|info") > strings.Index(commands, "vet -tags=integration") {
		t.Fatal(commands)
	}
	has(t, commands, "test -tags=integration ./... -count=1 -race")
	lacks(t, f.read("internal/reports/coverage/unit.cover"), "tagged/extra.go")
	has(t, f.read("internal/reports/coverage/integration.cover"), "tagged/extra.go")
	combined := f.read("internal/reports/coverage/combined.cover")
	has(t, combined, "tagged/extra.go")
	has(t, f.read("internal/reports/coverage/combined-summary.md"), "100.00%")
	if f.read("internal/reports/coverage-integration.out") != combined {
		t.Fatal("stable integration profile differs")
	}
	has(t, combined, "fixture/fixture.go")
	has(t, f.read("internal/reports/coverage-integration.html"), `class="cov`)
}
func TestCoverageRejectsBadOptionsSymlinksAndPreservesOutputOnFailure(t *testing.T) {
	t.Run("bad option", func(t *testing.T) {
		f := newFixture(t)
		env := f.coverage()
		out, e := f.make("coverage", env, "INTEGRATION=yes")
		bad(t, out, e, "INTEGRATION must be 0 or 1")
	})
	for _, name := range []string{"internal/reports/coverage", "internal/reports/coverage-unit.out"} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			env := f.coverage()
			outside := filepath.Join(f.temp, "outside")
			if strings.HasSuffix(name, ".out") {
				if e := os.WriteFile(outside, []byte("unchanged\n"), 0644); e != nil {
					t.Fatal(e)
				}
			} else {
				os.Mkdir(outside, 0755)
			}
			os.MkdirAll(filepath.Dir(filepath.Join(f.root, name)), 0755)
			if e := os.Symlink(outside, filepath.Join(f.root, name)); e != nil {
				t.Fatal(e)
			}
			out, e := f.make("coverage", env)
			bad(t, out, e, "symlinked coverage output")
			lacks(t, f.commands(), "|test ")
			if strings.HasSuffix(name, ".out") {
				b, _ := os.ReadFile(outside)
				if string(b) != "unchanged\n" {
					t.Fatal("outside file modified")
				}
			} else {
				entries, _ := os.ReadDir(outside)
				if len(entries) != 0 {
					t.Fatal("outside directory modified")
				}
			}
		})
	}
	t.Run("test failure", func(t *testing.T) {
		f := newFixture(t)
		env := f.coverage()
		env["INTEGRATION"] = "1"
		env["FAIL_GO"] = "test"
		out, e := f.make("coverage", env)
		bad(t, out, e, "controlled test failure")
		lacks(t, f.commands(), "docker|")
		if f.exists("internal/reports/coverage/unit-summary.md") || f.exists("internal/reports/coverage-unit.out") {
			t.Fatal("partial coverage published")
		}
	})
}
func TestHelperOnlyCoverageExecutesTestsWithEmptyDenominator(t *testing.T) {
	f := newFixture(t)
	env := f.coverage()
	f.write("schedulertest/contract_test.go", "package schedulertest\nimport \"testing\"\nfunc TestIncluded(t *testing.T){}\n", false)
	out, e := f.make("coverage", env, "MODULE=schedulertest")
	good(t, out, e)
	has(t, out, "selected tests still execute")
	if f.read("internal/reports/coverage/modules/schedulertest/unit.cover") != "mode: atomic\n" || f.read("internal/reports/coverage/modules/schedulertest/unit-packages.txt") != "" {
		t.Fatal("helper statements included")
	}
	has(t, f.read("internal/reports/coverage-schedulertest.html"), "No production statements")
}
