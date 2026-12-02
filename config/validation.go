package config

import (
	"errors"
	"reflect"
)

// Validator is an optional application-owned validation capability. Neither
// Provider.Load nor Load invokes it automatically. Pass a method expression to
// Load's callback or call Validate explicitly on an existing configuration.
// Implementations should inspect values without mutating or publishing them.
type Validator interface {
	Validate() error
}

// Validate explicitly runs a configuration's Validate method with the same
// secret-safe error handling as Load. The value must be a struct or a non-nil
// pointer to a struct implementing Validator; invalid roots return ErrInvalidType
// before invoking the method. Use &cfg for pointer-receiver methods.
//
// Failure matches ErrValidation. Only known exported Go field paths and allowed
// InvalidCode reasons survive; arbitrary messages and causes are discarded.
// Validate reads no sources and does not copy or publish the value. The caller
// owns synchronization; mutations/side effects in a method cannot be rolled back.
func Validate(value Validator) error {
	v := reflect.ValueOf(value)
	if !v.IsValid() {
		return failure(ErrInvalidType, "type", "")
	}
	t := v.Type()
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return failure(ErrInvalidType, "type", "")
		}
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return failure(ErrInvalidType, "type", "")
	}
	return validationError(t, value.Validate())
}

func validationError(t reflect.Type, err error) error {
	if err == nil {
		return nil
	}
	field, code := "", ""
	var invalid *Error
	if errors.As(err, &invalid) && invalid != nil && errors.Is(err, ErrValidation) {
		field = validationField(t, invalid.Field)
		code = validationCode(invalid.Code)
	}
	failed := failure(ErrValidation, "validation", field)
	failed.Code = code
	return failed
}
