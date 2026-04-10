/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package gateway

import (
	"fmt"
	"log"
	"reflect"
	"strings"
	"sync"
	"time"

	commonchat "ditto-golang/src/common/chat"
	channels "ditto-golang/src/process/channels"
	actions "ditto-golang/src/process/channels/actions"
	agent "ditto-golang/src/process/channels/agent"
	dingtalk "ditto-golang/src/process/channels/plugins/dingtalk"
	lark "ditto-golang/src/process/channels/plugins/lark"
	telegram "ditto-golang/src/process/channels/plugins/telegram"
	weixin "ditto-golang/src/process/channels/plugins/weixin"
	channelutils "ditto-golang/src/process/channels/utils"
	services "ditto-golang/src/process/services"
	processutils "ditto-golang/src/process/utils"
)

const actionExecutorUpdateThrottleMs int64 = 500

// ActionExecutor mirrors src/process/channels/gateway/ActionExecutor.ts.
//
// TODO(refactor-go): Replace the explicit direct call sites in this file with
// the stable Go mirrors of the following TS files once those packages expose
// concrete package-level APIs and stop depending on empty placeholder files:
//   - src/process/services/database/index.ts
//   - src/process/services/conversationServiceSingleton.ts
//   - src/process/channels/actions/types.ts
//   - src/process/channels/pairing/PairingService.ts
//   - src/process/channels/plugins/{telegram,lark,dingtalk,weixin}/*.ts
//   - src/process/channels/utils/channelConversation.ts
//   - src/process/channels/utils/channelSendProtocol.ts
//
// This file intentionally keeps those external dependencies as direct call
// boundaries rather than adding local shims for packages that are still empty.
type ActionExecutor struct {
	pluginManager  *PluginManager
	sessionManager any
	pairingService any

	actionRegistry map[string]actionExecutorRegisteredAction
}

type actionExecutorRegisteredAction struct {
	Name        string
	Category    channels.ActionCategory
	Description string
	Handler     actionExecutorHandlerFunc
}

type actionExecutorHandlerFunc func(context any, params map[string]string) map[string]any

type actionExecutorContext struct {
	Platform          channels.PluginType             `json:"platform"`
	PluginID          string                          `json:"pluginId"`
	UserID            string                          `json:"userId"`
	ChatID            string                          `json:"chatId"`
	DisplayName       string                          `json:"displayName,omitempty"`
	ChannelUser       *channels.ChannelUser           `json:"channelUser,omitempty"`
	SessionID         string                          `json:"sessionId,omitempty"`
	ConversationID    string                          `json:"conversationId,omitempty"`
	OriginalMessage   channels.UnifiedIncomingMessage `json:"originalMessage"`
	OriginalMessageID string                          `json:"originalMessageId,omitempty"`

	sendMessageFn func(channels.UnifiedOutgoingMessage) (string, error)
	editMessageFn func(string, channels.UnifiedOutgoingMessage) error
}

type actionExecutorStreamState struct {
	mu sync.Mutex

	lastUpdateTime int64
	pendingTimer   *time.Timer
	pendingMessage *channels.UnifiedOutgoingMessage
	sentMessageIDs []string
	lastMessage    *channels.UnifiedOutgoingMessage
}

func NewActionExecutor(pluginManager any, sessionManager any, pairingService any) (*ActionExecutor, error) {
	typedPluginManager, ok := pluginManager.(*PluginManager)
	if !ok || typedPluginManager == nil {
		return nil, pluginManagerTodo("ActionExecutor requires *PluginManager, got %T", pluginManager)
	}

	executor := &ActionExecutor{
		pluginManager:  typedPluginManager,
		sessionManager: sessionManager,
		pairingService: pairingService,
		actionRegistry: make(map[string]actionExecutorRegisteredAction),
	}

	executor.registerActions()
	return executor, nil
}

func (context *actionExecutorContext) SendMessage(message channels.UnifiedOutgoingMessage) (string, error) {
	if context == nil || context.sendMessageFn == nil {
		return "", pluginManagerTodo("actionExecutorContext.SendMessage is not configured")
	}

	return context.sendMessageFn(message)
}

func (context *actionExecutorContext) EditMessage(messageID string, message channels.UnifiedOutgoingMessage) error {
	if context == nil || context.editMessageFn == nil {
		return pluginManagerTodo("actionExecutorContext.EditMessage is not configured")
	}

	return context.editMessageFn(messageID, message)
}

// GetMessageHandler returns the plugin message handler.
func (executor *ActionExecutor) GetMessageHandler() any {
	return func(message channels.UnifiedIncomingMessage) error {
		return executor.handleIncomingMessage(message)
	}
}

