/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package dingtalk

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"ditto-golang/src/process/channels"
)

// ==================== Constants ====================

// EventCacheTTL is the TTL for event deduplication (5 minutes)
const EventCacheTTL = 5 * 60 * 1000 // 5 minutes in milliseconds

// EventCacheCleanupInterval is the interval for cleaning up old events (1 minute)
const EventCacheCleanupInterval = 60 * 1000 // 1 minute in milliseconds

// DingTalkAPIBase is the base URL for DingTalk API
const DingTalkAPIBase = "https://api.dingtalk.com"

// AICardTemplateID is the template ID for AI Card streaming
const AICardTemplateID = "382e4302-551d-4880-bf29-a30acfab2e71.schema"

// AICardStatus constants for AI Card flow status
const (
	AICardStatusProcessing = "1"
	AICardStatusInputing   = "2"
	AICardStatusFinished   = "3"
	AICardStatusFailed     = "5"
)

// ==================== Types ====================

// TokenCache stores access token and expiration time
type TokenCache struct {
	AccessToken string
	ExpiresAt   int64
}

// AICardSession tracks AI Card session state
type AICardSession struct {
	OutTrackID      string
	OpenSpaceID     string
	IsFinished      bool
	InputingStarted bool
}

// DWClientDownStream represents a DingTalk Stream message (TODO: external SDK)
type DWClientDownStream struct {
	Data    string
	Headers struct {
		MessageID string
	}
}

// EventAck represents event acknowledgment status
type EventAck string

const (
	EventAckSuccess EventAck = "SUCCESS"
	EventAckFail    EventAck = "FAIL"
)

// MenuAction represents a menu button action
type MenuAction struct {
	Type   string
	Action string
}

// ==================== DingTalkPlugin ====================

// DingTalkPlugin implements DingTalk Bot integration with WebSocket Stream support
// Supports AI Card streaming for real-time response updates.
type DingTalkPlugin struct {
	// Plugin type
	Type channels.PluginType

	// WebSocket Stream client (TODO: replace with actual SDK when available)
	client      interface{}
	isConnected bool

	// Credentials
	clientID     string
	clientSecret string

	// Token management
	tokenCache *TokenCache
	tokenMu    sync.RWMutex

	// Active users tracking
	activeUsers map[string]bool

	// Event deduplication
	processedEvents map[string]int64

	// AI Card sessions: messageId -> card session
	xaiCardSessions map[string]*AICardSession

	// Webhook cache per chatId
	webhookCache map[string]string

	// Cleanup ticker
	eventCleanupTicker *time.Ticker
	stopCleanup        chan bool

	// Callback handlers
	messageHandler func(channels.UnifiedIncomingMessage)
	confirmHandler func(userID, platform, callID, value string) error

	// Main mutex for protecting shared state
	mu sync.RWMutex
}

// NewDingTalkPlugin creates a new DingTalk plugin instance
func NewDingTalkPlugin() *DingTalkPlugin {
	return &DingTalkPlugin{
		Type:            channels.PluginTypeDingTalk,
		activeUsers:     make(map[string]bool),
		processedEvents: make(map[string]int64),
		xaiCardSessions: make(map[string]*AICardSession),
		webhookCache:    make(map[string]string),
		stopCleanup:     make(chan bool),
	}
}

// ==================== Lifecycle Methods ====================

// OnInitialize initializes the DingTalk client with credentials
func (p *DingTalkPlugin) OnInitialize(config channels.ChannelPluginConfig) error {
	if config.Credentials == nil {
		return fmt.Errorf("DingTalk Client ID and Client Secret are required")
	}

	clientID := ""
	clientSecret := ""

	if config.Credentials.ClientID != nil {
		clientID = *config.Credentials.ClientID
	}
	if config.Credentials.ClientSecret != nil {
		clientSecret = *config.Credentials.ClientSecret
	}

	if clientID == "" || clientSecret == "" {
		return fmt.Errorf("DingTalk Client ID and Client Secret are required")
	}

	p.clientID = clientID
	p.clientSecret = clientSecret

	return nil
}

