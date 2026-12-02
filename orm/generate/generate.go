// Package generate translates supported application model structs to Ent schemas
// and typed facade methods. This is a build-time compiler, never a runtime mapper.
package generate

import (
	"bytes"
	"fmt"
	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/orm"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"unicode"
)

// Options selects one model file or all authored Go files in one package directory.
// Source never recursively selects subpackages. EntPackage is the import path of
// EntTarget. Output and generated directories must stay inside the source module.
type Options struct {
	Source, SchemaTarget, EntTarget, EntPackage, Output string
	// Metadata is trusted build-time schema policy associated with the models.
	// It must never be populated from runtime configuration or untrusted input.
	Metadata map[string]ModelMetadata
	// Upsert enables native Ent conditional conflict builders, not a facade policy.
	Upsert bool
}
type field struct {
	Exposure                                                 orm.Exposure
	Logical                                                  string
	Precision, Scale                                         int
	Values                                                   []string
	MinSelections, MaxSelections                             *int
	ValueLabelKeys                                           map[string]string
	Name, Type, Base, Key, Column, Builder                   string
	PublicID                                                 string
	Private                                                  bool
	Nullable, Excluded, Immutable, Readonly, Writeonly, Soft bool
	Tags                                                     map[string]string
	PostgresType, DatabaseDefault                            string
}
type relation struct {
	Exposure orm.Exposure
	PublicID string

	Name, Target, Kind, Ref, FK, Join, PK string
	Many                                  bool
	Owner                                 bool
	SharedKey                             bool
	KeyColumn, Symbol                     string
	Private                               bool
}
type model struct {
	Name, Table, PK, Schema string
	Fields                  []field
	Relations               []relation
	Soft                    string
	Indexes                 []modelIndex
	Checks                  map[string]string
	AssignedID              bool
}
type modelIndex struct {
	Name   string
	Fields []string
	Unique bool
	Where  string
}
type graph struct {
	Package, EntPackage string
	Models              []model
	Imports             map[string]string
	Descriptors         []locale.Descriptor
	LabelKeys           map[string]string
	PublicIDs           map[string]string
	ModelIDs            map[string]string
}

