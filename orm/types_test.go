package orm

import (
	"database/sql/driver"
	"encoding/json"
	entsql "entgo.io/ent/dialect/sql"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestNativeScalarRoundTrips(t *testing.T) {
	d, _ := ParseDate("2024-02-29")
	clock, _ := ParseTime("00:00:00.123456")
	decimal, _ := ParseDecimal("-12345678901234567890.1200")
	set, _ := NewSet("sql", "go")
	j, _ := ParseJSON(`{"n":12345678901234567890,"ok":true}`)
	tests := []struct {
		value interface {
			driver.Valuer
			json.Marshaler
		}
		dest interface{ Scan(any) error }
		wire string
	}{{d, new(Date), `"2024-02-29"`}, {clock, new(Time), `"00:00:00.123456"`}, {decimal, new(Decimal), `"-12345678901234567890.1200"`}, {set, new(Set), `["go","sql"]`}, {j, new(JSON), `{"n":12345678901234567890,"ok":true}`}, {Set(""), new(Set), `[]`}, {JSON(""), new(JSON), `null`}}
	for _, tt := range tests {
		b, e := json.Marshal(tt.value)
		if e != nil || string(b) != tt.wire {
			t.Fatal(string(b), e)
		}
		v, e := tt.value.Value()
		if e != nil {
			t.Fatal(e)
		}
		if e = tt.dest.Scan(v); e != nil {
			t.Fatal(e)
		}
		if b, e = json.Marshal(tt.dest); e != nil || string(b) != tt.wire {
			t.Fatal(string(b), e)
		}
		if e = tt.dest.Scan([]byte(v.(string))); e != nil {
			t.Fatal(e)
		}
		if e = tt.dest.Scan(42); !errors.Is(e, ErrValue) {
			t.Fatal(e)
		}
	}
	for _, input := range []string{"2024-03-31T00:30:00+01:00", "2024-10-27T02:30:00+02:00"} {
		v, _ := time.Parse(time.RFC3339, input)
		var date Date
		var clock Time
		if e := date.Scan(v); e != nil {
			t.Fatal(e)
		}
		if e := clock.Scan(v); e != nil {
			t.Fatal(e)
		}
		if string(date) != v.Format("2006-01-02") || string(clock) != v.Format("15:04:05") {
			t.Fatal(date, clock)
		}
	}
	var date *Date
	if e := json.Unmarshal([]byte("null"), &date); e != nil || date != nil {
		t.Fatal(date, e)
	}
}
func TestNativeScalarValidation(t *testing.T) {
	for _, s := range []string{"", "2023-02-29", "0000-01-01", "2024-01-01T00:00:00Z", "2024-1-01"} {
		if _, e := ParseDate(s); e == nil {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"", "24:00:00", "12:00:00Z", "12:00:00.", "12:00:00.1234567", "12:00:00+01:00", "1:00:00"} {
		if _, e := ParseTime(s); e == nil {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"", "NaN", "Infinity", "1e10", "+1", ".1", "1.", "1.2.3", "a", string(make([]byte, 1003))} {
		if _, e := ParseDecimal(s); e == nil {
			t.Fatal(s)
		}
	}
	for _, tt := range []struct {
		s     string
		p, n  int
		valid bool
	}{{"0.12", 2, 2, true}, {"-999.99", 5, 2, true}, {"1000.00", 5, 2, false}, {"1.234", 5, 2, false}, {"no", 5, 2, false}, {"1", 0, 0, false}, {"1", 2, 3, false}, {"1", 2, -1, false}} {
		if e := ValidateDecimal(tt.s, tt.p, tt.n); (e == nil) != tt.valid {
			t.Fatal(tt, e)
		}
	}
	if _, e := NewSet("go", "go"); e == nil {
		t.Fatal("duplicates")
	}
	for _, s := range []string{`["go","go"]`, `["sql","go"]`, `null`, `{}`, `[1]`} {
		if e := Set(s).Validate(); e == nil {
			t.Fatal(s)
		}
	}
	for _, tt := range []struct {
		s        string
		min, max int
	}{{`["go"]`, 2, 3}, {`["go","sql"]`, 0, 1}, {`["private"]`, 0, 3}, {`bad`, 0, 3}, {`["go","go"]`, 0, 3}} {
		if e := ValidateSet(tt.s, []string{"go", "sql"}, tt.min, tt.max); e == nil {
			t.Fatal(tt)
		}
	}
	if e := ValidateSet(``, []string{"go"}, 0, -1); e != nil {
		t.Fatal(e)
	}
	if e := ValidateEnum("active", []string{"active"}); e != nil {
		t.Fatal(e)
	}
	if e := ValidateEnum("unknown", []string{"active"}); e == nil {
		t.Fatal("enum")
	}
	if _, e := ParseJSON(`{`); e == nil {
		t.Fatal("json")
	}
	for _, v := range []any{new(Date), new(Time), new(Decimal), new(Set), new(JSON)} {
		if e := json.Unmarshal([]byte(`{`), v); e == nil {
			t.Fatal(v)
		}
		if _, ok := v.(*JSON); !ok {
			if e := json.Unmarshal([]byte(`null`), v); e == nil {
				t.Fatal(v)
			}
		}
	}
	for _, v := range []any{Date("bad"), Time("bad"), Decimal("bad"), Set("bad"), JSON("bad")} {
		if _, e := json.Marshal(v); e == nil {
			t.Fatal(v)
		}
		if _, e := v.(driver.Valuer).Value(); e == nil {
			t.Fatal(v)
		}
	}
	for _, tt := range []struct {
		raw  string
		dest any
		want any
	}{{`"2024-01-01"`, new(Date), Date("2024-01-01")}, {`"12:30:00"`, new(Time), Time("12:30:00")}, {`"0.01"`, new(Decimal), Decimal("0.01")}, {`["sql","go"]`, new(Set), Set(`["go","sql"]`)}, {`true`, new(JSON), JSON("true")}} {
		if e := json.Unmarshal([]byte(tt.raw), tt.dest); e != nil {
			t.Fatal(e)
		}
		if !reflect.DeepEqual(reflect.ValueOf(tt.dest).Elem().Interface(), tt.want) {
			t.Fatal(tt)
		}
	}
}

func TestSetPredicatesUseBoundEntJSONPredicates(t *testing.T) {
	fields := map[string]Field{"Skills": SetField("skills", true), "Name": TypedField[string]("name", false, true, true)}
	for _, c := range []Condition{ContainsAny("Skills", "go", "sql"), ContainsAll("Skills", "go"), SetEmpty("Skills", true), SetEmpty("Skills", false)} {
		p, e := Compile(c, fields, nil)
		if e != nil {
			t.Fatal(e)
		}
		q := entsql.Dialect("postgres").Select("id").From(entsql.Table("employees"))
		p(q)
		sql, args := q.Query()
		if len(sql) == 0 || c.op != "setempty" && len(args) == 0 {
			t.Fatal(sql, args)
		}
	}
	for _, c := range []Condition{ContainsAny("Name", "go"), ContainsAny("Skills"), compare("setany", "Skills", 42), compare("setempty", "Skills"), compare("setempty", "Skills", 42)} {
		if _, e := Compile(c, fields, nil); e == nil {
			t.Fatal(c)
		}
	}
}

func TestExactDecimalBounds(t *testing.T) {
	for _, tt := range []struct {
		s, min, max string
		valid       bool
	}{{"-0.10", "-0.10", "999.99", true}, {"999.99", "0", "999.99", true}, {"-0.11", "-0.10", "", false}, {"1000", "", "999.99", false}, {"1.001", "", "", false}, {"1", "invalid", "", false}, {"1", "", "invalid", false}} {
		if e := ValidateDecimalRange(tt.s, 5, 2, tt.min, tt.max); (e == nil) != tt.valid {
			t.Fatal(tt, e)
		}
	}
}
