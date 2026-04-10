/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package gateway

import (
	"encoding/json"
	"fmt"
	"log"
	"reflect"
	"strings"
	"sync"
	"time"

	adapter "ditto-golang/src/common/adapter"
	channels "ditto-golang/src/process/channels"
	database "ditto-golang/src/process/services/database"
)

// PluginConstructor mirrors the TS constructor registry type.
type PluginConstructor func() any

var (
	pluginRegistry   = map[channels.PluginType]PluginConstructor{}
	pluginRegistryMu sync.RWMutex
)

// PluginManager mirrors src/process/channels/gateway/PluginManager.ts.
//
// TODO(refactor-go): Replace pluginManagerGetDatabase and the reflection-based
// plugin calls in this file with direct Go imports from:
// - src/process/services/database/index.ts
// - src/process/channels/plugins/BasePlugin.ts
// once those Go mirrors expose stable package-level APIs and concrete plugin
// types without relying on empty placeholder files.
type PluginManager struct {
	mu sync.RWMutex

	plugins        map[string]any
	sessionManager any
	messageHandler any
	confirmHandler any
	pluginErrors   map[string]string
}

// RegisterPlugin registers a plugin constructor for a plugin type.
func RegisterPlugin(pluginType channels.PluginType, constructor PluginConstructor) {
	pluginRegistryMu.Lock()
	defer pluginRegistryMu.Unlock()

	pluginRegistry[pluginType] = constructor
}

func NewPluginManager(sessionManager any) (*PluginManager, error) {
	return &PluginManager{
		plugins:        make(map[string]any),
		sessionManager: sessionManager,
		messageHandler: nil,
		confirmHandler: nil,
		pluginErrors:   make(map[string]string),
	}, nil
}

func (manager *PluginManager) GetPluginError(pluginID string) *string {
	if manager == nil {
		return nil
	}

	manager.mu.RLock()
	errorMessage, exists := manager.pluginErrors[pluginID]
	manager.mu.RUnlock()

	if !exists {
		return nil
	}

	return pluginManagerStringPtr(errorMessage)
}

func (manager *PluginManager) ClearPluginError(pluginID string) {
	if manager == nil {
		return
	}

	manager.mu.Lock()
	delete(manager.pluginErrors, pluginID)
	manager.mu.Unlock()
}

func (manager *PluginManager) SetMessageHandler(handler any) {
	if manager == nil {
		return
	}

	manager.mu.Lock()
	manager.messageHandler = handler
	plugins := pluginManagerSnapshotValues(manager.plugins)
	manager.mu.Unlock()

	for _, plugin := range plugins {
		if _, err := pluginManagerCallMethod(plugin, "OnMessage", handler); err != nil {
			log.Printf("[PluginManager] Failed to update message handler: %v", err)
		}
	}
}

func (manager *PluginManager) SetConfirmHandler(handler any) {
	if manager == nil {
		return
	}

	manager.mu.Lock()
	manager.confirmHandler = handler
	plugins := pluginManagerSnapshotValues(manager.plugins)
	manager.mu.Unlock()

	for _, plugin := range plugins {
		if _, err := pluginManagerCallMethod(plugin, "OnConfirm", handler); err != nil {
			log.Printf("[PluginManager] Failed to update confirm handler: %v", err)
		}
	}
}

func (manager *PluginManager) GetPlugin(pluginID string) any {
	if manager == nil {
		return nil
	}

	manager.mu.RLock()
	plugin := manager.plugins[pluginID]
	manager.mu.RUnlock()
	return plugin
}

func (manager *PluginManager) GetAllPlugins() []any {
	if manager == nil {
		return nil
	}

	manager.mu.RLock()
	plugins := pluginManagerSnapshotValues(manager.plugins)
	manager.mu.RUnlock()
	return plugins
}

