package auth_test

import (
	"context"
	"net/http"

	"github.com/alexedwards/scs/v2"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/github"
	"github.com/gomnium/gomnium/auth/ldap"
	"github.com/gomnium/gomnium/auth/local"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	"github.com/gomnium/gomnium/auth/oidc"
	"github.com/gomnium/gomnium/auth/session"
	"github.com/gomnium/gomnium/router"
)

// Examples compile; network constructors are not run without application config.
func Example_local() {
	run := func(ctx context.Context, store auth.CredentialStore, password string) error {
		p, err := local.New(local.Options{Store: store})
		if err != nil {
			return err
		}
		hash, err := p.Hash(ctx, password)
		if err != nil {
			return err
		}
		_ = hash
		return nil
	}
	_ = run
}
func Example_google() {
	clientID, clientSecret := "supplied by configuration", "supplied by secret store"
	_, _ = oidc.New(oidc.Options{Issuer: "https://accounts.google.com", ClientID: clientID, ClientSecret: clientSecret, RedirectURL: "https://app.example/auth/google/callback", Scopes: []string{"email", "profile"}})
}
func Example_microsoft() {
	tenantID, clientID, clientSecret := "configured tenant", "configured client", "secret store"
	_, _ = oidc.New(oidc.Options{Issuer: "https://login.microsoftonline.com/" + tenantID + "/v2.0", ClientID: clientID, ClientSecret: clientSecret, RedirectURL: "https://app.example/auth/microsoft/callback", AllowedTenants: []string{tenantID}, Scopes: []string{"profile", "email"}})
}
func Example_github() {
	_, _ = github.New(github.Options{ClientID: "configured client", ClientSecret: "secret store", RedirectURL: "https://app.example/auth/github/callback", VerifiedEmail: true})
}
func Example_activeDirectory() {
	_, _ = ldap.New(ldap.Options{URL: "ldaps://dc.company.example:636", Directory: "company-ad", BaseDN: "ou=People,dc=company,dc=example", BindDN: "cn=auth-reader,ou=Services,dc=company,dc=example", BindPassword: "supplied by secret store", ActiveDirectory: true})
}
func Example_linking() {
	run := func(r *http.Request, service *auth.Service, sessions *session.Manager, p auth.BrowserProvider) error {
		current, ok := authentication.From(r)
		if !ok {
			return auth.ErrCredentials
		}
		raw, err := service.BeginLink(r.Context(), p, sessions.Binding(r.Context()), current)
		_ = raw
		return err
	}
	_ = run
}
func Example_emailChange() {
	run := func(ctx context.Context, service *auth.Service, p auth.CredentialProvider, c auth.Credentials) error {
		principal, err := service.Authenticate(ctx, p, c)
		if err != nil {
			return err
		}
		_ = principal.User().ID                // stable even when provider email changed
		_ = principal.Identity().Profile.Email // provider metadata, not application contact
		return nil
	}
	_ = run
}
func Example_sessions() {
	run := func(manager *scs.SessionManager) (*session.Manager, error) {
		return session.New(session.Options{Manager: manager, Origin: "https://app.example"})
	}
	_ = run
}
func Example_router() {
	run := func(r *router.Router, service *auth.Service, sessions *session.Manager) error {
		adapter, err := authentication.New(service, sessions)
		if err != nil {
			return err
		}
		if err = r.SetGuard(adapter); err != nil {
			return err
		}
		if err = r.Use(adapter.Middleware); err != nil {
			return err
		}
		err = r.AddSecureRoute("GET", "/api/v1/profile", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			principal, ok := authentication.From(req)
			if !ok {
				http.Error(w, "Unauthorized", 401)
				return
			}
			_, _ = w.Write([]byte(principal.User().ID))
		}), router.RouteOptions{})
		if err != nil {
			return err
		}
		handler, err := r.Finalize()
		if err != nil {
			return err
		}
		_ = sessions.Middleware(handler)
		return nil
	}
	_ = run
}

// companyOptions delegates verification to trusted application code; it must
// verify the real mechanism and return an immutable staff ID, never client claims.
type companyOptions struct {
	Verify func(context.Context, auth.Credentials) (string, error)
	Issuer string
}
type companyProvider struct{ options companyOptions }

func (*companyProvider) Name() string { return "company" }
func (p *companyProvider) Verify(ctx context.Context, c auth.Credentials) (auth.Claims, error) {
	id, err := p.options.Verify(ctx, c)
	if err != nil {
		return auth.Claims{}, auth.ErrCredentials
	}
	claims := auth.Claims{Key: auth.Key{Provider: "company", Issuer: p.options.Issuer, Subject: id}}
	if err = claims.Validate(); err != nil {
		return auth.Claims{}, err
	}
	return claims, nil
}
func Example_customProvider() {
	register := func() {
		auth.MustRegister("company", func(o companyOptions) (auth.Provider, error) {
			if o.Verify == nil || o.Issuer == "" {
				return nil, auth.ErrConfiguration
			}
			return &companyProvider{options: o}, nil
		}, nil)
	}
	_ = register // Put registration in the real provider's init, not this example.
}

func Example_service() {
	run := func(ctx context.Context, store interface {
		auth.UserStore
		auth.CredentialStore
	}, sessions *session.Manager, login, password string) error {
		service, err := auth.NewService(auth.Options{Store: store})
		if err != nil {
			return err
		}
		p, err := auth.New("local", local.Options{Store: store})
		if err != nil {
			return err
		}
		principal, err := service.Authenticate(ctx, p.(auth.CredentialProvider), auth.Credentials{Identifier: login, Password: password})
		if err != nil {
			return err
		}
		return sessions.Establish(ctx, principal)
	}
	_ = run
}

func Example_publicAuthenticationCaching() {
	register := func(r *router.Router, localLogin http.Handler) error {
		return r.AddPublicRoute("POST", "/auth/local/login", session.NoStore(localLogin), router.RouteOptions{})
	}
	_ = register
}