func (executor *ActionExecutor) handleIncomingMessage(message channels.UnifiedIncomingMessage) error {
	if executor == nil {
		return pluginManagerTodo("ActionExecutor receiver is nil")
	}

	plugin := executor.getPluginForMessage(message)
	if pluginManagerIsNil(plugin) {
		log.Printf("[ActionExecutor] No plugin found for platform: %s", message.Platform)
		return nil
	}

	context := &actionExecutorContext{
		Platform:          message.Platform,
		PluginID:          fmt.Sprintf("%s_default", message.Platform), // TODO(refactor-go): use actual plugin ID.
		UserID:            message.User.ID,
		ChatID:            message.ChatID,
		DisplayName:       message.User.DisplayName,
		OriginalMessage:   message,
		OriginalMessageID: message.ID,
	}
	context.sendMessageFn = func(outgoing channels.UnifiedOutgoingMessage) (string, error) {
		result, err := pluginManagerCallMethod(plugin, "SendMessage", message.ChatID, outgoing)
		if err != nil {
			return "", err
		}

		return pluginManagerValueToString(result), nil
	}
	context.editMessageFn = func(messageID string, outgoing channels.UnifiedOutgoingMessage) error {
		_, err := pluginManagerCallMethod(plugin, "EditMessage", message.ChatID, messageID, outgoing)
		return err
	}

	if err := executor.handleIncomingMessageInner(context, message); err != nil {
		log.Printf("[ActionExecutor] Error handling message: %v", err)
		_, _ = context.SendMessage(channels.UnifiedOutgoingMessage{
			Type:        channels.UnifiedOutgoingMessageTypeText,
			Text:        pluginManagerStringPtr(fmt.Sprintf("❌ Error processing message: %s", err.Error())),
			ParseMode:   actionExecutorHTMLParseMode(),
			ReplyMarkup: getErrorRecoveryMarkup(message.Platform, err.Error()),
		})
	}

	return nil
}

func (executor *ActionExecutor) handleIncomingMessageInner(
	context *actionExecutorContext,
	message channels.UnifiedIncomingMessage,
) error {
	isAuthorized, err := executor.isUserAuthorized(message.User.ID, message.Platform)
	if err != nil {
		return err
	}

	if message.Content.Type == channels.MessageContentTypeCommand && message.Content.Text == "/start" {
		return actionExecutorSendActionResult(context, actions.HandlePairingShow(context, nil))
	}

	if !isAuthorized {
		return actionExecutorSendActionResult(context, actions.HandlePairingShow(context, nil))
	}

	database, err := pluginManagerSafeGetDatabase()
	if err != nil {
		return err
	}

	userResult, err := pluginManagerCallMethod(
		database,
		"GetChannelUserByPlatform",
		message.User.ID,
		message.Platform,
	)
	if err != nil {
		return err
	}

	channelUser, ok := actionExecutorDecodeResultData[channels.ChannelUser](userResult)
	if !ok || channelUser.ID == "" {
		log.Printf("[ActionExecutor] Authorized user not found in database: %s", message.User.ID)
		_, sendErr := context.SendMessage(channels.UnifiedOutgoingMessage{
			Type:      channels.UnifiedOutgoingMessageTypeText,
			Text:      pluginManagerStringPtr("❌ User data error. Please re-pair your account."),
			ParseMode: actionExecutorHTMLParseMode(),
		})
		return sendErr
	}

	context.ChannelUser = &channelUser

	session, err := executor.ensureSession(context)
	if err != nil {
		return err
	}

	if session != nil {
		context.SessionID = session.ID
		if session.ConversationID != nil {
			context.ConversationID = *session.ConversationID
		}
	}

	switch {
	case message.Action != nil:
		return executor.executeAction(context, message.Action.Name, message.Action.Params)
	case message.Content.Type == channels.MessageContentTypeAction:
		return executor.executeAction(context, message.Content.Text, map[string]string{})
	case message.Content.Type == channels.MessageContentTypeText && strings.TrimSpace(message.Content.Text) != "":
		return executor.handleChatMessage(context, message.Content.Text)
	default:
		_, sendErr := context.SendMessage(channels.UnifiedOutgoingMessage{
			Type:        channels.UnifiedOutgoingMessageTypeText,
			Text:        pluginManagerStringPtr("This message type is not supported. Please send a text message."),
			ParseMode:   actionExecutorHTMLParseMode(),
			ReplyMarkup: getMainMenuMarkup(message.Platform),
		})
		return sendErr
	}
}