func (manager *PluginManager) StartPlugin(config channels.ChannelPluginConfig) error {
	if manager == nil {
		return pluginManagerTodo("PluginManager receiver is nil")
	}

	manager.mu.Lock()
	delete(manager.pluginErrors, config.ID)
	if _, exists := manager.plugins[config.ID]; exists {
		manager.mu.Unlock()
		return nil
	}
	messageHandler := manager.messageHandler
	confirmHandler := manager.confirmHandler
	manager.mu.Unlock()

	constructor, ok := pluginManagerLookupConstructor(config.Type)
	if !ok || constructor == nil {
		errorMessage := fmt.Sprintf("Unknown plugin type: %s", config.Type)

		manager.mu.Lock()
		manager.pluginErrors[config.ID] = errorMessage
		manager.mu.Unlock()

		return fmt.Errorf("%s", errorMessage)
	}

	plugin := constructor()
	if pluginManagerIsNil(plugin) {
		errorMessage := fmt.Sprintf("Plugin constructor returned <nil>: %s", config.Type)

		manager.mu.Lock()
		manager.pluginErrors[config.ID] = errorMessage
		manager.mu.Unlock()

		return fmt.Errorf("%s", errorMessage)
	}

	if _, err := pluginManagerCallMethod(plugin, "Initialize", config); err != nil {
		errorMessage := fmt.Sprintf("Plugin initialization failed: %s", pluginManagerErrorMessage(err))
		log.Printf("[PluginManager] %s: %v", errorMessage, err)

		manager.mu.Lock()
		manager.pluginErrors[config.ID] = errorMessage
		manager.mu.Unlock()

		db, dbErr := pluginManagerSafeGetDatabase()
		if dbErr != nil {
			return dbErr
		}
		if _, updateErr := pluginManagerCallMethod(db, "UpdateChannelPluginStatus", config.ID, channels.PluginStatusError); updateErr != nil {
			return updateErr
		}

		manager.emitStatusChangeWithError(config.ID, config, errorMessage)
		return err
	}

	if !pluginManagerIsNil(messageHandler) {
		if _, err := pluginManagerCallMethod(plugin, "OnMessage", messageHandler); err != nil {
			return err
		}
	} else {
		log.Printf(
			"[PluginManager] WARNING: No message handler set when starting plugin %s! Messages will not be processed.",
			config.ID,
		)
	}

	if !pluginManagerIsNil(confirmHandler) {
		if _, err := pluginManagerCallMethod(plugin, "OnConfirm", confirmHandler); err != nil {
			return err
		}
	}

	if _, err := pluginManagerCallMethod(plugin, "Start"); err != nil {
		errorMessage := fmt.Sprintf("Plugin start failed: %s", pluginManagerErrorMessage(err))
		log.Printf("[PluginManager] %s: %v", errorMessage, err)

		manager.mu.Lock()
		manager.pluginErrors[config.ID] = errorMessage
		manager.mu.Unlock()

		db, dbErr := pluginManagerSafeGetDatabase()
		if dbErr != nil {
			return dbErr
		}
		if _, updateErr := pluginManagerCallMethod(db, "UpdateChannelPluginStatus", config.ID, channels.PluginStatusError); updateErr != nil {
			return updateErr
		}

		manager.emitStatusChangeWithError(config.ID, config, errorMessage)
		return err
	}

	manager.mu.Lock()
	manager.plugins[config.ID] = plugin
	manager.mu.Unlock()

	db, err := pluginManagerSafeGetDatabase()
	if err != nil {
		return err
	}
	if _, err := pluginManagerCallMethod(
		db,
		"UpdateChannelPluginStatus",
		config.ID,
		channels.PluginStatusRunning,
		time.Now().UnixMilli(),
	); err != nil {
		return err
	}

	_ = manager.emitStatusChange(config.ID, plugin)
	return nil
}

