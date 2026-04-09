/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package telegram

import (
	"errors"
	"fmt"
	"log"
	"math/rand"
	"strconv"
	"strings"
	"sync"
	"time"

	channels "ditto-golang/src/process/channels"
)

const (
	telegramMaxReconnectAttempts = 10
	telegramPollingStartTimeout  = 30 * time.Second
	telegramPollingStopTimeout   = 5 * time.Second
	telegramMaxReconnectDelay    = 30 * time.Second
)

var telegramDefaultBaseReconnectDelay = time.Second

// TODO(refactor-go): Replace these Telegram bot interfaces with the actual Go
// Telegram SDK wiring once the runtime integration layer is available. This
// file only keeps direct calls to the missing external capability boundary.

// TelegramBotAPI mirrors the subset of Telegram bot API calls used by the
// plugin.
type TelegramBotAPI interface {
	GetMe() (*TelegramBotInfo, error)
	SendMessage(chatID string, text string, options TelegramSendOptions) (*TelegramSendResult, error)
	EditMessageText(chatID string, messageID int64, text string, options TelegramEditMessageOptions) error
}

// TelegramBot mirrors the subset of bot runtime methods used by the plugin.
type TelegramBot interface {
	API() TelegramBotAPI
	Command(command string, handler func(TelegramRuntimeContext) error)
	On(selector string, handler func(TelegramRuntimeContext) error)
	Catch(handler func(TelegramBotWrappedError))
	Start(options TelegramBotStartOptions) error
	Stop() error
}

// TelegramRuntimeContext mirrors the runtime context methods the plugin uses on
// top of TelegramContext.
type TelegramRuntimeContext interface {
	TelegramContext() *TelegramContext
	AnswerCallbackQuery() error
	EditMessageReplyMarkup(replyMarkup any) error
}

// TelegramBotInfo mirrors Telegram getMe data.
type TelegramBotInfo struct {
	ID        int64   `json:"id"`
	Username  *string `json:"username,omitempty"`
	FirstName string  `json:"first_name"`
}

// TelegramSendResult mirrors Telegram sendMessage result data.
type TelegramSendResult struct {
	MessageID int64 `json:"message_id"`
}

// TelegramEditMessageOptions mirrors the editMessageText options used by the
// plugin.
type TelegramEditMessageOptions struct {
	ParseMode   channels.OutgoingParseMode `json:"parse_mode,omitempty"`
	ReplyMarkup any                        `json:"reply_markup,omitempty"`
}

// TelegramBotStartOptions mirrors the polling start options used by the
// plugin.
type TelegramBotStartOptions struct {
	OnStart            func(*TelegramBotInfo)
	AllowedUpdates     []string
	DropPendingUpdates bool
}

// TelegramBotWrappedError mirrors the grammY BotError wrapper shape used in the
// TypeScript implementation.
type TelegramBotWrappedError struct {
	Error error
}

// TelegramBotError mirrors Telegram API errors.
type TelegramBotError struct {
	ErrorCode   int     `json:"error_code"`
	Description *string `json:"description,omitempty"`
	Message     string  `json:"message,omitempty"`
}

func (err *TelegramBotError) Error() string {
	if err == nil {
		return ""
	}

	if err.Description != nil && *err.Description != "" {
		return *err.Description
	}
	if err.Message != "" {
		return err.Message
	}

	return fmt.Sprintf("telegram bot error %d", err.ErrorCode)
}

// TelegramHTTPError mirrors network-layer errors from the Telegram client.
type TelegramHTTPError struct {
	Message string `json:"message,omitempty"`
}

func (err *TelegramHTTPError) Error() string {
	if err == nil {
		return ""
	}

	return err.Message
}

// telegramBotFactory is the external runtime wiring point for the actual
// Telegram bot client.
var telegramBotFactory = func(_token string) (TelegramBot, error) {
	return nil, fmt.Errorf("TODO(refactor-go): wire Telegram bot SDK")
}

// PluginMessageHandler mirrors the shared plugin message handler type.
type PluginMessageHandler func(message channels.UnifiedIncomingMessage) error

// PluginConfirmHandler mirrors the shared tool confirmation handler type.
type PluginConfirmHandler func(userID string, platform string, callID string, value string) error

