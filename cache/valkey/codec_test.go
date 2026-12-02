package valkey

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestScalarCodec(t *testing.T) {
	c := ScalarCodec{}
	for _, value := range []any{nil, "", "snow雪:\x00\xff", []byte(nil), []byte{}, []byte{0, 255}, true, false, int(-1), int8(-128), int16(-32768), int32(math.MinInt32), int64(math.MinInt64), uint(1), uint8(255), uint16(65535), uint32(math.MaxUint32), uint64(math.MaxUint64), uintptr(4), float32(1.25), float64(math.MaxFloat64), math.Copysign(0, -1)} {
		data, err := c.Encode(value)
		requireOK(t, err)
		decoded, err := c.Decode(data)
		requireOK(t, err)
		if !reflect.DeepEqual(value, decoded) {
			t.Fatalf("round trip %T: %#v => %T %#v", value, value, decoded, decoded)
		}
		if value, ok := value.(float64); ok && value == 0 && math.Signbit(decoded.(float64)) != math.Signbit(value) {
			t.Fatal("lost negative zero")
		}
	}
	type named string
	for _, value := range []any{named("no"), struct{ N int }{1}, map[string]int{}, new(int), func() {}, make(chan int), complex(1, 2), math.NaN(), math.Inf(1)} {
		if data, err := c.Encode(value); data != nil || !errors.Is(err, ErrCodec) {
			t.Fatalf("accepted %T: %q %v", value, data, err)
		}
	}
	for _, data := range []string{"", "unknown:1", "nil:x", "nilbytes:x", "int:99999999999999999999999999999", "int:1.5", "int:null", "bool:null", "int:", "bool:1", "float64:NaN", "int:1 2"} {
		if value, err := c.Decode([]byte(data)); value != nil || !errors.Is(err, ErrCodec) {
			t.Fatalf("accepted %q: %#v %v", data, value, err)
		}
	}
}

func TestJSONCodec(t *testing.T) {
	type record struct {
		Name   string
		Count  int
		Labels []string
	}
	c := JSONCodec[record]{}
	want := record{Name: "value", Count: 42, Labels: []string{"a"}}
	data, err := c.Encode(want)
	requireOK(t, err)
	got, err := c.Decode(data)
	requireOK(t, err)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%#v", got)
	}
	for _, value := range []any{nil, "wrong", &want} {
		if _, err := c.Encode(value); !errors.Is(err, ErrCodec) {
			t.Fatal(err)
		}
	}
	if _, err := c.Decode([]byte("{")); !errors.Is(err, ErrCodec) {
		t.Fatal(err)
	}
	if _, err := c.Decode([]byte(`{"Count":"wrong"}`)); !errors.Is(err, ErrCodec) {
		t.Fatal(err)
	}
	if _, err := (JSONCodec[chan int]{}).Encode(make(chan int)); !errors.Is(err, ErrCodec) {
		t.Fatal(err)
	}
	if _, err := (JSONCodec[any]{}).Encode(42); !errors.Is(err, ErrCodec) {
		t.Fatal(err)
	}
	if _, err := (JSONCodec[any]{}).Decode([]byte("42")); !errors.Is(err, ErrCodec) {
		t.Fatal(err)
	}
	pointers := JSONCodec[*record]{}
	data, err = pointers.Encode((*record)(nil))
	requireOK(t, err)
	got, err = pointers.Decode(data)
	requireOK(t, err)
	if got != (*record)(nil) {
		t.Fatalf("%#v", got)
	}
}

func TestEnvelopeAndKeys(t *testing.T) {
	p := &provider{prefix: "gomnium:cache:v1:" + encode("app:*\x00") + ":"}
	for _, key := range []struct{ Namespace, Name string }{{"", "x"}, {"a_b", "c"}, {"a", "b_c"}, {"雪\x00:*?[]", "\xff\x00:"}} {
		k := cacheKey(key.Namespace, key.Name)
		got, ok := p.parseKey(p.key(k))
		if !ok || got != k {
			t.Fatalf("%+v %v", got, ok)
		}
	}
	for _, key := range []string{"other", p.prefix + "x", p.prefix + "!:", p.prefix + ":!", p.prefix + ":", p.prefix + ":YR", p.prefix + ":YQ:", p.prefix + "YR:YQ"} {
		if _, ok := p.parseKey(key); ok {
			t.Fatalf("accepted %q", key)
		}
	}
	for _, raw := range []string{"no", "{}", `{"Version":2}`, `{"Version":1,"TTL":-2}`, `{"Version":1,"CreatedAt":"2026-01-01T00:00:00Z","TTL":1}`} {
		if _, err := parseEnvelope(raw); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	sentinel := errors.New("credential-should-not-be-printed")
	err := backendError("test", sentinel)
	if !errors.Is(err, sentinel) || strings.Contains(err.Error(), sentinel.Error()) {
		t.Fatal(err)
	}
	// Preserve typed backend error identity too.
	cause := &json.SyntaxError{Offset: 2}
	var target *json.SyntaxError
	if !errors.As(backendError("test", cause), &target) || target != cause {
		t.Fatal("lost backend type")
	}
}
