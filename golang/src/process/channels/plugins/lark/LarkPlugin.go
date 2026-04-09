/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package lark

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	channels "ditto-golang/src/process/channels"
	pluginbase "ditto-golang/src/process/channels/plugins"
)

const (
	larkEventCacheTTLMillis   int64 = 5 * 60 * 1000
	larkEventCleanupInterval        = time.Minute
	larkTokenRefreshThreshold       = 5 * time.Minute
	larkTokenTTL                    = 2 * time.Hour
	larkDefaultBotDisplayName       = "Aion Assistant"
	larkTestConnectionBotName       = "Lark Bot"
)

// LarkClient represents the external Lark SDK client boundary used by this file.
//
// TODO(refactor-go): Replace with the actual Feishu/Lark Go SDK client once it
// is wired into the Go runtime.
type LarkClient interface {
	CreateMessage(request LarkCreateMessageRequest) (*LarkCreateMessageResponse, error)
	PatchMessage(request LarkPatchMessageRequest) error
	VerifyTenantAccessToken(request LarkTenantAccessTokenRequest) error
}

// LarkWSClient represents the external Lark WebSocket client boundary.
//
// TODO(refactor-go): Replace with the actual Feishu/Lark Go SDK WebSocket client.
type LarkWSClient interface {
	Start(dispatcher LarkEventDispatcher) error
}

// LarkEventHandler represents one registered Lark event handler.
type LarkEventHandler func(data map[string]any) any

// LarkEventDispatcher represents the external Lark event dispatcher boundary.
//
// TODO(refactor-go): Replace with the actual Feishu/Lark Go SDK event dispatcher.
type LarkEventDispatcher interface {
	Register(handlers map[string]LarkEventHandler)
}

// LarkCreateMessageRequest mirrors the message create payload used by the plugin.
type LarkCreateMessageRequest struct {
	ReceiveIDType string `json:"receive_id_type"`
	ReceiveID     string `json:"receive_id"`
	MsgType       string `json:"msg_type"`
	Content       string `json:"content"`
}

// LarkCreateMessageResponse mirrors the message create result used by the plugin.
type LarkCreateMessageResponse struct {
	MessageID string `json:"message_id"`
}

// LarkPatchMessageRequest mirrors the message patch payload used by the plugin.
type LarkPatchMessageRequest struct {
	MessageID string `json:"message_id"`
	Content   string `json:"content"`
}

// LarkTenantAccessTokenRequest mirrors the credential verification payload.
type LarkTenantAccessTokenRequest struct {
	AppID     string `json:"app_id"`
	AppSecret string `json:"app_secret"`
}

// LarkAPIError mirrors the subset of API error data this file needs.
type LarkAPIError struct {
	Code    int64  `json:"code"`
	Message string `json:"message"`
}

func (err *LarkAPIError) Error() string {
	if err == nil {
		return ""
	}
	if err.Message != "" {
		return err.Message
	}
	return fmt.Sprintf("lark api error %d", err.Code)
}

type larkPluginBotInfo struct {
	AppID string
	Name  *string
}

type larkMenuAction struct {
	Type   channels.ActionCategory
	Action string
}

type larkBotMenuEvent struct {
	Event *larkBotMenuEventPayload `json:"event,omitempty"`
}

type larkBotMenuEventPayload struct {
	Operator  *larkBotMenuOperator `json:"operator,omitempty"`
	EventKey  *string              `json:"event_key,omitempty"`
	Timestamp *string              `json:"timestamp,omitempty"`
	ChatID    *string              `json:"chat_id,omitempty"`
}

type larkBotMenuOperator struct {
	OperatorID *larkBotMenuOperatorID `json:"operator_id,omitempty"`
}

type larkBotMenuOperatorID struct {
	UserID *string `json:"user_id,omitempty"`
	OpenID *string `json:"open_id,omitempty"`
}

var (
	// TODO(refactor-go): Wire the real Lark SDK client factory.
	larkClientFactory = func(_appID string, _appSecret string) (LarkClient, error) {
		return nil, fmt.Errorf("TODO(refactor-go): wire Lark SDK client")
	}

	// TODO(refactor-go): Wire the real Lark SDK WebSocket client factory.
	larkWSClientFactory = func(_appID string, _appSecret string) (LarkWSClient, error) {
		return nil, fmt.Errorf("TODO(refactor-go): wire Lark SDK WebSocket client")
	}

	// TODO(refactor-go): Wire the real Lark SDK event dispatcher factory.
	larkEventDispatcherFactory = func(_encryptKey string, _verificationToken string) (LarkEventDispatcher, error) {
		return nil, fmt.Errorf("TODO(refactor-go): wire Lark SDK event dispatcher")
	}
)

