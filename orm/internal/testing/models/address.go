package models

import (
	"github.com/gomnium/gomnium/orm"
)

type Address struct {
	orm.Model `orm:"schema:public;table:orm_addresses"`
	ID        int
	UserID    *int
	City      string
	User      *User `orm:"relation:belongsTo;ref:Address;fk:UserID"`
}
