package koanf_test

import (
	"fmt"
	"time"

	"github.com/gomnium/gomnium/config"
	"github.com/gomnium/gomnium/config/koanf"
)

func ExampleNew() {
	p, err := koanf.New(koanf.Options{Defaults: map[string]any{"name": "direct"}})
	if err != nil {
		panic(err)
	}
	var cfg struct {
		Name string `koanf:"name"`
	}
	if err := p.Load(&cfg); err != nil {
		panic(err)
	}
	fmt.Println(cfg.Name)
	// Output: direct
}

func ExampleFile() {
	type app struct {
		Name    string   `koanf:"name"`
		Tags    []string `koanf:"tags"`
		Service struct {
			Port    int           `koanf:"port"`
			Enabled bool          `koanf:"enabled"`
			Timeout time.Duration `koanf:"timeout"`
		} `koanf:"service"`
	}
	for _, path := range []string{"examples/app.json", "examples/app.toml", "examples/app.yaml"} {
		p, err := config.New(koanf.Name, koanf.Options{
			Files:     []koanf.File{{Path: path}},
			Env:       map[string]string{"GOMNIUM_SERVICE__PORT": "service.port"},
			LookupEnv: func(name string) (string, bool) { return "9000", name == "GOMNIUM_SERVICE__PORT" },
		})
		if err != nil {
			panic(err)
		}
		cfg, err := config.Load[app](p, nil)
		if err != nil {
			panic(err)
		}
		fmt.Println(cfg.Name, cfg.Service.Port, cfg.Service.Enabled, cfg.Service.Timeout, cfg.Tags)
	}
	// Output:
	// demo 9000 false 3s [local]
	// demo 9000 false 3s [local]
	// demo 9000 false 3s [local]
}
