/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import commonconfig "ditto-golang/src/common/config"

// This file mirrors src/process/task/agentTypes.ts.
//
// TODO(refactor-go): AgentType and BuildConversationOptions are currently
// declared in AgentFactory.go as temporary local mirrors because
// golang/src/process/task/IAgentFactory.go and IAgentManager.go are still
// placeholders. Do not redeclare those identifiers here until AgentFactory.go
// is switched to the canonical package-level definitions from this file.

// AgentType* constants mirror src/process/task/agentTypes.ts AgentType values.
// They reuse the package-level AgentType alias currently declared in
// AgentFactory.go.
const (
	AgentTypeGemini          AgentType = commonconfig.ChatConversationTypeGemini
	AgentTypeAcp             AgentType = commonconfig.ChatConversationTypeAcp
	AgentTypeOpenClawGateway AgentType = commonconfig.ChatConversationTypeOpenClawGateway
	AgentTypeNanobot         AgentType = commonconfig.ChatConversationTypeNanobot
	AgentTypeRemote          AgentType = commonconfig.ChatConversationTypeRemote
	AgentTypeAionrs          AgentType = commonconfig.ChatConversationTypeAionrs
)

// AgentStatus mirrors src/process/task/agentTypes.ts AgentStatus.
type AgentStatus = commonconfig.ChatConversationStatus

const (
	AgentStatusPending  AgentStatus = commonconfig.ChatConversationStatusPending
	AgentStatusRunning  AgentStatus = commonconfig.ChatConversationStatusRunning
	AgentStatusFinished AgentStatus = commonconfig.ChatConversationStatusFinished
)
