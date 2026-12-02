package scenarios

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/gomnium/gomnium/orm"
	"github.com/gomnium/gomnium/orm/internal/testing/models"
	"github.com/google/uuid"
)

// createGraphReturnedState uses the same real database as Run. These regressions
// must exercise transaction visibility and stored values, not mock SQL results.
func createGraphReturnedState(t *testing.T, c *models.Client) {
	t.Run("UnsavedScalarAndIDEdits", func(t *testing.T) {
		decoy := models.User{Name: "Other parent", Email: "returned-decoy@example.test", Age: 99}
		check(t, decoy.Create(t.Context(), c))
		for _, idMode := range []string{"unchanged", "zero", "other row"} {
			t.Run(idMode, func(t *testing.T) {
				nick := "stored nick"
				user := models.User{Name: "Stored parent", Email: fmt.Sprintf("returned-%s@example.test", idMode), Age: 41, Nickname: &nick}
				var createdID int
				check(t, user.CreateGraph(t.Context(), c, func(tx *models.Client, parent *models.User) error {
					createdID = parent.ID
					child := models.Order{UserID: &createdID, Total: 3}
					if err := child.Create(t.Context(), tx); err != nil {
						return err
					}
					role := models.Role{Name: "Associated role"}
					if err := role.Create(t.Context(), tx); err != nil {
						return err
					}
					if err := parent.AddRoles(t.Context(), tx, role.ID); err != nil {
						return err
					}
					parent.Name = ""
					parent.Age = 0
					parent.Active = false
					*parent.Nickname = "unsaved nick"
					parent.Orders = []*models.Order{{ID: -1}} // Never published as an eager snapshot.
					switch idMode {
					case "zero":
						parent.ID = 0
					case "other row":
						parent.ID = decoy.ID
					}
					return nil
				}))
				stored, err := c.QueryUser().Where(orm.Eq("ID", createdID)).First(t.Context())
				check(t, err)
				if !reflect.DeepEqual(user, stored) || user.ID == decoy.ID || user.Name != "Stored parent" || user.Age != 41 || !user.Active || *user.Nickname != "stored nick" {
					t.Fatal("unsaved callback state escaped as persisted parent")
				}
				if user.Loaded("Orders") || user.Loaded("Roles") || user.Orders != nil || user.Roles != nil {
					t.Fatal("fresh parent unexpectedly reports loaded relations")
				}
				graph, err := c.QueryUser().Where(orm.Eq("ID", createdID)).With(orm.With("Orders"), orm.With("Roles")).First(t.Context())
				check(t, err)
				if len(graph.Orders) != 1 || len(graph.Roles) != 1 {
					t.Fatal("refresh lost transactional graph writes")
				}
				// A clean snapshot must not turn discarded callback edits into later writes.
				user.Age = 42
				check(t, user.Update(t.Context(), c))
				if user.Name != "Stored parent" || !user.Active {
					t.Fatal("refreshed snapshot retained discarded edits")
				}
			})
		}
		untouched, err := c.QueryUser().Where(orm.Eq("ID", decoy.ID)).First(t.Context())
		check(t, err)
		if untouched.Name != "Other parent" || untouched.Age != 99 {
			t.Fatal("changed ID affected another parent")
		}
	})
	t.Run("SavedParentUpdatesAndLaterUnsavedEdits", func(t *testing.T) {
		user := models.User{Name: "Before update", Email: "returned-saved@example.test", Age: 12}
		check(t, user.CreateGraph(t.Context(), c, func(tx *models.Client, parent *models.User) error {
			parent.Name = "Saved update"
			parent.Age = 0
			parent.Active = false
			if err := parent.Update(t.Context(), tx); err != nil {
				return err
			}
			// Ordinary SQL on this Ent transaction is reflected too.
			if _, err := tx.ExecContext(t.Context(), `UPDATE public.orm_users SET nickname=$1 WHERE id=$2`, "stored by SQL", parent.ID); err != nil {
				return err
			}
			parent.Name = "Unsaved after update"
			parent.Age = 150
			parent.Active = true
			parent.Nickname = nil
			parent.ID = 0
			return nil
		}))
		stored, err := c.QueryUser().Where(orm.Eq("Email", "returned-saved@example.test")).First(t.Context())
		check(t, err)
		if !reflect.DeepEqual(user, stored) || user.Name != "Saved update" || user.Age != 0 || user.Active || user.Nickname == nil || *user.Nickname != "stored by SQL" {
			t.Fatal("returned parent lost saved transaction updates")
		}
	})
	t.Run("UUIDMutableScalarsAndRetainedCallbackPointer", func(t *testing.T) {
		nick := "stored"
		account := models.Account{Label: "UUID returned", Group: "returned", Nick: &nick, Payload: []byte{1, 2}, Private: "stored sensitive", Token: "stored write-only"}
		var createdID uuid.UUID
		var retained *models.Account
		check(t, account.CreateGraph(t.Context(), c, func(tx *models.Client, parent *models.Account) error {
			createdID = parent.ID
			retained = parent
			parent.Label = "Unsaved"
			parent.Private = "unsaved sensitive"
			parent.Token = "unsaved write-only"
			parent.Computed = "unsaved computed"
			parent.Payload[0] = 9
			*parent.Nick = "unsaved"
			parent.ID = uuid.New()
			return nil
		}))
		stored, err := c.QueryAccount().Where(orm.Eq("ID", createdID)).First(t.Context())
		check(t, err)
		if !reflect.DeepEqual(account, stored) || account.ID != createdID || account.Label != "UUID returned" || account.Token != "" || account.Computed != "server" || account.Private != "stored sensitive" || account.Payload[0] != 1 || *account.Nick != "stored" {
			t.Fatal("UUID/scalar edits escaped final refresh")
		}
		retained.Label = "After return"
		retained.Payload[0] = 7
		*retained.Nick = "after return"
		if account.Label != "UUID returned" || account.Payload[0] != 1 || *account.Nick != "stored" {
			t.Fatal("returned state aliases callback-owned memory")
		}
	})
	t.Run("CallbackErrorRollsBackSavedUpdatesAndChildren", func(t *testing.T) {
		nick := "original"
		user := models.User{Name: "Rollback original", Email: "returned-rollback@example.test", Age: 8, Nickname: &nick}
		original := user
		abort := errors.New("callback rejected")
		var createdID, childID int
		err := user.CreateGraph(t.Context(), c, func(tx *models.Client, parent *models.User) error {
			createdID = parent.ID
			parent.Name = "Saved but rolled back"
			parent.Age = 0
			if err := parent.Update(t.Context(), tx); err != nil {
				return err
			}
			child := models.Order{UserID: &createdID, Total: 4}
			if err := child.Create(t.Context(), tx); err != nil {
				return err
			}
			childID = child.ID
			parent.ID = 0
			*parent.Nickname = "unsaved callback value"
			return abort
		})
		if !errors.Is(err, abort) || !reflect.DeepEqual(user, original) || user.HasSnapshot() || nick != "original" {
			t.Fatal("failed graph published parent state", err)
		}
		if ok, err := c.QueryUser().WithDeleted().Where(orm.Eq("ID", createdID)).Exists(t.Context()); err != nil || ok {
			t.Fatal("parent was committed after callback failure", err)
		}
		if ok, err := c.QueryOrder().Where(orm.Eq("ID", childID)).Exists(t.Context()); err != nil || ok {
			t.Fatal("child was committed after callback failure", err)
		}
	})
	t.Run("MissingParentAbortsBeforeCommit", func(t *testing.T) {
		user := models.User{Name: "Purged parent", Email: "returned-purged@example.test"}
		var childID int
		err := user.CreateGraph(t.Context(), c, func(tx *models.Client, parent *models.User) error {
			child := models.Order{Total: 5}
			if err := child.Create(t.Context(), tx); err != nil {
				return err
			}
			childID = child.ID
			return parent.Purge(t.Context(), tx)
		})
		if !errors.Is(err, orm.ErrNotFound) || user.ID != 0 || user.HasSnapshot() {
			t.Fatal("missing parent was published", err)
		}
		if ok, err := c.QueryOrder().Where(orm.Eq("ID", childID)).Exists(t.Context()); err != nil || ok {
			t.Fatal("final parent read failure did not roll back children", err)
		}
	})
	t.Run("SavedSoftDeletionIsReflected", func(t *testing.T) {
		user := models.User{Name: "Soft-deleted parent", Email: "returned-soft@example.test"}
		check(t, user.CreateGraph(t.Context(), c, func(tx *models.Client, parent *models.User) error {
			if err := parent.Delete(t.Context(), tx); err != nil {
				return err
			}
			parent.DeletedAt = nil
			return nil
		}))
		stored, err := c.QueryUser().WithDeleted().Where(orm.Eq("ID", user.ID)).First(t.Context())
		check(t, err)
		if user.DeletedAt == nil || !reflect.DeepEqual(user, stored) {
			t.Fatal("soft-delete state lost on graph refresh")
		}
		if ok, err := c.QueryUser().Where(orm.Eq("ID", user.ID)).Exists(t.Context()); err != nil || ok {
			t.Fatal("soft-deleted graph parent became visible", err)
		}
	})
}
