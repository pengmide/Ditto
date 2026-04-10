/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package actions

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	commonconfig "ditto-golang/src/common/config"
	commontypes "ditto-golang/src/common/types"
	acp "ditto-golang/src/process/agent/acp"
	channels "ditto-golang/src/process/channels"
	agent "ditto-golang/src/process/channels/agent"
	dingtalk "ditto-golang/src/process/channels/plugins/dingtalk"
	lark "ditto-golang/src/process/channels/plugins/lark"
	telegram "ditto-golang/src/process/channels/plugins/telegram"
	channelutils "ditto-golang/src/process/channels/utils"
	services "ditto-golang/src/process/services"
	task "ditto-golang/src/process/task"
	processutils "ditto-golang/src/process/utils"
)

// TODO(refactor-go): Replace the map-based action result payloads in this file
// with the concrete Go mirror of src/process/channels/actions/types.ts once
// golang/src/process/channels/actions/types.go is implemented.
//
// TODO(refactor-go): Replace the reflection-based context and external method
// calls in this file with direct typed integrations once these Go mirrors are
// implemented:
// - golang/src/process/channels/core/ChannelManager.go
// - golang/src/process/channels/agent/ChannelMessageService.go
// - golang/src/process/channels/plugins/telegram/TelegramKeyboards.go
// - golang/src/process/channels/plugins/lark/LarkCards.go
// - golang/src/process/channels/plugins/dingtalk/DingTalkCards.go
// - golang/src/process/channels/utils/channelConversation.go
// - golang/src/process/task/workerTaskManagerSingleton.go
//
// TODO(refactor-go): The TS source creates a package cycle between
// ChannelManager and SystemActions via getChannelDefaultModel(). If the direct
// Go import of core causes an import cycle once ChannelManager.go is migrated,
// resolve that outside this file without changing the behavior mirrored here.

const (
	SystemActionNameSessionNew    = "session.new"
	SystemActionNameSessionStatus = "session.status"
	SystemActionNameHelpShow      = "help.show"
	SystemActionNameHelpFeatures  = "help.features"
	SystemActionNameHelpPairing   = "help.pairing"
	SystemActionNameHelpTips      = "help.tips"
	SystemActionNameSettingsShow  = "settings.show"
	SystemActionNameAgentShow     = "agent.show"
	SystemActionNameAgentSelect   = "agent.select"
)

var systemActionsGetChannelManager func() any

// RegisterSystemActionsChannelManagerGetter wires the channel manager accessor
// without importing the core package directly and reintroducing an import cycle.
func RegisterSystemActionsChannelManagerGetter(getter func() any) {
	systemActionsGetChannelManager = getter
}

// SystemActions mirrors the TS export name only.
//
// TODO(refactor-go): Replace this anonymous placeholder with the concrete
// []IRegisteredAction mirror once golang/src/process/channels/actions/types.go
// defines the handler and registration types.
var SystemActions = []struct {
	Name        string
	Category    channels.ActionCategory
	Description string
	HandlerName string
}{
	{
		Name:        SystemActionNameSessionNew,
		Category:    channels.ActionCategorySystem,
		Description: "Create a new conversation session",
		HandlerName: "HandleSessionNew",
	},
	{
		Name:        SystemActionNameSessionStatus,
		Category:    channels.ActionCategorySystem,
		Description: "Show current session status",
		HandlerName: "HandleSessionStatus",
	},
	{
		Name:        SystemActionNameHelpShow,
		Category:    channels.ActionCategorySystem,
		Description: "Show help menu",
		HandlerName: "HandleHelpShow",
	},
	{
		Name:        SystemActionNameHelpFeatures,
		Category:    channels.ActionCategorySystem,
		Description: "Show feature introduction",
		HandlerName: "HandleHelpFeatures",
	},
	{
		Name:        SystemActionNameHelpPairing,
		Category:    channels.ActionCategorySystem,
		Description: "Show pairing guide",
		HandlerName: "HandleHelpPairing",
	},
	{
		Name:        SystemActionNameHelpTips,
		Category:    channels.ActionCategorySystem,
		Description: "Show usage tips",
		HandlerName: "HandleHelpTips",
	},
	{
		Name:        SystemActionNameSettingsShow,
		Category:    channels.ActionCategorySystem,
		Description: "Show settings info",
		HandlerName: "HandleSettingsShow",
	},
	{
		Name:        SystemActionNameAgentShow,
		Category:    channels.ActionCategorySystem,
		Description: "Show agent selection",
		HandlerName: "HandleAgentShow",
	},
	{
		Name:        SystemActionNameAgentSelect,
		Category:    channels.ActionCategorySystem,
		Description: "Switch to a different agent",
		HandlerName: "HandleAgentSelect",
	},
}

type systemActionsSavedModel struct {
	ID       string `json:"id"`
	UseModel string `json:"useModel"`
}

type systemActionsOAuthCreds struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

type systemActionsSessionStatusData struct {
	ID           string                    `json:"id"`
	AgentType    channels.ChannelAgentType `json:"agentType"`
	CreatedAt    int64                     `json:"createdAt"`
	LastActivity int64                     `json:"lastActivity"`
}

