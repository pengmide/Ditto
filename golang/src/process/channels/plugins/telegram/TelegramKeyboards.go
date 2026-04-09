/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package telegram

import (
	"strings"

	channels "ditto-golang/src/process/channels"
)

// TODO(refactor-go): Replace these serialized keyboard placeholders with the
// actual Telegram Go SDK markup types once the Telegram plugin implementation is
// available. They stay here so TelegramKeyboards.go can compile in isolation
// without adding runtime shims in other files.

// TelegramKeyboardButton mirrors a Telegram reply keyboard button.
type TelegramKeyboardButton struct {
	Text string `json:"text"`
}

// TelegramInlineKeyboardButton mirrors a Telegram inline keyboard button.
type TelegramInlineKeyboardButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data"`
}

// ReplyKeyboard mirrors Telegram reply keyboard markup.
type ReplyKeyboard struct {
	Keyboard       [][]TelegramKeyboardButton `json:"keyboard,omitempty"`
	ResizeKeyboard bool                       `json:"resize_keyboard,omitempty"`
	IsPersistent   bool                       `json:"is_persistent,omitempty"`
}

// InlineKeyboard mirrors Telegram inline keyboard markup.
type InlineKeyboard struct {
	InlineKeyboard [][]TelegramInlineKeyboardButton `json:"inline_keyboard,omitempty"`
}

// TelegramRemoveKeyboard mirrors Telegram keyboard removal markup.
type TelegramRemoveKeyboard struct {
	RemoveKeyboard bool `json:"remove_keyboard"`
}

// AgentDisplayInfo represents agent info for keyboard display.
type AgentDisplayInfo struct {
	Type  channels.ChannelAgentType `json:"type"`
	Emoji string                    `json:"emoji"`
	Name  string                    `json:"name"`
}

// ToolConfirmationOption represents a tool confirmation option.
type ToolConfirmationOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// ==================== Reply Keyboards ====================

// CreateMainMenuKeyboard creates the main menu keyboard shown to authorized
// users.
func CreateMainMenuKeyboard() ReplyKeyboard {
	keyboard := newReplyKeyboard()
	keyboard.Text("🆕 New Chat")
	keyboard.Text("🔄 Agent")
	keyboard.Row()
	keyboard.Text("📊 Status")
	keyboard.Text("❓ Help")
	keyboard.Resized()
	keyboard.Persistent()
	return keyboard.Build()
}

// CreatePairingKeyboard creates the pairing keyboard shown during the pairing
// process.
func CreatePairingKeyboard() ReplyKeyboard {
	keyboard := newReplyKeyboard()
	keyboard.Text("🔄 Refresh Status")
	keyboard.Text("❓ Help")
	keyboard.Resized()
	keyboard.Persistent()
	return keyboard.Build()
}

// ==================== Inline Keyboards ====================

// CreateAgentSelectionKeyboard creates an agent selection keyboard.
func CreateAgentSelectionKeyboard(
	availableAgents []AgentDisplayInfo,
	currentAgent *channels.ChannelAgentType,
) InlineKeyboard {
	keyboard := newInlineKeyboard()

	for index, agent := range availableAgents {
		label := agent.Emoji + " " + agent.Name
		if currentAgent != nil && *currentAgent == agent.Type {
			label = "✓ " + label
		}

		keyboard.Text(label, "agent:"+string(agent.Type))

		if (index+1)%2 == 0 && index < len(availableAgents)-1 {
			keyboard.Row()
		}
	}

	return keyboard.Build()
}

// CreateResponseActionsKeyboard creates action buttons for AI response
// messages.
func CreateResponseActionsKeyboard() InlineKeyboard {
	keyboard := newInlineKeyboard()
	keyboard.Text("📋 Copy", "action:copy")
	keyboard.Text("🔄 Regenerate", "action:regenerate")
	keyboard.Row()
	keyboard.Text("💬 Continue", "action:continue")
	return keyboard.Build()
}

