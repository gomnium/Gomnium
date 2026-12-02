package grid

import (
	"context"
	"encoding/json"
	"math/big"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/gomnium/gomnium/auth"
	"github.com/google/uuid"
)

// Identity explicitly opts into a public row key, separately from table columns.
// Fields defaults to the source's single primary field. Every dependency needs
// Read or the dedicated IdentityPermission; discovery alone never exposes a key.
// Resolve sees only these detached dependencies. Prefer a stored opaque public ID
// when database keys are private. It must be deterministic, unique and bounded;
// it is not an authorization credential. Avoid per-row database lookups.
// With no Resolve, Grid emits a transparent typed canonical scalar/tuple key.
type Identity struct {
	Fields  []string
	Resolve func(context.Context, auth.Principal, Row) (string, error)
}

func (g *Grid) configureIdentity(identity *Identity) error {
	if identity == nil {
		return nil
	}
	copy := *identity
	copy.Fields = slices.Clone(identity.Fields)
	if len(copy.Fields) == 0 {
		for _, f := range g.fields {
			if f.Primary {
				copy.Fields = []string{f.ID}
			}
		}
	}
	if len(copy.Fields) == 0 || len(copy.Fields) > 8 {
		return invalid("identity requires 1..8 source fields")
	}
	seen := map[string]bool{}
	for _, id := range copy.Fields {
		idx, ok := g.byID[id]
		if !ok || seen[id] || g.fields[idx].Nullable || !slices.Contains([]Type{String, Enum, Integer, UUID}, g.fields[idx].Type) {
			return invalid("invalid identity dependency")
		}
		seen[id] = true
	}
	g.identity = &copy
	return nil
}
func (g *Grid) identityAllowed(ctx context.Context, p auth.Principal) (bool, error) {
	if g.identity == nil {
		return false, nil
	}
	for _, id := range g.identity.Fields {
		read, err := g.allow(ctx, p, Read, id, "")
		if err != nil {
			return false, err
		}
		if !read {
			identify, err := g.allow(ctx, p, IdentityPermission, id, "")
			if err != nil {
				return false, err
			}
			if !identify {
				return false, nil
			}
		}
	}
	return true, nil
}
func (g *Grid) rowKeys(ctx context.Context, p auth.Principal, rows []Row) ([]string, error) {
	keys := make([]string, len(rows))
	seen := map[string]bool{}
	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		safe := Row{}
		parts := make([][2]string, len(g.identity.Fields))
		for j, id := range g.identity.Fields {
			v, ok := row[id]
			if !ok || v == nil {
				return nil, ErrSource
			}
			raw, err := json.Marshal(v)
			if err != nil || len(raw) > 1024 {
				return nil, ErrSource
			}
			f := g.fields[g.byID[id]]
			var value string
			switch f.Type {
			case Integer:
				var n json.Number
				if json.Unmarshal(raw, &n) != nil || strings.ContainsAny(string(n), ".eE") {
					return nil, ErrSource
				}
				integer, ok := new(big.Int).SetString(string(n), 10)
				if !ok {
					return nil, ErrSource
				}
				value = integer.String()
				safe[id] = json.Number(value)
			case UUID:
				var text string
				if json.Unmarshal(raw, &text) != nil {
					return nil, ErrSource
				}
				u, err := uuid.Parse(text)
				if err != nil {
					return nil, ErrSource
				}
				value = u.String()
				safe[id] = value
			default:
				if json.Unmarshal(raw, &value) != nil || value == "" || !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
					return nil, ErrSource
				}
				safe[id] = value
			}
			parts[j] = [2]string{string(f.Type), value}
		}
		var key string
		if g.identity.Resolve != nil {
			var err error
			key, err = g.identity.Resolve(ctx, p, safe)
			if err != nil {
				if canceled := ctx.Err(); canceled != nil {
					return nil, canceled
				}
				return nil, ErrSource
			}
		} else {
			data, _ := json.Marshal(parts)
			key = "g1:" + string(data)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if key == "" || len(key) > 2048 || !utf8.ValidString(key) || strings.ContainsRune(key, 0) || seen[key] {
			return nil, ErrSource
		}
		seen[key] = true
		keys[i] = key
	}
	return keys, nil
}
