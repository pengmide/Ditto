/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package core

import (
	"encoding/json"
	"fmt"
	"log"
	"reflect"
	"strings"
	"sync"
	"time"

	commonconfig "ditto-golang/src/common/config"
	channels "ditto-golang/src/process/channels"
	actions "ditto-golang/src/process/channels/actions"
	agent "ditto-golang/src/process/channels/agent"
	gateway "ditto-golang/src/process/channels/gateway"
	channelpairing "ditto-golang/src/process/channels/pairing"
	dingtalk "ditto-golang/src/process/channels/plugins/dingtalk"
	lark "ditto-golang/src/process/channels/plugins/lark"
	telegram "ditto-golang/src/process/channels/plugins/telegram"
	weixin "ditto-golang/src/process/channels/plugins/weixin"
	processextensions "ditto-golang/src/process/extensions"
	database "ditto-golang/src/process/services/database"
)

type ChannelManagerOperationResult struct {
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

type ChannelManagerTestPluginResult struct {
	Success     bool    `json:"success"`
	BotUsername *string `json:"botUsername,omitempty"`
	Error       *string `json:"error,omitempty"`
}

type ChannelManagerTestPluginConfig struct {
	AppID     *string `json:"appId,omitempty"`
	AppSecret *string `json:"appSecret,omitempty"`
}

type ChannelManagerAgentSelection struct {
	Backend       string  `json:"backend"`
	CustomAgentID *string `json:"customAgentId,omitempty"`
	Name          *string `json:"name,omitempty"`
}

type channelManagerExtensionField struct {
	Key string `json:"key"`
}

type channelManagerExtensionPluginMeta struct {
	Name             *string                        `json:"name,omitempty"`
	CredentialFields []channelManagerExtensionField `json:"credentialFields,omitempty"`
	ConfigFields     []channelManagerExtensionField `json:"configFields,omitempty"`
}

// ChannelManager mirrors src/process/channels/core/ChannelManager.ts.
//
// TODO(refactor-go): Replace the explicit TODO call sites in this file with the
// direct Go mirrors of the following TS files once those packages expose stable
// exports and no longer contain empty placeholders:
//   - src/process/services/database/index.ts
//   - src/process/extensions/ExtensionRegistry.ts
//   - src/process/channels/gateway/PluginManager.ts
//   - src/process/channels/gateway/ActionExecutor.ts
//   - src/process/channels/pairing/PairingService.ts
//   - src/process/channels/plugins/{telegram,lark,dingtalk,weixin}/*.ts
//   - src/process/channels/actions/SystemActions.ts (without reintroducing the
//     existing Go import cycle noted in actions/SystemActions.go)
type ChannelManager struct {
	initialized    bool
	pluginManager  any
	sessionManager any
	pairingService any
	actionExecutor any
}

var (
	channelManagerInstance   *ChannelManager
	channelManagerInstanceMu sync.Mutex

	channelManagerNewPairingServiceFunc = func() (any, error) {
		return channelpairing.GetPairingService(), nil
	}
	channelManagerNewSessionManagerFunc = func() (any, error) {
		return NewSessionManager()
	}
	channelManagerNewPluginManagerFunc = func(sessionManager any) (any, error) {
		return gateway.NewPluginManager(sessionManager)
	}
	channelManagerNewActionExecutorFunc = func(pluginManager any, sessionManager any, pairingService any) (any, error) {
		return gateway.NewActionExecutor(pluginManager, sessionManager, pairingService)
	}
	channelManagerGetDatabaseFunc = func() (any, error) {
		return database.GetDatabase()
	}
	channelManagerGetExtensionRegistryFunc = func() any {
		return processextensions.GetInstance()
	}
)

func init() {
	actions.RegisterSystemActionsChannelManagerGetter(func() any {
		return GetChannelManager()
	})
}

func GetChannelManager() *ChannelManager {
	channelManagerInstanceMu.Lock()
	defer channelManagerInstanceMu.Unlock()

	if channelManagerInstance == nil {
		channelManagerInstance = newChannelManager()
	}

	return channelManagerInstance
}

func newChannelManager() *ChannelManager {
	manager := &ChannelManager{}
	manager.registerBuiltinPlugins()
	return manager
}

func (manager *ChannelManager) Initialize() error {
	if manager == nil {
		return channelManagerTodo("ChannelManager receiver is nil")
	}

	if manager.initialized {
		return nil
	}

	log.Printf("[ChannelManager] Initializing...")

	manager.registerExtensionChannelPlugins()

	pairingService, err := channelManagerNewPairingService()
	if err != nil {
		log.Printf("[ChannelManager] Initialization failed: %v", err)
		return err
	}

	sessionManager, err := channelManagerNewSessionManager()
	if err != nil {
		log.Printf("[ChannelManager] Initialization failed: %v", err)
		return err
	}

	if err := channelManagerAwaitReady(sessionManager); err != nil {
		log.Printf("[ChannelManager] Initialization failed: %v", err)
		return err
	}

	pluginManager, err := channelManagerNewPluginManager(sessionManager)
	if err != nil {
		log.Printf("[ChannelManager] Initialization failed: %v", err)
		return err
	}

	actionExecutor, err := channelManagerNewActionExecutor(pluginManager, sessionManager, pairingService)
	if err != nil {
		log.Printf("[ChannelManager] Initialization failed: %v", err)
		return err
	}

	manager.pluginManager = pluginManager
	manager.sessionManager = sessionManager
	manager.pairingService = pairingService
	manager.actionExecutor = actionExecutor

	messageHandler, err := channelManagerCallMethod(actionExecutor, "GetMessageHandler")
	if err != nil {
		log.Printf("[ChannelManager] Initialization failed: %v", err)
		return err
	}

	if _, err := channelManagerCallMethod(pluginManager, "SetMessageHandler", messageHandler); err != nil {
		log.Printf("[ChannelManager] Initialization failed: %v", err)
		return err
	}

	confirmHandler := func(userID string, platform string, callID string, value string) {
		db, err := channelManagerSafeGetDatabase()
		if err != nil {
			log.Printf("[ChannelManager] Tool confirmation failed: %v", err)
			return
		}

		userResult, err := channelManagerCallMethod(
			db,
			"GetChannelUserByPlatform",
			userID,
			channels.PluginType(platform),
		)
		if err != nil {
			log.Printf("[ChannelManager] Tool confirmation failed: %v", err)
			return
		}

		userData := channelManagerResultData(userResult)
		if channelManagerIsNil(userData) {
			log.Printf("[ChannelManager] User not found: %s@%s", userID, platform)
			return
		}

		channelUser, ok := channelManagerDecodeJSONValue[channels.ChannelUser](userData)
		if !ok || channelUser.ID == "" {
			log.Printf("[ChannelManager] User not found: %s@%s", userID, platform)
			return
		}

		session, err := channelManagerCallMethod(manager.sessionManager, "GetSession", channelUser.ID)
		if err != nil {
			log.Printf("[ChannelManager] Tool confirmation failed: %v", err)
			return
		}

		conversationID := channelManagerLookupString(session, "conversationId", "ConversationID")
		if conversationID == "" {
			log.Printf("[ChannelManager] Session not found for user: %s", channelUser.ID)
			return
		}

		if err := agent.GetChannelMessageService().Confirm(conversationID, callID, value); err != nil {
			log.Printf("[ChannelManager] Tool confirmation failed: %v", err)
		}
	}

	if _, err := channelManagerCallMethod(pluginManager, "SetConfirmHandler", confirmHandler); err != nil {
		log.Printf("[ChannelManager] Initialization failed: %v", err)
		return err
	}

	if err := manager.loadEnabledPlugins(); err != nil {
		log.Printf("[ChannelManager] Initialization failed: %v", err)
		return err
	}

	manager.initialized = true
	log.Printf("[ChannelManager] Initialized successfully")
	return nil
}

func (manager *ChannelManager) Shutdown() error {
	if manager == nil || !manager.initialized {
		return nil
	}

	log.Printf("[ChannelManager] Shutting down...")

	if !channelManagerIsNil(manager.pluginManager) {
		if _, err := channelManagerCallMethod(manager.pluginManager, "StopAll"); err != nil {
			log.Printf("[ChannelManager] Shutdown error: %v", err)
		}
	}

	if !channelManagerIsNil(manager.pairingService) {
		if _, err := channelManagerCallMethod(manager.pairingService, "Stop"); err != nil {
			log.Printf("[ChannelManager] Shutdown error: %v", err)
		}
	}

	if err := agent.GetChannelMessageService().Shutdown(); err != nil {
		log.Printf("[ChannelManager] Shutdown error: %v", err)
	}

	manager.pluginManager = nil
	manager.sessionManager = nil
	manager.pairingService = nil
	manager.actionExecutor = nil
	manager.initialized = false

	log.Printf("[ChannelManager] Shutdown complete")
	return nil
}

func (manager *ChannelManager) IsInitialized() bool {
	if manager == nil {
		return false
	}

	return manager.initialized
}

func (manager *ChannelManager) EnablePlugin(
	pluginID string,
	config map[string]any,
) ChannelManagerOperationResult {
	if manager == nil || !manager.initialized || channelManagerIsNil(manager.pluginManager) {
		log.Printf("[ChannelManager] Cannot enable plugin: manager not initialized")
		return channelManagerOperationError("Assistant manager not initialized")
	}

	db, err := channelManagerSafeGetDatabase()
	if err != nil {
		return channelManagerOperationError(err.Error())
	}

	existingResult, err := channelManagerCallMethod(db, "GetChannelPlugin", pluginID)
	if err != nil {
		return channelManagerOperationError(err.Error())
	}

	existing, _ := channelManagerDecodeJSONValue[channels.ChannelPluginConfig](channelManagerResultData(existingResult))
	now := time.Now().UnixMilli()
	pluginType := manager.getPluginTypeFromID(pluginID)

	credentials := channelManagerClonePluginCredentials(existing.Credentials)
	pluginRuntimeConfig := channelManagerClonePluginConfigOptions(existing.Config)

	switch pluginType {
	case channels.PluginTypeTelegram:
		if token, ok := channelManagerStringFromMap(config, "token"); ok && token != "" {
			credentials = channelManagerEnsurePluginCredentials(credentials)
			credentials.Token = channelManagerStringPtr(token)
		}
	case channels.PluginTypeLark:
		appID, hasAppID := channelManagerStringFromMap(config, "appId")
		appSecret, hasAppSecret := channelManagerStringFromMap(config, "appSecret")
		encryptKey, hasEncryptKey := channelManagerStringFromMap(config, "encryptKey")
		verificationToken, hasVerificationToken := channelManagerStringFromMap(config, "verificationToken")
		if hasAppID && hasAppSecret && appID != "" && appSecret != "" {
			credentials = channelManagerEnsurePluginCredentials(credentials)
			credentials.AppID = channelManagerStringPtr(appID)
			credentials.AppSecret = channelManagerStringPtr(appSecret)
			if hasEncryptKey {
				credentials.EncryptKey = channelManagerStringPtr(encryptKey)
			}
			if hasVerificationToken {
				credentials.VerificationToken = channelManagerStringPtr(verificationToken)
			}
		}
	case channels.PluginTypeDingTalk:
		clientID, hasClientID := channelManagerStringFromMap(config, "clientId")
		clientSecret, hasClientSecret := channelManagerStringFromMap(config, "clientSecret")
		if hasClientID && hasClientSecret && clientID != "" && clientSecret != "" {
			credentials = channelManagerEnsurePluginCredentials(credentials)
			credentials.ClientID = channelManagerStringPtr(clientID)
			credentials.ClientSecret = channelManagerStringPtr(clientSecret)
		}
	case channels.PluginTypeWeixin:
		accountID, hasAccountID := channelManagerStringFromMap(config, "accountId")
		botToken, hasBotToken := channelManagerStringFromMap(config, "botToken")
		if hasAccountID && hasBotToken && accountID != "" && botToken != "" {
			credentials = channelManagerEnsurePluginCredentials(credentials)
			credentials.AccountID = channelManagerStringPtr(accountID)
			credentials.BotToken = channelManagerStringPtr(botToken)
		}
	default:
		registry, _ := channelManagerSafeGetExtensionRegistry()
		meta := channelManagerExtensionPluginMeta{}
		if !channelManagerIsNil(registry) {
			if rawMeta, metaErr := channelManagerCallMethod(registry, "GetChannelPluginMeta", pluginType); metaErr == nil {
				decodedMeta, ok := channelManagerDecodeJSONValue[channelManagerExtensionPluginMeta](rawMeta)
				if ok {
					meta = decodedMeta
				}
			}
		}

		credentials = channelManagerEnsurePluginCredentials(credentials)
		pluginRuntimeConfig = channelManagerEnsurePluginConfigOptions(pluginRuntimeConfig)

		credentialKeys := channelManagerFieldKeySet(meta.CredentialFields)
		configKeys := channelManagerFieldKeySet(meta.ConfigFields)

		for key, value := range config {
			if !channelManagerIsPrimitiveValue(value) {
				continue
			}

			if len(credentialKeys) == 0 && len(configKeys) == 0 {
				if _, ok := value.(string); ok {
					channelManagerEnsureCredentialExtra(credentials)[key] = value
				} else {
					channelManagerEnsureConfigExtra(pluginRuntimeConfig)[key] = value
				}
				continue
			}

			if credentialKeys[key] {
				channelManagerEnsureCredentialExtra(credentials)[key] = value
				continue
			}

			if configKeys[key] {
				channelManagerEnsureConfigExtra(pluginRuntimeConfig)[key] = value
				continue
			}

			channelManagerEnsureConfigExtra(pluginRuntimeConfig)[key] = value
		}
	}

	pluginConfig := channels.ChannelPluginConfig{
		ID:          pluginID,
		Type:        pluginType,
		Name:        channelManagerFirstNonEmpty(existing.Name, manager.getPluginNameFromID(pluginID)),
		Enabled:     true,
		Credentials: channelManagerNormalizePluginCredentials(credentials),
		Config:      channelManagerNormalizePluginConfigOptions(pluginRuntimeConfig),
		Status:      channels.PluginStatusCreated,
		CreatedAt:   channelManagerCoalesceInt64(existing.CreatedAt, now),
		UpdatedAt:   now,
	}

	saveResult, err := channelManagerCallMethod(db, "UpsertChannelPlugin", pluginConfig)
	if err != nil {
		return channelManagerOperationError(err.Error())
	}
	if !channelManagerResultSuccess(saveResult) {
		return channelManagerOperationError(channelManagerResultErrorMessage(saveResult, "Failed to save plugin configuration"))
	}

	if err := manager.startPlugin(pluginConfig); err != nil {
		return channelManagerOperationError(err.Error())
	}

	return channelManagerOperationSuccess()
}

func (manager *ChannelManager) DisablePlugin(pluginID string) ChannelManagerOperationResult {
	db, err := channelManagerSafeGetDatabase()
	if err != nil {
		return channelManagerOperationError(err.Error())
	}

	if !channelManagerIsNil(manager.pluginManager) {
		if _, err := channelManagerCallMethod(manager.pluginManager, "StopPlugin", pluginID); err != nil {
			return channelManagerOperationError(err.Error())
		}
	}

	existingResult, err := channelManagerCallMethod(db, "GetChannelPlugin", pluginID)
	if err != nil {
		return channelManagerOperationError(err.Error())
	}

	existing, ok := channelManagerDecodeJSONValue[channels.ChannelPluginConfig](channelManagerResultData(existingResult))
	if ok && existing.ID != "" {
		existing.Enabled = false
		existing.Status = channels.PluginStatusStopped
		existing.UpdatedAt = time.Now().UnixMilli()
		if _, err := channelManagerCallMethod(db, "UpsertChannelPlugin", existing); err != nil {
			return channelManagerOperationError(err.Error())
		}
	}

	return channelManagerOperationSuccess()
}

func (manager *ChannelManager) TestPlugin(
	pluginID string,
	token string,
	extraConfig *ChannelManagerTestPluginConfig,
) ChannelManagerTestPluginResult {
	pluginType := manager.getPluginTypeFromID(pluginID)

	switch pluginType {
	case channels.PluginTypeTelegram:
		result, err := channelManagerTestTelegramConnection(token)
		if err != nil {
			return channelManagerTestPluginError(err.Error())
		}
		return channelManagerDecodeTestPluginResult(result)
	case channels.PluginTypeLark:
		if extraConfig == nil || !channelManagerIsNonEmptyStringPtr(extraConfig.AppID) || !channelManagerIsNonEmptyStringPtr(extraConfig.AppSecret) {
			return channelManagerTestPluginError("App ID and App Secret are required for Lark")
		}
		result, err := channelManagerTestLarkConnection(*extraConfig.AppID, *extraConfig.AppSecret)
		if err != nil {
			return channelManagerTestPluginError(err.Error())
		}
		return channelManagerDecodeTestPluginResult(result)
	case channels.PluginTypeDingTalk:
		if extraConfig == nil || !channelManagerIsNonEmptyStringPtr(extraConfig.AppID) || !channelManagerIsNonEmptyStringPtr(extraConfig.AppSecret) {
			return channelManagerTestPluginError("Client ID and Client Secret are required for DingTalk")
		}
		result, err := channelManagerTestDingTalkConnection(*extraConfig.AppID, *extraConfig.AppSecret)
		if err != nil {
			return channelManagerTestPluginError(err.Error())
		}
		return channelManagerDecodeTestPluginResult(result)
	default:
		return ChannelManagerTestPluginResult{Success: true}
	}
}

func (manager *ChannelManager) SyncChannelSettings(
	platform channels.ChannelPlatform,
	agentSelection ChannelManagerAgentSelection,
	model *commonconfig.ProviderModelSelection,
) ChannelManagerOperationResult {
	if manager == nil || !manager.initialized || channelManagerIsNil(manager.sessionManager) {
		return channelManagerOperationError("Channel manager not initialized")
	}

	resolution := channels.ResolveChannelConvType(agentSelection.Backend)

	if resolution.ConvType == string(channels.ChannelAgentTypeGemini) &&
		model != nil &&
		model.ID != "" &&
		model.UseModel != "" {
		if channels.IsBuiltinChannelPlatform(string(platform)) {
			fullModel, err := channelManagerGetChannelDefaultModel(channels.PluginType(platform))
			if err != nil {
				log.Printf("[ChannelManager] syncChannelSettings failed: %v", err)
				return channelManagerOperationError(err.Error())
			}

			db, err := channelManagerSafeGetDatabase()
			if err != nil {
				log.Printf("[ChannelManager] syncChannelSettings failed: %v", err)
				return channelManagerOperationError(err.Error())
			}

			result, err := channelManagerCallMethod(
				db,
				"UpdateChannelConversationModel",
				channels.PluginType(platform),
				string(channels.ChannelAgentTypeGemini),
				fullModel,
			)
			if err != nil {
				log.Printf("[ChannelManager] syncChannelSettings failed: %v", err)
				return channelManagerOperationError(err.Error())
			}

			if channelManagerResultSuccess(result) {
				updatedCount := channelManagerLookupInt64(channelManagerResultData(result), "data", "Data")
				if updatedCount == 0 {
					updatedCount = channelManagerInt64Value(channelManagerResultData(result))
				}
				log.Printf(
					"[ChannelManager] Updated %d gemini conversation(s) for %s",
					updatedCount,
					platform,
				)
			}
		} else {
			log.Printf("[ChannelManager] Skip conversation model sync for extension platform: %s", platform)
		}
	}

	clearedResult, err := channelManagerCallMethod(manager.sessionManager, "ClearAllSessions")
	if err != nil {
		log.Printf("[ChannelManager] syncChannelSettings failed: %v", err)
		return channelManagerOperationError(err.Error())
	}

	cleared := channelManagerIntValue(clearedResult)
	log.Printf(
		"[ChannelManager] syncChannelSettings: platform=%s, type=%s, cleared=%d",
		platform,
		resolution.ConvType,
		cleared,
	)

	return channelManagerOperationSuccess()
}

func (manager *ChannelManager) CleanupConversation(conversationID string) bool {
	if manager == nil || !manager.initialized {
		log.Printf("[ChannelManager] Not initialized, skipping cleanup")
		return false
	}

	cleanedUp := false

	if channelManagerIsNil(manager.sessionManager) {
		return false
	}

	clearedSession, err := channelManagerCallMethod(manager.sessionManager, "ClearSessionByConversationId", conversationID)
	if err != nil {
		log.Printf("[ChannelManager] Failed to clear session by conversation id: %v", err)
		return false
	}

	if !channelManagerIsNil(clearedSession) {
		cleanedUp = true
		sessionID := channelManagerLookupString(clearedSession, "id", "ID")
		if sessionID != "" {
			if err := agent.GetChannelMessageService().ClearContext(sessionID); err != nil {
				log.Printf("[ChannelManager] Failed to clear Gemini context: %v", err)
			}
		}
	}

	return cleanedUp
}

func (manager *ChannelManager) GetPluginManager() any {
	if manager == nil {
		return nil
	}

	return manager.pluginManager
}

func (manager *ChannelManager) GetSessionManager() any {
	if manager == nil {
		return nil
	}

	return manager.sessionManager
}

func (manager *ChannelManager) GetPairingService() any {
	if manager == nil {
		return nil
	}

	return manager.pairingService
}

func (manager *ChannelManager) GetActionExecutor() any {
	if manager == nil {
		return nil
	}

	return manager.actionExecutor
}

func (manager *ChannelManager) registerBuiltinPlugins() {
	for _, pluginType := range []channels.PluginType{
		channels.PluginTypeTelegram,
		channels.PluginTypeLark,
		channels.PluginTypeDingTalk,
		channels.PluginTypeWeixin,
	} {
		if err := channelManagerTryRegisterBuiltinPlugin(pluginType); err != nil {
			log.Printf("[ChannelManager] %v", err)
		}
	}
}

func (manager *ChannelManager) loadEnabledPlugins() error {
	db, err := channelManagerSafeGetDatabase()
	if err != nil {
		return err
	}

	result, err := channelManagerCallMethod(db, "GetChannelPlugins")
	if err != nil {
		return err
	}

	if !channelManagerResultSuccess(result) || channelManagerIsNil(channelManagerResultData(result)) {
		log.Printf("[ChannelManager] Failed to load plugins: %s", channelManagerResultErrorMessage(result, "unknown error"))
		return nil
	}

	plugins, ok := channelManagerDecodeJSONValue[[]channels.ChannelPluginConfig](channelManagerResultData(result))
	if !ok {
		return nil
	}

	builtinStartableTypes := map[channels.PluginType]bool{
		channels.PluginTypeTelegram: true,
		channels.PluginTypeLark:     true,
		channels.PluginTypeDingTalk: true,
		channels.PluginTypeWeixin:   true,
	}

	extensionRegistry, _ := channelManagerSafeGetExtensionRegistry()

	for _, plugin := range plugins {
		if !plugin.Enabled {
			continue
		}

		isBuiltinStartable := builtinStartableTypes[plugin.Type]
		hasExtensionPlugin := false
		if !channelManagerIsNil(extensionRegistry) {
			meta, metaErr := channelManagerCallMethod(extensionRegistry, "GetChannelPluginMeta", plugin.Type)
			hasExtensionPlugin = metaErr == nil && !channelManagerIsNil(meta)
		}

		canStartInCurrentRuntime := isBuiltinStartable || hasExtensionPlugin
		if !canStartInCurrentRuntime {
			log.Printf(
				"[ChannelManager] Auto-disabling stale plugin %s (type=%s) because it is not available in current runtime",
				plugin.ID,
				plugin.Type,
			)
			nextConfig := plugin
			nextConfig.Enabled = false
			nextConfig.Status = channels.PluginStatusStopped
			nextConfig.UpdatedAt = time.Now().UnixMilli()
			_, _ = channelManagerCallMethod(db, "UpsertChannelPlugin", nextConfig)
			continue
		}

		if err := manager.startPlugin(plugin); err != nil {
			log.Printf("[ChannelManager] Failed to start plugin %s: %v", plugin.ID, err)
			_, _ = channelManagerCallMethod(db, "UpdateChannelPluginStatus", plugin.ID, channels.PluginStatusError)
		}
	}

	return nil
}

func (manager *ChannelManager) startPlugin(config channels.ChannelPluginConfig) error {
	if channelManagerIsNil(manager.pluginManager) {
		return fmt.Errorf("PluginManager not initialized")
	}

	_, err := channelManagerCallMethod(manager.pluginManager, "StartPlugin", config)
	return err
}

func (manager *ChannelManager) getPluginTypeFromID(pluginID string) channels.PluginType {
	switch {
	case strings.HasPrefix(pluginID, "telegram"):
		return channels.PluginTypeTelegram
	case strings.HasPrefix(pluginID, "slack"):
		return channels.PluginTypeSlack
	case strings.HasPrefix(pluginID, "discord"):
		return channels.PluginTypeDiscord
	case strings.HasPrefix(pluginID, "lark"):
		return channels.PluginTypeLark
	case strings.HasPrefix(pluginID, "dingtalk"):
		return channels.PluginTypeDingTalk
	case strings.HasPrefix(pluginID, "weixin"):
		return channels.PluginTypeWeixin
	default:
		return channels.PluginType(pluginID)
	}
}

func (manager *ChannelManager) getPluginNameFromID(pluginID string) string {
	registry, err := channelManagerSafeGetExtensionRegistry()
	if err == nil && !channelManagerIsNil(registry) {
		meta, metaErr := channelManagerCallMethod(registry, "GetChannelPluginMeta", pluginID)
		if metaErr == nil && !channelManagerIsNil(meta) {
			if name := channelManagerLookupString(meta, "name", "Name"); name != "" {
				return name
			}
		}
	}

	pluginType := string(manager.getPluginTypeFromID(pluginID))
	if pluginType == "" {
		pluginType = pluginID
	}

	if pluginType == "" {
		return "Bot"
	}

	return strings.ToUpper(pluginType[:1]) + pluginType[1:] + " Bot"
}

func (manager *ChannelManager) registerExtensionChannelPlugins() {
	registry, err := channelManagerSafeGetExtensionRegistry()
	if err != nil {
		log.Printf("[ChannelManager] Failed to register extension channel plugins: %v", err)
		return
	}

	extPlugins, err := channelManagerCallMethod(registry, "GetChannelPlugins")
	if err != nil {
		log.Printf("[ChannelManager] Failed to register extension channel plugins: %v", err)
		return
	}

	entries := channelManagerMapEntries(extPlugins)
	if len(entries) == 0 {
		return
	}

	for _, entry := range entries {
		constructor := channelManagerLookupValue(entry.Value, "constructor", "Constructor")
		if channelManagerIsNil(constructor) {
			continue
		}

		if err := channelManagerTryRegisterPlugin(channels.PluginType(entry.Key), constructor); err != nil {
			log.Printf("[ChannelManager] Failed to register extension channel plugins: %v", err)
			continue
		}

		log.Printf("[ChannelManager] Registered extension channel plugin: %s", entry.Key)
	}
}

func channelManagerTryRegisterBuiltinPlugin(pluginType channels.PluginType) error {
	switch pluginType {
	case channels.PluginTypeTelegram:
		gateway.RegisterPlugin(pluginType, func() any { return telegram.NewTelegramPlugin() })
	case channels.PluginTypeLark:
		gateway.RegisterPlugin(pluginType, func() any { return lark.NewLarkPlugin() })
	case channels.PluginTypeDingTalk:
		gateway.RegisterPlugin(pluginType, func() any { return dingtalk.NewDingTalkPlugin() })
	case channels.PluginTypeWeixin:
		gateway.RegisterPlugin(pluginType, func() any { return weixin.NewWeixinPlugin() })
	default:
		return channelManagerTodo("unsupported builtin plugin type %q", pluginType)
	}

	return nil
}

func channelManagerTryRegisterPlugin(pluginType channels.PluginType, constructor any) error {
	constructorValue := reflect.ValueOf(constructor)
	if !constructorValue.IsValid() || constructorValue.Kind() != reflect.Func {
		return channelManagerTodo("channel plugin constructor for %q is not callable", pluginType)
	}
	if constructorValue.Type().NumIn() != 0 || constructorValue.Type().NumOut() == 0 {
		return channelManagerTodo("channel plugin constructor for %q has unsupported signature", pluginType)
	}

	gateway.RegisterPlugin(pluginType, func() any {
		results := constructorValue.Call(nil)
		if len(results) == 0 {
			return nil
		}
		return results[0].Interface()
	})

	return nil
}

func channelManagerNewPairingService() (any, error) {
	return channelManagerNewPairingServiceFunc()
}

func channelManagerNewSessionManager() (any, error) {
	return channelManagerNewSessionManagerFunc()
}

func channelManagerAwaitReady(target any) error {
	if channelManagerIsNil(target) {
		return nil
	}

	if readyValue := channelManagerLookupValue(target, "Ready", "ready"); !channelManagerIsNil(readyValue) {
		if err, handled := channelManagerAwaitReadyValue(readyValue); handled {
			return err
		}
	}

	if readyValue, err := channelManagerCallMethod(target, "AwaitReady"); err == nil {
		if waitErr, handled := channelManagerAwaitReadyValue(readyValue); handled {
			return waitErr
		}
		return nil
	}

	if readyValue, err := channelManagerCallMethod(target, "Ready"); err == nil {
		if waitErr, handled := channelManagerAwaitReadyValue(readyValue); handled {
			return waitErr
		}
		return nil
	}

	return nil
}

func channelManagerAwaitReadyValue(value any) (error, bool) {
	if channelManagerIsNil(value) {
		return nil, false
	}

	errorType := reflect.TypeOf((*error)(nil)).Elem()

	if err, ok := value.(error); ok {
		return err, true
	}

	current := reflect.ValueOf(value)
	for current.IsValid() && (current.Kind() == reflect.Pointer || current.Kind() == reflect.Interface) {
		if current.IsNil() {
			return nil, false
		}
		current = current.Elem()
	}

	if !current.IsValid() {
		return nil, false
	}

	if current.Kind() == reflect.Func && current.Type().NumIn() == 0 {
		results := current.Call(nil)
		if len(results) == 0 {
			return nil, true
		}
		if len(results) == 1 {
			return channelManagerAwaitReadyReflectResult(results[0])
		}

		last := results[len(results)-1]
		if last.IsValid() && last.Type().Implements(errorType) {
			if !last.IsNil() {
				return last.Interface().(error), true
			}
			return channelManagerAwaitReadyReflectResult(results[0])
		}

		return channelManagerAwaitReadyReflectResult(results[0])
	}

	return channelManagerAwaitReadyReflectResult(current)
}

func channelManagerAwaitReadyReflectResult(value reflect.Value) (error, bool) {
	if !value.IsValid() {
		return nil, false
	}

	errorType := reflect.TypeOf((*error)(nil)).Elem()
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			if value.Type().Implements(errorType) {
				return nil, true
			}
			return nil, false
		}
		if value.Type().Implements(errorType) {
			return value.Interface().(error), true
		}
		value = value.Elem()
	}

	if !value.IsValid() {
		return nil, false
	}

	if value.Type().Implements(errorType) {
		return value.Interface().(error), true
	}

	if value.Kind() != reflect.Chan {
		return nil, false
	}
	if value.Type().ChanDir()&reflect.RecvDir == 0 {
		return nil, false
	}

	received, ok := value.Recv()
	if !ok || !received.IsValid() {
		return nil, true
	}

	if received.Type().Implements(errorType) {
		if received.IsNil() {
			return nil, true
		}
		return received.Interface().(error), true
	}

	return nil, true
}

