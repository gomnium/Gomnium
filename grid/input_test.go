package grid

import (
	"encoding/json"
	"testing"
)

func TestDecodeInputPreservesSubmittedKeys(t *testing.T) {
	type input struct {
		Number *int            `json:"number,omitempty"`
		Items  *[]int          `json:"items,omitempty"`
		Clear  json.RawMessage `json:"clear,omitempty"`
	}
	var got input
	if err := DecodeInput([]byte(`{"number":0,"items":[],"clear":null}`), &got); err != nil || got.Number == nil || *got.Number != 0 || got.Items == nil || string(got.Clear) != "null" {
		t.Fatal(got, err)
	}
	for _, s := range []string{`null`, `{"items":null}`, `{"number":null}`, `{"Number":1}`, `{"number":1,"number":2}`, `{"other":1}`, `{} {}`} {
		if err := DecodeInput([]byte(s), &got); err == nil || got.Number == nil || *got.Number != 0 {
			t.Fatal(s, got, err)
		}
	}
	if err := DecodeInput([]byte("{}"), &got); err != nil || got.Number != nil || got.Items != nil || got.Clear != nil {
		t.Fatal(got, err)
	}
}
