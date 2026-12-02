package koanf

import (
	"encoding"
	"encoding/json"
	"math"
	"reflect"
	"strconv"
	"time"
)

// Distinguish environment strings from file/default strings: only environment
// values use schema-directed number, boolean and JSON-container conversion.
type envValue string

func strictHook(from, to reflect.Type, data any) (any, error) {
	for to.Kind() == reflect.Pointer {
		to = to.Elem()
	}
	if to == reflect.TypeFor[time.Duration]() {
		switch value := data.(type) {
		case time.Duration:
			return value, nil
		case string:
			return time.ParseDuration(value)
		case envValue:
			return time.ParseDuration(string(value))
		default:
			return nil, errValue
		}
	}
	if textType(to) {
		if from == to {
			return data, nil
		}
		// json.Number's string kind is a representation detail, not text input.
		if from.Kind() != reflect.String || from == reflect.TypeFor[json.Number]() {
			return nil, errValue
		}
		value := reflect.New(to)
		if err := value.Interface().(encoding.TextUnmarshaler).UnmarshalText([]byte(reflect.ValueOf(data).String())); err != nil {
			return nil, errValue
		}
		if to.Kind() == reflect.Float32 || to.Kind() == reflect.Float64 {
			if n := value.Elem().Float(); math.IsNaN(n) || math.IsInf(n, 0) {
				return nil, errValue
			}
		}
		return value.Elem().Interface(), nil
	}
	if to.Kind() == reflect.Interface {
		if value, ok := data.(envValue); ok {
			return string(value), nil
		}
		return data, nil
	}
	text := ""
	if value, ok := data.(envValue); ok {
		text = string(value)
		switch to.Kind() {
		case reflect.String:
			return text, nil
		case reflect.Bool:
			if text == "true" {
				return true, nil
			}
			if text == "false" {
				return false, nil
			}
			return nil, errValue
		case reflect.Map, reflect.Slice, reflect.Struct:
			value, err := jsonValue([]byte(text))
			if err != nil {
				return nil, errValue
			}
			return copyData(reflect.ValueOf(value), 0)
		}
	} else if value, ok := data.(json.Number); ok {
		text = string(value)
	} else {
		v := reflect.ValueOf(data)
		switch from.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			text = strconv.FormatInt(v.Int(), 10)
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			text = strconv.FormatUint(v.Uint(), 10)
		case reflect.Float32, reflect.Float64:
			if to.Kind() != reflect.Float32 && to.Kind() != reflect.Float64 {
				return nil, errValue
			}
			text = strconv.FormatFloat(v.Float(), 'g', -1, from.Bits())
		default:
			return data, nil
		}
	}
	value := reflect.New(to).Elem()
	switch to.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(text, 10, to.Bits())
		if err != nil {
			return nil, errValue
		}
		value.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(text, 10, to.Bits())
		if err != nil {
			return nil, errValue
		}
		value.SetUint(n)
	case reflect.Float32, reflect.Float64:
		n, err := strconv.ParseFloat(text, to.Bits())
		if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
			return nil, errValue
		}
		value.SetFloat(n)
	default:
		return nil, errValue
	}
	return value.Interface(), nil
}