// TelegramPlugin implements Telegram Bot integration for the personal
// assistant.
type TelegramPlugin struct {
	pluginType     channels.PluginType
	status         channels.PluginStatus
	config         *channels.ChannelPluginConfig
	messageHandler PluginMessageHandler
	confirmHandler PluginConfirmHandler
	errorMessage   *string

	bot                TelegramBot
	botInfo            *TelegramBotInfo
	reconnectAttempts  int
	maxReconnectCount  int
	baseReconnectDelay time.Duration
	isPollingActive    bool
	pollingDone        chan struct{}
	activeUsers        map[string]struct{}

	mu sync.RWMutex
}

// NewTelegramPlugin creates a new Telegram plugin instance.
func NewTelegramPlugin() *TelegramPlugin {
	return &TelegramPlugin{
		pluginType:         channels.PluginTypeTelegram,
		status:             channels.PluginStatusCreated,
		maxReconnectCount:  telegramMaxReconnectAttempts,
		baseReconnectDelay: telegramDefaultBaseReconnectDelay,
		activeUsers:        make(map[string]struct{}),
	}
}

// Type returns the plugin type identifier.
func (p *TelegramPlugin) Type() channels.PluginType {
	p.mu.RLock()
	pluginType := p.pluginType
	p.mu.RUnlock()
	return pluginType
}

// GetType is a compatibility alias for Type.
func (p *TelegramPlugin) GetType() channels.PluginType {
	return p.Type()
}

// Status returns the current plugin status.
func (p *TelegramPlugin) Status() channels.PluginStatus {
	p.mu.RLock()
	status := p.status
	p.mu.RUnlock()
	return status
}

// GetStatus is a compatibility alias for Status.
func (p *TelegramPlugin) GetStatus() channels.PluginStatus {
	return p.Status()
}

// Error returns the last recorded error message.
func (p *TelegramPlugin) Error() *string {
	p.mu.RLock()
	errorMessage := telegramCloneStringPtr(p.errorMessage)
	p.mu.RUnlock()
	return errorMessage
}

// GetError is a compatibility alias for Error.
func (p *TelegramPlugin) GetError() *string {
	return p.Error()
}

// Config returns the current plugin configuration snapshot.
func (p *TelegramPlugin) Config() *channels.ChannelPluginConfig {
	p.mu.RLock()
	config := telegramCloneConfig(p.config)
	p.mu.RUnlock()
	return config
}

// GetConfig is a compatibility alias for Config.
func (p *TelegramPlugin) GetConfig() *channels.ChannelPluginConfig {
	return p.Config()
}

// SetStatus updates the plugin status and optional error message.
func (p *TelegramPlugin) SetStatus(status channels.PluginStatus, errorMessage *string) {
	p.mu.Lock()
	oldStatus := p.status
	p.status = status
	p.errorMessage = telegramCloneStringPtr(errorMessage)
	recordedError := telegramCloneStringPtr(p.errorMessage)
	p.mu.Unlock()

	log.Printf(
		"[%sPlugin] Status: %s -> %s%s",
		p.Type(),
		oldStatus,
		status,
		telegramFormatErrorSuffix(recordedError),
	)
}

// SetError records an error message without changing the current status.
func (p *TelegramPlugin) SetError(errorMessage string) {
	p.mu.Lock()
	p.errorMessage = telegramStringPtr(errorMessage)
	p.mu.Unlock()

	log.Printf("[%sPlugin] Error: %s", p.Type(), errorMessage)
}

// Initialize runs the plugin initialization state machine.
func (p *TelegramPlugin) Initialize(config channels.ChannelPluginConfig) error {
	p.SetStatus(channels.PluginStatusInitializing, nil)

	p.mu.Lock()
	p.config = telegramCloneConfig(&config)
	p.mu.Unlock()

	if err := p.OnInitialize(config); err != nil {
		p.SetStatus(channels.PluginStatusError, telegramErrorStringPtr(err))
		return err
	}

	p.SetStatus(channels.PluginStatusReady, nil)
	return nil
}

// Start runs the plugin start state machine.
func (p *TelegramPlugin) Start() error {
	status := p.Status()
	if status != channels.PluginStatusReady && status != channels.PluginStatusStopped {
		return fmt.Errorf("Cannot start plugin in status: %s", status)
	}

	p.SetStatus(channels.PluginStatusStarting, nil)

	if err := p.OnStart(); err != nil {
		p.SetStatus(channels.PluginStatusError, telegramErrorStringPtr(err))
		return err
	}

	p.SetStatus(channels.PluginStatusRunning, nil)
	return nil
}

