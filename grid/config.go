package grid

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/orm"
)

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
var fieldPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)
var widthPattern = regexp.MustCompile(`^([1-9][0-9]{0,3})(px|%|rem)?$`)
var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-z][a-z0-9_-]*)*$`)

// Grid owns immutable configuration, never source/client lifetime. Sources,
// policies and callbacks may be shared but must be safe for concurrent use.
type Grid struct {
	writeInputs         map[string]string // DTO property -> scalar or relation field ID.
	requiredInputs      map[string]bool
	resolveRequirements RequirementResolver
	controllerID        string
	identity            *Identity
	stableOrder         []Sort

	presentation Presentation
	fields       []Field
	byID         map[string]int
	source       Source
	policy       Policy
	sort         []Sort
	actions      []Action
	relations    map[string]RelationOptions
	messages     []locale.Descriptor
	sortMappings map[string]string
}

func invalid(s string) error    { return fmt.Errorf("%w: %s", ErrConfiguration, s) }
func queryError(s string) error { return fmt.Errorf("%w: %s", ErrQuery, s) }
func cloneJSON[T any](v T) T {
	b, _ := json.Marshal(v)
	var out T
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	_ = d.Decode(&out)
	return out
}

// OperatorsFor lists the logical type vocabulary. Sources advertise only the
// subset they actually execute; it is never a claim of ORM support by itself.
func OperatorsFor(t Type, nullable bool) []Operator {
	var ops []Operator
	switch t {
	case String, LongText:
		ops = []Operator{Eq, Ne, Contains, ContainsFold, StartsWith, EndsWith, In}
	case Integer, Float, Decimal:
		ops = []Operator{Eq, Ne, GT, GTE, LT, LTE, Between, In}
	case Boolean:
		ops = []Operator{Eq}
	case Date, Time, DateTime:
		ops = []Operator{Eq, Ne, Before, After, Between, In}
	case Enum:
		ops = []Operator{Eq, Ne, In}
	case Set:
		ops = []Operator{ContainsAny, ContainsAll, IsEmpty}
	case UUID:
		ops = []Operator{Eq, Ne, In}
	}
	if nullable {
		ops = append(ops, IsNull, IsNotNull)
	}
	return ops
}
func validType(t Type) bool {
	return slices.Contains([]Type{String, LongText, Integer, Float, Decimal, Boolean, Date, Time, DateTime, Enum, Set, UUID, JSON, Relation}, t)
}

// New validates and freezes configuration. Setup errors never wait for a request.
func New(c Config, s Source) (*Grid, error) {
	if !idPattern.MatchString(c.ID) || auth.Nil(s) || auth.Nil(c.Policy) {
		return nil, invalid("ID, Source and explicit Policy are required")
	}
	d, err := s.Describe()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrConfiguration, err)
	}
	if len(d.Fields) == 0 || len(d.Fields) > 256 {
		return nil, invalid("source field count")
	}
	if data, err := json.Marshal(d); err != nil || len(data) > 1<<20 {
		return nil, invalid("nonserializable source metadata")
	}
	g := &Grid{source: s, policy: c.Policy, fields: cloneJSON(d.Fields), byID: map[string]int{}, relations: map[string]RelationOptions{}, sortMappings: map[string]string{}}
	switch p := c.Policy.(type) {
	case PublicPolicy:
		p.Fields = slices.Clone(p.Fields)
		g.policy = p
	case *PublicPolicy:
		copy := *p
		copy.Fields = slices.Clone(p.Fields)
		g.policy = copy
	}
	if c.RowActionsPosition != "" && c.RowActionsPosition != "left" && c.RowActionsPosition != "right" {
		return nil, invalid("row actions position")
	}
	if c.PageSize == 0 {
		c.PageSize = 25
	}
	if c.MaxPageSize == 0 {
		c.MaxPageSize = 100
	}
	if c.MaxPageSize < 1 || c.MaxPageSize > 1000 || c.PageSize < 1 || c.PageSize > c.MaxPageSize {
		return nil, invalid("page limits")
	}
	if len(c.AllowedPageSizes) == 0 {
		for _, v := range []int{10, 25, 50, 100} {
			if v <= c.MaxPageSize {
				c.AllowedPageSizes = append(c.AllowedPageSizes, v)
			}
		}
		if !slices.Contains(c.AllowedPageSizes, c.PageSize) {
			c.AllowedPageSizes = append(c.AllowedPageSizes, c.PageSize)
		}
	} else {
		c.AllowedPageSizes = slices.Clone(c.AllowedPageSizes)
	}
	slices.Sort(c.AllowedPageSizes)
	for i, n := range c.AllowedPageSizes {
		if n < 1 || n > c.MaxPageSize || i > 0 && n == c.AllowedPageSizes[i-1] {
			return nil, invalid("allowed page sizes")
		}
	}
	if !slices.Contains(c.AllowedPageSizes, c.PageSize) {
		return nil, invalid("default page size is not allowed")
	}
	count := false
	if _, ok := s.(Counter); ok {
		count = true
	}
	if c.ReturnCount != nil {
		count = *c.ReturnCount
	}
	if count {
		if _, ok := s.(Counter); !ok {
			return nil, invalid("source cannot count")
		}
	}
	if c.Title == "" {
		c.Title = d.Title
	}
	if c.TitleKey == "" {
		c.TitleKey = d.TitleKey
	}
	if c.Description == "" {
		c.Description = d.Description
	}
	if c.DescriptionKey == "" {
		c.DescriptionKey = d.DescriptionKey
	}
	g.presentation = Presentation{PersistentQuickFilter: c.PersistentQuickFilter && !c.DisableFiltering && !c.DisableAdvancedFilter, StripedRows: c.StripedRows, QuickFiltersAlwaysVisible: c.QuickFiltersAlwaysVisible && !c.DisableFiltering && !c.DisableAdvancedFilter, RowActionsPosition: c.RowActionsPosition, ID: c.ID, Title: c.Title, TitleKey: c.TitleKey, Subtitle: c.Subtitle, SubtitleKey: c.SubtitleKey, Description: c.Description, DescriptionKey: c.DescriptionKey, Help: c.Help, HelpKey: c.HelpKey, EmptyKey: c.EmptyKey, ShowTitle: !c.HideTitle, ShowDescription: !c.HideDescription, RowSelection: c.RowSelection, RowActions: !c.DisableRowActions, Pagination: !c.DisablePagination, Filtering: !c.DisableFiltering, AdvancedFilter: !c.DisableFiltering && !c.DisableAdvancedFilter, QuickSearch: !c.DisableFiltering && !c.DisableQuickSearch, PageSize: c.PageSize, AllowedPageSizes: c.AllowedPageSizes, MaxPageSize: c.MaxPageSize, Count: count}
	if c.ControllerID == "" {
		c.ControllerID = c.ID
	}
	if !idPattern.MatchString(c.ControllerID) {
		return nil, invalid("Controller ID")
	}
	g.controllerID = c.ControllerID
	primary := 0
	for i := range g.fields {
		f := &g.fields[i]
		if !fieldPattern.MatchString(f.ID) || !validType(f.Type) || f.Exposure != orm.Public && f.Exposure != orm.Protected {
			return nil, invalid("source field identity/type")
		}
		if _, ok := g.byID[f.ID]; ok {
			return nil, invalid("duplicate field ID")
		}
		g.byID[f.ID] = i
		if f.Primary {
			primary++
			if !f.Unique {
				return nil, invalid("primary key must support unique stable order")
			}
		}
		if f.Position == 0 {
			f.Position = i
		}
		f.Visible = true
		f.Views = Views{Table: true, Detail: true, Create: !f.ReadOnly, Update: !f.ReadOnly, Export: true}
		if f.Type == Relation {
			if f.Relation == nil || !slices.Contains([]string{"belongsTo", "hasOne", "hasMany", "manyToMany"}, f.Relation.Kind) {
				return nil, invalid("relationship metadata")
			}
			f.Views.Table = false
			f.Visible = false
		}
		if f.Sortable {
			if len(f.SortDirections) == 0 {
				f.SortDirections = []Direction{Asc, Desc}
			}
			for _, direction := range f.SortDirections {
				if !validDirection(direction) {
					return nil, invalid("source sort direction")
				}
			}
		} else {
			f.SortDirections = nil
		}
		if len(f.FilterOperators) > 0 {
			f.Filterable = true
		}
		if !f.Filterable {
			f.FilterOperators = nil
		}
		for _, op := range f.FilterOperators {
			allowed := OperatorsFor(f.Type, f.Nullable)
			if f.Type == Relation {
				allowed = []Operator{Eq, In, IsNull, IsNotNull, HasAny, HasAll, Exists, NotExists}
			}
			if !slices.Contains(allowed, op) {
				return nil, invalid("operator incompatible with field type")
			}
		}
	}
	if primary > 1 {
		return nil, invalid("use an explicit stable tuple rather than multiple primary flags")
	}
	g.stableOrder = slices.Clone(d.StableOrder)
	if len(g.stableOrder) == 0 {
		for _, f := range g.fields {
			if f.Primary {
				g.stableOrder = []Sort{{Field: f.ID, Direction: Asc}}
			}
		}
	}
	if len(g.stableOrder) == 0 || len(g.stableOrder) > 8 {
		return nil, invalid("source must declare deterministic unique ordering")
	}
	orderSeen := map[string]bool{}
	for _, o := range g.stableOrder {
		idx, ok := g.byID[o.Field]
		if !ok || g.fields[idx].Nullable || g.fields[idx].Type == Relation || orderSeen[o.Field] || !validDirection(o.Direction) || o.Nulls != "" {
			return nil, invalid("invalid stable ordering")
		}
		orderSeen[o.Field] = true
	}
	seen := map[string]bool{}
	explicitFilter, explicitSort := map[string]bool{}, map[string]bool{}
	for _, o := range c.Fields {
		idx, ok := g.byID[o.ID]
		if !ok || seen[o.ID] {
			return nil, invalid("unknown or duplicate field override")
		}
		seen[o.ID] = true
		f := &g.fields[idx]
		if o.Type != "" && o.Type != f.Type {
			if !(f.Type == String && slices.Contains([]Type{LongText, Enum, Date, Time}, o.Type)) {
				return nil, invalid("incompatible type override")
			}
			f.Type = o.Type
			allowed := OperatorsFor(f.Type, f.Nullable)
			ops := []Operator{}
			for _, op := range f.FilterOperators {
				if slices.Contains(allowed, op) {
					ops = append(ops, op)
				}
			}
			f.FilterOperators = ops
			f.Filterable = len(ops) > 0
		}
		if o.Values != nil {
			for _, v := range o.Values {
				if len(f.Values) > 0 && !slices.Contains(f.Values, v) {
					return nil, invalid("value override expands source values")
				}
			}
			f.Values = slices.Clone(o.Values)
			f.Choices = slices.DeleteFunc(f.Choices, func(c Choice) bool { return !slices.Contains(f.Values, c.Value) })
		}
		if o.Label != "" {
			f.Label = o.Label
		}
		if o.LabelKey != "" {
			f.LabelKey = o.LabelKey
		}
		if o.Description != "" {
			f.Description = o.Description
		}
		if o.DescriptionKey != "" {
			f.DescriptionKey = o.DescriptionKey
		}
		if o.Component != "" {
			f.Component = o.Component
		}
		if o.Width != "" {
			f.Width = o.Width
		}
		if o.Position != nil {
			f.Position = *o.Position
		}
		if o.Sortable != nil {
			if *o.Sortable && !f.Sortable {
				return nil, invalid("source cannot sort field")
			}
			f.Sortable = *o.Sortable
			explicitSort[f.ID] = *o.Sortable
		}
		if o.Filterable != nil {
			if *o.Filterable && !f.Filterable {
				return nil, invalid("source cannot filter field")
			}
			f.Filterable = *o.Filterable
			explicitFilter[f.ID] = *o.Filterable
		}
		if o.ConfirmDateFilter {
			f.ConfirmDateFilter = true
		}
		if o.Operators != nil {
			for _, op := range o.Operators {
				if !slices.Contains(f.FilterOperators, op) {
					return nil, invalid("unsupported filter override")
				}
			}
			f.FilterOperators = slices.Clone(o.Operators)
			f.Filterable = len(o.Operators) > 0
		}
		if o.Searchable != nil {
			f.Searchable = *o.Searchable
		}
		if o.Views != nil {
			if f.Type == Relation && o.Views.Table {
				return nil, invalid("relations have metadata/options but no implicit table expansion")
			}
			f.Views = *o.Views
		}
		f.Visible = f.Views.Table
		if o.DefaultSort != nil {
			v := *o.DefaultSort
			f.DefaultSort = &v
		}
		if o.SortMapping != "" {
			target, ok := g.byID[o.SortMapping]
			if !ok || !g.fields[target].Sortable {
				return nil, invalid("unsafe sort mapping")
			}
			g.sortMappings[f.ID] = o.SortMapping
		}
	}
	if c.Columns != nil {
		seen = map[string]bool{}
		for i, id := range c.Columns {
			idx, ok := g.byID[id]
			if !ok || seen[id] || g.fields[idx].Type == Relation {
				return nil, invalid("invalid columns")
			}
			seen[id] = true
			g.fields[idx].Position = i
		}
		for i := range g.fields {
			g.fields[i].Views.Table = seen[g.fields[i].ID]
			g.fields[i].Visible = g.fields[i].Views.Table
		}
	}
	priorities := map[int]bool{}
	for i := range g.fields {
		f := &g.fields[i]
		if (f.Type == Enum || f.Type == Set) && len(f.Values) == 0 {
			return nil, invalid("enum/set requires accepted values")
		}
		seenValues := map[string]bool{}
		for _, v := range f.Values {
			if seenValues[v] {
				return nil, invalid("duplicate choice value")
			}
			seenValues[v] = true
		}
		for _, choice := range f.Choices {
			if !seenValues[choice.Value] || choice.LabelKey != "" && !keyPattern.MatchString(choice.LabelKey) {
				return nil, invalid("invalid choice metadata")
			}
		}
		if !f.Views.Table {
			if !explicitSort[f.ID] {
				f.Sortable = false
			}
			if !explicitFilter[f.ID] {
				f.Filterable = false
			}
			f.Searchable = false
		}
		if !f.Sortable {
			f.SortDirections = nil
		}
		if !f.Filterable {
			f.FilterOperators = nil
		}
		if f.Searchable && (!f.Filterable || !slices.Contains(f.FilterOperators, ContainsFold) && !slices.Contains(f.FilterOperators, Contains)) {
			return nil, invalid("search requires text contains capability")
		}
		if f.Width != "" && !widthPattern.MatchString(f.Width) || f.Position < 0 {
			return nil, invalid("field layout")
		}
		for _, key := range []string{f.LabelKey, f.DescriptionKey} {
			if key != "" && !keyPattern.MatchString(key) {
				return nil, invalid("field locale key")
			}
		}
		if f.DefaultSort != nil {
			v := f.DefaultSort
			if !f.Sortable || v.Priority < 1 || priorities[v.Priority] || !validDirection(v.Direction) {
				return nil, invalid("default sort direction/priority")
			}
			priorities[v.Priority] = true
		}
	}
	if len(c.DefaultSort) > 0 && len(priorities) > 0 {
		return nil, invalid("choose field or Grid default sorting")
	}
	g.sort = slices.Clone(c.DefaultSort)
	if len(g.sort) == 0 {
		defaults := slices.Clone(g.fields)
		slices.SortFunc(defaults, func(a, b Field) int {
			if a.DefaultSort == nil && b.DefaultSort == nil {
				return 0
			}
			if a.DefaultSort == nil {
				return 1
			}
			if b.DefaultSort == nil {
				return -1
			}
			return a.DefaultSort.Priority - b.DefaultSort.Priority
		})
		for _, f := range defaults {
			if f.DefaultSort != nil {
				g.sort = append(g.sort, Sort{Field: f.ID, Direction: f.DefaultSort.Direction})
			}
		}
	}
	if err = g.validateSort(g.sort, nil); err != nil {
		return nil, invalid("default sort")
	}
	slices.SortStableFunc(g.fields, func(a, b Field) int {
		if a.Position != b.Position {
			return a.Position - b.Position
		}
		return strings.Compare(a.ID, b.ID)
	})
	for i, f := range g.fields {
		g.byID[f.ID] = i
	}
	if err := g.configureIdentity(c.Identity); err != nil {
		return nil, err
	}
	if c.RowSelection && g.identity == nil {
		return nil, invalid("row selection requires explicit row identity")
	}
	if err = g.configureActions(c.Actions); err != nil {
		return nil, err
	}
	if err = g.configureRelations(c.Relations); err != nil {
		return nil, err
	}
	if err = g.configureWrites(c.WriteFields); err != nil {
		return nil, err
	}
	if err = g.configureLocale(c); err != nil {
		return nil, err
	}
	g.requiredInputs = make(map[string]bool, len(c.RequiredInputs))
	for _, id := range c.RequiredInputs {
		if _, ok := g.byID[id]; !ok {
			return nil, invalid("unknown required input " + id)
		}
		g.requiredInputs[id] = true
	}
	return g, nil
}
func validDirection(d Direction) bool { return d == Asc || d == Desc }
func (g *Grid) configureLocale(c Config) error {
	for _, item := range []struct{ suffix, text, key string }{{"title", c.Title, c.TitleKey}, {"subtitle", c.Subtitle, c.SubtitleKey}, {"description", c.Description, c.DescriptionKey}, {"help", c.Help, c.HelpKey}} {
		if item.key != "" && !keyPattern.MatchString(item.key) {
			return invalid("locale key")
		}
		if item.text == "" {
			continue
		}
		key := item.key
		if key == "" {
			key = "grids." + c.ID + "." + item.suffix
			switch item.suffix {
			case "title":
				g.presentation.TitleKey = key
			case "subtitle":
				g.presentation.SubtitleKey = key
			case "description":
				g.presentation.DescriptionKey = key
			case "help":
				g.presentation.HelpKey = key
			}
		}
		// Existing model/controller keys belong to their original producer.
		if !strings.HasPrefix(key, "grids."+c.ID+".") {
			continue
		}
		lang := c.SourceLanguage
		if lang == "" {
			lang = "en"
		}
		d := locale.Descriptor{Key: key, SourceLanguage: lang, Source: locale.Forms{Other: item.text}, Origin: locale.Application, Owner: c.ID, Public: c.PublicText, External: c.ExternalText}
		if err := d.Validate(); err != nil {
			return invalid("locale text")
		}
		for _, previous := range g.messages {
			if previous.Key == d.Key {
				return invalid("duplicate Grid locale key")
			}
		}
		g.messages = append(g.messages, d)
	}
	return nil
}
func (g *Grid) LocalizationDescriptors() []locale.Descriptor { return slices.Clone(g.messages) }
func hashSchema(s Schema) string {
	s.SchemaVersion = ""
	b, _ := json.Marshal(s)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
