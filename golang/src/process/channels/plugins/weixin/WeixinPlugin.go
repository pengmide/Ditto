/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package weixin

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	channels "ditto-golang/src/process/channels"
)

const weixinResponseTimeoutMs int64 = 5 * 60 * 1000

// TODO(refactor-go): Replace the file-local BasePlugin mirror below with the
// concrete import from golang/src/process/channels/plugins/BasePlugin.go once
// golang/src/process/channels/plugins/index.go stops being an empty placeholder
// and the parent package can compile cleanly.

type weixinPluginMessageHandler func(message channels.UnifiedIncomingMessage) error
type weixinPluginConfirmHandler func(userID string, platform string, callID string, value string) error

// PendingResponse mirrors src/process/channels/plugins/weixin/WeixinPlugin.ts
// PendingResponse.
type PendingResponse struct {
	Resolve         func(response WeixinChatResponse)
	Reject          func(err error)
	AccumulatedText string
	MediaActions    []channels.ChannelMediaAction
	Timer           *time.Timer
}

// WeixinPlugin mirrors src/process/channels/plugins/weixin/WeixinPlugin.ts
// WeixinPlugin.
type WeixinPlugin struct {
	pluginType channels.PluginType
	status     channels.PluginStatus
	config     *channels.ChannelPluginConfig

	messageHandler weixinPluginMessageHandler
	confirmHandler weixinPluginConfirmHandler
	errorMessage   *string

	accountID string
	botToken  string
	baseURL   string

	abortCtx    context.Context
	abortCancel context.CancelFunc

	stopping bool

	pendingResponses map[string]*PendingResponse
	activeUsers      map[string]struct{}

	mu sync.RWMutex
}

type weixinPluginAgent struct {
	plugin *WeixinPlugin
}

type weixinPluginChatOutcome struct {
	Response WeixinChatResponse
	Err      error
}

// NewWeixinPlugin creates a new Weixin plugin instance.
func NewWeixinPlugin() *WeixinPlugin {
	return &WeixinPlugin{
		pluginType:       channels.PluginTypeWeixin,
		status:           channels.PluginStatusCreated,
		baseURL:          "https://ilinkai.weixin.qq.com",
		pendingResponses: make(map[string]*PendingResponse),
		activeUsers:      make(map[string]struct{}),
	}
}

// Initialize runs the shared base-plugin initialization flow.
func (p *WeixinPlugin) Initialize(config channels.ChannelPluginConfig) error {
	p.setStatus(channels.PluginStatusInitializing, nil)

	p.mu.Lock()
	configCopy := config
	p.config = &configCopy
	p.mu.Unlock()

	if err := p.OnInitialize(config); err != nil {
		p.setStatus(channels.PluginStatusError, weixinPluginStringPtr(err.Error()))
		return err
	}

	p.setStatus(channels.PluginStatusReady, nil)
	return nil
}

// Start runs the shared base-plugin start flow.
func (p *WeixinPlugin) Start() error {
	status := p.Status()
	if status != channels.PluginStatusReady && status != channels.PluginStatusStopped {
		return fmt.Errorf("Cannot start plugin in status: %s", status)
	}

	p.setStatus(channels.PluginStatusStarting, nil)
	if err := p.OnStart(); err != nil {
		p.setStatus(channels.PluginStatusError, weixinPluginStringPtr(err.Error()))
		return err
	}

	p.setStatus(channels.PluginStatusRunning, nil)
	return nil
}

// Stop runs the shared base-plugin stop flow.
func (p *WeixinPlugin) Stop() error {
	status := p.Status()
	if status != channels.PluginStatusRunning && status != channels.PluginStatusError {
		return nil
	}

	p.setStatus(channels.PluginStatusStopping, nil)
	if err := p.OnStop(); err != nil {
		p.setStatus(channels.PluginStatusError, weixinPluginStringPtr(err.Error()))
		return err
	}

	p.setStatus(channels.PluginStatusStopped, nil)
	return nil
}

// ==================== Lifecycle ====================