// Stop runs the plugin stop state machine.
func (p *TelegramPlugin) Stop() error {
	status := p.Status()
	if status != channels.PluginStatusRunning && status != channels.PluginStatusError {
		return nil
	}

	p.SetStatus(channels.PluginStatusStopping, nil)

	if err := p.OnStop(); err != nil {
		p.SetStatus(channels.PluginStatusError, telegramErrorStringPtr(err))
		return err
	}

	p.SetStatus(channels.PluginStatusStopped, nil)
	return nil
}

// OnMessage registers the incoming message handler.
func (p *TelegramPlugin) OnMessage(handler PluginMessageHandler) {
	p.mu.Lock()
	p.messageHandler = handler
	p.mu.Unlock()
}

// SetMessageHandler is a compatibility alias for OnMessage.
func (p *TelegramPlugin) SetMessageHandler(handler PluginMessageHandler) {
	p.OnMessage(handler)
}

// MessageHandler returns the registered incoming message handler.
func (p *TelegramPlugin) MessageHandler() PluginMessageHandler {
	p.mu.RLock()
	handler := p.messageHandler
	p.mu.RUnlock()
	return handler
}

// OnConfirm registers the tool confirmation handler.
func (p *TelegramPlugin) OnConfirm(handler PluginConfirmHandler) {
	p.mu.Lock()
	p.confirmHandler = handler
	p.mu.Unlock()
}

// SetConfirmHandler is a compatibility alias for OnConfirm.
func (p *TelegramPlugin) SetConfirmHandler(handler PluginConfirmHandler) {
	p.OnConfirm(handler)
}

// ConfirmHandler returns the registered tool confirmation handler.
func (p *TelegramPlugin) ConfirmHandler() PluginConfirmHandler {
	p.mu.RLock()
	handler := p.confirmHandler
	p.mu.RUnlock()
	return handler
}

// OnInitialize initializes the Telegram bot instance.
func (p *TelegramPlugin) OnInitialize(config channels.ChannelPluginConfig) error {
	token := telegramConfigToken(config)
	if token == "" {
		return fmt.Errorf("Telegram bot token is required")
	}

	bot, err := telegramBotFactory(token)
	if err != nil {
		return err
	}
	if bot == nil {
		return fmt.Errorf("Telegram bot factory returned nil bot")
	}

	p.mu.Lock()
	p.bot = bot
	if p.activeUsers == nil {
		p.activeUsers = make(map[string]struct{})
	}
	p.mu.Unlock()

	p.setupHandlers()
	return nil
}

// OnStart starts long-polling after validating the bot token.
func (p *TelegramPlugin) OnStart() error {
	api, err := p.telegramAPI()
	if err != nil {
		return err
	}

	botInfo, err := api.GetMe()
	if err != nil {
		return err
	}

	p.mu.Lock()
	p.botInfo = botInfo
	p.mu.Unlock()

	if err := p.startPolling(); err != nil {
		log.Printf("[TelegramPlugin] Failed to start: %v", err)
		return err
	}

	p.setReconnectAttempts(0)
	return nil
}

// OnStop stops polling and clears all Telegram runtime state.
func (p *TelegramPlugin) OnStop() error {
	_ = p.stopPolling()

	p.mu.Lock()
	p.bot = nil
	p.botInfo = nil
	p.activeUsers = make(map[string]struct{})
	p.reconnectAttempts = 0
	p.pollingDone = nil
	p.mu.Unlock()

	log.Printf("[TelegramPlugin] Stopped and cleaned up")
	return nil
}

// GetActiveUserCount returns the number of active Telegram users.
func (p *TelegramPlugin) GetActiveUserCount() int {
	p.mu.RLock()
	count := len(p.activeUsers)
	p.mu.RUnlock()
	return count
}

// GetBotInfo returns Telegram bot identity information.
func (p *TelegramPlugin) GetBotInfo() *channels.BotInfo {
	p.mu.RLock()
	botInfo := p.botInfo
	p.mu.RUnlock()

	if botInfo == nil {
		return nil
	}

	return &channels.BotInfo{
		ID:          strconv.FormatInt(botInfo.ID, 10),
		Username:    botInfo.Username,
		DisplayName: botInfo.FirstName,
	}
}