// GetChannelDefaultModel returns the default model config for channel mode.
func GetChannelDefaultModel(platform channels.PluginType) commonconfig.TProviderWithModel {
	providerList, err := systemActionsLoadConfiguredProviders()
	if err != nil {
		log.Printf("[SystemActions] Failed to get saved model, using default: %v", err)
	}

	savedModelValue, savedModelErr := processutils.ProcessConfig.Get(systemActionsDefaultModelKey(platform))
	if savedModelErr != nil {
		log.Printf("[SystemActions] Failed to get saved model, using default: %v", savedModelErr)
	}

	savedModel, hasSavedModel := systemActionsDecodeJSONValue[systemActionsSavedModel](savedModelValue)
	if hasSavedModel && savedModel.ID != "" && savedModel.UseModel != "" {
		if savedModel.ID == commonconfig.GoogleAuthProviderID {
			if systemActionsHasLocalGeminiOAuthCreds() {
				return systemActionsBuildGoogleAuthProvider(savedModel.UseModel)
			}

			log.Printf(
				"[SystemActions] Google Auth oauth_creds.json missing or empty for channel mode (%s), falling back to API key provider",
				platform,
			)

			for _, provider := range providerList {
				if provider.Platform == "gemini" && provider.APIKey != "" && systemActionsProviderHasModel(provider, savedModel.UseModel) {
					return systemActionsProviderWithModel(provider, savedModel.UseModel)
				}
			}
		} else if provider, ok := systemActionsFindProviderWithAPIKey(providerList, savedModel.ID, savedModel.UseModel); ok {
			return provider
		}
	}

	for _, provider := range providerList {
		if provider.Platform == "gemini" && provider.APIKey != "" && len(provider.Model) > 0 {
			return systemActionsProviderWithModel(provider, provider.Model[0])
		}
	}

	for _, provider := range providerList {
		if provider.APIKey != "" && len(provider.Model) > 0 {
			log.Printf("[SystemActions] No Gemini provider with API key, using %s provider", provider.Platform)
			return systemActionsProviderWithModel(provider, provider.Model[0])
		}
	}

	if systemActionsHasLocalGeminiOAuthCreds() {
		log.Printf("[SystemActions] No API key provider found; falling back to Google OAuth credentials.")
		return systemActionsBuildGoogleAuthProvider("gemini-2.0-flash")
	}

	log.Printf("[SystemActions] No provider with valid API key found. Channel messages will fail.")
	return commonconfig.TProviderWithModel{
		ProviderBase: commonconfig.ProviderBase{
			ID:       "gemini_default",
			Platform: "gemini",
			Name:     "Gemini",
			BaseURL:  "https://generativelanguage.googleapis.com",
			APIKey:   "",
		},
		UseModel: "gemini-2.0-flash",
	}
}

func systemActionsChannelManager() any {
	if systemActionsGetChannelManager == nil {
		return nil
	}

	return systemActionsGetChannelManager()
}

// HandleSessionNew handles session.new.
func HandleSessionNew(context any, _ map[string]string) map[string]any {
	manager := systemActionsChannelManager()
	sessionManager, _ := systemActionsCallMethod(manager, "GetSessionManager")
	if systemActionsIsNil(sessionManager) {
		return systemActionsCreateErrorResult("Session manager not available")
	}

	channelUser := systemActionsLookupChannelUser(context)
	if channelUser == nil {
		return systemActionsCreateErrorResult("User not authorized")
	}

	chatID := systemActionsLookupString(context, "chatId", "ChatID")
	existingSession, _ := systemActionsCallMethod(sessionManager, "GetSession", channelUser.ID, chatID)
	if !systemActionsIsNil(existingSession) {
		messageService := agent.GetChannelMessageService()
		_, _ = systemActionsCallMethod(messageService, "ClearContext", systemActionsLookupString(existingSession, "id", "ID"))

		conversationID := systemActionsLookupString(existingSession, "conversationId", "ConversationID")
		if conversationID != "" {
			if _, err := systemActionsCallMethod(task.WorkerTaskManagerSingleton, "Kill", conversationID); err != nil {
				log.Printf("[SystemActions] Failed to kill old conversation: %v", err)
			}
		}
	}

	_, _ = systemActionsCallMethod(sessionManager, "ClearSession", channelUser.ID, chatID)

	platform := systemActionsLookupPluginType(context, "platform", "Platform")
	source := systemActionsPlatformSource(platform)

	var savedAgent any
	savedAgent, _ = processutils.ProcessConfig.Get(systemActionsAgentKey(platform))

	backend := systemActionsLookupString(savedAgent, "backend", "Backend")
	if backend == "" {
		backend = string(channels.ChannelAgentTypeGemini)
	}

	customAgentID := systemActionsLookupString(savedAgent, "customAgentId", "CustomAgentID")
	agentName := systemActionsLookupString(savedAgent, "name", "Name")

	model := GetChannelDefaultModel(platform)

	channelChatID := chatID
	resolution := channels.ResolveChannelConvType(backend)
	convType := resolution.ConvType
	name := channels.GetChannelConversationName(string(platform), &convType, resolution.ConvBackend, &channelChatID)
	conversationExtra := channelutils.BuildChannelConversationExtra(channelutils.BuildChannelConversationExtraArgs{
		Platform:      platform,
		Backend:       backend,
		CustomAgentID: systemActionsNilIfEmpty(customAgentID),
		AgentName:     systemActionsNilIfEmpty(agentName),
	})

	createParams := map[string]any{
		"model":         model,
		"source":        source,
		"name":          name,
		"channelChatId": channelChatID,
		"extra":         conversationExtra,
	}

	switch backend {
	case string(channels.ChannelAgentTypeGemini):
		createParams["type"] = "gemini"
	case string(channels.ChannelAgentTypeCodex):
		createParams["type"] = "acp"
		createParams["extra"] = systemActionsMergeStringAnyMap(conversationExtra, map[string]any{
			"backend": string(commontypes.AcpBackendCodex),
		})
	case string(channels.ChannelAgentTypeOpenClawGateway):
		createParams["type"] = "openclaw-gateway"
	default:
		createParams["type"] = "acp"
	}

	newConversation, err := systemActionsCallMethod(services.ConversationServiceSingleton, "CreateConversation", createParams)
	if err != nil {
		return systemActionsCreateErrorResult(fmt.Sprintf("Failed to create session: %s", err.Error()))
	}

	newConversationID := systemActionsLookupString(newConversation, "id", "ID")
	sessionValue, _ := systemActionsCallMethod(
		sessionManager,
		"CreateSessionWithConversation",
		*channelUser,
		newConversationID,
		channels.ChannelAgentType(convType),
		nil,
		channelChatID,
	)

	sessionID := systemActionsLookupString(sessionValue, "id", "ID")
	return systemActionsCreateSuccessResult(systemActionsBuildMessage(
		fmt.Sprintf(
			"🆕 <b>New Session Created</b>\n\nSession ID: <code>%s</code>\n\nYou can start a new conversation now!",
			systemActionsLastChars(sessionID, 8),
		),
		systemActionsMainMenuMarkup(platform),
		systemActionsHTMLParseMode(),
	))
}

