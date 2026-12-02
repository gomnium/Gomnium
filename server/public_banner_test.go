package server

import (
	"bytes"
	"errors"
	"math"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type forbiddenMarshaler struct{ calls *int }

func (f forbiddenMarshaler) MarshalJSON() ([]byte, error) { *f.calls++; return []byte(`"secret"`), nil }

type errorWriter struct{}

func (errorWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestPublicConfigurationBoundsDeterminismAndConcurrency(t *testing.T) {
	s := newApp(t, Options{})
	values := map[string]any{"z": []any{true, false, nil, int(1), int8(2), int16(3), int32(4), int64(5), uint(6), uint8(7), uint16(8), uint32(9), uint64(10), float32(1.25), float64(2.5)}, "a": map[string]any{"languages": []string{"en", "de"}}, "features": map[string]bool{"enabled": true}}
	must(t, s.SetPublicConfig(values))
	before := string(s.public)
	must(t, s.SetPublicConfig(values))
	if before != string(s.public) || !strings.HasPrefix(before, `{"format":"gomnium.public.v1","values":{"a":`) {
		t.Fatal(before)
	}
	values["a"].(map[string]any)["languages"].([]string)[0] = "changed"
	if strings.Contains(string(s.public), "changed") {
		t.Fatal("public data retained")
	}
	var calls int
	cycle := map[string]any{}
	cycle["self"] = cycle
	for _, bad := range []map[string]any{
		{"password": "secret"}, {"nested": map[string]any{"apiToken": "secret"}}, {"bad key": true}, {"bad\n": true}, {"value": forbiddenMarshaler{&calls}}, {"value": make(chan int)}, {"value": math.NaN()}, {"value": float32(math.Inf(1))},
		{"value": strings.Repeat("a", 65537)}, {"value": strings.Repeat("a", 65500)}, {"array": make([]any, 2049)}, cycle,
	} {
		if err := s.SetPublicConfig(bad); err == nil {
			t.Fatal("unsafe public configuration accepted")
		}
		if string(s.public) != before {
			t.Fatal("failure replaced public snapshot")
		}
	}
	if calls != 0 {
		t.Fatal("arbitrary marshaler executed")
	}
	tooMany := map[string]any{}
	for i := range 2049 {
		tooMany[strconv.Itoa(i)] = true
	}
	if err := s.SetPublicConfig(tooMany); err == nil {
		t.Fatal("too many values")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 50 {
				must(t, s.SetPublicConfig(map[string]any{"safe": true}))
				r := httptest.NewRequest("GET", "/", nil)
				w := httptest.NewRecorder()
				s.publicConfig(w, r)
				if w.Code != 200 || strings.Contains(w.Body.String(), "password") {
					t.Error(w.Body.String())
				}
			}
		})
	}
	wg.Wait()
	must(t, s.SetPublicConfig(nil))
	if string(s.public) != `{"format":"gomnium.public.v1","values":{}}` {
		t.Fatal(string(s.public))
	}
	w := httptest.NewRecorder()
	s.publicConfig(w, httptest.NewRequest("HEAD", "/", nil))
	if w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w)
	}
}

func TestAutomaticBannerAndSafeHTTPDiagnostics(t *testing.T) {
	c := testConfig()
	c.Server.Banner.Enabled = true
	var output bytes.Buffer
	s := newApp(t, Options{Config: c, Output: &output})
	must(t, s.Init(t.Context()))
	if output.Len() != 0 {
		t.Fatal("Init banner")
	}
	must(t, s.Start(t.Context()))
	if !strings.Contains(output.String(), "Application ready") {
		t.Fatal(output.String())
	}
	w := safeHTTPLog{s.Logger()}
	n, err := w.Write([]byte("private token"))
	must(t, err)
	if n != len("private token") {
		t.Fatal(n)
	}
	c = testConfig()
	c.Server.Banner.Enabled = true
	s = newApp(t, Options{Config: c, Output: errorWriter{}})
	must(t, s.Init(t.Context()))
	must(t, s.Start(t.Context()))
}