// SendMessage sends a message to a Telegram chat.
func (p *TelegramPlugin) SendMessage(chatID string, message channels.UnifiedOutgoingMessage) (string, error) {
	api, err := p.telegramAPI()
	if err != nil {
		return "", err
	}

	params := ToTelegramSendParams(message)
	chunks := SplitMessage(params.Text, TelegramMessageLimit)
	lastMessageID := ""

	for index, chunk := range chunks {
		chunkOptions := params.Options
		if index < len(chunks)-1 {
			chunkOptions.ReplyMarkup = nil
		}

		result, sendErr := api.SendMessage(chatID, chunk, chunkOptions)
		if sendErr != nil {
			log.Printf(
				"[TelegramPlugin] Failed to send message chunk %d/%d: %v",
				index+1,
				len(chunks),
				sendErr,
			)
			return "", sendErr
		}

		if result != nil {
			lastMessageID = strconv.FormatInt(result.MessageID, 10)
		}
	}

	return lastMessageID, nil
}

// EditMessage edits an existing Telegram message.
func (p *TelegramPlugin) EditMessage(chatID string, messageID string, message channels.UnifiedOutgoingMessage) error {
	api, err := p.telegramAPI()
	if err != nil {
		return err
	}

	params := ToTelegramSendParams(message)
	truncatedText := telegramTruncateMessage(params.Text, TelegramMessageLimit)
	if strings.TrimSpace(truncatedText) == "" {
		return nil
	}

	messageIDInt, err := strconv.ParseInt(messageID, 10, 64)
	if err != nil {
		return err
	}

	err = api.EditMessageText(chatID, messageIDInt, truncatedText, TelegramEditMessageOptions{
		ParseMode:   params.Options.ParseMode,
		ReplyMarkup: params.Options.ReplyMarkup,
	})
	if err != nil {
		if telegramIsMessageNotModified(err) {
			return nil
		}

		log.Printf("[TelegramPlugin] Failed to edit message: %v", err)
		return err
	}

	return nil
}

func (p *TelegramPlugin) setupHandlers() {
	bot, err := p.telegramBot()
	if err != nil {
		return
	}

	bot.Command("start", func(ctx TelegramRuntimeContext) error {
		return p.handleStartCommand(ctx)
	})

	bot.On("message:text", func(ctx TelegramRuntimeContext) error {
		return p.handleTextMessage(ctx)
	})

	bot.On("callback_query:data", func(ctx TelegramRuntimeContext) error {
		return p.handleCallbackQuery(ctx)
	})

	bot.On("message:photo", func(ctx TelegramRuntimeContext) error {
		return p.handleMediaMessage(ctx)
	})

	bot.On("message:document", func(ctx TelegramRuntimeContext) error {
		return p.handleMediaMessage(ctx)
	})

	bot.On("message:voice", func(ctx TelegramRuntimeContext) error {
		return p.handleMediaMessage(ctx)
	})

	bot.Catch(func(botError TelegramBotWrappedError) {
		actualError := botError.Error
		if actualError == nil {
			actualError = fmt.Errorf("unknown telegram bot error")
		}

		errorMessage := actualError.Error()
		log.Printf("[TelegramPlugin] Bot error: %s (%v)", errorMessage, botError.Error)
		p.SetError(errorMessage)
	})
}

func (p *TelegramPlugin) handleStartCommand(ctx TelegramRuntimeContext) error {
	userID := telegramContextUserID(telegramRuntimeContextValue(ctx))
	if userID == "" {
		return nil
	}

	p.addActiveUser(userID)

	unifiedMessage := ToUnifiedIncomingMessage(telegramRuntimeContextValue(ctx))
	handler := p.MessageHandler()
	if unifiedMessage == nil || handler == nil {
		return nil
	}

	unifiedMessage.Content.Type = channels.MessageContentTypeCommand
	unifiedMessage.Content.Text = "/start"

	p.dispatchAsync("start command", func() error {
		return handler(*unifiedMessage)
	})

	return nil
}

func (p *TelegramPlugin) handleTextMessage(ctx TelegramRuntimeContext) error {
	telegramCtx := telegramRuntimeContextValue(ctx)
	userID := telegramContextUserID(telegramCtx)
	text := telegramContextText(telegramCtx)
	if userID == "" || text == "" {
		return nil
	}

	p.addActiveUser(userID)

	if p.handleButtonCommand(ctx, text) {
		return nil
	}

	unifiedMessage := ToUnifiedIncomingMessage(telegramCtx)
	handler := p.MessageHandler()
	if unifiedMessage != nil && handler != nil {
		p.dispatchAsync("text message", func() error {
			err := handler(*unifiedMessage)
			if err != nil {
				log.Printf(
					"[TelegramPlugin] Message handler failed for: %s...",
					telegramSnippet(text, 20),
				)
			}
			return err
		})
	} else {
		log.Printf(
			"[TelegramPlugin] Cannot forward message: unifiedMessage=%t, messageHandler=%t",
			unifiedMessage != nil,
			handler != nil,
		)
	}

	return nil
}

