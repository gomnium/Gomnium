package server

import (
	"errors"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/server/internal/testing/people"
	"github.com/gomnium/gomnium/server/internal/testing/reports"
)

func TestMultiplePackagesShareBindings(t *testing.T) {
	s := newApp(t, Options{})
	must(t, s.Init(t.Context()))
	p, err := people.Descriptor()
	must(t, err)
	r, err := reports.Descriptor()
	must(t, err)
	if _, err = s.NewBindings(p, p); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal("duplicate IDs accepted", err)
	}
	b, err := s.NewBindings(p, r)
	must(t, err)
	g, err := s.Router().SecureGroup("/api")
	must(t, err)
	var denied atomic.Bool
	denied.Store(true)
	must(t, s.Router().SetGuard(router.GuardFunc(func(*http.Request, router.Route) (router.Identity, error) {
		if denied.Load() {
			return router.Identity{}, router.ErrUnauthenticated
		}
		return router.Identity{Subject: "operator"}, nil
	})))
	must(t, people.Register(b, g))
	must(t, reports.Register(b, g))
	if err = people.Register(b, g); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal("duplicate action accepted", err)
	}
	if _, err = s.NewBindings(r); !errors.Is(err, ErrState) {
		t.Fatal("second registry created", err)
	}
	must(t, s.Start(t.Context()))
	for _, name := range []string{"people", "reports"} {
		if code, _, _ := request(t, s, "GET", "/api/"+name); code != 401 {
			t.Fatal("package bypassed guard", code)
		}
	}
	denied.Store(false)
	for _, name := range []string{"people", "reports"} {
		if code, body, _ := request(t, s, "GET", "/api/"+name); code != 200 || body != name {
			t.Fatal(code, body)
		}
	}
	if err = reports.Register(b, g); !errors.Is(err, controller.ErrFinalized) {
		t.Fatal("registration after finalization", err)
	}
}

func TestPackageManifestCannotValidateUnboundNamedRoute(t *testing.T) {
	s := newApp(t, Options{})
	must(t, s.Init(t.Context()))
	d, err := people.Descriptor()
	must(t, err)
	_, err = s.NewBindings(d)
	must(t, err)
	must(t, s.Router().GET("/people", http.NotFoundHandler(), router.RouteOptions{Name: "people.list"}))
	if err = s.Start(t.Context()); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal("unrelated handler satisfied binding", err)
	}
}
