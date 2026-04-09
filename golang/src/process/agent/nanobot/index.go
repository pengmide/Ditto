/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package nanobot

import "fmt"

// This file mirrors src/process/agent/nanobot/index.ts.
//
// TODO(refactor-go): Replace the package-level connection factory below with a
// direct construction of NanobotConnection once golang/src/process/agent/nanobot/
// NanobotConnection.go is consumed through the package build instead of single-
// file compilation.
//
// TODO(refactor-go): Replace the file-local placeholders below with direct
// imports from:
// - golang/src/common/adapter/ipcBridge.go
// - golang/src/common/types/acpTypes.go
// - golang/src/common/utils/utils.go
// once those packages can be imported in single-file validation without being
// blocked by unrelated placeholder files.

type nanobotConnectionRuntime interface {
	SendMessage(message string, sessionID string) (string, error)
	Kill()
}

// TODO(refactor-go): Wire this to NewNanobotConnection.
var nanobotConnectionFactory func(workingDir string) nanobotConnectionRuntime

// TODO(refactor-go): Wire this to common/utils.UUID().
var nanobotUUID func() string

type IResponseMessage struct {
	Type           string `json:"type"`
	Data           any    `json:"data"`
	MsgID          string `json:"msg_id"`
	ConversationID string `json:"conversation_id"`
	Hidden         *bool  `json:"hidden,omitempty"`
}

type AcpErrorType string

const AcpErrorTypeUnknown AcpErrorType = "UNKNOWN"

type AcpError struct {
	Type      AcpErrorType `json:"type"`
	Code      string       `json:"code"`
	Message   string       `json:"message"`
	Retryable bool         `json:"retryable"`
	Details   any          `json:"details,omitempty"`
}

type AcpResult struct {
	Success bool      `json:"success"`
	Data    any       `json:"data,omitempty"`
	Error   *AcpError `json:"error,omitempty"`
}

func createAcpError(errorType AcpErrorType, message string, retryable bool, details any) AcpError {
	return AcpError{
		Type:      errorType,
		Code:      string(errorType),
		Message:   message,
		Retryable: retryable,
		Details:   details,
	}
}

// NanobotAgentConfig mirrors the TS NanobotAgentConfig interface.
type NanobotAgentConfig struct {
	ID            string                 `json:"id"`
	WorkingDir    string                 `json:"workingDir"`
	OnStreamEvent func(IResponseMessage) `json:"-"`
	OnSignalEvent func(IResponseMessage) `json:"-"`
}

// NanobotSendMessageInput mirrors the TS sendMessage payload.
type NanobotSendMessageInput struct {
	Content string  `json:"content"`
	MsgID   *string `json:"msg_id,omitempty"`
}

// NanobotAgent mirrors the TS NanobotAgent class.
type NanobotAgent struct {
	id         string
	config     NanobotAgentConfig
	connection nanobotConnectionRuntime
	sessionID  string
}

// NewNanobotAgent mirrors new NanobotAgent(config).
func NewNanobotAgent(config NanobotAgentConfig) (*NanobotAgent, error) {
	if nanobotConnectionFactory == nil {
		return nil, nanobotTodo("wire process/agent/nanobot.NewNanobotConnection into nanobotConnectionFactory")
	}

	return &NanobotAgent{
		id:         config.ID,
		config:     config,
		connection: nanobotConnectionFactory(config.WorkingDir),
		sessionID:  config.ID,
	}, nil
}

// Start mirrors start(). Nanobot doesn't need a persistent connection.
func (a *NanobotAgent) Start() error {
	return nil
}

// SendMessage mirrors sendMessage().
func (a *NanobotAgent) SendMessage(data NanobotSendMessageInput) AcpResult {
	responseMsgID, err := nanobotNextUUID()
	if err != nil {
		acpError := createAcpError(AcpErrorTypeUnknown, err.Error(), false, nil)
		return AcpResult{
			Success: false,
			Error:   &acpError,
		}
	}

	responseText, err := a.connection.SendMessage(data.Content, a.sessionID)
	if err == nil {
		a.emitStream(IResponseMessage{
			Type:           "content",
			ConversationID: a.id,
			MsgID:          responseMsgID,
			Data:           responseText,
		})

		finishMsgID, finishErr := nanobotNextUUID()
		if finishErr != nil {
			acpError := createAcpError(AcpErrorTypeUnknown, finishErr.Error(), false, nil)
			return AcpResult{
				Success: false,
				Error:   &acpError,
			}
		}

		a.emitSignal(IResponseMessage{
			Type:           "finish",
			ConversationID: a.id,
			MsgID:          finishMsgID,
			Data:           nil,
		})

		return AcpResult{
			Success: true,
			Data:    nil,
		}
	}

	errorMsg := err.Error()

	errorMsgID, errorIDErr := nanobotNextUUID()
	if errorIDErr != nil {
		errorMsgID = ""
	}
	a.emitStream(IResponseMessage{
		Type:           "error",
		ConversationID: a.id,
		MsgID:          errorMsgID,
		Data:           errorMsg,
	})

	finishMsgID, finishErr := nanobotNextUUID()
	if finishErr != nil {
		finishMsgID = ""
	}
	a.emitSignal(IResponseMessage{
		Type:           "finish",
		ConversationID: a.id,
		MsgID:          finishMsgID,
		Data:           nil,
	})

	acpError := createAcpError(AcpErrorTypeUnknown, errorMsg, false, nil)
	return AcpResult{
		Success: false,
		Error:   &acpError,
	}
}

// Stop mirrors stop().
func (a *NanobotAgent) Stop() error {
	if a.connection != nil {
		a.connection.Kill()
	}
	return nil
}

// Kill mirrors kill().
func (a *NanobotAgent) Kill() {
	if a.connection != nil {
		a.connection.Kill()
	}
}

func (a *NanobotAgent) emitSignal(message IResponseMessage) {
	if a.config.OnSignalEvent != nil {
		a.config.OnSignalEvent(message)
	}
}

func (a *NanobotAgent) emitStream(message IResponseMessage) {
	if a.config.OnStreamEvent != nil {
		a.config.OnStreamEvent(message)
	}
}

func nanobotNextUUID() (string, error) {
	if nanobotUUID == nil {
		return "", nanobotTodo("wire common/utils.UUID() into nanobotUUID")
	}
	return nanobotUUID(), nil
}

func nanobotTodo(message string) error {
	return fmt.Errorf("TODO(refactor-go): %s", message)
}