func (p *TelegramPlugin) handleButtonCommand(ctx TelegramRuntimeContext, text string) bool {
	unifiedMessage := ToUnifiedIncomingMessage(telegramRuntimeContextValue(ctx))
	handler := p.MessageHandler()
	if unifiedMessage == nil || handler == nil {
		return false
	}

	action, ok := telegramButtonActions[text]
	if !ok {
		return false
	}

	unifiedMessage.Content.Type = channels.MessageContentTypeAction
	unifiedMessage.Content.Text = action.Name
	unifiedMessage.Action = &channels.MessageAction{
		Type: action.Category,
		Name: action.Name,
	}

	p.dispatchAsync("button command", func() error {
		return handler(*unifiedMessage)
	})

	return true
}

func (p *TelegramPlugin) handleMediaMessage(ctx TelegramRuntimeContext) error {
	telegramCtx := telegramRuntimeContextValue(ctx)
	userID := telegramContextUserID(telegramCtx)
	if userID == "" {
		return nil
	}

	p.addActiveUser(userID)

	unifiedMessage := ToUnifiedIncomingMessage(telegramCtx)
	handler := p.MessageHandler()
	if unifiedMessage == nil || handler == nil {
		return nil
	}

	p.dispatchAsync("media message", func() error {
		return handler(*unifiedMessage)
	})

	return nil
}

func (p *TelegramPlugin) handleCallbackQuery(ctx TelegramRuntimeContext) error {
	telegramCtx := telegramRuntimeContextValue(ctx)
	data := telegramCallbackData(telegramCtx)
	if data == "" {
		return nil
	}

	userID := telegramContextUserID(telegramCtx)
	if userID == "" {
		return nil
	}

	p.addActiveUser(userID)

	if err := ctx.AnswerCallbackQuery(); err != nil {
		log.Printf("[TelegramPlugin] Failed to answer callback query: %v", err)
	}

	category := ExtractCategory(data)

	if category == "confirm" {
		parts := strings.Split(data, ":")
		confirmHandler := p.ConfirmHandler()
		if len(parts) >= 3 && confirmHandler != nil {
			callID := parts[1]
			value := strings.Join(parts[2:], ":")

			p.dispatchAsync("confirm callback", func() error {
				err := confirmHandler(userID, "telegram", callID, value)
				if err != nil {
					return err
				}

				if editErr := ctx.EditMessageReplyMarkup(nil); editErr != nil {
					log.Printf("[TelegramPlugin] Failed to remove buttons (ignored): %v", editErr)
				}
				return nil
			})
		} else {
			log.Printf("[TelegramPlugin] Invalid confirm callback data or no confirmHandler: %s", data)
		}

		return nil
	}

	if category == "agent" {
		agentType := ExtractAction(data)
		unifiedMessage := ToUnifiedIncomingMessage(telegramCtx)
		handler := p.MessageHandler()
		if unifiedMessage != nil && handler != nil {
			unifiedMessage.Content.Type = channels.MessageContentTypeAction
			unifiedMessage.Content.Text = "agent.select"
			unifiedMessage.Action = &channels.MessageAction{
				Type: channels.ActionCategorySystem,
				Name: "agent.select",
				Params: map[string]string{
					"agentType": agentType,
				},
			}

			p.dispatchAsync("agent selection", func() error {
				err := handler(*unifiedMessage)
				if err != nil {
					return err
				}

				if editErr := ctx.EditMessageReplyMarkup(nil); editErr != nil {
					log.Printf("[TelegramPlugin] Failed to remove agent selection buttons (ignored): %v", editErr)
				}
				return nil
			})
		}

		return nil
	}

	unifiedMessage := ToUnifiedIncomingMessage(telegramCtx)
	handler := p.MessageHandler()
	if unifiedMessage == nil || handler == nil {
		return nil
	}

	unifiedMessage.Content.Type = channels.MessageContentTypeAction
	unifiedMessage.Content.Text = data
	unifiedMessage.Action = &channels.MessageAction{
		Type:   telegramCallbackActionCategory(category),
		Name:   category + "." + ExtractAction(data),
		Params: telegramCallbackParams(telegramCtx),
	}

	p.dispatchAsync("callback query", func() error {
		return handler(*unifiedMessage)
	})

	return nil
}

