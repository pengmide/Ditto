/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import (
	"fmt"
	"reflect"

	commonchat "ditto-golang/src/common/chat"
	commonTypes "ditto-golang/src/common/types"
)

// This file mirrors src/process/task/MessageMiddleware.ts.
//
// TODO(refactor-go): Wire the cron create/list/delete branches back to
// golang/src/process/services/cron once that package is migrated away from the
// current empty placeholder files.

// ProcessResult mirrors src/process/task/MessageMiddleware.ts ProcessResult.
type ProcessResult struct {
	Message         commonchat.TMessage `json:"message"`
	DisplayMessage  commonchat.TMessage `json:"displayMessage,omitempty"`
	SystemResponses []string            `json:"systemResponses"`
}

// ProcessAgentResponse mirrors processAgentResponse().
func ProcessAgentResponse(
	conversationID string,
	agentType commonTypes.AcpBackendAll,
	message commonchat.TMessage,
) (ProcessResult, error) {
	result := ProcessResult{
		Message:         message,
		SystemResponses: []string{},
	}

	// Only process completed messages.
	if !messageMiddlewareIsFinished(message) {
		return result, nil
	}

	textContent := extractTextContent(message)
	if textContent == nil {
		return result, nil
	}

	displayContent := *textContent
	needsDisplayMessage := false

	// Strip model reasoning tags before detecting cron commands.
	if HasThinkTags(displayContent) {
		displayContent = StripThinkTags(displayContent)
		needsDisplayMessage = true
	}

	cronCommands := DetectCronCommands(displayContent)
	if len(cronCommands) > 0 {
		responses := handleCronCommands(conversationID, agentType, cronCommands)
		result.SystemResponses = append(result.SystemResponses, responses...)
		displayContent = StripCronCommands(displayContent)
		needsDisplayMessage = true
	}

	if needsDisplayMessage {
		result.DisplayMessage = createDisplayMessage(message, displayContent)
	}

	return result, nil
}

// ExtractTextFromMessage mirrors extractTextFromMessage().
func ExtractTextFromMessage(message commonchat.TMessage) string {
	if messageMiddlewareIsNilMessage(message) {
		return ""
	}

	return messageMiddlewareExtractTextValue(message.GetContentAny())
}

func extractTextContent(message commonchat.TMessage) *string {
	text := ExtractTextFromMessage(message)
	if text == "" {
		return nil
	}

	return &text
}

// createDisplayMessage mirrors createDisplayMessage().
//
// Only the common { content: string } message shape is rewritten. Other
// message variants are returned unchanged, matching the TS source.
func createDisplayMessage(original commonchat.TMessage, newContent string) commonchat.TMessage {
	if messageMiddlewareIsNilMessage(original) {
		return original
	}

	switch typed := original.(type) {
	case *commonchat.IMessageText:
		if typed == nil {
			return original
		}

		cloned := *typed
		cloned.Content = typed.Content
		cloned.Content.Content = newContent
		return &cloned
	case *commonchat.IMessage[commonchat.IMessageTextContent]:
		if typed == nil {
			return original
		}

		cloned := *typed
		cloned.Content = typed.Content
		cloned.Content.Content = newContent
		return &cloned
	default:
		return original
	}
}

// ProcessCronInMessage mirrors processCronInMessage().
func ProcessCronInMessage(
	conversationID string,
	agentType commonTypes.AcpBackendAll,
	message commonchat.TMessage,
	emitSystemResponse func(response string),
) {
	result, err := ProcessAgentResponse(conversationID, agentType, message)
	if err != nil {
		return
	}

	for _, systemMessage := range result.SystemResponses {
		emitSystemResponse(systemMessage)
	}
}

