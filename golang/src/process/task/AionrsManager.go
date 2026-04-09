/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import (
	"fmt"
	"log"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"

	commonadapter "ditto-golang/src/common/adapter"
	commonchat "ditto-golang/src/common/chat"
	commonapproval "ditto-golang/src/common/chat/approval"
	commonconfig "ditto-golang/src/common/config"
	processutils "ditto-golang/src/process/utils"
)

// This file mirrors src/process/task/AionrsManager.ts.
//
// TODO(refactor-go): Keep the following integrations as direct TODO call sites
// for this single-file migration. Their Go mirrors are currently empty or not
// yet wired into the runtime:
// - process/services/database/export.GetDatabase
// - BaseAgentManager/ForkTask worker event subscription for "aionrs.message"
// - BaseAgentManager/ForkTask postMessagePromise worker pipe runtime

const (
	aionrsManagerType                     = "aionrs"
	aionrsManagerDefaultMode              = "default"
	aionrsManagerYoloMode                 = "yolo"
	aionrsManagerAutoEditMode             = "autoEdit"
	aionrsManagerContentType              = "content"
	aionrsManagerToolGroupType            = "tool_group"
	aionrsManagerThoughtType              = "thought"
	aionrsManagerStartType                = "start"
	aionrsManagerFinishType               = "finish"
	aionrsManagerFinishedType             = "finished"
	aionrsManagerRequestTraceType         = "request_trace"
	aionrsManagerHistoryFetchLimit        = 10000
	aionrsManagerHistoryInjectionMaxItems = 20
	aionrsManagerHistoryInjectionMaxRunes = 4000
)

var aionrsManagerCommandNamePattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_-]*$`)

// AionrsToolConfirmationOutcome mirrors
// src/process/agent/gemini/cli/tools/tools.ts ToolConfirmationOutcome.
//
// TODO(refactor-go): Replace with the concrete Go mirror once
// golang/src/process/agent/gemini/cli/tools/tools.go is migrated.
type AionrsToolConfirmationOutcome string

const (
	AionrsToolConfirmationOutcomeProceedOnce   AionrsToolConfirmationOutcome = "proceed_once"
	AionrsToolConfirmationOutcomeProceedAlways AionrsToolConfirmationOutcome = "proceed_always"
	AionrsToolConfirmationOutcomeCancel        AionrsToolConfirmationOutcome = "cancel"
)

// AionrsApprovalKey mirrors the TS local approval key extension.
type AionrsApprovalKey struct {
	Action     string  `json:"action"`
	Identifier *string `json:"identifier,omitempty"`
}

func (key AionrsApprovalKey) GetAction() string {
	return key.Action
}

func (key AionrsApprovalKey) GetIdentifier() *string {
	return key.Identifier
}

// AionrsApprovalStore mirrors the in-memory "always allow" approval memory.
type AionrsApprovalStore struct {
	commonapproval.BaseApprovalStore[AionrsApprovalKey]
}

func (store *AionrsApprovalStore) AllApproved(keys []AionrsApprovalKey) bool {
	return store.BaseApprovalStore.AllApproved(aionrsManagerApprovalBaseKeys(keys))
}

func (store *AionrsApprovalStore) ApproveAll(keys []AionrsApprovalKey) {
	store.BaseApprovalStore.ApproveAll(aionrsManagerApprovalBaseKeys(keys))
}

func aionrsManagerApprovalKeysFromConfirmation(
	action string,
	commandType *string,
) []AionrsApprovalKey {
	if action == "exec" && commandType != nil {
		parts := strings.Split(*commandType, ",")
		keys := make([]AionrsApprovalKey, 0, len(parts))

		for _, part := range parts {
			commandName := strings.TrimSpace(part)
			if commandName == "" || !isValidAionrsCommandName(commandName) {
				continue
			}

			keys = append(keys, AionrsApprovalKey{
				Action:     "exec",
				Identifier: aionrsManagerStringPtr(commandName),
			})
		}

		return keys
	}

	switch action {
	case "edit", "info", "mcp":
		return []AionrsApprovalKey{{Action: action}}
	default:
		return []AionrsApprovalKey{}
	}
}

func aionrsManagerApprovalBaseKeys(keys []AionrsApprovalKey) []commonapproval.IApprovalKey {
	if len(keys) == 0 {
		return []commonapproval.IApprovalKey{}
	}

	result := make([]commonapproval.IApprovalKey, 0, len(keys))
	for _, key := range keys {
		result = append(result, commonapproval.IApprovalKey{
			Action:     key.Action,
			Identifier: aionrsManagerCloneStringPtr(key.Identifier),
		})
	}

	return result
}

func isValidAionrsCommandName(name string) bool {
	return aionrsManagerCommandNamePattern.MatchString(name)
}

// AionrsManagerData mirrors the worker bootstrap payload used by the TS source.
type AionrsManagerData struct {
	Workspace      string                          `json:"workspace"`
	Proxy          *string                         `json:"proxy,omitempty"`
	Model          commonconfig.TProviderWithModel `json:"model"`
	ConversationID string                          `json:"conversation_id"`
	YoloMode       *bool                           `json:"yoloMode,omitempty"`
	PresetRules    *string                         `json:"presetRules,omitempty"`
	MaxTokens      *int                            `json:"maxTokens,omitempty"`
	MaxTurns       *int                            `json:"maxTurns,omitempty"`
	SessionMode    *string                         `json:"sessionMode,omitempty"`
	SessionID      *string                         `json:"sessionId,omitempty"`
	Resume         *string                         `json:"resume,omitempty"`
}

// AionrsManagerSendMessageInput mirrors AionrsManager.sendMessage().
type AionrsManagerSendMessageInput struct {
	Input string   `json:"input"`
	MsgID string   `json:"msg_id"`
	Files []string `json:"files,omitempty"`
}

// AionrsManagerModeState mirrors AionrsManager.getMode().
type AionrsManagerModeState struct {
	Mode        string `json:"mode"`
	Initialized bool   `json:"initialized"`
}

type AionrsManagerSetModeData struct {
	Mode string `json:"mode"`
}

// AionrsManagerSetModeResult mirrors AionrsManager.setMode().
type AionrsManagerSetModeResult struct {
	Success bool                      `json:"success"`
	Data    *AionrsManagerSetModeData `json:"data,omitempty"`
}

type aionrsManagerConfirmationDetails struct {
	Type        string `json:"type"`
	Title       string `json:"title"`
	RootCommand string `json:"rootCommand"`
}

type aionrsManagerRequestTrace struct {
	AgentType string `json:"agentType"`
	Provider  string `json:"provider"`
	ModelID   string `json:"modelId"`
	BaseURL   string `json:"baseUrl"`
	Platform  string `json:"platform"`
	Timestamp int64  `json:"timestamp"`
}

// AionrsManager mirrors src/process/task/AionrsManager.ts.
type AionrsManager struct {
	mu sync.Mutex

	base *BaseAgentManager[AionrsManagerData, AionrsToolConfirmationOutcome]

	Workspace      string
	ConversationID string
	Model          commonconfig.TProviderWithModel
	Status         AgentStatus

	approvalStore *AionrsApprovalStore
	currentMode   string
}

// NewAionrsManager mirrors new AionrsManager(...).
func NewAionrsManager(
	data AionrsManagerData,
	model commonconfig.TProviderWithModel,
) *AionrsManager {
	currentMode := aionrsManagerStringValue(data.SessionMode)
	if currentMode == "" {
		currentMode = aionrsManagerDefaultMode
	}

	workerData := data
	workerData.Model = model

	base := NewBaseAgentManager[AionrsManagerData, AionrsToolConfirmationOutcome](
		AgentTypeAionrs,
		workerData,
		NewIpcAgentEventEmitter[AionrsToolConfirmationOutcome](),
	)
	base.Workspace = data.Workspace
	base.ConversationID = data.ConversationID

	manager := &AionrsManager{
		base:           base,
		Workspace:      data.Workspace,
		ConversationID: data.ConversationID,
		Model:          model,
		Status:         AgentStatusPending,
		approvalStore:  &AionrsApprovalStore{},
		currentMode:    currentMode,
	}

	manager.syncBaseStatus()
	manager.Init()

	// Start the worker bootstrap.
	go func() {
		_, _ = manager.Start()
	}()

	return manager
}

// Start mirrors the TS override: determine resume vs new session before
// delegating to BaseAgentManager.start().
func (m *AionrsManager) Start() (any, error) {
	if m.base == nil {
		return nil, nil
	}

	nextData := m.base.data.Data

	db, err := aionrsManagerGetDatabase()
	if err == nil {
		result, callErr := aionrsManagerCallMethod(db, "GetConversationMessages", m.ConversationID, 0, 1)
		if callErr == nil {
			hasMessages := len(aionrsManagerAnySlice(aionrsManagerResultData(result))) > 0
			if hasMessages {
				nextData.Resume = aionrsManagerStringPtr(m.ConversationID)
				nextData.SessionID = nil
			} else {
				nextData.SessionID = aionrsManagerStringPtr(m.ConversationID)
				nextData.Resume = nil
			}

			return m.base.Start(&nextData)
		}
	}

	// Fallback: start as a new session when the database check is unavailable.
	nextData.SessionID = aionrsManagerStringPtr(m.ConversationID)
	nextData.Resume = nil

	return m.base.Start(&nextData)
}

func (m *AionrsManager) injectHistoryFromDatabase() {
	db, err := aionrsManagerGetDatabase()
	if err != nil {
		return
	}

	result, err := aionrsManagerCallMethod(
		db,
		"GetConversationMessages",
		m.ConversationID,
		0,
		aionrsManagerHistoryFetchLimit,
	)
	if err != nil {
		return
	}

	messages := aionrsManagerAnySlice(aionrsManagerResultData(result))
	if len(messages) == 0 {
		return
	}

	lines := make([]string, 0, len(messages))
	for _, message := range messages {
		line := aionrsManagerHistoryLine(message)
		if line == "" {
			continue
		}

		lines = append(lines, line)
	}

	if len(lines) > aionrsManagerHistoryInjectionMaxItems {
		lines = lines[len(lines)-aionrsManagerHistoryInjectionMaxItems:]
	}

	text := aionrsManagerSuffixRunes(strings.Join(lines, "\n"), aionrsManagerHistoryInjectionMaxRunes)
	if text == "" {
		return
	}

	_, _ = m.postMessagePromise("init.history", map[string]any{
		"text": text,
	})
}

// Stop mirrors AionrsManager.stop().
func (m *AionrsManager) Stop() (any, error) {
	// Inject history BEFORE stopping so the command reaches the running process.
	m.injectHistoryFromDatabase()

	if m.base == nil {
		return nil, nil
	}

	return m.base.Stop()
}

// SendMessage mirrors AionrsManager.sendMessage().
func (m *AionrsManager) SendMessage(data AionrsManagerSendMessageInput) (any, error) {
	processutils.AddMessage(m.ConversationID, m.buildOutgoingUserMessage(data))

	db, err := aionrsManagerGetDatabase()
	if err == nil {
		_, _ = aionrsManagerCallMethod(db, "UpdateConversation", m.ConversationID, map[string]any{})
	}

	m.setStatus(AgentStatusPending)

	if m.base == nil {
		return nil, nil
	}

	return m.base.SendMessage(data)
}

func (m *AionrsManager) tryAutoApprove(content commonchat.IMessageToolGroupItem) bool {
	details, _ := decodeJSONCompatible[aionrsManagerConfirmationDetails](content.ConfirmationDetails)

	m.mu.Lock()
	currentMode := m.currentMode
	m.mu.Unlock()

	if currentMode == aionrsManagerYoloMode {
		_, _ = m.postMessagePromise(content.CallID, AionrsToolConfirmationOutcomeProceedOnce)
		return true
	}

	if currentMode == aionrsManagerAutoEditMode {
		if details.Type == "edit" || details.Type == "info" {
			_, _ = m.postMessagePromise(content.CallID, AionrsToolConfirmationOutcomeProceedOnce)
			return true
		}
	}

	return false
}

func (m *AionrsManager) handleConfirmationMessage(message *commonchat.IMessageToolGroup) {
	if message == nil {
		return
	}

	for _, content := range message.Content {
		if content.Status != commonchat.ToolGroupStatusConfirming {
			continue
		}

		if m.tryAutoApprove(content) {
			continue
		}

		details, _ := decodeJSONCompatible[aionrsManagerConfirmationDetails](content.ConfirmationDetails)

		action := details.Type
		if action == "" {
			action = "info"
		}

		var commandType *string
		if action == "exec" && details.RootCommand != "" {
			commandType = aionrsManagerStringPtr(details.RootCommand)
		}

		keys := aionrsManagerApprovalKeysFromConfirmation(action, commandType)
		if len(keys) > 0 && m.approvalStore != nil && m.approvalStore.AllApproved(keys) {
			_, _ = m.postMessagePromise(content.CallID, AionrsToolConfirmationOutcomeProceedOnce)
			continue
		}

		title := firstNonEmpty(details.Title, content.Name)
		options := []commonchat.IConfirmationOption[AionrsToolConfirmationOutcome]{
			{
				Label: "messages.confirmation.yesAllowOnce",
				Value: AionrsToolConfirmationOutcomeProceedOnce,
			},
			{
				Label: "messages.confirmation.yesAllowAlways",
				Value: AionrsToolConfirmationOutcomeProceedAlways,
			},
			{
				Label: "messages.confirmation.no",
				Value: AionrsToolConfirmationOutcomeCancel,
			},
		}

		if m.base != nil {
			m.base.addConfirmation(commonchat.IConfirmation[AionrsToolConfirmationOutcome]{
				Title:       aionrsManagerStringPtr(title),
				ID:          content.CallID,
				Action:      aionrsManagerStringPtr(action),
				Description: content.Description,
				CallID:      content.CallID,
				Options:     options,
				CommandType: commandType,
			})
		}
	}
}

// Init mirrors AionrsManager.init().
func (m *AionrsManager) Init() {
	// TODO(refactor-go): Wire BaseAgentManager/ForkTask worker events into
	// HandleWorkerMessage() once BaseAgentManager exposes On("aionrs.message").
}

// HandleWorkerMessage mirrors the TS "aionrs.message" event handler body.
func (m *AionrsManager) HandleWorkerMessage(data commonadapter.IResponseMessage) {
	if data.Type == aionrsManagerContentType || data.Type == aionrsManagerToolGroupType {
		m.setStatus(AgentStatusFinished)
	}

	if data.Type == aionrsManagerStartType {
		m.setStatus(AgentStatusRunning)
		m.emitResponseMessage(commonadapter.IResponseMessage{
			Type:           aionrsManagerRequestTraceType,
			ConversationID: m.ConversationID,
			MsgID:          newAionrsManagerUUID(),
			Data: aionrsManagerRequestTrace{
				AgentType: aionrsManagerType,
				Provider:  m.Model.Name,
				ModelID:   m.Model.UseModel,
				BaseURL:   m.Model.BaseURL,
				Platform:  m.Model.Platform,
				Timestamp: time.Now().UnixMilli(),
			},
		})
	}

	data.ConversationID = m.ConversationID

	if !aionrsManagerShouldSkipTransform(data.Type) {
		tMessage := commonchat.TransformMessage(aionrsManagerToChatResponseMessage(data))
		if tMessage != nil {
			backend := aionrsManagerType
			processutils.AddOrUpdateMessage(m.ConversationID, tMessage, &backend)

			if toolGroup, ok := tMessage.(*commonchat.IMessageToolGroup); ok {
				m.handleConfirmationMessage(toolGroup)
			}
		}
	}

	m.emitResponseMessage(data)
}

func (m *AionrsManager) GetMode() AionrsManagerModeState {
	m.mu.Lock()
	defer m.mu.Unlock()

	return AionrsManagerModeState{
		Mode:        m.currentMode,
		Initialized: true,
	}
}

func (m *AionrsManager) SetMode(mode string) AionrsManagerSetModeResult {
	m.mu.Lock()
	m.currentMode = mode
	currentMode := m.currentMode
	m.mu.Unlock()

	m.saveSessionMode(mode)

	return AionrsManagerSetModeResult{
		Success: true,
		Data: &AionrsManagerSetModeData{
			Mode: currentMode,
		},
	}
}

func (m *AionrsManager) saveSessionMode(mode string) {
	db, err := aionrsManagerGetDatabase()
	if err != nil {
		processutils.MainError("[AionrsManager]", "Failed to save session mode", err)
		return
	}

	result, err := aionrsManagerCallMethod(db, "GetConversation", m.ConversationID)
	if err != nil {
		processutils.MainError("[AionrsManager]", "Failed to save session mode", err)
		return
	}

	if !aionrsManagerResultSuccess(result) {
		return
	}

	conversation := aionrsManagerAsMap(aionrsManagerResultData(result))
	if len(conversation) == 0 || aionrsManagerLookupString(conversation, "type") != aionrsManagerType {
		return
	}

	extra := aionrsManagerAsMap(conversation["extra"])
	extra["sessionMode"] = mode

	if _, err := aionrsManagerCallMethod(
		db,
		"UpdateConversation",
		m.ConversationID,
		map[string]any{"extra": extra},
	); err != nil {
		processutils.MainError("[AionrsManager]", "Failed to save session mode", err)
	}
}

// Confirm mirrors AionrsManager.confirm().
func (m *AionrsManager) Confirm(
	id string,
	callID string,
	data AionrsToolConfirmationOutcome,
) (any, error) {
	if data == AionrsToolConfirmationOutcomeProceedAlways && m.approvalStore != nil {
		for _, confirmation := range m.GetConfirmations() {
			if confirmation.CallID != callID || confirmation.Action == nil {
				continue
			}

			keys := aionrsManagerApprovalKeysFromConfirmation(*confirmation.Action, confirmation.CommandType)
			m.approvalStore.ApproveAll(keys)
			break
		}
	}

	if m.base != nil {
		m.base.Confirm(id, callID, data)
	}

	return m.postMessagePromise(callID, data)
}

func (m *AionrsManager) GetConfirmations() []commonchat.IConfirmation[AionrsToolConfirmationOutcome] {
	if m.base == nil {
		return nil
	}

	return m.base.GetConfirmations()
}

func (m *AionrsManager) EnsureYoloMode() bool {
	if m.base == nil {
		return false
	}

	return m.base.EnsureYoloMode()
}

func (m *AionrsManager) LastActivityAt() int64 {
	if m.base == nil {
		return 0
	}

	return m.base.LastActivityAt()
}

func (m *AionrsManager) Kill(reason ...AgentKillReason) {
	_ = reason

	if m.base != nil {
		_, _ = m.base.Stop()
	}

	m.setStatus(AgentStatusFinished)
}

func (m *AionrsManager) buildOutgoingUserMessage(
	data AionrsManagerSendMessageInput,
) commonchat.TMessage {
	now := time.Now().UnixMilli()

	return &commonchat.IMessageText{
		IMessage: commonchat.IMessage[commonchat.IMessageTextContent]{
			IMessageBase: commonchat.IMessageBase{
				ID:             data.MsgID,
				MsgID:          aionrsManagerStringPtr(data.MsgID),
				ConversationID: m.ConversationID,
				Type:           commonchat.TMessageTypeText,
				CreatedAt:      aionrsManagerInt64Ptr(now),
				Position:       aionrsManagerMessagePositionPtr(commonchat.MessagePositionRight),
			},
			Content: commonchat.IMessageTextContent{
				Content: data.Input,
			},
		},
	}
}

func (m *AionrsManager) emitResponseMessage(message commonadapter.IResponseMessage) {
	if err := commonadapter.Conversation.ResponseStream.Emit(message); err != nil {
		log.Printf("[AionrsManager] Failed to emit response stream message %q: %v", message.Type, err)
	}
}

func (m *AionrsManager) setStatus(status AgentStatus) {
	m.mu.Lock()
	m.Status = status
	m.mu.Unlock()
	m.syncBaseStatus()
}

func (m *AionrsManager) syncBaseStatus() {
	if m.base == nil {
		return
	}

	m.mu.Lock()
	status := m.Status
	m.mu.Unlock()

	copied := status
	m.base.Status = &copied
}

func (m *AionrsManager) postMessagePromise(messageType string, data any) (any, error) {
	// TODO(refactor-go): Delegate to the worker pipe runtime once
	// BaseAgentManager/ForkTask exposes postMessagePromise() in Go.
	_ = messageType
	_ = data
	return nil, aionrsManagerTodo("wire worker postMessagePromise(%q)", messageType)
}

func aionrsManagerShouldSkipTransform(messageType string) bool {
	switch messageType {
	case aionrsManagerThoughtType, aionrsManagerFinishedType, aionrsManagerStartType, aionrsManagerFinishType:
		return true
	default:
		return false
	}
}

func aionrsManagerToChatResponseMessage(
	message commonadapter.IResponseMessage,
) commonchat.IResponseMessage {
	return commonchat.IResponseMessage{
		Type:           message.Type,
		Data:           message.Data,
		MsgID:          message.MsgID,
		ConversationID: message.ConversationID,
		Hidden:         message.Hidden,
	}
}

func aionrsManagerGetDatabase() (any, error) {
	return nil, aionrsManagerTodo("wire process/services/database/export.GetDatabase()")
}

func aionrsManagerCallMethod(receiver any, methodName string, args ...any) (_ any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("[AionrsManager] %s call failed: %v", methodName, recovered)
		}
	}()

	receiverValue := reflect.ValueOf(receiver)
	if !receiverValue.IsValid() || (receiverValue.Kind() == reflect.Pointer && receiverValue.IsNil()) {
		return nil, aionrsManagerTodo("cannot call database.%s() on <nil>", methodName)
	}

	method := receiverValue.MethodByName(methodName)
	if !method.IsValid() {
		return nil, aionrsManagerTodo("wire database.%s()", methodName)
	}

	methodType := method.Type()
	if methodType.NumIn() != len(args) {
		return nil, fmt.Errorf(
			"[AionrsManager] database.%s expects %d args, got %d",
			methodName,
			methodType.NumIn(),
			len(args),
		)
	}

	methodArgs := make([]reflect.Value, len(args))
	for index, argument := range args {
		targetType := methodType.In(index)
		if argument == nil {
			methodArgs[index] = reflect.Zero(targetType)
			continue
		}

		value := reflect.ValueOf(argument)
		if value.Type().AssignableTo(targetType) {
			methodArgs[index] = value
			continue
		}
		if value.Type().ConvertibleTo(targetType) {
			methodArgs[index] = value.Convert(targetType)
			continue
		}
		if targetType.Kind() == reflect.Interface {
			methodArgs[index] = value
			continue
		}

		return nil, fmt.Errorf(
			"[AionrsManager] cannot pass %s to database.%s arg %d (%s)",
			value.Type(),
			methodName,
			index,
			targetType,
		)
	}

	results := method.Call(methodArgs)
	switch len(results) {
	case 0:
		return nil, nil
	case 1:
		return results[0].Interface(), nil
	default:
		last := results[len(results)-1]
		if last.IsValid() {
			if callErr, ok := last.Interface().(error); ok && callErr != nil {
				return nil, callErr
			}
		}
		return results[0].Interface(), nil
	}
}

func aionrsManagerResultData(result any) any {
	return aionrsManagerAsMap(result)["data"]
}

func aionrsManagerResultSuccess(result any) bool {
	raw := aionrsManagerAsMap(result)
	success, exists := raw["success"]
	if !exists {
		return raw["data"] != nil
	}

	switch typed := success.(type) {
	case bool:
		return typed
	case string:
		return typed == "true"
	default:
		return success != nil
	}
}

func aionrsManagerAsMap(value any) map[string]any {
	if value == nil {
		return map[string]any{}
	}

	if typed, ok := value.(map[string]any); ok {
		cloned := make(map[string]any, len(typed))
		for key, item := range typed {
			cloned[key] = item
		}
		return cloned
	}

	decoded, ok := decodeJSONCompatible[map[string]any](value)
	if !ok {
		return map[string]any{}
	}

	return decoded
}

func aionrsManagerAnySlice(value any) []any {
	if value == nil {
		return nil
	}

	if typed, ok := value.([]any); ok {
		return append([]any(nil), typed...)
	}

	if decoded, ok := decodeJSONCompatible[[]any](value); ok {
		return decoded
	}

	current := reflect.ValueOf(value)
	for current.IsValid() && (current.Kind() == reflect.Pointer || current.Kind() == reflect.Interface) {
		if current.IsNil() {
			return nil
		}
		current = current.Elem()
	}

	if !current.IsValid() || (current.Kind() != reflect.Slice && current.Kind() != reflect.Array) {
		return nil
	}

	items := make([]any, 0, current.Len())
	for index := 0; index < current.Len(); index++ {
		items = append(items, current.Index(index).Interface())
	}

	return items
}

func aionrsManagerHistoryLine(message any) string {
	raw := aionrsManagerAsMap(message)
	if aionrsManagerLookupString(raw, "type") != string(commonchat.TMessageTypeText) {
		return ""
	}

	contentText := ""
	if content, ok := raw["content"].(map[string]any); ok {
		contentText = aionrsManagerLookupString(content, "content")
	} else {
		contentText = aionrsManagerLookupString(raw, "content")
	}

	position := aionrsManagerLookupString(raw, "position")
	role := "Assistant"
	if position == string(commonchat.MessagePositionRight) {
		role = "User"
	}

	return role + ": " + contentText
}

func aionrsManagerSuffixRunes(value string, limit int) string {
	if limit <= 0 || value == "" {
		return ""
	}

	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}

	return string(runes[len(runes)-limit:])
}

func aionrsManagerLookupString(object map[string]any, key string) string {
	if object == nil {
		return ""
	}

	raw, exists := object[key]
	if !exists || raw == nil {
		return ""
	}

	if typed, ok := raw.(string); ok {
		return typed
	}

	return fmt.Sprint(raw)
}

func newAionrsManagerUUID() string {
	return fmt.Sprintf("aionrs-%d", time.Now().UnixNano())
}

func aionrsManagerStringPtr(value string) *string {
	if value == "" {
		return nil
	}

	copied := value
	return &copied
}

func aionrsManagerCloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	copied := *value
	return &copied
}

func aionrsManagerStringValue(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func aionrsManagerInt64Ptr(value int64) *int64 {
	if value == 0 {
		return nil
	}

	copied := value
	return &copied
}

func aionrsManagerMessagePositionPtr(
	value commonchat.MessagePosition,
) *commonchat.MessagePosition {
	copied := value
	return &copied
}

func aionrsManagerTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
