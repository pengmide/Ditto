/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	commonadapter "ditto-golang/src/common/adapter"
	commonchat "ditto-golang/src/common/chat"
	commonconfig "ditto-golang/src/common/config"
	commonTypes "ditto-golang/src/common/types"
	processutils "ditto-golang/src/process/utils"
)

// This file mirrors src/process/task/OpenClawAgentManager.ts.
//
// TODO(refactor-go): Replace the runtime placeholders below with direct calls
// into golang/src/process/agent/openclaw once that package exposes the
// OpenClawAgent-level runtime used by the TS source.
// TODO(refactor-go): Wire process/services/database.GetDatabase,
// process/services/cron/SkillSuggestWatcher, and process/team/teamEventBus once
// those Go mirrors are available.

// OpenClawAgentManagerData mirrors src/process/task/OpenClawAgentManager.ts
// OpenClawAgentManagerData.
type OpenClawAgentManagerData struct {
	ConversationID string                              `json:"conversation_id"`
	Workspace      *string                             `json:"workspace,omitempty"`
	Backend        *commonTypes.AcpBackendAll          `json:"backend,omitempty"`
	AgentName      *string                             `json:"agentName,omitempty"`
	Gateway        *commonconfig.OpenClawGatewayConfig `json:"gateway,omitempty"`
	SessionKey     *string                             `json:"sessionKey,omitempty"`
	YoloMode       *bool                               `json:"yoloMode,omitempty"`
}

// OpenClawAgentManagerSendMessageInput mirrors the TS sendMessage payload.
type OpenClawAgentManagerSendMessageInput struct {
	Content      string   `json:"content"`
	AgentContent *string  `json:"agentContent,omitempty"`
	Files        []string `json:"files,omitempty"`
	MsgID        string   `json:"msg_id,omitempty"`
	Hidden       bool     `json:"hidden,omitempty"`
	Silent       bool     `json:"silent,omitempty"`
}

// OpenClawAgentManagerDiagnostics mirrors getDiagnostics().
type OpenClawAgentManagerDiagnostics struct {
	Workspace        string                     `json:"workspace"`
	Backend          *commonTypes.AcpBackendAll `json:"backend,omitempty"`
	AgentName        *string                    `json:"agentName,omitempty"`
	CLIPath          *string                    `json:"cliPath,omitempty"`
	GatewayHost      *string                    `json:"gatewayHost,omitempty"`
	GatewayPort      int                        `json:"gatewayPort"`
	ConversationID   string                     `json:"conversation_id"`
	IsConnected      bool                       `json:"isConnected"`
	HasActiveSession bool                       `json:"hasActiveSession"`
	SessionKey       *string                    `json:"sessionKey,omitempty"`
}

type openClawManagerPermissionSignal struct {
	SessionID string                               `json:"sessionId"`
	ToolCall  openClawManagerPermissionToolCall    `json:"toolCall"`
	Options   []openClawManagerPermissionOptionRaw `json:"options"`
}

type openClawManagerPermissionToolCall struct {
	ToolCallID string         `json:"toolCallId"`
	Title      *string        `json:"title,omitempty"`
	Kind       *string        `json:"kind,omitempty"`
	RawInput   map[string]any `json:"rawInput,omitempty"`
}

type openClawManagerPermissionOptionRaw struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

type openClawManagerSendMessagePayload struct {
	Content string   `json:"content"`
	Files   []string `json:"files,omitempty"`
	MsgID   string   `json:"msg_id,omitempty"`
}

type openClawManagerConfirmMessagePayload struct {
	ConfirmKey string `json:"confirmKey"`
	CallID     string `json:"callId"`
}

// OpenClawAgentManager mirrors src/process/task/OpenClawAgentManager.ts
// OpenClawAgentManager.
type OpenClawAgentManager struct {
	mu sync.Mutex

	base *BaseAgentManager[OpenClawAgentManagerData, string]

	Workspace      string
	ConversationID string
	Status         AgentStatus

	options        OpenClawAgentManagerData
	isFirstMessage bool

	// TODO(refactor-go): Replace this placeholder with
	// *openclaw.OpenClawAgent once golang/src/process/agent/openclaw exposes it.
	agent any

	bootstrapDone chan struct{}
	bootstrapErr  error
	bootstrapping bool
}

