//go:build integration

package orm_test

import (
	"database/sql"
	"github.com/gomnium/gomnium/auth/store/internal/testing/storetest"
	store "github.com/gomnium/gomnium/auth/store/orm"
	"testing"
)

// Execute the complete shared security suite using independent ORM store pools.
func TestORMUserStorePostgres(t *testing.T) {
	storetest.Run(t, func(db *sql.DB) (storetest.Store, error) {
		return store.New(store.Options{DB: db, Dialect: "postgres"})
	})
}
