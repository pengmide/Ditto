/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package actions

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"time"

	channels "ditto-golang/src/process/channels"
	pairing "ditto-golang/src/process/channels/pairing"
	dingtalk "ditto-golang/src/process/channels/plugins/dingtalk"
	lark "ditto-golang/src/process/channels/plugins/lark"
	telegram "ditto-golang/src/process/channels/plugins/telegram"
)

// TODO(refactor-go): Replace the map-based action result payloads in this file
// with the concrete Go mirror of src/process/channels/actions/types.ts once
// golang/src/process/channels/actions/types.go is implemented.
//
// TODO(refactor-go): Replace the reflection-based context/result field lookup
// helpers in this file with the concrete IActionContext and pairing response
// types once golang/src/process/channels/actions/types.go and
// golang/src/process/channels/pairing/PairingService.go are implemented.
//
// TODO(refactor-go): Keep the direct package calls below aligned with the Go
// mirrors of these TS files once they exist:
// - src/process/channels/pairing/PairingService.ts
// - src/process/channels/plugins/telegram/TelegramKeyboards.ts
// - src/process/channels/plugins/lark/LarkCards.ts
// - src/process/channels/plugins/dingtalk/DingTalkCards.ts
// This file intentionally does not add local shims for those external
// dependencies.

const (
	PlatformActionNamePairingShow    = "pairing.show"
	PlatformActionNamePairingRefresh = "pairing.refresh"
	PlatformActionNamePairingCheck   = "pairing.check"
	PlatformActionNamePairingHelp    = "pairing.help"
)

// PlatformActions mirrors the TS export name only.
//
// TODO(refactor-go): Replace this anonymous placeholder with the concrete
// []IRegisteredAction mirror once golang/src/process/channels/actions/types.go
// defines the handler and registration types.
var PlatformActions = []struct {
	Name        string
	Category    channels.ActionCategory
	Description string
	HandlerName string
}{
	{
		Name:        PlatformActionNamePairingShow,
		Category:    channels.ActionCategoryPlatform,
		Description: "Show pairing code",
		HandlerName: "HandlePairingShow",
	},
	{
		Name:        PlatformActionNamePairingRefresh,
		Category:    channels.ActionCategoryPlatform,
		Description: "Refresh pairing code",
		HandlerName: "HandlePairingRefresh",
	},
	{
		Name:        PlatformActionNamePairingCheck,
		Category:    channels.ActionCategoryPlatform,
		Description: "Check pairing status",
		HandlerName: "HandlePairingCheck",
	},
	{
		Name:        PlatformActionNamePairingHelp,
		Category:    channels.ActionCategoryPlatform,
		Description: "Show pairing help",
		HandlerName: "HandlePairingHelp",
	},
}

// getMainMenuMarkup returns the platform-specific main menu markup.
func getMainMenuMarkup(platform channels.PluginType) any {
	if platform == channels.PluginTypeLark {
		return lark.CreateMainMenuCard()
	}

	if platform == channels.PluginTypeDingTalk {
		return dingtalk.CreateMainMenuCard()
	}

	return telegram.CreateMainMenuKeyboard()
}

// getPairingCodeMarkup returns the platform-specific pairing code markup.
func getPairingCodeMarkup(platform channels.PluginType, code string) any {
	if platform == channels.PluginTypeLark {
		return lark.CreatePairingCard(code)
	}

	if platform == channels.PluginTypeDingTalk {
		return dingtalk.CreatePairingCard(code)
	}

	return telegram.CreatePairingCodeKeyboard()
}

// getPairingStatusMarkup returns the platform-specific pairing status markup.
func getPairingStatusMarkup(platform channels.PluginType, code string) any {
	if platform == channels.PluginTypeLark {
		return lark.CreatePairingStatusCard(code)
	}

	if platform == channels.PluginTypeDingTalk {
		return dingtalk.CreatePairingStatusCard(code)
	}

	return telegram.CreatePairingStatusKeyboard()
}

// getPairingHelpMarkup returns the platform-specific pairing help markup.
func getPairingHelpMarkup(platform channels.PluginType) any {
	if platform == channels.PluginTypeLark {
		return lark.CreatePairingHelpCard()
	}

	if platform == channels.PluginTypeDingTalk {
		return dingtalk.CreatePairingHelpCard()
	}

	return telegram.CreatePairingCodeKeyboard()
}

