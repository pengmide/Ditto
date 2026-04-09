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
	"sync"
	"time"

	commonadapter "ditto-golang/src/common/adapter"
	commonchat "ditto-golang/src/common/chat"
	processutils "ditto-golang/src/process/utils"
)

// This file mirrors src/process/task/RemoteAgentManager.ts.
//
// TODO(refactor-go): Wire the following direct dependencies once their Go
// mirrors are migrated beyond placeholders:
// - process/services/database.GetDatabase
// - process/agent/remote.RemoteAgentCore
// - process/services/cron/SkillSuggestWatcher
// - process/team/teamEventBus
//
// This single-file pass preserves the manager behavior boundary and the direct
// integration call sites, but does not introduce local shims for those missing
// external capabilities.

// RemoteAgentManagerData mirrors src/process/task/RemoteAgentManager.ts
// RemoteAgentManagerData.
type RemoteAgentManagerData struct {
	ConversationID string  `json:"conversation_id"`
	Workspace      *string `json:"workspace,omitempty"`
	RemoteAgentID  string  `json:"remoteAgentId"`
	SessionKey     *string `json:"sessionKey,omitempty"`
	YoloMode       *bool   `json:"yoloMode,omitempty"`
}

// RemoteAgentManagerSendMessageInput mirrors RemoteAgentManager.sendMessage().
type RemoteAgentManagerSendMessageInput struct {
	Content      string   `json:"content"`
	AgentContent *string  `json:"agentContent,omitempty"`
	Files        []string `json:"files,omitempty"`
	MsgID        string   `json:"msg_id,omitempty"`
	Hidden       bool     `json:"hidden,omitempty"`
	Silent       bool     `json:"silent,omitempty"`
}

type remoteAgentManagerSendMessagePayload struct {
	Content string   `json:"content"`
	Files   []string `json:"files,omitempty"`
}

type remoteAgentManagerConfirmMessagePayload struct {
	ConfirmKey string `json:"confirmKey"`
	CallID     string `json:"callId"`
}

type remoteAgentManagerPermissionSignal struct {
	SessionID string                                  `json:"sessionId"`
	ToolCall  remoteAgentManagerPermissionToolCall    `json:"toolCall"`
	Options   []remoteAgentManagerPermissionOptionRaw `json:"options"`
}

type remoteAgentManagerPermissionToolCall struct {
	ToolCallID string         `json:"toolCallId"`
	Title      *string        `json:"title,omitempty"`
	Kind       *string        `json:"kind,omitempty"`
	RawInput   map[string]any `json:"rawInput,omitempty"`
}

type remoteAgentManagerPermissionOptionRaw struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

type remoteAgentManagerRemoteStatus string

const (
	remoteAgentManagerStatusConnected remoteAgentManagerRemoteStatus = "connected"
	remoteAgentManagerStatusError     remoteAgentManagerRemoteStatus = "error"
)

// RemoteAgentManager mirrors src/process/task/RemoteAgentManager.ts
// RemoteAgentManager.
type RemoteAgentManager struct {
	mu sync.Mutex

	base *BaseAgentManager[RemoteAgentManagerData, string]

	Workspace      string
	ConversationID string
	Status         AgentStatus

	options RemoteAgentManagerData

	// TODO(refactor-go): Replace this placeholder with
	// *remote.RemoteAgentCore once golang/src/process/agent/remote exposes it.
	core any

	bootstrapDone chan struct{}
	bootstrapErr  error
	bootstrapping bool
}

// NewRemoteAgentManager mirrors new RemoteAgentManager(...).
func NewRemoteAgentManager(data RemoteAgentManagerData) *RemoteAgentManager {
	workspace := ""
	if data.Workspace != nil {
		workspace = *data.Workspace
	}

	base := NewBaseAgentManager[RemoteAgentManagerData, string](
		AgentTypeRemote,
		data,
		NewIpcAgentEventEmitter[string](),
		false,
	)
	base.Workspace = workspace
	base.ConversationID = data.ConversationID

	manager := &RemoteAgentManager{
		base:           base,
		Workspace:      workspace,
		ConversationID: data.ConversationID,
		Status:         AgentStatusPending,
		options:        data,
	}

	manager.syncBaseStatus()
	manager.createBootstrap(data)

	return manager
}

func (m *RemoteAgentManager) createBootstrap(data RemoteAgentManagerData) {
	done := make(chan struct{})

	m.mu.Lock()
	m.bootstrapDone = done
	m.bootstrapErr = nil
	m.bootstrapping = true
	m.mu.Unlock()

	go func() {
		core, err := m.initCore(data)

		m.mu.Lock()
		m.core = core
		m.bootstrapErr = err
		m.bootstrapping = false
		close(done)
		m.mu.Unlock()
	}()
}