func (executor *ActionExecutor) ensureSession(
	context *actionExecutorContext,
) (*channels.ChannelSession, error) {
	if context == nil || context.ChannelUser == nil {
		return nil, nil
	}

	sessionValue, err := pluginManagerCallMethod(
		executor.sessionManager,
		"GetSession",
		context.ChannelUser.ID,
		context.ChatID,
	)
	if err != nil {
		return nil, err
	}

	session, ok := actionExecutorDecodeSession(sessionValue)
	if ok && session.ConversationID != nil && *session.ConversationID != "" {
		return session, nil
	}

	source := actionExecutorPlatformSource(context.Platform)

	var savedAgent any
	savedAgent, _ = processutils.ProcessConfig.Get(actionExecutorAgentKey(context.Platform))

	backend := actionExecutorLookupString(savedAgent, "backend", "Backend")
	if backend == "" {
		backend = string(channels.ChannelAgentTypeGemini)
	}

	customAgentID := actionExecutorLookupOptionalString(savedAgent, "customAgentId", "CustomAgentID")
	agentName := actionExecutorLookupOptionalString(savedAgent, "name", "Name")

	model := actions.GetChannelDefaultModel(context.Platform)

	resolution := channels.ResolveChannelConvType(backend)
	convType := resolution.ConvType
	conversationName := channels.GetChannelConversationName(
		string(context.Platform),
		&convType,
		resolution.ConvBackend,
		pluginManagerStringPtr(context.ChatID),
	)
	conversationExtra := channelutils.BuildChannelConversationExtra(channelutils.BuildChannelConversationExtraArgs{
		Platform:      context.Platform,
		Backend:       backend,
		CustomAgentID: customAgentID,
		AgentName:     agentName,
	})

	database, err := pluginManagerSafeGetDatabase()
	if err != nil {
		return nil, err
	}

	findResult, err := pluginManagerCallMethod(
		database,
		"FindChannelConversation",
		source,
		context.ChatID,
		convType,
		resolution.ConvBackend,
	)
	if err != nil {
		return nil, err
	}

	existingConversation, hasExistingConversation := actionExecutorDecodeConversationResult(findResult)
	conversationValue := existingConversation
	if !hasExistingConversation {
		createParams := map[string]any{
			"model":         model,
			"name":          conversationName,
			"source":        source,
			"channelChatId": context.ChatID,
			"extra":         conversationExtra,
		}

		switch backend {
		case string(channels.ChannelAgentTypeGemini):
			createParams["type"] = "gemini"
		case string(channels.ChannelAgentTypeCodex):
			createParams["type"] = "acp"
			createParams["extra"] = actionExecutorMergeStringAnyMap(conversationExtra, map[string]any{
				"backend": string(channels.ChannelAgentTypeCodex),
			})
		case string(channels.ChannelAgentTypeOpenClawGateway):
			createParams["type"] = "openclaw-gateway"
		default:
			createParams["type"] = "acp"
		}

		newConversation, createErr := pluginManagerCallMethod(
			services.ConversationServiceSingleton,
			"CreateConversation",
			createParams,
		)
		if createErr != nil {
			return nil, createErr
		}

		conversationValue = newConversation
	}

	conversationID := actionExecutorLookupString(conversationValue, "id", "ID")
	if conversationID == "" {
		return nil, pluginManagerTodo("conversation id is empty after ensureSession")
	}

	sessionValue, err = pluginManagerCallMethod(
		executor.sessionManager,
		"CreateSessionWithConversation",
		*context.ChannelUser,
		conversationID,
		channels.ChannelAgentType(resolution.ConvType),
		nil,
		context.ChatID,
	)
	if err != nil {
		return nil, err
	}

	session, ok = actionExecutorDecodeSession(sessionValue)
	if !ok {
		return nil, pluginManagerTodo("failed to decode channel session %T", sessionValue)
	}

	if session.ConversationID == nil || *session.ConversationID == "" {
		session.ConversationID = pluginManagerStringPtr(conversationID)
	}

	return session, nil
}

func (executor *ActionExecutor) executeAction(
	context *actionExecutorContext,
	actionName string,
	params map[string]string,
) error {
	action, exists := executor.actionRegistry[actionName]
	if !exists {
		log.Printf("[ActionExecutor] Unknown action: %s", actionName)
		_, err := context.SendMessage(channels.UnifiedOutgoingMessage{
			Type:      channels.UnifiedOutgoingMessageTypeText,
			Text:      pluginManagerStringPtr(fmt.Sprintf("Unknown action: %s", actionName)),
			ParseMode: actionExecutorHTMLParseMode(),
		})
		return err
	}

	if params == nil {
		params = map[string]string{}
	}

	result := action.Handler(context, params)
	return actionExecutorSendActionResult(context, result)
}