// NewOpenClawAgentManager mirrors new OpenClawAgentManager(...).
func NewOpenClawAgentManager(data OpenClawAgentManagerData) *OpenClawAgentManager {
	workspace := ""
	if data.Workspace != nil {
		workspace = *data.Workspace
	}

	base := NewBaseAgentManager[OpenClawAgentManagerData, string](
		AgentTypeOpenClawGateway,
		data,
		NewIpcAgentEventEmitter[string](),
		false,
	)
	base.Workspace = workspace
	base.ConversationID = data.ConversationID

	manager := &OpenClawAgentManager{
		base:           base,
		Workspace:      workspace,
		ConversationID: data.ConversationID,
		Status:         AgentStatusPending,
		options:        data,
		isFirstMessage: true,
	}

	manager.syncBaseStatus()
	manager.createBootstrap(data)

	return manager
}

func (m *OpenClawAgentManager) createBootstrap(data OpenClawAgentManagerData) {
	done := make(chan struct{})

	m.mu.Lock()
	m.bootstrapDone = done
	m.bootstrapErr = nil
	m.bootstrapping = true
	m.mu.Unlock()

	go func() {
		agent, err := m.initAgent(data)

		m.mu.Lock()
		m.agent = agent
		m.bootstrapErr = err
		m.bootstrapping = false
		close(done)
		m.mu.Unlock()
	}()
}

