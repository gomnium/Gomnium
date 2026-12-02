# RBAC Router adapter

`github.com/gomnium/gomnium/auth/middleware/rbac` exposes
`New(*rbac.Authorizer)` and `Adapter.Require`, `RequireAll`, `RequireAny`.

```go
permissions, err := authorization.New(authorizer)
if err != nil { return err }
err = secureGroup.GET("/shipments", handler, router.RouteOptions{
    Middleware: []router.Middleware{permissions.Require("shipments:read")},
})
```

Import this package as `authorization`. Authentication middleware must run before
the existing Secure guard, and the requirement runs in route middleware after
that guard. Public routes, early group/global placement and mismatched identities
deny. Unknown/insufficient permissions return 403, invalid authentication 401,
and operational/configuration failures a safe 500. Responses retain no-store.

See the complete [Router integration guide](../../rbac/README.md#router-authorization-middleware) and
[authorization API](../../rbac/README.md). No Router core or second matcher is added.