func (executor *ActionExecutor) handleChatMessage(
	context *actionExecutorContext,
	text string,
) error {
	if context == nil {
		return nil
	}

	if context.ChannelUser != nil {
		if _, err := pluginManagerCallMethod(
			executor.sessionManager,
			"UpdateSessionActivity",
			context.ChannelUser.ID,
			context.ChatID,
		); err != nil {
			return err
		}
	}

	thinkingMsgID, err := context.SendMessage(channels.UnifiedOutgoingMessage{
		Type:      channels.UnifiedOutgoingMessageTypeText,
		Text:      pluginManagerStringPtr("⏳ Thinking..."),
		ParseMode: actionExecutorHTMLParseMode(),
	})
	if err != nil {
		return err
	}

	sessionID := context.SessionID
	conversationID := context.ConversationID

	if sessionID == "" || conversationID == "" {
		errorResponse := actions.BuildChatErrorResponse("Session not initialized")
		_ = context.EditMessage(thinkingMsgID, errorResponse)
		return nil
	}

	messageService := agent.GetChannelMessageService()
	state := &actionExecutorStreamState{
		sentMessageIDs: []string{thinkingMsgID},
	}

	doEditMessage := func(message channels.UnifiedOutgoingMessage) {
		state.mu.Lock()
		state.lastUpdateTime = time.Now().UnixMilli()
		targetMessageID := thinkingMsgID
		if len(state.sentMessageIDs) > 0 {
			targetMessageID = state.sentMessageIDs[len(state.sentMessageIDs)-1]
		}
		state.mu.Unlock()

		if targetMessageID == "" {
			return
		}

		_ = context.EditMessage(targetMessageID, message)
	}

	var flushPending func()
	flushPending = func() {
		state.mu.Lock()
		pending := state.pendingMessage
		state.pendingMessage = nil
		state.pendingTimer = nil
		state.mu.Unlock()

		if pending != nil {
			doEditMessage(*pending)
		}
	}

	scheduleUpdate := func(message channels.UnifiedOutgoingMessage) {
		now := time.Now().UnixMilli()

		state.mu.Lock()
		state.pendingMessage = &message
		elapsed := now - state.lastUpdateTime
		if elapsed >= actionExecutorUpdateThrottleMs {
			timer := state.pendingTimer
			state.pendingTimer = nil
			state.mu.Unlock()

			if timer != nil {
				timer.Stop()
			}

			doEditMessage(message)
			return
		}

		delay := actionExecutorUpdateThrottleMs - elapsed
		if state.pendingTimer != nil {
			state.pendingTimer.Stop()
		}
		state.pendingTimer = time.AfterFunc(time.Duration(delay)*time.Millisecond, flushPending)
		state.mu.Unlock()
	}

	_, sendErr := messageService.SendMessage(
		sessionID,
		conversationID,
		text,
		func(message commonchat.TMessage, isInsert bool) {
			outgoing := convertTMessageToOutgoing(message, context.Platform, false)
			streamOutgoing := outgoing
			streamOutgoing.ReplyMarkup = nil

			state.mu.Lock()
			lastMessage := streamOutgoing
			state.lastMessage = &lastMessage
			isFirstInsert := isInsert && len(state.sentMessageIDs) == 1
			state.mu.Unlock()

			if isFirstInsert {
				scheduleUpdate(streamOutgoing)
				return
			}

			if isInsert {
				messageID, err := context.SendMessage(streamOutgoing)
				if err != nil {
					return
				}

				state.mu.Lock()
				state.sentMessageIDs = append(state.sentMessageIDs, messageID)
				state.mu.Unlock()
				return
			}

			scheduleUpdate(streamOutgoing)
		},
	)
	if sendErr != nil {
		log.Printf("[ActionExecutor] Chat processing failed: %v", sendErr)
		errorResponse := actions.BuildChatErrorResponse(sendErr.Error())
		_ = context.EditMessage(thinkingMsgID, errorResponse)
		return nil
	}

	state.mu.Lock()
	if state.pendingTimer != nil {
		state.pendingTimer.Stop()
		state.pendingTimer = nil
	}
	state.mu.Unlock()
	flushPending()

	state.mu.Lock()
	lastMessageID := thinkingMsgID
	if len(state.sentMessageIDs) > 0 {
		lastMessageID = state.sentMessageIDs[len(state.sentMessageIDs)-1]
	}
	lastMessage := state.lastMessage
	state.mu.Unlock()

	if lastMessageID == "" {
		return nil
	}

	var finalized any
	if context.Platform == channels.PluginTypeWeixin &&
		context.ConversationID != "" &&
		lastMessage != nil &&
		lastMessage.Text != nil {
		workspace, workspaceErr := actionExecutorResolveConversationWorkspace(context.ConversationID)
		if workspaceErr != nil {
			log.Printf("[ActionExecutor] Failed to resolve conversation workspace: %v", workspaceErr)
		}

		finalized, _ = channelutils.ResolveChannelSendProtocol(*lastMessage.Text, workspace)
	}

	finalText := ""
	if lastMessage != nil && lastMessage.Text != nil {
		finalText = *lastMessage.Text
	}
	if visibleText := actionExecutorLookupOptionalStringValue(finalized, "visibleText", "VisibleText"); visibleText != nil {
		finalText = *visibleText
	}

	responseMarkup := getResponseActionsMarkup(context.Platform, finalText)

	if lastMessage != nil {
		finalMessage := *lastMessage
		if lastText := actionExecutorLookupOptionalStringValue(finalized, "visibleText", "VisibleText"); lastText != nil {
			finalMessage.Text = pluginManagerCloneStringPtr(lastText)
		}
		if mediaActions := actionExecutorLookupMediaActions(finalized); mediaActions != nil {
			finalMessage.MediaActions = mediaActions
		}
		finalMessage.ReplyMarkup = responseMarkup
		_ = context.EditMessage(lastMessageID, finalMessage)
		return nil
	}

	_ = context.EditMessage(lastMessageID, channels.UnifiedOutgoingMessage{
		Type:        channels.UnifiedOutgoingMessageTypeText,
		Text:        pluginManagerStringPtr("✅ Done"),
		ParseMode:   actionExecutorHTMLParseMode(),
		ReplyMarkup: responseMarkup,
	})
	return nil
}

func (executor *ActionExecutor) isUserAuthorized(
	userID string,
	platform channels.PluginType,
) (bool, error) {
	result, err := pluginManagerCallMethod(executor.pairingService, "IsUserAuthorized", userID, platform)
	if err != nil {
		return false, err
	}

	if authorized, ok := result.(bool); ok {
		return authorized, nil
	}

	authorized, ok := pluginManagerDecodeJSONValue[bool](result)
	return authorized && ok, nil
}

func (executor *ActionExecutor) getPluginForMessage(message channels.UnifiedIncomingMessage) any {
	if executor == nil || executor.pluginManager == nil {
		return nil
	}

	plugins := executor.pluginManager.GetAllPlugins()
	for _, plugin := range plugins {
		if actionExecutorPluginMatchesPlatform(plugin, message.Platform) {
			return plugin
		}
	}

	return nil
}

func (executor *ActionExecutor) registerActions() {
	for _, action := range actions.SystemActions {
		executor.registerAction(action.Name, action.Category, action.Description, action.HandlerName)
	}

	for _, action := range actions.ChatActions {
		executor.registerAction(action.Name, action.Category, action.Description, action.HandlerName)
	}

	for _, action := range actions.PlatformActions {
		executor.registerAction(action.Name, action.Category, action.Description, action.HandlerName)
	}
}

