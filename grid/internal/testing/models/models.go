// Package models is the executed Grid integration fixture, not an application.
package models

import (
	"github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
	"time"
)

type Employee struct {
	orm.Model    `orm:"table:grid_employees"`
	ID           int
	PublicID     uuid.UUID `orm:"default:new;unique;immutable"`
	FirstName    string    `orm:"required;minlen:1;maxlen:80" json:"first_name"`
	Status       string    `orm:"default:active"`
	Salary       int
	Active       bool `orm:"default:true"`
	BirthDate    *time.Time
	DepartmentID *int
	Secret       string      `orm:"sensitive"`
	Token        string      `orm:"writeonly"`
	Private      string      `json:"-"`
	Department   *Department `orm:"relation:belongsTo;ref:Employees;fk:DepartmentID"`
	Profile      *Profile    `orm:"relation:hasOne;ref:Employee"`
	Skills       []*Skill    `orm:"relation:manyToMany;ref:Employees"`
}
type Department struct {
	NativeEmployees []*NativeEmployee `orm:"relation:hasMany;ref:Department"`
	orm.Model       `orm:"table:grid_departments"`
	ID              int
	Name            string      `orm:"unique"`
	Employees       []*Employee `orm:"relation:hasMany;ref:Department"`
}
type Skill struct {
	orm.Model `orm:"table:grid_skills"`
	ID        int
	Name      string
	Employees []*Employee `orm:"relation:manyToMany;ref:Skills"`
}
type Profile struct {
	orm.Model  `orm:"table:grid_profiles"`
	ID         int
	EmployeeID int
	Bio        string
	Employee   *Employee `orm:"relation:belongsTo;ref:Profile;fk:EmployeeID"`
}