// OnInitialize initializes the Weixin plugin credentials.
func (p *WeixinPlugin) OnInitialize(config channels.ChannelPluginConfig) error {
	if config.Credentials == nil {
		return errors.New("WeChat accountId and botToken are required")
	}

	accountID := ""
	if config.Credentials.AccountID != nil {
		accountID = *config.Credentials.AccountID
	}

	botToken := ""
	if config.Credentials.BotToken != nil {
		botToken = *config.Credentials.BotToken
	}

	if accountID == "" || botToken == "" {
		return errors.New("WeChat accountId and botToken are required")
	}

	baseURL := "https://ilinkai.weixin.qq.com"
	if config.Credentials.Extra != nil {
		if rawBaseURL, exists := config.Credentials.Extra["baseUrl"]; exists {
			if typedBaseURL, ok := rawBaseURL.(string); ok && typedBaseURL != "" {
				baseURL = typedBaseURL
			}
		}
	}

	p.mu.Lock()
	p.accountID = accountID
	p.botToken = botToken
	p.baseURL = baseURL
	p.mu.Unlock()

	return nil
}

// OnStart starts the Weixin long-poll monitor.
func (p *WeixinPlugin) OnStart() error {
	dataDir, err := weixinPluginGetDataDir()
	if err != nil {
		return err
	}

	p.mu.Lock()
	p.stopping = false
	p.abortCtx, p.abortCancel = context.WithCancel(context.Background())
	baseURL := p.baseURL
	botToken := p.botToken
	accountID := p.accountID
	abortCtx := p.abortCtx
	p.mu.Unlock()

	StartMonitor(MonitorOptions{
		BaseURL:     baseURL,
		Token:       botToken,
		AccountID:   accountID,
		DataDir:     dataDir,
		Agent:       weixinPluginAgent{plugin: p},
		AbortSignal: abortCtx,
		Log: func(msg string) {
			log.Printf("%s", msg)
		},
	})

	return nil
}

// OnStop stops the plugin and rejects all pending responses.
func (p *WeixinPlugin) OnStop() error {
	p.mu.Lock()
	p.stopping = true

	pendingList := make([]*PendingResponse, 0, len(p.pendingResponses))
	for _, pending := range p.pendingResponses {
		pendingList = append(pendingList, pending)
	}
	p.pendingResponses = make(map[string]*PendingResponse)

	cancel := p.abortCancel
	p.abortCtx = nil
	p.abortCancel = nil
	p.activeUsers = make(map[string]struct{})
	p.mu.Unlock()

	for _, pending := range pendingList {
		if pending == nil {
			continue
		}
		if pending.Timer != nil {
			pending.Timer.Stop()
		}
		pending.Reject(errors.New("Plugin stopped"))
	}

	if cancel != nil {
		cancel()
	}

	return nil
}

// ==================== BasePlugin interface ====================

// SendMessage stores the latest outgoing text for a pending response bridge.
func (p *WeixinPlugin) SendMessage(chatID string, message channels.UnifiedOutgoingMessage) (string, error) {
	p.mu.Lock()
	pending := p.pendingResponses[chatID]
	if pending != nil && message.Text != nil {
		pending.AccumulatedText = StripHtml(*message.Text)
	}
	p.mu.Unlock()

	return "weixin_pending_" + chatID, nil
}

// EditMessage updates the pending response bridge and resolves on final markup.
func (p *WeixinPlugin) EditMessage(chatID string, _messageID string, message channels.UnifiedOutgoingMessage) error {
	var pending *PendingResponse
	var response WeixinChatResponse
	shouldResolve := false

	p.mu.Lock()
	pending = p.pendingResponses[chatID]
	if pending == nil {
		p.mu.Unlock()
		return nil
	}

	if message.Text != nil {
		pending.AccumulatedText = StripHtml(*message.Text)
	}
	if message.MediaActions != nil {
		pending.MediaActions = append([]channels.ChannelMediaAction(nil), message.MediaActions...)
	}
	if message.ReplyMarkup != nil {
		response = p.snapshotPendingResponseLocked(pending)
		shouldResolve = true
	}
	p.mu.Unlock()

	if shouldResolve {
		pending.Resolve(response)
	}

	return nil
}