func (manager *PluginManager) StopPlugin(pluginID string) error {
	if manager == nil {
		return pluginManagerTodo("PluginManager receiver is nil")
	}

	manager.mu.RLock()
	plugin, exists := manager.plugins[pluginID]
	manager.mu.RUnlock()
	if !exists {
		return nil
	}

	if _, err := pluginManagerCallMethod(plugin, "Stop"); err != nil {
		return err
	}

	manager.mu.Lock()
	delete(manager.plugins, pluginID)
	manager.mu.Unlock()

	db, err := pluginManagerSafeGetDatabase()
	if err != nil {
		return err
	}
	if _, err := pluginManagerCallMethod(db, "UpdateChannelPluginStatus", pluginID, channels.PluginStatusStopped); err != nil {
		return err
	}

	_ = manager.emitStatusChange(pluginID, plugin)
	return nil
}

func (manager *PluginManager) StopAll() error {
	if manager == nil {
		return pluginManagerTodo("PluginManager receiver is nil")
	}

	manager.mu.RLock()
	pluginIDs := make([]string, 0, len(manager.plugins))
	for pluginID := range manager.plugins {
		pluginIDs = append(pluginIDs, pluginID)
	}
	manager.mu.RUnlock()

	for _, pluginID := range pluginIDs {
		if err := manager.StopPlugin(pluginID); err != nil {
			log.Printf("[PluginManager] Failed to stop plugin %s: %v", pluginID, err)
		}
	}

	log.Printf("[PluginManager] All plugins stopped")
	return nil
}

func (manager *PluginManager) GetPluginStatuses() ([]channels.ChannelPluginStatus, error) {
	if manager == nil {
		return nil, pluginManagerTodo("PluginManager receiver is nil")
	}

	db, err := pluginManagerSafeGetDatabase()
	if err != nil {
		return nil, err
	}

	result, err := pluginManagerCallMethod(db, "GetChannelPlugins")
	if err != nil {
		return nil, err
	}

	configs, ok, err := pluginManagerDecodeSuccessfulData[[]channels.ChannelPluginConfig](result)
	if err != nil {
		return nil, err
	}
	if !ok {
		return []channels.ChannelPluginStatus{}, nil
	}

	statuses := make([]channels.ChannelPluginStatus, 0, len(configs))
	for _, config := range configs {
		statuses = append(statuses, manager.buildPluginStatus(config))
	}

	return statuses, nil
}

func (manager *PluginManager) buildPluginStatus(config channels.ChannelPluginConfig) channels.ChannelPluginStatus {
	manager.mu.RLock()
	plugin := manager.plugins[config.ID]
	cachedError, hasCachedError := manager.pluginErrors[config.ID]
	manager.mu.RUnlock()

	pluginStatus := pluginManagerReadPluginStatus(plugin)
	errorMessage := pluginManagerReadPluginError(plugin)
	if errorMessage == nil && hasCachedError {
		errorMessage = pluginManagerStringPtr(cachedError)
	}

	botUsername := pluginManagerReadBotUsername(plugin)
	activeUsers := pluginManagerReadActiveUserCount(plugin)
	hasToken := channels.HasPluginCredentials(config.Type, config.Credentials)
	isExtension := !pluginManagerIsBuiltinType(config.Type)

	resolvedStatus := config.Status
	if pluginStatus != "" {
		resolvedStatus = pluginStatus
	}

	return channels.ChannelPluginStatus{
		ID:            config.ID,
		Type:          config.Type,
		Name:          config.Name,
		Enabled:       config.Enabled,
		Connected:     pluginStatus == channels.PluginStatusRunning,
		Status:        resolvedStatus,
		LastConnected: pluginManagerCloneInt64Ptr(config.LastConnected),
		Error:         errorMessage,
		ActiveUsers:   activeUsers,
		BotUsername:   botUsername,
		HasToken:      pluginManagerBoolPtr(hasToken),
		IsExtension:   pluginManagerBoolPtr(isExtension),
	}
}

