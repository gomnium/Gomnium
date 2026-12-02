// Package provider is an independent registration fixture. It uses the standard
// JSON decoder, with no dependency on Gomnium's Koanf provider or its internals.
package provider

import (
	"bytes"
	"encoding/json"
	"reflect"

	"github.com/gomnium/gomnium/config"
)

type Options struct{ Name string }
type provider struct{ data []byte }

func init() { config.MustRegister("fixture-json", New, decode) }

func New(o Options) (config.Provider, error) {
	if o.Name == "" {
		return nil, config.ErrInvalidOptions
	}
	data, err := json.Marshal(map[string]any{"Name": o.Name, "Count": 42, "Labels": map[string]string{"source": "fixture"}, "Tags": []string{"one"}})
	if err != nil {
		return nil, err
	}
	return &provider{data: data}, nil
}

func decode(data map[string]any) (Options, error) {
	name, ok := data["name"].(string)
	if !ok || len(data) != 1 {
		return Options{}, config.ErrInvalidOptions
	}
	return Options{Name: name}, nil
}

func (p *provider) Load(dst any) error {
	v := reflect.ValueOf(dst)
	if !v.IsValid() || v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return config.ErrInvalidType
	}
	candidate := reflect.New(v.Elem().Type())
	d := json.NewDecoder(bytes.NewReader(p.data))
	d.DisallowUnknownFields()
	if err := d.Decode(candidate.Interface()); err != nil {
		return config.ErrDecode
	}
	v.Elem().Set(candidate.Elem())
	return nil
}
