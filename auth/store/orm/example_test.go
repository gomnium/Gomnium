package orm_test

import (
	"database/sql"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/local"
	ormstore "github.com/gomnium/gomnium/auth/store/orm"
)

// Compile-check the documented injection path without connecting or migrating.
func configureAuth(db *sql.DB) (*auth.Service, *local.Provider, error) {
	accounts, err := ormstore.New(ormstore.Options{DB: db, Dialect: "postgres"})
	if err != nil {
		return nil, nil, err
	}
	service, err := auth.NewService(auth.Options{Store: accounts})
	if err != nil {
		return nil, nil, err
	}
	passwords, err := local.New(local.Options{Store: accounts})
	return service, passwords, err
}