// GetActiveUserCount returns the number of active users connected through this plugin.
func (p *WeixinPlugin) GetActiveUserCount() int {
	p.mu.RLock()
	count := len(p.activeUsers)
	p.mu.RUnlock()
	return count
}

// GetBotInfo returns bot information.
func (p *WeixinPlugin) GetBotInfo() *channels.BotInfo {
	return &channels.BotInfo{
		ID:          "",
		DisplayName: "Aion Assistant",
	}
}

// ==================== Promise bridge ====================

func (p *WeixinPlugin) handleChat(request WeixinChatRequest) (WeixinChatResponse, error) {
	p.mu.Lock()
	if p.stopping {
		p.mu.Unlock()
		return WeixinChatResponse{}, errors.New("Plugin stopped")
	}

	conversationID := request.ConversationID
	p.activeUsers[conversationID] = struct{}{}
	existing := p.pendingResponses[conversationID]
	p.mu.Unlock()

	if existing != nil {
		existing.Reject(errors.New("superseded"))
	}

	pending, outcomeCh := p.newPendingResponse(conversationID)

	p.mu.Lock()
	if p.stopping {
		p.mu.Unlock()
		pending.Reject(errors.New("Plugin stopped"))
		outcome := <-outcomeCh
		return outcome.Response, outcome.Err
	}
	p.pendingResponses[conversationID] = pending
	p.mu.Unlock()

	unified := ToUnifiedIncomingMessage(request)
	if err := p.EmitMessage(unified); err != nil {
		pending.Reject(err)
		outcome := <-outcomeCh
		return outcome.Response, outcome.Err
	}

	var response WeixinChatResponse
	shouldResolve := false

	p.mu.RLock()
	current := p.pendingResponses[conversationID]
	if current == pending {
		response = p.snapshotPendingResponseLocked(pending)
		shouldResolve = true
	}
	p.mu.RUnlock()

	if shouldResolve {
		pending.Resolve(response)
	}

	outcome := <-outcomeCh
	return outcome.Response, outcome.Err
}

func (a weixinPluginAgent) Chat(req WeixinChatRequest) (WeixinChatResponse, error) {
	if a.plugin == nil {
		return WeixinChatResponse{}, errors.New("plugin is nil")
	}

	return a.plugin.handleChat(req)
}

func (p *WeixinPlugin) newPendingResponse(chatID string) (*PendingResponse, <-chan weixinPluginChatOutcome) {
	outcomeCh := make(chan weixinPluginChatOutcome, 1)
	pending := &PendingResponse{
		AccumulatedText: "",
		MediaActions:    []channels.ChannelMediaAction{},
	}

	var once sync.Once

	finalize := func(outcome weixinPluginChatOutcome) {
		once.Do(func() {
			p.mu.Lock()
			if pending.Timer != nil {
				pending.Timer.Stop()
			}
			delete(p.pendingResponses, chatID)
			p.mu.Unlock()

			outcomeCh <- outcome
		})
	}

	pending.Resolve = func(response WeixinChatResponse) {
		finalize(weixinPluginChatOutcome{Response: response})
	}
	pending.Reject = func(err error) {
		finalize(weixinPluginChatOutcome{Err: err})
	}
	pending.Timer = time.AfterFunc(
		time.Duration(weixinResponseTimeoutMs)*time.Millisecond,
		func() {
			pending.Reject(errors.New("Response timeout"))
		},
	)

	return pending, outcomeCh
}

func (p *WeixinPlugin) snapshotPendingResponseLocked(pending *PendingResponse) WeixinChatResponse {
	response := WeixinChatResponse{}

	if pending == nil {
		return response
	}

	if pending.AccumulatedText != "" {
		text := pending.AccumulatedText
		response.Text = &text
	}
	if pending.MediaActions != nil {
		response.MediaActions = append([]channels.ChannelMediaAction(nil), pending.MediaActions...)
	}

	return response
}