// HandleSessionStatus handles session.status.
func HandleSessionStatus(context any, _ map[string]string) map[string]any {
	manager := systemActionsChannelManager()
	sessionManager, _ := systemActionsCallMethod(manager, "GetSessionManager")
	if systemActionsIsNil(sessionManager) {
		return systemActionsCreateErrorResult("Session manager not available")
	}

	platform := systemActionsLookupPluginType(context, "platform", "Platform")
	chatID := systemActionsLookupString(context, "chatId", "ChatID")
	channelUser := systemActionsLookupChannelUser(context)

	var session any
	if channelUser != nil {
		session, _ = systemActionsCallMethod(sessionManager, "GetSession", channelUser.ID, chatID)
	}

	if platform == channels.PluginTypeLark {
		return systemActionsCreateSuccessResult(systemActionsBuildMessage(
			"",
			lark.CreateSessionStatusCard(systemActionsLarkSessionStatusPayload(session)),
			nil,
		))
	}

	if platform == channels.PluginTypeDingTalk {
		return systemActionsCreateSuccessResult(systemActionsBuildMessage(
			"",
			dingtalk.CreateSessionStatusCard(systemActionsDingTalkSessionStatusPayload(session)),
			nil,
		))
	}

	if systemActionsIsNil(session) {
		return systemActionsCreateSuccessResult(systemActionsBuildMessage(
			"📊 <b>Session Status</b>\n\nNo active session.\n\nSend a message to start a new conversation, or tap the \"New Chat\" button.",
			telegram.CreateSessionControlKeyboard(),
			systemActionsHTMLParseMode(),
		))
	}

	duration := int64(math.Floor(float64(time.Now().UnixMilli()-systemActionsLookupInt64(session, "createdAt", "CreatedAt")) / 1000 / 60))
	lastActivity := int64(math.Floor(float64(time.Now().UnixMilli()-systemActionsLookupInt64(session, "lastActivity", "LastActivity")) / 1000))
	agentType := systemActionsLookupString(session, "agentType", "AgentType")
	sessionID := systemActionsLookupString(session, "id", "ID")

	return systemActionsCreateSuccessResult(systemActionsBuildMessage(
		systemActionsJoinLines(
			"📊 <b>Session Status</b>",
			"",
			fmt.Sprintf("🤖 Agent: <code>%s</code>", agentType),
			fmt.Sprintf("⏱ Duration: %d min", duration),
			fmt.Sprintf("📝 Last activity: %d sec ago", lastActivity),
			fmt.Sprintf("🔖 Session ID: <code>%s</code>", systemActionsLastChars(sessionID, 8)),
		),
		telegram.CreateSessionControlKeyboard(),
		systemActionsHTMLParseMode(),
	))
}

// HandleHelpShow handles help.show.
func HandleHelpShow(context any, _ map[string]string) map[string]any {
	platform := systemActionsLookupPluginType(context, "platform", "Platform")

	if platform == channels.PluginTypeLark {
		return systemActionsCreateSuccessResult(systemActionsBuildMessage("", lark.CreateHelpCard(), nil))
	}

	if platform == channels.PluginTypeDingTalk {
		return systemActionsCreateSuccessResult(systemActionsBuildMessage("", dingtalk.CreateHelpCard(), nil))
	}

	return systemActionsCreateSuccessResult(systemActionsBuildMessage(
		systemActionsJoinLines(
			"❓ <b>AionUi Assistant</b>",
			"",
			"A remote assistant to interact with AionUi via Telegram.",
			"",
			"<b>Common Actions:</b>",
			"• 🆕 New Chat - Start a new session",
			"• 📊 Status - View current session status",
			"• ❓ Help - Show this help message",
			"",
			"Send a message to chat with the AI assistant.",
		),
		telegram.CreateHelpKeyboard(),
		systemActionsHTMLParseMode(),
	))
}

