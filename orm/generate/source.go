package generate

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// parse treats a directory as one package. Each file keeps its own import scope;
// graph resolution happens only after every supported model has been collected.
func parse(source string) (graph, error) {
	files, err := sourceFiles(source)
	if err != nil {
		return graph{}, err
	}
	var g graph
	declarations := map[string]string{}
	for _, path := range files {
		part, err := parseFile(path)
		if err != nil {
			return g, fmt.Errorf("%s: %w", path, err)
		}
		// Build-constrained helpers (e.g. a go:build ignore generation command) are
		// irrelevant. Build-constrained models would make the schema host-dependent.
		constrained, err := constrainedSource(path)
		if err != nil {
			return g, err
		}
		if constrained {
			if len(part.Models) > 0 {
				return g, fmt.Errorf("orm: build-constrained models are unsupported: %s", path)
			}
			continue
		}
		if g.Package == "" {
			g.Package = part.Package
		} else if g.Package != part.Package {
			return g, fmt.Errorf("orm: mixed source packages %s and %s", g.Package, part.Package)
		}
		for _, m := range part.Models {
			if previous, ok := declarations[m.Name]; ok {
				return g, fmt.Errorf("orm: duplicate model %s in %s and %s", m.Name, previous, path)
			}
			declarations[m.Name] = path
			g.Models = append(g.Models, m)
		}
	}
	if err := rejectAliases(files, g.Models); err != nil {
		return g, err
	}
	slices.SortFunc(g.Models, func(a, b model) int { return strings.Compare(a.Name, b.Name) })
	return resolveGraph(g)
}
func sourceFiles(source string) ([]string, error) {
	info, err := os.Lstat(source)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("orm: symlinked source %s", source)
	}
	if !info.IsDir() {
		if !info.Mode().IsRegular() || !strings.HasSuffix(source, ".go") || strings.HasSuffix(source, "_test.go") {
			return nil, fmt.Errorf("orm: source must be a model Go file or package directory")
		}
		if generatedSource(source) {
			return nil, fmt.Errorf("orm: generated source is not authoritative")
		}
		return []string{source}, nil
	}
	entries, err := os.ReadDir(source)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		path := filepath.Join(source, name)
		if entry.Type()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("orm: symlinked source %s", path)
		}
		if entry.IsDir() {
			continue
		}
		if !entry.Type().IsRegular() {
			return nil, fmt.Errorf("orm: source is not a regular Go file: %s", path)
		}
		if generatedSource(path) {
			continue
		}
		files = append(files, path)
	}
	slices.Sort(files)
	return files, nil
}
func generatedSource(path string) bool {
	data, err := os.ReadFile(path)
	return err == nil && bytes.HasPrefix(bytes.TrimSpace(data), []byte("// Code generated"))
}
func constrainedSource(path string) (bool, error) {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
	if err != nil {
		return false, err
	}
	for _, group := range file.Comments {
		if group.Pos() > file.Package {
			break
		}
		for _, c := range group.List {
			if strings.HasPrefix(c.Text, "//go:build ") || strings.HasPrefix(c.Text, "// +build ") {
				return true, nil
			}
		}
	}
	// Go also applies filename constraints, without an explicit build comment.
	base := strings.TrimSuffix(filepath.Base(path), ".go")
	parts := strings.Split(base, "_")
	for _, suffix := range parts[len(parts)-1:] {
		if len(parts) > 1 && slices.Contains([]string{"aix", "android", "darwin", "dragonfly", "freebsd", "illumos", "ios", "js", "linux", "netbsd", "openbsd", "plan9", "solaris", "wasip1", "windows", "386", "amd64", "arm", "arm64", "loong64", "mips", "mipsle", "mips64", "mips64le", "ppc64", "ppc64le", "riscv64", "s390x", "wasm"}, suffix) {
			return true, nil
		}
	}
	return false, nil
}

// rejectAliases also catches a non-struct type alias to a model, across files.
func rejectAliases(files []string, models []model) error {
	for _, path := range files {
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				id, ok := ts.Type.(*ast.Ident)
				if ok && slices.ContainsFunc(models, func(m model) bool { return m.Name == id.Name }) {
					return fmt.Errorf("orm: derived model declarations are unsupported: %s", ts.Name.Name)
				}
			}
		}
	}
	return nil
}

func modelType(expr ast.Expr, imports map[string]string) (string, error) {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name, nil
	case *ast.StarExpr:
		s, err := modelType(t.X, imports)
		return "*" + s, err
	case *ast.ArrayType:
		if t.Len != nil {
			return "", fmt.Errorf("orm: fixed array model fields are unsupported")
		}
		s, err := modelType(t.Elt, imports)
		return "[]" + s, err
	case *ast.SelectorExpr:
		if qualifier, ok := t.X.(*ast.Ident); ok {
			switch imports[qualifier.Name] {
			case "github.com/gomnium/gomnium/orm":
				if slices.Contains([]string{"Date", "Time", "Decimal", "Set", "JSON"}, t.Sel.Name) {
					return "orm." + t.Sel.Name, nil
				}
			case "time":
				if t.Sel.Name == "Time" {
					return "time.Time", nil
				}
			case "github.com/google/uuid":
				if t.Sel.Name == "UUID" {
					return "uuid.UUID", nil
				}
			}
		}
	}
	return "", fmt.Errorf("orm: unsupported field type expression")
}
