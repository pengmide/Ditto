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

	commonutils "ditto-golang/src/common/utils"
	channels "ditto-golang/src/process/channels"
	database "ditto-golang/src/process/services/database"
)

const sessionManagerDefaultMaxAgeMs int64 = 24 * 60 * 60 * 1000

// SessionManager mirrors src/process/channels/core/SessionManager.ts.
//
// TODO(refactor-go): Replace sessionManagerGetDatabase with a direct import
// from src/process/services/database/export.ts once the Go mirror exposes a
// stable package-level GetDatabase() entry point.
type SessionManager struct {
	mu sync.RWMutex

	activeSessions map[string]channels.ChannelSession
	readyErr       error
}

func NewSessionManager() (*SessionManager, error) {
	manager := &SessionManager{
		activeSessions: make(map[string]channels.ChannelSession),
	}

	manager.readyErr = manager.loadActiveSessions()
	return manager, nil
}

func (manager *SessionManager) Ready() error {
	return manager.AwaitReady()
}

func (manager *SessionManager) AwaitReady() error {
	if manager == nil {
		return sessionManagerTodo("SessionManager receiver is nil")
	}

	return manager.readyErr
}

func (manager *SessionManager) buildKey(userID string, chatID string) string {
	if chatID != "" {
		return userID + ":" + chatID
	}

	return userID
}

func (manager *SessionManager) loadActiveSessions() error {
	if manager == nil {
		return sessionManagerTodo("SessionManager receiver is nil")
	}

	db, err := sessionManagerSafeGetDatabase()
	if err != nil {
		return err
	}

	result, err := sessionManagerCallMethod(db, "GetChannelSessions")
	if err != nil {
		return err
	}

	sessions, ok, err := sessionManagerDecodeSuccessfulData[[]channels.ChannelSession](result)
	if err != nil || !ok {
		return err
	}

	manager.mu.Lock()
	defer manager.mu.Unlock()

	for _, session := range sessions {
		key := manager.buildKey(session.UserID, sessionManagerStringValue(session.ChatID))
		manager.activeSessions[key] = session
	}

	return nil
}

func (manager *SessionManager) GetSession(userID string, chatID any) *channels.ChannelSession {
	if manager == nil {
		return nil
	}

	key := manager.buildKey(userID, sessionManagerStringValue(sessionManagerOptionalChatID(chatID)))

	manager.mu.RLock()
	session, exists := manager.activeSessions[key]
	manager.mu.RUnlock()

	if !exists {
		return nil
	}

	return sessionManagerSessionPtr(session)
}

func (manager *SessionManager) GetSessionByPlatformUser(
	platformUserID string,
	platformType channels.PluginType,
	chatID any,
) (*channels.ChannelSession, error) {
	if manager == nil {
		return nil, sessionManagerTodo("SessionManager receiver is nil")
	}

	db, err := sessionManagerSafeGetDatabase()
	if err != nil {
		return nil, err
	}

	userResult, err := sessionManagerCallMethod(db, "GetChannelUserByPlatform", platformUserID, platformType)
	if err != nil {
		return nil, err
	}

	user, ok, err := sessionManagerDecodeSuccessfulData[channels.ChannelUser](userResult)
	if err != nil || !ok {
		return nil, err
	}

	return manager.GetSession(user.ID, chatID), nil
}

func (manager *SessionManager) CreateSession(
	user channels.ChannelUser,
	agentType channels.ChannelAgentType,
	workspace any,
	chatID any,
) (*channels.ChannelSession, error) {
	if agentType == "" {
		agentType = channels.ChannelAgentTypeGemini
	}

	return manager.CreateSessionWithConversation(
		user,
		commonutils.UUID(),
		agentType,
		workspace,
		chatID,
	)
}