// HandleHelpFeatures handles help.features.
func HandleHelpFeatures(context any, _ map[string]string) map[string]any {
	platform := systemActionsLookupPluginType(context, "platform", "Platform")

	if platform == channels.PluginTypeLark {
		return systemActionsCreateSuccessResult(systemActionsBuildMessage("", lark.CreateFeaturesCard(), nil))
	}

	if platform == channels.PluginTypeDingTalk {
		return systemActionsCreateSuccessResult(systemActionsBuildMessage("", dingtalk.CreateFeaturesCard(), nil))
	}

	return systemActionsCreateSuccessResult(systemActionsBuildMessage(
		systemActionsJoinLines(
			"🤖 <b>Features</b>",
			"",
			"<b>AI Chat</b>",
			"• Natural language conversation",
			"• Streaming output, real-time display",
			"• Context memory support",
			"",
			"<b>Session Management</b>",
			"• Single session mode",
			"• Clear context anytime",
			"• View session status",
			"",
			"<b>Message Actions</b>",
			"• Copy reply content",
			"• Regenerate reply",
			"• Continue conversation",
		),
		telegram.CreateHelpKeyboard(),
		systemActionsHTMLParseMode(),
	))
}

// HandleHelpPairing handles help.pairing.
func HandleHelpPairing(context any, _ map[string]string) map[string]any {
	platform := systemActionsLookupPluginType(context, "platform", "Platform")

	if platform == channels.PluginTypeLark {
		return systemActionsCreateSuccessResult(systemActionsBuildMessage("", lark.CreatePairingGuideCard(), nil))
	}

	if platform == channels.PluginTypeDingTalk {
		return systemActionsCreateSuccessResult(systemActionsBuildMessage("", dingtalk.CreatePairingGuideCard(), nil))
	}

	return systemActionsCreateSuccessResult(systemActionsBuildMessage(
		systemActionsJoinLines(
			"🔗 <b>Pairing Guide</b>",
			"",
			"<b>First-time Setup:</b>",
			"1. Send any message to the bot",
			"2. Bot displays pairing code",
			"3. Approve pairing in AionUi settings",
			"4. Ready to use after pairing",
			"",
			"<b>Notes:</b>",
			"• Pairing code valid for 10 minutes",
			"• AionUi app must be running",
			"• One Telegram account can only pair once",
		),
		telegram.CreateHelpKeyboard(),
		systemActionsHTMLParseMode(),
	))
}

// HandleHelpTips handles help.tips.
func HandleHelpTips(context any, _ map[string]string) map[string]any {
	platform := systemActionsLookupPluginType(context, "platform", "Platform")

	if platform == channels.PluginTypeLark {
		return systemActionsCreateSuccessResult(systemActionsBuildMessage("", lark.CreateTipsCard(), nil))
	}

	if platform == channels.PluginTypeDingTalk {
		return systemActionsCreateSuccessResult(systemActionsBuildMessage("", dingtalk.CreateTipsCard(), nil))
	}

	return systemActionsCreateSuccessResult(systemActionsBuildMessage(
		systemActionsJoinLines(
			"💬 <b>Tips</b>",
			"",
			"<b>Effective Conversations:</b>",
			"• Be clear and specific",
			"• Feel free to ask follow-ups",
			"• Regenerate if not satisfied",
			"",
			"<b>Quick Actions:</b>",
			"• Use bottom buttons for quick access",
			"• Tap message buttons for actions",
			"• New chat clears history context",
		),
		telegram.CreateHelpKeyboard(),
		systemActionsHTMLParseMode(),
	))
}

// HandleSettingsShow handles settings.show.
func HandleSettingsShow(context any, _ map[string]string) map[string]any {
	platform := systemActionsLookupPluginType(context, "platform", "Platform")

	if platform == channels.PluginTypeLark {
		return systemActionsCreateSuccessResult(systemActionsBuildMessage("", lark.CreateSettingsCard(), nil))
	}

	if platform == channels.PluginTypeDingTalk {
		return systemActionsCreateSuccessResult(systemActionsBuildMessage("", dingtalk.CreateSettingsCard(), nil))
	}

	return systemActionsCreateSuccessResult(systemActionsBuildMessage(
		systemActionsJoinLines(
			"⚙️ <b>Settings</b>",
			"",
			"Channel settings need to be configured in the AionUi app.",
			"",
			"Open AionUi → WebUI → Channels",
		),
		telegram.CreateMainMenuKeyboard(),
		systemActionsHTMLParseMode(),
	))
}