func snake(v string) string {
	var b strings.Builder
	r := []rune(v)
	for i, c := range r {
		if unicode.IsUpper(c) && i > 0 && (unicode.IsLower(r[i-1]) || i+1 < len(r) && unicode.IsLower(r[i+1])) {
			b.WriteByte('_')
		}
		b.WriteRune(unicode.ToLower(c))
	}
	return b.String()
}
func tags(raw string) (map[string]string, error) {
	out := map[string]string{}
	if raw == "" {
		return out, nil
	}
	s, e := strconv.Unquote(raw)
	if e != nil {
		return nil, e
	}
	t := reflect.StructTag(s).Get("orm")
	if t == "-" {
		out["-"] = ""
		return out, nil
	}
	for _, part := range strings.Split(t, ";") {
		if part == "" {
			continue
		}
		k, v, _ := strings.Cut(part, ":")
		if _, ok := out[k]; ok {
			return nil, fmt.Errorf("duplicate orm option %s", k)
		}
		if !slices.Contains([]string{"table", "column", "unique", "index", "immutable", "readonly", "writeonly", "default", "required", "min", "max", "minlen", "maxlen", "softdelete", "relation", "ref", "fk", "join", "schema", "collation", "sensitive", "exposure"}, k) {
			return nil, fmt.Errorf("unknown orm option %s", k)
		}
		out[k] = v
	}
	return out, nil
}
func has(t map[string]string, k string) bool { _, ok := t[k]; return ok }
func parseFile(path string) (graph, error) {
	g := graph{Imports: map[string]string{}}
	fs := token.NewFileSet()
	f, e := parser.ParseFile(fs, path, nil, 0)
	if e != nil {
		return g, e
	}
	g.Package = f.Name.Name
	for _, i := range f.Imports {
		p, _ := strconv.Unquote(i.Path.Value)
		n := filepath.Base(p)
		if i.Name != nil {
			n = i.Name.Name
		}
		g.Imports[n] = p
	}
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, s := range gd.Specs {
			ts, ok := s.(*ast.TypeSpec)
			if !ok {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				continue
			}
			m := model{Name: ts.Name.Name}
			embedded := false
			for _, af := range st.Fields.List {
				if len(af.Names) != 0 {
					continue
				}
				if ptr, ok := af.Type.(*ast.StarExpr); ok {
					if se, ok := ptr.X.(*ast.SelectorExpr); ok {
						if q, ok := se.X.(*ast.Ident); ok && g.Imports[q.Name] == "github.com/gomnium/gomnium/orm" && se.Sel.Name == "Model" {
							return g, fmt.Errorf("orm: embed orm.Model by value")
						}
					}
				}
				se, ok := af.Type.(*ast.SelectorExpr)
				id, _ := func() (*ast.Ident, bool) {
					if !ok {
						return nil, false
					}
					v, o := se.X.(*ast.Ident)
					return v, o
				}()
				if ok && id != nil && g.Imports[id.Name] == "github.com/gomnium/gomnium/orm" && se.Sel.Name == "Model" {
					embedded = true
					if af.Tag != nil {
						t, e := tags(af.Tag.Value)
						if e != nil {
							return g, e
						}
						for k := range t {
							if k != "table" && k != "schema" {
								return g, fmt.Errorf("orm: Model accepts only table and schema")
							}
						}
						m.Table = t["table"]
						m.Schema = t["schema"]
					}
				}
			}
			if !embedded {
				continue
			}
			if ts.Assign.IsValid() || ts.TypeParams != nil {
				return g, fmt.Errorf("orm: aliases and generic models are unsupported: %s", m.Name)
			}
			if !ast.IsExported(m.Name) {
				return g, fmt.Errorf("orm: models must be exported")
			}
			for _, af := range st.Fields.List {
				if len(af.Names) == 0 {
					se, ok := af.Type.(*ast.SelectorExpr)
					if !ok || se.Sel.Name != "Model" {
						return g, fmt.Errorf("orm: unsupported embedded field")
					}
					continue
				}
				if len(af.Names) != 1 {
					return g, fmt.Errorf("orm: declare one field per line")
				}
				name := af.Names[0].Name
				if slices.Contains([]string{"Create", "Update", "Delete", "Purge", "First", "CreateGraph", "ORMQuery", "ORMMetadata", "ORMDecode", "ORMRow", "Model"}, name) {
					return g, fmt.Errorf("orm: field conflicts with generated method %s", name)
				}
				if !ast.IsExported(name) {
					return g, fmt.Errorf("orm: model fields must be exported")
				}
				raw := ""
				if af.Tag != nil {
					raw = af.Tag.Value
				}
				t, e := tags(raw)
				if e != nil {
					return g, e
				}
				if has(t, "-") {
					continue
				}
				typ, e := modelType(af.Type, g.Imports)
				if e != nil {
					return g, e
				}

				if kind, ok := t["relation"]; ok {
					r := relation{Name: name, Kind: kind, Ref: t["ref"], FK: t["fk"], Join: t["join"], Private: has(t, "sensitive") || t["exposure"] == "private", Exposure: orm.Exposure(t["exposure"])}
					r.PublicID = snake(name)
					if af.Tag != nil {
						tag, _ := strconv.Unquote(af.Tag.Value)
						id := strings.Split(reflect.StructTag(tag).Get("json"), ",")[0]
						if id == "-" {
							r.Private = true
						} else if id != "" {
							r.PublicID = id
						}
					}
					if !validExposure(r.Exposure) || r.Exposure == orm.Protected && r.Private {
						return g, fmt.Errorf("orm: incompatible relation exposure")
					}
					r.Many = strings.HasPrefix(typ, "[]*")
					r.Target = strings.TrimPrefix(strings.TrimPrefix(typ, "[]*"), "*")
					if r.Target == typ || !token.IsIdentifier(r.Target) {
						return g, fmt.Errorf("orm: relation %s needs *Model or []*Model", name)
					}
					if !slices.Contains([]string{"hasOne", "hasMany", "belongsTo", "manyToMany"}, kind) || r.Many != (kind == "hasMany" || kind == "manyToMany") {
						return g, fmt.Errorf("orm: invalid relation %s", name)
					}
					for k := range t {
						if !slices.Contains([]string{"relation", "ref", "fk", "join", "schema", "collation", "sensitive", "exposure"}, k) {
							return g, fmt.Errorf("orm: invalid relation option %s", k)
						}
					}
					m.Relations = append(m.Relations, r)
					continue
				}
				x := field{Name: name, Type: typ, Base: strings.TrimPrefix(typ, "*"), Nullable: strings.HasPrefix(typ, "*"), Key: snake(name), Tags: t}
				x.PublicID = x.Key
				if af.Tag != nil {
					tag, _ := strconv.Unquote(af.Tag.Value)
					j := strings.Split(reflect.StructTag(tag).Get("json"), ",")[0]
					if j == "-" {
						x.Private = true
					} else if j != "" {
						x.PublicID = j
					}
				}
				x.Private = x.Private || has(t, "sensitive") || has(t, "writeonly") || t["exposure"] == "private"
				x.Exposure = orm.Exposure(t["exposure"])
				if !validExposure(x.Exposure) || x.Exposure == orm.Protected && (x.Private || x.Base == "[]byte") {
					return g, fmt.Errorf("orm: incompatible field exposure")
				}
				x.Column = x.Key
				if t["column"] != "" {
					x.Column = t["column"]
				}
				if !identifier(x.Column) {
					return g, fmt.Errorf("orm: invalid column %s", x.Column)
				}
				x.Builder = map[string]string{"int": "Int", "int8": "Int8", "int16": "Int16", "int32": "Int32", "int64": "Int64", "uint": "Uint", "uint8": "Uint8", "uint16": "Uint16", "uint32": "Uint32", "uint64": "Uint64", "float32": "Float32", "float64": "Float", "string": "String", "bool": "Bool", "time.Time": "Time", "[]byte": "Bytes", "uuid.UUID": "UUID", "orm.Date": "String", "orm.Time": "String", "orm.Decimal": "String", "orm.Set": "String", "orm.JSON": "String"}[x.Base]
				if strings.HasPrefix(x.Base, "orm.") {
					x.Logical = strings.ToLower(strings.TrimPrefix(x.Base, "orm."))
				}
				if x.Builder == "" {
					return g, fmt.Errorf("orm: unsupported field type %s; use an Ent schema for custom GoType", typ)
				}
				x.Immutable = has(t, "immutable")
				x.Readonly = has(t, "readonly")
				x.Writeonly = has(t, "writeonly")
				x.Soft = has(t, "softdelete")
				if x.Soft {
					if typ != "*time.Time" || m.Soft != "" {
						return g, fmt.Errorf("orm: softdelete requires one *time.Time")
					}
					m.Soft = name
				}
				for k, v := range t {
					switch k {
					case "table", "relation", "ref", "fk", "join", "schema":
						return g, fmt.Errorf("orm: invalid scalar option %s", k)
					case "required", "immutable", "readonly", "writeonly", "softdelete", "sensitive":
						if v != "" {
							return g, fmt.Errorf("orm: %s accepts no value", k)
						}
					case "collation":
						if x.Base != "string" || !identifier(v) {
							return g, fmt.Errorf("orm: collation requires a string field and identifier")
						}
					case "minlen", "maxlen":
						if x.Base != "string" {
							return g, fmt.Errorf("orm: length requires string")
						}
						if n, e := strconv.Atoi(v); e != nil || n < 0 {
							return g, fmt.Errorf("orm: invalid length")
						}
					case "min", "max":
						if !strings.HasPrefix(x.Builder, "Int") && !strings.HasPrefix(x.Builder, "Uint") && !strings.HasPrefix(x.Builder, "Float") && x.Base != "orm.Decimal" {
							return g, fmt.Errorf("orm: bound requires number")
						}
						if x.Base == "orm.Decimal" {
							if _, e := orm.ParseDecimal(v); e != nil {
								return g, e
							}
						} else if _, e := strconv.ParseFloat(v, 64); e != nil {
							return g, e
						}
					}
				}
				if x.Readonly && x.Writeonly || x.Soft && (x.Readonly || x.Writeonly || x.Immutable || has(t, "default")) || x.Nullable && (x.Base == "[]byte" || has(t, "default") || has(t, "required")) {
					return g, fmt.Errorf("orm: conflicting field rules")
				}
				if name == "ID" {
					if typ != "int" && typ != "uuid.UUID" {
						return g, fmt.Errorf("orm: ID must be int or uuid.UUID")
					}
					if typ == "int" && len(t) > 0 {
						return g, fmt.Errorf("orm: integer ID accepts no options")
					}
					if typ == "uuid.UUID" {
						for k, v := range t {
							if k != "column" && k != "immutable" && (k != "default" || v != "new") {
								return g, fmt.Errorf("orm: UUID ID accepts column, immutable and default:new only")
							}
						}
						m.AssignedID = !has(t, "default")
					}
					m.PK = typ
				}
				for _, previous := range m.Fields {
					if previous.Column == x.Column {
						return g, fmt.Errorf("orm: duplicate column %s", x.Column)
					}
				}
				for _, k := range []string{"index", "unique"} {
					v, ok := t[k]
					if !ok || k == "unique" && v == "" {
						continue
					}
					if !identifier(v) {
						return g, fmt.Errorf("orm: index needs an identifier")
					}
					i := slices.IndexFunc(m.Indexes, func(idx modelIndex) bool { return idx.Name == v })
					if i < 0 {
						m.Indexes = append(m.Indexes, modelIndex{Name: v, Fields: []string{x.Key}, Unique: k == "unique"})
					} else {
						if m.Indexes[i].Unique != (k == "unique") {
							return g, fmt.Errorf("orm: inconsistent index uniqueness")
						}
						m.Indexes[i].Fields = append(m.Indexes[i].Fields, x.Key)
					}
				}
				m.Fields = append(m.Fields, x)
			}
			if m.Schema != "" && !identifier(m.Schema) {
				return g, fmt.Errorf("orm: invalid schema namespace")
			}
			if m.Table != "" && !identifier(m.Table) {
				return g, fmt.Errorf("orm: invalid table")
			}
			if !slices.ContainsFunc(m.Fields, func(f field) bool { return f.Name == "ID" }) {
				return g, fmt.Errorf("orm: %s requires an ID field", m.Name)
			}
			g.Models = append(g.Models, m)
		}
	}
	return g, nil
}
func resolveGraph(g graph) (graph, error) {
	hasSchema := slices.ContainsFunc(g.Models, func(m model) bool { return m.Schema != "" })
	if hasSchema && slices.ContainsFunc(g.Models, func(m model) bool { return m.Schema == "" }) {
		return g, fmt.Errorf("orm: schema namespace must be explicit on every model in a qualified graph")
	}

	if len(g.Models) == 0 {
		return g, fmt.Errorf("orm: no models embedding orm.Model")
	}
	for i := range g.Models {
		m := &g.Models[i]
		for j := range m.Relations {
			r := &m.Relations[j]
			ti := slices.IndexFunc(g.Models, func(m model) bool { return m.Name == r.Target })
			if ti < 0 {
				return g, fmt.Errorf("orm: unknown relation target %s", r.Target)
			}
			target := &g.Models[ti]
			r.PK = target.PK
			ri := slices.IndexFunc(target.Relations, func(x relation) bool { return x.Name == r.Ref && x.Target == m.Name })
			if ri < 0 {
				return g, fmt.Errorf("orm: relation %s.%s needs explicit inverse ref", m.Name, r.Name)
			}
			inverse := target.Relations[ri]
			if inverse.Ref != r.Name {
				return g, fmt.Errorf("orm: mismatched inverse")
			}
			r.Owner = r.Kind != "belongsTo" && (r.Kind != "manyToMany" || m.Name+"."+r.Name < r.Target+"."+r.Ref)
			if r.Kind == "belongsTo" {
				if inverse.Kind != "hasOne" && inverse.Kind != "hasMany" {
					return g, fmt.Errorf("orm: belongsTo inverse must be hasOne/hasMany")
				}
				fi := slices.IndexFunc(m.Fields, func(f field) bool { return f.Name == r.FK })
				if fi >= 0 && m.Fields[fi].Name == "ID" {
					if m.PK != target.PK || m.PK != "uuid.UUID" || !m.AssignedID || !m.Fields[fi].Immutable || inverse.Kind != "hasOne" {
						return g, fmt.Errorf("orm: shared key requires an assigned immutable UUID and hasOne inverse")
					}
					r.SharedKey = true
					target.Relations[ri].SharedKey = true
					target.Relations[ri].KeyColumn = m.Fields[fi].Column
				} else if fi < 0 || m.Fields[fi].Base != target.PK || m.Fields[fi].Readonly || m.Fields[fi].Writeonly || m.Fields[fi].Immutable {
					return g, fmt.Errorf("orm: belongsTo requires writable explicit FK matching the target key type")
				}
			} else if r.Kind == "hasOne" || r.Kind == "hasMany" {
				if inverse.Kind != "belongsTo" {
					return g, fmt.Errorf("orm: has relation needs belongsTo inverse")
				}
			} else if inverse.Kind != "manyToMany" {
				return g, fmt.Errorf("orm: manyToMany inverse mismatch")
			}
			if r.Join != "" && (r.Kind != "manyToMany" || !identifier(r.Join) || !r.Owner) {
				return g, fmt.Errorf("orm: join table belongs on owning manyToMany edge")
			}
		}
	}
	return g, nil
}
func identifier(s string) bool {
	if s == "" {
		return false
	}
	for i, c := range s {
		if !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
func render(name, src string, g graph, funcs template.FuncMap) ([]byte, error) {
	t, e := template.New(name).Funcs(funcs).Parse(src)
	if e != nil {
		return nil, e
	}
	var b bytes.Buffer
	if e = t.Execute(&b, g); e != nil {
		return nil, e
	}
	data, e := format.Source(b.Bytes())
	if e != nil {
		return nil, fmt.Errorf("orm generate %s: %w\n%s", name, e, b.String())
	}
	return data, nil
}

func validExposure(e orm.Exposure) bool {
	return e == orm.Public || e == orm.Protected || e == orm.Private
}
