/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import (
	"fmt"
	"reflect"
	"strings"

	commonadapter "ditto-golang/src/common/adapter"
	commonchat "ditto-golang/src/common/chat"
)

// This file mirrors src/process/task/IpcAgentEventEmitter.ts.
//
// TODO(refactor-go): common/adapter/ipcBridge.go currently exposes the
// confirmation emitters with unexported payload types. Keep the direct emitter
// calls here, but replace the reflection bridge with direct typed payloads once
// those event structs are exported.

// IpcAgentEventEmitter mirrors the TS class
// src/process/task/IpcAgentEventEmitter.ts IpcAgentEventEmitter.
type IpcAgentEventEmitter[ConfirmationOption any] struct{}

var _ IAgentEventEmitter[any] = (*IpcAgentEventEmitter[any])(nil)

// NewIpcAgentEventEmitter mirrors new IpcAgentEventEmitter().
func NewIpcAgentEventEmitter[ConfirmationOption any]() *IpcAgentEventEmitter[ConfirmationOption] {
	return &IpcAgentEventEmitter[ConfirmationOption]{}
}

func (emitter *IpcAgentEventEmitter[ConfirmationOption]) EmitConfirmationAdd(
	conversationID string,
	data commonchat.IConfirmation[ConfirmationOption],
) {
	confirmation := ipcAgentEventToAdapterConfirmation(data)
	_ = ipcAgentEmitConfirmationEvent(
		commonadapter.Conversation.Confirmation.Add,
		conversationID,
		confirmation,
	)
}

func (emitter *IpcAgentEventEmitter[ConfirmationOption]) EmitConfirmationUpdate(
	conversationID string,
	data commonchat.IConfirmation[ConfirmationOption],
) {
	confirmation := ipcAgentEventToAdapterConfirmation(data)
	_ = ipcAgentEmitConfirmationEvent(
		commonadapter.Conversation.Confirmation.Update,
		conversationID,
		confirmation,
	)
}

func (emitter *IpcAgentEventEmitter[ConfirmationOption]) EmitConfirmationRemove(
	conversationID string,
	confirmationID string,
) {
	_ = ipcAgentEmitConfirmationRemoveEvent(
		commonadapter.Conversation.Confirmation.Remove,
		conversationID,
		confirmationID,
	)
}

func (emitter *IpcAgentEventEmitter[ConfirmationOption]) EmitMessage(
	conversationID string,
	event AgentMessageEvent,
) {
	_ = commonadapter.Conversation.ResponseStream.Emit(commonadapter.IResponseMessage{
		Type:           event.Type,
		Data:           event.Data,
		ConversationID: conversationID,
		MsgID:          ipcAgentEventExtractMessageID(event.Data),
	})
}

func ipcAgentEventToAdapterConfirmation[ConfirmationOption any](
	data commonchat.IConfirmation[ConfirmationOption],
) commonadapter.IConfirmation[any] {
	options := make([]map[string]any, 0, len(data.Options))
	for _, option := range data.Options {
		item := map[string]any{
			"label": option.Label,
			"value": option.Value,
		}
		if len(option.Params) > 0 {
			item["params"] = option.Params
		}
		options = append(options, item)
	}

	raw := map[string]any{
		"id":          data.ID,
		"description": data.Description,
		"callId":      data.CallID,
	}
	if len(options) > 0 {
		raw["options"] = options
	}

	confirmation := commonadapter.IConfirmation[any]{
		ID:          data.ID,
		Description: data.Description,
		CallID:      data.CallID,
		Options:     options,
		Raw:         raw,
	}

	if data.Title != nil {
		confirmation.Title = *data.Title
		raw["title"] = *data.Title
	}
	if data.Action != nil {
		confirmation.Action = *data.Action
		raw["action"] = *data.Action
	}
	if data.CommandType != nil {
		raw["commandType"] = *data.CommandType
	}

	return confirmation
}

