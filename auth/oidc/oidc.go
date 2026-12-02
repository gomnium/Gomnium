// Package oidc implements verified OpenID Connect authorization-code login.
package oidc

import (
	"context"
	"crypto/subtle"
	"net/http"
	"net/url"
	"slices"
	"time"

	core "github.com/coreos/go-oidc/v3/oidc"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/internal/flow"
	"golang.org/x/oauth2"
)

// Name is the canonical Registry mechanism namespace.
const Name = "oidc"

// Options trust only operator-controlled URLs. Discovery occurs explicitly at
// construction with Timeout, never during import. Issuer is exact, tenant-specific
// for Entra. AllowedTenants additionally constrains tid; issuer+sub remains key.
type Options struct {
	Issuer, ClientID, ClientSecret, RedirectURL string
	Scopes                                      []string
	AllowedTenants                              []string
	HTTPClient                                  *http.Client
	AllowLocalhost                              bool
}

// Provider is a trusted OIDC client with immutable validated configuration.
// Construct with New; methods may be called concurrently.
type Provider struct {
	config   oauth2.Config
	verifier *core.IDTokenVerifier
	client   *http.Client
	issuer   string
	tenants  []string
}

func init() { auth.MustRegister(Name, func(o Options) (auth.Provider, error) { return New(o) }, nil) }

// New validates and copies provider configuration; imports never construct it.
func New(o Options) (*Provider, error) {
	if !flow.URL(o.Issuer, o.AllowLocalhost) || !flow.URL(o.RedirectURL, o.AllowLocalhost) || o.ClientID == "" || o.ClientSecret == "" {
		return nil, auth.ErrConfiguration
	}
	client := flow.Client(o.HTTPClient)
	ctx, cancel := context.WithTimeout(context.Background(), client.Timeout)
	defer cancel()
	ctx = core.ClientContext(ctx, client)
	p, err := core.NewProvider(ctx, o.Issuer)
	if err != nil {
		return nil, auth.ErrUnavailable
	}
	endpoint := p.Endpoint()
	if !flow.URL(endpoint.AuthURL, o.AllowLocalhost) || !flow.URL(endpoint.TokenURL, o.AllowLocalhost) {
		return nil, auth.ErrConfiguration
	}
	var metadata struct {
		JWKS string   `json:"jwks_uri"`
		PKCE []string `json:"code_challenge_methods_supported"`
	}
	if p.Claims(&metadata) != nil || !flow.URL(metadata.JWKS, o.AllowLocalhost) {
		return nil, auth.ErrConfiguration
	}
	// Some established providers omit PKCE discovery metadata. S256 is still
	// always sent and enforced by the configured authorization server contract.
	scopes := []string{core.ScopeOpenID}
	for _, scope := range o.Scopes {
		if scope == "" {
			return nil, auth.ErrConfiguration
		}
		if !slices.Contains(scopes, scope) {
			scopes = append(scopes, scope)
		}
	}
	for _, tenant := range o.AllowedTenants {
		if tenant == "" {
			return nil, auth.ErrConfiguration
		}
	}
	// VerifierContext deliberately outlives constructor context for future JWKS
	// fetches; the client imposes a deadline on every network request.
	verifier := p.VerifierContext(core.ClientContext(context.Background(), client), &core.Config{ClientID: o.ClientID, SupportedSigningAlgs: []string{core.RS256, core.ES256, core.PS256}})
	return &Provider{config: oauth2.Config{ClientID: o.ClientID, ClientSecret: o.ClientSecret, RedirectURL: o.RedirectURL, Scopes: scopes, Endpoint: endpoint}, verifier: verifier, client: client, issuer: o.Issuer, tenants: slices.Clone(o.AllowedTenants)}, nil
}
func (*Provider) Name() string { return Name }
func (p *Provider) FlowID() string {
	return flow.Scope(Name+":"+p.issuer, p.config.ClientID, p.config.RedirectURL)
}
func (p *Provider) AuthorizationURL(t auth.Transaction) string {
	return p.config.AuthCodeURL(t.State, oauth2.S256ChallengeOption(t.Verifier), core.Nonce(t.Nonce))
}
func (p *Provider) Exchange(ctx context.Context, t auth.Transaction, q url.Values) (auth.Claims, error) {
	if iss := q.Get("iss"); iss != "" && iss != p.issuer {
		return auth.Claims{}, auth.ErrToken
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, p.client)
	token, err := p.config.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(t.Verifier))
	if err != nil {
		return auth.Claims{}, auth.ErrUnavailable
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok || len(raw) > 64*1024 {
		return auth.Claims{}, auth.ErrToken
	}
	id, err := p.verifier.Verify(ctx, raw)
	if err != nil {
		return auth.Claims{}, auth.ErrToken
	}
	if subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(t.Nonce)) != 1 || id.Subject == "" || id.Issuer != p.issuer || id.IssuedAt.IsZero() || id.IssuedAt.After(time.Now().Add(time.Minute)) || time.Since(id.IssuedAt) > 10*time.Minute {
		return auth.Claims{}, auth.ErrToken
	}
	var c struct {
		Email    string `json:"email"`
		Verified bool   `json:"email_verified"`
		Name     string `json:"name"`
		Username string `json:"preferred_username"`
		Picture  string `json:"picture"`
		Tenant   string `json:"tid"`
		AZP      string `json:"azp"`
	}
	if id.Claims(&c) != nil || len(p.tenants) > 0 && !slices.Contains(p.tenants, c.Tenant) || len(id.Audience) > 1 && c.AZP != p.config.ClientID || c.AZP != "" && c.AZP != p.config.ClientID {
		return auth.Claims{}, auth.ErrToken
	}
	v := auth.Claims{Key: auth.Key{Provider: Name, Issuer: id.Issuer, Subject: id.Subject}, Profile: auth.Profile{Email: c.Email, EmailVerified: c.Verified, DisplayName: c.Name, Username: c.Username, PictureURL: c.Picture}}
	if err = v.Validate(); err != nil {
		return auth.Claims{}, err
	}
	return v, nil
}