// LarkPlugin implements Lark/Feishu bot integration.
type LarkPlugin struct {
	pluginbase.BasePlugin

	client          LarkClient
	wsClient        LarkWSClient
	eventDispatcher LarkEventDispatcher
	botInfo         *larkPluginBotInfo
	isConnected     bool

	accessToken    string
	tokenExpiresAt int64

	activeUsers        map[string]struct{}
	processedEvents    map[string]int64
	eventCleanupTicker *time.Ticker
	eventCleanupStop   chan struct{}

	mu sync.RWMutex
}

// NewLarkPlugin creates a new Lark plugin instance.
func NewLarkPlugin() *LarkPlugin {
	return &LarkPlugin{
		BasePlugin:      pluginbase.NewBasePlugin(channels.PluginTypeLark),
		activeUsers:     make(map[string]struct{}),
		processedEvents: make(map[string]int64),
	}
}

// Initialize runs the shared initialization lifecycle.
func (p *LarkPlugin) Initialize(config channels.ChannelPluginConfig) error {
	return p.BasePlugin.Initialize(p, config)
}

// Start runs the shared start lifecycle.
func (p *LarkPlugin) Start() error {
	return p.BasePlugin.Start(p)
}

// Stop runs the shared stop lifecycle.
func (p *LarkPlugin) Stop() error {
	return p.BasePlugin.Stop(p)
}

// SetMessageHandler is a compatibility alias for OnMessage.
func (p *LarkPlugin) SetMessageHandler(handler pluginbase.PluginMessageHandler) {
	p.OnMessage(handler)
}

// SetConfirmHandler is a compatibility alias for OnConfirm.
func (p *LarkPlugin) SetConfirmHandler(handler pluginbase.PluginConfirmHandler) {
	p.OnConfirm(handler)
}

// OnInitialize initializes the Lark client instance.
func (p *LarkPlugin) OnInitialize(config channels.ChannelPluginConfig) error {
	appID := larkPluginCredentialString(config.Credentials, "appId")
	appSecret := larkPluginCredentialString(config.Credentials, "appSecret")
	if appID == "" || appSecret == "" {
		return fmt.Errorf("Lark App ID and App Secret are required")
	}

	client, err := larkClientFactory(appID, appSecret)
	if err != nil {
		return err
	}
	if client == nil {
		return fmt.Errorf("Lark client factory returned nil client")
	}

	p.mu.Lock()
	p.client = client
	p.botInfo = &larkPluginBotInfo{AppID: appID}
	p.mu.Unlock()

	return nil
}

// OnStart starts the WebSocket connection for receiving events.
func (p *LarkPlugin) OnStart() error {
	client := p.larkClient()
	if client == nil {
		return fmt.Errorf("Client not initialized")
	}

	config := p.Config()
	appID := larkPluginCredentialString(configCredentials(config), "appId")
	appSecret := larkPluginCredentialString(configCredentials(config), "appSecret")
	if appID == "" || appSecret == "" {
		return fmt.Errorf("Credentials not available")
	}

	if err := p.refreshAccessToken(); err != nil {
		return err
	}

	encryptKey := larkPluginCredentialString(configCredentials(config), "encryptKey")
	verificationToken := larkPluginCredentialString(configCredentials(config), "verificationToken")

	dispatcher, err := larkEventDispatcherFactory(encryptKey, verificationToken)
	if err != nil {
		return err
	}
	if dispatcher == nil {
		return fmt.Errorf("Lark event dispatcher factory returned nil dispatcher")
	}

	wsClient, err := larkWSClientFactory(appID, appSecret)
	if err != nil {
		return err
	}
	if wsClient == nil {
		return fmt.Errorf("Lark WebSocket client factory returned nil client")
	}

	p.mu.Lock()
	p.eventDispatcher = dispatcher
	p.wsClient = wsClient
	p.mu.Unlock()

	p.setupEventHandlers()

	if err := wsClient.Start(dispatcher); err != nil {
		log.Printf("[LarkPlugin] WebSocket start() error: %v", err)
	}

	p.mu.Lock()
	p.isConnected = true
	p.mu.Unlock()

	p.startEventCleanup()
	log.Printf("[LarkPlugin] Started for app %s", appID)
	return nil
}