func (executor *ActionExecutor) registerAction(
	name string,
	category channels.ActionCategory,
	description string,
	handlerName string,
) {
	handler, ok := actionExecutorResolveActionHandler(handlerName)
	if !ok {
		log.Printf("[ActionExecutor] Unknown handler: %s", handlerName)
		return
	}

	executor.actionRegistry[name] = actionExecutorRegisteredAction{
		Name:        name,
		Category:    category,
		Description: description,
		Handler:     handler,
	}
}

// ==================== Platform-specific Helpers ====================

func getMainMenuMarkup(platform channels.PluginType) any {
	if platform == channels.PluginTypeLark {
		return lark.CreateMainMenuCard()
	}
	if platform == channels.PluginTypeDingTalk {
		return dingtalk.CreateMainMenuCard()
	}
	return telegram.CreateMainMenuKeyboard()
}

func getResponseActionsMarkup(platform channels.PluginType, text string) any {
	if platform == channels.PluginTypeDingTalk {
		return dingtalk.CreateResponseActionsCard(text)
	}

	return nil
}

func getToolConfirmationMarkup(
	platform channels.PluginType,
	callID string,
	options []commonchat.IConfirmationOption[string],
	title string,
	description string,
) any {
	if platform == channels.PluginTypeLark {
		return lark.CreateToolConfirmationCard(
			callID,
			title,
			description,
			actionExecutorLarkToolOptions(options),
		)
	}
	if platform == channels.PluginTypeDingTalk {
		return dingtalk.CreateToolConfirmationCard(
			callID,
			title,
			description,
			actionExecutorDingTalkToolOptions(options),
		)
	}
	return telegram.CreateToolConfirmationKeyboard(callID, actionExecutorTelegramToolOptions(options))
}

func getErrorRecoveryMarkup(platform channels.PluginType, errorMessage string) any {
	if platform == channels.PluginTypeLark {
		return lark.CreateErrorRecoveryCard(actionExecutorNilIfEmpty(errorMessage))
	}
	if platform == channels.PluginTypeDingTalk {
		return dingtalk.CreateErrorRecoveryCard(actionExecutorNilIfEmpty(errorMessage))
	}
	return telegram.CreateMainMenuKeyboard()
}

func formatTextForPlatform(text string, platform channels.PluginType) string {
	switch platform {
	case channels.PluginTypeLark:
		return lark.ConvertHtmlToLarkMarkdown(text)
	case channels.PluginTypeDingTalk:
		return dingtalk.ConvertHtmlToDingTalkMarkdown(text)
	case channels.PluginTypeTelegram:
		return telegram.MarkdownToTelegramHTML(text)
	case channels.PluginTypeWeixin:
		return weixin.StripHtml(text)
	default:
		return telegram.EscapeHTML(text)
	}
}

func getConfirmationOptions(kind string) []commonchat.IConfirmationOption[string] {
	switch kind {
	case "edit":
		return []commonchat.IConfirmationOption[string]{
			{Label: "✅ Allow Once", Value: "proceed_once"},
			{Label: "✅ Always Allow", Value: "proceed_always"},
			{Label: "❌ Cancel", Value: "cancel"},
		}
	case "exec":
		return []commonchat.IConfirmationOption[string]{
			{Label: "✅ Allow Execution", Value: "proceed_once"},
			{Label: "✅ Always Allow", Value: "proceed_always"},
			{Label: "❌ Cancel", Value: "cancel"},
		}
	case "mcp":
		return []commonchat.IConfirmationOption[string]{
			{Label: "✅ Allow Once", Value: "proceed_once"},
			{Label: "✅ Always Allow Tool", Value: "proceed_always_tool"},
			{Label: "✅ Always Allow Server", Value: "proceed_always_server"},
			{Label: "❌ Cancel", Value: "cancel"},
		}
	default:
		return []commonchat.IConfirmationOption[string]{
			{Label: "✅ Confirm", Value: "proceed_once"},
			{Label: "❌ Cancel", Value: "cancel"},
		}
	}
}

func getConfirmationPrompt(details any) string {
	if pluginManagerIsNil(details) {
		return "Please confirm the operation"
	}

	switch actionExecutorLookupString(details, "type", "Type") {
	case "edit":
		return fmt.Sprintf(
			"📝 <b>Edit File Confirmation</b>\nFile: <code>%s</code>\n\nAllow editing this file?",
			telegram.EscapeHTML(actionExecutorFirstNonEmpty(actionExecutorLookupString(details, "fileName", "FileName"), "Unknown file")),
		)
	case "exec":
		return fmt.Sprintf(
			"⚡ <b>Execute Command Confirmation</b>\nCommand: <code>%s</code>\n\nAllow executing this command?",
			telegram.EscapeHTML(actionExecutorFirstNonEmpty(actionExecutorLookupString(details, "command", "Command"), "Unknown command")),
		)
	case "mcp":
		return fmt.Sprintf(
			"🔧 <b>MCP Tool Confirmation</b>\nTool: <code>%s</code>\nServer: <code>%s</code>\n\nAllow calling this tool?",
			telegram.EscapeHTML(
				actionExecutorFirstNonEmpty(
					actionExecutorLookupString(details, "toolDisplayName", "ToolDisplayName"),
					actionExecutorLookupString(details, "toolName", "ToolName"),
					"Unknown tool",
				),
			),
			telegram.EscapeHTML(actionExecutorFirstNonEmpty(actionExecutorLookupString(details, "serverName", "ServerName"), "Unknown server")),
		)
	case "info":
		return fmt.Sprintf(
			"ℹ️ <b>Information Confirmation</b>\n%s\n\nContinue?",
			telegram.EscapeHTML(actionExecutorLookupString(details, "prompt", "Prompt")),
		)
	default:
		return "Please confirm the operation"
	}
}

