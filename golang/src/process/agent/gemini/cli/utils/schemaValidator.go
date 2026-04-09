/**
 * @license
 * Copyright 2025 Google LLC
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"reflect"
	"strconv"
	"strings"
)

// SchemaValidator mirrors the TypeScript static utility exported from
// src/process/agent/gemini/cli/utils/schemaValidator.ts.
var SchemaValidator schemaValidator

type schemaValidator struct{}

// Validate returns an empty string when the data conforms to the minimal schema
// contract used by the TS implementation. Otherwise it returns a single error
// message describing the first failure.
func (schemaValidator) Validate(schema any, data any) string {
	if schema == nil {
		return ""
	}

	if !schemaValidatorIsObjectLike(data) {
		return "Value of params must be an object"
	}

	requiredFields := schemaValidatorRequiredFields(schema)
	for _, field := range requiredFields {
		if !schemaValidatorHasField(data, field) {
			return "Missing required parameter: " + field
		}
	}

	return ""
}

func schemaValidatorIsObjectLike(value any) bool {
	if value == nil {
		return false
	}

	reflected := reflect.ValueOf(value)
	for reflected.IsValid() && (reflected.Kind() == reflect.Interface || reflected.Kind() == reflect.Pointer) {
		if reflected.IsNil() {
			return false
		}
		reflected = reflected.Elem()
	}

	if !reflected.IsValid() {
		return false
	}

	switch reflected.Kind() {
	case reflect.Map, reflect.Struct, reflect.Slice, reflect.Array:
		return true
	default:
		return false
	}
}

func schemaValidatorRequiredFields(schema any) []string {
	if schema == nil {
		return nil
	}

	reflected := reflect.ValueOf(schema)
	for reflected.IsValid() && (reflected.Kind() == reflect.Interface || reflected.Kind() == reflect.Pointer) {
		if reflected.IsNil() {
			return nil
		}
		reflected = reflected.Elem()
	}

	if !reflected.IsValid() {
		return nil
	}

	switch reflected.Kind() {
	case reflect.Map:
		for _, key := range reflected.MapKeys() {
			if key.Kind() == reflect.String && key.String() == "required" {
				return schemaValidatorStringList(reflected.MapIndex(key))
			}
		}
	case reflect.Struct:
		if fieldValue, ok := schemaValidatorStructFieldByName(reflected, "required"); ok {
			return schemaValidatorStringList(fieldValue)
		}
	}

	return nil
}

func schemaValidatorHasField(data any, field string) bool {
	reflected := reflect.ValueOf(data)
	for reflected.IsValid() && (reflected.Kind() == reflect.Interface || reflected.Kind() == reflect.Pointer) {
		if reflected.IsNil() {
			return false
		}
		reflected = reflected.Elem()
	}

	if !reflected.IsValid() {
		return false
	}

	switch reflected.Kind() {
	case reflect.Map:
		return schemaValidatorMapHasField(reflected, field)
	case reflect.Struct:
		_, ok := schemaValidatorStructFieldByName(reflected, field)
		return ok
	case reflect.Slice, reflect.Array:
		index, err := strconv.Atoi(field)
		if err != nil {
			return false
		}
		return index >= 0 && index < reflected.Len()
	default:
		return false
	}
}

func schemaValidatorMapHasField(reflected reflect.Value, field string) bool {
	mapType := reflected.Type()
	if mapType.Key().Kind() != reflect.String {
		return false
	}

	key := reflect.ValueOf(field).Convert(mapType.Key())
	value := reflected.MapIndex(key)
	return value.IsValid()
}

func schemaValidatorStructFieldByName(reflected reflect.Value, field string) (reflect.Value, bool) {
	reflectedType := reflected.Type()
	normalizedField := strings.ToLower(field)

	for index := 0; index < reflected.NumField(); index++ {
		structField := reflectedType.Field(index)

		if structField.PkgPath != "" {
			continue
		}

		if strings.ToLower(structField.Name) == normalizedField {
			return reflected.Field(index), true
		}

		jsonTag := structField.Tag.Get("json")
		if jsonTag == "" || jsonTag == "-" {
			continue
		}

		tagName := strings.Split(jsonTag, ",")[0]
		if strings.ToLower(tagName) == normalizedField {
			return reflected.Field(index), true
		}
	}

	return reflect.Value{}, false
}

func schemaValidatorStringList(value reflect.Value) []string {
	for value.IsValid() && (value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer) {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}

	if !value.IsValid() {
		return nil
	}

	switch value.Kind() {
	case reflect.Slice, reflect.Array:
		items := make([]string, 0, value.Len())
		for index := 0; index < value.Len(); index++ {
			item := value.Index(index)
			for item.IsValid() && (item.Kind() == reflect.Interface || item.Kind() == reflect.Pointer) {
				if item.IsNil() {
					return nil
				}
				item = item.Elem()
			}

			if !item.IsValid() || item.Kind() != reflect.String {
				return nil
			}

			items = append(items, item.String())
		}
		return items
	default:
		return nil
	}
}
