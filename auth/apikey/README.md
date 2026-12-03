# Service accounts and API keys

The PostgreSQL store provides machine identities for scheduled imports and other integrations. Human users can authenticate through any Gomnium Auth provider. API keys use the same application RBAC roles, route guards and field permissions.

Apply the store's migration after the Auth and RBAC migrations. Construct the store with the shared database, RBAC store, authorizer and policy-management permission. The Administration plugin consumes its grid and management methods.

Register the session and API-key middleware through the router's matched middleware hook. Enable machine authentication only on the business API groups intended to accept it.

```go
router.UseMatched(authenticationAdapter.BrowserOrAPIKeys(browser.Middleware, keyStore))
group, err := router.SecureGroup("/api/inventory", gomniumrouter.GroupOptions{
    Tags: []string{authentication.APIKeyAccess},
})
```

Add the usual authorization middleware to each action. Send credentials in the Authorization header using the Bearer scheme over HTTPS. The middleware rejects requests that combine an API key with a browser cookie. Machine calls do not establish browser sessions.

Issuance and rotation return a random 256-bit secret once. Only a SHA-256 digest is persisted. Each service account has one current secret, a lifetime of 1–365 days, and a configurable limit of 1–10,000 requests per UTC calendar minute. Rate-limited calls return HTTP 429 with Retry-After. Rotation leaves the active quota bucket intact. Revocation invalidates the key and its authentication receipt.

Statistics aggregate recognized calls by account, UTC date, method and registered route template. Totals include calls that later fail route authorization and calls refused by the limiter. Unknown credentials and calls to browser-only routes do not create an account metric. The report covers 30 UTC calendar days. Schedule PruneUsage to remove old buckets from dormant accounts.