func actionExecutorLarkToolOptions(
	options []commonchat.IConfirmationOption[string],
) []lark.ToolOption {
	result := make([]lark.ToolOption, 0, len(options))
	for _, option := range options {
		result = append(result, lark.ToolOption{
			Label: option.Label,
			Value: option.Value,
		})
	}

	return result
}

func actionExecutorDingTalkToolOptions(
	options []commonchat.IConfirmationOption[string],
) []dingtalk.ToolOption {
	result := make([]dingtalk.ToolOption, 0, len(options))
	for _, option := range options {
		result = append(result, dingtalk.ToolOption{
			Label: option.Label,
			Value: option.Value,
		})
	}

	return result
}

func actionExecutorTelegramToolOptions(
	options []commonchat.IConfirmationOption[string],
) []telegram.ToolConfirmationOption {
	result := make([]telegram.ToolConfirmationOption, 0, len(options))
	for _, option := range options {
		result = append(result, telegram.ToolConfirmationOption{
			Label: option.Label,
			Value: option.Value,
		})
	}

	return result
}

func convertTMessageToOutgoing(
	message commonchat.TMessage,
	platform channels.PluginType,
	isComplete bool,
) channels.UnifiedOutgoingMessage {
	if message == nil || message.GetBase() == nil {
		return channels.UnifiedOutgoingMessage{
			Type:      channels.UnifiedOutgoingMessageTypeText,
			Text:      pluginManagerStringPtr("⏳ Processing..."),
			ParseMode: actionExecutorHTMLParseMode(),
		}
	}

	switch message.GetBase().Type {
	case commonchat.TMessageTypeText:
		content, _ := actionExecutorMessageContent[commonchat.IMessageTextContent](message)
		rawText := formatTextForPlatform(content.Content, platform)
		text := rawText
		if strings.TrimSpace(text) == "" {
			text = "..."
		}

		return channels.UnifiedOutgoingMessage{
			Type:        channels.UnifiedOutgoingMessageTypeText,
			Text:        pluginManagerStringPtr(text),
			ParseMode:   actionExecutorHTMLParseMode(),
			ReplyMarkup: actionExecutorReplyMarkupIfComplete(isComplete, getResponseActionsMarkup(platform, text)),
		}

	case commonchat.TMessageTypeTips:
		content, _ := actionExecutorMessageContent[commonchat.IMessageTipsContent](message)
		icon := "⚠️"
		if content.Type == commonchat.TipsTypeError {
			icon = "❌"
		} else if content.Type == commonchat.TipsTypeSuccess {
			icon = "✅"
		}

		return channels.UnifiedOutgoingMessage{
			Type:      channels.UnifiedOutgoingMessageTypeText,
			Text:      pluginManagerStringPtr(fmt.Sprintf("%s %s", icon, formatTextForPlatform(content.Content, platform))),
			ParseMode: actionExecutorHTMLParseMode(),
		}

	case commonchat.TMessageTypeToolGroup:
		content, _ := actionExecutorMessageContent[[]commonchat.IMessageToolGroupItem](message)
		toolLines := make([]string, 0, len(content))
		var confirmingTool *commonchat.IMessageToolGroupItem

		for index := range content {
			tool := content[index]
			toolLines = append(toolLines, fmt.Sprintf(
				"%s %s",
				actionExecutorToolGroupStatusIcon(tool.Status),
				formatTextForPlatform(actionExecutorFirstNonEmpty(tool.Description, tool.Name), platform),
			))

			if confirmingTool == nil &&
				tool.Status == commonchat.ToolGroupStatusConfirming &&
				!pluginManagerIsNil(tool.ConfirmationDetails) {
				confirmingTool = &content[index]
			}
		}

		if confirmingTool != nil && !pluginManagerIsNil(confirmingTool.ConfirmationDetails) {
			if platform == channels.PluginTypeWeixin {
				text := strings.Join(toolLines, "\n")
				if strings.TrimSpace(text) == "" {
					text = "⏳ 正在执行工具..."
				}

				return channels.UnifiedOutgoingMessage{
					Type:      channels.UnifiedOutgoingMessageTypeText,
					Text:      pluginManagerStringPtr(text),
					ParseMode: actionExecutorHTMLParseMode(),
				}
			}

			confirmText := strings.Join(toolLines, "\n")
			confirmText = confirmText + "\n\n" + getConfirmationPrompt(confirmingTool.ConfirmationDetails)

			return channels.UnifiedOutgoingMessage{
				Type:      channels.UnifiedOutgoingMessageTypeText,
				Text:      pluginManagerStringPtr(confirmText),
				ParseMode: actionExecutorHTMLParseMode(),
				ReplyMarkup: getToolConfirmationMarkup(
					platform,
					confirmingTool.CallID,
					getConfirmationOptions(actionExecutorLookupString(confirmingTool.ConfirmationDetails, "type", "Type")),
					"Tool Confirmation",
					confirmText,
				),
			}
		}

		text := strings.Join(toolLines, "\n")
		if strings.TrimSpace(text) == "" {
			text = "🔧 Executing tools..."
		}

		return channels.UnifiedOutgoingMessage{
			Type:      channels.UnifiedOutgoingMessageTypeText,
			Text:      pluginManagerStringPtr(text),
			ParseMode: actionExecutorHTMLParseMode(),
		}

	case commonchat.TMessageTypeToolCall:
		content, _ := actionExecutorMessageContent[commonchat.IMessageToolCallContent](message)
		statusIcon := "⏳"
		if content.Status != nil {
			switch *content.Status {
			case commonchat.ToolCallResultStatusSuccess:
				statusIcon = "✅"
			case commonchat.ToolCallResultStatusError:
				statusIcon = "❌"
			}
		}

		return channels.UnifiedOutgoingMessage{
			Type:      channels.UnifiedOutgoingMessageTypeText,
			Text:      pluginManagerStringPtr(fmt.Sprintf("%s %s", statusIcon, formatTextForPlatform(content.Name, platform))),
			ParseMode: actionExecutorHTMLParseMode(),
		}

	case commonchat.TMessageTypeAcpPermission, commonchat.TMessageTypeCodexPermission:
		return channels.UnifiedOutgoingMessage{
			Type:      channels.UnifiedOutgoingMessageTypeText,
			Text:      pluginManagerStringPtr("⏳ " + formatTextForPlatform("Applying automatic approval for permission request...", platform)),
			ParseMode: actionExecutorHTMLParseMode(),
		}

	default:
		return channels.UnifiedOutgoingMessage{
			Type:      channels.UnifiedOutgoingMessageTypeText,
			Text:      pluginManagerStringPtr("⏳ Processing..."),
			ParseMode: actionExecutorHTMLParseMode(),
		}
	}
}