func channelManagerNewPluginManager(sessionManager any) (any, error) {
	return channelManagerNewPluginManagerFunc(sessionManager)
}

func channelManagerNewActionExecutor(pluginManager any, sessionManager any, pairingService any) (any, error) {
	return channelManagerNewActionExecutorFunc(pluginManager, sessionManager, pairingService)
}

func channelManagerGetChannelDefaultModel(platform channels.PluginType) (commonconfig.TProviderWithModel, error) {
	return actions.GetChannelDefaultModel(platform), nil
}

func channelManagerTestTelegramConnection(token string) (any, error) {
	return telegram.TestConnection(token)
}

func channelManagerTestLarkConnection(appID string, appSecret string) (any, error) {
	return lark.TestConnection(appID, appSecret)
}

func channelManagerTestDingTalkConnection(clientID string, clientSecret string) (any, error) {
	return dingtalk.TestConnection(clientID, clientSecret)
}

func channelManagerSafeGetDatabase() (_ any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = channelManagerRecoveredError(recovered)
		}
	}()

	database := channelManagerGetDatabase()
	if channelManagerIsNil(database) {
		return nil, channelManagerTodo("process/services/database/export.GetDatabase() returned <nil>")
	}

	return database, nil
}

func channelManagerGetDatabase() any {
	currentDatabase, err := channelManagerGetDatabaseFunc()
	if err != nil {
		panic(err)
	}

	return currentDatabase
}

