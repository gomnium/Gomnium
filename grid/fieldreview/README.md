# Role-specific required fields

A host can enforce persisted requirements without installing an administration interface. The optional `grid/fieldreview/postgres` provider uses the host's RBAC database. Install its `Migrations` after RBAC and attach its resolver during route assembly.

```go
app.SetFieldRequirements(postgres.Resolver(db))
```

The server attaches it to registered grids. Each grid declares which inputs can be required. At write time, obtain `RoleRequirements` and call `grid.ValidateRequired` on the final record, including relation assignments. Requirements accumulate across assigned roles and their ancestors. Rules for obsolete field revisions are ignored. Propagate resolver errors and reject the write when the rules cannot be read.

The role editor can use `Rules.Valid` and `Effective` to validate and preview decisions. The grid's access policy remains authoritative for authorization. Existing installations retain the same `gomnium_field_reviews` table, migration files and revision ledger.
