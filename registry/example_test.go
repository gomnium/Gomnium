package registry_test

import (
	"errors"
	"fmt"
	"strings"

	"github.com/gomnium/gomnium/registry"
)

type Greeter interface {
	Greet() string
}

type GreetingOptions struct {
	Name string
}

type greeting struct{ name string }

func (g *greeting) Greet() string { return "Hello, " + g.name }

func newGreeting(o GreetingOptions) (Greeter, error) {
	if strings.TrimSpace(o.Name) == "" {
		return nil, fmt.Errorf("name is required")
	}
	return &greeting{name: o.Name}, nil
}

func decodeGreeting(data map[string]any) (GreetingOptions, error) {
	for key := range data {
		if key != "name" {
			return GreetingOptions{}, fmt.Errorf("unknown option %q", key)
		}
	}
	name, ok := data["name"].(string)
	if !ok {
		return GreetingOptions{}, fmt.Errorf("name must be a string")
	}
	return GreetingOptions{Name: name}, nil
}

func ExampleRegister() {
	providers := registry.New[Greeter]()
	if err := registry.Register(providers, "Greeting", newGreeting, decodeGreeting); err != nil {
		panic(err)
	}

	typed, err := providers.Create("GREETING", GreetingOptions{Name: "Ada"})
	if err != nil {
		panic(err)
	}
	dynamic, err := providers.Create("greeting", map[string]any{"name": "Go"})
	if err != nil {
		panic(err)
	}
	fmt.Println(typed.Greet())
	fmt.Println(dynamic.Greet())
	// Output:
	// Hello, Ada
	// Hello, Go
}

func ExampleMustRegister() {
	var providers registry.Registry[Greeter]
	registry.MustRegister(&providers, "Greeting", newGreeting, nil)
	fmt.Println(providers.Has("GrEeTiNg"))
	fmt.Println(providers.Names())
	// Output:
	// true
	// [greeting]
}

func ExampleRegistry_Create() {
	providers := registry.New[Greeter]()
	registry.MustRegister(providers, "greeting", newGreeting, nil)
	_, err := providers.Create("unknown", GreetingOptions{})
	fmt.Println(errors.Is(err, registry.ErrNotFound))

	_, err = providers.Create("greeting", 123)
	fmt.Println(errors.Is(err, registry.ErrInvalidOptions))
	// Output:
	// true
	// true
}
