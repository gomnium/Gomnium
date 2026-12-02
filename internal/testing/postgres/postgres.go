//go:build integration

// Package postgres starts isolated loopback-bound test databases for integration.
package postgres

import (
	"context"
	"fmt"
	"github.com/gomnium/gomnium/auth"
	provider "github.com/gomnium/gomnium/database/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Start requires trusted Docker access. Failure is fatal; never substitutes mocks.
func Start(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	password := auth.Random()
	c, e := tc.GenericContainer(ctx, tc.GenericContainerRequest{ContainerRequest: tc.ContainerRequest{
		Image: "postgres:18-alpine", ExposedPorts: []string{"5432/tcp"}, Env: map[string]string{"POSTGRES_PASSWORD": password, "POSTGRES_USER": "gomnium", "POSTGRES_DB": "gomnium"},
		WaitingFor: wait.ForLog("database system is ready to accept connections").WithOccurrence(2).WithStartupTimeout(90 * time.Second),
		HostConfigModifier: func(h *container.HostConfig) {
			h.PortBindings = network.PortMap{network.MustParsePort("5432/tcp"): []network.PortBinding{{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "0"}}}
		},
	}, Started: true})
	tc.CleanupContainer(t, c)
	if e != nil {
		t.Fatal(e)
	}
	p, e := c.MappedPort(ctx, "5432/tcp")
	if e != nil {
		t.Fatal(e)
	}
	// The only generated secret is scoped to this disposable container, never logged.
	return fmt.Sprintf("postgres://gomnium:%s@127.0.0.1:%s/gomnium?sslmode=disable", password, p.Port())
}

// SeparateDatabase creates another disposable database inside this test's own
// container. It never accepts a developer/production URL; callers pass Start's URL.
func SeparateDatabase(t *testing.T, containerURL string) string {
	t.Helper()
	u, e := url.Parse(containerURL)
	if e != nil {
		t.Fatal("invalid test URL")
	}
	db, e := provider.New(provider.Options{URL: containerURL})
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	name := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, e = db.ExecContext(t.Context(), `CREATE DATABASE `+pgx.Identifier{name}.Sanitize()); e != nil {
		t.Fatal(e)
	}
	u.Path = "/" + name
	return u.String()
}
