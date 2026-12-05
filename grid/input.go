package grid

import (
	"bytes"
	"encoding/json"
)

// DecodeInput decodes a typed write DTO whose JSON encoding preserves presence.
// Use pointers with omitempty for optional scalars and RawMessage or a nullable
// wrapper for explicit clears. Reject keys that would vanish on re-encoding
// (including scalar nulls) before PrepareWrite authorizes the submitted fields.
// Call from UnmarshalJSON through a local alias type without the method.
func DecodeInput[T any](data []byte, target *T) error {
	if target == nil {
		return ErrInput
	}
	var value T
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	body, err := json.Marshal(value)
	if err != nil {
		return ErrInput
	}
	var encoded map[string]json.RawMessage
	if json.Unmarshal(body, &encoded) != nil || encoded == nil || !json.Valid(data) {
		return ErrInput
	}
	// Match each top-level property exactly once. Decoding into a map here
	// would discard duplicate keys and their original presence.
	d := json.NewDecoder(bytes.NewReader(data))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return ErrInput
	}
	for d.More() {
		tok, err := d.Token()
		key, ok := tok.(string)
		if err != nil || !ok || encoded[key] == nil {
			return ErrInput
		}
		var raw json.RawMessage
		if d.Decode(&raw) != nil || bytes.Equal(raw, []byte("null")) != bytes.Equal(encoded[key], []byte("null")) {
			return ErrInput
		}
		delete(encoded, key)
	}
	if len(encoded) != 0 {
		return ErrInput
	}
	*target = value
	return nil
}
