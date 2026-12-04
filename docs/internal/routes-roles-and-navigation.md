# Routes, roles and navigation

**Maintainer handoff · 4 December 2026**

In Gomnium, **Routes** answers “what can I open or call?”, **Roles** answers “who has access?”, and **Navigation** answers “where does the link appear?”. A role can open an existing Dashboard page as soon as it has the necessary grants. An administrator only needs to create a route when adding a new destination.

## Follow one page from registration to the drawer

Directory declares Employees in its Go plugin. This is the actual page declaration, shown on its own.

```go
application.Page{
    ID:         "employees",
    Title:      "Employees",
    Permission: "employees:read",
    Grid:       "employees",
}
```

1. On startup, Gomnium collects pages from enabled plugins. Skeleton syncs new declarations into PostgreSQL. The Employees page gets a stable identity within Directory, an initial URL of `/directory/employees`, and its own page grant. On first registration, the sync copies direct role grants from `employees:read` to the new page grant. Subsequent startups preserve admin changes.
2. **Administration → Routes** shows **Employees · Frontend · Built-in**, with **Directory** as provider. A built-in page can have its title or URL edited. Its component binding is protected and the editor offers no deletion action. A grid is optional. Administration’s Dashboard is also a built-in page.
3. **Roles → Frontend routes** controls the page grant. At sign-in, `GET /api/auth/me` returns the browser session’s visible applications and pages. For a plugin page, the session needs the page grant and the plugin page’s required permission. API-key sessions receive empty page and application lists.
4. The Vue host resolves the page in its installed plugin. A plugin can map a page/component ID explicitly to a view and optional layout. Directory uses a shared resource view and passes it the selected page ID. The component filename itself does not establish this mapping.
5. The host builds the drawer from the saved navigation entries and session catalog. Clicking Employees puts its current URL in browser history. Reloading, Back and Forward resolve the URL against the current session’s pages. The grid then makes its own authorized API requests.

| Identifier | Employees example | Used by |
| --- | --- | --- |
| Application ID | `directory` | Plugin registry and first drawer |
| Local page ID | `employees` | Page declaration and view resolution |
| Navigation target | `directory/employees` | Stored shortcuts reference this stable key |
| Browser URL | `/directory/employees` | Address bar, bookmarks and history |
| Grid ID | `employees` | Schema, actions, exports and per-grid field configuration |

The target and URL look similar in this example. Changing the browser URL leaves the target and page grant intact.

## Add a custom frontend route

For a standalone Help page:

1. Create `skeleton/frontend/pages/support/Help.vue`. Subfolders are supported. A TypeScript page can use `.page.ts` and default-export a Vue component.
2. Run or deploy a frontend build containing the file. The Vue host prepares lazy imports for page files. Bundling a file creates no database entry or grant.
3. In **Administration → Routes → Add frontend route**, enter **Help**, component file `pages/support/Help.vue`, and URL `/pages/help`. The component path is relative to `skeleton/frontend/`. The URL is the address the user opens. Save is available once the form is valid and the current frontend build contains the file.
4. Grant the saved route in **Roles → Frontend routes**. Add a link under **Administration → Navigation** to place the page in a drawer. A user with the page grant can also open its URL directly. No Go controller, grid, extra application declaration, or hand-maintained JSON manifest is required.

The database table `gomnium_frontend_routes` stores the owning namespace, stable page ID, component reference, title, unique URL, grant key and built-in flag. Standalone pages use the internal namespace `_frontend` and URLs under `/pages/`. The create endpoint assigns a page ID and grant key. New custom routes start without role grants. The earlier bundled `about` example has a migration to the file reference `pages/About.vue`.

The Routes grid includes backend and frontend entries. Its **Type** quick filter selects between them. **Origin** distinguishes code-provided **Built-in** entries from **Custom** frontend records. The **Provider** column shows the owning application for plugin pages and backend endpoints registered during plugin mount or finish. For example, Administration owns the monitoring endpoints under `/api/settings`. Host endpoints registered outside a plugin have no plugin provider. To grant Dashboard or Employees, select the existing route in Roles. There is no second registration step.

## Register and grant a backend endpoint

A developer registers an HTTP method, path, handler and access policy on the Go router. For example, adding a secure `POST /api/auth/testing` handler and rebuilding puts that method and path into the live router catalog. **Routes** displays public and secure registrations. **Roles → Backend routes** offers the secure endpoints. Public routes have no endpoint grant to assign.

Use `router.RouteOptions{Description: "List registered jobs"}` to supply a description during registration. Controller-bound routes also expose their controller ID. If the developer omits a description, the binding falls back to action help, then the action label. The role editor’s **Description** column associates each description with its method and, where applicable, its grid operation. This describes what can be granted, so the text stays visible after revoking access.

The backend role grid groups methods under one path. The methods cell lets the administrator select several methods, then saves when the menu closes. **Allow all** and **Allow none** change the direct grants for that path. The inherited column identifies grants supplied by parent roles. At request time, the secure endpoint guard authenticates the caller and checks the matched endpoint grant. The handler’s declared permissions and business checks also apply.

### Grid-backed and gridless routes