func (manager *SessionManager) CreateSessionWithConversation(
	user channels.ChannelUser,
	conversationID string,
	agentType channels.ChannelAgentType,
	workspace any,
	chatID any,
) (*channels.ChannelSession, error) {
	if manager == nil {
		return nil, sessionManagerTodo("SessionManager receiver is nil")
	}

	if agentType == "" {
		agentType = channels.ChannelAgentTypeGemini
	}

	db, err := sessionManagerSafeGetDatabase()
	if err != nil {
		return nil, err
	}

	chatIDPtr := sessionManagerOptionalChatID(chatID)
	key := manager.buildKey(user.ID, sessionManagerStringValue(chatIDPtr))

	manager.mu.RLock()
	existingSession, exists := manager.activeSessions[key]
	manager.mu.RUnlock()

	if exists {
		if _, err := sessionManagerCallMethod(db, "DeleteChannelSession", existingSession.ID); err != nil {
			return nil, err
		}
	}

	now := time.Now().UnixMilli()
	session := channels.ChannelSession{
		ID:             commonutils.UUID(),
		UserID:         user.ID,
		AgentType:      agentType,
		ConversationID: sessionManagerOptionalString(conversationID),
		Workspace:      sessionManagerOptionalString(workspace),
		ChatID:         chatIDPtr,
		CreatedAt:      now,
		LastActivity:   now,
	}

	if _, err := sessionManagerCallMethod(db, "UpsertChannelSession", session); err != nil {
		return nil, err
	}

	manager.mu.Lock()
	manager.activeSessions[key] = session
	manager.mu.Unlock()

	// TODO(refactor-go): The TS source calls GetChannelUserByPlatform here under
	// "Update user's session reference". Preserve the direct external boundary
	// only; do not invent a missing update API in this file.
	if _, err := sessionManagerCallMethod(db, "GetChannelUserByPlatform", user.PlatformUserID, user.PlatformType); err != nil {
		log.Printf("[SessionManager] TODO external dependency not ready: %v", err)
	}

	return sessionManagerSessionPtr(session), nil
}

func (manager *SessionManager) UpdateSessionConversation(sessionID string, conversationID string) (bool, error) {
	if manager == nil {
		return false, sessionManagerTodo("SessionManager receiver is nil")
	}

	db, err := sessionManagerSafeGetDatabase()
	if err != nil {
		return false, err
	}

	manager.mu.RLock()
	foundKey := ""
	var foundSession channels.ChannelSession
	for key, session := range manager.activeSessions {
		if session.ID == sessionID {
			foundKey = key
			foundSession = session
			break
		}
	}
	manager.mu.RUnlock()

	if foundKey == "" {
		log.Printf("[SessionManager] Session %s not found", sessionID)
		return false, nil
	}

	updated := foundSession
	updated.ConversationID = sessionManagerOptionalString(conversationID)
	updated.LastActivity = time.Now().UnixMilli()

	if _, err := sessionManagerCallMethod(db, "UpsertChannelSession", updated); err != nil {
		return false, err
	}

	manager.mu.Lock()
	manager.activeSessions[foundKey] = updated
	manager.mu.Unlock()

	return true, nil
}

func (manager *SessionManager) UpdateSessionActivity(userID string, chatID any) error {
	if manager == nil {
		return sessionManagerTodo("SessionManager receiver is nil")
	}

	key := manager.buildKey(userID, sessionManagerStringValue(sessionManagerOptionalChatID(chatID)))

	manager.mu.RLock()
	session, exists := manager.activeSessions[key]
	manager.mu.RUnlock()

	if !exists {
		return nil
	}

	updated := session
	updated.LastActivity = time.Now().UnixMilli()

	manager.mu.Lock()
	manager.activeSessions[key] = updated
	manager.mu.Unlock()

	db, err := sessionManagerSafeGetDatabase()
	if err != nil {
		return err
	}

	if _, err := sessionManagerCallMethod(db, "UpsertChannelSession", updated); err != nil {
		return err
	}
	return nil
}

func (manager *SessionManager) ClearSession(userID string, chatID any) (bool, error) {
	if manager == nil {
		return false, sessionManagerTodo("SessionManager receiver is nil")
	}

	key := manager.buildKey(userID, sessionManagerStringValue(sessionManagerOptionalChatID(chatID)))

	manager.mu.RLock()
	session, exists := manager.activeSessions[key]
	manager.mu.RUnlock()

	if !exists {
		return false, nil
	}

	db, err := sessionManagerSafeGetDatabase()
	if err != nil {
		return false, err
	}

	if _, err := sessionManagerCallMethod(db, "DeleteChannelSession", session.ID); err != nil {
		return false, err
	}

	manager.mu.Lock()
	delete(manager.activeSessions, key)
	manager.mu.Unlock()

	return true, nil
}