// ==================== Static ====================

// TestConnection checks whether a persisted sync buffer exists for the account.
func TestConnection(accountID string, _botToken *string) map[string]any {
	dataDir, err := weixinPluginGetDataDir()
	if err != nil {
		return map[string]any{
			"success": false,
			"error":   fmt.Sprintf("No sync buf found for accountId: %s", accountID),
		}
	}

	bufFile := filepath.Join(dataDir, "weixin-monitor", accountID+".buf")
	if _, err := os.Stat(bufFile); err == nil {
		return map[string]any{
			"success": true,
		}
	}

	return map[string]any{
		"success": false,
		"error":   fmt.Sprintf("No sync buf found for accountId: %s", accountID),
	}
}

// Type returns the plugin type.
func (p *WeixinPlugin) Type() channels.PluginType {
	p.mu.RLock()
	pluginType := p.pluginType
	p.mu.RUnlock()
	return pluginType
}

// GetType is a compatibility alias for Type.
func (p *WeixinPlugin) GetType() channels.PluginType {
	return p.Type()
}

// Status returns the current plugin status.
func (p *WeixinPlugin) Status() channels.PluginStatus {
	p.mu.RLock()
	status := p.status
	p.mu.RUnlock()
	return status
}

// GetStatus is a compatibility alias for Status.
func (p *WeixinPlugin) GetStatus() channels.PluginStatus {
	return p.Status()
}

// Error returns the current plugin error.
func (p *WeixinPlugin) Error() *string {
	p.mu.RLock()
	errorMessage := weixinPluginCloneStringPtr(p.errorMessage)
	p.mu.RUnlock()
	return errorMessage
}

// GetError is a compatibility alias for Error.
func (p *WeixinPlugin) GetError() *string {
	return p.Error()
}

// OnMessage registers the incoming message handler.
func (p *WeixinPlugin) OnMessage(handler weixinPluginMessageHandler) {
	p.mu.Lock()
	p.messageHandler = handler
	p.mu.Unlock()
}

// OnConfirm registers the confirmation handler.
func (p *WeixinPlugin) OnConfirm(handler weixinPluginConfirmHandler) {
	p.mu.Lock()
	p.confirmHandler = handler
	p.mu.Unlock()
}

// EmitMessage forwards an incoming message to the registered handler.
func (p *WeixinPlugin) EmitMessage(message channels.UnifiedIncomingMessage) error {
	p.mu.RLock()
	handler := p.messageHandler
	pluginType := p.pluginType
	p.mu.RUnlock()

	if handler != nil {
		return handler(message)
	}

	log.Printf("[%sPlugin] No message handler registered, dropping message", pluginType)
	return nil
}

func (p *WeixinPlugin) setStatus(status channels.PluginStatus, errorMessage *string) {
	p.mu.Lock()
	oldStatus := p.status
	p.status = status
	p.errorMessage = weixinPluginCloneStringPtr(errorMessage)
	pluginType := p.pluginType
	recordedError := weixinPluginCloneStringPtr(p.errorMessage)
	p.mu.Unlock()

	suffix := ""
	if recordedError != nil && *recordedError != "" {
		suffix = fmt.Sprintf(" (%s)", *recordedError)
	}

	log.Printf("[%sPlugin] Status: %s -> %s%s", pluginType, oldStatus, status, suffix)
}

// TODO(refactor-go): Replace this helper with the direct Go mirror of
// common/platform.getPlatformServices().paths.getDataDir() once the platform
// layer exposes a stable package-level API.
func weixinPluginGetDataDir() (string, error) {
	dataDir := os.Getenv("DATA_DIR")
	if dataDir != "" {
		return dataDir, nil
	}

	return "", errors.New("TODO(refactor-go): wire common/platform.getPlatformServices().paths.getDataDir() or provide DATA_DIR")
}

func weixinPluginStringPtr(value string) *string {
	return &value
}

func weixinPluginCloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}