// OnStart starts the WebSocket Stream connection
func (p *DingTalkPlugin) OnStart() error {
	if p.clientID == "" || p.clientSecret == "" {
		return fmt.Errorf("credentials not available")
	}

	// Refresh access token first
	if err := p.refreshAccessToken(); err != nil {
		return fmt.Errorf("failed to refresh access token: %w", err)
	}

	// TODO: Create DWClient with dingtalk-stream SDK
	// This is a placeholder - the actual implementation needs the dingtalk-stream Go SDK
	// p.client = dwclient.NewDWClient(p.clientID, p.clientSecret, true, false)

	// TODO: Register robot message listener
	// TODO: Register card callback listener
	// TODO: Connect to DingTalk Stream

	p.isConnected = true

	// Start event cache cleanup
	p.startEventCleanup()

	return nil
}

// OnStop stops the connection and cleans up resources
func (p *DingTalkPlugin) OnStop() error {
	p.stopEventCleanup()

	// TODO: Disconnect DWClient when SDK is available
	// if p.client != nil {
	//     p.client.Disconnect()
	//     p.client = nil
	// }

	p.tokenMu.Lock()
	p.tokenCache = nil
	p.tokenMu.Unlock()

	p.mu.Lock()
	p.activeUsers = make(map[string]bool)
	p.processedEvents = make(map[string]int64)
	p.xaiCardSessions = make(map[string]*AICardSession)
	p.webhookCache = make(map[string]string)
	p.isConnected = false
	p.mu.Unlock()

	return nil
}

// ==================== Getters ====================

// GetActiveUserCount returns the number of active users
func (p *DingTalkPlugin) GetActiveUserCount() int {
	p.mu.RLock()
	count := len(p.activeUsers)
	p.mu.RUnlock()
	return count
}

// GetBotInfo returns bot information
func (p *DingTalkPlugin) GetBotInfo() *channels.BotInfo {
	if p.clientID == "" {
		return nil
	}
	return &channels.BotInfo{
		ID:          p.clientID,
		DisplayName: "Aion Assistant",
	}
}

// IsConnected returns the connection status
func (p *DingTalkPlugin) IsConnected() bool {
	p.mu.RLock()
	connected := p.isConnected
	p.mu.RUnlock()
	return connected
}

// ==================== Message Sending ====================

// SendMessage sends a message to a chat
// Uses AI Card for streaming support, falls back to sessionWebhook
func (p *DingTalkPlugin) SendMessage(chatID string, message channels.UnifiedOutgoingMessage) (string, error) {
	if err := p.ensureAccessToken(); err != nil {
		return "", err
	}

	params := ToDingTalkSendParams(message)
	chatInfo := ParseChatId(chatID)

	// Try AI Card streaming for text/markdown messages
	if params.ContentType == DingTalkContentTypeMarkdown && params.RawText != nil {
		cardMessageID, err := p.createAndDeliverAICard(chatInfo.Type, chatInfo.Id, *params.RawText)
		if err == nil {
			return cardMessageID, nil
		}
		// Log warning and fall back
		fmt.Printf("[DingTalkPlugin] AI Card failed, falling back to webhook: %v\n", err)
	}

	// Fallback: use sessionWebhook for sending
	p.mu.RLock()
	webhook := p.webhookCache[chatID]
	p.mu.RUnlock()

	if webhook != "" {
		msgID, err := p.sendViaWebhook(webhook, params)
		if err != nil {
			return "", fmt.Errorf("webhook send failed: %w", err)
		}
		return msgID, nil
	}

	// Last resort: use DingTalk API to send message
	msgID, err := p.sendViaAPI(chatInfo.Type, chatInfo.Id, params)
	if err != nil {
		return "", fmt.Errorf("API send failed: %w", err)
	}
	return msgID, nil
}

