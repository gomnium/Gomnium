// Package valkey implements and registers the standalone "valkey" Cache provider.
package valkey

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gomnium/gomnium/cache"
	client "github.com/valkey-io/valkey-go"
)

// Name is the provider's registration name.
const Name = "valkey"

var (
	ErrInvalidOptions = errors.New("valkey: invalid options")
	ErrCodec          = errors.New("valkey: value codec failure")
	ErrCorrupt        = errors.New("valkey: invalid stored item")
)

func init() { cache.MustRegister(Name, New, decodeOptions) }

// New connects to and verifies a standalone Valkey server. The caller owns
// Close. Every call creates a client; identical address/database/prefix options
// intentionally share remote data. Close releases connections, retaining data.
func New(options Options) (cache.Provider, error) {
	o, err := normalize(options)
	if err != nil {
		return nil, err
	}
	c, err := client.NewClient(client.ClientOption{
		InitAddress: []string{o.Address}, Username: o.Username, Password: o.Password,
		TLSConfig: o.TLSConfig, Dialer: net.Dialer{Timeout: o.DialTimeout},
		ConnWriteTimeout: o.OperationTimeout, SelectDB: o.Database,
		ForceSingleClient: true, DisableCache: true, DisableRetry: true,
	})
	if err != nil {
		return nil, backendError("connect/authenticate", err)
	}
	p := &provider{client: c, options: o, prefix: "gomnium:cache:v1:" + encode(o.KeyPrefix) + ":"}
	ctx, cancel := context.WithTimeout(context.Background(), o.OperationTimeout)
	defer cancel()
	if err := c.Do(ctx, c.B().Ping().Build()).Error(); err != nil {
		c.Close()
		return nil, backendError("PING", err)
	}
	return p, nil
}

type provider struct {
	mu      sync.Mutex // Serializes local calls and coordinates Close with in-flight IO.
	client  client.Client
	options Options
	prefix  string
	closed  bool
	stats   cache.Statistics
}

// Backend error text is deliberately opaque: a server can echo authentication
// arguments in an error. Unwrap preserves errors.Is/As for callers.
type remoteError struct {
	operation string
	cause     error
}

func (e remoteError) Error() string { return "valkey: " + e.operation + " failed" }
func (e remoteError) Unwrap() error { return e.cause }
func backendError(operation string, err error) error {
	return remoteError{operation: operation, cause: err}
}

func (p *provider) begin() (context.Context, func(), error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, nil, cache.ErrClosed
	}
	ctx, cancel := context.WithTimeout(context.Background(), p.options.OperationTimeout)
	return ctx, func() { cancel(); p.mu.Unlock() }, nil
}

func encode(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
func (p *provider) key(k cache.Key) string {
	return p.prefix + encode(k.Namespace) + ":" + encode(k.Name)
}

// parseKey requires canonical encoding, so alternate base64 spellings cannot
// alias a valid key. The application prefix is encoded too, avoiding glob and
// delimiter collisions between arbitrary prefixes, namespaces and item names.
func (p *provider) parseKey(raw string) (cache.Key, bool) {
	suffix, ok := strings.CutPrefix(raw, p.prefix)
	if !ok {
		return cache.Key{}, false
	}
	ns, name, ok := strings.Cut(suffix, ":")
	if !ok {
		return cache.Key{}, false
	}
	decodedNS, err := base64.RawURLEncoding.DecodeString(ns)
	if err != nil {
		return cache.Key{}, false
	}
	decodedName, err := base64.RawURLEncoding.DecodeString(name)
	if err != nil || len(decodedName) == 0 {
		return cache.Key{}, false
	}
	k := cache.Key{Namespace: string(decodedNS), Name: string(decodedName)}
	return k, p.key(k) == raw
}

type envelope struct {
	Version   int
	CreatedAt time.Time
	ExpiresAt time.Time
	TTL       time.Duration
	Value     []byte
}

func parseEnvelope(raw string) (envelope, error) {
	var e envelope
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		return envelope{}, fmt.Errorf("%w: malformed envelope", ErrCorrupt)
	}
	validTTL := e.TTL == cache.NoExpiration || e.TTL > 0
	validExpiry := e.TTL == cache.NoExpiration && e.ExpiresAt.IsZero() || e.TTL > 0 && e.ExpiresAt.Equal(e.CreatedAt.Add(e.TTL))
	if e.Version != 1 || e.CreatedAt.IsZero() || !validTTL || !validExpiry {
		return envelope{}, fmt.Errorf("%w: invalid metadata/version", ErrCorrupt)
	}
	return e, nil
}

func (e envelope) expired(now time.Time) bool {
	return !e.ExpiresAt.IsZero() && !now.Before(e.ExpiresAt)
}

// raw retrieves or atomically retrieves/deletes a single key. GETDEL makes
// individual deletions safe against a replacement between a GET and a DEL.
func (p *provider) raw(ctx context.Context, key string, remove bool) (envelope, error) {
	now := time.Now()
	var command client.Completed
	if remove {
		command = p.client.B().Getdel().Key(key).Build()
	} else {
		command = p.client.B().Get().Key(key).Build()
	}
	raw, err := p.client.Do(ctx, command).ToString()
	if client.IsValkeyNil(err) {
		return envelope{}, cache.ErrNotFound
	}
	if err != nil {
		return envelope{}, backendError("GET/GETDEL", err)
	}
	e, err := parseEnvelope(raw)
	if err != nil {
		return envelope{}, err
	}
	if e.expired(now) {
		return envelope{}, cache.ErrNotFound
	}
	return e, nil
}