// OnStop stops the connection and cleans up resources.
func (p *LarkPlugin) OnStop() error {
	p.stopEventCleanup()

	p.mu.Lock()
	p.wsClient = nil
	p.eventDispatcher = nil
	p.client = nil
	p.botInfo = nil
	p.accessToken = ""
	p.tokenExpiresAt = 0
	p.activeUsers = make(map[string]struct{})
	p.processedEvents = make(map[string]int64)
	p.isConnected = false
	p.mu.Unlock()

	log.Printf("[LarkPlugin] Stopped and cleaned up")
	return nil
}

// GetActiveUserCount returns the current active user count.
func (p *LarkPlugin) GetActiveUserCount() int {
	p.mu.RLock()
	count := len(p.activeUsers)
	p.mu.RUnlock()
	return count
}

// GetBotInfo returns bot information.
func (p *LarkPlugin) GetBotInfo() *channels.BotInfo {
	p.mu.RLock()
	info := p.botInfo
	p.mu.RUnlock()
	if info == nil {
		return nil
	}

	displayName := larkDefaultBotDisplayName
	if info.Name != nil && *info.Name != "" {
		displayName = *info.Name
	}

	return &channels.BotInfo{
		ID:          info.AppID,
		DisplayName: displayName,
	}
}

// IsConnected returns the current connection status.
func (p *LarkPlugin) IsConnected() bool {
	p.mu.RLock()
	connected := p.isConnected
	p.mu.RUnlock()
	return connected
}

func (p *LarkPlugin) getReceiveIDType(receiveID string) string {
	switch {
	case strings.HasPrefix(receiveID, "ou_"):
		return "open_id"
	case strings.HasPrefix(receiveID, "oc_"):
		return "chat_id"
	case strings.HasPrefix(receiveID, "on_"):
		return "union_id"
	default:
		return "user_id"
	}
}

// SendMessage sends a message to a chat.
func (p *LarkPlugin) SendMessage(chatID string, message channels.UnifiedOutgoingMessage) (string, error) {
	client := p.larkClient()
	if client == nil {
		return "", fmt.Errorf("Client not initialized")
	}

	if err := p.ensureAccessToken(); err != nil {
		return "", err
	}

	params := ToLarkSendParams(message)
	receiveIDType := p.getReceiveIDType(chatID)

	msgType := string(params.ContentType)
	contentPayload := params.Content
	if params.ContentType == LarkContentTypeText && params.RawText != nil {
		msgType = string(LarkContentTypeInteractive)
		contentPayload = p.buildTextCard(*params.RawText)
	}

	content, err := larkPluginMarshalJSON(contentPayload)
	if err != nil {
		return "", err
	}

	response, err := client.CreateMessage(LarkCreateMessageRequest{
		ReceiveIDType: receiveIDType,
		ReceiveID:     chatID,
		MsgType:       msgType,
		Content:       content,
	})
	if err != nil {
		log.Printf("[LarkPlugin] Failed to send message: %v", err)
		return "", err
	}
	if response == nil {
		return "", nil
	}

	return response.MessageID, nil
}

// EditMessage edits an existing message.
func (p *LarkPlugin) EditMessage(chatID string, messageID string, message channels.UnifiedOutgoingMessage) error {
	_ = chatID

	client := p.larkClient()
	if client == nil {
		return fmt.Errorf("Client not initialized")
	}

	if err := p.ensureAccessToken(); err != nil {
		return err
	}

	params := ToLarkSendParams(message)

	var cardContent any
	switch {
	case params.ContentType == LarkContentTypeText && params.RawText != nil:
		text := *params.RawText
		if len(text) > LarkMessageLimit {
			text = text[:LarkMessageLimit-3] + "..."
		}
		cardContent = p.buildTextCard(text)
	case params.ContentType == LarkContentTypeInteractive:
		cardContent = params.Content
	default:
		text := ""
		if params.RawText != nil {
			text = *params.RawText
		} else {
			text = larkPluginStringify(params.Content)
		}
		cardContent = p.buildTextCard(text)
	}

	content, err := larkPluginMarshalJSON(cardContent)
	if err != nil {
		return err
	}

	err = client.PatchMessage(LarkPatchMessageRequest{
		MessageID: messageID,
		Content:   content,
	})
	if err == nil {
		return nil
	}

	if larkPluginShouldIgnoreEditError(err) {
		return nil
	}

	log.Printf("[LarkPlugin] Failed to edit message: %v", err)
	return err
}

