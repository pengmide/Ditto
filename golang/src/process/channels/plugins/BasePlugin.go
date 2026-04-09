/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package plugins

import (
	"fmt"
	"log"
	"sync"

	channels "ditto-golang/src/process/channels"
)

// PluginMessageHandler mirrors the TS PluginMessageHandler type.
type PluginMessageHandler func(message channels.UnifiedIncomingMessage) error

// PluginConfirmHandler mirrors the TS PluginConfirmHandler type.
type PluginConfirmHandler func(userID string, platform string, callID string, value string) error

// BasePluginLifecycleHooks mirrors the TS abstract lifecycle hooks that each
// concrete platform plugin must implement.
type BasePluginLifecycleHooks interface {
	OnInitialize(config channels.ChannelPluginConfig) error
	OnStart() error
	OnStop() error
}

// BasePluginContract mirrors the TS abstract BasePlugin surface that concrete
// platform plugins must eventually satisfy.
type BasePluginContract interface {
	BasePluginLifecycleHooks
	SendMessage(chatID string, message channels.UnifiedOutgoingMessage) (string, error)
	EditMessage(chatID string, messageID string, message channels.UnifiedOutgoingMessage) error
	GetActiveUserCount() int
	GetBotInfo() *channels.BotInfo
}

// BasePlugin mirrors src/process/channels/plugins/BasePlugin.ts.
//
// TODO(refactor-go): Concrete plugin packages should embed this type and route
// their Initialize/Start/Stop wrappers through it instead of duplicating the
// lifecycle state machine in each plugin implementation.
type BasePlugin struct {
	mu sync.RWMutex

	pluginType     channels.PluginType
	status         channels.PluginStatus
	config         *channels.ChannelPluginConfig
	messageHandler PluginMessageHandler
	confirmHandler PluginConfirmHandler
	errorMessage   *string
}

// NewBasePlugin creates a new base plugin with the created status.
func NewBasePlugin(pluginType channels.PluginType) BasePlugin {
	return BasePlugin{
		pluginType: pluginType,
		status:     channels.PluginStatusCreated,
	}
}

// Type returns the plugin type identifier.
func (p *BasePlugin) Type() channels.PluginType {
	if p == nil {
		return ""
	}

	p.mu.RLock()
	pluginType := p.pluginType
	p.mu.RUnlock()
	return pluginType
}

// GetType is a compatibility alias for Type.
func (p *BasePlugin) GetType() channels.PluginType {
	return p.Type()
}

// Status returns the current plugin status.
func (p *BasePlugin) Status() channels.PluginStatus {
	if p == nil {
		return ""
	}

	p.mu.RLock()
	status := p.status
	p.mu.RUnlock()
	return status
}

// GetStatus is a compatibility alias for Status.
func (p *BasePlugin) GetStatus() channels.PluginStatus {
	return p.Status()
}

// Error returns the current error message, if any.
func (p *BasePlugin) Error() *string {
	if p == nil {
		return nil
	}

	p.mu.RLock()
	errorMessage := basePluginCloneStringPtr(p.errorMessage)
	p.mu.RUnlock()
	return errorMessage
}

// GetError is a compatibility alias for Error.
func (p *BasePlugin) GetError() *string {
	return p.Error()
}

// Config returns a snapshot of the current plugin configuration, if any.
func (p *BasePlugin) Config() *channels.ChannelPluginConfig {
	if p == nil {
		return nil
	}

	p.mu.RLock()
	config := basePluginCloneConfig(p.config)
	p.mu.RUnlock()
	return config
}

// GetConfig is a compatibility alias for Config.
func (p *BasePlugin) GetConfig() *channels.ChannelPluginConfig {
	return p.Config()
}

// MessageHandler returns the currently registered message handler, if any.
func (p *BasePlugin) MessageHandler() PluginMessageHandler {
	if p == nil {
		return nil
	}

	p.mu.RLock()
	handler := p.messageHandler
	p.mu.RUnlock()
	return handler
}

// GetMessageHandler is a compatibility alias for MessageHandler.
func (p *BasePlugin) GetMessageHandler() PluginMessageHandler {
	return p.MessageHandler()
}