func (m *OpenClawAgentManager) awaitBootstrap() error {
	m.mu.Lock()
	done := m.bootstrapDone
	m.mu.Unlock()

	if done != nil {
		<-done
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	return m.bootstrapErr
}

func (m *OpenClawAgentManager) initAgent(data OpenClawAgentManagerData) (any, error) {
	workingDir := strings.TrimSpace(openClawManagerStringValue(data.Workspace))
	if workingDir == "" {
		cwd, err := os.Getwd()
		if err == nil {
			workingDir = cwd
		}
	}

	gatewayPort := openClawManagerDefaultGatewayPort
	if data.Gateway != nil && data.Gateway.Port != nil {
		gatewayPort = *data.Gateway.Port
	}

	_ = workingDir
	_ = gatewayPort

	// TODO(refactor-go): Replace this placeholder with the direct runtime mirror:
	//
	// config := openclaw.OpenClawAgentConfig{
	//   ID: data.ConversationID,
	//   WorkingDir: workingDir,
	//   Gateway: ... with default port 18789,
	//   Extra: {
	//     Workspace: data.Workspace,
	//     SessionKey: data.SessionKey,
	//     YoloMode: data.YoloMode,
	//   },
	//   OnStreamEvent: m.handleStreamEvent,
	//   OnSignalEvent: m.handleSignalEvent,
	//   OnSessionKeyUpdate: m.handleSessionKeyUpdate,
	// }
	// agent := openclaw.NewOpenClawAgent(config)
	// if err := agent.Start(); err != nil { ... }
	err := openClawManagerTodo("wire process/agent/openclaw startup for conversation %q", data.ConversationID)
	m.emitErrorMessage(fmt.Sprintf("Failed to start OpenClaw agent: %s", openClawManagerErrorText(err)))
	return nil, err
}

func (m *OpenClawAgentManager) handleStreamEvent(message commonadapter.IResponseMessage) {
	msg := message
	msg.ConversationID = m.ConversationID

	switch msg.Type {
	case openClawManagerContentType,
		openClawManagerAgentStatusType,
		openClawManagerAcpToolCallType,
		openClawManagerPlanType:
		m.setStatus(AgentStatusFinished)
	}

	tMessage := commonchat.TransformMessage(openClawManagerToChatResponseMessage(msg))
	if tMessage != nil {
		if (msg.Type == openClawManagerContentType || msg.Type == openClawManagerAgentStatusType) && msg.MsgID != "" {
			backend := string(AgentTypeOpenClawGateway)
			processutils.AddOrUpdateMessage(m.ConversationID, tMessage, &backend)
		} else {
			processutils.AddMessage(m.ConversationID, tMessage)
		}
	}

	m.emitOpenclawConversationMessage(msg)
	m.emitUnifiedConversationMessage(msg)

	// TODO(refactor-go): Mirror teamEventBus.emit("responseStream", msg) once
	// golang/src/process/team/teamEventBus.go exposes Emit().

	taskEmitChannelAgentMessage(m.ConversationID, msg)
}

func (m *OpenClawAgentManager) handleSignalEvent(message commonadapter.IResponseMessage) {
	msg := message
	msg.ConversationID = m.ConversationID

	if msg.Type == openClawManagerPermissionType {
		if confirmation, ok := m.buildPermissionConfirmation(msg.Data); ok {
			m.addConfirmation(confirmation)
			return
		}
	}

	if msg.Type == openClawManagerFinishType {
		taskCronBusyGuardSetProcessing(m.ConversationID, false)

		// TODO(refactor-go): Mirror skillSuggestWatcher.onFinish(conversationID)
		// once golang/src/process/services/cron/SkillSuggestWatcher.go is
		// migrated.
	}

	m.emitOpenclawConversationMessage(msg)
	m.emitUnifiedConversationMessage(msg)

	// TODO(refactor-go): Mirror teamEventBus.emit("responseStream", msg) once
	// golang/src/process/team/teamEventBus.go exposes Emit().

	taskEmitChannelAgentMessage(m.ConversationID, msg)
}

func (m *OpenClawAgentManager) handleSessionKeyUpdate(sessionKey string) {
	m.saveSessionKey(sessionKey)
}

func (m *OpenClawAgentManager) saveSessionKey(sessionKey string) {
	// TODO(refactor-go): Mirror:
	// db := getDatabase()
	// result := db.getConversation(conversationID)
	// if result.success && result.data.type === "openclaw-gateway" {
	//   db.updateConversation(conversationID, { extra: { ...conversation.extra, sessionKey } })
	// }
	_ = sessionKey
}

// SendMessage mirrors OpenClawAgentManager.sendMessage().
func (m *OpenClawAgentManager) SendMessage(data OpenClawAgentManagerSendMessageInput) (any, error) {
	taskCronBusyGuardSetProcessing(m.ConversationID, true)
	m.setStatus(AgentStatusRunning)

	if m.base != nil {
		if _, err := m.base.SendMessage(data); err != nil {
			taskCronBusyGuardSetProcessing(m.ConversationID, false)
			m.setStatus(AgentStatusFinished)
			return nil, err
		}
	}

	if err := m.awaitBootstrap(); err != nil {
		taskCronBusyGuardSetProcessing(m.ConversationID, false)
		m.setStatus(AgentStatusFinished)

		errorMsg := openClawManagerErrorText(err)
		m.emitErrorMessage(fmt.Sprintf("Failed to send message: %s", errorMsg))
		return nil, err
	}

	if data.MsgID != "" && data.Content != "" && !data.Silent {
		processutils.AddMessage(m.ConversationID, m.buildOutgoingUserMessage(data))
	}

	contentToSend := data.Content
	if data.AgentContent != nil && *data.AgentContent != "" {
		contentToSend = *data.AgentContent
	}

	result, err := m.dispatchSendMessage(openClawManagerSendMessagePayload{
		Content: contentToSend,
		Files:   append([]string(nil), data.Files...),
		MsgID:   data.MsgID,
	})
	if err != nil {
		taskCronBusyGuardSetProcessing(m.ConversationID, false)
		m.setStatus(AgentStatusFinished)

		errorMsg := openClawManagerErrorText(err)
		m.emitErrorMessage(fmt.Sprintf("Failed to send message: %s", errorMsg))
		return nil, err
	}

	m.mu.Lock()
	m.isFirstMessage = false
	m.mu.Unlock()

	return result, nil
}

// Confirm mirrors OpenClawAgentManager.confirm().
func (m *OpenClawAgentManager) Confirm(id string, callID string, data string) error {
	if m.base != nil {
		m.base.Confirm(id, callID, data)
	}

	if err := m.awaitBootstrap(); err != nil {
		return err
	}

	return m.dispatchConfirmMessage(openClawManagerConfirmMessagePayload{
		ConfirmKey: data,
		CallID:     callID,
	})
}

func (m *OpenClawAgentManager) emitErrorMessage(errorText string) {
	message := commonadapter.IResponseMessage{
		Type:           openClawManagerErrorType,
		ConversationID: m.ConversationID,
		MsgID:          newOpenClawManagerUUID(),
		Data:           errorText,
	}

	tMessage := commonchat.TransformMessage(openClawManagerToChatResponseMessage(message))
	if tMessage != nil {
		processutils.AddMessage(m.ConversationID, tMessage)
	}

	m.emitOpenclawConversationMessage(message)
	m.emitUnifiedConversationMessage(message)
}

// EnsureYoloMode mirrors the TS behavior: it reports whether the agent was
// started with yoloMode enabled.
func (m *OpenClawAgentManager) EnsureYoloMode() bool {
	return boolValue(m.options.YoloMode)
}

// Stop mirrors OpenClawAgentManager.stop().
func (m *OpenClawAgentManager) Stop() (any, error) {
	if m.base != nil {
		if _, err := m.base.Stop(); err != nil {
			return nil, err
		}
	}

	// TODO(refactor-go): Replace with direct openclaw agent stop once the
	// runtime package is migrated. Keep the nil path as a no-op, matching the TS
	// optional chaining behavior.
	return nil, nil
}

// Kill mirrors OpenClawAgentManager.kill().
func (m *OpenClawAgentManager) Kill(reason ...AgentKillReason) {
	_ = reason

	// TODO(refactor-go): Replace with direct openclaw agent kill once the
	// runtime package is migrated.
	// TODO(refactor-go): Mirror the BaseAgentManager/ForkTask kill path once the
	// Go base class exposes it.

	taskCronBusyGuardSetProcessing(m.ConversationID, false)
	m.setStatus(AgentStatusFinished)
}

// GetDiagnostics mirrors OpenClawAgentManager.getDiagnostics().
func (m *OpenClawAgentManager) GetDiagnostics() OpenClawAgentManagerDiagnostics {
	var cliPath *string
	var gatewayHost *string
	gatewayPort := openClawManagerDefaultGatewayPort

	if m.options.Gateway != nil {
		cliPath = m.options.Gateway.CliPath
		gatewayHost = m.options.Gateway.Host
		if m.options.Gateway.Port != nil {
			gatewayPort = *m.options.Gateway.Port
		}
	}

	// TODO(refactor-go): Replace the runtime-defaulted fields below with direct
	// reads from the migrated OpenClawAgent:
	// - agent.isConnected
	// - agent.hasActiveSession
	// - agent.currentSessionKey
	return OpenClawAgentManagerDiagnostics{
		Workspace:        m.Workspace,
		Backend:          m.options.Backend,
		AgentName:        m.options.AgentName,
		CLIPath:          cliPath,
		GatewayHost:      gatewayHost,
		GatewayPort:      gatewayPort,
		ConversationID:   m.ConversationID,
		IsConnected:      false,
		HasActiveSession: false,
		SessionKey:       nil,
	}
}

func (m *OpenClawAgentManager) addConfirmation(data commonchat.IConfirmation[string]) {
	if m.base == nil {
		return
	}

	if m.base.yoloMode && len(data.Options) > 0 {
		autoOption := data.Options[0]
		go func() {
			time.Sleep(50 * time.Millisecond)
			if err := m.Confirm(data.ID, data.CallID, autoOption.Value); err != nil {
				log.Printf("[OpenClawAgentManager] Failed to auto-confirm %q (%s): %v", data.ID, data.CallID, err)
			}
		}()
		return
	}

	m.mu.Lock()
	index := -1
	for i, confirmation := range m.base.confirmations {
		if confirmation.ID == data.ID {
			index = i
			break
		}
	}

	if index >= 0 {
		m.base.confirmations[index] = baseAgentMergeConfirmation(m.base.confirmations[index], data)
		m.mu.Unlock()

		if m.base.emitter != nil {
			m.base.emitter.EmitConfirmationUpdate(m.ConversationID, data)
		}
		return
	}

	m.base.confirmations = append(m.base.confirmations, data)
	m.mu.Unlock()

	if m.base.emitter != nil {
		m.base.emitter.EmitConfirmationAdd(m.ConversationID, data)
	}
}

func (m *OpenClawAgentManager) buildPermissionConfirmation(
	value any,
) (commonchat.IConfirmation[string], bool) {
	permission, ok := decodeJSONCompatible[openClawManagerPermissionSignal](value)
	if !ok || permission.ToolCall.ToolCallID == "" {
		return commonchat.IConfirmation[string]{}, false
	}

	title := "Permission Required"
	if permission.ToolCall.Title != nil && *permission.ToolCall.Title != "" {
		title = *permission.ToolCall.Title
	}

	options := make([]commonchat.IConfirmationOption[string], 0, len(permission.Options))
	for _, option := range permission.Options {
		options = append(options, commonchat.IConfirmationOption[string]{
			Label: option.Name,
			Value: option.OptionID,
		})
	}

	return commonchat.IConfirmation[string]{
		ID:          permission.ToolCall.ToolCallID,
		CallID:      permission.ToolCall.ToolCallID,
		Title:       &title,
		Description: openClawManagerMarshalPermissionDescription(permission.ToolCall.RawInput),
		Options:     options,
	}, true
}

func (m *OpenClawAgentManager) buildOutgoingUserMessage(
	data OpenClawAgentManagerSendMessageInput,
) commonchat.TMessage {
	now := time.Now().UnixMilli()

	return &commonchat.IMessageText{
		IMessage: commonchat.IMessage[commonchat.IMessageTextContent]{
			IMessageBase: commonchat.IMessageBase{
				ID:             data.MsgID,
				MsgID:          openClawManagerStringPtr(data.MsgID),
				ConversationID: m.ConversationID,
				Type:           commonchat.TMessageTypeText,
				CreatedAt:      openClawManagerInt64Ptr(now),
				Position:       openClawManagerMessagePositionPtr(commonchat.MessagePositionRight),
				Hidden:         openClawManagerBoolPtr(data.Hidden),
			},
			Content: commonchat.IMessageTextContent{
				Content: data.Content,
			},
		},
	}
}

func (m *OpenClawAgentManager) dispatchSendMessage(
	payload openClawManagerSendMessagePayload,
) (any, error) {
	_ = payload

	// TODO(refactor-go): Replace this placeholder with the direct runtime call:
	// return m.agent.SendMessage(...)
	return nil, openClawManagerTodo("wire process/agent/openclaw sendMessage for conversation %q", m.ConversationID)
}

func (m *OpenClawAgentManager) dispatchConfirmMessage(
	payload openClawManagerConfirmMessagePayload,
) error {
	_ = payload

	// TODO(refactor-go): Replace this placeholder with the direct runtime call:
	// return m.agent.ConfirmMessage(...)
	return openClawManagerTodo("wire process/agent/openclaw confirmMessage for conversation %q", m.ConversationID)
}

func (m *OpenClawAgentManager) emitOpenclawConversationMessage(message commonadapter.IResponseMessage) {
	if err := commonadapter.OpenclawConversation.ResponseStream.Emit(message); err != nil {
		log.Printf("[OpenClawAgentManager] Failed to emit OpenClaw response stream message %q: %v", message.Type, err)
	}
}

func (m *OpenClawAgentManager) emitUnifiedConversationMessage(message commonadapter.IResponseMessage) {
	if err := commonadapter.Conversation.ResponseStream.Emit(message); err != nil {
		log.Printf("[OpenClawAgentManager] Failed to emit unified response stream message %q: %v", message.Type, err)
	}
}

func (m *OpenClawAgentManager) setStatus(status AgentStatus) {
	m.mu.Lock()
	m.Status = status
	m.mu.Unlock()
	m.syncBaseStatus()
}

func (m *OpenClawAgentManager) syncBaseStatus() {
	if m.base == nil {
		return
	}

	m.mu.Lock()
	status := m.Status
	m.mu.Unlock()

	copied := status
	m.base.Status = &copied
}

func openClawManagerToChatResponseMessage(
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

func openClawManagerMarshalPermissionDescription(rawInput map[string]any) string {
	if rawInput == nil {
		rawInput = map[string]any{}
	}

	encoded, err := json.Marshal(rawInput)
	if err != nil {
		return "{}"
	}

	return string(encoded)
}

func openClawManagerErrorText(err any) string {
	if err == nil {
		return ""
	}

	if typed, ok := err.(error); ok && typed != nil {
		return typed.Error()
	}

	encoded, marshalErr := json.Marshal(err)
	if marshalErr == nil {
		return string(encoded)
	}

	return fmt.Sprint(err)
}

func newOpenClawManagerUUID() string {
	return fmt.Sprintf("openclaw-%d", time.Now().UnixNano())
}

func openClawManagerStringPtr(value string) *string {
	if value == "" {
		return nil
	}

	return &value
}

func openClawManagerStringValue(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func openClawManagerInt64Ptr(value int64) *int64 {
	return &value
}

func openClawManagerMessagePositionPtr(
	value commonchat.MessagePosition,
) *commonchat.MessagePosition {
	return &value
}

func openClawManagerBoolPtr(value bool) *bool {
	if !value {
		return nil
	}

	return &value
}

func openClawManagerTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}

const (
	openClawManagerContentType        = "content"
	openClawManagerAgentStatusType    = "agent_status"
	openClawManagerAcpToolCallType    = "acp_tool_call"
	openClawManagerPlanType           = "plan"
	openClawManagerPermissionType     = "acp_permission"
	openClawManagerFinishType         = "finish"
	openClawManagerErrorType          = "error"
	openClawManagerDefaultGatewayPort = 18789
)
