/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package actions

import (
	"fmt"
	"log"
	"reflect"
	"strings"

	channels "ditto-golang/src/process/channels"
)

// TODO(refactor-go): Replace the map-based action result payloads in this file
// with the concrete Go mirror of src/process/channels/actions/types.ts once
// golang/src/process/channels/actions/types.go is implemented.
//
// TODO(refactor-go): Replace the reflection-based context field lookup in
// HandleToolConfirm with the concrete IActionContext Go mirror once that type
// exists in actions/types.go.
//
// TODO(refactor-go): Replace the replyMarkup TODO call sites in
// BuildChatResponse and BuildChatErrorResponse with direct imports from the Go
// mirror of src/process/channels/plugins/telegram/TelegramKeyboards.ts once the
// Go keyboard package exists.

const (
	ChatActionNameSend        = "chat.send"
	ChatActionNameRegenerate  = "chat.regenerate"
	ChatActionNameContinue    = "chat.continue"
	ChatActionNameCopy        = "action.copy"
	ChatActionNameToolConfirm = "system.confirm"
)

// ChatActions mirrors the TS export name only.
//
// TODO(refactor-go): Replace this anonymous placeholder with the concrete
// []IRegisteredAction mirror once golang/src/process/channels/actions/types.go
// defines the handler and registration types.
var ChatActions = []struct {
	Name        string
	Category    channels.ActionCategory
	Description string
	HandlerName string
}{
	{
		Name:        ChatActionNameSend,
		Category:    channels.ActionCategoryChat,
		Description: "Send a message to AI",
		HandlerName: "HandleChatSend",
	},
	{
		Name:        ChatActionNameRegenerate,
		Category:    channels.ActionCategoryChat,
		Description: "Regenerate the last AI response",
		HandlerName: "HandleChatRegenerate",
	},
	{
		Name:        ChatActionNameContinue,
		Category:    channels.ActionCategoryChat,
		Description: "Continue the AI response",
		HandlerName: "HandleChatContinue",
	},
	{
		Name:        ChatActionNameCopy,
		Category:    channels.ActionCategoryChat,
		Description: "Copy response content",
		HandlerName: "HandleCopy",
	},
	{
		Name:        ChatActionNameToolConfirm,
		Category:    channels.ActionCategoryChat,
		Description: "Confirm tool execution",
		HandlerName: "HandleToolConfirm",
	},
}

// HandleChatSend handles chat.send.
//
// This action is special: ActionExecutor performs the actual AI call. This
// handler only mirrors the placeholder success payload from the TS file.
func HandleChatSend(_ any, _ map[string]string) map[string]any {
	return map[string]any{
		"success": true,
		"message": chatActionsBuildTextMessage("⏳ Thinking..."),
	}
}

// HandleChatRegenerate handles chat.regenerate.
func HandleChatRegenerate(_ any, params map[string]string) map[string]any {
	originalMessageID := chatActionsParam(params, "originalMessageId")
	if originalMessageID == "" {
		return chatActionsCreateErrorResult("Cannot find original message")
	}

	return map[string]any{
		"success": true,
		"message": chatActionsBuildTextMessage("🔄 Regenerating..."),
	}
}

// HandleChatContinue handles chat.continue.
func HandleChatContinue(_ any, _ map[string]string) map[string]any {
	return map[string]any{
		"success": true,
		"message": chatActionsBuildTextMessage("💬 Continuing..."),
	}
}

// HandleCopy handles action.copy.
//
// Telegram does not support programmatic copy, so this mirrors the TS toast
// message guidance.
func HandleCopy(_ any, _ map[string]string) map[string]any {
	return map[string]any{
		"success": true,
		"message": chatActionsBuildTextMessage("💡 Long press the message text to copy"),
	}
}

// HandleToolConfirm handles Telegram tool confirmations.
//
// Callback data format: confirm:{callId}:{value}
func HandleToolConfirm(context any, params map[string]string) map[string]any {
	callID := chatActionsParam(params, "callId")
	value := chatActionsParam(params, "value")
	conversationID := chatActionsLookupString(context, "conversationId", "ConversationID")

	if callID == "" || value == "" || conversationID == "" {
		log.Printf(
			"[ChatActions] Missing params - callId: %s, value: %s, conversationId: %s",
			callID,
			value,
			conversationID,
		)
		return chatActionsCreateErrorResult("Missing confirmation parameters")
	}

	if err := chatActionsConfirmToolCall(conversationID, callID, value); err != nil {
		log.Printf("[ChatActions] Tool confirmation failed: %v", err)
		return chatActionsCreateErrorResult(fmt.Sprintf("Confirmation failed: %s", err.Error()))
	}

	return map[string]any{
		"success": true,
	}
}

