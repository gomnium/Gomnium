//go:build integration

package valkey

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gomnium/gomnium/cache"
	"github.com/gomnium/gomnium/cache/cachetest"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	tc "github.com/testcontainers/testcontainers-go"
	tcvalkey "github.com/testcontainers/testcontainers-go/modules/valkey"
	client "github.com/valkey-io/valkey-go"
)

const testImage = "valkey/valkey:9.1.3-alpine"

var prefixID atomic.Uint64

func testPrefix() string { return fmt.Sprintf("gomnium-integration:%d", prefixID.Add(1)) }

func startValkey(t *testing.T, opts ...tc.ContainerCustomizer) (*tcvalkey.ValkeyContainer, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	opts = append(opts, tc.WithHostConfigModifier(func(hc *container.HostConfig) {
		hc.PortBindings = network.PortMap{network.MustParsePort("6379/tcp"): []network.PortBinding{{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "0"}}}
	}))
	ctr, err := tcvalkey.Run(ctx, testImage, opts...)
	tc.CleanupContainer(t, ctr)
	requireOK(t, err) // Runtime/image failures must fail, never silently skip.
	address, err := ctr.PortEndpoint(ctx, "6379/tcp", "")
	requireOK(t, err)
	return ctr, address
}

func newTestProvider(t *testing.T, o Options) *provider {
	t.Helper()
	p, err := New(o)
	requireOK(t, err)
	t.Cleanup(func() { requireOK(t, p.Close()) })
	return p.(*provider)
}

func rawClient(t *testing.T, address string) client.Client {
	t.Helper()
	c, err := client.NewClient(client.ClientOption{InitAddress: []string{address}, ForceSingleClient: true, DisableCache: true, DisableRetry: true})
	requireOK(t, err)
	t.Cleanup(c.Close)
	return c
}