func actionExecutorResolveActionHandler(name string) (actionExecutorHandlerFunc, bool) {
	switch name {
	case "HandleSessionNew":
		return actions.HandleSessionNew, true
	case "HandleSessionStatus":
		return actions.HandleSessionStatus, true
	case "HandleHelpShow":
		return actions.HandleHelpShow, true
	case "HandleHelpFeatures":
		return actions.HandleHelpFeatures, true
	case "HandleHelpPairing":
		return actions.HandleHelpPairing, true
	case "HandleHelpTips":
		return actions.HandleHelpTips, true
	case "HandleSettingsShow":
		return actions.HandleSettingsShow, true
	case "HandleAgentShow":
		return actions.HandleAgentShow, true
	case "HandleAgentSelect":
		return actions.HandleAgentSelect, true
	case "HandleChatSend":
		return actions.HandleChatSend, true
	case "HandleChatRegenerate":
		return actions.HandleChatRegenerate, true
	case "HandleChatContinue":
		return actions.HandleChatContinue, true
	case "HandleCopy":
		return actions.HandleCopy, true
	case "HandleToolConfirm":
		return actions.HandleToolConfirm, true
	case "HandlePairingShow":
		return actions.HandlePairingShow, true
	case "HandlePairingRefresh":
		return actions.HandlePairingRefresh, true
	case "HandlePairingCheck":
		return actions.HandlePairingCheck, true
	case "HandlePairingHelp":
		return actions.HandlePairingHelp, true
	default:
		return nil, false
	}
}

func actionExecutorSendActionResult(context *actionExecutorContext, result any) error {
	messageValue, found := pluginManagerLookupValueDetailed(result, "message", "Message")
	if !found || pluginManagerIsNil(messageValue) {
		return nil
	}

	message, ok := pluginManagerDecodeJSONValue[channels.UnifiedOutgoingMessage](messageValue)
	if !ok {
		return pluginManagerTodo("failed to decode action result message %T", messageValue)
	}

	_, err := context.SendMessage(message)
	return err
}

func actionExecutorDecodeResultData[T any](result any) (T, bool) {
	decoded, ok, err := pluginManagerDecodeSuccessfulData[T](result)
	if err == nil && ok {
		return decoded, true
	}

	value, found := pluginManagerLookupValueDetailed(result, "data", "Data")
	if found && !pluginManagerIsNil(value) {
		decoded, ok = pluginManagerDecodeJSONValue[T](value)
		return decoded, ok
	}

	decoded, ok = pluginManagerDecodeJSONValue[T](result)
	return decoded, ok
}

func actionExecutorDecodeConversationResult(result any) (any, bool) {
	if result == nil {
		return nil, false
	}

	if successValue, found := pluginManagerLookupValueDetailed(result, "success", "Success"); found {
		if success, ok := successValue.(bool); ok && !success {
			return nil, false
		}
	}

	value, found := pluginManagerLookupValueDetailed(result, "data", "Data")
	if found && !pluginManagerIsNil(value) {
		return value, true
	}

	if actionExecutorLookupString(result, "id", "ID") != "" {
		return result, true
	}

	return nil, false
}

