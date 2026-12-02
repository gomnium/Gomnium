package controller_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	authorization "github.com/gomnium/gomnium/auth/middleware/rbac"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/auth/session"
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/locale/filesystem"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/middleware/cors"
	"github.com/gomnium/gomnium/router/stdlib"
)

type accounts struct {
	auth.UserStore
	disabled atomic.Bool
}

func (a *accounts) Find(_ context.Context, k auth.Key) (auth.User, error) {
	if k.Subject != "operator" {
		return auth.User{}, auth.ErrUnknownIdentity
	}
	return auth.User{ID: "operator", Disabled: a.disabled.Load()}, nil
}
func actor(t *testing.T) (auth.Principal, *auth.Service, *accounts) {
	t.Helper()
	store := &accounts{}
	s, err := auth.NewService(auth.Options{Store: store})
	must(t, err)
	p, err := s.Resume(t.Context(), auth.SessionRecord{UserID: "operator", Key: auth.Key{Provider: "local", Issuer: "local", Subject: "operator"}, AuthenticatedAt: time.Now()})
	must(t, err)
	return p, s, store
}

type permissionStore struct {
	deny  atomic.Bool
	calls atomic.Int32
}

func (s *permissionStore) Check(_ context.Context, p auth.Principal, _ rbac.Match, keys []string) (bool, error) {
	s.calls.Add(1)
	if !p.Valid() {
		return false, rbac.ErrUnauthenticated
	}
	return !s.deny.Load() && !slices.Contains(keys, "employees:delete"), nil
}

type catalogStore struct {
	mu    sync.Mutex
	state locale.State
}

