package models

import (
	"github.com/gomnium/gomnium/orm"
)

type Permission struct {
	orm.Model `orm:"schema:public;table:orm_permissions"`
	ID        int
	Name      string
	Roles     []*Role `orm:"relation:manyToMany;ref:Permissions;join:orm_permission_roles"`
}