func handleCronCommands(
	conversationID string,
	agentType commonTypes.AcpBackendAll,
	commands []CronCommand,
) []string {
	responses := make([]string, 0, len(commands))

	for _, cmd := range commands {
		switch cmd.Kind {
		case cronCommandKindCreate:
			// TODO(refactor-go): Replace this placeholder with the direct TS
			// mirror once process/services/cron is migrated:
			//
			// job, err := cron.CronServiceSingleton.AddJob(commonadapter.ICreateCronJobParams{
			//   Name: cmd.Name,
			//   Schedule: commonadapter.ICronSchedule{
			//     Kind: "cron",
			//     Expr: &cmd.Schedule,
			//     Description: &cmd.ScheduleDescription,
			//   },
			//   Message: &cmd.Message,
			//   ConversationID: conversationID,
			//   AgentType: agentType,
			//   CreatedBy: commonadapter.ICronCreatedBy("agent"),
			// })
			// if err == nil { _ = commonadapter.Cron.OnJobCreated.Emit(job) }
			err := messageMiddlewareTodo(
				"wire cron create flow for conversation %q and agent %q",
				conversationID,
				agentType,
			)
			responses = append(responses, fmt.Sprintf("❌ Error: %v", err))
		case cronCommandKindList:
			// TODO(refactor-go): Replace this placeholder with:
			//
			// jobs, err := cron.CronServiceSingleton.ListJobsByConversation(conversationID)
			// if len(jobs) == 0 {
			//   responses = append(responses, "📋 No scheduled tasks in this conversation.")
			// } else {
			//   ...
			// }
			err := messageMiddlewareTodo(
				"wire cron list flow for conversation %q",
				conversationID,
			)
			responses = append(responses, fmt.Sprintf("❌ Error: %v", err))
		case cronCommandKindDelete:
			// TODO(refactor-go): Replace this placeholder with:
			//
			// err := cron.CronServiceSingleton.RemoveJob(cmd.JobID)
			// if err == nil {
			//   _ = commonadapter.Cron.OnJobRemoved.Emit(...)
			// }
			err := messageMiddlewareTodo(
				"wire cron delete flow for job %q in conversation %q",
				cmd.JobID,
				conversationID,
			)
			responses = append(responses, fmt.Sprintf("❌ Error: %v", err))
		}
	}

	return responses
}

func messageMiddlewareIsFinished(message commonchat.TMessage) bool {
	if messageMiddlewareIsNilMessage(message) {
		return false
	}

	base := message.GetBase()
	if base == nil || base.Status == nil {
		return false
	}

	return *base.Status == commonchat.MessageStatusFinish
}

func messageMiddlewareIsNilMessage(message commonchat.TMessage) bool {
	if message == nil {
		return true
	}

	value := reflect.ValueOf(message)
	return value.Kind() == reflect.Pointer && value.IsNil()
}

func messageMiddlewareExtractTextValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case *string:
		if typed == nil {
			return ""
		}
		return *typed
	case commonchat.IMessageTextContent:
		return typed.Content
	case *commonchat.IMessageTextContent:
		if typed == nil {
			return ""
		}
		return typed.Content
	}

	reflectValue := reflect.ValueOf(value)
	for reflectValue.IsValid() &&
		(reflectValue.Kind() == reflect.Interface || reflectValue.Kind() == reflect.Pointer) {
		if reflectValue.IsNil() {
			return ""
		}
		reflectValue = reflectValue.Elem()
	}

	if !reflectValue.IsValid() {
		return ""
	}

	switch reflectValue.Kind() {
	case reflect.Map:
		if reflectValue.Type().Key().Kind() != reflect.String {
			return ""
		}

		for _, key := range []string{"content", "Content"} {
			fieldValue := reflectValue.MapIndex(reflect.ValueOf(key))
			if text := messageMiddlewareExtractStringValue(fieldValue); text != "" {
				return text
			}
		}

	case reflect.Struct:
		fieldValue := reflectValue.FieldByName("Content")
		if text := messageMiddlewareExtractStringValue(fieldValue); text != "" {
			return text
		}
	}

	return ""
}

func messageMiddlewareExtractStringValue(value reflect.Value) string {
	if !value.IsValid() {
		return ""
	}

	for value.IsValid() && (value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer) {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}

	if !value.IsValid() || value.Kind() != reflect.String {
		return ""
	}

	return value.String()
}

func messageMiddlewareTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
