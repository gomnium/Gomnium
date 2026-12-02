package models

import (
	"github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
	"time"
)

// NativeEmployee exercises the application model API, not authored Ent schemas.
type NativeEmployee struct {
	orm.Model
	ID           int
	Name         string `orm:"required;maxlen:80"`
	Description  string
	Password     string
	Age          int         `orm:"min:0;max:150"`
	Salary       orm.Decimal `orm:"default:0.00"`
	Active       bool        `orm:"default:true"`
	BirthDate    *orm.Date
	WorkStart    orm.Time  `orm:"default:00:00:00"`
	CreatedAt    time.Time `orm:"default:now"`
	Status       string    `orm:"default:active"`
	Skills       orm.Set   `orm:"default:[]"`
	PublicID     uuid.UUID `orm:"default:new;unique;immutable"`
	Extra        *orm.JSON
	DepartmentID *int
	Department   *Department      `orm:"relation:belongsTo;ref:NativeEmployees;fk:DepartmentID"`
	Projects     []*NativeProject `orm:"relation:manyToMany;ref:Employees"`
}

// NativeProject is a relationship target; Skills above remains a finite Set.
type NativeProject struct {
	orm.Model
	ID        int
	Name      string
	Employees []*NativeEmployee `orm:"relation:manyToMany;ref:Projects"`
}
