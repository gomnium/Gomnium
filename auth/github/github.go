// Package github implements GitHub OAuth login with numeric account identities.
package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/internal/flow"
	"golang.org/x/oauth2"
)

// Name is the canonical Registry mechanism namespace.
const Name = "github"

// Instance and APIURL are trusted configuration, never request parameters. Empty
// values select github.com/api.github.com. Enterprise requires both explicitly.
type Options struct {
	ClientID, ClientSecret, RedirectURL, Instance, APIURL string
	VerifiedEmail                                         bool
	HTTPClient                                            *http.Client
	AllowLocalhost                                        bool
}

// Provider is a trusted GitHub OAuth and authenticated-user client.
// Construct with New; methods may be called concurrently.
type Provider struct {
	config        oauth2.Config
	instance, api string
	emails        bool
	client        *http.Client
}

func init() { auth.MustRegister(Name, func(o Options) (auth.Provider, error) { return New(o) }, nil) }

// New validates and copies provider configuration; imports never construct it.
func New(o Options) (*Provider, error) {
	if o.Instance == "" && o.APIURL == "" {
		o.Instance = "https://github.com"
		o.APIURL = "https://api.github.com"
	}
	if !flow.URL(o.Instance, o.AllowLocalhost) || !flow.URL(o.APIURL, o.AllowLocalhost) || !flow.URL(o.RedirectURL, o.AllowLocalhost) || o.ClientID == "" || o.ClientSecret == "" {
		return nil, auth.ErrConfiguration
	}
	o.Instance = strings.TrimRight(o.Instance, "/")
	o.APIURL = strings.TrimRight(o.APIURL, "/")
	scopes := []string{}
	if o.VerifiedEmail {
		scopes = []string{"user:email"}
	}
	return &Provider{config: oauth2.Config{ClientID: o.ClientID, ClientSecret: o.ClientSecret, RedirectURL: o.RedirectURL, Scopes: scopes, Endpoint: oauth2.Endpoint{AuthURL: o.Instance + "/login/oauth/authorize", TokenURL: o.Instance + "/login/oauth/access_token", AuthStyle: oauth2.AuthStyleInParams}}, instance: o.Instance, api: o.APIURL, emails: o.VerifiedEmail, client: flow.Client(o.HTTPClient)}, nil
}
func (*Provider) Name() string { return Name }
func (p *Provider) FlowID() string {
	return flow.Scope(Name+":"+p.instance, p.config.ClientID, p.config.RedirectURL)
}
func (p *Provider) AuthorizationURL(t auth.Transaction) string {
	return p.config.AuthCodeURL(t.State, oauth2.S256ChallengeOption(t.Verifier))
}
func (p *Provider) get(ctx context.Context, token, path string, v any) error {
	req, e := http.NewRequestWithContext(ctx, "GET", p.api+path, nil)
	if e != nil {
		return auth.ErrInternal
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, e := p.client.Do(req)
	if e != nil {
		return auth.ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return auth.ErrUnavailable
	}
	d := json.NewDecoder(resp.Body)
	if d.Decode(v) != nil {
		return auth.ErrToken
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return auth.ErrToken
	}
	return nil
}
func (p *Provider) Exchange(ctx context.Context, t auth.Transaction, q url.Values) (auth.Claims, error) {
	ctx = context.WithValue(ctx, oauth2.HTTPClient, p.client)
	token, e := p.config.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(t.Verifier))
	if e != nil || token.AccessToken == "" {
		return auth.Claims{}, auth.ErrUnavailable
	}
	var user struct {
		ID     int64  `json:"id"`
		Login  string `json:"login"`
		Name   string `json:"name"`
		Email  string `json:"email"`
		Avatar string `json:"avatar_url"`
	}
	if e = p.get(ctx, token.AccessToken, "/user", &user); e != nil {
		return auth.Claims{}, e
	}
	if user.ID <= 0 {
		return auth.Claims{}, auth.ErrToken
	}
	profile := auth.Profile{Email: user.Email, DisplayName: user.Name, Username: user.Login, PictureURL: user.Avatar}
	if p.emails {
		var emails []struct {
			Email    string `json:"email"`
			Verified bool   `json:"verified"`
			Primary  bool   `json:"primary"`
		}
		if e = p.get(ctx, token.AccessToken, "/user/emails", &emails); e != nil {
			return auth.Claims{}, e
		}
		for _, email := range emails {
			if email.Verified && (profile.EmailVerified == false || email.Primary) {
				profile.Email = email.Email
				profile.EmailVerified = true
				if email.Primary {
					break
				}
			}
		}
	}
	v := auth.Claims{Key: auth.Key{Provider: Name, Issuer: p.instance, Subject: strconv.FormatInt(user.ID, 10)}, Profile: profile}
	if e = v.Validate(); e != nil {
		return auth.Claims{}, e
	}
	return v, nil
}
