package postgres

import (
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/database/migrate"
	"github.com/gomnium/gomnium/scheduler"
)

func TestIndependentHost(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	options := Options{ManagementPermission: "teams:manage", Origin: "https://app.example.test", InactivityDays: 45}
	services, err := New(db, options)
	if err != nil {
		t.Fatal(err)
	}
	if services.ManagementPermission() != options.ManagementPermission {
		t.Fatal("host policy overridden")
	}
	if _, err := migrate.NewPlan(db, Histories()...); err != nil {
		t.Fatal(err)
	}
	jobs := map[string]scheduler.Task{}
	err = services.RegisterMaintenance(func(s scheduler.JobSpec, task scheduler.Task) (scheduler.JobID, error) {
		if !s.Singleton || jobs[s.Name] != nil || task == nil {
			t.Fatal(s)
		}
		jobs[s.Name] = task
		return scheduler.JobID(s.Name), nil
	})
	if err != nil || len(jobs) != 3 || jobs["API usage retention"] == nil || jobs["Inactive accounts"] == nil || jobs["Expired sessions"] == nil {
		t.Fatal("invalid maintenance jobs", err)
	}
	mock.ExpectExec("DELETE FROM public.gomnium_auth_sessions").WithArgs(1000).WillReturnResult(sqlmock.NewResult(0, 1))
	if err := jobs["Expired sessions"](t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := services.EnsureLocalAccount(t.Context(), auth.Credentials{Identifier: "name", Password: "short"}); !errors.Is(err, auth.ErrCredentials) {
		t.Fatal(err)
	}
	if err := services.BootstrapLocal(t.Context(), auth.Credentials{}, rbac.RoleInput{}); err == nil {
		t.Fatal("invalid role accepted")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	options.Origin = "http://app.example.test"
	if _, err := New(db, options); err == nil {
		t.Fatal("insecure origin accepted")
	}
}
