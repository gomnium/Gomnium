// Package provider is a test fixture demonstrating provider self-registration.
package provider

import (
	"fmt"

	"github.com/gomnium/gomnium/registry/internal/testing/module"
)

// Options configures a greeting.
type Options struct {
	Message string
}

func init() {
	module.MustRegister("greeting", New, decode)
	if err := module.Register("number", func(n int) (module.Provider, error) {
		return &greeting{message: fmt.Sprint(n)}, nil
	}, nil); err != nil {
		panic(err)
	}
}

// New constructs an independent greeting provider.
func New(options Options) (module.Provider, error) {
	if options.Message == "" {
		return nil, fmt.Errorf("message is required")
	}
	return &greeting{message: options.Message}, nil
}

func decode(data map[string]any) (Options, error) {
	message, ok := data["message"].(string)
	if !ok || len(data) != 1 {
		return Options{}, fmt.Errorf("expected a message string and no other fields")
	}
	return Options{Message: message}, nil
}

type greeting struct{ message string }

func (p *greeting) Message() string { return p.message }
