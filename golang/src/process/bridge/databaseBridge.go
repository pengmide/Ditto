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
	"sort"
	"strings"

	"ditto-golang/src/common/adapter"
	commonTypes "ditto-golang/src/common/types"
	processUtils "ditto-golang/src/process/utils"
)

var _ = adapter.Database

func init() {
	processUtils.RegisterInitBridgeStandaloneDatabaseBridge(func(repo any) {
		InitDatabaseBridge(repo)
	})
}

// InitDatabaseBridge mirrors src/process/bridge/databaseBridge.ts.
//
// TODO(refactor-go): Replace repo any with the canonical Go mirror of
// process/services/database.IConversationRepository once
// golang/src/process/services/database/IConversationRepository.go stops being a
// placeholder and exposes stable method signatures.
func InitDatabaseBridge(repo any) {
	adapter.Database.GetConversationMessages.Provider(func(request struct {
		ConversationID string `json:"conversation_id"`
		Page           *int   `json:"page,omitempty"`
		PageSize       *int   `json:"pageSize,omitempty"`
	}) (messages []adapter.TMessage, err error) {
		messages = []adapter.TMessage{}
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf("[DatabaseBridge] Error getting conversation messages: %v", recovered)
				messages = []adapter.TMessage{}
				err = nil
			}
		}()

		page := databaseBridgeIntOrDefault(request.Page, 0)
		pageSize := databaseBridgeIntOrDefault(request.PageSize, 10000)

		result, err := databaseBridgeCallMethod(
			repo,
			"GetMessages",
			request.ConversationID,
			page,
			pageSize,
			nil,
		)
		if err != nil {
			log.Printf("[DatabaseBridge] Error getting conversation messages: %v", err)
			return []adapter.TMessage{}, nil
		}

		return databaseBridgeMessageSlice(databaseBridgeResultData(result)), nil
	})

	adapter.Database.GetUserConversations.Provider(func(request struct {
		Page     *int `json:"page,omitempty"`
		PageSize *int `json:"pageSize,omitempty"`
	}) (conversations []adapter.TChatConversation, err error) {
		conversations = []adapter.TChatConversation{}
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf("[DatabaseBridge] Error getting user conversations: %v", recovered)
				conversations = []adapter.TChatConversation{}
				err = nil
			}
		}()

		page := databaseBridgeIntOrDefault(request.Page, 0)
		pageSize := databaseBridgeIntOrDefault(request.PageSize, 10000)
		offset := page * pageSize

		result, err := databaseBridgeCallMethod(
			repo,
			"GetUserConversations",
			nil,
			databaseBridgeIntPointer(offset),
			databaseBridgeIntPointer(pageSize),
		)
		if err != nil {
			// Some standalone call sites still wire the database instance
			// directly, which exposes userID/page/pageSize instead.
			result, err = databaseBridgeCallMethod(
				repo,
				"GetUserConversations",
				nil,
				page,
				pageSize,
			)
			if err != nil {
				log.Printf("[DatabaseBridge] Error getting user conversations: %v", err)
				return []adapter.TChatConversation{}, nil
			}
		}

		dbConversations := databaseBridgeConversationSlice(databaseBridgeResultData(result))
		fileConversations := databaseBridgeLoadFileConversations()

		dbConversationMap := make(map[string]struct{}, len(dbConversations))
		for _, conversation := range dbConversations {
			id := databaseBridgeConversationID(conversation)
			if id == "" {
				continue
			}

			dbConversationMap[id] = struct{}{}
		}

		fileOnlyConversations := make([]adapter.TChatConversation, 0)
		for _, conversation := range fileConversations {
			if _, exists := dbConversationMap[databaseBridgeConversationID(conversation)]; exists {
				continue
			}

			fileOnlyConversations = append(fileOnlyConversations, conversation)
		}

		if len(fileOnlyConversations) > 0 {
			// TODO(refactor-go): Call migrateConversationToDatabase(conv) in the
			// background once golang/src/process/bridge/migrationUtils.go exports
			// the Go mirror of src/process/bridge/migrationUtils.ts.
		}

		allConversations := make([]adapter.TChatConversation, 0, len(dbConversations)+len(fileOnlyConversations))
		allConversations = append(allConversations, dbConversations...)
		allConversations = append(allConversations, fileOnlyConversations...)

		sort.SliceStable(allConversations, func(i int, j int) bool {
			return databaseBridgeConversationSortTime(allConversations[i]) >
				databaseBridgeConversationSortTime(allConversations[j])
		})

		return allConversations, nil
	})

	adapter.Database.SearchConversationMessages.Provider(func(request struct {
		Keyword  string `json:"keyword"`
		Page     *int   `json:"page,omitempty"`
		PageSize *int   `json:"pageSize,omitempty"`
	}) (response adapter.IMessageSearchResponse, err error) {
		page := databaseBridgeIntOrDefault(request.Page, 0)
		pageSize := databaseBridgeIntOrDefault(request.PageSize, 20)
		response = databaseBridgeDefaultSearchResponse(page, pageSize)

		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf("[DatabaseBridge] Error searching conversation messages: %v", recovered)
				response = databaseBridgeDefaultSearchResponse(page, pageSize)
				err = nil
			}
		}()

		result, err := databaseBridgeCallMethod(
			repo,
			"SearchMessages",
			request.Keyword,
			page,
			pageSize,
		)
		if err != nil {
			log.Printf("[DatabaseBridge] Error searching conversation messages: %v", err)
			return databaseBridgeDefaultSearchResponse(page, pageSize), nil
		}

		return databaseBridgeSearchResponse(result, page, pageSize), nil
	})
}