func TestValkeyIntegration(t *testing.T) {
	_, address := startValkey(t)
	t.Run("Contract", func(t *testing.T) {
		cachetest.Run(t, func(t *testing.T) cache.Provider {
			return newTestProvider(t, Options{Address: address, KeyPrefix: testPrefix(), ScanCount: 1})
		})
	})
	t.Run("RegistrationDynamicAndIsolation", func(t *testing.T) {
		prefix := testPrefix() + ":*?[]\x00"
		options := Options{Address: address, KeyPrefix: prefix, ScanCount: 1}
		typed, err := cache.New(Name, options)
		requireOK(t, err)
		t.Cleanup(func() { requireOK(t, typed.Close()) })
		dynamic, err := cache.New(Name, map[string]any{"address": address, "key_prefix": prefix, "scan_count": 1, "dial_timeout": "1s", "operation_timeout": "5s", "database": 0, "tls": false})
		requireOK(t, err)
		t.Cleanup(func() { requireOK(t, dynamic.Close()) })
		independent := newTestProvider(t, Options{Address: address, KeyPrefix: prefix + ":other"})
		admin := rawClient(t, address)
		unrelated := prefix + ":ordinary-key"
		requireOK(t, admin.Do(t.Context(), admin.B().Set().Key(unrelated).Value("keep").Build()).Error())
		// A malformed key inside the reserved wire prefix is ignored too.
		malformed := "gomnium:cache:v1:" + encode(prefix) + ":!invalid"
		requireOK(t, admin.Do(t.Context(), admin.B().Set().Key(malformed).Value("keep").Build()).Error())
		for i := 0; i < 260; i++ {
			requireOK(t, typed.Namespace("items").Set(fmt.Sprint(i), i, cache.NoExpiration))
		}
		requireOK(t, independent.Set(cacheKey("items", "0"), "independent", cache.NoExpiration))
		items, err := dynamic.Namespace("items").All()
		requireOK(t, err)
		if len(items) != 260 {
			t.Fatalf("scan returned %d", len(items))
		}
		namespaces, err := typed.Namespaces()
		requireOK(t, err)
		if !reflect.DeepEqual(namespaces, []string{"items"}) {
			t.Fatal(namespaces)
		}
		stats, err := dynamic.Stats()
		requireOK(t, err)
		if stats.Entries != 260 || stats.Sets != 0 || stats.ExpirationsTracked {
			t.Fatalf("%+v", stats)
		}
		requireOK(t, typed.Close())
		item, err := dynamic.Namespace("items").Get("0")
		requireOK(t, err)
		if item.Value != 0 {
			t.Fatal("Close deleted remote storage")
		}
		count, err := dynamic.Namespace("items").DeleteAll()
		requireOK(t, err)
		if count != 260 {
			t.Fatalf("removed %d", count)
		}
		namespaces, err = dynamic.Namespaces()
		requireOK(t, err)
		if len(namespaces) != 0 {
			t.Fatal(namespaces)
		}
		for _, key := range []string{unrelated, malformed} {
			value, err := admin.Do(t.Context(), admin.B().Get().Key(key).Build()).ToString()
			requireOK(t, err)
			if value != "keep" {
				t.Fatal("unrelated key modified")
			}
		}
		item, err = independent.Get(cacheKey("items", "0"))
		requireOK(t, err)
		if item.Value != "independent" {
			t.Fatal("application prefixes collided")
		}
		// Database is a separate isolation boundary as well.
		otherDB := newTestProvider(t, Options{Address: address, KeyPrefix: prefix, Database: 1})
		_, err = otherDB.Get(cacheKey("items", "0"))
		if !errors.Is(err, cache.ErrNotFound) {
			t.Fatal(err)
		}
	})
	t.Run("NativeExpirationAndValues", func(t *testing.T) {
		p := newTestProvider(t, Options{Address: address, KeyPrefix: testPrefix()})
		admin := rawClient(t, address)
		key := cacheKey("ttl", "key")
		requireOK(t, p.Set(key, "temporary", 60*time.Millisecond))
		ttl, err := admin.Do(t.Context(), admin.B().Pttl().Key(p.key(key)).Build()).AsInt64()
		requireOK(t, err)
		if ttl <= 0 || ttl > 61 {
			t.Fatalf("native TTL %d", ttl)
		}
		time.Sleep(80 * time.Millisecond)
		ttl, err = admin.Do(t.Context(), admin.B().Pttl().Key(p.key(key)).Build()).AsInt64()
		requireOK(t, err)
		if ttl != -2 {
			t.Fatalf("Valkey did not expire key: %d", ttl)
		}
		for _, value := range []any{nil, "string\x00\xff", int64(-123), uint64(^uint64(0)), float32(1.5), []byte{}, []byte(nil)} {
			requireOK(t, p.Set(key, value, cache.NoExpiration))
			item, err := p.Get(key)
			requireOK(t, err)
			if !reflect.DeepEqual(item.Value, value) {
				t.Fatalf("%#v != %#v", item.Value, value)
			}
		}
		requireOK(t, p.Set(key, "preserve", cache.NoExpiration))
		for _, value := range []any{func() {}, make(chan int), struct{ N int }{1}} {
			if err := p.Set(key, value, cache.NoExpiration); !errors.Is(err, ErrCodec) {
				t.Fatal(err)
			}
		}
		item, err := p.Get(key)
		requireOK(t, err)
		if item.Value != "preserve" {
			t.Fatal("codec failure replaced value")
		}
		type record struct {
			Name  string
			Count int
		}
		structured := newTestProvider(t, Options{Address: address, KeyPrefix: testPrefix(), Codec: JSONCodec[record]{}})
		want := record{"hello", 42}
		requireOK(t, structured.Set(key, want, cache.NoExpiration))
		item, err = structured.Get(key)
		requireOK(t, err)
		if item.Value != want {
			t.Fatalf("%#v", item.Value)
		}
		items, err := structured.All("ttl")
		requireOK(t, err)
		if len(items) != 1 || items[0].Value != want {
			t.Fatal(items)
		}
	})
	t.Run("CodecAndCorruptionErrors", func(t *testing.T) {
		sentinel := errors.New("codec sentinel")
		codec := &failureCodec{err: sentinel}
		p := newTestProvider(t, Options{Address: address, KeyPrefix: testPrefix(), Codec: codec})
		key := cacheKey("errors", "key")
		requireOK(t, p.Set(key, "old", cache.NoExpiration))
		codec.failEncode = true
		if err := p.Set(key, "new", cache.NoExpiration); !errors.Is(err, sentinel) || !errors.Is(err, ErrCodec) {
			t.Fatal(err)
		}
		codec.failEncode = false
		codec.failDecode = true
		item, err := p.Get(key)
		if !errors.Is(err, sentinel) || item != (cache.Item{}) {
			t.Fatalf("%+v %v", item, err)
		}
		items, err := p.All("errors")
		if !errors.Is(err, sentinel) || items != nil {
			t.Fatalf("%v %v", items, err)
		}
		// Metadata enumeration/deletion does not require decoding application values.
		names, err := p.Namespaces()
		requireOK(t, err)
		if !reflect.DeepEqual(names, []string{"errors"}) {
			t.Fatal(names)
		}
		requireOK(t, p.Delete(key))
		admin := rawClient(t, address)
		requireOK(t, admin.Do(t.Context(), admin.B().Set().Key(p.key(key)).Value("invalid envelope").Build()).Error())
		item, err = p.Get(key)
		if !errors.Is(err, ErrCorrupt) || item != (cache.Item{}) {
			t.Fatalf("%+v %v", item, err)
		}
		items, err = p.All("errors")
		if !errors.Is(err, ErrCorrupt) || items != nil {
			t.Fatalf("%v %v", items, err)
		}
		names, err = p.Namespaces()
		if !errors.Is(err, ErrCorrupt) || names != nil {
			t.Fatalf("%v %v", names, err)
		}
		stats, err := p.Stats()
		if !errors.Is(err, ErrCorrupt) || stats != (cache.Statistics{}) {
			t.Fatalf("%+v %v", stats, err)
		}
		count, err := p.DeleteAll("errors")
		if !errors.Is(err, ErrCorrupt) || count != 0 {
			t.Fatalf("%d %v", count, err)
		}
		// GETDEL removes malformed owned data but cannot count it as a live item.
		_, err = p.Get(key)
		if !errors.Is(err, cache.ErrNotFound) {
			t.Fatal(err)
		}
	})
	t.Run("ConstructorFailureAndCredentials", func(t *testing.T) {
		admin := rawClient(t, address)
		// NewClient can authenticate, but the constructor's PING must still fail and
		// release its connections. This verifies failure after partial allocation.
		requireOK(t, admin.Do(t.Context(), admin.B().Arbitrary("ACL", "SETUSER", "no-ping", "on", "nopass", "~*", "+@all", "-ping").Build()).Error())
		p, err := New(Options{Address: address, KeyPrefix: testPrefix(), Username: "no-ping"})
		if p != nil || err == nil {
			t.Fatalf("%v %v", p, err)
		}
		deadline := time.Now().Add(time.Second)
		for {
			list, err := admin.Do(t.Context(), admin.B().Arbitrary("CLIENT", "LIST").Build()).ToString()
			requireOK(t, err)
			if !strings.Contains(list, "user=no-ping") {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("failed constructor leaked connection")
			}
			time.Sleep(5 * time.Millisecond)
		}
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		requireOK(t, err)
		unavailable := listener.Addr().String()
		requireOK(t, listener.Close())
		p, err = New(Options{Address: unavailable, KeyPrefix: testPrefix(), DialTimeout: 50 * time.Millisecond, OperationTimeout: 50 * time.Millisecond})
		if p != nil || err == nil || errors.Is(err, cache.ErrNotFound) {
			t.Fatalf("%v %v", p, err)
		}
	})
	t.Run("NetworkTimeoutsAndCleanup", func(t *testing.T) {
		p := newTestProvider(t, Options{Address: address, KeyPrefix: testPrefix(), OperationTimeout: 20 * time.Millisecond})
		admin := rawClient(t, address)
		requireOK(t, admin.Do(t.Context(), admin.B().Arbitrary("CLIENT", "PAUSE", "500", "ALL").Build()).Error())
		key := cacheKey("", "key")
		_, err := p.Get(key)
		if err == nil || errors.Is(err, cache.ErrNotFound) {
			t.Fatal(err)
		}
		if err := p.Set(key, "value", cache.NoExpiration); err == nil {
			t.Fatal("Set succeeded while paused")
		}
		if err := p.Delete(key); err == nil || errors.Is(err, cache.ErrNotFound) {
			t.Fatal(err)
		}
		items, err := p.All("")
		if err == nil || items != nil {
			t.Fatalf("%v %v", items, err)
		}
		names, err := p.Namespaces()
		if err == nil || names != nil {
			t.Fatalf("%v %v", names, err)
		}
		count, err := p.DeleteAll("")
		if err == nil || count != 0 {
			t.Fatalf("%d %v", count, err)
		}
		stats, err := p.Stats()
		if err == nil || stats != (cache.Statistics{}) {
			t.Fatalf("%+v %v", stats, err)
		}
		requireOK(t, p.Close()) // Works while the server is unresponsive.
	})
}

