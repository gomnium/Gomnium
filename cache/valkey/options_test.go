package valkey

import (
	"crypto/tls"
	"errors"
	"testing"
	"time"

	"github.com/gomnium/gomnium/cache"
	"github.com/gomnium/gomnium/registry"
)

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func cacheKey(ns, name string) cache.Key { return cache.Key{Namespace: ns, Name: name} }

func TestOptions(t *testing.T) {
	base := Options{Address: "127.0.0.1:6379", KeyPrefix: "app"}
	o, err := normalize(base)
	requireOK(t, err)
	if o.DialTimeout != 5*time.Second || o.OperationTimeout != 5*time.Second || o.ScanCount != 128 {
		t.Fatalf("%+v", o)
	}
	config := &tls.Config{}
	base.TLSConfig = config
	o, err = normalize(base)
	requireOK(t, err)
	if o.TLSConfig == config || o.TLSConfig.MinVersion != tls.VersionTLS12 || config.MinVersion != 0 {
		t.Fatal("TLS configuration mutated")
	}
	base.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS13}
	o, err = normalize(base)
	requireOK(t, err)
	if o.TLSConfig.MinVersion != tls.VersionTLS13 {
		t.Fatal("TLS version changed")
	}
	for _, modify := range []func(*Options){
		func(o *Options) { o.Address = "" }, func(o *Options) { o.Address = "redis://localhost:6379" }, func(o *Options) { o.Address = ":6379" }, func(o *Options) { o.Address = "localhost:0" }, func(o *Options) { o.Address = "localhost:65536" }, func(o *Options) { o.Address = "localhost:no" },
		func(o *Options) { o.KeyPrefix = "" }, func(o *Options) { o.DialTimeout = -1 }, func(o *Options) { o.OperationTimeout = -1 }, func(o *Options) { o.Database = -1 }, func(o *Options) { o.ScanCount = -1 }, func(o *Options) { o.Codec = (*ScalarCodec)(nil) },
	} {
		candidate := base
		modify(&candidate)
		if _, err := normalize(candidate); !errors.Is(err, ErrInvalidOptions) {
			t.Fatal(err)
		}
		if p, err := New(candidate); p != nil || !errors.Is(err, ErrInvalidOptions) {
			t.Fatalf("%v %v", p, err)
		}
	}
	data := map[string]any{"address": "[::1]:6379", "key_prefix": "app", "username": "user", "password": "secret", "tls": true, "dial_timeout": "1s", "operation_timeout": time.Minute, "database": 2, "scan_count": int64(3)}
	decoded, err := decodeOptions(data)
	requireOK(t, err)
	if decoded.Address != "[::1]:6379" || decoded.Username != "user" || decoded.Password != "secret" || decoded.DialTimeout != time.Second || decoded.OperationTimeout != time.Minute || decoded.Database != 2 || decoded.ScanCount != 3 || decoded.TLSConfig == nil {
		t.Fatal("wrong dynamic options")
	}
	decoded, err = decodeOptions(map[string]any{"scan_count": 2, "tls": false})
	requireOK(t, err)
	if decoded.ScanCount != 2 || decoded.TLSConfig != nil {
		t.Fatal("wrong options")
	}
	for _, data := range []map[string]any{{"unknown": true}, {"password": 1}, {"dial_timeout": "bad"}, {"operation_timeout": 1}, {"database": float64(2)}, {"scan_count": "1"}, {"tls": "true"}} {
		if _, err := decodeOptions(data); !errors.Is(err, ErrInvalidOptions) {
			t.Fatal(err)
		}
		if p, err := cache.New(Name, data); p != nil || !errors.Is(err, registry.ErrInvalidOptions) || !errors.Is(err, ErrInvalidOptions) {
			t.Fatalf("%v %v", p, err)
		}
	}
}
