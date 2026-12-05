package postgres

import (
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/application"
	"github.com/gomnium/gomnium/auth/rbac"
	"testing"
)

func TestFrontendRouteRegistration(t *testing.T) {
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := Store{DB: db}
	components := map[string][]application.Page{"directory": {{ID: "employees", Title: "Employees", Permission: "employees:read"}}}
	for _, rows := range []int64{1, 0} {
		m.ExpectBegin()
		m.ExpectExec("INSERT INTO public.gomnium_frontend_routes").WithArgs("directory", "employees", "Employees", "/directory/employees", pageGrant("directory", "employees")).WillReturnResult(sqlmock.NewResult(0, rows))
		m.ExpectExec("INSERT INTO public.gomnium_navigation_seeds").WithArgs("directory/employees").WillReturnResult(sqlmock.NewResult(0, rows))
		if rows == 1 {
			m.ExpectExec("INSERT INTO public.gomnium_app_navigation").WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec("INSERT INTO public.gomnium_rbac_permissions").WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec("INSERT INTO public.gomnium_rbac_role_permissions").WillReturnResult(sqlmock.NewResult(0, 1))
		}
		m.ExpectCommit()
		if err = s.SyncPages(t.Context(), components); err != nil {
			t.Fatal(err)
		}
	}
	route := FrontendRoute{App: "directory", Title: "Roster", Path: "/directory/roster", Component: "employees"}
	m.ExpectBegin()
	m.ExpectExec("INSERT INTO public.gomnium_frontend_routes").WillReturnResult(sqlmock.NewResult(0, 1))
	m.ExpectExec("INSERT INTO public.gomnium_rbac_permissions").WillReturnResult(sqlmock.NewResult(0, 1))
	m.ExpectCommit()
	if err = s.SavePage(t.Context(), components, route); err != nil {
		t.Fatal(err)
	}
	route.Path = "/api/auth/me"
	if err = s.SavePage(t.Context(), components, route); !errors.Is(err, rbac.ErrInvalid) {
		t.Fatal(err)
	}
	route.Path = "/directory/roster"
	route.Component = "missing"
	if err = s.SavePage(t.Context(), components, route); !errors.Is(err, rbac.ErrInvalid) {
		t.Fatal(err)
	}
	if err = m.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStandaloneComponentsBecomePagesOnlyAfterRegistration(t *testing.T) {
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := Store{DB: db}
	components := map[string][]application.Page{}
	m.ExpectBegin()
	m.ExpectCommit()
	if err := store.SyncPages(t.Context(), components); err != nil {
		t.Fatal(err)
	}
	route := FrontendRoute{App: application.StandalonePages, Component: "pages/support/Help.vue", Title: "Help", Path: "/pages/help"}
	m.ExpectBegin()
	m.ExpectExec("INSERT INTO public.gomnium_frontend_routes").WillReturnResult(sqlmock.NewResult(0, 1))
	m.ExpectExec("INSERT INTO public.gomnium_rbac_permissions").WillReturnResult(sqlmock.NewResult(0, 1))
	m.ExpectCommit()
	if err := store.SavePage(t.Context(), components, route); err != nil {
		t.Fatal(err)
	}
	rows := sqlmock.NewRows([]string{"application", "id", "component", "title", "path", "grant_key", "builtin"}).
		AddRow(route.App, "route-1", route.Component, route.Title, route.Path, "page:help", false)
	m.ExpectQuery("SELECT application,id,component").WillReturnRows(rows)
	pages, err := store.Pages(t.Context(), components)
	if err != nil {
		t.Fatal(err)
	}
	saved := pages[route.App]
	if len(saved) != 1 || saved[0].Grant != "page:help" || saved[0].Permission != "" || saved[0].Path != route.Path {
		t.Fatalf("unexpected pages: %+v", saved)
	}
	if err := m.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStandaloneComponentPaths(t *testing.T) {
	for path, want := range map[string]bool{
		"pages/About.vue": true, "pages/orders/Overview.page.ts": true,
		"/pages/About.vue": false, "pages/../App.vue": false, "pages/Helper.ts": false, "https://example.test/Page.vue": false,
	} {
		if _, got := componentPage(nil, application.StandalonePages, path); got != want {
			t.Errorf("%s: got %t", path, got)
		}
	}
}

func TestDeleteCustomDrawer(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := Store{DB: db}
	owner := "_drawer-32188744-be15-4725-8ac3-bd240980a302"
	change := DrawerChange{Before: &DrawerSettings{Title: "Test", Position: 10}, Delete: true}
	for _, tc := range []struct {
		owner   string
		matched int64
		want    error
	}{
		{"administration", 0, rbac.ErrInvalid},
		{owner, 0, rbac.ErrConflict},
		{owner, 1, nil},
	} {
		mock.ExpectBegin()
		mock.ExpectExec("LOCK TABLE").WillReturnResult(sqlmock.NewResult(0, 0))
		if tc.owner == owner {
			mock.ExpectExec("DELETE FROM public.gomnium_navigation_drawers").WithArgs(owner, "Test", "", 10).WillReturnResult(sqlmock.NewResult(0, tc.matched))
		}
		if tc.want == nil {
			mock.ExpectQuery("SELECT id,title,target").WillReturnRows(sqlmock.NewRows([]string{"id", "title", "target", "permission", "position", "owner", "kind", "icon", "parent_id", "title_key"}))
			mock.ExpectExec("DELETE FROM public.gomnium_app_navigation").WithArgs(owner).WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectCommit()
		} else {
			mock.ExpectRollback()
		}
		if err := store.SaveDrawer(t.Context(), tc.owner, nil, nil, change); !errors.Is(err, tc.want) {
			t.Fatalf("delete %s: got %v, want %v", tc.owner, err, tc.want)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestResetPluginDrawerRestoresRegisteredMenu(t *testing.T) {
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := Store{DB: db}
	pages := []application.Page{{ID: "dashboard", Title: "Dashboard", MenuPosition: 40, MenuSection: "Monitoring", MenuIcon: "chart"}}
	m.ExpectBegin()
	m.ExpectExec("LOCK TABLE").WillReturnResult(sqlmock.NewResult(0, 0))
	m.ExpectQuery("SELECT id,title,target").WillReturnRows(sqlmock.NewRows([]string{"id", "title", "target", "permission", "position", "owner", "kind", "icon", "parent_id", "title_key"}))
	m.ExpectExec("DELETE FROM public.gomnium_app_navigation").WithArgs("administration").WillReturnResult(sqlmock.NewResult(0, 0))
	m.ExpectQuery("SELECT title,icon,position").WithArgs("administration").WillReturnRows(sqlmock.NewRows([]string{"title", "icon", "position"}).AddRow("Renamed", "star", 7))
	m.ExpectExec("DELETE FROM public.gomnium_navigation_drawers").WithArgs("administration").WillReturnResult(sqlmock.NewResult(0, 1))
	m.ExpectExec("INSERT INTO public.gomnium_app_navigation").WithArgs(sqlmock.AnyArg(), "administration", "Monitoring", "", 39).WillReturnResult(sqlmock.NewResult(0, 1))
	m.ExpectExec("INSERT INTO public.gomnium_app_navigation").WithArgs(sqlmock.AnyArg(), "administration", "Dashboard", "", "chart", "administration/dashboard", 40).WillReturnResult(sqlmock.NewResult(0, 1))
	m.ExpectCommit()
	if err := store.ResetPluginDrawer(t.Context(), "administration", nil, &DrawerSettings{Title: "Renamed", Icon: "star", Position: 7}, pages); err != nil {
		t.Fatal(err)
	}
	if err := m.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