// HandleAgentShow handles agent.show.
func HandleAgentShow(context any, _ map[string]string) map[string]any {
	manager := systemActionsChannelManager()
	sessionManager, _ := systemActionsCallMethod(manager, "GetSessionManager")
	if systemActionsIsNil(sessionManager) {
		return systemActionsCreateErrorResult("Session manager not available")
	}

	platform := systemActionsLookupPluginType(context, "platform", "Platform")
	chatID := systemActionsLookupString(context, "chatId", "ChatID")
	channelUser := systemActionsLookupChannelUser(context)

	currentAgent := channels.ChannelAgentTypeGemini
	if channelUser != nil {
		session, _ := systemActionsCallMethod(sessionManager, "GetSession", channelUser.ID, chatID)
		if agentType := systemActionsLookupString(session, "agentType", "AgentType"); agentType != "" {
			currentAgent = channels.ChannelAgentType(agentType)
		}
	}

	availableAgents := getAvailableChannelAgents()
	if len(availableAgents) == 0 {
		return systemActionsCreateErrorResult("No agents available")
	}

	if platform == channels.PluginTypeLark {
		return systemActionsCreateSuccessResult(systemActionsBuildMessage(
			"",
			lark.CreateAgentSelectionCard(systemActionsLarkAgentDisplayInfo(availableAgents), currentAgent),
			nil,
		))
	}

	if platform == channels.PluginTypeDingTalk {
		return systemActionsCreateSuccessResult(systemActionsBuildMessage(
			"",
			dingtalk.CreateAgentSelectionCard(
				systemActionsDingTalkAgentDisplayInfo(availableAgents),
				systemActionsStringPtr(string(currentAgent)),
			),
			nil,
		))
	}

	return systemActionsCreateSuccessResult(systemActionsBuildMessage(
		systemActionsJoinLines(
			"🔄 <b>Switch Agent</b>",
			"",
			"Select an AI agent for your conversations:",
			"",
			fmt.Sprintf("Current: <b>%s</b>", getAgentDisplayName(currentAgent)),
		),
		telegram.CreateAgentSelectionKeyboard(availableAgents, systemActionsChannelAgentTypePointer(currentAgent)),
		systemActionsHTMLParseMode(),
	))
}

// HandleAgentSelect handles agent.select.
func HandleAgentSelect(context any, params map[string]string) map[string]any {
	manager := systemActionsChannelManager()
	sessionManager, _ := systemActionsCallMethod(manager, "GetSessionManager")
	if systemActionsIsNil(sessionManager) {
		return systemActionsCreateErrorResult("Session manager not available")
	}

	channelUser := systemActionsLookupChannelUser(context)
	if channelUser == nil {
		return systemActionsCreateErrorResult("User not authorized")
	}

	newAgentType := channels.ChannelAgentType(systemActionsParam(params, "agentType"))
	availableAgents := getAvailableChannelAgents()
	isValidAgent := false
	for _, agentInfo := range availableAgents {
		if agentInfo.Type == newAgentType {
			isValidAgent = true
			break
		}
	}

	if newAgentType == "" || !isValidAgent {
		return systemActionsCreateErrorResult("Invalid or unavailable agent type")
	}

	platform := systemActionsLookupPluginType(context, "platform", "Platform")
	chatID := systemActionsLookupString(context, "chatId", "ChatID")
	existingSession, _ := systemActionsCallMethod(sessionManager, "GetSession", channelUser.ID, chatID)

	if systemActionsLookupString(existingSession, "agentType", "AgentType") == string(newAgentType) {
		return systemActionsCreateSuccessResult(systemActionsBuildMessage(
			fmt.Sprintf("✓ Already using <b>%s</b>", getAgentDisplayName(newAgentType)),
			systemActionsMainMenuMarkup(platform),
			systemActionsHTMLParseMode(),
		))
	}

	if !systemActionsIsNil(existingSession) {
		messageService := agent.GetChannelMessageService()
		_, _ = systemActionsCallMethod(messageService, "ClearContext", systemActionsLookupString(existingSession, "id", "ID"))

		conversationID := systemActionsLookupString(existingSession, "conversationId", "ConversationID")
		if conversationID != "" {
			if _, err := systemActionsCallMethod(task.WorkerTaskManagerSingleton, "Kill", conversationID); err != nil {
				log.Printf("[SystemActions] Failed to kill old conversation: %v", err)
			}
		}
	}

	_, _ = systemActionsCallMethod(sessionManager, "ClearSession", channelUser.ID, chatID)
	_, _ = systemActionsCallMethod(sessionManager, "CreateSession", *channelUser, newAgentType, nil, chatID)

	return systemActionsCreateSuccessResult(systemActionsBuildMessage(
		systemActionsJoinLines(
			fmt.Sprintf("✓ <b>Switched to %s</b>", getAgentDisplayName(newAgentType)),
			"",
			"A new conversation has been started.",
			"",
			"Send a message to begin!",
		),
		systemActionsMainMenuMarkup(platform),
		systemActionsHTMLParseMode(),
	))
}

func getAgentDisplayName(agentType channels.ChannelAgentType) string {
	names := map[channels.ChannelAgentType]string{
		channels.ChannelAgentTypeGemini:          "🤖 Gemini",
		channels.ChannelAgentTypeACP:             "🧠 Claude",
		channels.ChannelAgentTypeCodex:           "⚡ Codex",
		channels.ChannelAgentTypeOpenClawGateway: "🦞 OpenClaw",
	}

	if name, ok := names[agentType]; ok {
		return name
	}

	return string(agentType)
}

