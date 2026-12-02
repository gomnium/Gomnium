package models

import (
	"github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
)

type Account struct {
	orm.Model `orm:"table:orm_accounts;schema:public"`
	ID        uuid.UUID `orm:"default:new"`
	Label     string    `orm:"unique:account_label_pair;collation:C"`
	Group     string    `orm:"unique:account_label_pair"`
	Nick      *string
	Payload   []byte
	Private   string `orm:"sensitive" json:"-"`
	Token     string `orm:"writeonly"`
	Computed  string `orm:"readonly;default:server"`
}