func (manager *SessionManager) ClearAllSessions() (int, error) {
	if manager == nil {
		return 0, sessionManagerTodo("SessionManager receiver is nil")
	}

	db, err := sessionManagerSafeGetDatabase()
	if err != nil {
		return 0, err
	}

	manager.mu.RLock()
	entries := make([]struct {
		Key     string
		Session channels.ChannelSession
	}, 0, len(manager.activeSessions))
	for key, session := range manager.activeSessions {
		entries = append(entries, struct {
			Key     string
			Session channels.ChannelSession
		}{
			Key:     key,
			Session: session,
		})
	}
	manager.mu.RUnlock()

	cleared := 0
	for _, entry := range entries {
		if _, err := sessionManagerCallMethod(db, "DeleteChannelSession", entry.Session.ID); err != nil {
			return cleared, err
		}

		manager.mu.Lock()
		delete(manager.activeSessions, entry.Key)
		manager.mu.Unlock()
		cleared++
	}

	return cleared, nil
}

func (manager *SessionManager) ClearSessionByConversationId(conversationID string) (*channels.ChannelSession, error) {
	return manager.ClearSessionByConversationID(conversationID)
}

func (manager *SessionManager) ClearSessionByConversationID(conversationID string) (*channels.ChannelSession, error) {
	if manager == nil {
		return nil, sessionManagerTodo("SessionManager receiver is nil")
	}

	db, err := sessionManagerSafeGetDatabase()
	if err != nil {
		return nil, err
	}

	manager.mu.RLock()
	foundKey := ""
	var foundSession channels.ChannelSession
	for key, session := range manager.activeSessions {
		if sessionManagerStringValue(session.ConversationID) == conversationID {
			foundKey = key
			foundSession = session
			break
		}
	}
	manager.mu.RUnlock()

	if foundKey == "" {
		return nil, nil
	}

	if _, err := sessionManagerCallMethod(db, "DeleteChannelSession", foundSession.ID); err != nil {
		return nil, err
	}

	manager.mu.Lock()
	delete(manager.activeSessions, foundKey)
	manager.mu.Unlock()

	return sessionManagerSessionPtr(foundSession), nil
}

func (manager *SessionManager) GetAllSessions() []channels.ChannelSession {
	if manager == nil {
		return nil
	}

	manager.mu.RLock()
	sessions := make([]channels.ChannelSession, 0, len(manager.activeSessions))
	for _, session := range manager.activeSessions {
		sessions = append(sessions, session)
	}
	manager.mu.RUnlock()

	return sessions
}

func (manager *SessionManager) GetSessionCount() int {
	if manager == nil {
		return 0
	}

	manager.mu.RLock()
	count := len(manager.activeSessions)
	manager.mu.RUnlock()
	return count
}

func (manager *SessionManager) CleanupStaleSessions(maxAgeMs ...int64) (int, error) {
	if manager == nil {
		return 0, sessionManagerTodo("SessionManager receiver is nil")
	}

	maxAge := sessionManagerDefaultMaxAgeMs
	if len(maxAgeMs) > 0 {
		maxAge = maxAgeMs[0]
	}

	db, err := sessionManagerSafeGetDatabase()
	if err != nil {
		return 0, err
	}

	now := time.Now().UnixMilli()

	manager.mu.RLock()
	entries := make([]struct {
		Key     string
		Session channels.ChannelSession
	}, 0)
	for key, session := range manager.activeSessions {
		if now-session.LastActivity > maxAge {
			entries = append(entries, struct {
				Key     string
				Session channels.ChannelSession
			}{
				Key:     key,
				Session: session,
			})
		}
	}
	manager.mu.RUnlock()

	cleaned := 0
	for _, entry := range entries {
		if _, err := sessionManagerCallMethod(db, "DeleteChannelSession", entry.Session.ID); err != nil {
			return cleaned, err
		}

		manager.mu.Lock()
		delete(manager.activeSessions, entry.Key)
		manager.mu.Unlock()
		cleaned++
	}

	if cleaned > 0 {
		log.Printf("[SessionManager] Cleaned up %d stale session(s)", cleaned)
	}

	return cleaned, nil
}

func sessionManagerSafeGetDatabase() (_ any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = sessionManagerRecoveredError(recovered)
		}
	}()

	database := sessionManagerGetDatabase()
	if sessionManagerIsNil(database) {
		return nil, sessionManagerTodo("process/services/database/export.GetDatabase() returned <nil>")
	}

	return database, nil
}

func sessionManagerGetDatabase() any {
	currentDatabase, err := database.GetDatabase()
	if err != nil {
		panic(err)
	}

	return currentDatabase
}

