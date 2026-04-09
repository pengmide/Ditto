/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

// Package plugins mirrors src/process/channels/plugins/index.ts.
//
// TypeScript uses this entrypoint to aggregate:
//   - BasePlugin
//   - PluginMessageHandler
//   - TelegramPlugin
//   - all public Telegram adapter helpers
//   - all public Telegram keyboard helpers
//   - DingTalkPlugin
//   - WeixinPlugin
//
// Go does not support direct symbol re-export between packages, so this file
// exposes type aliases plus wrapper functions that keep the same aggregation
// surface at the package level.
package plugins

import (
	channels "ditto-golang/src/process/channels"
	dingtalkpkg "ditto-golang/src/process/channels/plugins/dingtalk"
	telegrampkg "ditto-golang/src/process/channels/plugins/telegram"
	weixinpkg "ditto-golang/src/process/channels/plugins/weixin"
)

// TelegramPlugin mirrors the TelegramPlugin class re-export from the TS index.
type TelegramPlugin = telegrampkg.TelegramPlugin

// DingTalkPlugin mirrors the DingTalkPlugin class re-export from the TS index.
type DingTalkPlugin = dingtalkpkg.DingTalkPlugin

// WeixinPlugin mirrors the WeixinPlugin class re-export from the TS index.
type WeixinPlugin = weixinpkg.WeixinPlugin

// Telegram adapter type exports.
type TelegramContext = telegrampkg.TelegramContext
type TelegramCallbackQuery = telegrampkg.TelegramCallbackQuery
type TelegramUser = telegrampkg.TelegramUser
type TelegramChat = telegrampkg.TelegramChat
type TelegramMessage = telegrampkg.TelegramMessage
type TelegramPhotoSize = telegrampkg.TelegramPhotoSize
type TelegramDocument = telegrampkg.TelegramDocument
type TelegramVoice = telegrampkg.TelegramVoice
type TelegramAudio = telegrampkg.TelegramAudio
type TelegramVideo = telegrampkg.TelegramVideo
type TelegramSticker = telegrampkg.TelegramSticker
type TelegramSendOptions = telegrampkg.TelegramSendOptions
type TelegramSendParams = telegrampkg.TelegramSendParams
type TelegramCallbackData = telegrampkg.TelegramCallbackData

// Telegram keyboard type exports.
type TelegramKeyboardButton = telegrampkg.TelegramKeyboardButton
type TelegramInlineKeyboardButton = telegrampkg.TelegramInlineKeyboardButton
type ReplyKeyboard = telegrampkg.ReplyKeyboard
type InlineKeyboard = telegrampkg.InlineKeyboard
type TelegramRemoveKeyboard = telegrampkg.TelegramRemoveKeyboard
type AgentDisplayInfo = telegrampkg.AgentDisplayInfo
type ToolConfirmationOption = telegrampkg.ToolConfirmationOption

// TelegramMessageLimit mirrors TELEGRAM_MESSAGE_LIMIT from the TS adapter.
const TelegramMessageLimit = telegrampkg.TelegramMessageLimit

// NewTelegramPlugin is the Go constructor counterpart to importing the
// TelegramPlugin class from the TS index and instantiating it.
func NewTelegramPlugin() *TelegramPlugin {
	return telegrampkg.NewTelegramPlugin()
}

// NewDingTalkPlugin is the Go constructor counterpart to importing the
// DingTalkPlugin class from the TS index and instantiating it.
func NewDingTalkPlugin() *DingTalkPlugin {
	return dingtalkpkg.NewDingTalkPlugin()
}

// NewWeixinPlugin is the Go constructor counterpart to importing the
// WeixinPlugin class from the TS index and instantiating it.
func NewWeixinPlugin() *WeixinPlugin {
	return weixinpkg.NewWeixinPlugin()
}

// ToUnifiedIncomingMessage mirrors telegram.ToUnifiedIncomingMessage.
func ToUnifiedIncomingMessage(ctx *TelegramContext) *channels.UnifiedIncomingMessage {
	return telegrampkg.ToUnifiedIncomingMessage(ctx)
}

// ToUnifiedUser mirrors telegram.ToUnifiedUser.
func ToUnifiedUser(telegramUser *TelegramUser) *channels.UnifiedUser {
	return telegrampkg.ToUnifiedUser(telegramUser)
}

// ToTelegramSendParams mirrors telegram.ToTelegramSendParams.
func ToTelegramSendParams(message channels.UnifiedOutgoingMessage) TelegramSendParams {
	return telegrampkg.ToTelegramSendParams(message)
}

