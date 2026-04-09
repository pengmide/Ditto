/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"encoding/json"
	"fmt"
	"log"
	"reflect"
	"strings"
	"time"
)

// MigrateConversationToDatabase mirrors src/process/bridge/migrationUtils.ts.
//
// TODO(refactor-go): Replace migrationUtilsGetDatabase with a direct import from
// src/process/services/database/index.ts once the Go mirror exposes a stable
// package-level GetDatabase() entry point with concrete result types.
//
// TODO(refactor-go): Replace conversation any with commonconfig.TChatConversation
// once golang/src/common/config is safe to import without pulling unresolved
// placeholder files into this file's compile path.
//
// TODO(refactor-go): Replace migrationUtilsGetConversationMessages with the
// direct process/utils/initStorage.ProcessChatMessage.Get call once
// golang/src/process/utils is safe to import here.
func MigrateConversationToDatabase(conversation any) {
	conversationID, err := migrationUtilsConversationID(conversation)
	if err != nil {
		log.Printf("[Migration] Failed to migrate conversation: %v", err)
		return
	}

	db, err := migrationUtilsSafeGetDatabase()
	if err != nil {
		log.Printf("[Migration] Failed to migrate conversation: %v", err)
		return
	}

	if err := migrationUtilsMigrateConversation(db, conversationID, conversation); err != nil {
		log.Printf("[Migration] Failed to migrate conversation: %v", err)
	}
}

func migrationUtilsMigrateConversation(db any, conversationID string, conversation any) error {
	existing, err := migrationUtilsCallMethod(db, "GetConversation", conversationID)
	if err != nil {
		return err
	}

	if migrationUtilsResultSuccess(existing) && migrationUtilsValueExists(migrationUtilsResultData(existing)) {
		_, err = migrationUtilsCallMethod(
			db,
			"UpdateConversation",
			conversationID,
			map[string]any{"modifyTime": time.Now().UnixMilli()},
		)
		return err
	}

	result, err := migrationUtilsCallMethod(db, "CreateConversation", conversation)
	if err != nil {
		return err
	}
	if !migrationUtilsResultSuccess(result) {
		log.Printf("[Migration] Failed to migrate conversation: %v", migrationUtilsResultError(result))
		return nil
	}

	messages, err := migrationUtilsSafeGetConversationMessages(conversationID)
	if err != nil {
		log.Printf("[Migration] No messages to migrate: %v", err)
		return nil
	}

	for _, message := range migrationUtilsSlice(messages) {
		insertResult, insertErr := migrationUtilsCallMethod(db, "InsertMessage", message)
		if insertErr != nil {
			log.Printf("[Migration] Failed to migrate message: %v", insertErr)
			continue
		}

		if !migrationUtilsResultSuccess(insertResult) {
			log.Printf("[Migration] Failed to migrate message: %v", migrationUtilsResultError(insertResult))
		}
	}

	return nil
}

func migrationUtilsSafeGetDatabase() (_ any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = migrationUtilsRecoveredError(recovered)
		}
	}()

	database := migrationUtilsGetDatabase()
	if migrationUtilsIsNil(database) {
		return nil, migrationUtilsTodo("process/services/database.GetDatabase() returned <nil>")
	}

	return database, nil
}

func migrationUtilsGetDatabase() any {
	panic(migrationUtilsTodo("wire process/services/database.GetDatabase()"))
}

func migrationUtilsSafeGetConversationMessages(conversationID string) (_ any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = migrationUtilsRecoveredError(recovered)
		}
	}()

	return migrationUtilsGetConversationMessages(conversationID)
}

func migrationUtilsGetConversationMessages(conversationID string) (any, error) {
	return nil, migrationUtilsTodo(
		"wire process/utils/initStorage.ProcessChatMessage.Get(%q)",
		conversationID,
	)
}