func sessionManagerDecodeResultData[T any](result any) (T, bool, error) {
	var zero T
	if result == nil {
		return zero, false, nil
	}

	if err, ok := result.(error); ok && err != nil {
		return zero, false, err
	}

	if successValue := sessionManagerLookupValue(result, "success", "Success"); successValue != nil {
		success, ok := successValue.(bool)
		if ok && !success {
			message := sessionManagerLookupString(result, "error", "Error", "message", "Message", "msg", "Msg")
			if message == "" {
				message = "Database operation failed"
			}
			return zero, false, fmt.Errorf("%s", message)
		}

		data := sessionManagerLookupValue(result, "data", "Data")
		if data == nil {
			return zero, false, nil
		}

		decoded, ok := sessionManagerDecodeJSONValue[T](data)
		if !ok {
			return zero, false, sessionManagerTodo("failed to decode result data %T", data)
		}

		return decoded, true, nil
	}

	decoded, ok := sessionManagerDecodeJSONValue[T](result)
	if !ok {
		return zero, false, sessionManagerTodo("failed to decode result value %T", result)
	}

	return decoded, true, nil
}

func sessionManagerDecodeSuccessfulData[T any](result any) (T, bool, error) {
	var zero T
	if result == nil {
		return zero, false, nil
	}

	if err, ok := result.(error); ok && err != nil {
		return zero, false, err
	}

	if successValue := sessionManagerLookupValue(result, "success", "Success"); successValue != nil {
		success, ok := successValue.(bool)
		if ok && !success {
			return zero, false, nil
		}
	}

	return sessionManagerDecodeResultData[T](result)
}

func sessionManagerCallMethod(target any, methodName string, args ...any) (any, error) {
	if sessionManagerIsNil(target) {
		return nil, sessionManagerTodo("cannot call %s on <nil>", methodName)
	}

	targetValue := reflect.ValueOf(target)
	method := targetValue.MethodByName(methodName)
	if !method.IsValid() && targetValue.Kind() != reflect.Pointer && targetValue.CanAddr() {
		method = targetValue.Addr().MethodByName(methodName)
	}

	if !method.IsValid() {
		return nil, sessionManagerTodo("method %s is not available on %T", methodName, target)
	}

	callArgs, err := sessionManagerBuildCallArgs(method.Type(), args)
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

func sessionManagerBuildCallArgs(methodType reflect.Type, args []any) ([]reflect.Value, error) {
	if methodType.IsVariadic() {
		return nil, sessionManagerTodo("variadic external methods are not supported")
	}

	if len(args) != methodType.NumIn() {
		return nil, sessionManagerTodo("expected %d args, got %d", methodType.NumIn(), len(args))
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

		converted, ok := sessionManagerJSONConvert(argument, paramType)
		if !ok {
			return nil, sessionManagerTodo(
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

func sessionManagerJSONConvert(value any, targetType reflect.Type) (reflect.Value, bool) {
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

func sessionManagerDecodeJSONValue[T any](value any) (T, bool) {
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

func sessionManagerLookupValue(value any, keys ...string) any {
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
			if fieldType.Name == key || strings.EqualFold(fieldType.Name, key) || sessionManagerJSONFieldName(fieldType.Tag.Get("json")) == key {
				return fieldValue.Interface()
			}
		}
	}

	return nil
}

func sessionManagerLookupString(value any, keys ...string) string {
	return sessionManagerValueToString(sessionManagerLookupValue(value, keys...))
}

func sessionManagerValueToString(value any) string {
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

func sessionManagerOptionalString(value any) *string {
	if sessionManagerIsNil(value) {
		return nil
	}

	switch typed := value.(type) {
	case *string:
		if typed == nil {
			return nil
		}
		copied := *typed
		return &copied
	case string:
		copied := typed
		return &copied
	}

	copied := sessionManagerValueToString(value)
	return &copied
}

func sessionManagerOptionalChatID(value any) *string {
	text := sessionManagerOptionalString(value)
	if text == nil || *text == "" {
		return nil
	}

	return text
}

func sessionManagerStringValue(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func sessionManagerSessionPtr(session channels.ChannelSession) *channels.ChannelSession {
	copied := session
	return &copied
}

func sessionManagerJSONFieldName(tag string) string {
	if tag == "" {
		return ""
	}

	name := strings.Split(tag, ",")[0]
	if name == "-" {
		return ""
	}

	return name
}

func sessionManagerIsNil(value any) bool {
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

func sessionManagerRecoveredError(recovered any) error {
	if err, ok := recovered.(error); ok {
		return err
	}

	return fmt.Errorf("%v", recovered)
}

func sessionManagerTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