func (manager *PluginManager) emitStatusChange(pluginID string, _plugin any) error {
	db, err := pluginManagerSafeGetDatabase()
	if err != nil {
		log.Printf("[PluginManager] Failed to emit status change for %s: %v", pluginID, err)
		return err
	}

	configResult, err := pluginManagerCallMethod(db, "GetChannelPlugin", pluginID)
	if err != nil {
		log.Printf("[PluginManager] Failed to emit status change for %s: %v", pluginID, err)
		return err
	}

	config, ok, err := pluginManagerDecodeSuccessfulData[channels.ChannelPluginConfig](configResult)
	if err != nil {
		log.Printf("[PluginManager] Failed to emit status change for %s: %v", pluginID, err)
		return err
	}
	if !ok {
		return nil
	}

	status := manager.buildPluginStatus(config)
	if err := pluginManagerEmitPluginStatusChanged(pluginID, status); err != nil {
		log.Printf("[PluginManager] Failed to emit plugin status change for %s: %v", pluginID, err)
		return err
	}

	return nil
}

func (manager *PluginManager) emitStatusChangeWithError(
	pluginID string,
	config channels.ChannelPluginConfig,
	errorMessage string,
) {
	status := channels.ChannelPluginStatus{
		ID:            config.ID,
		Type:          config.Type,
		Name:          config.Name,
		Enabled:       config.Enabled,
		Connected:     false,
		Status:        channels.PluginStatusError,
		LastConnected: pluginManagerCloneInt64Ptr(config.LastConnected),
		Error:         pluginManagerStringPtr(errorMessage),
		ActiveUsers:   0,
		BotUsername:   nil,
		HasToken:      pluginManagerBoolPtr(channels.HasPluginCredentials(config.Type, config.Credentials)),
	}

	if err := pluginManagerEmitPluginStatusChanged(pluginID, status); err != nil {
		log.Printf("[PluginManager] Failed to emit plugin error status change for %s: %v", pluginID, err)
	}
}

func (manager *PluginManager) handleIncomingMessage(message channels.UnifiedIncomingMessage) error {
	if manager == nil {
		return pluginManagerTodo("PluginManager receiver is nil")
	}

	if !pluginManagerIsNil(manager.sessionManager) {
		if _, err := pluginManagerCallMethod(manager.sessionManager, "UpdateSessionActivity", message.User.ID, nil); err != nil {
			return err
		}
	}

	if pluginManagerIsNil(manager.messageHandler) {
		return nil
	}

	_, err := pluginManagerCallCallable(manager.messageHandler, message)
	return err
}

func (manager *PluginManager) SendMessage(
	pluginID string,
	chatID string,
	message channels.UnifiedOutgoingMessage,
) *string {
	if manager == nil {
		return nil
	}

	manager.mu.RLock()
	plugin, exists := manager.plugins[pluginID]
	manager.mu.RUnlock()
	if !exists {
		log.Printf("[PluginManager] Plugin %s not found", pluginID)
		return nil
	}

	result, err := pluginManagerCallMethod(plugin, "SendMessage", chatID, message)
	if err != nil {
		log.Printf("[PluginManager] Failed to send message through %s: %v", pluginID, err)
		return nil
	}
	if result == nil {
		return nil
	}

	if typed, ok := result.(string); ok {
		return pluginManagerStringPtr(typed)
	}
	if typed, ok := result.(*string); ok {
		return pluginManagerCloneStringPtr(typed)
	}

	value := pluginManagerValueToString(result)
	return &value
}

func (manager *PluginManager) EditMessage(
	pluginID string,
	chatID string,
	messageID string,
	message channels.UnifiedOutgoingMessage,
) bool {
	if manager == nil {
		return false
	}

	manager.mu.RLock()
	plugin, exists := manager.plugins[pluginID]
	manager.mu.RUnlock()
	if !exists {
		log.Printf("[PluginManager] Plugin %s not found", pluginID)
		return false
	}

	if _, err := pluginManagerCallMethod(plugin, "EditMessage", chatID, messageID, message); err != nil {
		log.Printf("[PluginManager] Failed to edit message through %s: %v", pluginID, err)
		return false
	}

	return true
}

