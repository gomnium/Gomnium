// Package scenarios exercises the generated facade with an actual SQL database.
// The caller must supply a new, disposable database, never application data.
package scenarios

import (
	"context"
	"database/sql"
	"encoding/json"
	native "entgo.io/ent"
	"errors"
	"fmt"
	generated "github.com/gomnium/gomnium/orm/internal/testing/models/ent"
	"github.com/gomnium/gomnium/orm/ormtest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"entgo.io/ent/dialect"
	"github.com/gomnium/gomnium/orm"
	"github.com/gomnium/gomnium/orm/internal/testing/models"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Run is shared by the Ent proof and trusted container integration suite.
func Run(t *testing.T, db *sql.DB) {
	ctx := t.Context()
	c, err := models.NewClient(db, dialect.Postgres)
	check(t, err)
	// Only this test graph uses automatic schema creation in a disposable DB.
	check(t, c.Schema.Create(ctx))
	t.Run("ConstraintsAndExplicitDefaults", func(t *testing.T) {
		u := models.User{Name: "Explicit", Email: "explicit@example.test"}
		check(t, u.Create(ctx, c, "Active"))
		if u.Active {
			t.Fatal("explicit false replaced by default")
		}
		duplicate := models.User{Name: "Duplicate", Email: u.Email}
		if err := duplicate.Create(ctx, c); !generated.IsConstraintError(err) {
			t.Fatal("unique constraint lost", err)
		}
		bad := -1
		o := models.Order{UserID: &bad, Total: 1}
		if err := o.Create(ctx, c); !generated.IsConstraintError(err) {
			t.Fatal("foreign key constraint lost", err)
		}
		if err := (&models.User{ID: -1}).Delete(ctx, c); !errors.Is(err, orm.ErrPrimaryKey) {
			t.Fatal(err)
		}
		empty, err := c.QueryUser().Where(orm.Eq("ID", -1)).All(ctx)
		check(t, err)
		if len(empty) != 0 {
			t.Fatal(empty)
		}
		count, err := c.QueryUser().Where(orm.And(orm.Ge("Age", 0), orm.Le("Age", 150), orm.Not(orm.Eq("Name", "Nobody")), orm.In("Name", "Explicit", "Other"))).Limit(1).Count(ctx)
		check(t, err)
		if count != 1 {
			t.Fatal(count)
		}
	})
	t.Run("ReusableContract", func(t *testing.T) {
		ormtest.CRUD(t, ormtest.Fixture[models.User]{
			Sample: func() models.User { return models.User{Name: "Contract", Email: "contract@example.test", Age: 12} },
			Create: func(ctx context.Context, m *models.User) error { return m.Create(ctx, c) },
			Update: func(ctx context.Context, m *models.User) error { return m.Update(ctx, c) },
			Delete: func(ctx context.Context, m *models.User) error { return m.Delete(ctx, c) },
			Load: func(ctx context.Context, m models.User) (models.User, error) {
				return c.QueryUser().Where(orm.Eq("ID", m.ID)).First(ctx)
			},
			Equal: func(a, b models.User) bool {
				return a.ID == b.ID && a.Name == b.Name && a.Age == b.Age && a.Active == b.Active
			},
			Mutate: func(m *models.User) { m.Age = 0; m.Active = false },
		})
	})
	t.Run("UUIDNullBytesAndPermissions", func(t *testing.T) {
		nick := "nickname"
		a := models.Account{Label: "Label", Group: "Group", Nick: &nick, Payload: []byte{1, 2}, Token: "secret"}
		check(t, a.Create(ctx, c))
		if a.Computed != "server" || a.Token != "" {
			t.Fatal("field permissions")
		}
		*a.Nick = "changed"
		a.Payload[0] = 9
		a.Label = ""
		check(t, a.Update(ctx, c))
		b, err := c.QueryAccount().Where(orm.Eq("ID", a.ID)).First(ctx)
		check(t, err)
		if b.Label != "" || *b.Nick != "changed" || b.Payload[0] != 9 || b.Token != "" {
			t.Fatal("snapshot lost changes")
		}
		b.Nick = nil
		check(t, b.Update(ctx, c))
		b.Token = "new secret"
		check(t, b.Update(ctx, c, "Token"))
		b, err = c.QueryAccount().Where(orm.Eq("ID", a.ID), orm.IsNull("Nick")).First(ctx)
		check(t, err)
		if b.Nick != nil {
			t.Fatal("null not cleared")
		}
		if b.Update(ctx, c, "Computed") == nil {
			t.Fatal("readonly written")
		}
		check(t, b.Delete(ctx, c))
	})
	t.Run("SchemaCollationAndSensitiveMetadata", func(t *testing.T) {
		a := models.Account{Label: "Scoped", Group: "Metadata", Payload: []byte{1}, Private: "readable-secret", Token: "write-only-secret"}
		check(t, a.Create(ctx, c))
		if a.Private != "readable-secret" || a.Token != "" {
			t.Fatal("sensitive and write-only permissions conflated")
		}
		check(t, c.WithTx(ctx, nil, func(tx *models.Client) error {
			if _, err := tx.ExecContext(ctx, `SET LOCAL search_path=pg_catalog`); err != nil {
				return err
			}
			found, err := tx.QueryAccount().Where(orm.Eq("ID", a.ID)).First(ctx)
			if err != nil {
				return err
			}
			if found.Private != a.Private {
				return errors.New("qualified model query lost sensitive field")
			}
			return nil
		}))
		native, err := c.Account.Get(ctx, a.ID)
		check(t, err)
		encoded, err := json.Marshal(native)
		check(t, err)
		if strings.Contains(string(encoded), "readable-secret") || strings.Contains(native.String(), "readable-secret") {
			t.Fatal("native Ent sensitive field was rendered")
		}
		encoded, err = json.Marshal(a)
		check(t, err)
		if strings.Contains(string(encoded), "readable-secret") {
			t.Fatal("authored JSON exclusion lost")
		}
		var collation string
		check(t, db.QueryRowContext(ctx, `SELECT collation_name FROM information_schema.columns WHERE table_schema='public' AND table_name='orm_accounts' AND column_name='label'`).Scan(&collation))
		if collation != "C" {
			t.Fatal("column collation was not installed", collation)
		}
	})

	t.Run("HooksAndEagerQueryCounts", func(t *testing.T) {
		var queries, before, after, intercepts atomic.Int64
		hc, err := models.NewClient(db, dialect.Postgres, generated.Debug(), generated.Log(func(args ...any) {
			if len(args) > 0 && strings.Contains(fmt.Sprint(args[0]), "query=") {
				queries.Add(1)
			}
		}))
		check(t, err)
		hc.User.Use(func(next native.Mutator) native.Mutator {
			return native.MutateFunc(func(ctx context.Context, m native.Mutation) (native.Value, error) {
				before.Add(1)
				v, err := next.Mutate(ctx, m)
				if err == nil {
					after.Add(1)
				}
				return v, err
			})
		})
		hc.User.Intercept(native.InterceptFunc(func(next native.Querier) native.Querier {
			return native.QuerierFunc(func(ctx context.Context, q native.Query) (native.Value, error) {
				intercepts.Add(1)
				return next.Query(ctx, q)
			})
		}))
		for i := range 4 {
			u := models.User{Name: "Batch", Email: fmt.Sprintf("batch%d@example.test", i)}
			check(t, u.Create(ctx, hc))
			o := models.Order{UserID: &u.ID, Total: float64(i)}
			check(t, o.Create(ctx, hc))
			r := models.Role{Name: "batch"}
			check(t, r.Create(ctx, hc))
			check(t, u.AddRoles(ctx, hc, r.ID))
		}
		queries.Store(0)
		_, err = hc.QueryUser().Where(orm.Contains("Email", "batch")).With(orm.With("Orders", orm.With("User")), orm.With("Roles", orm.With("Parents"))).All(ctx)
		check(t, err)
		if count := queries.Load(); count > 7 || count < 3 {
			t.Fatalf("eager query count %d", count)
		}
		if before.Load() == 0 || before.Load() != after.Load() || intercepts.Load() == 0 {
			t.Fatal("native extension not invoked")
		}
		queries.Store(0)
		_, err = hc.Order.CreateBulk(hc.Order.Create().SetTotal(1), hc.Order.Create().SetTotal(2)).Save(ctx)
		check(t, err)
		if queries.Load() != 1 {
			t.Fatalf("bulk insert used %d queries", queries.Load())
		}
	})
	t.Run("CRUDZeroValuesAndPartialState", func(t *testing.T) {
		u := models.User{Name: "John", Email: "john@example.test", Age: 42, Code: "fixed"}
		check(t, u.Create(ctx, c))
		if u.ID <= 0 || !u.Active {
			t.Fatal(u)
		}
		var found models.User
		check(t, found.First(ctx, c, orm.Eq("ID", u.ID)))
		if found.Name != "John" {
			t.Fatal(found)
		}
		found.Name = ""
		found.Age = 0
		found.Active = false
		// Name has NotEmpty validation; invalid changes never reach SQL.
		if found.Update(ctx, c) == nil {
			t.Fatal("required string accepted")
		}
		found.Name = "Jane"
		check(t, found.Update(ctx, c))
		check(t, u.First(ctx, c, orm.Eq("ID", u.ID)))
		if u.Name != "Jane" || u.Active || u.Age != 0 {
			t.Fatal("zero update lost", u)
		}
		partial, err := c.QueryUser().Select("Name").Where(orm.Eq("ID", u.ID)).First(ctx)
		check(t, err)
		if partial.Loaded("Age") || !partial.Loaded("Name") {
			t.Fatal("wrong loaded state")
		}
		partial.Age = 80
		partial.Name = "Janet"
		check(t, partial.Update(ctx, c))
		check(t, u.First(ctx, c, orm.Eq("ID", u.ID)))
		if u.Age != 0 {
			t.Fatal("unloaded field written")
		}
		a, b := u, u
		a.Name = "Writer A"
		check(t, a.Update(ctx, c))
		b.Age = 8
		check(t, b.Update(ctx, c))
		check(t, u.First(ctx, c, orm.Eq("ID", u.ID)))
		if u.Name != "Writer A" {
			t.Fatal("stale unmodified field overwritten")
		}
		u.Code = "changed"
		if !errors.Is(u.Update(ctx, c), orm.ErrImmutable) {
			t.Fatal("immutable accepted")
		}
		u.Code = "fixed"
		check(t, u.Delete(ctx, c))
		if err := found.First(ctx, c, orm.Eq("ID", u.ID)); !errors.Is(err, orm.ErrNotFound) {
			t.Fatal(err)
		}
		n, err := c.QueryUser().DeletedOnly().Where(orm.Eq("ID", u.ID)).Count(ctx)
		check(t, err)
		if n != 1 {
			t.Fatal(n)
		}
		check(t, u.Purge(ctx, c))
	})
	t.Run("CreateGraphReturnedState", func(t *testing.T) { createGraphReturnedState(t, c) })
	t.Run("ExplicitCreateGraphAllRelations", func(t *testing.T) {
		u := models.User{Name: "Graph facade", Email: "graph-facade@example.test"}
		var orderID, addressID, roleID int
		check(t, u.CreateGraph(ctx, c, func(tx *models.Client, parent *models.User) error {
			order := models.Order{Total: 31}
			if err := order.Create(ctx, tx); err != nil {
				return err
			}
			orderID = order.ID
			if err := order.SetUser(ctx, tx, parent.ID); err != nil {
				return err
			}
			address := models.Address{City: "Vienna"}
			if err := address.Create(ctx, tx); err != nil {
				return err
			}
			addressID = address.ID
			if err := parent.SetAddress(ctx, tx, address.ID); err != nil {
				return err
			}
			role := models.Role{Name: "Graph role"}
			if err := role.Create(ctx, tx); err != nil {
				return err
			}
			roleID = role.ID
			permission := models.Permission{Name: "Graph permission"}
			if err := permission.Create(ctx, tx); err != nil {
				return err
			}
			if err := role.AddPermissions(ctx, tx, permission.ID); err != nil {
				return err
			}
			ancestor := models.Role{Name: "Graph ancestor"}
			if err := ancestor.Create(ctx, tx); err != nil {
				return err
			}
			if err := role.AddParents(ctx, tx, ancestor.ID); err != nil {
				return err
			}
			return parent.AddRoles(ctx, tx, role.ID)
		}))
		loaded, err := c.QueryUser().Where(orm.Eq("ID", u.ID)).With(orm.With("Address"), orm.With("Orders", orm.With("User")), orm.With("Roles", orm.With("Permissions"), orm.With("Parents"))).First(ctx)
		check(t, err)
		if !loaded.Loaded("Address") || !loaded.Loaded("Orders") || !loaded.Loaded("Roles") || loaded.Address.ID != addressID || len(loaded.Orders) != 1 || loaded.Orders[0].User.ID != u.ID || len(loaded.Roles[0].Permissions) != 1 || len(loaded.Roles[0].Parents) != 1 {
			t.Fatal("explicit graph not persisted")
		}
		// Omitting loaded singular and collection edges does not synchronize them.
		loaded.Address = nil
		loaded.Orders = nil
		loaded.Roles = nil
		loaded.Name = "Scalars only"
		check(t, loaded.Update(ctx, c))
		again, err := c.QueryUser().Where(orm.Eq("ID", u.ID)).With(orm.With("Address"), orm.With("Orders"), orm.With("Roles")).First(ctx)
		check(t, err)
		if again.Address == nil || len(again.Orders) != 1 || len(again.Roles) != 1 {
			t.Fatal("omitted associations mutated")
		}
		replacement := models.Address{City: "Graz"}
		check(t, replacement.Create(ctx, c))
		if err := u.SetAddress(ctx, c, replacement.ID); !generated.IsConstraintError(err) {
			t.Fatal("occupied one-to-one did not preserve its constraint", err)
		}
		check(t, c.WithTx(ctx, nil, func(tx *models.Client) error {
			if err := u.SetAddress(ctx, tx, 0); err != nil {
				return err
			}
			return u.SetAddress(ctx, tx, replacement.ID)
		}))
		old, err := c.QueryAddress().Where(orm.Eq("ID", addressID)).First(ctx)
		check(t, err)
		if old.UserID != nil {
			t.Fatal("one-to-one replacement did not detach old address")
		}
		check(t, u.RemoveRoles(ctx, c, roleID))
		if ok, err := c.QueryRole().Where(orm.Eq("ID", roleID)).Exists(ctx); err != nil || !ok {
			t.Fatal("disassociation deleted role", err)
		}
		detached := models.Order{ID: orderID}
		check(t, detached.SetUser(ctx, c, 0))
		if detached.UserID != nil {
			t.Fatal("BelongsTo clear failed")
		}
		abort := errors.New("abort graph")
		failed := models.User{Name: "Rollback graph", Email: "rollback-graph@example.test"}
		err = failed.CreateGraph(ctx, c, func(tx *models.Client, parent *models.User) error {
			if err := (&models.Order{UserID: &parent.ID, Total: 2}).Create(ctx, tx); err != nil {
				return err
			}
			return abort
		})
		if !errors.Is(err, abort) || failed.ID != 0 || failed.HasSnapshot() {
			t.Fatal("graph failure published state", err)
		}
		count, err := c.QueryUser().Where(orm.Eq("Email", failed.Email)).Count(ctx)
		check(t, err)
		if count != 0 {
			t.Fatal("failed graph committed")
		}
	})

	t.Run("TransactionalGraphCommit", func(t *testing.T) {
		var u models.User
		check(t, c.WithTx(ctx, nil, func(tx *models.Client) error {
			u = models.User{Name: "Graph", Email: "graph@example.test"}
			if err := u.Create(ctx, tx); err != nil {
				return err
			}
			o := models.Order{UserID: &u.ID, Total: 20}
			if err := o.Create(ctx, tx); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `UPDATE orm_users SET age=7 WHERE id=$1`, u.ID)
			return err
		}))
		loaded, err := c.QueryUser().Where(orm.Eq("ID", u.ID)).With(orm.With("Orders")).First(ctx)
		check(t, err)
		if len(loaded.Orders) != 1 || loaded.Age != 7 {
			t.Fatal("graph/raw SQL commit was not atomic")
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err = c.QueryUser().All(canceled); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
	t.Run("RelationsAndTransactions", func(t *testing.T) {
		u := models.User{Name: "Relations", Email: "relations@example.test"}
		check(t, u.Create(ctx, c))
		order := models.Order{Total: 12}
		check(t, order.Create(ctx, c))
		check(t, u.AddOrders(ctx, c, order.ID))
		addr := models.Address{City: "Vienna"}
		check(t, addr.Create(ctx, c))
		check(t, u.SetAddress(ctx, c, addr.ID))
		role := models.Role{Name: "Reader"}
		check(t, role.Create(ctx, c))
		check(t, u.AddRoles(ctx, c, role.ID))
		p := models.Permission{Name: "Read"}
		check(t, p.Create(ctx, c))
		check(t, role.AddPermissions(ctx, c, p.ID))
		parent := models.Role{Name: "Parent"}
		check(t, parent.Create(ctx, c))
		check(t, role.AddParents(ctx, c, parent.ID))
		loaded, err := c.QueryUser().Where(orm.Eq("ID", u.ID), orm.Has("Orders", orm.Gt("Total", 1.0))).With(orm.With("Orders", orm.With("User")), orm.With("Address"), orm.With("Roles", orm.With("Permissions"), orm.With("Parents"))).First(ctx)
		check(t, err)
		if len(loaded.Orders) != 1 || loaded.Orders[0].User == nil || loaded.Address == nil || len(loaded.Roles) != 1 || len(loaded.Roles[0].Permissions) != 1 || len(loaded.Roles[0].Parents) != 1 {
			t.Fatal("bad eager graph", loaded)
		}
		loaded.Orders = nil
		loaded.Name = "Keep children"
		check(t, loaded.Update(ctx, c))
		n, err := c.QueryOrder().Where(orm.Eq("UserID", u.ID)).Count(ctx)
		check(t, err)
		if n != 1 {
			t.Fatal("omitted children deleted")
		}
		abort := errors.New("abort")
		err = c.WithTx(ctx, nil, func(tx *models.Client) error {
			if err := u.ReplaceRoles(ctx, tx); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE orm_users SET age=99 WHERE id=$1`, u.ID); err != nil {
				return err
			}
			return abort
		})
		if !errors.Is(err, abort) {
			t.Fatal(err)
		}
		loaded, err = c.QueryUser().Where(orm.Eq("ID", u.ID)).With(orm.With("Roles")).First(ctx)
		check(t, err)
		if len(loaded.Roles) != 1 || loaded.Age == 99 {
			t.Fatal("rollback failed")
		}
		check(t, u.ReplaceRoles(ctx, c))
		check(t, u.ReplaceOrders(ctx, c))
		check(t, u.SetAddress(ctx, c, 0))
		n, err = c.QueryOrder().Where(orm.Eq("ID", order.ID)).Count(ctx)
		check(t, err)
		if n != 1 {
			t.Fatal("association clear deleted row")
		}
	})
	t.Run("IndependentConcurrentClientsAndOwnership", func(t *testing.T) {
		other, err := models.NewClient(db, dialect.Postgres)
		check(t, err)
		check(t, other.Close())
		check(t, db.PingContext(ctx))
		var wg sync.WaitGroup
		errs := make(chan error, 4)
		for i := range 4 {
			wg.Go(func() {
				u := models.User{Name: fmt.Sprint("concurrent", i), Email: fmt.Sprintf("c%d@example.test", i)}
				errs <- u.Create(context.Background(), c)
			})
		}
		wg.Wait()
		close(errs)
		for e := range errs {
			check(t, e)
		}
	})
}