func channelManagerSafeGetExtensionRegistry() (_ any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = channelManagerRecoveredError(recovered)
		}
	}()

	registry := channelManagerGetExtensionRegistry()
	if channelManagerIsNil(registry) {
		return nil, channelManagerTodo("process/extensions.ExtensionRegistry.getInstance() returned <nil>")
	}

	return registry, nil
}

func channelManagerGetExtensionRegistry() any {
	return channelManagerGetExtensionRegistryFunc()
}

func channelManagerOperationSuccess() ChannelManagerOperationResult {
	return ChannelManagerOperationResult{Success: true}
}

func channelManagerOperationError(message string) ChannelManagerOperationResult {
	return ChannelManagerOperationResult{
		Success: false,
		Error:   channelManagerOptionalStringPtr(message),
	}
}

func channelManagerTestPluginError(message string) ChannelManagerTestPluginResult {
	return ChannelManagerTestPluginResult{
		Success: false,
		Error:   channelManagerOptionalStringPtr(message),
	}
}

func channelManagerDecodeTestPluginResult(raw any) ChannelManagerTestPluginResult {
	result := ChannelManagerTestPluginResult{
		Success: channelManagerLookupBool(raw, "success", "Success"),
		Error:   channelManagerOptionalStringPtr(channelManagerLookupString(raw, "error", "Error")),
	}

	if result.Error == nil {
		result.BotUsername = channelManagerOptionalStringPtr(channelManagerLookupString(raw, "botUsername", "BotUsername"))
		if result.BotUsername == nil {
			if botInfo := channelManagerLookupValue(raw, "botInfo", "BotInfo"); !channelManagerIsNil(botInfo) {
				username := channelManagerLookupString(botInfo, "username", "Username", "name", "Name")
				result.BotUsername = channelManagerOptionalStringPtr(username)
			}
		}
	}

	return result
}