// EditMessage edits an existing message (update AI Card content)
func (p *DingTalkPlugin) EditMessage(chatID, messageID string, message channels.UnifiedOutgoingMessage) error {
	p.mu.RLock()
	cardSession := p.xaiCardSessions[messageID]
	p.mu.RUnlock()

	isFinal := message.ReplyMarkup != nil

	// No card session (sent via webhook/API) or card already finished/failed
	if cardSession == nil || cardSession.IsFinished {
		// Send final response as a new plain message
		if isFinal && message.Text != nil {
			return p.sendPlainMessage(chatID, message)
		}
		return nil
	}

	if err := p.ensureAccessToken(); err != nil {
		return err
	}

	params := ToDingTalkSendParams(message)
	text := ""
	if params.RawText != nil {
		text = *params.RawText
	} else if message.Text != nil {
		text = *message.Text
	}

	// Truncate if too long
	truncatedText := text
	if len(text) > DingTalkMessageLimit {
		truncatedText = text[:DingTalkMessageLimit-3] + "..."
	}

	err := p.streamAICard(cardSession.OutTrackID, truncatedText, isFinal)
	if err != nil {
		// Ignore "not modified" style errors
		errMsg := err.Error()
		if strings.Contains(errMsg, "not modified") || strings.Contains(errMsg, "not found") {
			return nil
		}

		// Mark card as finished to prevent further failed streaming attempts
		p.mu.Lock()
		cardSession.IsFinished = true
		p.xaiCardSessions[messageID] = cardSession
		p.mu.Unlock()

		// Fall back to sending the final response as a plain message
		if isFinal && message.Text != nil {
			return p.sendPlainMessage(chatID, message)
		}
		return err
	}

	if isFinal {
		if err := p.finishAICard(cardSession.OutTrackID, truncatedText); err != nil {
			return err
		}
		p.mu.Lock()
		cardSession.IsFinished = true
		p.xaiCardSessions[messageID] = cardSession
		p.mu.Unlock()
	}

	return nil
}

// ==================== Robot Message Handling ====================

// HandleRobotMessage handles incoming robot message from Stream
// TODO: This should be called by the DWClient callback when SDK is available
func (p *DingTalkPlugin) HandleRobotMessage(data DingTalkStreamMessage, streamMessageID string) error {
	eventID := ""
	if data.MsgId != nil {
		eventID = *data.MsgId
	}
	if eventID == "" {
		eventID = streamMessageID
	}

	// Event deduplication
	if eventID != "" && p.isEventProcessed(eventID) {
		return nil
	}
	if eventID != "" {
		p.markEventProcessed(eventID)
	}

	userID := ""
	if data.SenderStaffId != nil {
		userID = *data.SenderStaffId
	}
	if userID == "" {
		return nil
	}

	// Track user
	p.mu.Lock()
	p.activeUsers[userID] = true
	p.mu.Unlock()

	// Cache sessionWebhook for this chat
	if data.SessionWebhook != nil && *data.SessionWebhook != "" {
		chatID := EncodeChatId(data)
		p.mu.Lock()
		p.webhookCache[chatID] = *data.SessionWebhook
		p.mu.Unlock()
	}

	// Convert to unified message
	unifiedMessage := ToUnifiedIncomingMessage(data, nil)
	if unifiedMessage != nil && p.messageHandler != nil {
		// Check for menu button commands
		if unifiedMessage.Content.Type == channels.MessageContentTypeText && unifiedMessage.Content.Text != "" {
			buttonAction := p.getMenuButtonAction(unifiedMessage.Content.Text)
			if buttonAction != nil {
				actionMessage := *unifiedMessage
				actionMessage.Content.Type = channels.MessageContentTypeAction
				actionMessage.Content.Text = buttonAction.Action
				actionMessage.Action = &channels.MessageAction{
					Type: channels.ActionCategory(buttonAction.Type),
					Name: buttonAction.Action,
				}
				p.messageHandler(actionMessage)
				return nil
			}
		}

		p.messageHandler(*unifiedMessage)
	}

	return nil
}

