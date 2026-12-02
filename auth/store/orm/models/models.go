// Package models declares the Auth ORM graph. Atlas history remains authoritative
// for deployed schemas. Receipts retain their existing composite SQL key.
package models

import (
	"time"

	"github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
)

type User struct {
	orm.Model      `orm:"schema:public;table:gomnium_auth_users"`
	ID             uuid.UUID `orm:"default:new"`
	Status         string    `orm:"default:enabled"`
	DisplayName    string    `orm:"default:"`
	ContactEmail   string    `orm:"default:"`
	SessionVersion int64     `orm:"default:1"`
	CreatedAt      time.Time `orm:"default:now"`
	UpdatedAt      time.Time `orm:"default:now"`
	DisabledAt     *time.Time
	Identities     []*Identity `orm:"relation:hasMany;ref:User"`
	Credential     *Credential `orm:"relation:hasOne;ref:User"`
}

type Identity struct {
	orm.Model             `orm:"schema:public;table:gomnium_auth_identities"`
	ID                    uuid.UUID `orm:"default:new"`
	UserID                uuid.UUID
	Provider              string    `orm:"collation:C;unique:gomnium_auth_identities_provider_issuer_subject_key"`
	Issuer                string    `orm:"collation:C;unique:gomnium_auth_identities_provider_issuer_subject_key"`
	Subject               string    `orm:"collation:C;unique:gomnium_auth_identities_provider_issuer_subject_key"`
	Active                bool      `orm:"default:true"`
	Revision              int64     `orm:"default:1"`
	ProviderEmail         string    `orm:"default:"`
	ProviderEmailVerified bool      `orm:"default:false"`
	DisplayName           string    `orm:"default:"`
	LinkedAt              time.Time `orm:"default:now"`
	LastAuthenticatedAt   *time.Time
	User                  *User `orm:"relation:belongsTo;ref:Identities;fk:UserID"`
}

type Credential struct {
	orm.Model         `orm:"schema:public;table:gomnium_auth_local_credentials"`
	ID                uuid.UUID `orm:"column:user_id;immutable"`
	LoginIdentifier   string    `orm:"collation:C;unique"`
	PasswordHash      string    `orm:"sensitive" json:"-"`
	Revision          uuid.UUID
	PasswordUpdatedAt time.Time `orm:"default:now"`
	CreatedAt         time.Time `orm:"default:now"`
	UpdatedAt         time.Time `orm:"default:now"`
	User              *User     `orm:"relation:belongsTo;ref:Credential;fk:ID"`
}
