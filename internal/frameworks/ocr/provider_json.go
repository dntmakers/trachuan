package ocr

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

func decodeProviderJSON(data []byte, target any) error {
	if !validJSONUnicode(data) {
		return errors.New("invalid provider JSON")
	}
	if _, err := steprecipe.CanonicalJSON(data); err != nil {
		return errors.New("invalid provider JSON")
	}
	value := reflect.ValueOf(target)
	if !value.IsValid() || value.Kind() != reflect.Pointer || value.IsNil() {
		return errors.New("invalid provider target")
	}
	return decodeProviderValue(data, value.Elem())
}

func decodeProviderValue(data []byte, value reflect.Value) error {
	if value.Kind() == reflect.Pointer {
		if string(data) == "null" {
			value.SetZero()
			return nil
		}
		value.Set(reflect.New(value.Type().Elem()))
		return decodeProviderValue(data, value.Elem())
	}
	switch value.Kind() {
	case reflect.Struct:
		var object map[string]json.RawMessage
		if json.Unmarshal(data, &object) != nil || object == nil {
			return errors.New("invalid provider object")
		}
		for key, raw := range object {
			for i := 0; i < value.NumField(); i++ {
				field := value.Type().Field(i)
				name := strings.Split(field.Tag.Get("json"), ",")[0]
				if name == "" || name == "-" || !strings.EqualFold(name, key) {
					continue
				}
				if name != key {
					return errors.New("invalid provider field name")
				}
				if string(raw) == "null" && value.Field(i).Kind() == reflect.Struct {
					continue
				}
				if err := decodeProviderValue(raw, value.Field(i)); err != nil {
					return err
				}
			}
		}
		return nil
	case reflect.Slice:
		if value.Type() == reflect.TypeOf(json.RawMessage{}) {
			value.SetBytes(append([]byte(nil), data...))
			return nil
		}
		var items []json.RawMessage
		if json.Unmarshal(data, &items) != nil || items == nil {
			return errors.New("invalid provider array")
		}
		value.Set(reflect.MakeSlice(value.Type(), len(items), len(items)))
		for i := range items {
			if err := decodeProviderValue(items[i], value.Index(i)); err != nil {
				return err
			}
		}
		return nil
	default:
		if !value.CanAddr() || json.Unmarshal(data, value.Addr().Interface()) != nil {
			return errors.New("invalid provider value")
		}
		return nil
	}
}