// BuildChatResponse builds a completed or streaming chat response.
func BuildChatResponse(text string, isComplete ...bool) channels.UnifiedOutgoingMessage {
	complete := true
	if len(isComplete) > 0 {
		complete = isComplete[0]
	}

	message := chatActionsBuildTextMessage(text)
	if complete {
		// TODO(refactor-go): Replace nil with the direct result of
		// createResponseActionsKeyboard() once the Go Telegram keyboard mirror
		// exists.
		message.ReplyMarkup = nil
	}

	return message
}

// BuildChatErrorResponse builds the standard chat processing error response.
func BuildChatErrorResponse(errorText string) channels.UnifiedOutgoingMessage {
	message := chatActionsBuildTextMessage(
		fmt.Sprintf(
			"❌ <b>Processing Failed</b>\n\n%s\n\nPlease retry or start a new conversation.",
			errorText,
		),
	)

	// TODO(refactor-go): Replace nil with the direct result of
	// createErrorRecoveryKeyboard() once the Go Telegram keyboard mirror exists.
	message.ReplyMarkup = nil

	return message
}

// BuildStreamingIndicator builds the partial-response typing indicator.
func BuildStreamingIndicator(partialText string) channels.UnifiedOutgoingMessage {
	return chatActionsBuildTextMessage(partialText + " ⏳")
}

func chatActionsCreateErrorResult(errorText string) map[string]any {
	return map[string]any{
		"success": false,
		"error":   errorText,
		"message": chatActionsBuildTextMessage("❌ " + errorText),
	}
}

func chatActionsBuildTextMessage(text string) channels.UnifiedOutgoingMessage {
	parseMode := channels.OutgoingParseModeHTML

	return channels.UnifiedOutgoingMessage{
		Type:      channels.UnifiedOutgoingMessageTypeText,
		Text:      chatActionsStringPtr(text),
		ParseMode: &parseMode,
	}
}

func chatActionsParam(params map[string]string, key string) string {
	if params == nil {
		return ""
	}

	return strings.TrimSpace(params[key])
}

func chatActionsLookupString(value any, keys ...string) string {
	if value == nil {
		return ""
	}

	if direct, ok := value.(map[string]string); ok {
		for _, key := range keys {
			if text := strings.TrimSpace(direct[key]); text != "" {
				return text
			}
		}
	}

	if direct, ok := value.(map[string]any); ok {
		for _, key := range keys {
			if text := chatActionsValueToString(direct[key]); text != "" {
				return text
			}
		}
	}

	current := reflect.ValueOf(value)
	for current.IsValid() && current.Kind() == reflect.Pointer {
		if current.IsNil() {
			return ""
		}
		current = current.Elem()
	}

	if !current.IsValid() {
		return ""
	}

	if current.Kind() == reflect.Map {
		for _, key := range keys {
			entry := current.MapIndex(reflect.ValueOf(key))
			if entry.IsValid() {
				if text := chatActionsValueToString(entry.Interface()); text != "" {
					return text
				}
			}
		}
		return ""
	}

	if current.Kind() != reflect.Struct {
		return ""
	}

	currentType := current.Type()
	for index := 0; index < current.NumField(); index++ {
		fieldType := currentType.Field(index)
		fieldValue := current.Field(index)

		for _, key := range keys {
			if fieldType.Name == key || strings.EqualFold(fieldType.Name, key) || chatActionsJSONFieldName(fieldType.Tag.Get("json")) == key {
				if text := chatActionsReflectString(fieldValue); text != "" {
					return text
				}
			}
		}
	}

	return ""
}

func chatActionsReflectString(value reflect.Value) string {
	for value.IsValid() && value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}

	if !value.IsValid() || value.Kind() != reflect.String {
		return ""
	}

	return strings.TrimSpace(value.String())
}

func chatActionsValueToString(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case *string:
		if typed == nil {
			return ""
		}
		return strings.TrimSpace(*typed)
	default:
		return ""
	}
}

func chatActionsJSONFieldName(tag string) string {
	if tag == "" {
		return ""
	}

	if index := strings.Index(tag, ","); index >= 0 {
		return tag[:index]
	}

	return tag
}

func chatActionsConfirmToolCall(conversationID string, callID string, value string) error {
	_, _, _ = conversationID, callID, value

	// TODO(refactor-go): Replace this placeholder error with the direct call to
	// getChannelMessageService().confirm(conversationId, callId, value) once the
	// Go mirror of src/process/channels/agent/ChannelMessageService.ts exists.
	return chatActionsTodo("wire process/channels/agent.GetChannelMessageService().Confirm")
}

func chatActionsStringPtr(value string) *string {
	return &value
}

func chatActionsTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
