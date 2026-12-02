package server

import (
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"unicode"
)

// SetPublicConfig atomically replaces an explicit public value tree. The v1
// envelope is {"format":"gomnium.public.v1","values":{...}}. Accepts JSON scalar
// primitives, map[string]any, map[string]bool, []any and []string only. Objects,
// custom marshalers and nonfinite numbers are rejected before encoding. Depth is
// at most 16, nodes at most 2048, and total encoded size at most 64 KiB. Known
// credential key names reject defensively; applications must classify all values
// (a credential under an innocuous key cannot be detected). No private Config
// fields or environment variables are ever included automatically.
func (s *Server) SetPublicConfig(values map[string]any) error {
	nodes := 0
	value, err := publicValue(values, 0, &nodes)
	if err != nil {
		return err
	}
	if value == nil {
		value = map[string]any{}
	}
	b, err := json.Marshal(struct {
		Format string `json:"format"`
		Values any    `json:"values"`
	}{"gomnium.public.v1", value})
	if err != nil || len(b) > 64<<10 {
		return invalid("public configuration size/value")
	}
	s.mu.Lock()
	s.public = b
	s.mu.Unlock()
	return nil
}
func publicValue(v any, depth int, nodes *int) (any, error) {
	*nodes++
	if depth > 16 || *nodes > 2048 {
		return nil, invalid("public configuration bounds")
	}
	switch v := v.(type) {
	case nil, bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return v, nil
	case string:
		if len(v) > 64<<10 {
			return nil, invalid("public configuration value")
		}
		return v, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, invalid("public number")
		}
		return v, nil
	case float32:
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return nil, invalid("public number")
		}
		return v, nil
	case map[string]bool:
		if len(v) > 2048 {
			return nil, invalid("public configuration bounds")
		}
		m := make(map[string]any, len(v))
		for k, b := range v {
			m[k] = b
		}
		return publicValue(m, depth+1, nodes)
	case map[string]any:
		if len(v) > 2048 {
			return nil, invalid("public configuration bounds")
		}
		m := make(map[string]any, len(v))
		for k, val := range v {
			canonical := strings.ToLower(strings.NewReplacer("_", "", "-", "", ".", "").Replace(k))
			if !label(k) || strings.ContainsFunc(k, unicode.IsSpace) {
				return nil, invalid("public key")
			}
			for _, part := range []string{"password", "secret", "token", "privatekey", "apikey", "dsn", "databaseurl", "authorization"} {
				if strings.Contains(canonical, part) {
					return nil, invalid("credential public key")
				}
			}
			var err error
			m[k], err = publicValue(val, depth+1, nodes)
			if err != nil {
				return nil, err
			}
		}
		return m, nil
	case []string:
		if len(v) > 2048 {
			return nil, invalid("public configuration bounds")
		}
		a := make([]any, len(v))
		for i, s := range v {
			a[i] = s
		}
		return publicValue(a, depth+1, nodes)
	case []any:
		if len(v) > 2048 {
			return nil, invalid("public configuration bounds")
		}
		a := make([]any, len(v))
		for i, val := range v {
			var err error
			a[i], err = publicValue(val, depth+1, nodes)
			if err != nil {
				return nil, err
			}
		}
		return a, nil
	default:
		return nil, invalid("unsupported public value")
	}
}
func (s *Server) publicConfig(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	b := s.public
	s.mu.RUnlock()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	if r.Method != "HEAD" {
		_, _ = w.Write(b)
	}
}