func (p *LarkPlugin) buildTextCard(text string) LarkCard {
	return CreateTextCard(text, nil, nil)
}

func (p *LarkPlugin) setupEventHandlers() {
	p.mu.RLock()
	dispatcher := p.eventDispatcher
	p.mu.RUnlock()
	if dispatcher == nil {
		return
	}

	dispatcher.Register(map[string]LarkEventHandler{
		"im.message.receive_v1": func(data map[string]any) any {
			p.handleMessageEvent(map[string]any{"event": data})
			return nil
		},
		"card.action.trigger": func(data map[string]any) any {
			go p.handleCardAction(map[string]any{"event": data})
			return map[string]any{}
		},
		"application.bot.menu_v6": func(data map[string]any) any {
			p.handleBotMenuEvent(map[string]any{"event": data})
			return nil
		},
	})
}

func (p *LarkPlugin) handleMessageEvent(event any) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[LarkPlugin] Error processing message event: %v", recovered)
		}
	}()

	messageEvent, ok := coerceLarkMessageEvent(event)
	if !ok || messageEvent.Event == nil || messageEvent.Event.Message == nil || messageEvent.Event.Sender == nil {
		log.Printf("[LarkPlugin] Invalid message event: %#v", event)
		return
	}

	message := messageEvent.Event.Message
	sender := messageEvent.Event.Sender
	eventID := stringOrDefault(message.MessageID, "")
	if eventID != "" && p.isEventProcessed(eventID) {
		return
	}
	if eventID != "" {
		p.markEventProcessed(eventID)
	}

	userID := ""
	if sender.SenderID != nil {
		userID = firstNonEmptyString(sender.SenderID.UserID, sender.SenderID.OpenID)
	}
	if userID == "" {
		return
	}

	p.trackActiveUser(userID)

	unifiedMessage := ToUnifiedIncomingMessage(event, nil)
	if unifiedMessage == nil || p.MessageHandler() == nil {
		return
	}

	if unifiedMessage.Content.Type == channels.MessageContentTypeText && unifiedMessage.Content.Text != "" {
		if buttonAction := p.getMenuButtonAction(unifiedMessage.Content.Text); buttonAction != nil {
			unifiedMessage.Content.Type = channels.MessageContentTypeAction
			unifiedMessage.Content.Text = buttonAction.Action
			unifiedMessage.Action = &channels.MessageAction{
				Type: buttonAction.Type,
				Name: buttonAction.Action,
			}
		}
	}

	p.emitUnifiedMessage(*unifiedMessage, "message")
}

func (p *LarkPlugin) getMenuButtonAction(text string) *larkMenuAction {
	menuActions := map[string]larkMenuAction{
		"session.new":    {Type: channels.ActionCategorySystem, Action: "session.new"},
		"session.status": {Type: channels.ActionCategorySystem, Action: "session.status"},
		"help.show":      {Type: channels.ActionCategorySystem, Action: "help.show"},
		"agent.show":     {Type: channels.ActionCategorySystem, Action: "agent.show"},
		"pairing.check":  {Type: channels.ActionCategoryPlatform, Action: "pairing.check"},
	}

	action, ok := menuActions[text]
	if !ok {
		return nil
	}
	return &action
}

