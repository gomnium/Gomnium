package authentication_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/apikey"
	accounts "github.com/gomnium/gomnium/auth/internal/testing/memstore"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	"github.com/gomnium/gomnium/auth/session"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

type admitKey func(context.Context, string, router.Route) (auth.SessionRecord, error)

func (f admitKey) Admit(c context.Context, token string, r router.Route) (auth.SessionRecord, error) {
	return f(c, token, r)
}
func TestAPIKeyRouteBoundaries(t *testing.T) {
	store := accounts.New()
	key := auth.Key{Provider: apikey.Provider, Issuer: apikey.Issuer, Subject: "fixture"}
	serviceUser, err := store.Provision(t.Context(), auth.Claims{Key: key})
	if err != nil {
		t.Fatal(err)
	}
	svc, _ := auth.NewService(auth.Options{Store: store})
	browser, _ := session.New(session.Options{Manager: scs.New(), Origin: "https://app.example"})
	a, _ := authentication.New(svc, browser)
	r, _ := router.New("stdlib", stdlib.Options{})
	if err := r.SetGuard(a); err != nil {
		t.Fatal(err)
	}
	var last router.Route
	keys := admitKey(func(_ context.Context, token string, route router.Route) (auth.SessionRecord, error) {
		last = route
		switch token {
		case "admitted":
			return auth.SessionRecord{UserID: serviceUser.ID, Key: key, AuthenticatedAt: time.Now()}, nil
		case "limited":
			return auth.SessionRecord{}, apikey.Limited{RetryAfter: 19}
		case "offline":
			return auth.SessionRecord{}, errors.New("store unavailable")
		default:
			return auth.SessionRecord{}, auth.ErrCredentials
		}
	})
	if err := r.UseMatched(a.BrowserOrAPIKeys(browser.Middleware, keys)); err != nil {
		t.Fatal(err)
	}
	check := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := authentication.From(r)
		if !ok || p.User().ID != serviceUser.ID {
			t.Fatal("handler lacks authenticated principal")
		}
		w.WriteHeader(204)
	})
	if err := r.Handle("POST", "/api/items/{id}", check, router.RouteOptions{Access: router.Secure, Name: "items.edit", Tags: []string{authentication.APIKeyAccess}}); err != nil {
		t.Fatal(err)
	}
	if err := r.Handle("POST", "/profile", check, router.RouteOptions{Access: router.Secure}); err != nil {
		t.Fatal(err)
	}
	h, err := r.Finalize()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, header, cookie string
		want                 int
	}{
		{"/api/items/123?view=short", "Bearer admitted", "", 204}, {"/api/items/456", "Bearer limited", "", 429},
		{"/api/items/456", "Bearer invalid", "", 401}, {"/api/items/456", "Bearer offline", "", 503},
		{"/api/items/456", "Bearer admitted", "browser=1", 401}, {"/profile", "Bearer admitted", "", 401},
		{"/api/items/456", "", "", 403}, {"/profile", "", "", 403},
	} {
		last = router.Route{}
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", tc.path, nil)
		if tc.header != "" {
			req.Header.Set("Authorization", tc.header)
		}
		if tc.cookie != "" {
			req.Header.Set("Cookie", tc.cookie)
		}
		h.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatalf("%s got %d want %d", tc.path, w.Code, tc.want)
		}
		if w.Code == 429 && w.Header().Get("Retry-After") != "19" {
			t.Fatal("missing limit reset")
		}
		if w.Code == 204 && (last.Name != "items.edit" || last.Pattern != "/api/items/{id}" || w.Header().Get("Set-Cookie") != "") {
			t.Fatal("route metrics or browser boundary incorrect")
		}
		if tc.cookie != "" || tc.path == "/profile" {
			if last.Pattern != "" {
				t.Fatal("unexpected admission lookup")
			}
		}
	}
}