func migrationUtilsCallMethod(target any, methodName string, args ...any) (any, error) {
	if migrationUtilsIsNil(target) {
		return nil, migrationUtilsTodo("cannot call %s on <nil>", methodName)
	}

	targetValue := reflect.ValueOf(target)
	method := targetValue.MethodByName(methodName)
	if !method.IsValid() && targetValue.Kind() != reflect.Pointer && targetValue.CanAddr() {
		method = targetValue.Addr().MethodByName(methodName)
	}

	if !method.IsValid() {
		return nil, migrationUtilsTodo("method %s is not available on %T", methodName, target)
	}

	callArgs, err := migrationUtilsBuildCallArgs(method.Type(), args)
	if err != nil {
		return nil, err
	}

	results := method.Call(callArgs)
	if len(results) == 0 {
		return nil, nil
	}

	errorType := reflect.TypeOf((*error)(nil)).Elem()
	last := results[len(results)-1]
	if last.IsValid() && last.Type().Implements(errorType) {
		if !last.IsNil() {
			return nil, last.Interface().(error)
		}

		if len(results) == 1 {
			return nil, nil
		}

		return results[0].Interface(), nil
	}

	return results[0].Interface(), nil
}

func migrationUtilsBuildCallArgs(methodType reflect.Type, args []any) ([]reflect.Value, error) {
	if methodType.IsVariadic() {
		return nil, migrationUtilsTodo("variadic external methods are not supported")
	}

	if len(args) != methodType.NumIn() {
		return nil, migrationUtilsTodo("expected %d args, got %d", methodType.NumIn(), len(args))
	}

	callArgs := make([]reflect.Value, 0, len(args))
	for index, argument := range args {
		paramType := methodType.In(index)
		if argument == nil {
			callArgs = append(callArgs, reflect.Zero(paramType))
			continue
		}

		argumentValue := reflect.ValueOf(argument)
		if argumentValue.IsValid() && argumentValue.Type().AssignableTo(paramType) {
			callArgs = append(callArgs, argumentValue)
			continue
		}

		if argumentValue.IsValid() && argumentValue.Type().ConvertibleTo(paramType) {
			callArgs = append(callArgs, argumentValue.Convert(paramType))
			continue
		}

		converted, ok := migrationUtilsJSONConvert(argument, paramType)
		if !ok {
			return nil, migrationUtilsTodo(
				"cannot convert argument %d (%T) to %s",
				index,
				argument,
				paramType.String(),
			)
		}

		callArgs = append(callArgs, converted)
	}

	return callArgs, nil
}

func migrationUtilsJSONConvert(value any, targetType reflect.Type) (reflect.Value, bool) {
	if targetType.Kind() == reflect.Interface {
		return reflect.ValueOf(value), true
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return reflect.Value{}, false
	}

	target := reflect.New(targetType)
	if err := json.Unmarshal(raw, target.Interface()); err != nil {
		return reflect.Value{}, false
	}

	if targetType.Kind() == reflect.Pointer {
		return target, true
	}

	return target.Elem(), true
}

func migrationUtilsResultSuccess(result any) bool {
	successValue, ok := migrationUtilsValueAsBool(migrationUtilsLookupValue(result, "success", "Success"))
	if ok {
		return successValue
	}

	return migrationUtilsValueExists(migrationUtilsResultData(result))
}

func migrationUtilsResultData(result any) any {
	data := migrationUtilsLookupValue(result, "data", "Data")
	if migrationUtilsValueExists(data) {
		return data
	}

	return result
}

func migrationUtilsResultError(result any) any {
	if value := migrationUtilsLookupValue(result, "error", "Error", "message", "Message"); migrationUtilsValueExists(value) {
		return value
	}

	return migrationUtilsTodo("unexpected database result: %#v", result)
}

func migrationUtilsConversationID(conversation any) (string, error) {
	if value := migrationUtilsLookupValue(conversation, "id", "ID"); migrationUtilsValueExists(value) {
		text := migrationUtilsValueToString(value)
		if text != "" {
			return text, nil
		}
	}

	var decoded map[string]any
	if err := migrationUtilsDecodeJSON(conversation, &decoded); err == nil {
		text := migrationUtilsValueToString(migrationUtilsMapValue(decoded, "id", "ID"))
		if text != "" {
			return text, nil
		}
	}

	return "", migrationUtilsTodo("cannot resolve conversation.id from %T", conversation)
}