// ConfirmHandler returns the currently registered confirmation handler, if any.
func (p *BasePlugin) ConfirmHandler() PluginConfirmHandler {
	if p == nil {
		return nil
	}

	p.mu.RLock()
	handler := p.confirmHandler
	p.mu.RUnlock()
	return handler
}

// GetConfirmHandler is a compatibility alias for ConfirmHandler.
func (p *BasePlugin) GetConfirmHandler() PluginConfirmHandler {
	return p.ConfirmHandler()
}

// SetStatus updates the plugin status and records an optional error message.
func (p *BasePlugin) SetStatus(status channels.PluginStatus, errorMessage *string) {
	if p == nil {
		return
	}

	p.mu.Lock()
	oldStatus := p.status
	p.status = status
	p.errorMessage = basePluginCloneStringPtr(errorMessage)
	pluginType := p.pluginType
	recordedError := basePluginCloneStringPtr(p.errorMessage)
	p.mu.Unlock()

	log.Printf(
		"[%sPlugin] Status: %s -> %s%s",
		pluginType,
		oldStatus,
		status,
		basePluginFormatErrorSuffix(recordedError),
	)
}

// SetError records an error message without changing the current status.
func (p *BasePlugin) SetError(errorMessage string) {
	if p == nil {
		return
	}

	p.mu.Lock()
	p.errorMessage = basePluginStringPtr(errorMessage)
	pluginType := p.pluginType
	p.mu.Unlock()

	log.Printf("[%sPlugin] Error: %s", pluginType, errorMessage)
}

// Initialize runs the shared initialization state machine.
func (p *BasePlugin) Initialize(hooks BasePluginLifecycleHooks, config channels.ChannelPluginConfig) error {
	if p == nil {
		return fmt.Errorf("BasePlugin receiver is nil")
	}

	p.SetStatus(channels.PluginStatusInitializing, nil)

	p.mu.Lock()
	p.config = basePluginCloneConfig(&config)
	p.mu.Unlock()

	if hooks == nil {
		err := fmt.Errorf("BasePlugin.Initialize requires lifecycle hooks")
		p.SetStatus(channels.PluginStatusError, basePluginErrorStringPtr(err))
		return err
	}

	if err := hooks.OnInitialize(config); err != nil {
		p.SetStatus(channels.PluginStatusError, basePluginErrorStringPtr(err))
		return err
	}

	p.SetStatus(channels.PluginStatusReady, nil)
	return nil
}

// Start runs the shared start state machine.
func (p *BasePlugin) Start(hooks BasePluginLifecycleHooks) error {
	if p == nil {
		return fmt.Errorf("BasePlugin receiver is nil")
	}

	status := p.Status()
	if status != channels.PluginStatusReady && status != channels.PluginStatusStopped {
		return fmt.Errorf("Cannot start plugin in status: %s", status)
	}

	p.SetStatus(channels.PluginStatusStarting, nil)

	if hooks == nil {
		err := fmt.Errorf("BasePlugin.Start requires lifecycle hooks")
		p.SetStatus(channels.PluginStatusError, basePluginErrorStringPtr(err))
		return err
	}

	if err := hooks.OnStart(); err != nil {
		p.SetStatus(channels.PluginStatusError, basePluginErrorStringPtr(err))
		return err
	}

	p.SetStatus(channels.PluginStatusRunning, nil)
	return nil
}

// Stop runs the shared stop state machine.
func (p *BasePlugin) Stop(hooks BasePluginLifecycleHooks) error {
	if p == nil {
		return fmt.Errorf("BasePlugin receiver is nil")
	}

	status := p.Status()
	if status != channels.PluginStatusRunning && status != channels.PluginStatusError {
		return nil
	}

	p.SetStatus(channels.PluginStatusStopping, nil)

	if hooks == nil {
		err := fmt.Errorf("BasePlugin.Stop requires lifecycle hooks")
		p.SetStatus(channels.PluginStatusError, basePluginErrorStringPtr(err))
		return err
	}

	if err := hooks.OnStop(); err != nil {
		p.SetStatus(channels.PluginStatusError, basePluginErrorStringPtr(err))
		return err
	}

	p.SetStatus(channels.PluginStatusStopped, nil)
	return nil
}