func backendToChannelAgentType(backend string) (channels.ChannelAgentType, bool) {
	mapping := map[string]channels.ChannelAgentType{
		string(commontypes.AcpBackendGemini):          channels.ChannelAgentTypeGemini,
		string(commontypes.AcpBackendClaude):          channels.ChannelAgentTypeACP,
		string(commontypes.AcpBackendCodex):           channels.ChannelAgentTypeCodex,
		string(commontypes.AcpBackendOpenClawGateway): channels.ChannelAgentTypeOpenClawGateway,
	}

	value, ok := mapping[backend]
	return value, ok
}

func getAgentEmoji(backend string) string {
	emojis := map[string]string{
		string(commontypes.AcpBackendGemini):          "🤖",
		string(commontypes.AcpBackendClaude):          "🧠",
		string(commontypes.AcpBackendCodex):           "⚡",
		string(commontypes.AcpBackendOpenClawGateway): "🦞",
	}

	if emoji, ok := emojis[backend]; ok {
		return emoji
	}

	return "🤖"
}

func getAvailableChannelAgents() []telegram.AgentDisplayInfo {
	detectedAgents := acp.AcpDetectorInstance.GetDetectedAgents()
	availableAgents := []telegram.AgentDisplayInfo{
		{
			Type:  channels.ChannelAgentTypeGemini,
			Emoji: "🤖",
			Name:  "Gemini",
		},
	}

	seenTypes := map[channels.ChannelAgentType]struct{}{
		channels.ChannelAgentTypeGemini: {},
	}

	for _, detected := range detectedAgents {
		channelType, ok := backendToChannelAgentType(string(detected.Backend))
		if !ok {
			continue
		}

		if _, exists := seenTypes[channelType]; exists {
			continue
		}

		availableAgents = append(availableAgents, telegram.AgentDisplayInfo{
			Type:  channelType,
			Emoji: getAgentEmoji(string(detected.Backend)),
			Name:  detected.Name,
		})
		seenTypes[channelType] = struct{}{}
	}

	return availableAgents
}

func systemActionsLoadConfiguredProviders() ([]commonconfig.IProvider, error) {
	value, err := processutils.ProcessConfig.Get("model.config")
	if err != nil {
		return []commonconfig.IProvider{}, err
	}

	providers, ok := systemActionsDecodeJSONValue[[]commonconfig.IProvider](value)
	if !ok {
		return []commonconfig.IProvider{}, nil
	}

	return providers, nil
}

func systemActionsFindProviderWithAPIKey(
	providers []commonconfig.IProvider,
	providerID string,
	modelName string,
) (commonconfig.TProviderWithModel, bool) {
	for _, provider := range providers {
		if provider.ID == providerID && provider.APIKey != "" && systemActionsProviderHasModel(provider, modelName) {
			return systemActionsProviderWithModel(provider, modelName), true
		}
	}

	return commonconfig.TProviderWithModel{}, false
}

func systemActionsProviderHasModel(provider commonconfig.IProvider, modelName string) bool {
	for _, name := range provider.Model {
		if name == modelName {
			return true
		}
	}

	return false
}

func systemActionsProviderWithModel(provider commonconfig.IProvider, useModel string) commonconfig.TProviderWithModel {
	return commonconfig.TProviderWithModel{
		ProviderBase: provider.ProviderBase,
		UseModel:     useModel,
	}
}

func systemActionsBuildGoogleAuthProvider(useModel string) commonconfig.TProviderWithModel {
	enabled := true

	return commonconfig.TProviderWithModel{
		ProviderBase: commonconfig.ProviderBase{
			ID:       commonconfig.GoogleAuthProviderID,
			Name:     "Gemini Google Auth",
			Platform: "gemini-with-google-auth",
			BaseURL:  "",
			APIKey:   "",
			Enabled:  &enabled,
		},
		UseModel: useModel,
	}
}

func systemActionsHasLocalGeminiOAuthCreds() bool {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return false
	}

	content, err := os.ReadFile(filepath.Join(homeDir, ".gemini", "oauth_creds.json"))
	if err != nil {
		return false
	}

	var creds systemActionsOAuthCreds
	if err := json.Unmarshal(content, &creds); err != nil {
		return false
	}

	return strings.TrimSpace(creds.AccessToken) != "" || strings.TrimSpace(creds.RefreshToken) != ""
}

func systemActionsCreateSuccessResult(message channels.UnifiedOutgoingMessage) map[string]any {
	return map[string]any{
		"success": true,
		"message": message,
	}
}

func systemActionsCreateErrorResult(errorText string) map[string]any {
	return map[string]any{
		"success": false,
		"error":   errorText,
		"message": systemActionsBuildMessage("❌ "+errorText, nil, systemActionsHTMLParseMode()),
	}
}

func systemActionsBuildMessage(
	text string,
	replyMarkup any,
	parseMode *channels.OutgoingParseMode,
) channels.UnifiedOutgoingMessage {
	return channels.UnifiedOutgoingMessage{
		Type:        channels.UnifiedOutgoingMessageTypeText,
		Text:        systemActionsStringPtr(text),
		ParseMode:   parseMode,
		ReplyMarkup: replyMarkup,
	}
}