func migrationUtilsSlice(value any) []any {
	if !migrationUtilsValueExists(value) {
		return []any{}
	}

	if list, ok := value.([]any); ok {
		return list
	}

	current := migrationUtilsIndirect(reflect.ValueOf(value))
	if !current.IsValid() {
		return []any{}
	}

	if current.Kind() != reflect.Slice && current.Kind() != reflect.Array {
		return []any{}
	}

	list := make([]any, 0, current.Len())
	for index := 0; index < current.Len(); index++ {
		entry := current.Index(index)
		if entry.IsValid() && entry.CanInterface() {
			list = append(list, entry.Interface())
		}
	}

	return list
}

func migrationUtilsDecodeJSON(value any, target any) error {
	if !migrationUtilsValueExists(value) {
		return nil
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}

	return json.Unmarshal(raw, target)
}

func migrationUtilsLookupValue(value any, keys ...string) any {
	lookup := migrationUtilsLookupReflectValue(reflect.ValueOf(value), keys...)
	if !lookup.IsValid() || !lookup.CanInterface() {
		return nil
	}

	return lookup.Interface()
}

func migrationUtilsLookupReflectValue(value reflect.Value, keys ...string) reflect.Value {
	value = migrationUtilsIndirect(value)
	if !value.IsValid() {
		return reflect.Value{}
	}

	for _, key := range keys {
		switch value.Kind() {
		case reflect.Map:
			iter := value.MapRange()
			for iter.Next() {
				if iter.Key().Kind() != reflect.String {
					continue
				}
				if strings.EqualFold(iter.Key().String(), key) {
					return iter.Value()
				}
			}
		case reflect.Struct:
			if field := migrationUtilsStructField(value, key); field.IsValid() {
				return field
			}
		}
	}

	return reflect.Value{}
}

func migrationUtilsStructField(value reflect.Value, key string) reflect.Value {
	valueType := value.Type()
	for index := 0; index < value.NumField(); index++ {
		fieldType := valueType.Field(index)
		fieldValue := value.Field(index)

		if fieldType.Anonymous {
			if nested := migrationUtilsLookupReflectValue(fieldValue, key); nested.IsValid() {
				return nested
			}
		}

		if strings.EqualFold(fieldType.Name, key) || strings.EqualFold(migrationUtilsJSONFieldName(fieldType.Tag.Get("json")), key) {
			return fieldValue
		}
	}

	return reflect.Value{}
}

func migrationUtilsIndirect(value reflect.Value) reflect.Value {
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return reflect.Value{}
		}
		value = value.Elem()
	}

	return value
}

func migrationUtilsJSONFieldName(tag string) string {
	if tag == "" {
		return ""
	}

	if index := strings.Index(tag, ","); index >= 0 {
		return tag[:index]
	}

	return tag
}

func migrationUtilsMapValue(values map[string]any, keys ...string) any {
	for _, key := range keys {
		for existingKey, value := range values {
			if strings.EqualFold(existingKey, key) {
				return value
			}
		}
	}

	return nil
}

func migrationUtilsValueAsBool(value any) (bool, bool) {
	switch typed := value.(type) {
	case bool:
		return typed, true
	case *bool:
		if typed == nil {
			return false, false
		}
		return *typed, true
	default:
		return false, false
	}
}

func migrationUtilsValueToString(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case *string:
		if typed == nil {
			return ""
		}
		return strings.TrimSpace(*typed)
	case error:
		return strings.TrimSpace(typed.Error())
	default:
		return ""
	}
}

func migrationUtilsValueExists(value any) bool {
	if value == nil {
		return false
	}

	current := reflect.ValueOf(value)
	if !current.IsValid() {
		return false
	}

	switch current.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func:
		return !current.IsNil()
	default:
		return true
	}
}

func migrationUtilsIsNil(value any) bool {
	if value == nil {
		return true
	}

	current := reflect.ValueOf(value)
	if !current.IsValid() {
		return true
	}

	switch current.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func:
		return current.IsNil()
	default:
		return false
	}
}

func migrationUtilsRecoveredError(recovered any) error {
	switch typed := recovered.(type) {
	case error:
		return typed
	case string:
		return fmt.Errorf("%s", typed)
	default:
		return fmt.Errorf("%v", typed)
	}
}

func migrationUtilsTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
