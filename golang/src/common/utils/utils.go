/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
)

const defaultUUIDLength = 8

// UUID mirrors src/common/utils/utils.ts uuid().
// The variadic argument preserves the TypeScript default parameter behavior.
func UUID(length ...int) string {
	targetLength := defaultUUIDLength
	if len(length) > 0 {
		targetLength = length[0]
	}

	if targetLength <= 0 {
		return ""
	}

	if targetLength >= 36 {
		value, err := randomUUIDV4()
		if err == nil {
			return value
		}

		return monotonicUUIDFallback(targetLength)
	}

	value, err := randomHex(targetLength)
	if err == nil {
		return value
	}

	return monotonicUUIDFallback(targetLength)
}

// ParseError mirrors src/common/utils/utils.ts parseError().
func ParseError(err any) string {
	if message, ok := err.(string); ok {
		return message
	}

	if typedError, ok := err.(error); ok && !isNilLike(err) {
		return typedError.Error()
	}

	if message, ok := extractErrorMessage(err); ok {
		return message
	}

	encoded, marshalErr := json.Marshal(err)
	if marshalErr == nil {
		return string(encoded)
	}

	return fmt.Sprint(err)
}

// ResolveLocaleKey mirrors src/common/utils/utils.ts resolveLocaleKey().
func ResolveLocaleKey(language string) string {
	lang := strings.ToLower(language)
	if strings.HasPrefix(lang, "zh-tw") {
		return "zh-TW"
	}

	if strings.HasPrefix(lang, "zh") {
		return "zh-CN"
	}

	if strings.HasPrefix(lang, "ja") {
		return "ja-JP"
	}

	if strings.HasPrefix(lang, "ko") {
		return "ko-KR"
	}

	if strings.HasPrefix(lang, "tr") {
		return "tr-TR"
	}

	return "en-US"
}

func randomUUIDV4() (string, error) {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}

	buffer[6] = (buffer[6] & 0x0f) | 0x40
	buffer[8] = (buffer[8] & 0x3f) | 0x80

	return fmt.Sprintf(
		"%x-%x-%x-%x-%x",
		buffer[0:4],
		buffer[4:6],
		buffer[6:8],
		buffer[8:10],
		buffer[10:16],
	), nil
}

func randomHex(length int) (string, error) {
	buffer := make([]byte, (length+1)/2)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}

	return hex.EncodeToString(buffer)[:length], nil
}

func monotonicUUIDFallback(length int) string {
	base := strconv.FormatInt(time.Now().UnixMilli(), 36)
	value := base + base
	if length < len(value) {
		return value[:length]
	}

	return value
}

func extractErrorMessage(value any) (string, bool) {
	return extractErrorMessageFromValue(reflect.ValueOf(value))
}

func extractErrorMessageFromValue(value reflect.Value) (string, bool) {
	value = dereferenceValue(value)
	if !value.IsValid() {
		return "", false
	}

	switch value.Kind() {
	case reflect.Map:
		return extractErrorMessageFromMap(value)
	case reflect.Struct:
		return extractErrorMessageFromStruct(value)
	default:
		return "", false
	}
}

func extractErrorMessageFromMap(value reflect.Value) (string, bool) {
	if value.Type().Key().Kind() != reflect.String {
		return "", false
	}

	for _, key := range []string{"msg", "message"} {
		entry := value.MapIndex(reflect.ValueOf(key))
		if message, ok := extractStringValue(entry); ok {
			return message, true
		}
	}

	return "", false
}

func extractErrorMessageFromStruct(value reflect.Value) (string, bool) {
	valueType := value.Type()
	for _, candidate := range []string{"msg", "message"} {
		for index := 0; index < value.NumField(); index++ {
			fieldType := valueType.Field(index)
			if !matchesErrorField(fieldType, candidate) {
				continue
			}

			if message, ok := extractStringValue(value.Field(index)); ok {
				return message, true
			}
		}
	}

	return "", false
}

func matchesErrorField(field reflect.StructField, candidate string) bool {
	if strings.EqualFold(field.Name, candidate) {
		return true
	}

	tag := field.Tag.Get("json")
	if tag == "" {
		return false
	}

	name := strings.Split(tag, ",")[0]
	return name == candidate
}

func extractStringValue(value reflect.Value) (string, bool) {
	value = dereferenceValue(value)
	if !value.IsValid() || value.Kind() != reflect.String {
		return "", false
	}

	return value.String(), true
}

func dereferenceValue(value reflect.Value) reflect.Value {
	for value.IsValid() && (value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer) {
		if value.IsNil() {
			return reflect.Value{}
		}

		value = value.Elem()
	}

	return value
}

func isNilLike(value any) bool {
	if value == nil {
		return true
	}

	reflectedValue := reflect.ValueOf(value)
	switch reflectedValue.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflectedValue.IsNil()
	default:
		return false
	}
}