func (p *LarkPlugin) handleBotMenuEvent(event any) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[LarkPlugin] Error processing bot menu event: %v", recovered)
		}
	}()

	menuEvent, ok := p.coerceLarkBotMenuEvent(event)
	if !ok || menuEvent.Event == nil || menuEvent.Event.Operator == nil || menuEvent.Event.Operator.OperatorID == nil {
		log.Printf("[LarkPlugin] Invalid bot menu event: %#v", event)
		return
	}

	eventKey := stringOrDefault(menuEvent.Event.EventKey, "")
	if eventKey == "" {
		log.Printf("[LarkPlugin] Invalid bot menu event: %#v", event)
		return
	}

	timestamp := stringOrDefault(menuEvent.Event.Timestamp, "")
	eventID := fmt.Sprintf("menu_%s_%s", eventKey, timestamp)
	if p.isEventProcessed(eventID) {
		return
	}
	p.markEventProcessed(eventID)

	userID := firstNonEmptyString(menuEvent.Event.Operator.OperatorID.UserID, menuEvent.Event.Operator.OperatorID.OpenID)
	if userID == "" {
		log.Printf("[LarkPlugin] No user ID in bot menu event")
		return
	}

	p.trackActiveUser(userID)

	buttonAction := p.getMenuButtonAction(eventKey)
	if buttonAction == nil {
		log.Printf("[LarkPlugin] Unknown menu event_key: %s", eventKey)
		return
	}

	chatID := stringOrDefault(menuEvent.Event.ChatID, userID)
	timestampMillis := time.Now().UnixMilli()
	if menuEvent.Event.Timestamp != nil {
		if parsed, err := strconv.ParseInt(*menuEvent.Event.Timestamp, 10, 64); err == nil {
			timestampMillis = parsed
		}
	}

	unifiedMessage := channels.UnifiedIncomingMessage{
		ID:       eventID,
		Platform: channels.PluginTypeLark,
		ChatID:   chatID,
		User: channels.UnifiedUser{
			ID:          userID,
			DisplayName: buildLarkDisplayName(userID),
		},
		Content: channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeAction,
			Text: buttonAction.Action,
		},
		Action: &channels.MessageAction{
			Type: buttonAction.Type,
			Name: buttonAction.Action,
		},
		Timestamp: timestampMillis,
		Raw:       event,
	}

	if p.MessageHandler() == nil {
		return
	}

	p.emitUnifiedMessage(unifiedMessage, "bot menu action")
}

func (p *LarkPlugin) handleCardAction(event any) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[LarkPlugin] Error processing card action: %v", recovered)
		}
	}()

	cardEvent, ok := coerceLarkCardActionEvent(event)
	if !ok || cardEvent.Event == nil || cardEvent.Event.Action == nil || cardEvent.Event.Operator == nil {
		log.Printf("[LarkPlugin] Invalid card action event: %#v", event)
		return
	}

	eventToken := stringOrDefault(cardEvent.Event.Token, "")
	if eventToken != "" && p.isEventProcessed(eventToken) {
		return
	}
	if eventToken != "" {
		p.markEventProcessed(eventToken)
	}

	userID := firstNonEmptyString(cardEvent.Event.Operator.UserID, cardEvent.Event.Operator.OpenID)
	if userID == "" {
		return
	}

	p.trackActiveUser(userID)

	actionInfo := ExtractCardAction(cardEvent.Event.Action)
	if actionInfo == nil {
		return
	}

	unifiedMessage := ToUnifiedIncomingMessage(event, actionInfo)
	if unifiedMessage == nil || p.MessageHandler() == nil {
		return
	}

	p.emitUnifiedMessage(*unifiedMessage, "card action")
}

func (p *LarkPlugin) refreshAccessToken() error {
	if p.larkClient() == nil {
		return fmt.Errorf("Client not initialized")
	}

	p.mu.Lock()
	p.tokenExpiresAt = time.Now().Add(larkTokenTTL).UnixMilli()
	p.mu.Unlock()
	return nil
}

func (p *LarkPlugin) ensureAccessToken() error {
	p.mu.RLock()
	expiresAt := p.tokenExpiresAt
	p.mu.RUnlock()

	if expiresAt-time.Now().UnixMilli() < int64(larkTokenRefreshThreshold/time.Millisecond) {
		return p.refreshAccessToken()
	}

	return nil
}

func (p *LarkPlugin) isEventProcessed(eventID string) bool {
	p.mu.RLock()
	_, exists := p.processedEvents[eventID]
	p.mu.RUnlock()
	return exists
}

func (p *LarkPlugin) markEventProcessed(eventID string) {
	p.mu.Lock()
	p.processedEvents[eventID] = time.Now().UnixMilli()
	p.mu.Unlock()
}

func (p *LarkPlugin) startEventCleanup() {
	p.mu.Lock()
	if p.eventCleanupTicker != nil {
		p.mu.Unlock()
		return
	}

	ticker := time.NewTicker(larkEventCleanupInterval)
	stop := make(chan struct{})
	p.eventCleanupTicker = ticker
	p.eventCleanupStop = stop
	p.mu.Unlock()

	go func() {
		for {
			select {
			case <-ticker.C:
				p.cleanupOldEvents()
			case <-stop:
				return
			}
		}
	}()
}