// HandleCardCallback handles card action callback from Stream
// TODO: This should be called by the DWClient callback when SDK is available
func (p *DingTalkPlugin) HandleCardCallback(data map[string]interface{}, streamMessageID string) error {
	// Event deduplication
	eventID := fmt.Sprintf("card_%s", streamMessageID)
	if p.isEventProcessed(eventID) {
		return nil
	}
	p.markEventProcessed(eventID)

	userID := ""
	if val, ok := data["userId"].(string); ok {
		userID = val
	}
	if userID == "" {
		return nil
	}

	// Track user
	p.mu.Lock()
	p.activeUsers[userID] = true
	p.mu.Unlock()

	// Extract action from card callback
	var params map[string]string
	if content, ok := data["content"].(map[string]interface{}); ok {
		if cardPrivateData, ok := content["cardPrivateData"].(map[string]interface{}); ok {
			if p, ok := cardPrivateData["params"].(map[string]string); ok {
				params = p
			}
		}
	}

	actionInfo := ExtractCardAction(params)
	if actionInfo == nil {
		return nil
	}

	// Handle tool confirmation specially
	if actionInfo.Name == "system.confirm" && actionInfo.Params != nil {
		callID := actionInfo.Params["callId"]
		value := actionInfo.Params["value"]
		if callID != "" && value != "" && p.confirmHandler != nil {
			return p.confirmHandler(userID, "dingtalk", callID, value)
		}
	}

	// Build a minimal DingTalkStreamMessage for conversion
	now := time.Now().UnixMilli()
	senderNick := fmt.Sprintf("User %s", userID[len(userID)-6:])
	mockData := DingTalkStreamMessage{
		SenderStaffId:    &userID,
		SenderNick:       &senderNick,
		MsgId:            &streamMessageID,
		ConversationType: stringPtr("1"), // Assume private for card actions
		CreateAt:         &now,
	}

	unifiedMessage := ToUnifiedIncomingMessage(mockData, actionInfo)
	if unifiedMessage != nil && p.messageHandler != nil {
		p.messageHandler(*unifiedMessage)
	}

	return nil
}

// getMenuButtonAction maps menu action strings to action info
func (p *DingTalkPlugin) getMenuButtonAction(text string) *MenuAction {
	menuActions := map[string]MenuAction{
		"session.new":    {Type: "system", Action: "session.new"},
		"session.status": {Type: "system", Action: "session.status"},
		"help.show":      {Type: "system", Action: "help.show"},
		"agent.show":     {Type: "system", Action: "agent.show"},
		"pairing.check":  {Type: "platform", Action: "pairing.check"},
	}

	if action, ok := menuActions[text]; ok {
		return &action
	}
	return nil
}

// ==================== AI Card Streaming ====================

// createAndDeliverAICard creates and delivers an AI Card for streaming
// Returns a synthetic messageId for tracking
func (p *DingTalkPlugin) createAndDeliverAICard(chatType, id, initialText string) (string, error) {
	token, err := p.getAccessToken()
	if err != nil {
		return "", err
	}

	outTrackID := fmt.Sprintf("aion_%d_%s", time.Now().UnixMilli(), generateRandomString(6))

	// 1. Create AI Card instance with STREAM callback type and space models
	createBody := map[string]interface{}{
		"cardTemplateId": AICardTemplateID,
		"outTrackId":     outTrackID,
		"cardData": map[string]interface{}{
			"cardParamMap": map[string]interface{}{},
		},
		"callbackType":          "STREAM",
		"imGroupOpenSpaceModel": map[string]interface{}{"supportForward": true},
		"imRobotOpenSpaceModel": map[string]interface{}{"supportForward": true},
	}

	if _, err := p.apiRequest("POST", "/v1.0/card/instances", token, createBody); err != nil {
		return "", fmt.Errorf("failed to create AI Card: %w", err)
	}

	// 2. Deliver card to user/group
	openSpaceID := fmt.Sprintf("dtv1.card//IM_ROBOT.%s", id)
	if chatType == "group" {
		openSpaceID = fmt.Sprintf("dtv1.card//IM_GROUP.%s", id)
	}

	deliverBody := map[string]interface{}{
		"outTrackId":  outTrackID,
		"openSpaceId": openSpaceID,
		"userIdType":  1,
	}

	if chatType == "group" {
		deliverBody["imGroupOpenDeliverModel"] = map[string]interface{}{"robotCode": p.clientID}
	} else {
		deliverBody["imRobotOpenDeliverModel"] = map[string]interface{}{"spaceType": "IM_ROBOT"}
	}

	if _, err := p.apiRequest("POST", "/v1.0/card/instances/deliver", token, deliverBody); err != nil {
		return "", fmt.Errorf("failed to deliver AI Card: %w", err)
	}

	// Track the AI Card session
	messageID := fmt.Sprintf("aicard_%s", outTrackID)
	p.mu.Lock()
	p.xaiCardSessions[messageID] = &AICardSession{
		OutTrackID:      outTrackID,
		OpenSpaceID:     openSpaceID,
		IsFinished:      false,
		InputingStarted: false,
	}
	p.mu.Unlock()

	return messageID, nil
}

