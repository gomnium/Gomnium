# Frontend routes and role grants

A plugin declares the component ID and its required application permission in Go. A Vue plugin can supply a component and optional layout under the same ID.

```go
application.Page{ID: "roster", Title: "Roster", Permission: "employees:read", Grid: "employees"}
```

```ts
pages: {
  roster: {
    view: defineAsyncComponent(() => import('./Roster.vue')),
    layout: DirectoryLayout
  }
}
```

Administration → Routes lets an administrator change a built-in page URL. Built-in pages appear automatically with their provider. Their paths start with the owning application's ID. The backend persists the mapping and assigns a stable page grant. Roles → Routes → Frontend pages controls that grant independently for each URL. A user also needs the component's required permission. Backend endpoints retain their own guards.

New custom routes start without grants or menu entries. Navigation can place a shortcut to a route in its application's drawer. Built-in pages copy direct grants from the component permission once, during first registration. An existing installation can grant route editing through the secure endpoint `PUT /api/administration/frontend-routes`.

For a standalone page, place its Vue component under Skeleton’s `frontend/pages/`. TypeScript pages use the suffix `.page.ts` and default-export a Vue component. Subdirectories are supported. In **Routes → Add frontend route**, enter the name, component file relative to `frontend/` (for example `pages/About.vue`), and a URL such as `/pages/about`. The route appears with the origin **Custom**. Save to register the route in PostgreSQL, then grant it in **Roles → Frontend routes**. Bundling a file alone creates no route or role grant. Deploy the frontend build containing a new file before registering it in production.
