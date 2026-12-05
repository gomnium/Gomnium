// Package grid provides immutable table schemas and authorized, bounded queries.
// Sources own row restrictions and execution; Grid owns validation and projection.
package grid

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/orm"
)

var (
	ErrConfiguration = errors.New("grid: invalid configuration")
	ErrQuery         = errors.New("grid: invalid query")
	ErrDenied        = errors.New("grid: access denied")
	ErrSource        = errors.New("grid: source failure")
)

const Version = "1"

// MaxResponseBytes bounds projected value JSON per page (8 MiB).
const MaxResponseBytes = 8 << 20

type Type string

const (
	String   Type = "string"
	LongText Type = "text"
	Integer  Type = "integer"
	Float    Type = "float"
	Decimal  Type = "decimal"
	Boolean  Type = "boolean"
	Date     Type = "date"
	Time     Type = "time"
	DateTime Type = "datetime"
	Enum     Type = "enum"
	Set      Type = "set"
	UUID     Type = "uuid"
	JSON     Type = "json"
	Relation Type = "relation"
)

type Operator string

const (
	Eq           Operator = "eq"
	Ne           Operator = "ne"
	Contains     Operator = "contains"
	ContainsFold Operator = "containsFold"
	StartsWith   Operator = "startsWith"
	EndsWith     Operator = "endsWith"
	In           Operator = "in"
	GT           Operator = "gt"
	GTE          Operator = "gte"
	LT           Operator = "lt"
	LTE          Operator = "lte"
	Between      Operator = "between"
	Before       Operator = "before"
	After        Operator = "after"
	IsNull       Operator = "isNull"
	IsNotNull    Operator = "isNotNull"
	ContainsAny  Operator = "containsAny"
	ContainsAll  Operator = "containsAll"
	IsEmpty      Operator = "isEmpty"
	HasAny       Operator = "hasAny"
	HasAll       Operator = "hasAll"
	Exists       Operator = "exists"
	NotExists    Operator = "notExists"
)

type Direction string

const (
	Asc  Direction = "asc"
	Desc Direction = "desc"
)

type Sort struct {
	Field     string    `json:"field"`
	Direction Direction `json:"direction"`
	Nulls     string    `json:"nulls,omitempty"`
}
type DefaultSort struct {
	Direction Direction `json:"direction"`
	Priority  int       `json:"priority"`
}
type View string

const (
	Table  View = "table"
	Detail View = "detail"
	Create View = "create"
	Update View = "update"
	Export View = "export"
)

type Views struct {
	Table  bool `json:"table"`
	Detail bool `json:"detail"`
	Create bool `json:"create"`
	Update bool `json:"update"`
	Export bool `json:"export"`
}
type Relationship struct {
	Kind      string `json:"kind"`
	Target    string `json:"target"`
	ValueType Type   `json:"valueType"`
	Multiple  bool   `json:"multiple"`
	// AllowedFields describes only explicitly authorized nested IDs. V1 does not
	// expand edges in table rows. Options are separately bounded target Grid queries.
	AllowedFields []string              `json:"allowedFields,omitempty"`
	OptionsRoute  string                `json:"optionsRoute,omitempty"`
	Assignment    *AssignmentDescriptor `json:"assignment,omitempty"`
}

// AssignmentDescriptor describes how to build a permitted relation input.
// An options route alone never makes the relation writable.
type AssignmentDescriptor struct {
	Input      string `json:"input"`
	ValueField string `json:"valueField"`
	LabelField string `json:"labelField"`
	Create     bool   `json:"create"`
	Update     bool   `json:"update"`
}

// Field is source-owned capability metadata. Grid overrides may narrow but never
// invent capabilities. Sensitive/private fields must be absent from Describe.
type Choice struct {
	Value    string `json:"value"`
	LabelKey string `json:"labelKey,omitempty"`
}

