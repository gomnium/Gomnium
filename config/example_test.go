package config_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/gomnium/gomnium/config"
	"github.com/gomnium/gomnium/config/koanf"
)

type appConfig struct {
	Name    string   `koanf:"name"`
	Tags    []string `koanf:"tags"`
	Service struct {
		Port    int           `koanf:"port"`
		Enabled bool          `koanf:"enabled"`
		Timeout time.Duration `koanf:"timeout"`
	} `koanf:"service"`
}

func (c appConfig) Validate() error {
	if c.Service.Port <= 0 || c.Service.Port > 65535 {
		return config.InvalidCode("Service.Port", "out_of_range")
	}
	return nil
}

func ExampleValidate() {
	var cfg appConfig
	err := config.Validate(cfg)
	var detail *config.Error
	if errors.As(err, &detail) {
		fmt.Println(errors.Is(err, config.ErrValidation), detail.Field, detail.Code)
	}
	cfg.Service.Port = 8080
	fmt.Println(config.Validate(&cfg))
	// Output:
	// true Service.Port out_of_range
	// <nil>
}

func ExampleValidator() {
	p, err := koanf.New(koanf.Options{Defaults: map[string]any{"service": map[string]any{"port": 8080}}})
	if err != nil {
		panic(err)
	}
	// Opt in explicitly; a nil callback would not call appConfig.Validate.
	cfg, err := config.Load[appConfig](p, appConfig.Validate)
	if err != nil {
		panic(err)
	}
	fmt.Println(cfg.Service.Port)
	// Output: 8080
}

func ExampleNew() {
	p, err := config.New(koanf.Name, koanf.Options{Defaults: map[string]any{"name": "demo"}})
	if err != nil {
		panic(err)
	}
	var cfg appConfig
	if err := p.Load(&cfg); err != nil {
		panic(err)
	}
	fmt.Println(cfg.Name)
	// Output: demo
}

func ExampleLoad() {
	p, err := config.New(koanf.Name, koanf.Options{Defaults: map[string]any{"name": "demo", "service": map[string]any{"port": 8080, "timeout": time.Second}}})
	if err != nil {
		panic(err)
	}
	cfg, err := config.Load[appConfig](p, func(v appConfig) error {
		if v.Service.Port < 1 || v.Service.Port > 65535 {
			return config.InvalidCode("Service.Port", "out_of_range")
		}
		return nil
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(cfg.Name, cfg.Service.Port, cfg.Service.Timeout)
	// Output: demo 8080 1s
}

// This independent example implementation uses encoding/json rather than Koanf.
type exampleProvider struct{ data []byte }
type exampleOptions struct{ Message string }

func (p *exampleProvider) Load(dst any) error {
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
func ExampleRegister() {
	// A real provider package puts this factory and registration in its own files.
	factory := func(o exampleOptions) (config.Provider, error) {
		data, err := json.Marshal(map[string]string{"Message": o.Message})
		if err != nil {
			return nil, config.ErrInvalidOptions
		}
		return &exampleProvider{data: data}, nil
	}
	name := fmt.Sprintf("example-config-%d", id.Add(1))
	if err := config.Register(name, factory, nil); err != nil {
		panic(err)
	}
	p, err := config.New(name, exampleOptions{Message: "custom provider"})
	if err != nil {
		panic(err)
	}
	cfg, err := config.Load[struct{ Message string }](p, nil)
	if err != nil {
		panic(err)
	}
	fmt.Println(cfg.Message)
	// Output: custom provider
}
