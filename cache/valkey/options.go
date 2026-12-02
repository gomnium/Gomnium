package valkey

import (
	"crypto/tls"
	"fmt"
	"net"
	"reflect"
	"strconv"
	"time"
)

// Options configures a standalone Valkey client. Address and KeyPrefix are
// required. Zero timeouts/count use defaults; negative values are invalid.
// Callers must not mutate options, TLSConfig or Codec during construction.
type Options struct {
	Address          string // host:port; no URL or embedded credentials.
	Username         string // Optional ACL user; empty selects the default user.
	Password         string
	TLSConfig        *tls.Config   // nil disables TLS; cloned by New.
	DialTimeout      time.Duration // Default: 5 seconds.
	OperationTimeout time.Duration // Default: 5 seconds for an entire operation.
	KeyPrefix        string        // Required application-specific storage scope; exclusive use.
	Database         int           // Logical database, default 0. Must be nonnegative.
	ScanCount        int64         // SCAN work hint, default 128; not a result/page size limit.
	Codec            Codec         // nil selects ScalarCodec. Typed nil is rejected.
}

func normalize(o Options) (Options, error) {
	host, port, err := net.SplitHostPort(o.Address)
	number, portErr := strconv.Atoi(port)
	if err != nil || host == "" || portErr != nil || number < 1 || number > 65535 {
		return Options{}, fmt.Errorf("%w: address must be host:port", ErrInvalidOptions)
	}
	if o.KeyPrefix == "" {
		return Options{}, fmt.Errorf("%w: key_prefix is required", ErrInvalidOptions)
	}
	if o.DialTimeout < 0 || o.OperationTimeout < 0 || o.Database < 0 || o.ScanCount < 0 {
		return Options{}, fmt.Errorf("%w: timeouts, database and scan_count must not be negative", ErrInvalidOptions)
	}
	if o.DialTimeout == 0 {
		o.DialTimeout = 5 * time.Second
	}
	if o.OperationTimeout == 0 {
		o.OperationTimeout = 5 * time.Second
	}
	if o.ScanCount == 0 {
		o.ScanCount = 128
	}
	if o.TLSConfig != nil {
		o.TLSConfig = o.TLSConfig.Clone()
		if o.TLSConfig.MinVersion == 0 {
			o.TLSConfig.MinVersion = tls.VersionTLS12
		}
	}
	if o.Codec == nil {
		o.Codec = ScalarCodec{}
	} else {
		v := reflect.ValueOf(o.Codec)
		switch v.Kind() {
		case reflect.Pointer, reflect.Map, reflect.Func, reflect.Slice, reflect.Chan, reflect.Interface:
			if v.IsNil() {
				return Options{}, fmt.Errorf("%w: codec is typed nil", ErrInvalidOptions)
			}
		}
	}
	return o, nil
}

func decodeOptions(data map[string]any) (Options, error) {
	var o Options
	for key, value := range data {
		invalid := func() (Options, error) { return Options{}, fmt.Errorf("%w: invalid option %q", ErrInvalidOptions, key) }
		switch key {
		case "address", "username", "password", "key_prefix":
			v, ok := value.(string)
			if !ok {
				return invalid()
			}
			switch key {
			case "address":
				o.Address = v
			case "username":
				o.Username = v
			case "password":
				o.Password = v
			case "key_prefix":
				o.KeyPrefix = v
			}
		case "dial_timeout", "operation_timeout":
			var duration time.Duration
			switch v := value.(type) {
			case time.Duration:
				duration = v
			case string:
				var err error
				duration, err = time.ParseDuration(v)
				if err != nil {
					return invalid()
				}
			default:
				return invalid()
			}
			if key == "dial_timeout" {
				o.DialTimeout = duration
			} else {
				o.OperationTimeout = duration
			}
		case "database":
			v, ok := value.(int)
			if !ok {
				return invalid()
			}
			o.Database = v
		case "scan_count":
			switch v := value.(type) {
			case int:
				o.ScanCount = int64(v)
			case int64:
				o.ScanCount = v
			default:
				return invalid()
			}
		case "tls":
			v, ok := value.(bool)
			if !ok {
				return invalid()
			}
			if v {
				o.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
			}
		default:
			return Options{}, fmt.Errorf("%w: unknown option %q", ErrInvalidOptions, key)
		}
	}
	return o, nil
}