func systemActionsHTMLParseMode() *channels.OutgoingParseMode {
	parseMode := channels.OutgoingParseModeHTML
	return &parseMode
}

func systemActionsMainMenuMarkup(platform channels.PluginType) any {
	if platform == channels.PluginTypeLark {
		return lark.CreateMainMenuCard()
	}

	if platform == channels.PluginTypeDingTalk {
		return dingtalk.CreateMainMenuCard()
	}

	return telegram.CreateMainMenuKeyboard()
}

func systemActionsSessionStatusPayload(session any) any {
	if systemActionsIsNil(session) {
		return nil
	}

	return systemActionsSessionStatusData{
		ID:           systemActionsLookupString(session, "id", "ID"),
		AgentType:    channels.ChannelAgentType(systemActionsLookupString(session, "agentType", "AgentType")),
		CreatedAt:    systemActionsLookupInt64(session, "createdAt", "CreatedAt"),
		LastActivity: systemActionsLookupInt64(session, "lastActivity", "LastActivity"),
	}
}

func systemActionsLarkSessionStatusPayload(session any) *lark.SessionInfo {
	payload := systemActionsSessionStatusPayload(session)
	if payload == nil {
		return nil
	}

	typed := payload.(systemActionsSessionStatusData)
	return &lark.SessionInfo{
		ID:           typed.ID,
		AgentType:    typed.AgentType,
		CreatedAt:    typed.CreatedAt,
		LastActivity: typed.LastActivity,
	}
}

func systemActionsDingTalkSessionStatusPayload(session any) *dingtalk.SessionInfo {
	payload := systemActionsSessionStatusPayload(session)
	if payload == nil {
		return nil
	}

	typed := payload.(systemActionsSessionStatusData)
	return &dingtalk.SessionInfo{
		Id:           typed.ID,
		AgentType:    string(typed.AgentType),
		CreatedAt:    typed.CreatedAt,
		LastActivity: typed.LastActivity,
	}
}

func systemActionsLarkAgentDisplayInfo(
	availableAgents []telegram.AgentDisplayInfo,
) []lark.AgentDisplayInfo {
	result := make([]lark.AgentDisplayInfo, 0, len(availableAgents))
	for _, agentInfo := range availableAgents {
		result = append(result, lark.AgentDisplayInfo{
			Type:  agentInfo.Type,
			Emoji: agentInfo.Emoji,
			Name:  agentInfo.Name,
		})
	}

	return result
}

func systemActionsDingTalkAgentDisplayInfo(
	availableAgents []telegram.AgentDisplayInfo,
) []dingtalk.AgentDisplayInfo {
	result := make([]dingtalk.AgentDisplayInfo, 0, len(availableAgents))
	for _, agentInfo := range availableAgents {
		result = append(result, dingtalk.AgentDisplayInfo{
			Type:  string(agentInfo.Type),
			Emoji: agentInfo.Emoji,
			Name:  agentInfo.Name,
		})
	}

	return result
}

func systemActionsChannelAgentTypePointer(
	value channels.ChannelAgentType,
) *channels.ChannelAgentType {
	cloned := value
	return &cloned
}

func systemActionsDefaultModelKey(platform channels.PluginType) string {
	switch platform {
	case channels.PluginTypeLark:
		return "assistant.lark.defaultModel"
	case channels.PluginTypeDingTalk:
		return "assistant.dingtalk.defaultModel"
	case channels.PluginTypeWeixin:
		return "assistant.weixin.defaultModel"
	default:
		return "assistant.telegram.defaultModel"
	}
}

func systemActionsAgentKey(platform channels.PluginType) string {
	switch platform {
	case channels.PluginTypeLark:
		return "assistant.lark.agent"
	case channels.PluginTypeDingTalk:
		return "assistant.dingtalk.agent"
	case channels.PluginTypeWeixin:
		return "assistant.weixin.agent"
	default:
		return "assistant.telegram.agent"
	}
}

func systemActionsPlatformSource(platform channels.PluginType) string {
	switch platform {
	case channels.PluginTypeLark:
		return "lark"
	case channels.PluginTypeDingTalk:
		return "dingtalk"
	case channels.PluginTypeWeixin:
		return "weixin"
	default:
		return "telegram"
	}
}

func systemActionsParam(params map[string]string, key string) string {
	if params == nil {
		return ""
	}

	return strings.TrimSpace(params[key])
}

func systemActionsLookupChannelUser(context any) *channels.ChannelUser {
	value := systemActionsLookupValue(context, "channelUser", "ChannelUser")
	if value == nil {
		return nil
	}

	if user, ok := value.(channels.ChannelUser); ok {
		return &user
	}

	if user, ok := value.(*channels.ChannelUser); ok {
		return user
	}

	user, ok := systemActionsDecodeJSONValue[channels.ChannelUser](value)
	if !ok || user.ID == "" {
		return nil
	}

	return &user
}

func systemActionsLookupPluginType(value any, keys ...string) channels.PluginType {
	return channels.PluginType(systemActionsLookupString(value, keys...))
}

func systemActionsLookupOptionalString(value any, keys ...string) *string {
	resolved := systemActionsLookupString(value, keys...)
	if resolved == "" {
		return nil
	}

	return systemActionsStringPtr(resolved)
}

