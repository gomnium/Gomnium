// Package ormtest supplies reusable contracts for generated model facades.
// Run these against a fresh disposable database; setup/lifetime remain caller-owned.
package ormtest

import (
	"context"
	"errors"
	"github.com/gomnium/gomnium/orm"
	"testing"
)

// Fixture binds one application's generated model/client without requiring a
// universal client or runtime reflection. Sample returns a fresh valid model;
// Mutate changes it, including at least one nonzero scalar to its zero value.
type Fixture[T any] struct {
	Sample func() T
	Create func(context.Context, *T) error
	Update func(context.Context, *T) error
	Delete func(context.Context, *T) error
	Load   func(context.Context, T) (T, error)
	Equal  func(T, T) bool
	Mutate func(*T)
}

// CRUD verifies population, tracked changes, round trips and missing-row policy.
// Delete must make ordinary Load return orm.ErrNotFound (soft or hard deletion).
func CRUD[T any](t *testing.T, f Fixture[T]) {
	t.Helper()
	ctx := t.Context()
	v := f.Sample()
	if err := f.Create(ctx, &v); err != nil {
		t.Fatal(err)
	}
	read, err := f.Load(ctx, v)
	if err != nil {
		t.Fatal(err)
	}
	if !f.Equal(v, read) {
		t.Fatal("created model differs from loaded state")
	}
	f.Mutate(&read)
	if err = f.Update(ctx, &read); err != nil {
		t.Fatal(err)
	}
	again, err := f.Load(ctx, read)
	if err != nil {
		t.Fatal(err)
	}
	if !f.Equal(read, again) {
		t.Fatal("changed fields did not round trip")
	}
	if err = f.Delete(ctx, &again); err != nil {
		t.Fatal(err)
	}
	if _, err = f.Load(ctx, again); !errors.Is(err, orm.ErrNotFound) {
		t.Fatalf("deleted row remains visible: %v", err)
	}
}
