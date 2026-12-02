package config_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gomnium/gomnium/config"
)

type selfConfig struct {
	Server struct{ Port int }
	Labels map[string]string
	result error
	calls  *atomic.Int32
}

func (c selfConfig) Validate() error {
	if c.calls != nil {
		c.calls.Add(1)
	}
	if c.result != nil {
		return c.result
	}
	if c.Server.Port <= 0 {
		return config.InvalidCode("Server.Port", "out_of_range")
	}
	return nil
}

type pointerConfig struct{ Port int }

func (c *pointerConfig) Validate() error {
	if c.Port <= 0 {
		return config.InvalidCode("Port", "out_of_range")
	}
	return nil
}

type invalidValidator int

func (invalidValidator) Validate() error { panic("must reject non-struct before validation") }

func TestValidateExistingConfigurations(t *testing.T) {
	var cfg selfConfig
	cfg.Server.Port = 8080
	for _, value := range []config.Validator{cfg, &cfg, &pointerConfig{Port: 8080}} {
		if err := config.Validate(value); err != nil {
			t.Fatal(err)
		}
	}
	cfg.Server.Port = 0
	for _, value := range []config.Validator{cfg, &cfg, &pointerConfig{}} {
		err := config.Validate(value)
		var detail *config.Error
		if !errors.Is(err, config.ErrValidation) || !errors.As(err, &detail) || detail.Code != "out_of_range" {
			t.Fatalf("expected safe validation failure: %v", err)
		}
	}
	if cfg.Server.Port != 0 {
		t.Fatal("Validate changed existing configuration")
	}
}

func TestValidateRejectsInvalidRootsBeforeInvocation(t *testing.T) {
	var typedNil *pointerConfig
	number := invalidValidator(1)
	for _, value := range []config.Validator{nil, typedNil, number, &number} {
		if err := config.Validate(value); !errors.Is(err, config.ErrInvalidType) {
			t.Fatalf("invalid root %T: %v", value, err)
		}
	}
}

func TestStandaloneValidationMatchesLoadRedaction(t *testing.T) {
	const secret = "VALIDATOR_TEST_SECRET_NOT_REAL_9d31"
	for _, tc := range []struct {
		err         error
		field, code string
	}{
		{errors.New(secret), "", ""},
		{fmt.Errorf("%s: %w", secret, config.InvalidCode("Server.Port", "out_of_range")), "Server.Port", "out_of_range"},
		{config.Invalid("Server." + secret), "Server", ""},
		{config.InvalidCode("Labels."+secret, secret), "Labels", ""},
		{&config.Error{Kind: errors.Join(config.ErrValidation, errors.New(secret)), Field: secret, Source: secret, Code: secret}, "", ""},
		{&config.Error{Kind: config.ErrDecode, Field: "Server.Port", Code: "out_of_range"}, "", ""},
		{(*config.Error)(nil), "", ""},
	} {
		cfg := selfConfig{result: tc.err}
		err := config.Validate(cfg)
		var detail *config.Error
		if !errors.Is(err, config.ErrValidation) || !errors.As(err, &detail) || detail.Field != tc.field || detail.Code != tc.code {
			t.Fatalf("wrong standalone diagnostics: %v", err)
		}
		for _, text := range []string{err.Error(), fmt.Sprintf("%#v %+v", err, err), fmt.Sprint(errors.Unwrap(err))} {
			if strings.Contains(text, secret) {
				t.Fatal("standalone validation exposed a secret")
			}
		}
		p := loader(func(dst any) error { *dst.(*selfConfig) = cfg; return nil })
		got, loadErr := config.Load[selfConfig](p, selfConfig.Validate)
		if !reflect.DeepEqual(got, selfConfig{}) || loadErr == nil || loadErr.Error() != err.Error() {
			t.Fatalf("Load and Validate differ: %v / %v", loadErr, err)
		}
	}
}

func TestLoadDoesNotInvokeValidatorImplicitly(t *testing.T) {
	var calls atomic.Int32
	p := loader(func(dst any) error {
		*dst.(*selfConfig) = selfConfig{calls: &calls}
		return nil
	})
	if _, err := config.Load[selfConfig](p, nil); err != nil || calls.Load() != 0 {
		t.Fatalf("implicit validation changed existing behavior: %v", err)
	}
	callback := false
	if _, err := config.Load[selfConfig](p, func(selfConfig) error { callback = true; return nil }); err != nil || !callback || calls.Load() != 0 {
		t.Fatalf("existing callback changed: %v", err)
	}
	got, err := config.Load[selfConfig](p, selfConfig.Validate)
	if !errors.Is(err, config.ErrValidation) || !reflect.DeepEqual(got, selfConfig{}) || calls.Load() != 1 {
		t.Fatalf("explicit self-validation did not fail atomically: %v", err)
	}
	// Pointer-receiver validators opt in through an ordinary callback too.
	p = loader(func(dst any) error { *dst.(*pointerConfig) = pointerConfig{Port: 8080}; return nil })
	if _, err := config.Load[pointerConfig](p, func(c pointerConfig) error { return (&c).Validate() }); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentStandaloneValidation(t *testing.T) {
	var calls atomic.Int32
	cfg := selfConfig{calls: &calls}
	cfg.Server.Port = 8080
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 20 {
				if err := config.Validate(&cfg); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if calls.Load() != 160 {
		t.Fatal("validation calls lost")
	}
}
