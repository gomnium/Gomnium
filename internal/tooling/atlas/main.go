// Command atlas compiles generated Auth and RBAC ORM schemas with Atlas's PostgreSQL planner
// and validates the committed versioned directories. The explicit diff mode
// inspects a supplied disposable PostgreSQL database; offline modes perform no I/O
// to any database.
package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	atlas "ariga.io/atlas/sql/migrate"
	pg "ariga.io/atlas/sql/postgres"
	atschema "ariga.io/atlas/sql/schema"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	eschema "entgo.io/ent/dialect/sql/schema"
	rbacgenerated "github.com/gomnium/gomnium/auth/rbac/store/orm/models/ent/migrate"
	generated "github.com/gomnium/gomnium/auth/store/orm/models/ent/migrate"
	"github.com/gomnium/gomnium/database/postgres"
	localegenerated "github.com/gomnium/gomnium/locale/store/orm/models/ent/migrate"
	mailergenerated "github.com/gomnium/gomnium/mailer/queue/orm/models/ent/migrate"
)

func main() {
	check := flag.Bool("check", false, "verify source snapshot and Atlas directory integrity")
	bootstrap := flag.Bool("bootstrap", false, "create initial history only when absent")
	diff := flag.String("diff", "", "write a new reviewed version; requires an empty disposable PostgreSQL database")
	owner := flag.String("owner", "auth", "auth, sessions, rbac, locale or mailer")
	flag.Parse()
	var e error
	if *diff != "" {
		e = diffMigration(*owner, *diff)
	} else {
		e = run(*check, *bootstrap)
	}
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run(check, bootstrap bool) error {
	ctx := context.Background()
	// This driver supplies a dialect target, not a simulated database. StateReader
	// only needs PostgreSQL's version for offline type conversion. Every execution,
	// inspection or transaction is refused. Real SQL validation is integration-only.
	converter, e := eschema.NewMigrate(targetVersion{}, eschema.WithSchemaName("public"))
	if e != nil {
		return e
	}
	accounts, e := compileTables(ctx, converter, generated.Tables)
	if e != nil {
		return e
	}
	rbac, e := compileTables(ctx, converter, rbacgenerated.Tables)
	if e != nil {
		return e
	}
	integrity, e := os.ReadFile("auth/rbac/store/orm/migrate/integrity.sql")
	if e != nil {
		return e
	}
	rbac = append(rbac, integrity...)
	locale, e := compileTables(ctx, converter, localegenerated.Tables)
	if e != nil {
		return e
	}
	localeIntegrity, e := os.ReadFile("locale/store/orm/migrate/integrity.sql")
	if e != nil {
		return e
	}
	locale = append(locale, localeIntegrity...)
	mailerDDL, e := compileTables(ctx, converter, mailergenerated.Tables)
	if e != nil {
		return e
	}
	receipts, e := os.ReadFile("auth/store/orm/migrate/receipts.sql")
	if e != nil {
		return e
	}
	accounts = append(accounts, receipts...)
	sessions, e := os.ReadFile("auth/session/postgres/schema.sql")
	if e != nil {
		return e
	}

	for _, owner := range []struct {
		snapshot, history string
		data              []byte
	}{
		{"auth/store/orm/migrate/schema.sql", "auth/store/orm/migrate/migrations/00001_accounts.sql", accounts},
		{"auth/session/postgres/schema.sql", "auth/session/postgres/migrate/migrations/00001_sessions.sql", sessions},
		{"auth/rbac/store/orm/migrate/schema.sql", "auth/rbac/store/orm/migrate/migrations/00001_rbac.sql", rbac},
		{"locale/store/orm/migrate/schema.sql", "locale/store/orm/migrate/migrations/00001_locale.sql", locale},
		{"mailer/queue/orm/migrate/schema.sql", "mailer/queue/orm/migrate/migrations/00001_mailer.sql", mailerDDL},
	} {
		if check {
			actual, e := os.ReadFile(owner.snapshot)
			if e != nil || !bytes.Equal(actual, owner.data) {
				return fmt.Errorf("stale schema snapshot %s; regenerate/review explicitly", owner.snapshot)
			}
		} else {
			if e = os.MkdirAll(filepath.Dir(owner.snapshot), 0755); e != nil {
				return e
			}
			if e = os.WriteFile(owner.snapshot, owner.data, 0644); e != nil {
				return e
			}
		}
		if bootstrap {
			if _, e = os.Stat(owner.history); !os.IsNotExist(e) {
				return errors.New("initial history exists; never rewrite applied migration files")
			}
			if e = os.MkdirAll(filepath.Dir(owner.history), 0755); e != nil {
				return e
			}
			if e = os.WriteFile(owner.history, owner.data, 0644); e != nil {
				return e
			}
		}
		dir, e := atlas.NewLocalDir(filepath.Dir(owner.history))
		if e != nil {
			return e
		}
		if bootstrap {
			sum, e := dir.Checksum()
			if e != nil {
				return e
			}
			if e = atlas.WriteSumFile(dir, sum); e != nil {
				return e
			}
		}
		if e = atlas.Validate(dir); e != nil {
			return e
		}
	}

	return nil
}

func compileTables(ctx context.Context, converter *eschema.Atlas, tables []*eschema.Table) ([]byte, error) {
	realm, e := converter.StateReader(tables...).ReadState(ctx)
	if e != nil {
		return nil, e
	}
	changes := make([]atschema.Change, 0, len(realm.Schemas[0].Tables))
	for _, table := range realm.Schemas[0].Tables {
		changes = append(changes, &atschema.AddTable{T: table})
	}
	plan, e := pg.DefaultPlan.PlanChanges(ctx, "schema", changes, func(o *atlas.PlanOptions) { s := "public"; o.SchemaQualifier = &s })
	if e != nil {
		return nil, e
	}
	formatted, e := atlas.DefaultFormatter.Format(plan)
	if e != nil {
		return nil, e
	}
	var data []byte
	for _, file := range formatted {
		data = append(data, file.Bytes()...)
	}
	return data, nil
}

// targetVersion is restricted to the one metadata query used by Ent's public
// schema StateReader. It cannot execute, inspect or apply a database schema.
type targetVersion struct{}

func (targetVersion) Dialect() string { return dialect.Postgres }
func (targetVersion) Close() error    { return nil }
func (targetVersion) Exec(context.Context, string, any, any) error {
	return errors.New("offline schema compilation cannot execute SQL")
}
func (targetVersion) Tx(context.Context) (dialect.Tx, error) {
	return nil, errors.New("offline schema compilation cannot start transactions")
}
func (targetVersion) Query(_ context.Context, q string, _ any, v any) error {
	if q != "SHOW server_version_num" {
		return errors.New("unexpected offline metadata query")
	}
	rows, ok := v.(*entsql.Rows)
	if !ok {
		return errors.New("invalid metadata destination")
	}
	*rows = entsql.Rows{ColumnScanner: &versionRows{}}
	return nil
}

type versionRows struct{ done bool }

func (*versionRows) Columns() ([]string, error) { return []string{"server_version_num"}, nil }
func (*versionRows) Close() error               { return nil }
func (*versionRows) Err() error                 { return nil }
func (r *versionRows) Next() bool {
	if r.done {
		return false
	}
	r.done = true
	return true
}
func (*versionRows) NextResultSet() bool { return false }
func (*versionRows) Scan(v ...any) error {
	if len(v) != 1 {
		return io.ErrUnexpectedEOF
	}
	s, ok := v[0].(*string)
	if !ok {
		return errors.New("invalid version destination")
	}
	*s = "180000"
	return nil
}

func (*versionRows) ColumnTypes() ([]*sql.ColumnType, error) { return nil, nil }

func diffMigration(owner, name string) error {
	if !regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`).MatchString(name) {
		return errors.New("invalid migration name")
	}
	var directory, snapshot string
	switch owner {
	case "auth":
		directory = "auth/store/orm/migrate/migrations"
		snapshot = "auth/store/orm/migrate/schema.sql"
	case "rbac":
		directory = "auth/rbac/store/orm/migrate/migrations"
		snapshot = "auth/rbac/store/orm/migrate/schema.sql"
	case "sessions":
		directory = "auth/session/postgres/migrate/migrations"
		snapshot = "auth/session/postgres/schema.sql"
	case "mailer":
		directory = "mailer/queue/orm/migrate/migrations"
		snapshot = "mailer/queue/orm/migrate/schema.sql"
	case "locale":
		directory = "locale/store/orm/migrate/migrations"
		snapshot = "locale/store/orm/migrate/schema.sql"
	default:
		return errors.New("unknown migration owner")
	}
	dir, e := atlas.NewLocalDir(directory)
	if e != nil {
		return e
	}
	if e = atlas.Validate(dir); e != nil {
		return e
	}
	desired, e := os.ReadFile(snapshot)
	if e != nil {
		return e
	}
	db, e := postgres.New(postgres.Options{URL: os.Getenv("GOMNIUM_DEV_DATABASE_URL"), ApplicationName: "gomnium-atlas-diff"})
	if e != nil {
		return e
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	driver, e := pg.Open(db)
	if e != nil {
		return postgres.SafeError(e)
	}
	clean, e := driver.InspectSchema(ctx, "public", nil)
	if e != nil {
		return postgres.SafeError(e)
	}
	if len(clean.Tables) != 0 || len(clean.Views) != 0 {
		return errors.New("migration diff requires an empty disposable public schema")
	}
	// Replay each state in its own transaction then roll back. Never drop/reset an
	// existing schema and never leave replayed tables in the supplied database.
	replay := func(files []atlas.File) (*atschema.Schema, error) {
		tx, e := db.BeginTx(ctx, nil)
		if e != nil {
			return nil, e
		}
		defer tx.Rollback()
		driver, e := pg.Open(tx)
		if e != nil {
			return nil, e
		}
		executor, e := atlas.NewExecutor(driver, dir, atlas.NopRevisionReadWriter{})
		if e != nil {
			return nil, e
		}
		if owner == "rbac" {
			prerequisite, err := atlas.NewLocalDir("auth/store/orm/migrate/migrations")
			if err != nil {
				return nil, err
			}
			if err = atlas.Validate(prerequisite); err != nil {
				return nil, err
			}
			prerequisites, err := prerequisite.Files()
			if err != nil {
				return nil, err
			}
			if err = executor.ExecuteFiles(ctx, prerequisites); err != nil {
				return nil, err
			}
		}
		if e = executor.ExecuteFiles(ctx, files); e != nil {
			return nil, e
		}
		state, e := driver.InspectSchema(ctx, "public", nil)
		if e != nil {
			return nil, e
		}
		if e = tx.Rollback(); e != nil {
			return nil, e
		}
		return state, nil
	}
	files, e := dir.Files()
	if e != nil {
		return e
	}
	current, e := replay(files)
	if e != nil {
		return postgres.SafeError(e)
	}
	wanted, e := replay([]atlas.File{atlas.NewLocalFile("00000_desired.sql", desired)})
	if e != nil {
		return postgres.SafeError(e)
	}
	changes, e := driver.SchemaDiff(current, wanted)
	if e != nil {
		return postgres.SafeError(e)
	}
	if len(changes) == 0 {
		fmt.Println("No schema changes.")
		return nil
	}
	plan, e := driver.PlanChanges(ctx, name, changes)
	if e != nil {
		return e
	}
	formatted, e := atlas.DefaultFormatter.Format(plan)
	if e != nil {
		return e
	}
	for _, file := range formatted {
		f, e := os.OpenFile(filepath.Join(directory, file.Name()), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if e != nil {
			return e
		}
		_, writeErr := f.Write(file.Bytes())
		closeErr := f.Close()
		if e = errors.Join(writeErr, closeErr); e != nil {
			return e
		}
	}
	sum, e := dir.Checksum()
	if e != nil {
		return e
	}
	return atlas.WriteSumFile(dir, sum)
}