func (s *catalogStore) Load(context.Context) (locale.State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Clone(), nil
}
func (s *catalogStore) Update(_ context.Context, fn func(*locale.State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state.Clone()
	if err := fn(&next); err != nil {
		return err
	}
	if !reflect.DeepEqual(next, s.state) {
		next.Version++
	}
	s.state = next
	return nil
}
func metadata() controller.Metadata {
	return controller.Metadata{
		ID: "employees", SourceLanguage: "en", Title: "Employees", Subtitle: "Manage employee records", Description: "Employee administration", Menu: "People", Help: "Employee help", Public: true, External: true, Resource: "employees", Navigation: "administration", Admin: true,
		Actions: []controller.ActionMetadata{{ID: "list", Label: "List", Help: "Show employees", Public: true, External: true, Resource: "employees", Admin: true, RouteNames: []string{"employees.list"}}, {ID: "internal", Label: "Private internal route", RouteNames: []string{"employees.internal"}}},
	}
}
func TestMetadataSnapshotsAndRouterAssociations(t *testing.T) {
	input := metadata()
	d, err := controller.NewDescriptor(input)
	must(t, err)
	input.Actions[0].RouteNames[0] = "mutated"
	snapshot := d.Metadata()
	snapshot.Actions[0].RouteNames[0] = "changed"
	entries := d.LocalizationDescriptors()
	entries[0].Source.Other = "changed"
	list, ok := d.Action("list")
	if !ok || list.RouteNames[0] != "employees.list" {
		t.Fatal(list)
	}
	list.RouteNames[0] = "changed"
	if _, ok = d.Action("missing"); ok {
		t.Fatal("missing action found")
	}
	if d.Metadata().Actions[0].RouteNames[0] != "employees.list" || d.LocalizationDescriptors()[0].Source.Other == "changed" {
		t.Fatal("mutable descriptor")
	}
	m := &locale.Metadata{}
	must(t, m.Register(d.LocalizationDescriptors()...))
	if err = m.Register(d.LocalizationDescriptors()...); !errors.Is(err, locale.ErrConflict) {
		t.Fatal(err)
	}
	var keys []string
	for _, entry := range m.Descriptors() {
		keys = append(keys, entry.Key)
		if entry.Origin != locale.Controller || entry.Owner != "employees" {
			t.Fatal(entry)
		}
	}
	for _, key := range []string{"controllers.employees.title", "controllers.employees.subtitle", "controllers.employees.description", "controllers.employees.menu", "controllers.employees.help", "controllers.employees.actions.list", "controllers.employees.actions.list.help", "controllers.employees.actions.internal"} {
		if !slices.Contains(keys, key) {
			t.Fatal("missing key", key)
		}
	}
	r, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	if _, err = d.Routes(r); !errors.Is(err, router.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err = d.Routes(nil); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	var nilDescriptor *controller.Descriptor
	if _, err = nilDescriptor.Routes(r); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	group, err := r.Group("/employees", router.GroupOptions{NamePrefix: "employees"})
	must(t, err)
	h, err := controller.Handler(func(c *controller.Context) error {
		got, id := c.Metadata()
		if got != d || id != "list" {
			t.Fatal("missing action identity")
		}
		return c.NoContent(204)
	}, controller.WithMetadata(d, "list"))
	must(t, err)
	must(t, group.GET("", h, router.RouteOptions{Name: "list"}))
	must(t, group.GET("/internal", controller.Action(func(c *controller.Context) error { return c.NoContent(204) }), router.RouteOptions{Name: "internal"}))
	compiled, err := r.Finalize()
	must(t, err)
	w := httptest.NewRecorder()
	compiled.ServeHTTP(w, httptest.NewRequest("GET", "/employees", nil))
	wantResponse(t, w, 204, "")
	routes, err := d.Routes(r)
	must(t, err)
	if len(routes) != 2 || routes[0].Route.Method != "GET" || routes[0].Route.Pattern != "/employees" {
		t.Fatal(routes)
	}
	if _, err = controller.New(controller.Options{Descriptor: d, ActionID: "missing"}); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	if _, err = controller.New(controller.Options{Descriptor: d}); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
}

func TestInvalidMetadata(t *testing.T) {
	for _, mutate := range []func(*controller.Metadata){
		func(m *controller.Metadata) { m.ID = "Runtime.Type" }, func(m *controller.Metadata) { m.Title = "" }, func(m *controller.Metadata) { m.SourceLanguage = "EN" }, func(m *controller.Metadata) { m.Subtitle = "{{invalid}}" },
		func(m *controller.Metadata) { m.Actions = append(m.Actions, m.Actions[0]) }, func(m *controller.Metadata) { m.Actions[0].ID = "bad.id" }, func(m *controller.Metadata) { m.Actions[0].Label = "" }, func(m *controller.Metadata) { m.Actions[0].Label = "{{invalid}}" }, func(m *controller.Metadata) { m.Actions[0].Help = "{{invalid}}" }, func(m *controller.Metadata) { m.Actions[0].RouteNames = []string{""} }, func(m *controller.Metadata) { m.Actions[0].RouteNames = []string{"same", "same"} }, func(m *controller.Metadata) { m.Actions = make([]controller.ActionMetadata, 257) },
	} {
		m := metadata()
		mutate(&m)
		if _, err := controller.NewDescriptor(m); err == nil {
			t.Fatal("invalid metadata accepted", m)
		}
	}
}

func localeFixture(t *testing.T) (*locale.Translator, *locale.Service, *catalogStore, auth.Principal) {
	t.Helper()
	d, err := controller.NewDescriptor(metadata())
	must(t, err)
	routing := newRouter(t)
	bindings, err := controller.NewBindings(routing, d)
	must(t, err)
	for _, action := range d.Metadata().Actions {
		bound, err := bindings.Bind("employees", action.ID, noContent)
		must(t, err)
		for _, name := range action.RouteNames {
			must(t, bound.Handle(nil, "GET", "/"+action.ID, router.RouteOptions{Name: name}))
		}
	}
	_, err = bindings.Finalize()
	must(t, err)
	m := &locale.Metadata{}
	must(t, m.Register(d.LocalizationDescriptors()...))
	must(t, m.Register(locale.Descriptor{Key: "controllers.employees.count", SourceLanguage: "en", Source: locale.Forms{One: "{{.Name}} has one employee", Other: "{{.Name}} has {{.Count}} employees"}, Origin: locale.Controller, Owner: "employees", Public: true}))
	store := &catalogStore{state: locale.EmptyState()}
	p, _, _ := actor(t)
	az, err := rbac.New(&permissionStore{})
	must(t, err)
	service, err := locale.NewService(locale.Options{Store: store, Authorizer: az, Permissions: locale.Permissions{Read: "locale:read", Languages: "locale:languages", Sync: "locale:sync", Edit: "locale:edit", Review: "locale:review", Publish: "locale:publish", Machine: "locale:machine"}})
	must(t, err)
	must(t, service.SetLanguage(t.Context(), p, locale.Language{Tag: "en", Name: "English", Enabled: true, Default: true}))
	must(t, service.SetLanguage(t.Context(), p, locale.Language{Tag: "de", Name: "Deutsch", Enabled: true, Fallback: "en"}))
	report, err := service.Sync(t.Context(), p, m)
	must(t, err)
	if len(report.Added) != 9 {
		t.Fatal(report)
	}
	report, err = service.Sync(t.Context(), p, m)
	must(t, err)
	if len(report.Added) != 0 || len(report.Changed) != 0 {
		t.Fatal("non-idempotent sync")
	}
	state, err := store.Load(t.Context())
	must(t, err)
	must(t, service.Edit(t.Context(), p, state.Version, "controllers.employees.title", "de", state.Messages["controllers.employees.title"].Revision, locale.Forms{Other: "Mitarbeiter"}))
	state, err = store.Load(t.Context())
	must(t, err)
	must(t, service.Transition(t.Context(), p, state.Version, "controllers.employees.title", "de", locale.Reviewed))
	state, err = store.Load(t.Context())
	must(t, err)
	must(t, service.Transition(t.Context(), p, state.Version, "controllers.employees.title", "de", locale.Published))
	snapshot, err := service.PublicationSnapshot(t.Context(), p)
	must(t, err)
	translator, err := locale.New(snapshot)
	must(t, err)
	return translator, service, store, p
}

func TestLocaleSyncTranslationAndPublication(t *testing.T) {
	translator, service, _, p := localeFixture(t)
	a, err := controller.New(controller.Options{Locale: translator})
	must(t, err)
	h := a.Action(func(c *controller.Context) error {
		title, err := c.Translate("controllers.employees.title", nil)
		if err != nil {
			return err
		}
		subtitle, err := c.Translate("controllers.employees.subtitle", nil)
		if err != nil {
			return err
		}
		plural, err := c.TranslatePlural("controllers.employees.count", 2, locale.Data{"Name": "Ada", "Count": 2})
		if err != nil {
			return err
		}
		singular, err := c.TranslatePlural("controllers.employees.count", 1, locale.Data{"Name": "Ada", "Count": 1})
		if err != nil {
			return err
		}
		return c.JSON(200, []string{c.Language(), title, subtitle, plural, singular})
	})
	var wg sync.WaitGroup
	for i := range 30 {
		wg.Go(func() {
			req := httptest.NewRequest("GET", "/", nil)
			tag, wantTitle := "de-AT,de;q=0.9", "Mitarbeiter"
			if i%2 == 0 {
				tag, wantTitle = "en-US", "Employees"
			}
			req.Header.Set("Accept-Language", tag)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			wantResponse(t, w, 200, wantTitle)
			if !strings.Contains(w.Body.String(), "Ada has 2 employees") || !strings.Contains(w.Body.String(), "Manage employee records") || !strings.Contains(w.Body.String(), "Ada has one employee") {
				t.Error(w.Body.String())
			}
		})
	}
	wg.Wait()
	for _, tag := range []string{"", "fr", "*"} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Language", tag)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		wantResponse(t, w, 200, "Employees")
	}
	snapshot, err := service.PublicationSnapshot(t.Context(), p)
	must(t, err)
	root, err := os.OpenRoot(t.TempDir())
	must(t, err)
	defer root.Close()
	publisher, err := filesystem.New(root)
	must(t, err)
	manifest, err := publisher.Publish(t.Context(), snapshot)
	must(t, err)
	file, err := root.Open(manifest.Catalogs["de"].Name)
	must(t, err)
	defer file.Close()
	var catalog locale.Catalog
	must(t, json.NewDecoder(file).Decode(&catalog))
	if catalog.Messages["controllers.employees.title"].Other != "Mitarbeiter" || catalog.Messages["controllers.employees.actions.list"].Other != "List" {
		t.Fatal(catalog)
	}
	if _, ok := catalog.Messages["controllers.employees.actions.internal"]; ok {
		t.Fatal("private action exported")
	}
	if catalog.MessageLanguages["controllers.employees.subtitle"] != "en" {
		t.Fatal("fallback language missing")
	}
}

func TestLocaleFailuresAndSafeErrors(t *testing.T) {
	translator, _, store, _ := localeFixture(t)
	if _, err := controller.New(controller.Options{Locale: &locale.Translator{}}); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	a, err := controller.New(controller.Options{Locale: translator})
	must(t, err)
	for _, header := range []string{"!!!", strings.Repeat("x", 8193)} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Language", header)
		w := httptest.NewRecorder()
		a.Action(func(*controller.Context) error { t.Fatal("invalid language ran action"); return nil }).ServeHTTP(w, req)
		wantResponse(t, w, 400, "invalid_language")
	}
	for _, selected := range []string{"de-AT", "DE", "xx", "!!!"} {
		bad, err := controller.New(controller.Options{Locale: translator, Language: func(*http.Request, *locale.Snapshot) (string, error) { return selected, nil }})
		must(t, err)
		w := request(bad.Action(func(*controller.Context) error { t.Fatal("unchecked language"); return nil }), "GET", "")
		wantResponse(t, w, 500, "internal_error")
	}
	bad, err := controller.New(controller.Options{Locale: translator, Language: func(*http.Request, *locale.Snapshot) (string, error) { return "", errors.New("private negotiation") }})
	must(t, err)
	wantResponse(t, request(bad.Action(func(*controller.Context) error { return nil }), "GET", ""), 500, "internal_error")
	for _, fn := range []controller.Func{
		func(c *controller.Context) error { _, err := c.Translate("missing.key", nil); return err },
		func(c *controller.Context) error {
			_, err := c.TranslatePlural("controllers.employees.count", 2, nil)
			return err
		},
		func(*controller.Context) error {
			return &controller.HTTPError{Status: 422, Code: "invalid", MessageKey: "missing.key"}
		},
	} {
		wantResponse(t, request(a.Action(fn), "GET", ""), 500, "internal_error")
	}
	wantResponse(t, request(controller.Action(func(c *controller.Context) error {
		key, err := c.Translate("controllers.employees.title", nil)
		if key != "controllers.employees.title" || !errors.Is(err, controller.ErrLocaleUnavailable) {
			t.Fatal(key, err)
		}
		if c.Language() != "" {
			t.Fatal("unexpected language")
		}
		return err
	}), "GET", ""), 500, "internal_error")
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Language", "de")
	w := httptest.NewRecorder()
	a.Action(func(*controller.Context) error {
		return &controller.HTTPError{Status: 409, Code: "conflict", MessageKey: "controllers.employees.title"}
	}).ServeHTTP(w, req)
	wantResponse(t, w, 409, "Mitarbeiter")
	if _, err := controller.NegotiateLanguage(req, nil); !errors.Is(err, controller.ErrLocaleUnavailable) {
		t.Fatal(err)
	}
	// Refresh during an action must not mix catalog versions within one request.
	h := a.Action(func(c *controller.Context) error {
		before, err := c.Translate("controllers.employees.title", nil)
		must(t, err)
		must(t, store.Update(t.Context(), func(state *locale.State) error {
			m := state.Messages["controllers.employees.title"]
			m.Source.Other = "New title"
			m.Revision = m.Descriptor.Revision()
			state.Messages[m.Key] = m
			return nil
		}))
		must(t, translator.Refresh(t.Context(), store))
		after, err := c.Translate("controllers.employees.title", nil)
		must(t, err)
		if before != after {
			t.Fatal("request mixed catalog versions", before, after)
		}
		return c.Text(200, after)
	})
	wantResponse(t, request(h, "GET", ""), 200, "Employees")
	wantResponse(t, request(a.Action(func(c *controller.Context) error {
		title, err := c.Translate("controllers.employees.title", nil)
		if err != nil {
			return err
		}
		return c.Text(200, title)
	}), "GET", ""), 200, "New title")

}