type Field struct {
	Exposure       orm.Exposure    `json:"exposure,omitempty"`
	JSONType       string          `json:"jsonType,omitempty"`
	Choices        []Choice        `json:"choices,omitempty"`
	MinSelections  *int            `json:"minSelections,omitempty"`
	MaxSelections  *int            `json:"maxSelections,omitempty"`
	ID             string          `json:"id"`
	Type           Type            `json:"type"`
	Label          string          `json:"label,omitempty"`
	LabelKey       string          `json:"labelKey,omitempty"`
	Description    string          `json:"description,omitempty"`
	DescriptionKey string          `json:"descriptionKey,omitempty"`
	Nullable       bool            `json:"nullable"`
	RoleRequired   Requirement     `json:"roleRequired,omitzero"`
	Required       bool            `json:"required,omitempty"`
	ReadOnly       bool            `json:"readOnly,omitempty"`
	Primary        bool            `json:"primary,omitempty"`
	Unique         bool            `json:"unique,omitempty"`
	Default        json.RawMessage `json:"default,omitempty"`
	Min            string          `json:"min,omitempty"`
	Max            string          `json:"max,omitempty"`
	MinLength      *int            `json:"minLength,omitempty"`
	MaxLength      *int            `json:"maxLength,omitempty"`
	Pattern        string          `json:"pattern,omitempty"`
	Precision      int             `json:"precision,omitempty"`
	Scale          int             `json:"scale,omitempty"`
	Values         []string        `json:"values,omitempty"`
	Sortable       bool            `json:"sortable"`
	SortDirections []Direction     `json:"sortDirections,omitempty"`
	NullOrders     []string        `json:"nullOrders,omitempty"`
	DefaultSort    *DefaultSort    `json:"defaultSort,omitempty"`

	ConfirmDateFilter bool          `json:"confirmDateFilter,omitempty"`
	ShowQuickFilter   bool          `json:"showQuickFilter,omitempty"`
	Filterable        bool          `json:"filterable"`
	FilterOperators   []Operator    `json:"filterOperators,omitempty"`
	Searchable        bool          `json:"searchable,omitempty"`
	Visible           bool          `json:"visible"`
	Views             Views         `json:"views"`
	Position          int           `json:"position"`
	Width             string        `json:"width,omitempty"`
	Component         string        `json:"component,omitempty"`
	Relation          *Relationship `json:"relation,omitempty"`
}
type Description struct {
	// StableOrder is a server-defined unique tuple, independent of client sorting.
	StableOrder []Sort

	Fields                                       []Field
	Title, TitleKey, Description, DescriptionKey string
}
type Row map[string]any

// Source is a trusted concurrent dependency. Fetch must apply source-level tenant/
// ownership restrictions before filtering, ordering and pagination. Never filter
// or paginate a whole database table in Go. Return detached rows; no shared maps.
// Grid projects every returned row even for custom sources.
type Source interface {
	Describe() (Description, error)
	Fetch(context.Context, auth.Principal, Criteria) ([]Row, error)
}
type Counter interface {
	Count(context.Context, auth.Principal, Criteria) (int, error)
}

// Criteria is an owned validated query snapshot. Count receives the same filters
// and principal as Fetch, with Limit/Offset zero. Fields includes authorized
// internal callback and identity dependencies; it is not a frontend projection.
type Criteria struct {
	// StableOrder is source-defined technical ordering, never request input.
	StableOrder []Sort

	Fields        []string
	Filter        *Expression
	Sort          []Sort
	Limit, Offset int
}