func systemActionsLookupValue(value any, keys ...string) any {
	if value == nil {
		return nil
	}

	if direct, ok := value.(map[string]any); ok {
		for _, key := range keys {
			if resolved, exists := direct[key]; exists {
				return resolved
			}
		}
	}

	if direct, ok := value.(map[string]string); ok {
		for _, key := range keys {
			if resolved, exists := direct[key]; exists {
				return resolved
			}
		}
	}

	current := reflect.ValueOf(value)
	for current.IsValid() && (current.Kind() == reflect.Pointer || current.Kind() == reflect.Interface) {
		if current.IsNil() {
			return nil
		}
		current = current.Elem()
	}

	if !current.IsValid() {
		return nil
	}

	if current.Kind() == reflect.Map {
		for _, key := range keys {
			entry := current.MapIndex(reflect.ValueOf(key))
			if entry.IsValid() && entry.CanInterface() {
				return entry.Interface()
			}
		}
		return nil
	}

	if current.Kind() != reflect.Struct {
		return nil
	}

	currentType := current.Type()
	for index := 0; index < current.NumField(); index++ {
		fieldType := currentType.Field(index)
		fieldValue := current.Field(index)

		if !fieldValue.IsValid() || !fieldValue.CanInterface() {
			continue
		}

		for _, key := range keys {
			if fieldType.Name == key || strings.EqualFold(fieldType.Name, key) || systemActionsJSONFieldName(fieldType.Tag.Get("json")) == key {
				return fieldValue.Interface()
			}
		}
	}

	return nil
}

func systemActionsLookupString(value any, keys ...string) string {
	return systemActionsValueToString(systemActionsLookupValue(value, keys...))
}

func systemActionsLookupInt64(value any, keys ...string) int64 {
	number, ok := systemActionsValueToInt64(systemActionsLookupValue(value, keys...))
	if !ok {
		return 0
	}

	return number
}

func systemActionsCallMethod(target any, methodName string, args ...any) (any, error) {
	if systemActionsIsNil(target) {
		return nil, fmt.Errorf("TODO(refactor-go): cannot call %s on <nil>", methodName)
	}

	targetValue := reflect.ValueOf(target)
	method := targetValue.MethodByName(methodName)
	if !method.IsValid() {
		if targetValue.Kind() != reflect.Pointer && targetValue.CanAddr() {
			method = targetValue.Addr().MethodByName(methodName)
		}
	}

	if !method.IsValid() {
		return nil, fmt.Errorf("TODO(refactor-go): method %s is not available on %T", methodName, target)
	}

	callArgs, err := systemActionsBuildCallArgs(method.Type(), args)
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

func systemActionsBuildCallArgs(methodType reflect.Type, args []any) ([]reflect.Value, error) {
	if methodType.IsVariadic() {
		return nil, fmt.Errorf("TODO(refactor-go): variadic external methods are not supported")
	}

	if len(args) != methodType.NumIn() {
		return nil, fmt.Errorf("TODO(refactor-go): expected %d args, got %d", methodType.NumIn(), len(args))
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

		converted, ok := systemActionsJSONConvert(argument, paramType)
		if !ok {
			return nil, fmt.Errorf(
				"TODO(refactor-go): cannot convert argument %d (%T) to %s",
				index,
				argument,
				paramType.String(),
			)
		}

		callArgs = append(callArgs, converted)
	}

	return callArgs, nil
}

func systemActionsJSONConvert(value any, targetType reflect.Type) (reflect.Value, bool) {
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

func systemActionsDecodeJSONValue[T any](value any) (T, bool) {
	var zero T
	if value == nil {
		return zero, false
	}

	if typed, ok := value.(T); ok {
		return typed, true
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return zero, false
	}

	var decoded T
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return zero, false
	}

	return decoded, true
}

func systemActionsValueToString(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case *string:
		if typed == nil {
			return ""
		}
		return strings.TrimSpace(*typed)
	case fmt.Stringer:
		return strings.TrimSpace(typed.String())
	default:
		return ""
	}
}

func systemActionsValueToInt64(value any) (int64, bool) {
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

func systemActionsJSONFieldName(tag string) string {
	if tag == "" {
		return ""
	}

	if index := strings.Index(tag, ","); index >= 0 {
		return tag[:index]
	}

	return tag
}

func systemActionsIsNil(value any) bool {
	if value == nil {
		return true
	}

	inspected := reflect.ValueOf(value)
	switch inspected.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func:
		return inspected.IsNil()
	default:
		return false
	}
}

func systemActionsMergeStringAnyMap(left any, right map[string]any) map[string]any {
	result := map[string]any{}

	if existing, ok := systemActionsDecodeJSONValue[map[string]any](left); ok {
		for key, value := range existing {
			result[key] = value
		}
	}

	for key, value := range right {
		result[key] = value
	}

	return result
}

func systemActionsJoinLines(lines ...string) string {
	return strings.Join(lines, "\n")
}

func systemActionsLastChars(value string, length int) string {
	if len(value) <= length {
		return value
	}

	return value[len(value)-length:]
}

func systemActionsNilIfEmpty(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}

	return systemActionsStringPtr(value)
}

func systemActionsStringPtr(value string) *string {
	return &value
}