// streamAICard updates AI Card content (streaming)
func (p *DingTalkPlugin) streamAICard(outTrackID, content string, isFinalize bool) error {
	token, err := p.getAccessToken()
	if err != nil {
		return err
	}

	// Find session
	p.mu.Lock()
	var session *AICardSession
	for _, s := range p.xaiCardSessions {
		if s.OutTrackID == outTrackID {
			session = s
			break
		}
	}

	// Transition to INPUTING state on first stream write
	if session != nil && !session.InputingStarted {
		updateBody := map[string]interface{}{
			"outTrackId": outTrackID,
			"cardData": map[string]interface{}{
				"cardParamMap": map[string]interface{}{
					"flowStatus":        AICardStatusInputing,
					"msgContent":        "",
					"staticMsgContent":  "",
					"sys_full_json_obj": fmt.Sprintf(`{"order":["msgContent"]}`),
				},
			},
		}
		p.mu.Unlock()

		if _, err := p.apiRequest("PUT", "/v1.0/card/instances", token, updateBody); err != nil {
			return fmt.Errorf("failed to transition to INPUTING state: %w", err)
		}

		p.mu.Lock()
		session.InputingStarted = true
		p.mu.Unlock()
	} else {
		p.mu.Unlock()
	}

	// Stream content update
	// Always use isFull=true because editMessage sends complete content each time (not deltas)
	streamBody := map[string]interface{}{
		"outTrackId": outTrackID,
		"key":        "msgContent",
		"content":    content,
		"isFull":     true,
		"isFinalize": isFinalize,
		"isError":    false,
		"guid":       fmt.Sprintf("%d_%s", time.Now().UnixMilli(), generateRandomString(4)),
	}

	if _, err := p.apiRequest("PUT", "/v1.0/card/streaming", token, streamBody); err != nil {
		return fmt.Errorf("failed to stream AI Card: %w", err)
	}

	return nil
}

// finishAICard finishes AI Card by setting flow status to FINISHED
func (p *DingTalkPlugin) finishAICard(outTrackID, finalContent string) error {
	token, err := p.getAccessToken()
	if err != nil {
		return err
	}

	finishBody := map[string]interface{}{
		"outTrackId": outTrackID,
		"cardData": map[string]interface{}{
			"cardParamMap": map[string]interface{}{
				"flowStatus":        AICardStatusFinished,
				"msgContent":        finalContent,
				"staticMsgContent":  "",
				"sys_full_json_obj": fmt.Sprintf(`{"order":["msgContent"]}`),
			},
		},
	}

	if _, err := p.apiRequest("PUT", "/v1.0/card/instances", token, finishBody); err != nil {
		return fmt.Errorf("failed to finish AI Card: %w", err)
	}

	return nil
}

