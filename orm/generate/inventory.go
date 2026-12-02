package generate

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/gomnium/gomnium/orm"
)

func (g graph) publicID(m model, f field) string {
	if id := g.PublicIDs[m.Name+"."+f.Name]; id != "" {
		return id
	}
	return f.PublicID
}

// inventory uses the same parsed declaration and localization policy as schema
// generation. It does not inspect a running application's source or SQL schema.
func (g graph) inventory(m model) string {
	d := orm.Metadata{ID: g.modelID(m.Name), Fields: []orm.FieldDescriptor{}}
	for _, f := range m.Fields {
		if f.Private || f.Writeonly {
			continue
		}
		typ := "integer"
		switch f.Base {
		case "string":
			typ = "string"
		case "bool":
			typ = "boolean"
		case "time.Time":
			typ = "datetime"
		case "uuid.UUID":
			typ = "uuid"
		case "[]byte":
			continue
		case "float32", "float64":
			typ = "float"
		}
		if f.Logical != "" {
			typ = f.Logical
		}
		x := orm.FieldDescriptor{Exposure: f.Exposure, ID: g.publicID(m, f), Name: f.Name, Type: typ, Storage: f.Base, DatabaseType: f.PostgresType, Label: defaultLabel(f.Name), Nullable: f.Nullable, Required: has(f.Tags, "required"), ReadOnly: f.Readonly || f.Immutable || f.Name == "ID" || f.Soft, Primary: f.Name == "ID", Unique: has(f.Tags, "unique") && f.Tags["unique"] == "", Sortable: true, Min: f.Tags["min"], Max: f.Tags["max"]}
		x.Immutable = f.Immutable
		x.Precision = f.Precision
		x.Scale = f.Scale
		x.Values = f.Values
		x.MinSelections = f.MinSelections
		x.MaxSelections = f.MaxSelections
		x.Sortable = typ != "set" && typ != "json"
		x.JSONType = "string"
		if typ == "integer" || typ == "float" {
			x.JSONType = "number"
		}
		if typ == "boolean" {
			x.JSONType = "boolean"
		}
		if typ == "set" {
			x.JSONType = "array"
		}
		if typ == "json" {
			x.JSONType = "value"
		}
		for _, v := range f.Values {
			x.Choices = append(x.Choices, orm.Choice{Value: v, LabelKey: f.ValueLabelKeys[v]})
		}
		for _, idx := range m.Indexes {
			if idx.Unique && len(idx.Fields) == 1 && idx.Fields[0] == f.Key && idx.Where == "" {
				x.Unique = true
			}
		}
		for _, v := range []struct {
			k string
			p **int
		}{{"minlen", &x.MinLength}, {"maxlen", &x.MaxLength}} {
			if t, ok := f.Tags[v.k]; ok {
				n, _ := strconv.Atoi(t)
				*v.p = &n
			}
		}
		if v, ok := f.Tags["default"]; ok && v != "now" && v != "new" {
			if f.Base == "string" || typ == "decimal" || typ == "date" || typ == "time" {
				x.Default, _ = json.Marshal(v)
			} else if json.Valid([]byte(v)) {
				x.Default = json.RawMessage(v)
			}
		}
		// localize records the exact stable association; it is not guessed from labels.
		for _, label := range g.Descriptors {
			if label.Key == fLabelKey(m, f, g) {
				x.LabelKey = label.Key
				x.Label = label.Source.Other
				d.ID = label.Owner
				for _, help := range g.Descriptors {
					if help.Key == strings.TrimSuffix(label.Key, ".label")+".help" {
						x.DescriptionKey = help.Key
						x.Description = help.Source.Other
					}
				}
			}
		}
		d.Fields = append(d.Fields, x)
	}
	for _, r := range m.Relations {
		if r.Private {
			continue
		}
		vt := "integer"
		if r.PK == "uuid.UUID" {
			vt = "uuid"
		}
		nullable := r.Kind == "hasOne"
		if r.Kind == "belongsTo" {
			for _, f := range m.Fields {
				if f.Name == r.FK {
					nullable = f.Nullable
				}
			}
		}
		id := r.PublicID
		if override := g.PublicIDs[m.Name+"."+r.Name]; override != "" {
			id = override
		}
		labelKey := g.LabelKeys[m.Name+"."+r.Name]
		label, help, helpKey := defaultLabel(r.Name), "", ""
		for _, text := range g.Descriptors {
			if text.Key == labelKey {
				label = text.Source.Other
			}
			if labelKey != "" && text.Key == strings.TrimSuffix(labelKey, ".label")+".help" {
				help = text.Source.Other
				helpKey = text.Key
			}
		}
		d.Fields = append(d.Fields, orm.FieldDescriptor{Exposure: r.Exposure, Required: !nullable && !r.Many, LabelKey: labelKey, Description: help, DescriptionKey: helpKey, Nullable: nullable, ID: id, Name: r.Name, Type: "relation", ReadOnly: true, Label: label, Relation: &orm.RelationDescriptor{Kind: r.Kind, Target: g.modelID(r.Target), ForeignKey: r.FK, ValueType: vt, Multiple: r.Many, Owning: r.Owner, Required: !nullable && !r.Many}})
	}
	for _, v := range g.Descriptors {
		if v.Owner == d.ID {
			switch v.Key {
			case "models." + d.ID + ".title":
				d.TitleKey = v.Key
				d.Title = v.Source.Other
			case "models." + d.ID + ".description":
				d.DescriptionKey = v.Key
				d.Description = v.Source.Other
			}
		}
	}
	b, _ := json.Marshal(d)
	return strconv.Quote(string(b))
}

func fLabelKey(m model, f field, g graph) string { return g.LabelKeys[m.Name+"."+f.Name] }

func (g graph) modelID(name string) string {
	if id := g.ModelIDs[name]; id != "" {
		return id
	}
	return snake(name)
}