// HandlePairingShow handles pairing.show.
//
// Called when user sends /start or the first message.
func HandlePairingShow(context any, _ map[string]string) map[string]any {
	pairingService := pairing.GetPairingService()
	platform := platformActionsLookupPluginType(context, "platform", "Platform")
	userID := platformActionsLookupString(context, "userId", "UserID")
	displayName := platformActionsLookupOptionalString(context, "displayName", "DisplayName")

	if pairingService.IsUserAuthorized(userID, platform) {
		return platformActionsCreateSuccessResult(platformActionsBuildTextMessage(
			platformActionsJoinLines(
				"✅ <b>Authorized</b>",
				"",
				"Your account is already paired and ready to use.",
				"",
				"Send a message to start chatting, or use the buttons below.",
			),
			getMainMenuMarkup(platform),
		))
	}

	result, err := pairingService.GeneratePairingCode(userID, platform, displayName)
	if err != nil {
		return platformActionsCreateErrorResult(fmt.Sprintf("Failed to generate pairing code: %s", err.Error()))
	}

	code := platformActionsLookupString(result, "code", "Code")
	expiresAt := platformActionsLookupInt64(result, "expiresAt", "ExpiresAt")
	expiresInMinutes := platformActionsExpiresInMinutes(expiresAt)

	return platformActionsCreateSuccessResult(platformActionsBuildTextMessage(
		platformActionsJoinLines(
			"🔗 <b>Device Pairing</b>",
			"",
			"Please approve this pairing request in the AionUi app:",
			"",
			fmt.Sprintf("<code>%s</code>", code),
			"",
			fmt.Sprintf("⏱ Valid for: %d minutes", expiresInMinutes),
			"",
			"<b>Steps:</b>",
			"1. Open AionUi app",
			"2. Go to WebUI → Channels",
			`3. Click "Approve" in pending pairing requests`,
		),
		getPairingCodeMarkup(platform, code),
	))
}

// HandlePairingRefresh handles pairing.refresh.
func HandlePairingRefresh(context any, _ map[string]string) map[string]any {
	pairingService := pairing.GetPairingService()
	platform := platformActionsLookupPluginType(context, "platform", "Platform")
	userID := platformActionsLookupString(context, "userId", "UserID")
	displayName := platformActionsLookupOptionalString(context, "displayName", "DisplayName")

	if pairingService.IsUserAuthorized(userID, platform) {
		return platformActionsCreateSuccessResult(platformActionsBuildTextMessage(
			"✅ You are already paired. No need to refresh the pairing code.",
			getMainMenuMarkup(platform),
		))
	}

	result, err := pairingService.RefreshPairingCode(userID, platform, displayName)
	if err != nil {
		return platformActionsCreateErrorResult(fmt.Sprintf("Failed to refresh pairing code: %s", err.Error()))
	}

	code := platformActionsLookupString(result, "code", "Code")
	expiresAt := platformActionsLookupInt64(result, "expiresAt", "ExpiresAt")
	expiresInMinutes := platformActionsExpiresInMinutes(expiresAt)

	return platformActionsCreateSuccessResult(platformActionsBuildTextMessage(
		platformActionsJoinLines(
			"🔄 <b>New Pairing Code</b>",
			"",
			fmt.Sprintf("<code>%s</code>", code),
			"",
			fmt.Sprintf("⏱ Valid for: %d minutes", expiresInMinutes),
			"",
			"Please approve this pairing request in AionUi settings.",
		),
		getPairingCodeMarkup(platform, code),
	))
}

// HandlePairingCheck handles pairing.check.
func HandlePairingCheck(context any, _ map[string]string) map[string]any {
	pairingService := pairing.GetPairingService()
	platform := platformActionsLookupPluginType(context, "platform", "Platform")
	userID := platformActionsLookupString(context, "userId", "UserID")

	if pairingService.IsUserAuthorized(userID, platform) {
		return platformActionsCreateSuccessResult(platformActionsBuildTextMessage(
			platformActionsJoinLines(
				"✅ <b>Pairing Successful!</b>",
				"",
				"Your account is now paired and ready to use.",
				"",
				"Send a message to chat with the AI assistant.",
			),
			getMainMenuMarkup(platform),
		))
	}

	pendingRequest := pairingService.GetPendingRequestForUser(userID, platform)
	if pendingRequest != nil {
		expiresInMinutes := platformActionsExpiresInMinutes(pendingRequest.ExpiresAt)

		return platformActionsCreateSuccessResult(platformActionsBuildTextMessage(
			platformActionsJoinLines(
				"⏳ <b>Waiting for Approval</b>",
				"",
				fmt.Sprintf("Pairing code: <code>%s</code>", pendingRequest.Code),
				fmt.Sprintf("Time remaining: %d minutes", expiresInMinutes),
				"",
				"Please approve the pairing request in AionUi settings.",
			),
			getPairingStatusMarkup(platform, pendingRequest.Code),
		))
	}

	return HandlePairingShow(context, nil)
}

// HandlePairingHelp handles pairing.help.
func HandlePairingHelp(context any, _ map[string]string) map[string]any {
	platform := platformActionsLookupPluginType(context, "platform", "Platform")
	platformName := platformActionsPlatformName(platform)

	return platformActionsCreateSuccessResult(platformActionsBuildTextMessage(
		platformActionsJoinLines(
			"❓ <b>Pairing Help</b>",
			"",
			"<b>What is pairing?</b>",
			fmt.Sprintf("Pairing links your %s account with the local AionUi application.", platformName),
			"You need to pair before using the AI assistant.",
			"",
			"<b>Pairing steps:</b>",
			"1. Get pairing code (send any message)",
			"2. Open AionUi app",
			"3. Go to WebUI → Channels",
			`4. Click "Approve" in pending requests`,
			"",
			"<b>FAQ:</b>",
			"• Pairing code valid for 10 minutes, refresh if expired",
			"• AionUi app must be running",
			"• Ensure network connection is stable",
		),
		getPairingHelpMarkup(platform),
	))
}

