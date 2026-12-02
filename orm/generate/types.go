package generate

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/gomnium/gomnium/orm"
)

func logicalField(f *field, m FieldMetadata) error {
	if m.Type != "" {
		f.Logical = string(m.Type)
	}
	if f.Logical == "" {
		if m.Precision != 0 || m.Scale != 0 || len(m.Values) > 0 || len(m.ValueLabelKeys) > 0 || m.MinSelections != nil || m.MaxSelections != nil {
			return fmt.Errorf("orm: constraints require a logical type")
		}
		return nil
	}
	allowed := map[string]string{"string": "string", "text": "string", "password": "string", "enum": "string", "date": "orm.Date", "time": "orm.Time", "datetime": "time.Time", "decimal": "orm.Decimal", "set": "orm.Set", "json": "orm.JSON", "integer": "int,int8,int16,int32,int64,uint,uint8,uint16,uint32,uint64", "float": "float32,float64", "boolean": "bool", "uuid": "uuid.UUID"}
	types, ok := allowed[f.Logical]
	if !ok || !slices.Contains(strings.Split(types, ","), f.Base) || f.Name == "ID" && f.Logical != "integer" && f.Logical != "uuid" {
		return fmt.Errorf("orm: incompatible logical type for %s", f.Name)
	}
	f.Precision, f.Scale = m.Precision, m.Scale
	f.Values = slices.Clone(m.Values)
	f.MinSelections, f.MaxSelections = m.MinSelections, m.MaxSelections
	f.ValueLabelKeys = map[string]string{}
	for k, v := range m.ValueLabelKeys {
		f.ValueLabelKeys[k] = v
	}
	if f.Logical != "decimal" && (m.Precision != 0 || m.Scale != 0) || f.Logical != "set" && (m.MinSelections != nil || m.MaxSelections != nil) || f.Logical != "set" && f.Logical != "enum" && (len(m.Values) > 0 || len(m.ValueLabelKeys) > 0) {
		return fmt.Errorf("orm: inapplicable logical constraints")
	}
	switch f.Logical {
	case "text":
		f.PostgresType = "text"
	case "date":
		f.PostgresType = "date"
	case "time":
		f.PostgresType = "time without time zone"
	case "datetime":
		f.PostgresType = "timestamptz"
	case "decimal":
		if m.Precision < 1 || m.Precision > 1000 || m.Scale < 0 || m.Scale > m.Precision {
			return fmt.Errorf("orm: decimal requires precision 1..1000 and scale 0..precision")
		}
		for _, v := range []string{f.Tags["min"], f.Tags["max"]} {
			if v != "" {
				if e := orm.ValidateDecimal(v, m.Precision, m.Scale); e != nil {
					return e
				}
			}
		}
		if f.Tags["min"] != "" && f.Tags["max"] != "" {
			if e := orm.ValidateDecimalRange(f.Tags["min"], m.Precision, m.Scale, "", f.Tags["max"]); e != nil {
				return e
			}
		}
		f.PostgresType = fmt.Sprintf("numeric(%d,%d)", m.Precision, m.Scale)
	case "set", "json":
		f.PostgresType = "jsonb"
	case "password":
		if f.Readonly || f.Immutable || has(f.Tags, "default") || has(f.Tags, "required") || has(f.Tags, "unique") || has(f.Tags, "minlen") || has(f.Tags, "maxlen") {
			return fmt.Errorf("orm: unsupported credential field rules")
		}
		f.Private, f.Writeonly = true, true
		if f.Exposure == orm.Protected {
			return fmt.Errorf("orm: password cannot be protected")
		}
		f.Tags["sensitive"] = ""
		f.PostgresType = "text"
	}
	if f.Logical == "set" || f.Logical == "enum" {
		if len(f.Values) == 0 || len(f.Values) > 256 {
			return fmt.Errorf("orm: choice vocabulary requires 1..256 values")
		}
		seen := map[string]bool{}
		for _, v := range f.Values {
			if v == "" || len(v) > 128 || strings.ContainsRune(v, 0) || seen[v] {
				return fmt.Errorf("orm: invalid choice vocabulary")
			}
			seen[v] = true
		}
		for v, k := range m.ValueLabelKeys {
			if !seen[v] || !validKey(k) {
				return fmt.Errorf("orm: invalid choice label key")
			}
		}
		if f.MinSelections != nil && (*f.MinSelections < 0 || *f.MinSelections > len(f.Values)) || f.MaxSelections != nil && (*f.MaxSelections < 0 || *f.MaxSelections > len(f.Values)) || f.MinSelections != nil && f.MaxSelections != nil && *f.MinSelections > *f.MaxSelections {
			return fmt.Errorf("orm: invalid selection bounds")
		}
	}
	if v, ok := f.Tags["default"]; ok {
		if e := logicalDefault(*f, v); e != nil {
			return e
		}
	}
	return nil
}
func validKey(k string) bool {
	if len(k) == 0 || len(k) > 240 {
		return false
	}
	for _, part := range strings.Split(k, ".") {
		if part == "" || part[0] < 'a' || part[0] > 'z' {
			return false
		}
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
				return false
			}
		}
	}
	return true
}

func logicalDefault(f field, v string) error {
	switch f.Logical {
	case "date":
		_, e := orm.ParseDate(v)
		return e
	case "time":
		_, e := orm.ParseTime(v)
		return e
	case "decimal":
		return orm.ValidateDecimalRange(v, f.Precision, f.Scale, f.Tags["min"], f.Tags["max"])
	case "set":
		return orm.ValidateSet(v, f.Values, selectionMin(f), selectionMax(f))
	case "json":
		_, e := orm.ParseJSON(v)
		return e
	case "enum":
		return orm.ValidateEnum(v, f.Values)
	}
	return nil
}
func selectionMin(f field) int {
	if f.MinSelections != nil {
		return *f.MinSelections
	}
	return 0
}
func selectionMax(f field) int {
	if f.MaxSelections != nil {
		return *f.MaxSelections
	}
	return len(f.Values)
}
func quotedValues(v []string) string {
	q := make([]string, len(v))
	for i, s := range v {
		q[i] = strconv.Quote(s)
	}
	return "[]string{" + strings.Join(q, ",") + "}"
}
func logicalValidator(f field) string {
	switch f.Logical {
	case "date":
		return `func(v string)error{_,e:=orm.ParseDate(v);return e}`
	case "time":
		return `func(v string)error{_,e:=orm.ParseTime(v);return e}`
	case "decimal":
		return fmt.Sprintf(`func(v string)error{return orm.ValidateDecimalRange(v,%d,%d,%q,%q)}`, f.Precision, f.Scale, f.Tags["min"], f.Tags["max"])
	case "enum":
		return `func(v string)error{return orm.ValidateEnum(v,` + quotedValues(f.Values) + `)}`
	case "set":
		return fmt.Sprintf(`func(v string)error{return orm.ValidateSet(v,%s,%d,%d)}`, quotedValues(f.Values), selectionMin(f), selectionMax(f))
	case "json":
		return `func(v string)error{return orm.JSON(v).Validate()}`
	case "password":
		return `func(string)error{return orm.ErrCredentialWrite}`
	}
	return ""
}
