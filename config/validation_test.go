package config_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/gomnium/gomnium/config"
)

func TestValidationCodesAndRedaction(t *testing.T) {
	type settings struct {
		Server  struct{ Port int }
		Labels  map[string]string
		private int
	}
	const secret = "VALIDATION_TEST_SECRET_NOT_REAL_c18f"
	p := loader(func(dst any) error {
		dst.(*settings).Server.Port = 42
		return nil
	})
	for _, code := range []string{"required", "invalid_format", "out_of_range", "invalid_value", secret, ""} {
		for _, field := range []struct{ input, want string }{{"Server.Port", "Server.Port"}, {"Server." + secret, "Server"}, {"Labels." + secret, "Labels"}, {secret, ""}, {"private", ""}} {
			t.Run(code+field.input, func(t *testing.T) {
				got, err := config.Load[settings](p, func(settings) error { return fmt.Errorf("%s: %w", secret, config.InvalidCode(field.input, code)) })
				var detail *config.Error
				if !reflect.DeepEqual(got, settings{}) || !errors.Is(err, config.ErrValidation) || !errors.As(err, &detail) {
					t.Fatalf("%+v %v", got, err)
				}
				wantCode := code
				if code == secret {
					wantCode = ""
				}
				if detail.Field != field.want || detail.Code != wantCode {
					t.Fatalf("wrong diagnostics: %+v", detail)
				}
				for _, text := range []string{err.Error(), fmt.Sprintf("%+v %#v", err, err), fmt.Sprint(errors.Unwrap(err))} {
					if strings.Contains(text, secret) {
						t.Fatal("validation leaked a secret")
					}
				}
			})
		}
	}
	// Even manually constructed errors cannot smuggle arbitrary codes or kinds
	// through typed Load. Only ErrValidation and safe fields/reasons survive.
	_, err := config.Load[settings](p, func(settings) error {
		return &config.Error{Kind: errors.Join(config.ErrValidation, errors.New(secret)), Field: "Server.Port", Source: secret, Code: secret}
	})
	var detail *config.Error
	if !errors.As(err, &detail) || detail.Code != "" || detail.Kind != config.ErrValidation || detail.Source != "validation" || strings.Contains(fmt.Sprintf("%#v %v", err, err), secret) {
		t.Fatalf("%+v", err)
	}
	_, err = config.Load[settings](p, func(settings) error { return config.Invalid("Server.Port") })
	if !errors.As(err, &detail) || detail.Code != "" {
		t.Fatal("Invalid compatibility changed")
	}
}
