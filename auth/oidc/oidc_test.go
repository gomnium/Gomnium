package oidc_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/authtest"
	"github.com/gomnium/gomnium/auth/internal/testing/issuer"
	"github.com/gomnium/gomnium/auth/oidc"
)

func callback(t *testing.T, raw string) url.Values {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := c.Get(raw)
	if e != nil {
		t.Fatal(e)
	}
	resp.Body.Close()
	if resp.StatusCode != 302 {
		t.Fatal("authorization", resp.StatusCode)
	}
	u, e := url.Parse(resp.Header.Get("Location"))
	if e != nil {
		t.Fatal(e)
	}
	return u.Query()
}
func TestBrowser(t *testing.T) {
	i := issuer.New()
	defer i.Close()
	i.Callback = "http://127.0.0.1/callback"
	p, e := oidc.New(oidc.Options{Issuer: i.Server.URL, ClientID: "client", ClientSecret: "secret", RedirectURL: i.Callback, AllowLocalhost: true, Scopes: []string{"profile", "email", "openid"}})
	if e != nil {
		t.Fatal(e)
	}
	if p.Name() != "oidc" || p.FlowID() == "" {
		t.Fatal("identity")
	}
	authtest.Browser(t, p, callback, auth.Key{Provider: "oidc", Issuer: i.Server.URL, Subject: "permanent-subject"})
}
func TestTokenValidation(t *testing.T) {
	i := issuer.New()
	defer i.Close()
	i.Callback = "http://127.0.0.1/callback"
	for _, mode := range []string{"", "signature", "issuer", "audience", "expired", "nonce", "subject", "future", "old", "missing-token", "tenant", "azp", "multi-audience", "invalid-claim", "mixup"} {
		t.Run(mode, func(t *testing.T) {
			i.Mode = mode
			i.Claims = map[string]any{"email": "email@example.test", "email_verified": true, "name": "Test", "preferred_username": "mutable", "picture": "https://example.test/image"}
			o := oidc.Options{Issuer: i.Server.URL, ClientID: "client", ClientSecret: "secret", RedirectURL: i.Callback, AllowLocalhost: true}
			switch mode {
			case "tenant":
				o.AllowedTenants = []string{"allowed"}
				i.Claims["tid"] = "wrong"
			case "azp":
				i.Claims["azp"] = "wrong"
			case "multi-audience":
				i.Claims["aud"] = []string{"client", "other"}
			case "invalid-claim":
				i.Claims["email"] = 12
			}
			p, e := oidc.New(o)
			if e != nil {
				t.Fatal(e)
			}
			tx := auth.Transaction{State: auth.Random(), Verifier: auth.Random(), Nonce: auth.Random()}
			q := callback(t, p.AuthorizationURL(tx))
			if mode == "mixup" {
				q.Set("iss", "https://wrong.example")
			}
			c, e := p.Exchange(context.Background(), tx, q)
			if mode == "" {
				if e != nil || c.Profile.Email != "email@example.test" || !c.Profile.EmailVerified {
					t.Fatal(e)
				}
				return
			}
			if !errors.Is(e, auth.ErrToken) {
				t.Fatalf("expected rejection: %v", e)
			}
		})
	}
}
func TestConfiguration(t *testing.T) {
	for _, o := range []oidc.Options{{}, {Issuer: "http://remote.example", ClientID: "client", ClientSecret: "secret", RedirectURL: "https://app.example/cb"}, {Issuer: "https://issuer.example", ClientID: "client", RedirectURL: "https://app.example/cb"}} {
		if _, e := oidc.New(o); !errors.Is(e, auth.ErrConfiguration) {
			t.Fatal(e)
		}
	}
	i := issuer.New()
	u := i.Server.URL
	i.Close()
	if _, e := oidc.New(oidc.Options{Issuer: u, ClientID: "client", ClientSecret: "secret", RedirectURL: "http://localhost/cb", AllowLocalhost: true}); !errors.Is(e, auth.ErrUnavailable) {
		t.Fatal(e)
	}
}
func TestExchangeFailure(t *testing.T) {
	i := issuer.New()
	defer i.Close()
	p, e := oidc.New(oidc.Options{Issuer: i.Server.URL, ClientID: "client", ClientSecret: "secret", RedirectURL: "http://localhost/cb", AllowLocalhost: true})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = p.Exchange(context.Background(), auth.Transaction{}, url.Values{"code": {"bad"}}); !errors.Is(e, auth.ErrUnavailable) {
		t.Fatal(e)
	}
}

func TestDiscoveryValidation(t *testing.T) {
	for _, mode := range []string{"auth", "token", "keys", "scope", "tenant"} {
		t.Run(mode, func(t *testing.T) {
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				metadata := map[string]any{"issuer": server.URL, "authorization_endpoint": server.URL + "/authorize", "token_endpoint": server.URL + "/token", "jwks_uri": server.URL + "/keys"}
				switch mode {
				case "auth":
					metadata["authorization_endpoint"] = "http://untrusted.example"
				case "token":
					metadata["token_endpoint"] = "http://untrusted.example"
				case "keys":
					metadata["jwks_uri"] = "http://untrusted.example"
				}
				json.NewEncoder(w).Encode(metadata)
			}))
			defer server.Close()
			o := oidc.Options{Issuer: server.URL, ClientID: "client", ClientSecret: "secret", RedirectURL: "http://localhost/cb", AllowLocalhost: true}
			if mode == "scope" {
				o.Scopes = []string{""}
			}
			if mode == "tenant" {
				o.AllowedTenants = []string{""}
			}
			if _, e := oidc.New(o); !errors.Is(e, auth.ErrConfiguration) {
				t.Fatal(e)
			}
		})
	}
}
