package router_test

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gomnium/gomnium/logger"
	logslog "github.com/gomnium/gomnium/logger/slog"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

// exampleApplication builds a complete versioned API; the caller owns serving
// and shutdown. This guard is an intentionally nonproduction demonstration:
// X-Demo-Identity is caller-controlled and MUST NOT authenticate real users.
func exampleApplication(log *slog.Logger) (*router.Router, *http.Server, error) {
	r, err := router.New(stdlib.Name, stdlib.Options{})
	if err != nil {
		return nil, nil, err
	}
	err = r.SetGuard(router.GuardFunc(func(q *http.Request, route router.Route) (router.Identity, error) {
		subject := q.Header.Get("X-Demo-Identity")
		if subject == "" {
			return router.Identity{}, router.ErrUnauthenticated
		}
		if strings.Contains(route.Name, ".admin.") && subject != "demo-admin" {
			return router.Identity{}, router.ErrForbidden
		}
		return router.Identity{Subject: subject}, nil
	}))
	if err != nil {
		return nil, nil, err
	}
	if err = r.Use(router.Recovery(log)); err != nil {
		return nil, nil, err
	}
	reply := func(value string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { fmt.Fprint(w, value) })
	}
	if err = r.AddPublicRoute("GET", "/health", reply("healthy"), router.RouteOptions{Name: "health"}); err != nil {
		return nil, nil, err
	}
	api, err := r.Group("/api", router.GroupOptions{NamePrefix: "api"})
	if err != nil {
		return nil, nil, err
	}
	// Parent middleware receives matched metadata and wraps authentication.
	if err = api.Use(router.RequestLog(log)); err != nil {
		return nil, nil, err
	}
	for _, version := range []string{"v1", "v2"} {
		v, err := api.Group("/"+version, router.GroupOptions{NamePrefix: version, Version: version, Tags: []string{"api"}})
		if err != nil {
			return nil, nil, err
		}
		if err = v.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				w.Header().Set("X-API-Version", version)
				next.ServeHTTP(w, q)
			})
		}); err != nil {
			return nil, nil, err
		}
		if err = v.GET("/status", reply(version+" ready"), router.RouteOptions{Name: "status"}); err != nil {
			return nil, nil, err
		}
		users, err := v.SecureGroup("/users", router.GroupOptions{NamePrefix: "users"})
		if err != nil {
			return nil, nil, err
		}
		if err = users.GET("", reply(version+" users"), router.RouteOptions{Name: "list"}); err != nil {
			return nil, nil, err
		}
		// Route middleware executes only after a validated identity is available.
		authenticated := func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				identity, ok := router.IdentityFrom(q)
				if !ok {
					http.Error(w, "missing principal", 500)
					return
				}
				w.Header().Set("X-Demo-Subject", identity.Subject)
				next.ServeHTTP(w, q)
			})
		}
		if err = users.POST("", reply("created"), router.RouteOptions{Name: "create", Middleware: []router.Middleware{authenticated}}); err != nil {
			return nil, nil, err
		}
		if version == "v1" {
			auth, err := v.Group("/auth", router.GroupOptions{NamePrefix: "auth"})
			if err != nil {
				return nil, nil, err
			}
			if err = auth.POST("/login", reply("demo only: configure a real Auth provider"), router.RouteOptions{Name: "login"}); err != nil {
				return nil, nil, err
			}
			if err = users.GET("/{id}", http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { fmt.Fprint(w, "user "+q.PathValue("id")) }), router.RouteOptions{Name: "get"}); err != nil {
				return nil, nil, err
			}
			if err = users.DELETE("/{id}", reply("deleted"), router.RouteOptions{Name: "delete"}); err != nil {
				return nil, nil, err
			}
			admin, err := v.SecureGroup("/admin", router.GroupOptions{NamePrefix: "admin"})
			if err != nil {
				return nil, nil, err
			}
			for _, resource := range []string{"reports", "settings"} {
				if err = admin.GET("/"+resource, reply(resource), router.RouteOptions{Name: resource}); err != nil {
					return nil, nil, err
				}
			}
		}
	}
	h, err := r.Finalize()
	if err != nil {
		return nil, nil, err
	}
	return r, &http.Server{Addr: "127.0.0.1:8080", Handler: h, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute}, nil
}

func Example() {
	log, err := logger.New("slog", logslog.Options{Output: io.Discard})
	if err != nil {
		panic(err)
	}
	r, server, err := exampleApplication(log)
	if err != nil {
		panic(err)
	}
	route, err := r.RouteByName("api.v1.users.get")
	if err != nil {
		panic(err)
	}
	fmt.Println(len(r.Routes()), route.Method, route.Pattern, server.Addr)
	// An application's main owns server.ListenAndServe and server.Shutdown(ctx).

	// Output: 12 GET /api/v1/users/{id} 127.0.0.1:8080
}

func TestExampleApplication(t *testing.T) {
	r, server, err := exampleApplication(slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Routes()) != 12 {
		t.Fatal(r.Routes())
	}
	for _, tc := range []struct {
		method, path, identity string
		status                 int
		body                   string
	}{
		{"GET", "/health", "", 200, "healthy"},
		{"GET", "/api/v1/status", "", 200, "v1 ready"},
		{"POST", "/api/v1/auth/login", "", 200, "demo only: configure a real Auth provider"},
		{"GET", "/api/v1/users", "", 401, "Unauthorized\n"},
		{"GET", "/api/v1/users", "demo-reader", 200, "v1 users"},
		{"GET", "/api/v1/users/42", "demo-reader", 200, "user 42"},
		{"POST", "/api/v1/users", "demo-reader", 200, "created"},
		{"DELETE", "/api/v1/users/42", "demo-reader", 200, "deleted"},
		{"GET", "/api/v2/status", "", 200, "v2 ready"},
		{"GET", "/api/v2/users", "demo-reader", 200, "v2 users"},
		{"POST", "/api/v2/users", "demo-reader", 200, "created"},
		{"GET", "/api/v1/admin/reports", "demo-reader", 403, "Forbidden\n"},
		{"GET", "/api/v1/admin/reports", "demo-admin", 200, "reports"},
		{"GET", "/api/v1/admin/settings", "demo-admin", 200, "settings"},
	} {
		q := httptest.NewRequest(tc.method, tc.path, nil)
		q.Header.Set("X-Demo-Identity", tc.identity)
		w := httptest.NewRecorder()
		server.Handler.ServeHTTP(w, q)
		if w.Code != tc.status || w.Body.String() != tc.body {
			t.Errorf("%s %s: %d %q", tc.method, tc.path, w.Code, w.Body.String())
		}
		if strings.Contains(tc.path, "/api/v2") && w.Header().Get("X-API-Version") != "v2" {
			t.Error("version middleware leakage")
		}
		if tc.method == "POST" && tc.body == "created" && w.Header().Get("X-Demo-Subject") != tc.identity {
			t.Error("route middleware missing identity")
		}
	}
	if err := r.GET("/late", http.NotFoundHandler()); !errors.Is(err, router.ErrFinalized) {
		t.Fatal(err)
	}
}