func (m *RemoteAgentManager) awaitBootstrap() error {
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

func (m *RemoteAgentManager) initCore(data RemoteAgentManagerData) (any, error) {
	// TODO(refactor-go): Mirror the TS initialization flow directly:
	// db := getDatabase()
	// remoteConfig := db.getRemoteAgent(data.RemoteAgentID)
	// if !remoteConfig { throw new Error(...) }
	// core := remote.NewRemoteAgentCore({
	//   conversationId: data.ConversationID,
	//   remoteConfig,
	//   sessionKey: data.SessionKey,
	//   onStreamEvent: m.handleStreamEvent,
	//   onSignalEvent: m.handleSignalEvent,
	//   onSessionKeyUpdate: m.handleSessionKeyUpdate,
	// })
	// if err := core.Start(); err != nil { ... }
	err := remoteAgentManagerTodo(
		"wire process/services/database.GetDatabase and process/agent/remote.RemoteAgentCore startup for conversation %q",
		data.ConversationID,
	)

	m.updateRemoteAgentStatus(data.RemoteAgentID, remoteAgentManagerStatusError)
	m.emitErrorMessage(fmt.Sprintf("Failed to start remote agent: %s", remoteAgentManagerErrorText(err)))

	return nil, err
}

func (m *RemoteAgentManager) handleStreamEvent(message commonadapter.IResponseMessage) {
	msg := message
	msg.ConversationID = m.ConversationID

	switch msg.Type {
	case remoteAgentManagerContentType,
		remoteAgentManagerAgentStatusType,
		remoteAgentManagerAcpToolCallType,
		remoteAgentManagerPlanType:
		m.setStatus(AgentStatusFinished)
	}

	tMessage := commonchat.TransformMessage(remoteAgentManagerToChatResponseMessage(msg))
	if tMessage != nil {
		if (msg.Type == remoteAgentManagerContentType || msg.Type == remoteAgentManagerAgentStatusType) && msg.MsgID != "" {
			processutils.AddOrUpdateMessage(m.ConversationID, tMessage, nil)
		} else {
			processutils.AddMessage(m.ConversationID, tMessage)
		}
	}

	m.emitUnifiedConversationMessage(msg)

	// TODO(refactor-go): Mirror teamEventBus.emit("responseStream", msg) once
	// golang/src/process/team/teamEventBus.go exposes Emit().

	taskEmitChannelAgentMessage(m.ConversationID, msg)
}

func (m *RemoteAgentManager) handleSignalEvent(message commonadapter.IResponseMessage) {
	msg := message
	msg.ConversationID = m.ConversationID

	if msg.Type == remoteAgentManagerPermissionType {
		if confirmation, ok := m.buildPermissionConfirmation(msg.Data); ok {
			m.addConfirmation(confirmation)
			return
		}
	}

	if msg.Type == remoteAgentManagerFinishType {
		taskCronBusyGuardSetProcessing(m.ConversationID, false)

		// TODO(refactor-go): Mirror skillSuggestWatcher.onFinish(conversationID)
		// once golang/src/process/services/cron/SkillSuggestWatcher.go is
		// migrated.
	}

	m.emitUnifiedConversationMessage(msg)

	// TODO(refactor-go): Mirror teamEventBus.emit("responseStream", msg) once
	// golang/src/process/team/teamEventBus.go exposes Emit().

	taskEmitChannelAgentMessage(m.ConversationID, msg)
}

func (m *RemoteAgentManager) handleSessionKeyUpdate(sessionKey string) {
	m.saveSessionKey(sessionKey)
}

func (m *RemoteAgentManager) saveSessionKey(sessionKey string) {
	_ = sessionKey

	// TODO(refactor-go): Mirror:
	// db := getDatabase()
	// result := db.getConversation(conversationID)
	// if result.success && result.data.type === "remote" {
	//   db.updateConversation(conversationID, { extra: { ...conversation.extra, sessionKey } })
	// }
}

func (m *RemoteAgentManager) updateRemoteAgentStatus(
	remoteAgentID string,
	status remoteAgentManagerRemoteStatus,
) {
	_ = remoteAgentID
	_ = status

	// TODO(refactor-go): Mirror:
	// db := getDatabase()
	// db.updateRemoteAgent(remoteAgentID, {
	//   status,
	//   ...(status === "connected" ? { last_connected_at: Date.now() } : {}),
	// })
	//
	// Keep failures silent, matching the TS cached-display-hint behavior.
}

// SendMessage mirrors RemoteAgentManager.sendMessage().
func (m *RemoteAgentManager) SendMessage(data RemoteAgentManagerSendMessageInput) (any, error) {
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

		errorMsg := remoteAgentManagerErrorText(err)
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

	result, err := m.dispatchSendMessage(remoteAgentManagerSendMessagePayload{
		Content: contentToSend,
		Files:   append([]string(nil), data.Files...),
	})
	if err != nil {
		taskCronBusyGuardSetProcessing(m.ConversationID, false)
		m.setStatus(AgentStatusFinished)

		errorMsg := remoteAgentManagerErrorText(err)
		m.emitErrorMessage(fmt.Sprintf("Failed to send message: %s", errorMsg))
		return nil, err
	}

	return result, nil
}

// Confirm mirrors RemoteAgentManager.confirm().
func (m *RemoteAgentManager) Confirm(id string, callID string, data string) error {
	if m.base != nil {
		m.base.Confirm(id, callID, data)
	}

	if err := m.awaitBootstrap(); err != nil {
		return err
	}

	return m.dispatchConfirmMessage(remoteAgentManagerConfirmMessagePayload{
		ConfirmKey: data,
		CallID:     callID,
	})
}

func (m *RemoteAgentManager) emitErrorMessage(errorText string) {
	message := commonadapter.IResponseMessage{
		Type:           remoteAgentManagerErrorType,
		ConversationID: m.ConversationID,
		MsgID:          newRemoteAgentManagerUUID(),
		Data:           errorText,
	}

	tMessage := commonchat.TransformMessage(remoteAgentManagerToChatResponseMessage(message))
	if tMessage != nil {
		processutils.AddMessage(m.ConversationID, tMessage)
	}

	m.emitUnifiedConversationMessage(message)

	// TODO(refactor-go): Mirror teamEventBus.emit("responseStream", message)
	// once golang/src/process/team/teamEventBus.go exposes Emit().
}

// EnsureYoloMode mirrors the TS behavior: it reports whether the agent was
// started with yoloMode enabled.
func (m *RemoteAgentManager) EnsureYoloMode() bool {
	return remoteAgentManagerBoolValue(m.options.YoloMode)
}

// Stop mirrors RemoteAgentManager.stop().
func (m *RemoteAgentManager) Stop() (any, error) {
	if m.base != nil {
		if _, err := m.base.Stop(); err != nil {
			return nil, err
		}
	}

	m.mu.Lock()
	core := m.core
	m.mu.Unlock()

	if core == nil {
		return nil, nil
	}

	return nil, m.dispatchStop()
}

// Kill mirrors RemoteAgentManager.kill().
func (m *RemoteAgentManager) Kill(reason ...AgentKillReason) {
	_ = reason

	m.mu.Lock()
	core := m.core
	m.mu.Unlock()

	if core != nil {
		if err := m.dispatchKill(); err != nil {
			log.Printf("[RemoteAgentManager] Failed to kill remote agent core: %v", err)
		}
	}

	taskCronBusyGuardSetProcessing(m.ConversationID, false)
	m.setStatus(AgentStatusFinished)
}

func (m *RemoteAgentManager) addConfirmation(data commonchat.IConfirmation[string]) {
	if m.base == nil {
		return
	}

	if m.base.yoloMode && len(data.Options) > 0 {
		autoOption := data.Options[0]
		go func() {
			time.Sleep(50 * time.Millisecond)
			if err := m.Confirm(data.ID, data.CallID, autoOption.Value); err != nil {
				log.Printf("[RemoteAgentManager] Failed to auto-confirm %q (%s): %v", data.ID, data.CallID, err)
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

func (m *RemoteAgentManager) buildPermissionConfirmation(
	value any,
) (commonchat.IConfirmation[string], bool) {
	permission, ok := remoteAgentManagerDecodeJSONCompatible[remoteAgentManagerPermissionSignal](value)
	if !ok || permission.ToolCall.ToolCallID == "" {
		return commonchat.IConfirmation[string]{}, false
	}

	title := remoteAgentManagerPermissionTitle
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
		Description: remoteAgentManagerMarshalPermissionDescription(permission.ToolCall.RawInput),
		Options:     options,
	}, true
}

func (m *RemoteAgentManager) buildOutgoingUserMessage(
	data RemoteAgentManagerSendMessageInput,
) commonchat.TMessage {
	now := time.Now().UnixMilli()

	return &commonchat.IMessageText{
		IMessage: commonchat.IMessage[commonchat.IMessageTextContent]{
			IMessageBase: commonchat.IMessageBase{
				ID:             data.MsgID,
				MsgID:          remoteAgentManagerStringPtr(data.MsgID),
				ConversationID: m.ConversationID,
				Type:           commonchat.TMessageTypeText,
				CreatedAt:      remoteAgentManagerInt64Ptr(now),
				Position:       remoteAgentManagerMessagePositionPtr(commonchat.MessagePositionRight),
				Hidden:         remoteAgentManagerBoolPtr(data.Hidden),
			},
			Content: commonchat.IMessageTextContent{
				Content: data.Content,
			},
		},
	}
}

func (m *RemoteAgentManager) dispatchSendMessage(
	payload remoteAgentManagerSendMessagePayload,
) (any, error) {
	_ = payload

	// TODO(refactor-go): Replace this placeholder with the direct runtime call:
	// return m.core.SendMessage(...)
	return nil, remoteAgentManagerTodo(
		"wire process/agent/remote.RemoteAgentCore sendMessage for conversation %q",
		m.ConversationID,
	)
}

func (m *RemoteAgentManager) dispatchConfirmMessage(
	payload remoteAgentManagerConfirmMessagePayload,
) error {
	_ = payload

	// TODO(refactor-go): Replace this placeholder with the direct runtime call:
	// return m.core.ConfirmMessage(...)
	return remoteAgentManagerTodo(
		"wire process/agent/remote.RemoteAgentCore confirmMessage for conversation %q",
		m.ConversationID,
	)
}

func (m *RemoteAgentManager) dispatchStop() error {
	// TODO(refactor-go): Replace this placeholder with the direct runtime call:
	// return m.core.Stop()
	return remoteAgentManagerTodo(
		"wire process/agent/remote.RemoteAgentCore stop for conversation %q",
		m.ConversationID,
	)
}

func (m *RemoteAgentManager) dispatchKill() error {
	// TODO(refactor-go): Replace this placeholder with the direct runtime call:
	// m.core.Kill()
	return remoteAgentManagerTodo(
		"wire process/agent/remote.RemoteAgentCore kill for conversation %q",
		m.ConversationID,
	)
}

func (m *RemoteAgentManager) emitUnifiedConversationMessage(message commonadapter.IResponseMessage) {
	if err := commonadapter.Conversation.ResponseStream.Emit(message); err != nil {
		log.Printf("[RemoteAgentManager] Failed to emit unified response stream message %q: %v", message.Type, err)
	}
}

func (m *RemoteAgentManager) setStatus(status AgentStatus) {
	m.mu.Lock()
	m.Status = status
	m.mu.Unlock()
	m.syncBaseStatus()
}

func (m *RemoteAgentManager) syncBaseStatus() {
	if m.base == nil {
		return
	}

	m.mu.Lock()
	status := m.Status
	m.mu.Unlock()

	copied := status
	m.base.Status = &copied
}

func remoteAgentManagerToChatResponseMessage(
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

func remoteAgentManagerMarshalPermissionDescription(rawInput map[string]any) string {
	if rawInput == nil {
		rawInput = map[string]any{}
	}

	encoded, err := json.Marshal(rawInput)
	if err != nil {
		return "{}"
	}

	return string(encoded)
}

func remoteAgentManagerErrorText(err any) string {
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

func newRemoteAgentManagerUUID() string {
	return fmt.Sprintf("remote-%d", time.Now().UnixNano())
}

func remoteAgentManagerStringPtr(value string) *string {
	if value == "" {
		return nil
	}

	return &value
}

func remoteAgentManagerInt64Ptr(value int64) *int64 {
	return &value
}

func remoteAgentManagerMessagePositionPtr(
	value commonchat.MessagePosition,
) *commonchat.MessagePosition {
	return &value
}

func remoteAgentManagerBoolPtr(value bool) *bool {
	if !value {
		return nil
	}

	return &value
}

func remoteAgentManagerBoolValue(value *bool) bool {
	return value != nil && *value
}

func remoteAgentManagerDecodeJSONCompatible[T any](value any) (T, bool) {
	var decoded T
	if value == nil {
		return decoded, false
	}

	bytes, err := json.Marshal(value)
	if err != nil {
		return decoded, false
	}

	if err := json.Unmarshal(bytes, &decoded); err != nil {
		return decoded, false
	}

	return decoded, true
}

func remoteAgentManagerTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}

const (
	remoteAgentManagerContentType     = "content"
	remoteAgentManagerAgentStatusType = "agent_status"
	remoteAgentManagerAcpToolCallType = "acp_tool_call"
	remoteAgentManagerPlanType        = "plan"
	remoteAgentManagerPermissionType  = "acp_permission"
	remoteAgentManagerFinishType      = "finish"
	remoteAgentManagerErrorType       = "error"
	remoteAgentManagerPermissionTitle = "Permission Required"
)
