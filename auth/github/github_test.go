package github_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/authtest"
	"github.com/gomnium/gomnium/auth/github"
	"github.com/gomnium/gomnium/auth/internal/testing/memstore"
)

func TestFlow(t *testing.T) {
	mode := ""
	username := "old"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/login/oauth/access_token":
			r.ParseForm()
			if r.Form.Get("code_verifier") == "" {
				t.Error("PKCE")
			}
			if mode == "exchange" {
				http.Error(w, "unavailable", 503)
				return
			}
			w.Write([]byte(`{"access_token":"safe-test-token","token_type":"Bearer"}`))
		case "/user":
			if r.Header.Get("Authorization") != "Bearer safe-test-token" {
				t.Error("bearer")
			}
			switch mode {
			case "rate":
				w.WriteHeader(429)
				return
			case "json":
				w.Write([]byte(`{`))
				return
			case "trailing":
				w.Write([]byte(`{} {}`))
				return
			case "id":
				w.Write([]byte(`{"id":0}`))
				return
			case "large":
				w.Write([]byte(strings.Repeat("a", (1<<20)+5)))
				return
			}
			w.Write([]byte(`{"id":42,"login":"` + username + `","name":"Name","email":null}`))
		case "/user/emails":
			if mode == "emails" {
				http.Error(w, "missing scope", 403)
				return
			}
			w.Write([]byte(`[{"email":"unverified@example.test","verified":false,"primary":true},{"email":"verified@example.test","verified":true,"primary":false},{"email":"primary@example.test","verified":true,"primary":true}]`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	newProvider := func(emails bool) *github.Provider {
		t.Helper()
		p, e := github.New(github.Options{ClientID: "client", ClientSecret: "secret", RedirectURL: "http://localhost/cb", Instance: server.URL, APIURL: server.URL, AllowLocalhost: true, VerifiedEmail: emails})
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	p := newProvider(true)
	tx := auth.Transaction{State: auth.Random(), Verifier: auth.Random()}
	u, _ := url.Parse(p.AuthorizationURL(tx))
	if u.Query().Get("state") != tx.State || u.Query().Get("code_challenge_method") != "S256" || u.Query().Get("scope") != "user:email" || p.FlowID() == "" || p.Name() != "github" {
		t.Fatal("authorization")
	}
	q := url.Values{"code": {"test"}}
	first, e := p.Exchange(context.Background(), tx, q)
	if e != nil || first.Key.Subject != "42" || first.Key.Issuer != server.URL || !first.Profile.EmailVerified || first.Profile.Email != "primary@example.test" {
		t.Fatal(first, e)
	}
	username = "new"
	second, e := p.Exchange(context.Background(), tx, q)
	if e != nil || second.Key != first.Key {
		t.Fatal("unstable ID")
	}
	private := newProvider(false)
	c, e := private.Exchange(context.Background(), tx, q)
	if e != nil || c.Profile.Email != "" || c.Profile.EmailVerified {
		t.Fatal("private email", e)
	}
	for _, m := range []string{"exchange", "rate", "json", "trailing", "id", "large", "emails"} {
		mode = m
		if _, e := p.Exchange(context.Background(), tx, q); e == nil {
			t.Fatal(m)
		}
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = p.Exchange(cancelled, tx, q); e == nil {
		t.Fatal("cancel")
	}
}
func TestOptions(t *testing.T) {
	for _, o := range []github.Options{{}, {ClientID: "c", ClientSecret: "s", RedirectURL: "http://remote.example/cb"}, {ClientID: "c", ClientSecret: "s", RedirectURL: "https://app.example/cb", Instance: "https://enterprise.example"}} {
		if _, e := github.New(o); !errors.Is(e, auth.ErrConfiguration) {
			t.Fatal(e)
		}
	}
	if _, e := github.New(github.Options{ClientID: "c", ClientSecret: "s", RedirectURL: "https://app.example/cb", HTTPClient: &http.Client{Timeout: time.Hour}}); e != nil {
		t.Fatal(e)
	}
}

func TestBrowserContract(t *testing.T) {
	codes := map[string]string{}
	var mutex sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/login/oauth/authorize":
			q := r.URL.Query()
			if q.Get("code_challenge_method") != "S256" {
				http.Error(w, "invalid request", 400)
				return
			}
			code := auth.Random()
			mutex.Lock()
			codes[code] = q.Get("code_challenge")
			mutex.Unlock()
			callback, _ := url.Parse("http://localhost/callback")
			values := callback.Query()
			values.Set("state", q.Get("state"))
			values.Set("code", code)
			callback.RawQuery = values.Encode()
			http.Redirect(w, r, callback.String(), 302)
		case "/login/oauth/access_token":
			r.ParseForm()
			mutex.Lock()
			challenge, exists := codes[r.Form.Get("code")]
			delete(codes, r.Form.Get("code"))
			mutex.Unlock()
			sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if !exists || challenge != base64.RawURLEncoding.EncodeToString(sum[:]) {
				http.Error(w, "invalid grant", 400)
				return
			}
			w.Write([]byte(`{"access_token":"test-token","token_type":"Bearer"}`))
		case "/user":
			w.Write([]byte(`{"id":123,"login":"mutable"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	p, e := auth.New("GITHUB", github.Options{ClientID: "client", ClientSecret: "secret", RedirectURL: "http://localhost/callback", Instance: server.URL, APIURL: server.URL, AllowLocalhost: true})
	if e != nil {
		t.Fatal(e)
	}
	browser := p.(auth.BrowserProvider)
	callback := func(t *testing.T, raw string) url.Values {
		client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, e := client.Get(raw)
		if e != nil {
			t.Fatal(e)
		}
		resp.Body.Close()
		if resp.StatusCode != 302 {
			t.Fatal("authorization", resp.StatusCode)
		}
		callback, _ := url.Parse(resp.Header.Get("Location"))
		return callback.Query()
	}
	key := auth.Key{Provider: "github", Issuer: server.URL, Subject: "123"}
	authtest.Browser(t, browser, callback, key)
	store := memstore.New()
	store.Add("42", "demo", "test-only-unused-hash")
	tx, _ := auth.NewMemoryTransactions(4)
	service, _ := auth.NewService(auth.Options{Store: store, Transactions: tx})
	current, e := service.Resume(context.Background(), auth.SessionRecord{UserID: "42", Key: auth.Key{Provider: "local", Issuer: "local", Subject: "42"}, AuthenticatedAt: time.Now()})
	if e != nil {
		t.Fatal(e)
	}
	binding := auth.Random()
	raw, e := service.BeginLink(context.Background(), browser, binding, current)
	if e != nil {
		t.Fatal(e)
	}
	linked, e := service.Complete(context.Background(), browser, binding, callback(t, raw), current)
	if e != nil || linked.User().ID != "42" {
		t.Fatal("GitHub linking", e)
	}
	user, e := store.Find(context.Background(), key)
	if e != nil || user.ID != "42" {
		t.Fatal("GitHub owner", e)
	}

}
