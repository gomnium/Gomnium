package generate

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"entgo.io/ent/entc/gen"
	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/orm"
)

// PostgresType is a supported PostgreSQL storage override, not an SQL fragment.
type PostgresType string

const (
	PostgresText        PostgresType = "text"
	PostgresTimestampTZ PostgresType = "timestamptz"
)

// DatabaseDefault selects a reviewed database expression. Application defaults
// remain explicit in the model; a database default does not replace them.
type DatabaseDefault string

const ClockTimestamp DatabaseDefault = "clock_timestamp()"

// FieldMetadata augments a scalar by its Go field name.
type FieldMetadata struct {
	Type                         orm.LogicalType
	Precision, Scale             int
	Values                       []string
	ValueLabelKeys               map[string]string
	MinSelections, MaxSelections *int
	PostgresType                 PostgresType
	Default                      DatabaseDefault
}

// IndexMetadata declares an index in exact column order using Go field names.
// Where is trusted PostgreSQL DDL, like native entsql.IndexWhere. It is never
// accepted in struct tags or loaded from runtime configuration.
type IndexMetadata struct {
	Name   string
	Fields []string
	Unique bool
	Where  string
}

// ModelMetadata is associated, authored build-time schema policy, not a second
// entity definition. All referenced models, fields and relationships must exist.
// Checks are named, trusted PostgreSQL DDL expressions, like entsql.Checks. Review
// them as code. These native expression boundaries deliberately do not claim to
// parse or sanitize arbitrary SQL. Never supply user or configuration input.
type ModelMetadata struct {
	// Localization binds labels to discovered models/fields. Publication is
	// explicit; sensitive and write-only fields cannot acquire UI descriptors.
	Localization *ModelLocalization
	Fields       map[string]FieldMetadata
	Checks       map[string]string
	Indexes      []IndexMetadata
	// ForeignKeys maps owning hasOne/hasMany Go relationship names to exact
	// constraint symbols. RESTRICT remains the deletion policy.
	ForeignKeys map[string]string
}