type failureCodec struct {
	err                    error
	failEncode, failDecode bool
}

func (c *failureCodec) Encode(v any) ([]byte, error) {
	if c.failEncode {
		return nil, c.err
	}
	return (ScalarCodec{}).Encode(v)
}
func (c *failureCodec) Decode(v []byte) (any, error) {
	if c.failDecode {
		return nil, c.err
	}
	return (ScalarCodec{}).Decode(v)
}

func TestValkeyTLSAndAuthentication(t *testing.T) {
	const password = "integration-password-do-not-log"
	ctr, address := startValkey(t, tcvalkey.WithTLS(), tc.WithCmdArgs("--requirepass", password))
	o := Options{Address: address, KeyPrefix: testPrefix(), TLSConfig: ctr.TLSConfig(), Password: password, DialTimeout: time.Second, OperationTimeout: time.Second}
	p := newTestProvider(t, o)
	requireOK(t, p.Set(cacheKey("tls", "key"), 42, cache.NoExpiration))
	item, err := p.Get(cacheKey("tls", "key"))
	requireOK(t, err)
	if item.Value != 42 {
		t.Fatal(item)
	}
	o.Password = "incorrect-credential"
	if failed, err := New(o); failed != nil || err == nil || strings.Contains(err.Error(), o.Password) || strings.Contains(err.Error(), password) {
		t.Fatalf("%v %v", failed, err)
	}
	o.Password = password
	o.TLSConfig = nil
	o.DialTimeout = 50 * time.Millisecond
	o.OperationTimeout = 50 * time.Millisecond
	if failed, err := New(o); failed != nil || err == nil {
		t.Fatalf("plaintext unexpectedly succeeded: %v %v", failed, err)
	}
}
