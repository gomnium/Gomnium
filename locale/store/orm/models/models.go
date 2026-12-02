// Package models contains Locale's authoritative Gomnium ORM declarations.
package models

import (
	"github.com/gomnium/gomnium/orm"
	"time"
)

type Language struct {
	orm.Model    `orm:"schema:public;table:gomnium_locale_languages"`
	ID           int
	Tag          string `orm:"unique;immutable;collation:C"`
	Name         string
	Enabled      bool
	IsDefault    bool
	FallbackID   *int
	Fallback     *Language      `orm:"relation:belongsTo;ref:Dependents;fk:FallbackID"`
	Dependents   []*Language    `orm:"relation:hasMany;ref:Fallback"`
	Messages     []*Message     `orm:"relation:hasMany;ref:SourceLanguage"`
	Translations []*Translation `orm:"relation:hasMany;ref:Language"`
}
type Message struct {
	orm.Model        `orm:"schema:public;table:gomnium_locale_messages"`
	ID               int
	Key              string `orm:"unique;immutable;collation:C"`
	SourceLanguageID int
	Definition       string
	Revision         string
	Obsolete         bool
	SourceLanguage   *Language      `orm:"relation:belongsTo;ref:Messages;fk:SourceLanguageID"`
	Translations     []*Translation `orm:"relation:hasMany;ref:Message"`
}
type Translation struct {
	orm.Model      `orm:"schema:public;table:gomnium_locale_translations"`
	ID             int
	MessageID      int `orm:"unique:gomnium_locale_message_language"`
	LanguageID     int `orm:"unique:gomnium_locale_message_language"`
	Payload        string
	Status         string
	SourceRevision string
	UpdatedAt      time.Time              `orm:"default:now"`
	Message        *Message               `orm:"relation:belongsTo;ref:Translations;fk:MessageID"`
	Language       *Language              `orm:"relation:belongsTo;ref:Translations;fk:LanguageID"`
	History        []*TranslationRevision `orm:"relation:hasMany;ref:Translation"`
}

// TranslationRevision is append-only through Store; no deletion API is supplied.
type TranslationRevision struct {
	orm.Model     `orm:"schema:public;table:gomnium_locale_history"`
	ID            int
	TranslationID int
	Payload       string
	Action        string
	Actor         string
	ModifiedAt    time.Time    `orm:"default:now"`
	Translation   *Translation `orm:"relation:belongsTo;ref:History;fk:TranslationID"`
}

// CatalogState is inserted explicitly by Atlas. Its row serializes all writers
// and consistent snapshot reads across application processes.
type CatalogState struct {
	orm.Model `orm:"schema:public;table:gomnium_locale_state"`
	ID        int
	Version   int64 `orm:"default:0"`
}
