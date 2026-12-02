package orm_test

import (
	"context"
	"database/sql"

	"entgo.io/ent/dialect"
	"github.com/gomnium/gomnium/orm"
	"github.com/gomnium/gomnium/orm/internal/testing/models"
)

// Example_modelAPI compile-checks the documented API using the generated graph.
// An application supplies an initialized SQL pool and applies migrations first.
func Example_modelAPI() {
	var db *sql.DB
	client, err := models.NewClient(db, dialect.Postgres)
	if err != nil {
		return
	}
	ctx := context.Background()
	user := models.User{Name: "John", Email: "john@example.com"}
	if err = user.Create(ctx, client); err != nil {
		return
	}
	if err = user.First(ctx, client, orm.Eq("ID", user.ID)); err != nil {
		return
	}
	user.Active = false
	user.Age = 0
	if err = user.Update(ctx, client); err != nil {
		return
	}
	_, _ = orm.Query[models.User](client).Where(orm.Gt("ID", 10)).With(orm.With("Orders")).All(ctx)
	_ = client.WithTx(ctx, nil, func(tx *models.Client) error { return (&models.Order{UserID: &user.ID, Total: 12.5}).Create(ctx, tx) })
	_ = user.Delete(ctx, client)
}
