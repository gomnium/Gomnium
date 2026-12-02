package models_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/auth/store/orm/models"
	"github.com/gomnium/gomnium/auth/store/orm/models/ent"
	"github.com/gomnium/gomnium/auth/store/orm/models/ent/user"
	query "github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
)

// Preserve the retired graph's shared-key/sensitive-rendering regression on the
// sole generated graph, including facade serialization owned by Auth's models.
func TestSharedCredentialKeyAndSensitiveRendering(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	client, err := models.NewClient(db, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	id, revision, now := uuid.New(), uuid.New(), time.Now()
	mock.ExpectQuery(`SELECT .*gomnium_auth_local_credentials`).WillReturnRows(sqlmock.NewRows([]string{"user_id", "login_identifier", "password_hash", "revision", "password_updated_at", "created_at", "updated_at"}).AddRow(id.String(), "ExactLogin", "encoded-fixture", revision.String(), now, now, now))
	mock.ExpectQuery(`SELECT .*gomnium_auth_users`).WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(id.String(), "enabled"))
	value, err := client.Credential.Query().WithUser(func(q *ent.UserQuery) { q.Select(user.FieldID, user.FieldStatus) }).Only(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	owner, err := value.Edges.UserOrErr()
	if err != nil || owner.ID != id {
		t.Fatal("shared credential ownership lost", err)
	}
	facade := models.CredentialFromEnt(value, query.Options{})
	if facade.ID != id || facade.Revision != revision || facade.PasswordHash != "encoded-fixture" {
		t.Fatal("credential persistence mapping changed")
	}
	for _, v := range []any{value, facade} {
		encoded, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), "encoded-fixture") {
			t.Fatal("credential hash appeared in serialization")
		}
	}
	if strings.Contains(value.String(), "encoded-fixture") {
		t.Fatal("native credential hash appeared in rendering")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