// CreatePairingCodeKeyboard creates the pairing code display keyboard.
func CreatePairingCodeKeyboard() InlineKeyboard {
	keyboard := newInlineKeyboard()
	keyboard.Text("🔄 Refresh Code", "pairing:refresh")
	keyboard.Row()
	keyboard.Text("❓ Pairing Help", "pairing:help")
	return keyboard.Build()
}

// CreatePairingStatusKeyboard creates the pairing status check keyboard.
func CreatePairingStatusKeyboard() InlineKeyboard {
	keyboard := newInlineKeyboard()
	keyboard.Text("🔄 Check Status", "pairing:check")
	keyboard.Text("🔄 Get New Code", "pairing:refresh")
	return keyboard.Build()
}

// CreateConfirmationKeyboard creates a generic confirmation keyboard.
func CreateConfirmationKeyboard(confirmAction string, cancelAction string) InlineKeyboard {
	keyboard := newInlineKeyboard()
	keyboard.Text("✅ Confirm", confirmAction)
	keyboard.Text("❌ Cancel", cancelAction)
	return keyboard.Build()
}

// CreateSessionControlKeyboard creates the session control keyboard.
func CreateSessionControlKeyboard() InlineKeyboard {
	keyboard := newInlineKeyboard()
	keyboard.Text("🆕 New Session", "session:new")
	keyboard.Text("📊 Session Status", "session:status")
	return keyboard.Build()
}

// CreateHelpKeyboard creates the help menu keyboard.
func CreateHelpKeyboard() InlineKeyboard {
	keyboard := newInlineKeyboard()
	keyboard.Text("🤖 Features", "help:features")
	keyboard.Text("🔗 Pairing Guide", "help:pairing")
	keyboard.Row()
	keyboard.Text("💬 Tips", "help:tips")
	return keyboard.Build()
}

// CreateErrorRecoveryKeyboard creates the error recovery keyboard.
func CreateErrorRecoveryKeyboard() InlineKeyboard {
	keyboard := newInlineKeyboard()
	keyboard.Text("🔄 Retry", "error:retry")
	keyboard.Text("🆕 New Session", "session:new")
	return keyboard.Build()
}

// CreateToolConfirmationKeyboard creates the tool confirmation keyboard for
// Gemini tool calls.
func CreateToolConfirmationKeyboard(callID string, options []ToolConfirmationOption) InlineKeyboard {
	keyboard := newInlineKeyboard()

	for index := 0; index < len(options); index += 2 {
		if index > 0 {
			keyboard.Row()
		}

		keyboard.Text(options[index].Label, "confirm:"+callID+":"+options[index].Value)
		if index+1 < len(options) {
			keyboard.Text(options[index+1].Label, "confirm:"+callID+":"+options[index+1].Value)
		}
	}

	return keyboard.Build()
}

// ==================== Keyboard Utilities ====================

// RemoveKeyboard returns Telegram keyboard removal markup.
func RemoveKeyboard() TelegramRemoveKeyboard {
	return TelegramRemoveKeyboard{
		RemoveKeyboard: true,
	}
}

// MatchAction checks if a callback query matches an action pattern.
func MatchAction(callbackData string, actionPrefix string) bool {
	return strings.HasPrefix(callbackData, actionPrefix+":")
}

// ExtractAction extracts the action name from callback data.
func ExtractAction(callbackData string) string {
	parts := strings.Split(callbackData, ":")
	if len(parts) > 1 {
		return parts[1]
	}

	return callbackData
}

// ExtractCategory extracts the action category from callback data.
func ExtractCategory(callbackData string) string {
	parts := strings.Split(callbackData, ":")
	return parts[0]
}

type replyKeyboardBuilder struct {
	keyboard ReplyKeyboard
}

func newReplyKeyboard() *replyKeyboardBuilder {
	return &replyKeyboardBuilder{
		keyboard: ReplyKeyboard{
			Keyboard: make([][]TelegramKeyboardButton, 0, 2),
		},
	}
}