func channelManagerClonePluginCredentials(value *channels.PluginCredentials) *channels.PluginCredentials {
	if value == nil {
		return nil
	}

	clone := *value
	if value.Extra != nil {
		clone.Extra = make(map[string]channels.PrimitiveValue, len(value.Extra))
		for key, item := range value.Extra {
			clone.Extra[key] = item
		}
	}

	return &clone
}

func channelManagerEnsurePluginCredentials(value *channels.PluginCredentials) *channels.PluginCredentials {
	if value != nil {
		return value
	}

	return &channels.PluginCredentials{}
}

func channelManagerEnsureCredentialExtra(value *channels.PluginCredentials) map[string]channels.PrimitiveValue {
	value = channelManagerEnsurePluginCredentials(value)
	if value.Extra == nil {
		value.Extra = make(map[string]channels.PrimitiveValue)
	}

	return value.Extra
}

func channelManagerNormalizePluginCredentials(value *channels.PluginCredentials) *channels.PluginCredentials {
	if value == nil {
		return nil
	}

	if value.Token == nil &&
		value.AppID == nil &&
		value.AppSecret == nil &&
		value.EncryptKey == nil &&
		value.VerificationToken == nil &&
		value.ClientID == nil &&
		value.ClientSecret == nil &&
		value.AccountID == nil &&
		value.BotToken == nil &&
		len(value.Extra) == 0 {
		return nil
	}

	return value
}