func (p *TelegramPlugin) startPolling() error {
	bot, err := p.telegramBot()
	if err != nil {
		log.Printf("[TelegramPlugin] Cannot start polling: %v", err)
		return err
	}

	p.mu.RLock()
	isPollingActive := p.isPollingActive
	p.mu.RUnlock()
	if isPollingActive {
		log.Printf("[TelegramPlugin] Polling is already active, skipping start")
		return nil
	}

	startedCh := make(chan struct{})
	var startedOnce sync.Once

	err = bot.Start(TelegramBotStartOptions{
		OnStart: func(botInfo *TelegramBotInfo) {
			startedOnce.Do(func() {
				p.mu.Lock()
				p.isPollingActive = true
				if p.pollingDone == nil {
					p.pollingDone = make(chan struct{})
				}
				p.mu.Unlock()

				log.Printf("[TelegramPlugin] onStart callback fired! Polling started for @%s", telegramBotUsername(botInfo))
				close(startedCh)
			})
		},
		AllowedUpdates:     []string{"message", "callback_query"},
		DropPendingUpdates: true,
	})
	if err != nil {
		log.Printf("[TelegramPlugin] bot.Start() returned error: %v", err)
		return err
	}

	select {
	case <-startedCh:
		return nil
	case <-time.After(telegramPollingStartTimeout):
		log.Printf("[TelegramPlugin] Polling start timeout - bot.Start() did not trigger OnStart within 30s")
		return fmt.Errorf("Polling start timeout after 30s")
	}
}

func (p *TelegramPlugin) stopPolling() error {
	bot, err := p.telegramBot()
	if err != nil {
		return nil
	}

	p.mu.RLock()
	isPollingActive := p.isPollingActive
	p.mu.RUnlock()
	if !isPollingActive {
		return nil
	}

	log.Printf("[TelegramPlugin] Stopping polling...")

	resultCh := make(chan error, 1)
	go func() {
		resultCh <- bot.Stop()
	}()

	select {
	case stopErr := <-resultCh:
		p.clearPollingState()
		if stopErr != nil {
			log.Printf("[TelegramPlugin] Error stopping polling: %v", stopErr)
			return nil
		}

		log.Printf("[TelegramPlugin] Polling stopped successfully")
		return nil
	case <-time.After(telegramPollingStopTimeout):
		p.clearPollingState()
		log.Printf("[TelegramPlugin] Stop polling timeout, forcing cleanup")
		return nil
	}
}

func (p *TelegramPlugin) handlePollingError(_error error) error {
	if p.Status() != channels.PluginStatusRunning {
		return nil
	}

	attempt := p.incrementReconnectAttempts()
	if attempt > p.maxReconnectCount {
		log.Printf("[TelegramPlugin] Max reconnect attempts reached, stopping")
		p.SetError("Connection failed after multiple attempts")
		return p.Stop()
	}

	delay := p.baseReconnectDelay * time.Duration(1<<(attempt-1))
	delay += time.Duration(rand.Int63n(int64(time.Second)))
	delay = telegramMinDuration(delay, telegramMaxReconnectDelay)

	log.Printf(
		"[TelegramPlugin] Reconnecting in %ds (attempt %d/%d)",
		int(delay.Round(time.Second)/time.Second),
		attempt,
		p.maxReconnectCount,
	)

	time.Sleep(delay)

	if p.Status() == channels.PluginStatusRunning {
		if err := p.startPolling(); err != nil {
			return p.handlePollingError(err)
		}
		p.setReconnectAttempts(0)
	}

	return nil
}

// TestConnection tests Telegram connection with the given bot token.
func TestConnection(token string) (map[string]any, error) {
	if strings.TrimSpace(token) == "" {
		return map[string]any{
			"success": false,
			"error":   "Telegram bot token is required",
		}, nil
	}

	bot, err := telegramBotFactory(token)
	if err != nil {
		return map[string]any{
			"success": false,
			"error":   telegramConnectionErrorMessage(err),
		}, nil
	}
	if bot == nil {
		return map[string]any{
			"success": false,
			"error":   "Telegram bot factory returned nil bot",
		}, nil
	}

	api := bot.API()
	if api == nil {
		return map[string]any{
			"success": false,
			"error":   "Telegram bot API is not available",
		}, nil
	}

	me, err := api.GetMe()
	if err != nil {
		return map[string]any{
			"success": false,
			"error":   telegramConnectionErrorMessage(err),
		}, nil
	}

	botInfo := map[string]any{
		"id":          strconv.FormatInt(me.ID, 10),
		"displayName": me.FirstName,
	}
	if me.Username != nil {
		botInfo["username"] = *me.Username
	}

	return map[string]any{
		"success": true,
		"botInfo": botInfo,
	}, nil
}