func (builder *replyKeyboardBuilder) Text(label string) *replyKeyboardBuilder {
	builder.ensureRow()
	lastIndex := len(builder.keyboard.Keyboard) - 1
	builder.keyboard.Keyboard[lastIndex] = append(
		builder.keyboard.Keyboard[lastIndex],
		TelegramKeyboardButton{Text: label},
	)
	return builder
}

func (builder *replyKeyboardBuilder) Row() *replyKeyboardBuilder {
	if len(builder.keyboard.Keyboard) == 0 || len(builder.keyboard.Keyboard[len(builder.keyboard.Keyboard)-1]) > 0 {
		builder.keyboard.Keyboard = append(builder.keyboard.Keyboard, []TelegramKeyboardButton{})
	}
	return builder
}

func (builder *replyKeyboardBuilder) Resized() *replyKeyboardBuilder {
	builder.keyboard.ResizeKeyboard = true
	return builder
}

func (builder *replyKeyboardBuilder) Persistent() *replyKeyboardBuilder {
	builder.keyboard.IsPersistent = true
	return builder
}

func (builder *replyKeyboardBuilder) Build() ReplyKeyboard {
	builder.trimTrailingEmptyRow()
	return builder.keyboard
}

func (builder *replyKeyboardBuilder) ensureRow() {
	if len(builder.keyboard.Keyboard) == 0 {
		builder.keyboard.Keyboard = append(builder.keyboard.Keyboard, []TelegramKeyboardButton{})
	}
}

func (builder *replyKeyboardBuilder) trimTrailingEmptyRow() {
	lastIndex := len(builder.keyboard.Keyboard) - 1
	if lastIndex >= 0 && len(builder.keyboard.Keyboard[lastIndex]) == 0 {
		builder.keyboard.Keyboard = builder.keyboard.Keyboard[:lastIndex]
	}
}

type inlineKeyboardBuilder struct {
	keyboard InlineKeyboard
}

func newInlineKeyboard() *inlineKeyboardBuilder {
	return &inlineKeyboardBuilder{
		keyboard: InlineKeyboard{
			InlineKeyboard: make([][]TelegramInlineKeyboardButton, 0, 2),
		},
	}
}

func (builder *inlineKeyboardBuilder) Text(label string, callbackData string) *inlineKeyboardBuilder {
	builder.ensureRow()
	lastIndex := len(builder.keyboard.InlineKeyboard) - 1
	builder.keyboard.InlineKeyboard[lastIndex] = append(
		builder.keyboard.InlineKeyboard[lastIndex],
		TelegramInlineKeyboardButton{
			Text:         label,
			CallbackData: callbackData,
		},
	)
	return builder
}

func (builder *inlineKeyboardBuilder) Row() *inlineKeyboardBuilder {
	if len(builder.keyboard.InlineKeyboard) == 0 || len(builder.keyboard.InlineKeyboard[len(builder.keyboard.InlineKeyboard)-1]) > 0 {
		builder.keyboard.InlineKeyboard = append(builder.keyboard.InlineKeyboard, []TelegramInlineKeyboardButton{})
	}
	return builder
}

func (builder *inlineKeyboardBuilder) Build() InlineKeyboard {
	builder.trimTrailingEmptyRow()
	return builder.keyboard
}

func (builder *inlineKeyboardBuilder) ensureRow() {
	if len(builder.keyboard.InlineKeyboard) == 0 {
		builder.keyboard.InlineKeyboard = append(builder.keyboard.InlineKeyboard, []TelegramInlineKeyboardButton{})
	}
}

func (builder *inlineKeyboardBuilder) trimTrailingEmptyRow() {
	lastIndex := len(builder.keyboard.InlineKeyboard) - 1
	if lastIndex >= 0 && len(builder.keyboard.InlineKeyboard[lastIndex]) == 0 {
		builder.keyboard.InlineKeyboard = builder.keyboard.InlineKeyboard[:lastIndex]
	}
}
