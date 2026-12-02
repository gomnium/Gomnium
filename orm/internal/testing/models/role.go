package models

import (
	"github.com/gomnium/gomnium/orm"
)

type Role struct {
	orm.Model   `orm:"schema:public;table:orm_roles"`
	ID          int
	Name        string
	Users       []*User       `orm:"relation:manyToMany;ref:Roles;join:orm_role_users"`
	Permissions []*Permission `orm:"relation:manyToMany;ref:Roles"`
	Parents     []*Role       `orm:"relation:manyToMany;ref:Children"`
	Children    []*Role       `orm:"relation:manyToMany;ref:Parents"`
}