func (p *provider) item(key cache.Key, e envelope) (cache.Item, error) {
	value, err := p.options.Codec.Decode(e.Value)
	if err != nil {
		return cache.Item{}, fmt.Errorf("%w: decode: %w", ErrCodec, err)
	}
	return cache.Item{Key: key, Value: value, CreatedAt: e.CreatedAt, ExpiresAt: e.ExpiresAt, TTL: e.TTL}, nil
}

func (p *provider) Get(key cache.Key) (cache.Item, error) {
	ctx, done, err := p.begin()
	if err != nil {
		return cache.Item{}, err
	}
	defer done()
	if key.Name == "" {
		return cache.Item{}, cache.ErrInvalidKey
	}
	e, err := p.raw(ctx, p.key(key), false)
	if err != nil {
		if errors.Is(err, cache.ErrNotFound) {
			p.stats.Misses++
		}
		return cache.Item{}, err
	}
	item, err := p.item(key, e)
	if err != nil {
		return cache.Item{}, err
	}
	p.stats.Hits++
	return item, nil
}

func (p *provider) Set(key cache.Key, value any, ttl time.Duration) error {
	ctx, done, err := p.begin()
	if err != nil {
		return err
	}
	defer done()
	if key.Name == "" {
		return cache.ErrInvalidKey
	}
	if ttl != cache.NoExpiration && ttl <= 0 {
		return cache.ErrInvalidExpiration
	}
	data, err := p.options.Codec.Encode(value)
	if err != nil {
		return fmt.Errorf("%w: encode: %w", ErrCodec, err)
	}
	now := time.Now()
	e := envelope{Version: 1, CreatedAt: now, TTL: ttl, Value: data}
	if ttl != cache.NoExpiration {
		e.ExpiresAt = now.Add(ttl)
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("%w: encode envelope: %w", ErrCodec, err)
	}
	set := p.client.B().Set().Key(p.key(key)).Value(string(raw))
	var command client.Completed
	if ttl != cache.NoExpiration {
		// Native expiration has millisecond precision. Round up; metadata enforces
		// finer TTLs on every read and deletion without returning expired values.
		command = set.Pxat(e.ExpiresAt.Add(time.Millisecond - time.Nanosecond)).Build()
	} else {
		command = set.Build()
	}
	if err := p.client.Do(ctx, command).Error(); err != nil {
		return backendError("SET", err)
	}
	p.stats.Sets++
	return nil
}

func (p *provider) Delete(key cache.Key) error {
	ctx, done, err := p.begin()
	if err != nil {
		return err
	}
	defer done()
	if key.Name == "" {
		return cache.ErrInvalidKey
	}
	if _, err := p.raw(ctx, p.key(key), true); err != nil {
		return err
	}
	p.stats.Deletes++
	return nil
}

// scan makes one bounded SCAN call at a time and deduplicates keys. A complete
// traversal is O(database key count), not a consistent snapshot or transaction.
func (p *provider) scan(ctx context.Context, pattern string, visit func(cache.Key, string) error) error {
	var cursor uint64
	seen := make(map[string]struct{})
	for {
		page, err := p.client.Do(ctx, p.client.B().Scan().Cursor(cursor).Match(pattern).Count(p.options.ScanCount).Build()).AsScanEntry()
		if err != nil {
			return backendError("SCAN", err)
		}
		for _, raw := range page.Elements {
			if _, ok := seen[raw]; ok {
				continue
			}
			seen[raw] = struct{}{}
			key, ok := p.parseKey(raw)
			if !ok {
				continue
			}
			if err := visit(key, raw); err != nil {
				return err
			}
		}
		cursor = page.Cursor
		if cursor == 0 {
			return nil
		}
	}
}

func (p *provider) All(namespace string) ([]cache.Item, error) {
	ctx, done, err := p.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	items := make([]cache.Item, 0)
	err = p.scan(ctx, p.prefix+encode(namespace)+":*", func(key cache.Key, raw string) error {
		e, err := p.raw(ctx, raw, false)
		if errors.Is(err, cache.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		item, err := p.item(key, e)
		if err != nil {
			return err
		}
		items = append(items, item)
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(items, func(a, b cache.Item) int { return strings.Compare(a.Key.Name, b.Key.Name) })
	return items, nil
}

func (p *provider) DeleteAll(namespace string) (int, error) {
	ctx, done, err := p.begin()
	if err != nil {
		return 0, err
	}
	defer done()
	count := 0
	err = p.scan(ctx, p.prefix+encode(namespace)+":*", func(_ cache.Key, raw string) error {
		_, err := p.raw(ctx, raw, true)
		if errors.Is(err, cache.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		count++
		p.stats.Deletes++
		return nil
	})
	return count, err
}

func (p *provider) Namespaces() ([]string, error) {
	ctx, done, err := p.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	seen := make(map[string]struct{})
	err = p.scan(ctx, p.prefix+"*", func(key cache.Key, raw string) error {
		_, err := p.raw(ctx, raw, false)
		if errors.Is(err, cache.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		seen[key.Namespace] = struct{}{}
		return nil
	})
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	slices.Sort(names)
	return names, nil
}

func (p *provider) Stats() (cache.Statistics, error) {
	ctx, done, err := p.begin()
	if err != nil {
		return cache.Statistics{}, err
	}
	defer done()
	stats := p.stats
	err = p.scan(ctx, p.prefix+"*", func(_ cache.Key, raw string) error {
		_, err := p.raw(ctx, raw, false)
		if errors.Is(err, cache.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		stats.Entries++
		return nil
	})
	if err != nil {
		return cache.Statistics{}, err
	}
	return stats, nil
}

func (p *provider) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.closed = true
		p.client.Close()
	}
	return nil
}