func databaseBridgeLoadFileConversations() (fileConversations []adapter.TChatConversation) {
	fileConversations = []adapter.TChatConversation{}
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[DatabaseBridge] No file-based conversations found: %v", recovered)
			fileConversations = []adapter.TChatConversation{}
		}
	}()

	result, err := processUtils.ProcessChat.Get("chat.history")
	if err != nil {
		log.Printf("[DatabaseBridge] No file-based conversations found: %v", err)
		return []adapter.TChatConversation{}
	}

	return databaseBridgeConversationSlice(result)
}

func databaseBridgeMessageSlice(value any) []adapter.TMessage {
	var messages []adapter.TMessage
	if err := databaseBridgeDecodeJSON(value, &messages); err != nil || messages == nil {
		return []adapter.TMessage{}
	}

	return messages
}

func databaseBridgeConversationSlice(value any) []adapter.TChatConversation {
	var conversations []adapter.TChatConversation
	if err := databaseBridgeDecodeJSON(value, &conversations); err != nil || conversations == nil {
		return []adapter.TChatConversation{}
	}

	return conversations
}

func databaseBridgeSearchResponse(value any, page int, pageSize int) adapter.IMessageSearchResponse {
	response := databaseBridgeDefaultSearchResponse(page, pageSize)
	source := value

	data := databaseBridgeLookupValue(value, "Data", "data")
	if databaseBridgeValueExists(data) {
		source = data
	}

	if err := databaseBridgeDecodeJSON(source, &response); err != nil {
		return databaseBridgeDefaultSearchResponse(page, pageSize)
	}

	if response.Items == nil {
		response.Items = []commonTypes.MessageSearchItem{}
	}

	return response
}

func databaseBridgeDefaultSearchResponse(page int, pageSize int) adapter.IMessageSearchResponse {
	return adapter.IMessageSearchResponse{
		Items:    []commonTypes.MessageSearchItem{},
		Total:    0,
		Page:     page,
		PageSize: pageSize,
		HasMore:  false,
	}
}

func databaseBridgeResultData(result any) any {
	data := databaseBridgeLookupValue(result, "Data", "data")
	if databaseBridgeValueExists(data) {
		return data
	}

	return result
}

func databaseBridgeConversationID(conversation adapter.TChatConversation) string {
	return databaseBridgeStringValue(databaseBridgeMapValue(conversation, "id", "ID"))
}

func databaseBridgeConversationSortTime(conversation adapter.TChatConversation) int64 {
	modifyTime, ok := databaseBridgeInt64Value(databaseBridgeMapValue(conversation, "modifyTime", "ModifyTime"))
	if ok {
		return modifyTime
	}

	createTime, ok := databaseBridgeInt64Value(databaseBridgeMapValue(conversation, "createTime", "CreateTime"))
	if ok {
		return createTime
	}

	return 0
}

func databaseBridgeMapValue(values map[string]any, keys ...string) any {
	for _, key := range keys {
		for existingKey, value := range values {
			if strings.EqualFold(existingKey, key) {
				return value
			}
		}
	}

	return nil
}

func databaseBridgeDecodeJSON(value any, target any) error {
	if !databaseBridgeValueExists(value) {
		return nil
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}

	return json.Unmarshal(raw, target)
}

