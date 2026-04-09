/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import commonchat "ditto-golang/src/common/chat"

// This file mirrors src/process/task/IAgentManager.ts.
//
// TODO(refactor-go): Do not redeclare the package-level names IAgentManager or
// AgentKillReason here yet. They are still occupied by temporary local
// placeholders in:
// - golang/src/process/task/AgentFactory.go
// - golang/src/process/task/AcpAgentManager.go
//
// Once those placeholders are removed, promote the canonical contract below to
// the package-level names from the TypeScript source.

// IAgentManagerContract is the canonical Go mirror of
// src/process/task/IAgentManager.ts IAgentManager.
//
// TypeScript readonly fields are represented as getter methods in Go. The
// Promise<void> methods are mirrored as error-returning methods.
type IAgentManagerContract interface {
	Type() AgentType
	Status() *AgentStatus
	Workspace() string
	ConversationID() string
	LastActivityAt() int64

	SendMessage(data any) error
	Stop() error
	Confirm(msgID string, callID string, data any)
	GetConfirmations() []commonchat.IConfirmation[any]
	Kill(reason ...AgentKillReason)
}
