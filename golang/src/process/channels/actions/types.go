/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package actions

import channels "ditto-golang/src/process/channels"

// TODO(refactor-go): SendMessage/EditMessage are populated by the surrounding
// action execution runtime. This file only defines the direct call signatures
// that mirror src/process/channels/actions/types.ts and does not provide local
// fallback implementations.

// ActionContext is the context passed to action handlers.
type ActionContext struct {
	// Platform information.
	Platform channels.PluginType `json:"platform"`
	PluginID string              `json:"pluginId"`

	// User information (from message).
	UserID      string  `json:"userId"`
	ChatID      string  `json:"chatId"`
	DisplayName *string `json:"displayName,omitempty"`

	// Authorized assistant user (set if user is authorized).
	ChannelUser *channels.ChannelUser `json:"channelUser,omitempty"`

	// Session information.
	SessionID      *string `json:"sessionId,omitempty"`
	ConversationID *string `json:"conversationId,omitempty"`

	// Original message.
	OriginalMessage   channels.UnifiedIncomingMessage `json:"originalMessage"`
	OriginalMessageID *string                         `json:"originalMessageId,omitempty"`

	// Helper functions.
	SendMessage func(message channels.UnifiedOutgoingMessage) (string, error)         `json:"-"`
	EditMessage func(messageID string, message channels.UnifiedOutgoingMessage) error `json:"-"`
}

// ActionHandler is the action handler function type.
//
// Go blocks instead of returning a Promise, so the resolved TS payload is
// represented directly as the return value.
type ActionHandler func(context ActionContext, params map[string]string) ActionResult

// ActionResult is the result of action execution.
type ActionResult struct {
	Success bool                             `json:"success"`
	Message *channels.UnifiedOutgoingMessage `json:"message,omitempty"`
	Error   *string                          `json:"error,omitempty"`
}

// RegisteredAction is a registered action with metadata.
type RegisteredAction struct {
	Name        string                  `json:"name"`
	Category    channels.ActionCategory `json:"category"`
	Description string                  `json:"description"`
	Handler     ActionHandler           `json:"handler"`
}

// SystemActionNames mirrors the TS exported system action names object.
var SystemActionNames = struct {
	SESSION_NEW    string
	SESSION_STATUS string
	HELP_SHOW      string
	HELP_FEATURES  string
	HELP_PAIRING   string
	HELP_TIPS      string
	SETTINGS_SHOW  string
	AGENT_SHOW     string
	AGENT_SELECT   string
}{
	SESSION_NEW:    "session.new",
	SESSION_STATUS: "session.status",
	HELP_SHOW:      "help.show",
	HELP_FEATURES:  "help.features",
	HELP_PAIRING:   "help.pairing",
	HELP_TIPS:      "help.tips",
	SETTINGS_SHOW:  "settings.show",
	AGENT_SHOW:     "agent.show",
	AGENT_SELECT:   "agent.select",
}

// ChatActionNames mirrors the TS exported chat action names object.
var ChatActionNames = struct {
	SEND         string
	REGENERATE   string
	CONTINUE     string
	COPY         string
	TOOL_CONFIRM string
}{
	SEND:         "chat.send",
	REGENERATE:   "chat.regenerate",
	CONTINUE:     "chat.continue",
	COPY:         "action.copy",
	TOOL_CONFIRM: "system.confirm",
}

// PlatformActionNames mirrors the TS exported platform action names object.
var PlatformActionNames = struct {
	PAIRING_SHOW    string
	PAIRING_REFRESH string
	PAIRING_CHECK   string
	PAIRING_HELP    string
}{
	PAIRING_SHOW:    "pairing.show",
	PAIRING_REFRESH: "pairing.refresh",
	PAIRING_CHECK:   "pairing.check",
	PAIRING_HELP:    "pairing.help",
}

// CreateTextResponse creates a text response message.
func CreateTextResponse(
	text string,
	parseMode *channels.OutgoingParseMode,
	replyMarkup any,
) channels.UnifiedOutgoingMessage {
	finalParseMode := parseMode
	if finalParseMode == nil {
		defaultParseMode := channels.OutgoingParseModeHTML
		finalParseMode = &defaultParseMode
	}

	return channels.UnifiedOutgoingMessage{
		Type:        channels.UnifiedOutgoingMessageTypeText,
		Text:        actionTypesStringPtr(text),
		ParseMode:   finalParseMode,
		ReplyMarkup: replyMarkup,
	}
}

// CreateErrorResponse creates an error action result.
func CreateErrorResponse(errorText string) ActionResult {
	message := CreateTextResponse("❌ "+errorText, nil, nil)

	return ActionResult{
		Success: false,
		Error:   actionTypesStringPtr(errorText),
		Message: &message,
	}
}

// CreateSuccessResponse creates a success action result.
func CreateSuccessResponse(message *channels.UnifiedOutgoingMessage) ActionResult {
	return ActionResult{
		Success: true,
		Message: message,
	}
}

func actionTypesStringPtr(value string) *string {
	return &value
}