// Expression is a bounded AST. Exactly one of And, Or or Field must be set.
// Value is strict JSON; list/range operators require arrays.
type Expression struct {
	And      []Expression    `json:"and,omitempty"`
	Or       []Expression    `json:"or,omitempty"`
	Field    string          `json:"field,omitempty"`
	Operator Operator        `json:"operator,omitempty"`
	Value    json.RawMessage `json:"value,omitempty"`
}
type Request struct {
	Page     int         `json:"page,omitempty"`
	PageSize int         `json:"pageSize,omitempty"`
	Sort     []Sort      `json:"sort,omitzero"`
	Filters  *Expression `json:"filters,omitempty"`
	Search   string      `json:"q,omitempty"`
}
type Pagination struct {
	Page        int  `json:"page"`
	PageSize    int  `json:"pageSize"`
	TotalRows   *int `json:"totalRows,omitempty"`
	TotalPages  *int `json:"totalPages,omitempty"`
	HasNext     bool `json:"hasNext"`
	HasPrevious bool `json:"hasPrevious"`
}
type Record struct {
	Key string `json:"key,omitempty"`

	Values  Row                     `json:"values"`
	Actions map[string]Availability `json:"actions,omitempty"`
}
type Page struct {
	Columns []string `json:"columns,omitempty"`

	Version       string             `json:"version"`
	GridID        string             `json:"gridId"`
	SchemaVersion string             `json:"schemaVersion"`
	Rows          []Record           `json:"rows"`
	Pagination    Pagination         `json:"pagination"`
	Applied       Request            `json:"applied"`
	Actions       []ActionDescriptor `json:"actions,omitempty"`
}
type Presentation struct {
	StripedRows               bool   `json:"stripedRows,omitempty"`
	PersistentQuickFilter     bool   `json:"persistentQuickFilter,omitempty"`
	QuickFiltersAlwaysVisible bool   `json:"quickFiltersAlwaysVisible,omitempty"`
	ID                        string `json:"id"`
	Title                     string `json:"title,omitempty"`
	TitleKey                  string `json:"titleKey,omitempty"`
	Subtitle                  string `json:"subtitle,omitempty"`
	SubtitleKey               string `json:"subtitleKey,omitempty"`
	Description               string `json:"description,omitempty"`
	DescriptionKey            string `json:"descriptionKey,omitempty"`
	Help                      string `json:"help,omitempty"`
	HelpKey                   string `json:"helpKey,omitempty"`
	EmptyKey                  string `json:"emptyKey,omitempty"`
	ShowTitle                 bool   `json:"showTitle"`
	ShowDescription           bool   `json:"showDescription"`
	RowSelection              bool   `json:"rowSelection"`
	RowActions                bool   `json:"rowActions"`
	RowActionsPosition        string `json:"rowActionsPosition,omitempty"`
	Pagination                bool   `json:"pagination"`
	Filtering                 bool   `json:"filtering"`
	AdvancedFilter            bool   `json:"advancedFilter"`
	QuickSearch               bool   `json:"quickSearch"`
	PageSize                  int    `json:"pageSize"`
	AllowedPageSizes          []int  `json:"allowedPageSizes"`
	MaxPageSize               int    `json:"maxPageSize"`
	Count                     bool   `json:"count"`
}
type Schema struct {
	RowKey bool `json:"rowKey,omitempty"`

	Version       string             `json:"version"`
	SchemaVersion string             `json:"schemaVersion"`
	Grid          Presentation       `json:"grid"`
	Fields        []Field            `json:"fields"`
	Columns       []string           `json:"columns"`
	DefaultSort   []Sort             `json:"defaultSort"`
	Actions       []ActionDescriptor `json:"actions,omitempty"`
}

// FieldOptions customize existing fields only. Nil pointers preserve source
// defaults. Hidden table fields lose default search/filter/client-sort eligibility. Explicit
// source-supported opt-ins still require independent permissions.
type FieldOptions struct {
	// ConfirmDateFilter asks clients to wait for Apply on date and datetime ranges.
	ConfirmDateFilter bool
	// Deprecated: individual columns no longer open filters independently.
	ShowQuickFilter bool
	Values          []string

	ID                                                             string
	Type                                                           Type
	Label, LabelKey, Description, DescriptionKey, Width, Component string
	Position                                                       *int
	Sortable, Filterable, Searchable                               *bool
	Views                                                          *Views
	DefaultSort                                                    *DefaultSort
	Operators                                                      []Operator
	SortMapping                                                    string
}

func Bool(v bool) *bool   { return &v }
func Position(v int) *int { return &v }