func channelManagerClonePluginConfigOptions(value *channels.PluginConfigOptions) *channels.PluginConfigOptions {
	if value == nil {
		return nil
	}

	clone := *value
	if value.Extra != nil {
		clone.Extra = make(map[string]channels.PrimitiveValue, len(value.Extra))
		for key, item := range value.Extra {
			clone.Extra[key] = item
		}
	}

	return &clone
}

func channelManagerEnsurePluginConfigOptions(value *channels.PluginConfigOptions) *channels.PluginConfigOptions {
	if value != nil {
		return value
	}

	return &channels.PluginConfigOptions{}
}

func channelManagerEnsureConfigExtra(value *channels.PluginConfigOptions) map[string]channels.PrimitiveValue {
	value = channelManagerEnsurePluginConfigOptions(value)
	if value.Extra == nil {
		value.Extra = make(map[string]channels.PrimitiveValue)
	}

	return value.Extra
}

func channelManagerNormalizePluginConfigOptions(value *channels.PluginConfigOptions) *channels.PluginConfigOptions {
	if value == nil {
		return nil
	}

	if value.Mode == nil &&
		value.WebhookURL == nil &&
		value.RateLimit == nil &&
		value.RequireMention == nil &&
		len(value.Extra) == 0 {
		return nil
	}

	return value
}

