# GitHub Authentication

`github.com/gomnium/gomnium/auth/github` uses x/oauth2 code exchange, PKCE S256 and GitHub's authenticated `/user` API. The stable subject is the positive decimal numeric ID, scoped to the trusted GitHub instance. Login names and email addresses are mutable metadata.

## New

```go
p, err := github.New(github.Options{
    ClientID: clientID, ClientSecret: clientSecret,
    RedirectURL: "https://app.example/auth/github/callback",
    VerifiedEmail: true,
})
```

This function body is compile-checked. Use Service `Begin`/`Complete` for browser binding and replay rejection; direct provider Exchange is not an HTTP callback handler.

| Field | Type | Default | Meaning / validation |
| --- | --- | --- | --- |
| ClientID, ClientSecret | string | required | Application-owned confidential OAuth app |
| RedirectURL | string | required | Exact trusted HTTPS callback, no query/fragment |
| Instance | string | `https://github.com` | Trusted OAuth origin, trailing slash removed |
| APIURL | string | `https://api.github.com` | Trusted API root; Enterprise requires both URLs explicitly |
| VerifiedEmail | bool | false | Opt in to `user:email` and `/user/emails` |
| HTTPClient | *http.Client | standard | Copied; default 10 seconds, maximum 15; redirects denied |
| AllowLocalhost | bool | false | Literal loopback HTTP test/development exception |

Enterprise examples set `Instance: "https://github.company.example"` and `APIURL: "https://github.company.example/api/v3"`. These values must come from operator configuration, never the browser. Enterprise must support S256; there is no downgrade switch. Public GitHub supports PKCE for OAuth apps; see [GitHub's flow documentation](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/authorizing-oauth-apps).

## Email and failures

Without `VerifiedEmail`, public email is recorded as unverified, or empty when private. With permission, verified email retrieval prefers a verified primary address, otherwise the first verified address. Unverified addresses are never elevated to verified status. Missing email is valid. Email API errors fail the attempted login safely; no implicit permission expansion, retry loop or invented email occurs.

HTTP calls have timeouts and 1 MiB response limits, reject malformed/trailing JSON, nonpositive IDs, redirects, token-exchange failures and non-200 API responses (including rate limits). Rate limit details/tokens are not exposed to clients. Apply bounded retry/backoff at the application boundary; don't retry spent callbacks. Access tokens are discarded and never used as application sessions.

[Auth overview](../README.md) · [Account linking](../README.md#account-linking)