A grid can register a wildcard such as `/employees/grid/{grid...}`. The operation and method distinguish schema, query and record actions. Trailing key/value pairs carry arguments such as `id/<value>`. Controller helpers such as `PathParamInt("id")` parse and validate typed arguments. The role editor groups the wildcard into one row while retaining the individual grant choices. Schema and record requests use the relevant view and its permitted fields.

Login, password reset and session revocation have their own handlers. A route can work without a grid. A frontend page can work without any corresponding API. Conversely, an API client can call an authorized backend endpoint without a frontend page.

| Role editor tab | What the administrator configures |
| --- | --- |
| Backend routes | Secure HTTP methods and grid operations, direct grants and inherited sources |
| Frontend routes | Saved browser destinations, page grants and inherited sources |
| Grids | Grids referenced by allowed backend endpoints, registered grid actions and exports, field visibility, create/edit access and required fields |
| Other permissions | Additional application capabilities, with descriptions supplied by their registrations |

Both route tabs use the shared Gomnium grid with pagination and column quick filters. Page visibility, endpoint access and field access answer different questions. For example, seeing an Employees link does not by itself authorize an employee update.

## Configure the navigation drawers

Open **Administration → Navigation** and choose an application or plugin drawer.
Drag a frontend route from the list into the drawer. To build a submenu, add a
group and drop links or other groups inside it. Selecting a group and clicking a
route also adds it as a child. Select an entry to change its label, icon or parent.
Headings and dividers can be placed between any siblings.

**Preview** lets you expand the draft using the same component as the live drawer.
Choose **Save** to apply the layout or **Discard changes** to return to the saved
layout. Route access is configured in Roles.

**Add drawer** creates a top-level drawer. Give it a name, choose a pictogram
and set its rail position. Smaller positions appear first. Existing drawers
default to position 100. **Drawer settings** edits the selected drawer, including
plugin drawers. Empty drawers stay available in the editor and appear in a
user’s rail once they contain a route that user can access.

The route list identifies its application or plugin and names the drawers already
using it. **Unused only** filters across all drawers and includes unsaved changes
to the selected drawer. A route can appear more than once. Both drawer and entry
icons use the searchable pictogram dialog. Searching for “user” also finds MDI
account icons.

| Entry type | Behavior |
| --- | --- |
| Link | Opens a saved frontend route. The label and optional icon belong to this particular menu entry. |
| Heading | Labels the section that follows. |
| Divider | Separates neighboring entries. |
| Group | Expands to show its children. An optional frontend route also opens when the group is clicked. |

The same route can appear under multiple drawers. The session page catalog and
the saved page grants determine which destinations are accessible. The target route’s role grants also apply to every link to that route. A group can expose permitted children
even when the user lacks its own landing-page grant. Empty sections are hidden.

Startup seeds the installed modules’ menu defaults once per built-in page.
Administrators can move, rename or remove those entries. Existing shortcuts
are migrated into their original target's drawer. Move children before
deleting a parent group. Removing a navigation entry leaves the frontend
route and role grants in place.

## Where to look in the workspace

Paths below start at the multi-repository Gomnium workspace.

| Concern | Source |
| --- | --- |
| Plugin/page declarations and example | `gomnium/application/plugins.go`, `skeleton/plugins/directory/backend/plugin.go` |
| Page persistence, startup sync and shortcut storage | `gomnium/application/navigation/postgres/routes.go`, `gomnium/application/navigation/postgres/navigation.go`, `skeleton/main.go` |
| Router catalog, grant identity and secure endpoint checks | `gomnium/router/metadata.go`, `gomnium/auth/middleware/rbac/middleware.go` |
| Browser session projection | `skeleton/controller/auth.go` |
| URL resolution, layout, drawer composition and file loading | `vue/src/applications.ts`, `skeleton/frontend/App.vue` |
| Routes, Roles and Navigation admin screens | `skeleton/extensions/administration/frontend/vue/FrontendRoutes.vue`, `skeleton/extensions/administration/frontend/vue/ManagementView.vue` |
| Admin catalog, grants and shortcut endpoints | `skeleton/extensions/administration/backend/management.go` |

## Standard grid pages

Under **Routes → Add frontend route**, choose **Grid**, select a mounted grid,
and enter its title and URL. Grant the saved page and the required backend
endpoints to the role. The framework discovers grids exposing the standard
GET schema and POST query operations on the same grid wildcard. The database
stores the page binding. Vue fetches the field schema for the current view.

For a page at `/pages/staff`, the shared renderer handles the table at that
URL, creation at `/pages/staff/create`, and record views under
`/pages/staff/edit/<key>` and `/pages/staff/details/<key>`. The key is the
URL-encoded public grid row key. Record actions depend on the grid's bindings
and permissions.

To customize the page, select an optional bundled view such as
`pages/Staff.vue`. Forward the page props to the framework component and
override the slots you need. This example changes a single status cell.

```vue
<script setup lang="ts">
import { GomniumGridPage, type ApplicationViewProps } from '@gomnium/vue'
const props = defineProps<ApplicationViewProps & { routePath?: string }>()
</script>

<template>
  <GomniumGridPage v-bind="props">
    <template #cell-status="{ value }"><strong>{{ value }}</strong></template>
  </GomniumGridPage>
</template>
```
