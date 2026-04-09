/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import (
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	commonadapter "ditto-golang/src/common/adapter"
	commonchat "ditto-golang/src/common/chat"
	processutils "ditto-golang/src/process/utils"
)

// This file mirrors src/process/task/NanoBotAgentManager.ts.
//
// TODO(refactor-go): Replace the local runtime placeholders with direct imports
// from golang/src/process/agent/nanobot once that package is migrated.
// TODO(refactor-go): Wire skillSuggestWatcher.onFinish and teamEventBus.emit
// once those exports are available from their Go mirrors.

// NanoBotAgentManagerData mirrors src/process/task/NanoBotAgentManager.ts
// NanoBotAgentManagerData.
type NanoBotAgentManagerData struct {
	ConversationID    string   `json:"conversation_id"`
	Workspace         *string  `json:"workspace,omitempty"`
	CustomWorkspace   *bool    `json:"customWorkspace,omitempty"`
	EnabledSkills     []string `json:"enabledSkills,omitempty"`
	PresetAssistantID *string  `json:"presetAssistantId,omitempty"`
	YoloMode          *bool    `json:"yoloMode,omitempty"`
}

// NanoBotAgentManagerSendMessageInput mirrors the TS sendMessage payload.
type NanoBotAgentManagerSendMessageInput struct {
	Content string   `json:"content"`
	Files   []string `json:"files,omitempty"`
	MsgID   string   `json:"msg_id,omitempty"`
	Hidden  bool     `json:"hidden,omitempty"`
	Silent  bool     `json:"silent,omitempty"`
}

// NanoBotAgentManagerSendMessageResult mirrors the TS
// { success: true, data: null } response.
type NanoBotAgentManagerSendMessageResult struct {
	Success bool `json:"success"`
	Data    any  `json:"data"`
}

// NanoBotAgentManager mirrors src/process/task/NanoBotAgentManager.ts
// NanoBotAgentManager.
type NanoBotAgentManager struct {
	mu sync.Mutex

	base *BaseAgentManager[NanoBotAgentManagerData, any]

	Workspace      string
	ConversationID string
	Status         AgentStatus

	// TODO(refactor-go): Replace this placeholder with
	// *nanobot.NanobotAgent once golang/src/process/agent/nanobot is migrated.
	agent any

	bootstrapDone chan struct{}
	bootstrapErr  error
	bootstrapping bool
}

// NewNanoBotAgentManager mirrors new NanoBotAgentManager(...).
func NewNanoBotAgentManager(data NanoBotAgentManagerData) *NanoBotAgentManager {
	workspace := ""
	if data.Workspace != nil {
		workspace = *data.Workspace
	}

	base := NewBaseAgentManager[NanoBotAgentManagerData, any](
		AgentTypeNanobot,
		data,
		NewIpcAgentEventEmitter[any](),
		false,
	)
	base.Workspace = workspace
	base.ConversationID = data.ConversationID

	manager := &NanoBotAgentManager{
		base:           base,
		Workspace:      workspace,
		ConversationID: data.ConversationID,
		Status:         AgentStatusPending,
	}

	manager.syncBaseStatus()
	manager.createBootstrap(data)

	return manager
}

