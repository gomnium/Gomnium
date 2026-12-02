# OIDC Provider

`github.com/gomnium/gomnium/auth/oidc` uses [coreos/go-oidc](https://github.com/coreos/go-oidc) and [x/oauth2](https://pkg.go.dev/golang.org/x/oauth2) for Authorization Code Flow with PKCE S256 and ID-token verification.

## New

```go
p, err := oidc.New(oidc.Options{
    Issuer: "https://accounts.google.com",
    ClientID: clientID, ClientSecret: clientSecret,
    RedirectURL: "https://app.example/auth/google/callback",
    Scopes: []string{"email", "profile"},
})
```

This function body is compile-checked; credentials are supplied by the application. Construction explicitly fetches discovery, with bounded network work; imports only register factories. Discovery/auth/token/JWKS and callback URLs must be trusted absolute HTTPS URLs without credentials, query or fragment. Never populate issuer/client/callback configuration from incoming request parameters.

| Field | Type | Default | Meaning / validation |
| --- | --- | --- | --- |
| Issuer | string | required | Exact trusted issuer; Entra must be tenant-specific |
| ClientID, ClientSecret | string | required | Confidential web client credentials |
| RedirectURL | string | required | Exact registered callback URL |
| Scopes | []string | `openid` | Additional nonempty scopes, copied and deduplicated |
| AllowedTenants | []string | none | Optional exact `tid` allowlist in addition to exact issuer |
| HTTPClient | *http.Client | standard transport | Copied; 10-second default, maximum 15 seconds; redirects denied |
| AllowLocalhost | bool | false | HTTP permitted only for literal localhost/127.0.0.1/::1 URLs |

Responses are limited to 1 MiB. ID tokens are additionally limited to 64 KiB. Transport/client configuration is trusted application code and must validate TLS normally. Private PKI belongs in trusted root pools, not verification bypasses.

## AuthorizationURL and Exchange

Applications normally call Service `Begin`/`Complete`, which supply server-side state, PKCE verifier and nonce. The low-level provider does not own state consumption or create sessions. Never wire `Exchange` directly to an unbound public callback.

Token signatures use go-oidc with RS256/ES256/PS256. Issuer, client audience and expiration remain mandatory; the provider additionally checks exact issuer, subject, nonce, issuance time (at most 10 minutes old, at most one minute ahead), authorized party for multiple audiences, and configured tenant restrictions. No skip-verification flags exist. An optional callback `iss` must match. `email`, `email_verified`, `name`, `preferred_username` and `picture` are bounded optional metadata. Issuer + `sub` is always the identity key, including Microsoft.

S256 is always sent; deployed authorization servers must support and enforce it. Some established providers omit PKCE discovery metadata, so omission is not itself rejected. No refresh/offline scope or access-token persistence is requested. External access/refresh tokens are discarded after verification; they are never Gomnium sessions.

Separate callback paths per provider configuration prevent mix-up and simplify routing. Successful verification does not imply account approval. AD FS works only where standards-compatible discovery, PKCE and signing validation succeed; no insecure compatibility switches are provided.

[OAuth flow](../README.md#oauth-and-oidc) · [Google](../README.md#google-oidc) · [Microsoft](../README.md#microsoft-entra-id-and-ad-fs)