func TestSecurityIntegration(t *testing.T) {
	p, service, accounts := actor(t)
	sessions, err := session.New(session.Options{Manager: scs.New(), Origin: "https://app.example"})
	must(t, err)
	aa, err := authentication.New(service, sessions)
	must(t, err)
	policies := &permissionStore{}
	az, err := rbac.New(policies)
	must(t, err)
	permissions, err := authorization.New(az)
	must(t, err)
	r, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	must(t, r.Use(aa.Middleware))
	must(t, r.SetGuard(aa))
	must(t, r.POST("/login", session.NoStore(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		must(t, sessions.Establish(r.Context(), p))
		w.WriteHeader(204)
	}))))
	calls := atomic.Int32{}
	actionFunc := func(c *controller.Context) error {
		principal, ok := authentication.From(c.Request)
		if !ok || principal.User().ID != "operator" {
			t.Fatal("missing trusted principal")
		}
		calls.Add(1)
		return c.Text(200, "authorized")
	}
	action := controller.Action(actionFunc)
	api, err := r.SecureGroup("/api")
	must(t, err)
	v1, err := api.Group("/v1")
	must(t, err)
	d, err := controller.NewDescriptor(metadata())
	must(t, err)
	app, err := controller.New(controller.Options{StrictResponse: true})
	must(t, err)
	bindings, err := app.NewBindings(r, d)
	must(t, err)
	list, err := bindings.Bind("employees", "list", actionFunc)
	must(t, err)
	must(t, list.Handle(v1, "GET", "/employees", router.RouteOptions{Name: "employees.list", Middleware: []router.Middleware{permissions.Require("employees:read")}}))
	must(t, v1.DELETE("/employees", action, router.RouteOptions{Middleware: []router.Middleware{permissions.Require("employees:delete")}}))
	// Metadata never grants the private action's permission.
	internal, err := bindings.Bind("employees", "internal", func(c *controller.Context) error { calls.Add(1); return c.NoContent(204) })
	must(t, err)
	must(t, internal.Handle(v1, "GET", "/private", router.RouteOptions{Name: "employees.internal", Middleware: []router.Middleware{permissions.Require("employees:delete")}}))
	must(t, r.GET("/public", controller.Action(func(c *controller.Context) error { return c.Text(200, "public") })))
	must(t, r.GET("/public-rbac", action, router.RouteOptions{Middleware: []router.Middleware{permissions.Require("employees:read")}}))
	if _, err := api.Group("/downgrade", router.GroupOptions{Access: router.Public}); !errors.Is(err, router.ErrSecurity) {
		t.Fatal(err)
	}
	compiled, err := bindings.Finalize()
	must(t, err)
	h := sessions.Middleware(compiled)
	send := func(method, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "https://app.example"+path, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if method != "GET" {
			req.Header.Set("Origin", "https://app.example")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	verify := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		wantResponse(t, w, status, "")
		if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Fatal(w.Header())
		}
	}
	wantResponse(t, send("GET", "/public", nil), 200, "public")
	verify(send("GET", "/api/v1/employees", nil), 401)
	login := send("POST", "/login", nil)
	wantResponse(t, login, 204, "")
	cookie := login.Result().Cookies()[0]
	verify(send("GET", "/api/v1/employees", cookie), 200)
	verify(send("DELETE", "/api/v1/employees", cookie), 403)
	verify(send("GET", "/api/v1/private", cookie), 403)
	verify(send("GET", "/public-rbac", cookie), 403)
	policies.deny.Store(true)
	verify(send("GET", "/api/v1/employees", cookie), 403)
	policies.deny.Store(false)
	accounts.disabled.Store(true)
	verify(send("GET", "/api/v1/employees", cookie), 401)
	req := httptest.NewRequest("GET", "https://app.example/api/v1/employees?role=admin", nil)
	req.Header.Set("X-User-ID", "operator")
	req.Header.Set("X-Role", "admin")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	verify(w, 401)
	if calls.Load() != 1 {
		t.Fatal("unauthorized action executed", calls.Load())
	}
	// Even a configured guard fails closed if its authentication middleware is absent.
	missing, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	must(t, missing.SetGuard(aa))
	must(t, missing.AddSecureRoute("GET", "/", action, router.RouteOptions{}))
	mh, err := missing.Finalize()
	must(t, err)
	wantResponse(t, request(mh, "GET", ""), 401, "")
}