func pluginManagerLookupConstructor(pluginType channels.PluginType) (PluginConstructor, bool) {
	pluginRegistryMu.RLock()
	constructor, ok := pluginRegistry[pluginType]
	pluginRegistryMu.RUnlock()
	return constructor, ok
}

func pluginManagerSafeGetDatabase() (_ any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = pluginManagerRecoveredError(recovered)
		}
	}()

	database := pluginManagerGetDatabase()
	if pluginManagerIsNil(database) {
		return nil, pluginManagerTodo("process/services/database.GetDatabase() returned <nil>")
	}

	return database, nil
}

func pluginManagerGetDatabase() any {
	currentDatabase, err := database.GetDatabase()
	if err != nil {
		panic(err)
	}

	return currentDatabase
}

func pluginManagerEmitPluginStatusChanged(pluginID string, status channels.ChannelPluginStatus) error {
	payload := map[string]any{
		"pluginId": pluginID,
		"status":   status,
	}

	_, err := pluginManagerCallMethod(adapter.Channel.PluginStatusChanged, "Emit", payload)
	return err
}

func pluginManagerReadPluginStatus(plugin any) channels.PluginStatus {
	if pluginManagerIsNil(plugin) {
		return ""
	}

	if result, err := pluginManagerCallZeroArgMethod(plugin, "GetStatus"); err == nil && result != nil {
		return channels.PluginStatus(pluginManagerValueToString(result))
	}
	if result, err := pluginManagerCallZeroArgMethod(plugin, "Status"); err == nil && result != nil {
		return channels.PluginStatus(pluginManagerValueToString(result))
	}

	if value, found := pluginManagerLookupValueDetailed(plugin, "status", "Status"); found {
		return channels.PluginStatus(pluginManagerValueToString(value))
	}

	return ""
}

func pluginManagerReadPluginError(plugin any) *string {
	if pluginManagerIsNil(plugin) {
		return nil
	}

	if result, err := pluginManagerCallZeroArgMethod(plugin, "GetError"); err == nil {
		if text, ok := pluginManagerValueAsOptionalString(result); ok {
			return text
		}
	}
	if result, err := pluginManagerCallZeroArgMethod(plugin, "Error"); err == nil {
		if text, ok := pluginManagerValueAsOptionalString(result); ok {
			return text
		}
	}

	if value, found := pluginManagerLookupValueDetailed(plugin, "error", "Error", "errorMessage", "ErrorMessage"); found {
		text, ok := pluginManagerValueAsOptionalString(value)
		if ok {
			return text
		}
	}

	return nil
}

func pluginManagerReadActiveUserCount(plugin any) int64 {
	if pluginManagerIsNil(plugin) {
		return 0
	}

	result, err := pluginManagerCallZeroArgMethod(plugin, "GetActiveUserCount")
	if err != nil {
		return 0
	}

	value, ok := pluginManagerValueToInt64(result)
	if !ok {
		return 0
	}

	return value
}

func pluginManagerReadBotUsername(plugin any) *string {
	if pluginManagerIsNil(plugin) {
		return nil
	}

	botInfo, err := pluginManagerCallZeroArgMethod(plugin, "GetBotInfo")
	if err != nil || pluginManagerIsNil(botInfo) {
		return nil
	}

	if value, found := pluginManagerLookupValueDetailed(botInfo, "username", "Username"); found {
		text, ok := pluginManagerValueAsOptionalString(value)
		if ok {
			return text
		}
	}

	return nil
}

func pluginManagerIsBuiltinType(pluginType channels.PluginType) bool {
	switch pluginType {
	case channels.PluginTypeTelegram,
		channels.PluginTypeLark,
		channels.PluginTypeDingTalk,
		channels.PluginTypeSlack,
		channels.PluginTypeDiscord:
		return true
	default:
		return false
	}
}