type telegramButtonAction struct {
	Category channels.ActionCategory
	Name     string
}

var telegramButtonActions = map[string]telegramButtonAction{
	"🆕 New Chat":       {Category: channels.ActionCategorySystem, Name: "session.new"},
	"📊 Status":         {Category: channels.ActionCategorySystem, Name: "session.status"},
	"❓ Help":           {Category: channels.ActionCategorySystem, Name: "help.show"},
	"🔄 Agent":          {Category: channels.ActionCategorySystem, Name: "agent.show"},
	"🔄 Refresh Status": {Category: channels.ActionCategoryPlatform, Name: "pairing.check"},
}

func (p *TelegramPlugin) telegramBot() (TelegramBot, error) {
	p.mu.RLock()
	bot := p.bot
	p.mu.RUnlock()

	if bot == nil {
		return nil, fmt.Errorf("Bot not initialized")
	}

	return bot, nil
}

func (p *TelegramPlugin) telegramAPI() (TelegramBotAPI, error) {
	bot, err := p.telegramBot()
	if err != nil {
		return nil, err
	}

	api := bot.API()
	if api == nil {
		return nil, fmt.Errorf("Telegram bot API is not available")
	}

	return api, nil
}

func (p *TelegramPlugin) addActiveUser(userID string) {
	if userID == "" {
		return
	}

	p.mu.Lock()
	if p.activeUsers == nil {
		p.activeUsers = make(map[string]struct{})
	}
	p.activeUsers[userID] = struct{}{}
	p.mu.Unlock()
}

func (p *TelegramPlugin) dispatchAsync(label string, run func() error) {
	go func() {
		if err := run(); err != nil {
			log.Printf("[TelegramPlugin] Error handling %s: %v", label, err)
		}
	}()
}

func (p *TelegramPlugin) incrementReconnectAttempts() int {
	p.mu.Lock()
	p.reconnectAttempts++
	attempt := p.reconnectAttempts
	p.mu.Unlock()
	return attempt
}

func (p *TelegramPlugin) setReconnectAttempts(value int) {
	p.mu.Lock()
	p.reconnectAttempts = value
	p.mu.Unlock()
}

func (p *TelegramPlugin) clearPollingState() {
	p.mu.Lock()
	if p.pollingDone != nil {
		close(p.pollingDone)
		p.pollingDone = nil
	}
	p.isPollingActive = false
	p.mu.Unlock()
}

func telegramConfigToken(config channels.ChannelPluginConfig) string {
	if config.Credentials == nil || config.Credentials.Token == nil {
		return ""
	}

	return *config.Credentials.Token
}

func telegramRuntimeContextValue(ctx TelegramRuntimeContext) *TelegramContext {
	if ctx == nil {
		return nil
	}

	return ctx.TelegramContext()
}

func telegramContextUserID(ctx *TelegramContext) string {
	if ctx == nil {
		return ""
	}

	if ctx.CallbackQuery != nil && ctx.CallbackQuery.From != nil {
		return strconv.FormatInt(ctx.CallbackQuery.From.ID, 10)
	}
	if ctx.Message != nil && ctx.Message.From != nil {
		return strconv.FormatInt(ctx.Message.From.ID, 10)
	}

	return ""
}

func telegramContextText(ctx *TelegramContext) string {
	if ctx == nil || ctx.Message == nil || ctx.Message.Text == nil {
		return ""
	}

	return *ctx.Message.Text
}

func telegramCallbackData(ctx *TelegramContext) string {
	if ctx == nil || ctx.CallbackQuery == nil || ctx.CallbackQuery.Data == nil {
		return ""
	}

	return *ctx.CallbackQuery.Data
}

func telegramCallbackParams(ctx *TelegramContext) map[string]string {
	if ctx == nil || ctx.CallbackQuery == nil || ctx.CallbackQuery.Message == nil {
		return nil
	}

	return map[string]string{
		"originalMessageId": strconv.FormatInt(ctx.CallbackQuery.Message.MessageID, 10),
	}
}