func databaseBridgeCallMethod(target any, methodName string, args ...any) (any, error) {
	if databaseBridgeIsNil(target) {
		return nil, databaseBridgeTodo("cannot call %s on <nil>", methodName)
	}

	targetValue := reflect.ValueOf(target)
	method := targetValue.MethodByName(methodName)
	if !method.IsValid() {
		if targetValue.Kind() != reflect.Pointer && targetValue.CanAddr() {
			method = targetValue.Addr().MethodByName(methodName)
		}
	}

	if !method.IsValid() {
		return nil, databaseBridgeTodo("method %s is not available on %T", methodName, target)
	}

	callArgs, err := databaseBridgeBuildCallArgs(method.Type(), args)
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

func databaseBridgeBuildCallArgs(methodType reflect.Type, args []any) ([]reflect.Value, error) {
	fixedArgCount := methodType.NumIn()
	isVariadic := methodType.IsVariadic()
	if isVariadic {
		fixedArgCount--
		if len(args) < fixedArgCount {
			return nil, databaseBridgeTodo("expected at least %d args, got %d", fixedArgCount, len(args))
		}
	} else if len(args) != fixedArgCount {
		return nil, databaseBridgeTodo("expected %d args, got %d", fixedArgCount, len(args))
	}

	callArgs := make([]reflect.Value, 0, len(args))
	for index, argument := range args {
		var paramType reflect.Type
		if isVariadic && index >= fixedArgCount {
			paramType = methodType.In(methodType.NumIn() - 1).Elem()
		} else {
			paramType = methodType.In(index)
		}

		if argument == nil {
			callArgs = append(callArgs, reflect.Zero(paramType))
			continue
		}

		argumentValue := reflect.ValueOf(argument)
		if argumentValue.Type().AssignableTo(paramType) {
			callArgs = append(callArgs, argumentValue)
			continue
		}
		if argumentValue.Type().ConvertibleTo(paramType) {
			callArgs = append(callArgs, argumentValue.Convert(paramType))
			continue
		}

		return nil, databaseBridgeTodo(
			"cannot convert argument %d (%T) to %s",
			index,
			argument,
			paramType.String(),
		)
	}

	return callArgs, nil
}

func databaseBridgeLookupValue(value any, keys ...string) any {
	lookup := databaseBridgeLookupReflectValue(reflect.ValueOf(value), keys...)
	if !lookup.IsValid() {
		return nil
	}

	return lookup.Interface()
}

func databaseBridgeLookupReflectValue(value reflect.Value, keys ...string) reflect.Value {
	value = databaseBridgeIndirect(value)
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
			if field := databaseBridgeStructField(value, key); field.IsValid() {
				return field
			}
		}
	}

	return reflect.Value{}
}

func databaseBridgeStructField(value reflect.Value, key string) reflect.Value {
	value = databaseBridgeIndirect(value)
	if !value.IsValid() || value.Kind() != reflect.Struct {
		return reflect.Value{}
	}

	if field := value.FieldByName(key); field.IsValid() {
		return field
	}

	valueType := value.Type()
	for index := 0; index < valueType.NumField(); index++ {
		fieldType := valueType.Field(index)
		fieldValue := value.Field(index)

		if strings.EqualFold(fieldType.Name, key) {
			return fieldValue
		}

		jsonTag := strings.Split(fieldType.Tag.Get("json"), ",")[0]
		if jsonTag != "" && strings.EqualFold(jsonTag, key) {
			return fieldValue
		}

		if fieldType.Anonymous {
			if nested := databaseBridgeStructField(fieldValue, key); nested.IsValid() {
				return nested
			}
		}
	}

	return reflect.Value{}
}

func databaseBridgeStringValue(value any) string {
	reflectValue := databaseBridgeIndirect(reflect.ValueOf(value))
	if !reflectValue.IsValid() {
		return ""
	}

	if reflectValue.Kind() == reflect.String {
		return reflectValue.String()
	}

	return fmt.Sprint(reflectValue.Interface())
}

func databaseBridgeInt64Value(value any) (int64, bool) {
	reflectValue := databaseBridgeIndirect(reflect.ValueOf(value))
	if !reflectValue.IsValid() {
		return 0, false
	}

	switch reflectValue.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return reflectValue.Int(), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return int64(reflectValue.Uint()), true
	case reflect.Float32, reflect.Float64:
		return int64(reflectValue.Float()), true
	default:
		return 0, false
	}
}

func databaseBridgeIntOrDefault(value *int, fallback int) int {
	if value == nil {
		return fallback
	}

	return *value
}

func databaseBridgeIntPointer(value int) *int {
	return &value
}

func databaseBridgeValueExists(value any) bool {
	if value == nil {
		return false
	}

	return databaseBridgeIndirect(reflect.ValueOf(value)).IsValid()
}

func databaseBridgeIsNil(value any) bool {
	if value == nil {
		return true
	}

	reflectValue := reflect.ValueOf(value)
	switch reflectValue.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflectValue.IsNil()
	default:
		return false
	}
}

func databaseBridgeIndirect(value reflect.Value) reflect.Value {
	for value.IsValid() && (value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer) {
		if value.IsNil() {
			return reflect.Value{}
		}
		value = value.Elem()
	}

	return value
}

func databaseBridgeTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
