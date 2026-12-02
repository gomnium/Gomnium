// Command localesync explicitly reconciles metadata or publishes catalogs. It
// does not scan sources, apply migrations, authenticate passwords or grant roles.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
	rbacstore "github.com/gomnium/gomnium/auth/rbac/store/orm"
	authstore "github.com/gomnium/gomnium/auth/store/orm"
	"github.com/gomnium/gomnium/database/postgres"
	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/locale/filesystem"
	localestore "github.com/gomnium/gomnium/locale/store/orm"
)

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func read(path string, v any, limit int64) error {
	if path == "" {
		return errors.New("set LOCALE_METADATA, LOCALE_SESSION, LOCALE_PERMISSIONS, LOCALE_RBAC_MANAGEMENT and LOCALE_DATABASE_URL")
	}
	f, e := os.Open(path)
	if e != nil {
		return errors.New("locale sync: cannot read input file")
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || int64(len(data)) > limit {
		return locale.ErrLimit
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if e = decoder.Decode(v); e != nil {
		return locale.ErrInvalid
	}
	if decoder.Decode(new(any)) != io.EOF {
		return locale.ErrInvalid
	}
	return nil
}
func run() error {
	action := os.Getenv("LOCALE_ACTION")
	if action == "" {
		action = "sync"
	}
	if action != "sync" && action != "publish" {
		return locale.ErrInvalid
	}
	var descriptors []locale.Descriptor
	var session auth.SessionRecord
	var permissions locale.Permissions
	metadata := &locale.Metadata{}
	if action == "sync" {
		if e := read(os.Getenv("LOCALE_METADATA"), &descriptors, 16<<20); e != nil {
			return e
		}
		if e := metadata.Register(descriptors...); e != nil {
			return e
		}
	} else if os.Getenv("LOCALE_OUTPUT") == "" {
		return locale.ErrInvalid
	}
	if e := read(os.Getenv("LOCALE_SESSION"), &session, 4096); e != nil {
		return e
	}
	if e := read(os.Getenv("LOCALE_PERMISSIONS"), &permissions, 4096); e != nil {
		return e
	}
	if os.Getenv("LOCALE_DATABASE_URL") == "" {
		return locale.ErrInvalid
	}
	db, e := postgres.New(postgres.Options{URL: os.Getenv("LOCALE_DATABASE_URL"), MaxOpenConns: 4})
	if e != nil {
		return locale.ErrInvalid
	}
	defer db.Close()
	users, e := authstore.New(authstore.Options{DB: db, Dialect: "postgres"})
	if e != nil {
		return e
	}
	authentication, e := auth.NewService(auth.Options{Store: users})
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	actor, e := authentication.Resume(ctx, session)
	if e != nil {
		return e
	}
	policies, e := rbacstore.New(rbacstore.Options{DB: db, Dialect: "postgres", ManagementPermission: os.Getenv("LOCALE_RBAC_MANAGEMENT")})
	if e != nil {
		return e
	}
	authorizer, e := rbac.New(policies)
	if e != nil {
		return e
	}
	storage, e := localestore.New(localestore.Options{DB: db, Dialect: "postgres"})
	if e != nil {
		return e
	}
	service, e := locale.NewService(locale.Options{Store: storage, Authorizer: authorizer, Permissions: permissions})
	if e != nil {
		return e
	}
	if action == "publish" {
		snapshot, e := service.PublicationSnapshot(ctx, actor)
		if e != nil {
			return e
		}
		root, e := os.OpenRoot(os.Getenv("LOCALE_OUTPUT"))
		if e != nil {
			return e
		}
		defer root.Close()
		publisher, e := filesystem.New(root)
		if e != nil {
			return e
		}
		manifest, e := publisher.Publish(ctx, snapshot)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(manifest)
	}
	report, e := service.Sync(ctx, actor, metadata)
	if e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(report)
}