// EscapeHTML mirrors telegram.EscapeHTML.
func EscapeHTML(text string) string {
	return telegrampkg.EscapeHTML(text)
}

// EscapeMarkdownV2 mirrors telegram.EscapeMarkdownV2.
func EscapeMarkdownV2(text string) string {
	return telegrampkg.EscapeMarkdownV2(text)
}

// MarkdownToTelegramHTML mirrors telegram.MarkdownToTelegramHTML.
func MarkdownToTelegramHTML(text string) string {
	return telegrampkg.MarkdownToTelegramHTML(text)
}

// SplitMessage mirrors telegram.SplitMessage.
func SplitMessage(text string, maxLength ...int) []string {
	return telegrampkg.SplitMessage(text, maxLength...)
}

// ParseCallbackData mirrors telegram.ParseCallbackData.
func ParseCallbackData(data string) TelegramCallbackData {
	return telegrampkg.ParseCallbackData(data)
}

// BuildCallbackData mirrors telegram.BuildCallbackData.
func BuildCallbackData(action string, params ...string) string {
	return telegrampkg.BuildCallbackData(action, params...)
}

// CreateMainMenuKeyboard mirrors telegram.CreateMainMenuKeyboard.
func CreateMainMenuKeyboard() ReplyKeyboard {
	return telegrampkg.CreateMainMenuKeyboard()
}

// CreatePairingKeyboard mirrors telegram.CreatePairingKeyboard.
func CreatePairingKeyboard() ReplyKeyboard {
	return telegrampkg.CreatePairingKeyboard()
}

// CreateAgentSelectionKeyboard mirrors telegram.CreateAgentSelectionKeyboard.
func CreateAgentSelectionKeyboard(
	availableAgents []AgentDisplayInfo,
	currentAgent *channels.ChannelAgentType,
) InlineKeyboard {
	return telegrampkg.CreateAgentSelectionKeyboard(availableAgents, currentAgent)
}

// CreateResponseActionsKeyboard mirrors telegram.CreateResponseActionsKeyboard.
func CreateResponseActionsKeyboard() InlineKeyboard {
	return telegrampkg.CreateResponseActionsKeyboard()
}

// CreatePairingCodeKeyboard mirrors telegram.CreatePairingCodeKeyboard.
func CreatePairingCodeKeyboard() InlineKeyboard {
	return telegrampkg.CreatePairingCodeKeyboard()
}

// CreatePairingStatusKeyboard mirrors telegram.CreatePairingStatusKeyboard.
func CreatePairingStatusKeyboard() InlineKeyboard {
	return telegrampkg.CreatePairingStatusKeyboard()
}

// CreateConfirmationKeyboard mirrors telegram.CreateConfirmationKeyboard.
func CreateConfirmationKeyboard(confirmAction string, cancelAction string) InlineKeyboard {
	return telegrampkg.CreateConfirmationKeyboard(confirmAction, cancelAction)
}

// CreateSessionControlKeyboard mirrors telegram.CreateSessionControlKeyboard.
func CreateSessionControlKeyboard() InlineKeyboard {
	return telegrampkg.CreateSessionControlKeyboard()
}

// CreateHelpKeyboard mirrors telegram.CreateHelpKeyboard.
func CreateHelpKeyboard() InlineKeyboard {
	return telegrampkg.CreateHelpKeyboard()
}

// CreateErrorRecoveryKeyboard mirrors telegram.CreateErrorRecoveryKeyboard.
func CreateErrorRecoveryKeyboard() InlineKeyboard {
	return telegrampkg.CreateErrorRecoveryKeyboard()
}

// CreateToolConfirmationKeyboard mirrors telegram.CreateToolConfirmationKeyboard.
func CreateToolConfirmationKeyboard(callID string, options []ToolConfirmationOption) InlineKeyboard {
	return telegrampkg.CreateToolConfirmationKeyboard(callID, options)
}

// RemoveKeyboard mirrors telegram.RemoveKeyboard.
func RemoveKeyboard() TelegramRemoveKeyboard {
	return telegrampkg.RemoveKeyboard()
}

// MatchAction mirrors telegram.MatchAction.
func MatchAction(callbackData string, actionPrefix string) bool {
	return telegrampkg.MatchAction(callbackData, actionPrefix)
}

// ExtractAction mirrors telegram.ExtractAction.
func ExtractAction(callbackData string) string {
	return telegrampkg.ExtractAction(callbackData)
}

// ExtractCategory mirrors telegram.ExtractCategory.
func ExtractCategory(callbackData string) string {
	return telegrampkg.ExtractCategory(callbackData)
}
