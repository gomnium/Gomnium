package server

import (
	"database/sql"
	"slices"
	"testing"

	"github.com/gomnium/gomnium/cache"
)

func TestResourceNamesAreSortedDetachedCopies(t *testing.T) {
	s := &Server{dbs: map[string]*sql.DB{"b": nil, "a": nil}, caches: map[string]*cache.Manager{"z": nil, "a": nil}}
	for _, test := range []struct {
		names func() []string
		want  []string
	}{
		{s.DatabaseNames, []string{"a", "b"}}, {s.CacheNames, []string{"a", "z"}},
	} {
		names := test.names()
		if !slices.Equal(names, test.want) {
			t.Fatal(names)
		}
		names[0] = "other"
		if !slices.Equal(test.names(), test.want) {
			t.Fatal("shared mutable snapshot")
		}
	}
}
