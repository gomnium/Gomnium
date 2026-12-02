package orm

import "encoding/json"

// Metadata is a generated read-only inventory for consumers such as Grid. It
// contains public and protected fields, never private/write-only or json:"-" fields.
// Discovery is not authorization. Names are generated facade allowlist keys.
// Each call to a generated ORMMetadata returns an independent snapshot.
type Metadata struct {
	ID                                           string
	Title, TitleKey, Description, DescriptionKey string
	Fields                                       []FieldDescriptor
}

type Choice struct {
	Value    string `json:"value"`
	LabelKey string `json:"labelKey,omitempty"`
}

// Exposure classifies generated public interface eligibility, never a grant.
// The zero value is Public for compatibility with existing model inventories.
type Exposure string

const (
	Public    Exposure = ""
	Protected Exposure = "protected"
	Private   Exposure = "private"
)

type FieldDescriptor struct {
	Exposure                                                Exposure `json:",omitempty"`
	Precision, Scale                                        int
	Values                                                  []string
	Choices                                                 []Choice
	MinSelections, MaxSelections                            *int
	Immutable, WriteOnly, Sensitive                         bool
	JSONType, DatabaseType                                  string
	ID, Name, Type, Storage                                 string
	Label, LabelKey, Description, DescriptionKey            string
	Nullable, Required, ReadOnly, Primary, Unique, Sortable bool
	Default                                                 json.RawMessage `json:",omitempty"`
	Min, Max                                                string
	MinLength, MaxLength                                    *int
	Relation                                                *RelationDescriptor
}

// RelationDescriptor describes one edge, without recursive graph traversal or
// an inferred display label. Grid never implicitly loads these collections.
type RelationDescriptor struct {
	Kind, Target, ForeignKey, ValueType string
	Multiple                            bool
	Owning, Required                    bool
}