func (g *graph) applyMetadata(metadata map[string]ModelMetadata) error {
	for name, meta := range metadata {
		i := slices.IndexFunc(g.Models, func(m model) bool { return m.Name == name })
		if i < 0 {
			return fmt.Errorf("orm: metadata references unknown model %s", name)
		}
		m := &g.Models[i]

		for name, meta := range meta.Fields {
			i := slices.IndexFunc(m.Fields, func(f field) bool { return f.Name == name })
			if i < 0 {
				return fmt.Errorf("orm: metadata references unknown field %s.%s", m.Name, name)
			}
			f := &m.Fields[i]
			switch meta.PostgresType {
			case "":
			case PostgresText:
				if f.Base != "string" {
					return fmt.Errorf("orm: text override requires string")
				}
			case PostgresTimestampTZ:
				if f.Base != "time.Time" {
					return fmt.Errorf("orm: timestamptz override requires time.Time")
				}
			default:
				return fmt.Errorf("orm: unsupported PostgreSQL type %q", meta.PostgresType)
			}
			if meta.Default != "" && (meta.Default != ClockTimestamp || f.Base != "time.Time" || f.Nullable || f.Tags["default"] != "now") {
				return fmt.Errorf("orm: clock default requires non-null time.Time with default:now")
			}
			f.PostgresType, f.DatabaseDefault = string(meta.PostgresType), string(meta.Default)
			if err := logicalField(f, meta); err != nil {
				return err
			}
		}
		if err := g.localize(*m, meta.Localization); err != nil {
			return err
		}
		for name, expression := range meta.Checks {
			if !postgresIdentifier(name) || strings.TrimSpace(expression) == "" {
				return fmt.Errorf("orm: invalid named CHECK")
			}
		}
		m.Checks = maps.Clone(meta.Checks)
		for _, idx := range meta.Indexes {
			if !postgresIdentifier(idx.Name) || len(idx.Fields) == 0 || idx.Where != "" && strings.TrimSpace(idx.Where) == "" {
				return fmt.Errorf("orm: invalid metadata index")
			}
			if slices.ContainsFunc(m.Indexes, func(i modelIndex) bool { return i.Name == idx.Name }) {
				return fmt.Errorf("orm: duplicate index %s", idx.Name)
			}
			out := modelIndex{Name: idx.Name, Unique: idx.Unique, Where: idx.Where}
			for _, name := range idx.Fields {
				i := slices.IndexFunc(m.Fields, func(f field) bool { return f.Name == name })
				if i < 0 || slices.Contains(out.Fields, m.Fields[i].Key) {
					return fmt.Errorf("orm: unknown or duplicate index field %s", name)
				}
				out.Fields = append(out.Fields, m.Fields[i].Key)
			}
			m.Indexes = append(m.Indexes, out)
		}
		for name, symbol := range meta.ForeignKeys {
			i := slices.IndexFunc(m.Relations, func(r relation) bool { return r.Name == name })
			if i < 0 || !postgresIdentifier(symbol) || (m.Relations[i].Kind != "hasOne" && m.Relations[i].Kind != "hasMany") {
				return fmt.Errorf("orm: FK symbol requires owning hasOne/hasMany relationship")
			}
			m.Relations[i].Symbol = symbol
		}
	}
	for i := range g.Models {
		for j := range g.Models[i].Fields {
			f := &g.Models[i].Fields[j]
			if _, ok := metadata[g.Models[i].Name].Fields[f.Name]; !ok {
				if e := logicalField(f, FieldMetadata{}); e != nil {
					return e
				}
			}
		}
	}
	for i := range g.Models {
		m := &g.Models[i]
		for _, f := range m.Fields {
			if f.Logical != "enum" && f.Logical != "set" {
				continue
			}
			if m.Checks == nil {
				m.Checks = map[string]string{}
			}
			name := snake(m.Name) + "_" + f.Key + "_choices"
			if !postgresIdentifier(name) {
				return fmt.Errorf("orm: generated choice check name too long")
			}
			if _, ok := m.Checks[name]; ok {
				return fmt.Errorf("orm: conflicting choice check")
			}
			column := `"` + f.Column + `"`
			quoted := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
			if f.Logical == "enum" {
				vs := make([]string, len(f.Values))
				for i, v := range f.Values {
					vs[i] = quoted(v)
				}
				m.Checks[name] = column + " IN (" + strings.Join(vs, ",") + ")"
			} else {
				b, _ := json.Marshal(f.Values)
				m.Checks[name] = "jsonb_typeof(" + column + ") = 'array' AND " + column + " <@ " + quoted(string(b)) + "::jsonb AND jsonb_array_length(" + column + ") BETWEEN " + fmt.Sprint(selectionMin(f)) + " AND " + fmt.Sprint(selectionMax(f))
			}
		}
	}
	slices.SortFunc(g.Descriptors, func(a, b locale.Descriptor) int { return strings.Compare(a.Key, b.Key) })
	return nil
}

// PostgreSQL silently truncates longer symbols; reject them so reviewed names
// remain exact on the supported server's standard 63-byte identifier limit.
func postgresIdentifier(name string) bool { return len(name) <= 63 && identifier(name) }

// sharedKeys binds Ent's private FK descriptor to the existing assigned ID.
// Ent v0.14.6 cannot expose its ID via edge.Field; this is the same public gen
// hook mechanism used by the reviewed Auth graph, limited to validated models.
func sharedKeys(g graph) gen.Hook {
	return func(next gen.Generator) gen.Generator {
		return gen.GenerateFunc(func(graph *gen.Graph) error {
			for _, m := range g.Models {
				for _, r := range m.Relations {
					if !r.SharedKey || r.Kind != "belongsTo" {
						continue
					}
					bound := false
					for _, node := range graph.Nodes {
						if node.Name != m.Name {
							continue
						}
						for _, fk := range node.ForeignKeys {
							if fk.Field.StorageKey() == node.ID.StorageKey() {
								fk.Field, fk.UserDefined, bound = node.ID, true, true
							}
						}
					}
					if !bound {
						return fmt.Errorf("orm: shared key not bound for %s.%s", m.Name, r.Name)
					}
				}
			}
			return next.Generate(graph)
		})
	}
}