func channelManagerFieldKeySet(fields []channelManagerExtensionField) map[string]bool {
	result := make(map[string]bool, len(fields))
	for _, field := range fields {
		if strings.TrimSpace(field.Key) == "" {
			continue
		}

		result[field.Key] = true
	}

	return result
}

func channelManagerStringFromMap(values map[string]any, key string) (string, bool) {
	if values == nil {
		return "", false
	}

	value, exists := values[key]
	if !exists {
		return "", false
	}

	return channelManagerValueToString(value), true
}

func channelManagerMapEntries(value any) []struct {
	Key   string
	Value any
} {
	current := reflect.ValueOf(value)
	for current.IsValid() && (current.Kind() == reflect.Pointer || current.Kind() == reflect.Interface) {
		if current.IsNil() {
			return nil
		}
		current = current.Elem()
	}

	if !current.IsValid() || current.Kind() != reflect.Map {
		return nil
	}

	entries := make([]struct {
		Key   string
		Value any
	}, 0, current.Len())

	for _, key := range current.MapKeys() {
		entry := current.MapIndex(key)
		if !entry.IsValid() || !entry.CanInterface() {
			continue
		}

		entries = append(entries, struct {
			Key   string
			Value any
		}{
			Key:   channelManagerValueToString(key.Interface()),
			Value: entry.Interface(),
		})
	}

	return entries
}