// findCardSessionByTrackId finds AI Card session by outTrackId
func (p *DingTalkPlugin) findCardSessionByTrackId(outTrackID string) *AICardSession {
	p.mu.RLock()
	defer p.mu.RUnlock()

	for _, session := range p.xaiCardSessions {
		if session.OutTrackID == outTrackID {
			return session
		}
	}
	return nil
}

// ==================== Fallback Sending ====================

// sendPlainMessage sends a message via webhook or API, bypassing AI Card
// Used as fallback when AI Card streaming is unavailable or fails
func (p *DingTalkPlugin) sendPlainMessage(chatID string, message channels.UnifiedOutgoingMessage) error {
	if err := p.ensureAccessToken(); err != nil {
		return err
	}

	params := ToDingTalkSendParams(message)
	chatInfo := ParseChatId(chatID)

	// Try sessionWebhook first
	p.mu.RLock()
	webhook := p.webhookCache[chatID]
	p.mu.RUnlock()

	if webhook != "" {
		_, err := p.sendViaWebhook(webhook, params)
		return err
	}

	// Fall back to DingTalk API
	_, err := p.sendViaAPI(chatInfo.Type, chatInfo.Id, params)
	return err
}

// ==================== Message Sending via Webhook/API ====================

// sendViaWebhook sends message via sessionWebhook (simple markdown)
func (p *DingTalkPlugin) sendViaWebhook(webhook string, params DingTalkSendParams) (string, error) {
	var body map[string]interface{}

	if params.ContentType == DingTalkContentTypeActionCard {
		body = map[string]interface{}{
			"msgtype":    "actionCard",
			"actionCard": params.Content,
		}
	} else {
		rawText := ""
		if params.RawText != nil {
			rawText = *params.RawText
		}
		body = map[string]interface{}{
			"msgtype": "markdown",
			"markdown": map[string]interface{}{
				"title": "Message",
				"text":  rawText,
			},
		}
	}

	response, err := p.httpPost(webhook, body)
	if err != nil {
		return "", err
	}

	messageID := ""
	if msgID, ok := response["messageId"].(string); ok {
		messageID = msgID
	}
	if messageID == "" {
		messageID = fmt.Sprintf("webhook_%d", time.Now().UnixMilli())
	}

	return messageID, nil
}

// sendViaAPI sends message via DingTalk Open API
func (p *DingTalkPlugin) sendViaAPI(chatType, id string, params DingTalkSendParams) (string, error) {
	token, err := p.getAccessToken()
	if err != nil {
		return "", err
	}

	var endpoint string
	var body map[string]interface{}

	msgKey := "sampleMarkdown"
	if params.ContentType == DingTalkContentTypeActionCard {
		msgKey = "sampleActionCard6"
	}

	msgParam := ""
	if params.RawText != nil {
		msgParam = *params.RawText
	}

	if chatType == "user" {
		// Send to individual user via robot
		endpoint = "/v1.0/robot/oToMessages/batchSend"
		body = map[string]interface{}{
			"robotCode": p.clientID,
			"userIds":   []string{id},
			"msgKey":    msgKey,
			"msgParam":  fmt.Sprintf(`{"title":"Message","text":"%s"}`, msgParam),
		}
		if params.ContentType == DingTalkContentTypeActionCard {
			contentJSON, _ := json.Marshal(params.Content)
			body["msgParam"] = string(contentJSON)
		}
	} else {
		// Send to group via robot
		endpoint = "/v1.0/robot/groupMessages/send"
		body = map[string]interface{}{
			"robotCode":          p.clientID,
			"openConversationId": id,
			"msgKey":             msgKey,
			"msgParam":           fmt.Sprintf(`{"title":"Message","text":"%s"}`, msgParam),
		}
		if params.ContentType == DingTalkContentTypeActionCard {
			contentJSON, _ := json.Marshal(params.Content)
			body["msgParam"] = string(contentJSON)
		}
	}

	response, err := p.apiRequest("POST", endpoint, token, body)
	if err != nil {
		return "", err
	}

	processQueryKey := ""
	if key, ok := response["processQueryKey"].(string); ok {
		processQueryKey = key
	}
	if processQueryKey == "" {
		processQueryKey = fmt.Sprintf("api_%d", time.Now().UnixMilli())
	}

	return processQueryKey, nil
}