func actionExecutorDecodeSession(value any) (*channels.ChannelSession, bool) {
	if pluginManagerIsNil(value) {
		return nil, false
	}

	if session, ok := value.(channels.ChannelSession); ok {
		return &session, true
	}
	if session, ok := value.(*channels.ChannelSession); ok && session != nil {
		return session, true
	}

	session, ok := pluginManagerDecodeJSONValue[channels.ChannelSession](value)
	if !ok || session.ID == "" {
		return nil, false
	}

	return &session, true
}

func actionExecutorMessageContent[T any](message commonchat.TMessage) (T, bool) {
	var zero T
	if message == nil {
		return zero, false
	}

	return pluginManagerDecodeJSONValue[T](message.GetContentAny())
}

func actionExecutorMergeStringAnyMap(base any, extra map[string]any) map[string]any {
	merged := map[string]any{}

	if !pluginManagerIsNil(base) {
		rawBase, ok := pluginManagerDecodeJSONValue[map[string]any](base)
		if ok {
			for key, value := range rawBase {
				merged[key] = value
			}
		}
	}

	for key, value := range extra {
		merged[key] = value
	}

	return merged
}

func actionExecutorPluginMatchesPlatform(plugin any, platform channels.PluginType) bool {
	if pluginManagerIsNil(plugin) {
		return false
	}

	if result, err := pluginManagerCallMethod(plugin, "GetType"); err == nil && pluginManagerValueToString(result) == string(platform) {
		return true
	}
	if result, err := pluginManagerCallMethod(plugin, "Type"); err == nil && pluginManagerValueToString(result) == string(platform) {
		return true
	}

	if value, found := pluginManagerLookupValueDetailed(plugin, "type", "Type"); found {
		return pluginManagerValueToString(value) == string(platform)
	}

	current := reflect.ValueOf(plugin)
	for current.IsValid() && (current.Kind() == reflect.Pointer || current.Kind() == reflect.Interface) {
		if current.IsNil() {
			return false
		}
		current = current.Elem()
	}

	if current.IsValid() && current.Kind() == reflect.Struct {
		for index := 0; index < current.NumField(); index++ {
			fieldType := current.Type().Field(index)
			if fieldType.Name == "Type" || pluginManagerJSONFieldName(fieldType.Tag.Get("json")) == "type" {
				fieldValue := current.Field(index)
				if fieldValue.IsValid() && fieldValue.CanInterface() {
					return pluginManagerValueToString(fieldValue.Interface()) == string(platform)
				}
			}
		}
	}

	return false
}

func actionExecutorLookupString(value any, keys ...string) string {
	resolved, found := pluginManagerLookupValueDetailed(value, keys...)
	if !found {
		return ""
	}

	return pluginManagerValueToString(resolved)
}

func actionExecutorLookupOptionalString(value any, keys ...string) *string {
	text := actionExecutorLookupString(value, keys...)
	if text == "" {
		return nil
	}

	return pluginManagerStringPtr(text)
}

func actionExecutorLookupOptionalStringValue(value any, keys ...string) *string {
	resolved, found := pluginManagerLookupValueDetailed(value, keys...)
	if !found {
		return nil
	}

	text, ok := pluginManagerValueAsOptionalString(resolved)
	if !ok {
		return nil
	}

	return text
}

func actionExecutorLookupMediaActions(value any) []channels.ChannelMediaAction {
	resolved, found := pluginManagerLookupValueDetailed(value, "mediaActions", "MediaActions")
	if !found || pluginManagerIsNil(resolved) {
		return nil
	}

	mediaActions, ok := pluginManagerDecodeJSONValue[[]channels.ChannelMediaAction](resolved)
	if !ok {
		return nil
	}

	return mediaActions
}

func actionExecutorResolveConversationWorkspace(conversationID string) (string, error) {
	if strings.TrimSpace(conversationID) == "" {
		return "", nil
	}

	if services.ConversationServiceSingletonInitError != nil {
		return "", services.ConversationServiceSingletonInitError
	}
	if services.ConversationServiceSingleton == nil {
		return "", pluginManagerTodo("ConversationServiceSingleton is nil")
	}

	conversation, err := services.ConversationServiceSingleton.GetConversation(conversationID)
	if err != nil {
		return "", err
	}

	extra, found := pluginManagerLookupValueDetailed(conversation, "extra", "Extra")
	if !found {
		return "", nil
	}

	workspace := actionExecutorLookupOptionalStringValue(extra, "workspace", "Workspace")
	if workspace == nil {
		return "", nil
	}

	return *workspace, nil
}

func actionExecutorPlatformSource(platform channels.PluginType) string {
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

func actionExecutorAgentKey(platform channels.PluginType) string {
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

func actionExecutorToolGroupStatusIcon(status commonchat.ToolGroupStatus) string {
	switch status {
	case commonchat.ToolGroupStatusSuccess:
		return "✅"
	case commonchat.ToolGroupStatusError:
		return "❌"
	case commonchat.ToolGroupStatusExecuting:
		return "⏳"
	case commonchat.ToolGroupStatusConfirming:
		return "❓"
	default:
		return "📋"
	}
}

func actionExecutorReplyMarkupIfComplete(isComplete bool, replyMarkup any) any {
	if isComplete {
		return replyMarkup
	}

	return nil
}

func actionExecutorHTMLParseMode() *channels.OutgoingParseMode {
	parseMode := channels.OutgoingParseModeHTML
	return &parseMode
}

func actionExecutorNilIfEmpty(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}

	return pluginManagerStringPtr(value)
}

func actionExecutorFirstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}

	return ""
}