// Config is cloned by New. All behavior is immutable afterwards. Policy and
// callbacks remain trusted application dependencies and must be race-safe.
type Config struct {
	// WriteFields opts into PrepareWrite. Supply grid field IDs, including
	// relations by their field ID. Assignment.Input names their DTO property.
	// A nil list preserves existing schemas but does not enable PrepareWrite.
	WriteFields    []string
	RequiredInputs []string // Fields whose write handler enforces role requirements.
	StripedRows    bool
	// PersistentQuickFilter restores column filters when returning to this view.
	PersistentQuickFilter bool
	// QuickFiltersAlwaysVisible keeps supported column filters open in clients.
	QuickFiltersAlwaysVisible bool
	// RowActionsPosition optionally places the action column on the left or right (default).
	RowActionsPosition string
	ControllerID       string
	Identity           *Identity

	ID, Title, TitleKey, Subtitle, SubtitleKey, Description, DescriptionKey, Help, HelpKey, EmptyKey                              string
	HideTitle, HideDescription, DisablePagination, DisableFiltering, DisableAdvancedFilter, DisableQuickSearch, DisableRowActions bool
	RowSelection                                                                                                                  bool
	PageSize, MaxPageSize                                                                                                         int
	AllowedPageSizes                                                                                                              []int
	DefaultSort                                                                                                                   []Sort
	Columns                                                                                                                       []string
	Fields                                                                                                                        []FieldOptions
	ReturnCount                                                                                                                   *bool
	Policy                                                                                                                        Policy
	Actions                                                                                                                       []Action
	Relations                                                                                                                     []RelationOptions
	SourceLanguage                                                                                                                string
	PublicText, ExternalText                                                                                                      bool
}
type Placement string

const (
	Toolbar      Placement = "toolbar"
	RowPlacement Placement = "row"
	Selection    Placement = "selection"
)

type Availability struct {
	Enabled   bool   `json:"enabled"`
	ReasonKey string `json:"reasonKey,omitempty"`
}
type ActionDescriptor struct {
	ViewRoute string    `json:"viewRoute,omitempty"`
	ID        string    `json:"id"`
	LabelKey  string    `json:"labelKey,omitempty"`
	Icon      string    `json:"icon,omitempty"`
	Placement Placement `json:"placement"`
	Route     string    `json:"route,omitempty"`
	Enabled   bool      `json:"enabled"`
	Confirm   bool      `json:"confirm,omitempty"`
	Emphasis  string    `json:"emphasis,omitempty"`
	Export    bool      `json:"export,omitempty"`
	ReasonKey string    `json:"reasonKey,omitempty"`
}

// Action is absent unless explicitly supplied. A configured action requires a
// finalized binding when executable. Permanently disabled descriptors may omit
// all execution configuration. Disabled/hide never authorizes a Controller route.
type Action struct {
	// ViewRoute optionally names a host UI destination for this action.
	ViewRoute string
	// ControllerID defaults to Config.ControllerID (itself defaulting to Grid ID).
	// AliasFor deliberately names a different authored Controller action ID.
	ControllerID, AliasFor string

	// AllowedReasonKeys is a fixed safe Locale-key vocabulary for predicates.
	AllowedReasonKeys []string

	ID, LabelKey, Icon, Route, Emphasis, DisabledReasonKey string
	Placement                                              Placement
	Enabled, HideUnavailable, Confirm, Export              bool
	Binding                                                *controller.BoundAction
	Fields                                                 []string
	// EvaluateBatch runs at most once per action/page after resource/field policy.
	// Returned length must match rows. Fields is the exact safe input projection.
	EvaluateBatch func(context.Context, auth.Principal, string, []Row) ([]Availability, error)
	CanExecute    func(context.Context, auth.Principal, string, Row) (Availability, error)
	Available     func(context.Context, auth.Principal, string) (Availability, error)
}

// RelationOptions couples a discovered edge to an independently authorized
// target Grid. Target value/label fields require independent Read permission;
// table visibility is not required. Search requires an explicit filter capability; no templates or arbitrary nested paths are evaluated.
type RelationOptions struct {
	// Assignment describes the owning form's input for this relation.
	// An options lookup alone does not make an association writable.
	Assignment             *RelationAssignment
	Field                  string
	Target                 *Grid
	ValueField, LabelField string
	Binding                *controller.BoundAction
	Route                  string
}

// RelationAssignment describes an existing mutation input on the owning record.
type RelationAssignment struct {
	Input          string
	Create, Update bool
}