func (m *NanoBotAgentManager) createBootstrap(data NanoBotAgentManagerData) {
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

func (m *NanoBotAgentManager) awaitBootstrap() error {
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

func (m *NanoBotAgentManager) initAgent(data NanoBotAgentManagerData) (any, error) {
	workingDir := ""
	if data.Workspace != nil {
		workingDir = strings.TrimSpace(*data.Workspace)
	}
	if workingDir == "" {
		cwd, err := os.Getwd()
		if err == nil {
			workingDir = cwd
		}
	}

	_ = workingDir

	// TODO(refactor-go): Replace the placeholder below with the direct Go mirror:
	//
	// config := nanobot.NanobotAgentConfig{
	//   ID: data.ConversationID,
	//   WorkingDir: workingDir,
	//   OnStreamEvent: m.handleStreamEvent,
	//   OnSignalEvent: m.handleSignalEvent,
	// }
	// agent := nanobot.NewNanobotAgent(config)
	// if err := agent.Start(); err != nil { ... }
	err := nanoBotManagerTodo("wire process/agent/nanobot startup for conversation %q", data.ConversationID)
	m.emitErrorMessage(fmt.Sprintf("Failed to start Nanobot agent: %s", nanoBotManagerErrorText(err)))
	return nil, err
}

func (m *NanoBotAgentManager) handleStreamEvent(message commonadapter.IResponseMessage) {
	msg := message
	msg.ConversationID = m.ConversationID

	tMessage := commonchat.TransformMessage(nanoBotManagerToChatResponseMessage(msg))
	if tMessage != nil {
		if msg.Type == nanoBotManagerContentType && msg.MsgID != "" {
			backend := string(AgentTypeNanobot)
			processutils.AddOrUpdateMessage(m.ConversationID, tMessage, &backend)
		} else {
			processutils.AddMessage(m.ConversationID, tMessage)
		}
	}

	m.emitResponseMessage(msg)

	// TODO(refactor-go): Mirror teamEventBus.emit("responseStream", msg) once
	// golang/src/process/team/teamEventBus.go exposes Emit().
}

func (m *NanoBotAgentManager) handleSignalEvent(message commonadapter.IResponseMessage) {
	msg := message
	msg.ConversationID = m.ConversationID

	if msg.Type == nanoBotManagerFinishType {
		taskCronBusyGuardSetProcessing(m.ConversationID, false)
		m.setStatus(AgentStatusFinished)

		// TODO(refactor-go): Mirror skillSuggestWatcher.onFinish(conversationID)
		// once golang/src/process/services/cron/SkillSuggestWatcher.go is
		// migrated.
	}

	m.emitResponseMessage(msg)

	// TODO(refactor-go): Mirror teamEventBus.emit("responseStream", msg) once
	// golang/src/process/team/teamEventBus.go exposes Emit().
}

// SendMessage mirrors NanoBotAgentManager.sendMessage().
func (m *NanoBotAgentManager) SendMessage(
	data NanoBotAgentManagerSendMessageInput,
) (*NanoBotAgentManagerSendMessageResult, error) {
	taskCronBusyGuardSetProcessing(m.ConversationID, true)
	m.setStatus(AgentStatusRunning)

	if m.base != nil {
		if _, err := m.base.SendMessage(data); err != nil {
			taskCronBusyGuardSetProcessing(m.ConversationID, false)
			return nil, err
		}
	}

	if err := m.awaitBootstrap(); err != nil {
		taskCronBusyGuardSetProcessing(m.ConversationID, false)
		m.emitErrorMessage(fmt.Sprintf("Failed to send message: %s", nanoBotManagerErrorText(err)))
		return nil, err
	}

	if data.MsgID != "" && data.Content != "" && !data.Silent {
		processutils.AddMessage(m.ConversationID, m.buildOutgoingUserMessage(data))
	}

	go func() {
		if err := m.dispatchSendMessage(data.Content); err != nil {
			taskCronBusyGuardSetProcessing(m.ConversationID, false)
			m.emitErrorMessage(fmt.Sprintf("Failed to send message: %s", nanoBotManagerErrorText(err)))
		}
	}()

	return &NanoBotAgentManagerSendMessageResult{
		Success: true,
		Data:    nil,
	}, nil
}

func (m *NanoBotAgentManager) dispatchSendMessage(content string) error {
	_ = content

	// TODO(refactor-go): Replace this placeholder with:
	// return m.agent.SendMessage(nanobot.SendMessageInput{Content: content})
	return nanoBotManagerTodo("wire process/agent/nanobot sendMessage for conversation %q", m.ConversationID)
}

func (m *NanoBotAgentManager) emitErrorMessage(errorText string) {
	message := commonadapter.IResponseMessage{
		Type:           nanoBotManagerErrorType,
		ConversationID: m.ConversationID,
		MsgID:          newNanoBotManagerUUID(),
		Data:           errorText,
	}

	tMessage := commonchat.TransformMessage(nanoBotManagerToChatResponseMessage(message))
	if tMessage != nil {
		processutils.AddMessage(m.ConversationID, tMessage)
	}

	m.emitResponseMessage(message)

	// TODO(refactor-go): Mirror teamEventBus.emit("responseStream", message)
	// once golang/src/process/team/teamEventBus.go exposes Emit().
}

// EnsureYoloMode mirrors the TS behavior: Nanobot does not support dynamic
// yoloMode changes.
func (m *NanoBotAgentManager) EnsureYoloMode() bool {
	return false
}

// Stop mirrors NanoBotAgentManager.stop().
func (m *NanoBotAgentManager) Stop() (any, error) {
	if m.base != nil {
		if _, err := m.base.Stop(); err != nil {
			return nil, err
		}
	}

	// TODO(refactor-go): Replace with direct nanobot agent stop once the runtime
	// package is migrated. The TS source resolves successfully when the agent is
	// absent, so keep the nil path as a no-op for now.
	return nil, nil
}

// Kill mirrors NanoBotAgentManager.kill().
func (m *NanoBotAgentManager) Kill(reason ...AgentKillReason) {
	_ = reason

	// TODO(refactor-go): Replace with direct nanobot agent kill once the runtime
	// package is migrated.

	taskCronBusyGuardSetProcessing(m.ConversationID, false)
	m.setStatus(AgentStatusFinished)
}

func (m *NanoBotAgentManager) buildOutgoingUserMessage(
	data NanoBotAgentManagerSendMessageInput,
) commonchat.TMessage {
	now := time.Now().UnixMilli()

	return &commonchat.IMessageText{
		IMessage: commonchat.IMessage[commonchat.IMessageTextContent]{
			IMessageBase: commonchat.IMessageBase{
				ID:             data.MsgID,
				MsgID:          nanoBotManagerStringPtr(data.MsgID),
				ConversationID: m.ConversationID,
				Type:           commonchat.TMessageTypeText,
				CreatedAt:      nanoBotManagerInt64Ptr(now),
				Position:       nanoBotManagerMessagePositionPtr(commonchat.MessagePositionRight),
				Hidden:         nanoBotManagerBoolPtr(data.Hidden),
			},
			Content: commonchat.IMessageTextContent{
				Content: data.Content,
			},
		},
	}
}

func (m *NanoBotAgentManager) emitResponseMessage(message commonadapter.IResponseMessage) {
	if err := commonadapter.Conversation.ResponseStream.Emit(message); err != nil {
		log.Printf("[NanoBotAgentManager] Failed to emit response stream message %q: %v", message.Type, err)
	}
}

func (m *NanoBotAgentManager) setStatus(status AgentStatus) {
	m.mu.Lock()
	m.Status = status
	m.mu.Unlock()
	m.syncBaseStatus()
}

func (m *NanoBotAgentManager) syncBaseStatus() {
	if m.base == nil {
		return
	}

	m.mu.Lock()
	status := m.Status
	m.mu.Unlock()

	copied := status
	m.base.Status = &copied
}

func nanoBotManagerToChatResponseMessage(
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

func nanoBotManagerErrorText(err any) string {
	if err == nil {
		return ""
	}

	if typed, ok := err.(error); ok && typed != nil {
		return typed.Error()
	}

	return fmt.Sprint(err)
}

func newNanoBotManagerUUID() string {
	return fmt.Sprintf("nanobot-%d", time.Now().UnixNano())
}

func nanoBotManagerStringPtr(value string) *string {
	if value == "" {
		return nil
	}

	return &value
}

func nanoBotManagerInt64Ptr(value int64) *int64 {
	return &value
}

func nanoBotManagerMessagePositionPtr(
	value commonchat.MessagePosition,
) *commonchat.MessagePosition {
	return &value
}

func nanoBotManagerBoolPtr(value bool) *bool {
	if !value {
		return nil
	}

	return &value
}

func nanoBotManagerTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}

const (
	nanoBotManagerContentType = "content"
	nanoBotManagerFinishType  = "finish"
	nanoBotManagerErrorType   = "error"
)
