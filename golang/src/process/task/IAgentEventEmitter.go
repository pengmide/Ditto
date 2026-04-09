/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import commonchat "ditto-golang/src/common/chat"

// This file mirrors src/process/task/IAgentEventEmitter.ts.
//
// TODO(refactor-go): Wire the concrete emitter implementation in
// golang/src/process/task/IpcAgentEventEmitter.go once that file is migrated.

// AgentMessageTextData mirrors the payload of
// { type: 'text'; data: { content: string; msg_id: string } }.
type AgentMessageTextData struct {
	Content string `json:"content"`
	MsgID   string `json:"msg_id"`
}

// AgentMessageToolGroupData mirrors the payload of
// { type: 'tool_group'; data: unknown[] }.
type AgentMessageToolGroupData []any

// AgentMessageStatusData mirrors the payload of
// { type: 'status'; data: { status: string } }.
type AgentMessageStatusData struct {
	Status string `json:"status"`
}

// AgentMessageEvent mirrors the discriminated union AgentMessageEvent from TS.
//
// Type is expected to carry values such as "text", "tool_group", or "status".
// Data intentionally stays as any so agent-specific extension events can keep
// the same open-ended shape as the TypeScript source.
type AgentMessageEvent struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

// IAgentEventEmitter mirrors src/process/task/IAgentEventEmitter.ts
// IAgentEventEmitter.
//
// The interface is generic over the confirmation option type so callers can
// keep the same type information already used by commonchat.IConfirmation[T].
type IAgentEventEmitter[ConfirmationOption any] interface {
	EmitConfirmationAdd(conversationID string, data commonchat.IConfirmation[ConfirmationOption])
	EmitConfirmationUpdate(conversationID string, data commonchat.IConfirmation[ConfirmationOption])
	EmitConfirmationRemove(conversationID string, confirmationID string)
	EmitMessage(conversationID string, event AgentMessageEvent)
}