// ==================== Access Token Management ====================

// getAccessToken gets the current access token (cached)
func (p *DingTalkPlugin) getAccessToken() (string, error) {
	if err := p.ensureAccessToken(); err != nil {
		return "", err
	}
	p.tokenMu.RLock()
	token := ""
	if p.tokenCache != nil {
		token = p.tokenCache.AccessToken
	}
	p.tokenMu.RUnlock()
	return token, nil
}

// ensureAccessToken ensures the access token is valid
func (p *DingTalkPlugin) ensureAccessToken() error {
	now := time.Now().UnixMilli()

	p.tokenMu.RLock()
	cache := p.tokenCache
	p.tokenMu.RUnlock()

	// Refresh if token expires in less than 60 seconds
	if cache == nil || cache.ExpiresAt-now < 60*1000 {
		return p.refreshAccessToken()
	}

	return nil
}

// refreshAccessToken refreshes the access token from DingTalk API
func (p *DingTalkPlugin) refreshAccessToken() error {
	body := map[string]interface{}{
		"appKey":    p.clientID,
		"appSecret": p.clientSecret,
	}

	response, err := p.httpPost(DingTalkAPIBase+"/v1.0/oauth2/accessToken", body)
	if err != nil {
		return fmt.Errorf("failed to refresh access token: %w", err)
	}

	accessToken, ok := response["accessToken"].(string)
	if !ok || accessToken == "" {
		return fmt.Errorf("no access token in response")
	}

	expireIn := 7200 // Default 2 hours
	if val, ok := response["expireIn"].(float64); ok {
		expireIn = int(val)
	}

	p.tokenMu.Lock()
	p.tokenCache = &TokenCache{
		AccessToken: accessToken,
		ExpiresAt:   time.Now().UnixMilli() + int64(expireIn)*1000,
	}
	p.tokenMu.Unlock()

	return nil
}

// ==================== HTTP Helpers ====================

// apiRequest makes an API request to DingTalk
func (p *DingTalkPlugin) apiRequest(method, path, token string, body map[string]interface{}) (map[string]interface{}, error) {
	url := DingTalkAPIBase + path
	headers := map[string]string{
		"x-acs-dingtalk-access-token": token,
		"Content-Type":                "application/json",
	}
	return p.httpRequest(method, url, body, headers)
}

// httpPost makes an HTTP POST request
func (p *DingTalkPlugin) httpPost(url string, body map[string]interface{}) (map[string]interface{}, error) {
	return p.httpRequest("POST", url, body, map[string]string{
		"Content-Type": "application/json",
	})
}

// httpRequest makes a generic HTTP request
func (p *DingTalkPlugin) httpRequest(method, urlStr string, body map[string]interface{}, headers map[string]string) (map[string]interface{}, error) {
	var bodyReader io.Reader
	if body != nil {
		jsonBody, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal request body: %w", err)
		}
		bodyReader = bytes.NewReader(jsonBody)
	}

	req, err := http.NewRequest(method, urlStr, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	// Set headers
	for key, value := range headers {
		req.Header.Set(key, value)
	}

	// Execute request with timeout
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("HTTP request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	// Parse response
	var result map[string]interface{}
	if len(respBody) > 0 {
		if err := json.Unmarshal(respBody, &result); err != nil {
			// Return raw body as string if not JSON
			return map[string]interface{}{"raw": string(respBody)}, nil
		}
	}

	// Check for HTTP errors
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(respBody))
	}

	return result, nil
}

// ==================== Event Deduplication ====================

// isEventProcessed checks if an event has already been processed
func (p *DingTalkPlugin) isEventProcessed(eventID string) bool {
	p.mu.RLock()
	_, exists := p.processedEvents[eventID]
	p.mu.RUnlock()
	return exists
}