func TestMiddlewareCORSStaticAndSPA(t *testing.T) {
	r, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	calls := 0
	mw, err := cors.New(cors.Options{AllowedOrigins: []string{"https://frontend.example"}, AllowedMethods: []string{"GET", "POST"}})
	must(t, err)
	must(t, r.Use(mw))
	order := []string{}
	trace := func(name string) router.Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { order = append(order, name); next.ServeHTTP(w, r) })
		}
	}
	must(t, r.Use(trace("global")))
	g, err := r.Group("/api")
	must(t, err)
	must(t, g.Use(trace("group")))
	must(t, g.GET("/employees", controller.Action(func(c *controller.Context) error {
		calls++
		order = append(order, "action")
		return c.JSON(200, "employees")
	}), router.RouteOptions{Middleware: []router.Middleware{trace("route")}}))
	must(t, r.GET("/matched404", controller.Action(func(*controller.Context) error { return &controller.HTTPError{Status: 404, Code: "absent"} })))
	must(t, r.SetSPAFallback(router.SPAOptions{FS: fstest.MapFS{"index.html": {Data: []byte("<html>shell</html>")}}}))
	dir := t.TempDir()
	must(t, os.WriteFile(dir+"/hello.txt", []byte("asset"), 0600))
	root, err := os.OpenRoot(dir)
	must(t, err)
	defer root.Close()
	must(t, r.AddPublicDir("/assets", root))
	h, err := r.Finalize()
	must(t, err)
	for _, tc := range []struct {
		method, path string
		status       int
		body         string
	}{{"GET", "/api/employees", 200, "employees"}, {"HEAD", "/api/employees", 200, ""}, {"PUT", "/api/employees", 405, ""}, {"OPTIONS", "/api/employees", 405, ""}, {"GET", "/page", 200, "shell"}, {"GET", "/api/absent", 404, ""}, {"GET", "/matched404", 404, "absent"}, {"GET", "/assets/hello.txt", 200, "asset"}, {"GET", "/assets/missing", 404, ""}, {"GET", "/assets", 307, ""}} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Accept", "text/html")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		wantResponse(t, w, tc.status, tc.body)
	}
	if !slices.Equal(order[:4], []string{"global", "group", "route", "action"}) {
		t.Fatal(order)
	}
	baseline := calls
	for _, path := range []string{"/api/employees", "/api/unknown", "/page"} {
		req := httptest.NewRequest("OPTIONS", path, nil)
		req.Header.Set("Origin", "https://frontend.example")
		req.Header.Set("Access-Control-Request-Method", "GET")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if path == "/api/employees" {
			if w.Header().Get("Access-Control-Allow-Origin") != "https://frontend.example" {
				t.Fatal(w.Header())
			}
		} else if w.Header().Get("Access-Control-Allow-Origin") != "" || strings.Contains(w.Body.String(), "shell") {
			t.Fatal("unknown preflight acquired grant", w.Header(), w.Body)
		}
	}
	if calls != baseline {
		t.Fatal("preflight executed action")
	}
}
