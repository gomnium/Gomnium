// Package database constructs application-owned database/sql pools through
// registered factories. Imports register factories only; PingContext establishes
// and verifies connections explicitly. Transactions and queries use native SQL.
package database

import (
	"database/sql"
	"errors"
	"sync"

	"github.com/gomnium/gomnium/registry"
)

var (
	ErrInvalidProvider = errors.New("database: nil pool")
	ErrConfiguration   = errors.New("database: invalid configuration")
	ErrUnavailable     = errors.New("database: unavailable")
	ErrConflict        = errors.New("database: constraint conflict")
	ErrRetryable       = errors.New("database: transaction retry required")
	ErrQuery           = errors.New("database: query failed")
	ErrNoDefault       = errors.New("database: default not configured")
	ErrDefaultSet      = errors.New("database: default already configured")
)
var providers registry.Registry[*sql.DB]

// Register adds a typed, concurrency-safe factory and optional dynamic decoder.
// Factories return independent pools; registration performs no I/O.
func Register[O any](name string, factory func(O) (*sql.DB, error), decode func(map[string]any) (O, error)) error {
	return registry.Register(&providers, name, factory, decode)
}

// MustRegister panics on registration errors; intended for package initialization.
func MustRegister[O any](name string, factory func(O) (*sql.DB, error), decode func(map[string]any) (O, error)) {
	registry.MustRegister(&providers, name, factory, decode)
}

// Providers returns sorted canonical provider names.
func Providers() []string { return providers.Names() }

// New constructs a lazy pool. The application must PingContext and owns Close.
func New(name string, options any) (*sql.DB, error) {
	db, err := providers.Create(name, options)
	if err != nil {
		return nil, err
	}
	if db == nil {
		return nil, ErrInvalidProvider
	}
	return db, nil
}

var defaults struct {
	sync.RWMutex
	db *sql.DB
}

// SetDefault publishes one pool without transferring ownership. Repeating the
// same pointer is harmless; replacement is rejected even after Close.
func SetDefault(db *sql.DB) error {
	if db == nil {
		return ErrInvalidProvider
	}
	defaults.Lock()
	defer defaults.Unlock()
	if defaults.db != nil && defaults.db != db {
		return ErrDefaultSet
	}
	defaults.db = db
	return nil
}

// Default returns the published pool, including after its owner closes it.
func Default() (*sql.DB, error) {
	defaults.RLock()
	defer defaults.RUnlock()
	if defaults.db == nil {
		return nil, ErrNoDefault
	}
	return defaults.db, nil
}