func platformActionsCreateSuccessResult(message channels.UnifiedOutgoingMessage) map[string]any {
	return map[string]any{
		"success": true,
		"message": message,
	}
}

func platformActionsCreateErrorResult(errorText string) map[string]any {
	return map[string]any{
		"success": false,
		"error":   errorText,
		"message": platformActionsBuildTextMessage("❌ "+errorText, nil),
	}
}

func platformActionsBuildTextMessage(text string, replyMarkup any) channels.UnifiedOutgoingMessage {
	parseMode := channels.OutgoingParseModeHTML

	return channels.UnifiedOutgoingMessage{
		Type:        channels.UnifiedOutgoingMessageTypeText,
		Text:        platformActionsStringPtr(text),
		ParseMode:   &parseMode,
		ReplyMarkup: replyMarkup,
	}
}

func platformActionsPlatformName(platform channels.PluginType) string {
	if platform == channels.PluginTypeLark {
		return "Lark/Feishu"
	}

	if platform == channels.PluginTypeDingTalk {
		return "DingTalk"
	}

	return "Telegram"
}

func platformActionsExpiresInMinutes(expiresAt int64) int64 {
	return int64(math.Ceil(float64(expiresAt-time.Now().UnixMilli()) / 1000 / 60))
}

func platformActionsJoinLines(lines ...string) string {
	return strings.Join(lines, "\n")
}

func platformActionsLookupPluginType(value any, keys ...string) channels.PluginType {
	return channels.PluginType(platformActionsLookupString(value, keys...))
}

func platformActionsLookupOptionalString(value any, keys ...string) *string {
	resolved := platformActionsLookupString(value, keys...)
	if resolved == "" {
		return nil
	}

	return platformActionsStringPtr(resolved)
}

func platformActionsLookupString(value any, keys ...string) string {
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
			if text := platformActionsValueToString(direct[key]); text != "" {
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
				if text := platformActionsValueToString(entry.Interface()); text != "" {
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
			if fieldType.Name == key || strings.EqualFold(fieldType.Name, key) || platformActionsJSONFieldName(fieldType.Tag.Get("json")) == key {
				if text := platformActionsReflectString(fieldValue); text != "" {
					return text
				}
			}
		}
	}

	return ""
}

func platformActionsLookupInt64(value any, keys ...string) int64 {
	if value == nil {
		return 0
	}

	if direct, ok := value.(map[string]any); ok {
		for _, key := range keys {
			if number, ok := platformActionsValueToInt64(direct[key]); ok {
				return number
			}
		}
	}

	current := reflect.ValueOf(value)
	for current.IsValid() && current.Kind() == reflect.Pointer {
		if current.IsNil() {
			return 0
		}
		current = current.Elem()
	}

	if !current.IsValid() {
		return 0
	}

	if current.Kind() == reflect.Map {
		for _, key := range keys {
			entry := current.MapIndex(reflect.ValueOf(key))
			if entry.IsValid() {
				if number, ok := platformActionsValueToInt64(entry.Interface()); ok {
					return number
				}
			}
		}
		return 0
	}

	if current.Kind() != reflect.Struct {
		return 0
	}

	currentType := current.Type()
	for index := 0; index < current.NumField(); index++ {
		fieldType := currentType.Field(index)
		fieldValue := current.Field(index)

		for _, key := range keys {
			if fieldType.Name == key || strings.EqualFold(fieldType.Name, key) || platformActionsJSONFieldName(fieldType.Tag.Get("json")) == key {
				if number, ok := platformActionsReflectInt64(fieldValue); ok {
					return number
				}
			}
		}
	}

	return 0
}

func platformActionsReflectString(value reflect.Value) string {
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

func platformActionsReflectInt64(value reflect.Value) (int64, bool) {
	for value.IsValid() && value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return 0, false
		}
		value = value.Elem()
	}

	if !value.IsValid() {
		return 0, false
	}

	switch value.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return value.Int(), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return int64(value.Uint()), true
	case reflect.Float32, reflect.Float64:
		return int64(value.Float()), true
	default:
		return 0, false
	}
}

func platformActionsValueToString(value any) string {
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

func platformActionsValueToInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int8:
		return int64(typed), true
	case int16:
		return int64(typed), true
	case int32:
		return int64(typed), true
	case int64:
		return typed, true
	case uint:
		return int64(typed), true
	case uint8:
		return int64(typed), true
	case uint16:
		return int64(typed), true
	case uint32:
		return int64(typed), true
	case uint64:
		return int64(typed), true
	case float32:
		return int64(typed), true
	case float64:
		return int64(typed), true
	default:
		return 0, false
	}
}

func platformActionsJSONFieldName(tag string) string {
	if tag == "" {
		return ""
	}

	if index := strings.Index(tag, ","); index >= 0 {
		return tag[:index]
	}

	return tag
}

func platformActionsStringPtr(value string) *string {
	return &value
}
