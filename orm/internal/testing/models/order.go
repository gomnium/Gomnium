package models

import (
	"github.com/gomnium/gomnium/orm"
)

type Order struct {
	orm.Model `orm:"schema:public;table:orm_orders"`
	ID        int
	UserID    *int
	Total     float64 `orm:"min:0"`
	User      *User   `orm:"relation:belongsTo;ref:Orders;fk:UserID"`
}