// markEventProcessed marks an event as processed
func (p *DingTalkPlugin) markEventProcessed(eventID string) {
	p.mu.Lock()
	p.processedEvents[eventID] = time.Now().UnixMilli()
	p.mu.Unlock()
}

// startEventCleanup starts the event cache cleanup timer
func (p *DingTalkPlugin) startEventCleanup() {
	if p.eventCleanupTicker != nil {
		return
	}

	p.eventCleanupTicker = time.NewTicker(time.Duration(EventCacheCleanupInterval) * time.Millisecond)
	go func() {
		for {
			select {
			case <-p.eventCleanupTicker.C:
				p.cleanupOldEvents()
			case <-p.stopCleanup:
				return
			}
		}
	}()
}

// stopEventCleanup stops the event cache cleanup timer
func (p *DingTalkPlugin) stopEventCleanup() {
	if p.eventCleanupTicker != nil {
		p.eventCleanupTicker.Stop()
		p.eventCleanupTicker = nil
		close(p.stopCleanup)
	}
}

// cleanupOldEvents removes old events from the cache
func (p *DingTalkPlugin) cleanupOldEvents() {
	now := time.Now().UnixMilli()

	p.mu.Lock()
	for eventID, timestamp := range p.processedEvents {
		if now-timestamp > EventCacheTTL {
			delete(p.processedEvents, eventID)
		}
	}
	p.mu.Unlock()
}

// ==================== Setters for Handlers ====================

// SetMessageHandler sets the message handler callback
func (p *DingTalkPlugin) SetMessageHandler(handler func(channels.UnifiedIncomingMessage)) {
	p.messageHandler = handler
}

// SetConfirmHandler sets the confirm handler callback
func (p *DingTalkPlugin) SetConfirmHandler(handler func(userID, platform, callID, value string) error) {
	p.confirmHandler = handler
}

// ==================== Static Methods ====================

// TestConnection tests connection with the given credentials
func TestConnection(clientID, clientSecret string) (map[string]interface{}, error) {
	if clientSecret == "" {
		return map[string]interface{}{
			"success": false,
			"error":   "Client Secret is required for DingTalk",
		}, nil
	}

	body := map[string]interface{}{
		"appKey":    clientID,
		"appSecret": clientSecret,
	}

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return map[string]interface{}{
			"success": false,
			"error":   err.Error(),
		}, nil
	}

	req, err := http.NewRequest("POST", DingTalkAPIBase+"/v1.0/oauth2/accessToken", bytes.NewReader(jsonBody))
	if err != nil {
		return map[string]interface{}{
			"success": false,
			"error":   err.Error(),
		}, nil
	}

	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return map[string]interface{}{
			"success": false,
			"error":   err.Error(),
		}, nil
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return map[string]interface{}{
			"success": false,
			"error":   err.Error(),
		}, nil
	}

	var result map[string]interface{}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return map[string]interface{}{
			"success": false,
			"error":   "Invalid response",
		}, nil
	}

	if accessToken, ok := result["accessToken"].(string); ok && accessToken != "" {
		return map[string]interface{}{
			"success": true,
			"botInfo": map[string]string{
				"name": "DingTalk Bot",
			},
		}, nil
	}

	errMsg := ""
	if msg, ok := result["message"].(string); ok {
		errMsg = msg
	} else if msg, ok := result["errmsg"].(string); ok {
		errMsg = msg
	}
	if errMsg == "" {
		errMsg = "Failed to get access token"
	}

	return map[string]interface{}{
		"success": false,
		"error":   errMsg,
	}, nil
}

// ==================== Helper Functions ====================

// generateRandomString generates a random string of given length
func generateRandomString(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyz0123456789"
	result := make([]byte, length)
	for i := range result {
		result[i] = charset[time.Now().UnixNano()%int64(len(charset))]
		time.Sleep(1) // Ensure different values
	}
	return string(result)
}

// stringPtr returns a pointer to the given string
func stringPtr(s string) *string {
	return &s
}