func (p *LarkPlugin) stopEventCleanup() {
	p.mu.Lock()
	ticker := p.eventCleanupTicker
	stop := p.eventCleanupStop
	p.eventCleanupTicker = nil
	p.eventCleanupStop = nil
	p.mu.Unlock()

	if ticker != nil {
		ticker.Stop()
	}
	if stop != nil {
		close(stop)
	}
}

func (p *LarkPlugin) cleanupOldEvents() {
	now := time.Now().UnixMilli()

	p.mu.Lock()
	for eventID, timestamp := range p.processedEvents {
		if now-timestamp > larkEventCacheTTLMillis {
			delete(p.processedEvents, eventID)
		}
	}
	p.mu.Unlock()
}

// TestConnection tests the connection with the given credentials.
func TestConnection(appID string, appSecret string) (map[string]any, error) {
	if strings.TrimSpace(appSecret) == "" {
		return map[string]any{
			"success": false,
			"error":   "App Secret is required for Lark",
		}, nil
	}

	client, err := larkClientFactory(appID, appSecret)
	if err != nil {
		return map[string]any{
			"success": false,
			"error":   err.Error(),
		}, nil
	}
	if client == nil {
		return map[string]any{
			"success": false,
			"error":   "Lark client factory returned nil client",
		}, nil
	}

	if err := client.VerifyTenantAccessToken(LarkTenantAccessTokenRequest{
		AppID:     appID,
		AppSecret: appSecret,
	}); err != nil {
		return map[string]any{
			"success": false,
			"error":   err.Error(),
		}, nil
	}

	return map[string]any{
		"success": true,
		"botInfo": map[string]string{
			"name": larkTestConnectionBotName,
		},
	}, nil
}

func (p *LarkPlugin) emitUnifiedMessage(message channels.UnifiedIncomingMessage, context string) {
	handler := p.MessageHandler()
	if handler == nil {
		return
	}

	go func() {
		if err := handler(message); err != nil {
			log.Printf("[LarkPlugin] Error handling %s: %v", context, err)
		}
	}()
}

func (p *LarkPlugin) trackActiveUser(userID string) {
	p.mu.Lock()
	p.activeUsers[userID] = struct{}{}
	p.mu.Unlock()
}

func (p *LarkPlugin) larkClient() LarkClient {
	p.mu.RLock()
	client := p.client
	p.mu.RUnlock()
	return client
}

func (p *LarkPlugin) coerceLarkBotMenuEvent(event any) (*larkBotMenuEvent, bool) {
	switch value := event.(type) {
	case larkBotMenuEvent:
		return &value, true
	case *larkBotMenuEvent:
		if value != nil {
			return value, true
		}
	case map[string]any:
		var decoded larkBotMenuEvent
		if err := decodeLarkMap(value, &decoded); err == nil {
			return &decoded, true
		}
	}

	return nil, false
}

func larkPluginCredentialString(credentials *channels.PluginCredentials, field string) string {
	if credentials == nil {
		return ""
	}

	switch field {
	case "appId":
		if credentials.AppID != nil {
			return *credentials.AppID
		}
	case "appSecret":
		if credentials.AppSecret != nil {
			return *credentials.AppSecret
		}
	case "encryptKey":
		if credentials.EncryptKey != nil {
			return *credentials.EncryptKey
		}
	case "verificationToken":
		if credentials.VerificationToken != nil {
			return *credentials.VerificationToken
		}
	}

	return ""
}

func configCredentials(config *channels.ChannelPluginConfig) *channels.PluginCredentials {
	if config == nil {
		return nil
	}

	return config.Credentials
}

func larkPluginMarshalJSON(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}

	return string(raw), nil
}

func larkPluginStringify(value any) string {
	raw, err := json.Marshal(value)
	if err == nil {
		return string(raw)
	}

	return fmt.Sprint(value)
}

func larkPluginShouldIgnoreEditError(err error) bool {
	var apiError *LarkAPIError
	if errors.As(err, &apiError) && apiError.Code == 230002 {
		return true
	}

	message := err.Error()
	return strings.Contains(message, "not modified") || strings.Contains(message, "NOT a card")
}
