// Package models declares RBAC's authoritative Gomnium ORM graph. UserID refers
// to the existing Auth UUID; the separate Atlas history adds the cross-graph FK.
package models

import (
	"github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
	"time"
)

type Role struct {
	orm.Model   `orm:"schema:public;table:gomnium_rbac_roles"`
	ID          uuid.UUID `orm:"default:new"`
	Key         string    `orm:"unique;collation:C;immutable"`
	Name        string
	Description string `orm:"default:"`
	ParentID    *uuid.UUID
	CreatedAt   time.Time         `orm:"default:now"`
	UpdatedAt   time.Time         `orm:"default:now"`
	Parent      *Role             `orm:"relation:belongsTo;ref:Children;fk:ParentID"`
	Children    []*Role           `orm:"relation:hasMany;ref:Parent"`
	UserRoles   []*UserRole       `orm:"relation:hasMany;ref:Role"`
	Grants      []*RolePermission `orm:"relation:hasMany;ref:Role"`
}
type Permission struct {
	orm.Model   `orm:"schema:public;table:gomnium_rbac_permissions"`
	ID          uuid.UUID         `orm:"default:new"`
	Key         string            `orm:"unique;collation:C;immutable"`
	Description string            `orm:"default:"`
	Grants      []*RolePermission `orm:"relation:hasMany;ref:Permission"`
}
type UserRole struct {
	orm.Model `orm:"schema:public;table:gomnium_rbac_user_roles"`
	ID        uuid.UUID `orm:"default:new"`
	UserID    uuid.UUID `orm:"unique:gomnium_rbac_user_role"`
	RoleID    uuid.UUID `orm:"unique:gomnium_rbac_user_role"`
	CreatedAt time.Time `orm:"default:now"`
	Role      *Role     `orm:"relation:belongsTo;ref:UserRoles;fk:RoleID"`
}
type RolePermission struct {
	orm.Model    `orm:"schema:public;table:gomnium_rbac_role_permissions"`
	ID           uuid.UUID   `orm:"default:new"`
	RoleID       uuid.UUID   `orm:"unique:gomnium_rbac_role_permission"`
	PermissionID uuid.UUID   `orm:"unique:gomnium_rbac_role_permission"`
	Role         *Role       `orm:"relation:belongsTo;ref:Grants;fk:RoleID"`
	Permission   *Permission `orm:"relation:belongsTo;ref:Grants;fk:PermissionID"`
}

// PolicyLock is a singleton database synchronization row, created only by Atlas.
// Its permanent ManagementKey makes bootstrap one-use even after role deletion.
type PolicyLock struct {
	orm.Model     `orm:"schema:public;table:gomnium_rbac_policy"`
	ID            int
	ManagementKey string `orm:"default:"`
}