func pluginManagerSnapshotValues(source map[string]any) []any {
	values := make([]any, 0, len(source))
	for _, value := range source {
		values = append(values, value)
	}

	return values
}

func pluginManagerCallZeroArgMethod(target any, methodName string) (any, error) {
	return pluginManagerCallMethod(target, methodName)
}

func pluginManagerCallCallable(target any, args ...any) (any, error) {
	if pluginManagerIsNil(target) {
		return nil, pluginManagerTodo("cannot call <nil> handler")
	}

	targetValue := reflect.ValueOf(target)
	if targetValue.Kind() != reflect.Func {
		return nil, pluginManagerTodo("handler %T is not callable", target)
	}

	callArgs, err := pluginManagerBuildCallArgs(targetValue.Type(), args)
	if err != nil {
		return nil, err
	}

	results := targetValue.Call(callArgs)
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

func pluginManagerCallMethod(target any, methodName string, args ...any) (any, error) {
	if pluginManagerIsNil(target) {
		return nil, pluginManagerTodo("cannot call %s on <nil>", methodName)
	}

	targetValue := reflect.ValueOf(target)
	method := targetValue.MethodByName(methodName)
	if !method.IsValid() && targetValue.Kind() != reflect.Pointer && targetValue.CanAddr() {
		method = targetValue.Addr().MethodByName(methodName)
	}

	if !method.IsValid() {
		return nil, pluginManagerTodo("method %s is not available on %T", methodName, target)
	}

	callArgs, err := pluginManagerBuildCallArgs(method.Type(), args)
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

func pluginManagerBuildCallArgs(methodType reflect.Type, args []any) ([]reflect.Value, error) {
	if methodType.IsVariadic() {
		return nil, pluginManagerTodo("variadic external methods are not supported")
	}

	if len(args) != methodType.NumIn() {
		return nil, pluginManagerTodo("expected %d args, got %d", methodType.NumIn(), len(args))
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

		converted, ok := pluginManagerJSONConvert(argument, paramType)
		if !ok {
			return nil, pluginManagerTodo(
				"cannot convert argument %d (%T) to %s",
				index,
				argument,
				paramType.String(),
			)
		}

		callArgs = append(callArgs, converted)
	}

	return callArgs, nil
}

func pluginManagerJSONConvert(value any, targetType reflect.Type) (reflect.Value, bool) {
	if targetType.Kind() == reflect.Interface {
		return reflect.ValueOf(value), true
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return reflect.Value{}, false
	}

	if targetType.Kind() == reflect.Pointer {
		target := reflect.New(targetType.Elem())
		if err := json.Unmarshal(raw, target.Interface()); err != nil {
			return reflect.Value{}, false
		}
		return target, true
	}

	target := reflect.New(targetType)
	if err := json.Unmarshal(raw, target.Interface()); err != nil {
		return reflect.Value{}, false
	}

	return target.Elem(), true
}

func pluginManagerDecodeJSONValue[T any](value any) (T, bool) {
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

func pluginManagerDecodeSuccessfulData[T any](result any) (T, bool, error) {
	var zero T
	if result == nil {
		return zero, false, nil
	}

	if err, ok := result.(error); ok && err != nil {
		return zero, false, err
	}

	if successValue, found := pluginManagerLookupValueDetailed(result, "success", "Success"); found {
		success, ok := successValue.(bool)
		if ok && !success {
			return zero, false, nil
		}
	}

	data, found := pluginManagerLookupValueDetailed(result, "data", "Data")
	if !found || data == nil {
		return zero, false, nil
	}

	decoded, ok := pluginManagerDecodeJSONValue[T](data)
	if !ok {
		return zero, false, pluginManagerTodo("failed to decode result data %T", data)
	}

	return decoded, true, nil
}

func pluginManagerLookupValueDetailed(value any, keys ...string) (any, bool) {
	if value == nil {
		return nil, false
	}

	if direct, ok := value.(map[string]any); ok {
		for _, key := range keys {
			if resolved, exists := direct[key]; exists {
				return resolved, true
			}
		}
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

	if current.Kind() == reflect.Map {
		for _, key := range keys {
			entry := current.MapIndex(reflect.ValueOf(key))
			if entry.IsValid() && entry.CanInterface() {
				return entry.Interface(), true
			}
		}
		return nil, false
	}

	if current.Kind() != reflect.Struct {
		return nil, false
	}

	currentType := current.Type()
	for index := 0; index < current.NumField(); index++ {
		fieldType := currentType.Field(index)
		fieldValue := current.Field(index)

		if !fieldValue.IsValid() || !fieldValue.CanInterface() {
			continue
		}

		for _, key := range keys {
			if fieldType.Name == key || strings.EqualFold(fieldType.Name, key) || pluginManagerJSONFieldName(fieldType.Tag.Get("json")) == key {
				return fieldValue.Interface(), true
			}
		}
	}

	return nil, false
}

func pluginManagerValueAsOptionalString(value any) (*string, bool) {
	if value == nil {
		return nil, true
	}

	switch typed := value.(type) {
	case string:
		return pluginManagerStringPtr(typed), true
	case *string:
		return pluginManagerCloneStringPtr(typed), true
	case error:
		return pluginManagerStringPtr(typed.Error()), true
	}

	current := reflect.ValueOf(value)
	for current.IsValid() && (current.Kind() == reflect.Pointer || current.Kind() == reflect.Interface) {
		if current.IsNil() {
			return nil, true
		}
		current = current.Elem()
	}

	if !current.IsValid() {
		return nil, true
	}

	if current.Kind() == reflect.String {
		return pluginManagerStringPtr(current.String()), true
	}

	return nil, false
}

func pluginManagerValueToInt64(value any) (int64, bool) {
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
	}

	current := reflect.ValueOf(value)
	for current.IsValid() && (current.Kind() == reflect.Pointer || current.Kind() == reflect.Interface) {
		if current.IsNil() {
			return 0, false
		}
		current = current.Elem()
	}

	if !current.IsValid() {
		return 0, false
	}

	switch current.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return current.Int(), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return int64(current.Uint()), true
	case reflect.Float32, reflect.Float64:
		return int64(current.Float()), true
	default:
		return 0, false
	}
}

func pluginManagerValueToString(value any) string {
	if value == nil {
		return ""
	}

	switch typed := value.(type) {
	case string:
		return typed
	case *string:
		if typed == nil {
			return ""
		}
		return *typed
	case fmt.Stringer:
		return typed.String()
	case error:
		return typed.Error()
	}

	current := reflect.ValueOf(value)
	for current.IsValid() && (current.Kind() == reflect.Pointer || current.Kind() == reflect.Interface) {
		if current.IsNil() {
			return ""
		}
		current = current.Elem()
	}

	if !current.IsValid() {
		return ""
	}

	if current.Kind() == reflect.String {
		return current.String()
	}

	return fmt.Sprint(value)
}

func pluginManagerJSONFieldName(tag string) string {
	if tag == "" {
		return ""
	}

	name := strings.Split(tag, ",")[0]
	if name == "-" {
		return ""
	}

	return name
}

func pluginManagerCloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}

func pluginManagerCloneInt64Ptr(value *int64) *int64 {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}

func pluginManagerStringPtr(value string) *string {
	cloned := value
	return &cloned
}

func pluginManagerBoolPtr(value bool) *bool {
	cloned := value
	return &cloned
}

func pluginManagerIsNil(value any) bool {
	if value == nil {
		return true
	}

	current := reflect.ValueOf(value)
	switch current.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return current.IsNil()
	default:
		return false
	}
}

func pluginManagerRecoveredError(recovered any) error {
	if err, ok := recovered.(error); ok {
		return err
	}

	return fmt.Errorf("%v", recovered)
}

func pluginManagerErrorMessage(err error) string {
	if err == nil {
		return ""
	}

	return err.Error()
}

func pluginManagerTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
