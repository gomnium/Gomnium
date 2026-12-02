package valkey

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
)

// Codec explicitly defines the remote value representation. Implementations must
// be safe for concurrent use if shared between providers. All clients sharing a
// key prefix must use compatible codecs. Codec errors retain their identity.
type Codec interface {
	Encode(any) ([]byte, error)
	Decode([]byte) (any, error)
}

// ScalarCodec preserves nil, string (arbitrary bytes), []byte (including nil),
// bool, built-in signed/unsigned integers, uintptr and finite float32/float64.
// Named types, structs, maps, pointers, functions and other values are rejected.
// Integers retain their exact Go type; int/uint/uintptr require compatible word
// sizes between readers and writers. No values are converted to float64.
type ScalarCodec struct{}

var scalarTypes = map[string]reflect.Type{
	"bool": reflect.TypeFor[bool](),
	"int":  reflect.TypeFor[int](), "int8": reflect.TypeFor[int8](), "int16": reflect.TypeFor[int16](), "int32": reflect.TypeFor[int32](), "int64": reflect.TypeFor[int64](),
	"uint": reflect.TypeFor[uint](), "uint8": reflect.TypeFor[uint8](), "uint16": reflect.TypeFor[uint16](), "uint32": reflect.TypeFor[uint32](), "uint64": reflect.TypeFor[uint64](), "uintptr": reflect.TypeFor[uintptr](),
	"float32": reflect.TypeFor[float32](), "float64": reflect.TypeFor[float64](),
}

// Encode encodes only the documented scalar types, without coercion.
func (ScalarCodec) Encode(value any) ([]byte, error) {
	switch v := value.(type) {
	case nil:
		return []byte("nil:"), nil
	case string:
		return append([]byte("string:"), []byte(v)...), nil
	case []byte:
		if v == nil {
			return []byte("nilbytes:"), nil
		}
		return append([]byte("bytes:"), v...), nil
	}
	typ := reflect.TypeOf(value)
	if scalarTypes[typ.Name()] != typ {
		return nil, fmt.Errorf("%w: unsupported type %T", ErrCodec, value)
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("%w: encode scalar: %w", ErrCodec, err)
	}
	return append([]byte(typ.Name()+":"), data...), nil
}

// Decode restores the original scalar type and rejects malformed data.
func (ScalarCodec) Decode(data []byte) (any, error) {
	kind, payload, ok := bytes.Cut(data, []byte(":"))
	if !ok {
		return nil, fmt.Errorf("%w: missing scalar type", ErrCodec)
	}
	switch string(kind) {
	case "nil", "nilbytes":
		if len(payload) != 0 {
			return nil, fmt.Errorf("%w: invalid nil payload", ErrCodec)
		}
		if string(kind) == "nilbytes" {
			return []byte(nil), nil
		}
		return nil, nil
	case "string":
		return string(payload), nil
	case "bytes":
		return append([]byte{}, payload...), nil
	}
	typ, ok := scalarTypes[string(kind)]
	if !ok || bytes.Equal(bytes.TrimSpace(payload), []byte("null")) {
		return nil, fmt.Errorf("%w: invalid scalar type or payload", ErrCodec)
	}
	target := reflect.New(typ)
	if err := json.Unmarshal(payload, target.Interface()); err != nil {
		return nil, fmt.Errorf("%w: decode scalar: %w", ErrCodec, err)
	}
	return target.Elem().Interface(), nil
}

// JSONCodec is an opt-in encoding/json codec for one concrete application type
// T. Set requires exactly T and Get returns T. JSON's field, tag, pointer, nil,
// custom marshaling and schema-evolution rules apply; this is not an arbitrary
// object round trip. Interface T is rejected. Use a distinct prefix per schema.
type JSONCodec[T any] struct{}

// Encode checks the exact Go type before applying encoding/json.
func (JSONCodec[T]) Encode(value any) ([]byte, error) {
	if reflect.TypeFor[T]().Kind() == reflect.Interface || reflect.TypeOf(value) != reflect.TypeFor[T]() {
		return nil, fmt.Errorf("%w: expected %v, received %T", ErrCodec, reflect.TypeFor[T](), value)
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("%w: JSON encode: %w", ErrCodec, err)
	}
	return data, nil
}

// Decode returns T, using encoding/json's decoding rules.
func (JSONCodec[T]) Decode(data []byte) (any, error) {
	if reflect.TypeFor[T]().Kind() == reflect.Interface {
		return nil, fmt.Errorf("%w: JSON type must be concrete", ErrCodec)
	}
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, fmt.Errorf("%w: JSON decode: %w", ErrCodec, err)
	}
	return value, nil
}