func telegramCallbackActionCategory(category string) channels.ActionCategory {
	switch category {
	case "pairing":
		return channels.ActionCategoryPlatform
	case "action", "session":
		return channels.ActionCategorySystem
	default:
		return channels.ActionCategoryChat
	}
}

func telegramTruncateMessage(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	if limit <= 3 {
		return string(runes[:limit])
	}

	return string(runes[:limit-3]) + "..."
}

func telegramIsMessageNotModified(err error) bool {
	var botErr *TelegramBotError
	if errors.As(err, &botErr) {
		return strings.Contains(strings.ToLower(botErr.Error()), "message is not modified")
	}

	return strings.Contains(strings.ToLower(err.Error()), "message is not modified")
}

func telegramConnectionErrorMessage(err error) string {
	var botErr *TelegramBotError
	if errors.As(err, &botErr) {
		if botErr.ErrorCode == 401 {
			return "Invalid bot token"
		}
		if botErr.Description != nil && *botErr.Description != "" {
			return *botErr.Description
		}
		return botErr.Error()
	}

	var httpErr *TelegramHTTPError
	if errors.As(err, &httpErr) {
		return "Network error - please check your internet connection"
	}

	return err.Error()
}

func telegramBotUsername(botInfo *TelegramBotInfo) string {
	if botInfo == nil || botInfo.Username == nil || *botInfo.Username == "" {
		return "unknown"
	}

	return *botInfo.Username
}

func telegramSnippet(text string, maxLength int) string {
	runes := []rune(text)
	if len(runes) <= maxLength {
		return text
	}

	return string(runes[:maxLength])
}

func telegramMinDuration(left time.Duration, right time.Duration) time.Duration {
	if left < right {
		return left
	}

	return right
}

func telegramFormatErrorSuffix(errorMessage *string) string {
	if errorMessage == nil || *errorMessage == "" {
		return ""
	}

	return fmt.Sprintf(" (%s)", *errorMessage)
}

func telegramStringPtr(value string) *string {
	return &value
}

func telegramCloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}

func telegramErrorStringPtr(err error) *string {
	if err == nil {
		return nil
	}

	return telegramStringPtr(err.Error())
}

func telegramCloneConfig(config *channels.ChannelPluginConfig) *channels.ChannelPluginConfig {
	if config == nil {
		return nil
	}

	cloned := *config
	cloned.Credentials = telegramCloneCredentials(config.Credentials)
	cloned.Config = telegramCloneConfigOptions(config.Config)
	return &cloned
}

func telegramCloneCredentials(credentials *channels.PluginCredentials) *channels.PluginCredentials {
	if credentials == nil {
		return nil
	}

	cloned := *credentials
	cloned.Token = telegramCloneStringPtr(credentials.Token)
	cloned.AppID = telegramCloneStringPtr(credentials.AppID)
	cloned.AppSecret = telegramCloneStringPtr(credentials.AppSecret)
	cloned.EncryptKey = telegramCloneStringPtr(credentials.EncryptKey)
	cloned.VerificationToken = telegramCloneStringPtr(credentials.VerificationToken)
	cloned.ClientID = telegramCloneStringPtr(credentials.ClientID)
	cloned.ClientSecret = telegramCloneStringPtr(credentials.ClientSecret)
	cloned.AccountID = telegramCloneStringPtr(credentials.AccountID)
	cloned.BotToken = telegramCloneStringPtr(credentials.BotToken)
	if credentials.Extra != nil {
		cloned.Extra = make(map[string]channels.PrimitiveValue, len(credentials.Extra))
		for key, value := range credentials.Extra {
			cloned.Extra[key] = value
		}
	}
	return &cloned
}

func telegramCloneConfigOptions(options *channels.PluginConfigOptions) *channels.PluginConfigOptions {
	if options == nil {
		return nil
	}

	cloned := *options
	if options.Mode != nil {
		mode := *options.Mode
		cloned.Mode = &mode
	}
	if options.WebhookURL != nil {
		webhookURL := *options.WebhookURL
		cloned.WebhookURL = &webhookURL
	}
	if options.RateLimit != nil {
		rateLimit := *options.RateLimit
		cloned.RateLimit = &rateLimit
	}
	if options.RequireMention != nil {
		requireMention := *options.RequireMention
		cloned.RequireMention = &requireMention
	}
	if options.Extra != nil {
		cloned.Extra = make(map[string]channels.PrimitiveValue, len(options.Extra))
		for key, value := range options.Extra {
			cloned.Extra[key] = value
		}
	}
	return &cloned
}