func ipcAgentEmitConfirmationEvent(
	emitter any,
	conversationID string,
	confirmation commonadapter.IConfirmation[any],
) error {
	method := reflect.ValueOf(emitter).MethodByName("Emit")
	if !method.IsValid() {
		return ipcAgentEventTodo("missing confirmation emitter Emit method")
	}

	methodType := method.Type()
	if methodType.NumIn() != 1 {
		return ipcAgentEventTodo("unexpected confirmation emitter signature")
	}

	payload := reflect.New(methodType.In(0)).Elem()
	if err := ipcAgentSetField(payload, "ConversationID", reflect.ValueOf(conversationID)); err != nil {
		return err
	}
	if err := ipcAgentSetField(payload, "Confirmation", reflect.ValueOf(confirmation)); err != nil {
		return err
	}

	return ipcAgentExtractEmitError(method.Call([]reflect.Value{payload}))
}

func ipcAgentEmitConfirmationRemoveEvent(
	emitter any,
	conversationID string,
	confirmationID string,
) error {
	method := reflect.ValueOf(emitter).MethodByName("Emit")
	if !method.IsValid() {
		return ipcAgentEventTodo("missing confirmation remove emitter Emit method")
	}

	methodType := method.Type()
	if methodType.NumIn() != 1 {
		return ipcAgentEventTodo("unexpected confirmation remove emitter signature")
	}

	payload := reflect.New(methodType.In(0)).Elem()
	if err := ipcAgentSetField(payload, "ConversationID", reflect.ValueOf(conversationID)); err != nil {
		return err
	}
	if err := ipcAgentSetField(payload, "ID", reflect.ValueOf(confirmationID)); err != nil {
		return err
	}

	return ipcAgentExtractEmitError(method.Call([]reflect.Value{payload}))
}

func ipcAgentSetField(target reflect.Value, name string, value reflect.Value) error {
	field := target.FieldByName(name)
	if !field.IsValid() {
		return ipcAgentEventTodo("missing field %q on confirmation emitter payload", name)
	}
	if !field.CanSet() {
		return ipcAgentEventTodo("field %q on confirmation emitter payload is not settable", name)
	}

	if value.Type().AssignableTo(field.Type()) {
		field.Set(value)
		return nil
	}
	if value.Type().ConvertibleTo(field.Type()) {
		field.Set(value.Convert(field.Type()))
		return nil
	}

	return ipcAgentEventTodo("cannot assign %s to payload field %q (%s)", value.Type(), name, field.Type())
}

func ipcAgentExtractEmitError(results []reflect.Value) error {
	if len(results) == 0 {
		return nil
	}

	result := results[0]
	if !result.IsValid() {
		return nil
	}

	if result.Kind() == reflect.Interface && result.IsNil() {
		return nil
	}

	if result.Kind() == reflect.Pointer && result.IsNil() {
		return nil
	}

	if err, ok := result.Interface().(error); ok {
		return err
	}

	return nil
}

func ipcAgentEventExtractMessageID(data any) string {
	if data == nil {
		return ""
	}

	switch typed := data.(type) {
	case map[string]any:
		if msgID, ok := typed["msg_id"].(string); ok {
			return msgID
		}
	}

	value := reflect.ValueOf(data)
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}

	if !value.IsValid() {
		return ""
	}

	switch value.Kind() {
	case reflect.Map:
		for _, key := range value.MapKeys() {
			if key.Kind() != reflect.String {
				continue
			}
			if !strings.EqualFold(key.String(), "msg_id") {
				continue
			}

			item := value.MapIndex(key)
			if !item.IsValid() {
				return ""
			}
			for item.IsValid() && (item.Kind() == reflect.Pointer || item.Kind() == reflect.Interface) {
				if item.IsNil() {
					return ""
				}
				item = item.Elem()
			}
			if item.IsValid() && item.Kind() == reflect.String {
				return item.String()
			}
		}
	case reflect.Struct:
		valueType := value.Type()
		for index := 0; index < valueType.NumField(); index++ {
			fieldType := valueType.Field(index)
			tagName := strings.Split(fieldType.Tag.Get("json"), ",")[0]
			if fieldType.Name != "MsgID" && fieldType.Name != "MsgId" && tagName != "msg_id" {
				continue
			}

			fieldValue := value.Field(index)
			for fieldValue.IsValid() && (fieldValue.Kind() == reflect.Pointer || fieldValue.Kind() == reflect.Interface) {
				if fieldValue.IsNil() {
					return ""
				}
				fieldValue = fieldValue.Elem()
			}
			if fieldValue.IsValid() && fieldValue.Kind() == reflect.String {
				return fieldValue.String()
			}
		}
	}

	return ""
}

func ipcAgentEventTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
