// Package issuer supplies a local simulated OIDC server for tests and examples.
// It is NOT a production identity provider or authorization server.
package issuer

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/gomnium/gomnium/auth"
)

type Issuer struct {
	Server   *httptest.Server
	mu       sync.Mutex
	key      *rsa.PrivateKey
	codes    map[string]url.Values
	Callback string
	Claims   map[string]any
	Mode     string
}

func New() *Issuer {
	k, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		panic(e)
	}
	i := &Issuer{key: k, codes: map[string]url.Values{}}
	i.Server = httptest.NewServer(http.HandlerFunc(i.serve))
	return i
}
func (i *Issuer) Close() { i.Server.Close() }
func (i *Issuer) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		json.NewEncoder(w).Encode(map[string]any{"issuer": i.Server.URL, "authorization_endpoint": i.Server.URL + "/authorize", "token_endpoint": i.Server.URL + "/token", "jwks_uri": i.Server.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}, "code_challenge_methods_supported": []string{"S256"}})
	case "/keys":
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &i.key.PublicKey, KeyID: "test", Algorithm: "RS256", Use: "sig"}}})
	case "/authorize":
		q := r.URL.Query()
		if q.Get("redirect_uri") != i.Callback || q.Get("client_id") != "client" || q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" {
			http.Error(w, "bad request", 400)
			return
		}
		code := auth.Random()
		i.mu.Lock()
		i.codes[code] = q
		i.mu.Unlock()
		target, _ := url.Parse(i.Callback)
		v := target.Query()
		v.Set("code", code)
		v.Set("state", q.Get("state"))
		target.RawQuery = v.Encode()
		http.Redirect(w, r, target.String(), 302)
	case "/token":
		r.ParseForm()
		i.mu.Lock()
		q, ok := i.codes[r.Form.Get("code")]
		delete(i.codes, r.Form.Get("code"))
		i.mu.Unlock()
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if !ok || q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(sum[:]) || r.Form.Get("redirect_uri") != i.Callback {
			http.Error(w, "invalid grant", 400)
			return
		}
		now := time.Now()
		claims := map[string]any{"iss": i.Server.URL, "sub": "permanent-subject", "aud": "client", "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(), "nonce": q.Get("nonce")}
		for k, v := range i.Claims {
			claims[k] = v
		}
		switch i.Mode {
		case "issuer":
			claims["iss"] = "https://wrong.example"
		case "audience":
			claims["aud"] = "wrong"
		case "expired":
			claims["exp"] = now.Add(-time.Hour).Unix()
		case "nonce":
			claims["nonce"] = "wrong"
		case "subject":
			claims["sub"] = ""
		case "future":
			claims["iat"] = now.Add(time.Hour).Unix()
		case "old":
			claims["iat"] = now.Add(-time.Hour).Unix()
		}
		key := i.key
		if i.Mode == "signature" {
			key, _ = rsa.GenerateKey(rand.Reader, 2048)
		}
		signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "test"))
		b, _ := json.Marshal(claims)
		signed, _ := signer.Sign(b)
		token, _ := signed.CompactSerialize()
		if i.Mode == "missing-token" {
			json.NewEncoder(w).Encode(map[string]any{"access_token": "test-access", "token_type": "Bearer"})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"access_token": "test-access", "token_type": "Bearer", "id_token": token})
	default:
		http.NotFound(w, r)
	}
}
