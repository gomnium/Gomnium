package models

import (
	"github.com/gomnium/gomnium/orm"
	"time"
)

type User struct {
	orm.Model `orm:"schema:public;table:orm_users"`
	ID        int
	Name      string `orm:"required;minlen:1;maxlen:80"`
	Email     string `orm:"unique;column:email_address"`
	Active    bool   `orm:"default:true"`
	Age       int    `orm:"min:0;max:150"`
	Code      string `orm:"immutable"`
	Nickname  *string
	DeletedAt *time.Time `orm:"softdelete"`
	Orders    []*Order   `orm:"relation:hasMany;ref:User"`
	Address   *Address   `orm:"relation:hasOne;ref:User"`
	Roles     []*Role    `orm:"relation:manyToMany;ref:Users"`
}