func channelManagerIsPrimitiveValue(value any) bool {
	switch value.(type) {
	case string, bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return true
	default:
		return false
	}
}

func channelManagerResultSuccess(result any) bool {
	success, ok := channelManagerLookupValue(result, "success", "Success").(bool)
	return ok && success
}

func channelManagerResultData(result any) any {
	return channelManagerLookupValue(result, "data", "Data")
}

func channelManagerResultErrorMessage(result any, fallback string) string {
	if text := channelManagerLookupString(result, "error", "Error", "message", "Message", "msg", "Msg"); text != "" {
		return text
	}

	return fallback
}

func channelManagerCallMethod(target any, methodName string, args ...any) (any, error) {
	if channelManagerIsNil(target) {
		return nil, channelManagerTodo("cannot call %s on <nil>", methodName)
	}

	targetValue := reflect.ValueOf(target)
	method := targetValue.MethodByName(methodName)
	if !method.IsValid() && targetValue.Kind() != reflect.Pointer && targetValue.CanAddr() {
		method = targetValue.Addr().MethodByName(methodName)
	}

	if !method.IsValid() {
		return nil, channelManagerTodo("method %s is not available on %T", methodName, target)
	}

	callArgs, err := channelManagerBuildCallArgs(method.Type(), args)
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

func channelManagerBuildCallArgs(methodType reflect.Type, args []any) ([]reflect.Value, error) {
	if methodType.IsVariadic() {
		return nil, channelManagerTodo("variadic external methods are not supported")
	}

	if len(args) != methodType.NumIn() {
		return nil, channelManagerTodo("expected %d args, got %d", methodType.NumIn(), len(args))
	}

	callArgs := make([]reflect.Value, 0, len(args))
	for index, argument := range args {
		paramType := methodType.In(index)
		if argument == nil {
			callArgs = append(callArgs, reflect.Zero(paramType))
			continue
		}

		argumentValue := reflect.ValueOf(argument)
		if argumentValue.IsValid() && argumentValue.Kind() == reflect.Func && paramType.Kind() == reflect.Func {
			callArgs = append(callArgs, channelManagerBridgeFunction(argumentValue, paramType))
			continue
		}

		if converted, ok := channelManagerConvertReflectValue(argumentValue, paramType); ok {
			callArgs = append(callArgs, converted)
			continue
		}

		return nil, channelManagerTodo(
			"cannot convert argument %d (%T) to %s",
			index,
			argument,
			paramType.String(),
		)
	}

	return callArgs, nil
}

func channelManagerBridgeFunction(source reflect.Value, targetType reflect.Type) reflect.Value {
	return reflect.MakeFunc(targetType, func(arguments []reflect.Value) []reflect.Value {
		sourceType := source.Type()
		callArgs := make([]reflect.Value, sourceType.NumIn())
		for index := 0; index < sourceType.NumIn(); index++ {
			if index < len(arguments) {
				if converted, ok := channelManagerConvertReflectValue(arguments[index], sourceType.In(index)); ok {
					callArgs[index] = converted
					continue
				}
			}

			callArgs[index] = reflect.Zero(sourceType.In(index))
		}

		results := source.Call(callArgs)
		bridgedResults := make([]reflect.Value, targetType.NumOut())
		for index := 0; index < targetType.NumOut(); index++ {
			if index < len(results) {
				if converted, ok := channelManagerConvertReflectValue(results[index], targetType.Out(index)); ok {
					bridgedResults[index] = converted
					continue
				}
			}

			bridgedResults[index] = reflect.Zero(targetType.Out(index))
		}

		return bridgedResults
	})
}

func channelManagerConvertReflectValue(value reflect.Value, targetType reflect.Type) (reflect.Value, bool) {
	if !value.IsValid() {
		return reflect.Zero(targetType), true
	}

	if targetType.Kind() == reflect.Interface {
		if value.Type().Implements(targetType) {
			return value, true
		}
		if targetType.NumMethod() == 0 && value.CanInterface() {
			return reflect.ValueOf(value.Interface()), true
		}
	}

	if value.Type().AssignableTo(targetType) {
		return value, true
	}

	if value.Type().ConvertibleTo(targetType) {
		return value.Convert(targetType), true
	}

	if value.Kind() == reflect.Func && targetType.Kind() == reflect.Func {
		return channelManagerBridgeFunction(value, targetType), true
	}

	if value.CanInterface() {
		return channelManagerJSONConvert(value.Interface(), targetType)
	}

	return reflect.Value{}, false
}

func channelManagerJSONConvert(value any, targetType reflect.Type) (reflect.Value, bool) {
	if targetType.Kind() == reflect.Interface {
		if value == nil {
			return reflect.Zero(targetType), true
		}

		valueValue := reflect.ValueOf(value)
		if valueValue.Type().Implements(targetType) {
			return valueValue, true
		}

		if targetType.NumMethod() == 0 {
			return valueValue, true
		}

		return reflect.Value{}, false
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

func channelManagerDecodeJSONValue[T any](value any) (T, bool) {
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

func channelManagerLookupValue(value any, keys ...string) any {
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
			if fieldType.Name == key ||
				strings.EqualFold(fieldType.Name, key) ||
				channelManagerJSONFieldName(fieldType.Tag.Get("json")) == key {
				return fieldValue.Interface()
			}
		}
	}

	return nil
}

func channelManagerLookupString(value any, keys ...string) string {
	return channelManagerValueToString(channelManagerLookupValue(value, keys...))
}

func channelManagerLookupBool(value any, keys ...string) bool {
	switch typed := channelManagerLookupValue(value, keys...).(type) {
	case bool:
		return typed
	case *bool:
		return typed != nil && *typed
	default:
		return false
	}
}

func channelManagerLookupInt64(value any, keys ...string) int64 {
	return channelManagerInt64Value(channelManagerLookupValue(value, keys...))
}

func channelManagerValueToString(value any) string {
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
	case reflect.Value:
		if typed.IsValid() && typed.CanInterface() {
			return channelManagerValueToString(typed.Interface())
		}
		return ""
	default:
		return ""
	}
}

func channelManagerInt64Value(value any) int64 {
	switch typed := value.(type) {
	case int:
		return int64(typed)
	case int8:
		return int64(typed)
	case int16:
		return int64(typed)
	case int32:
		return int64(typed)
	case int64:
		return typed
	case uint:
		return int64(typed)
	case uint8:
		return int64(typed)
	case uint16:
		return int64(typed)
	case uint32:
		return int64(typed)
	case uint64:
		return int64(typed)
	case float32:
		return int64(typed)
	case float64:
		return int64(typed)
	case *int64:
		if typed == nil {
			return 0
		}
		return *typed
	default:
		return 0
	}
}

func channelManagerIntValue(value any) int {
	return int(channelManagerInt64Value(value))
}

func channelManagerJSONFieldName(tag string) string {
	if tag == "" {
		return ""
	}

	if index := strings.Index(tag, ","); index >= 0 {
		return tag[:index]
	}

	return tag
}

func channelManagerIsNil(value any) bool {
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

func channelManagerRecoveredError(recovered any) error {
	if err, ok := recovered.(error); ok {
		return err
	}

	return fmt.Errorf("%v", recovered)
}

func channelManagerFirstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}

	return ""
}

func channelManagerCoalesceInt64(value int64, fallback int64) int64 {
	if value != 0 {
		return value
	}

	return fallback
}

func channelManagerIsNonEmptyStringPtr(value *string) bool {
	return value != nil && strings.TrimSpace(*value) != ""
}

func channelManagerStringPtr(value string) *string {
	return &value
}

func channelManagerOptionalStringPtr(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}

	return &value
}

func channelManagerTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
