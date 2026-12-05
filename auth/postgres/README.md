# PostgreSQL authentication services

Use this package when the same PostgreSQL pool backs local accounts, browser sessions, role-based access control and API keys. The host chooses its management permission, origin and inactivity default. It keeps ownership of the database and scheduler.

```go
runtime, err := postgres.New(db, postgres.Options{
    Origin: "https://app.example.test",
    ManagementPermission: "teams:manage",
    InactivityDays: 90,
})
if err != nil {
    return err
}
if err = runtime.Protect(app.Router()); err != nil {
    return err
}
if cfg.Scheduler.Enabled {
    if err = runtime.RegisterMaintenance(app.RegisterJob); err != nil {
        return err
    }
}
```

Call each setup operation once, between server initialization and startup. The runtime uses one browser session manager per router. Only explicitly tagged secure routes admit API keys. The host owns HTTP handlers, sign-in policy and the choice of session endpoints to seed. After mounting, supply the application permission definitions and `app.PermissionReferences()` to `runtime.PolicyStore.RegisterDefinitions`. Register endpoints separately with `RegisterEndpoints`.

The maintenance jobs prune API usage daily, enforce account inactivity hourly and remove up to 1,000 expired sessions each hour. If you manage your own schedules, wire `APIKeys.PruneUsage`, `AccountAdmin.EnforceInactivity` and `Sessions.Cleanup` individually. Expired sessions are unreadable even before physical removal.

## Migrations and the first operator

Pass `Histories()` to `migrate.NewPlan` alongside the other histories you need. Apply the resulting plan explicitly with `Up` before serving. Use `CheckReady` for startup and readiness checks. These operations retain the original migration ledgers.

A trusted provisioning command can call `runtime.BootstrapLocal(ctx, credentials, role)` once. It checks the policy, creates or verifies the local account and grants only the selected management permission. The policy store rechecks eligibility under an exclusive lock. If provisioning fails partway through, an unprivileged account may remain. Reuse the same credentials on retry. Never invoke provisioning from a sign-in handler. A later call on an initialized policy fails before creating another user.