// OnMessage registers the incoming message handler.
func (p *BasePlugin) OnMessage(handler PluginMessageHandler) {
	if p == nil {
		return
	}

	p.mu.Lock()
	p.messageHandler = handler
	p.mu.Unlock()
}

// OnConfirm registers the tool confirmation handler.
func (p *BasePlugin) OnConfirm(handler PluginConfirmHandler) {
	if p == nil {
		return
	}

	p.mu.Lock()
	p.confirmHandler = handler
	p.mu.Unlock()
}

// EmitMessage forwards a unified incoming message to the registered handler.
func (p *BasePlugin) EmitMessage(message channels.UnifiedIncomingMessage) error {
	if p == nil {
		return fmt.Errorf("BasePlugin receiver is nil")
	}

	handler := p.MessageHandler()
	if handler != nil {
		return handler(message)
	}

	log.Printf("[%sPlugin] No message handler registered, dropping message", p.Type())
	return nil
}

func basePluginFormatErrorSuffix(errorMessage *string) string {
	if errorMessage == nil || *errorMessage == "" {
		return ""
	}

	return fmt.Sprintf(" (%s)", *errorMessage)
}

func basePluginStringPtr(value string) *string {
	return &value
}

func basePluginCloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}

func basePluginErrorStringPtr(err error) *string {
	if err == nil {
		return nil
	}

	return basePluginStringPtr(err.Error())
}

func basePluginCloneConfig(config *channels.ChannelPluginConfig) *channels.ChannelPluginConfig {
	if config == nil {
		return nil
	}

	cloned := *config
	cloned.Credentials = basePluginCloneCredentials(config.Credentials)
	cloned.Config = basePluginCloneConfigOptions(config.Config)
	cloned.LastConnected = basePluginCloneInt64Ptr(config.LastConnected)
	return &cloned
}

func basePluginCloneCredentials(credentials *channels.PluginCredentials) *channels.PluginCredentials {
	if credentials == nil {
		return nil
	}

	cloned := *credentials
	cloned.Token = basePluginCloneStringPtr(credentials.Token)
	cloned.AppID = basePluginCloneStringPtr(credentials.AppID)
	cloned.AppSecret = basePluginCloneStringPtr(credentials.AppSecret)
	cloned.EncryptKey = basePluginCloneStringPtr(credentials.EncryptKey)
	cloned.VerificationToken = basePluginCloneStringPtr(credentials.VerificationToken)
	cloned.ClientID = basePluginCloneStringPtr(credentials.ClientID)
	cloned.ClientSecret = basePluginCloneStringPtr(credentials.ClientSecret)
	cloned.AccountID = basePluginCloneStringPtr(credentials.AccountID)
	cloned.BotToken = basePluginCloneStringPtr(credentials.BotToken)
	cloned.Extra = basePluginClonePrimitiveMap(credentials.Extra)
	return &cloned
}

func basePluginCloneConfigOptions(options *channels.PluginConfigOptions) *channels.PluginConfigOptions {
	if options == nil {
		return nil
	}

	cloned := *options
	cloned.Mode = basePluginClonePluginModePtr(options.Mode)
	cloned.WebhookURL = basePluginCloneStringPtr(options.WebhookURL)
	cloned.RateLimit = basePluginCloneInt64Ptr(options.RateLimit)
	cloned.RequireMention = basePluginCloneBoolPtr(options.RequireMention)
	cloned.Extra = basePluginClonePrimitiveMap(options.Extra)
	return &cloned
}

func basePluginClonePluginModePtr(mode *channels.PluginMode) *channels.PluginMode {
	if mode == nil {
		return nil
	}

	cloned := *mode
	return &cloned
}

func basePluginCloneInt64Ptr(value *int64) *int64 {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}

func basePluginCloneBoolPtr(value *bool) *bool {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}

func basePluginClonePrimitiveMap(value map[string]channels.PrimitiveValue) map[string]channels.PrimitiveValue {
	if value == nil {
		return nil
	}

	cloned := make(map[string]channels.PrimitiveValue, len(value))
	for key, item := range value {
		cloned[key] = item
	}

	return cloned
}
