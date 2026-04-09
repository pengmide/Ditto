/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package services

// TODO(refactor-go): Replace the local placeholder types below with direct
// references to the migrated external Go mirrors once these packages stop being
// package-incomplete:
// - golang/src/common/config/storage.go
// - golang/src/common/types/acpTypes.go
// - golang/src/process/task/agentTypes.go
//
// They remain local in this file so the current task can keep single-file
// compilation isolated from unrelated empty placeholder files elsewhere in the
// repository.
type TChatConversation map[string]any
type TProviderWithModel map[string]any
type ConversationSource string
type AgentType string
type AcpBackendAll string

// CreateConversationExtra mirrors the open-ended extra payload in
// src/process/services/IConversationService.ts. It intentionally stays map
// backed to preserve the TypeScript `[key: string]: unknown` shape.
//
// Expected 1:1 keys include:
// workspace, customWorkspace, defaultFiles, backend, cliPath,
// webSearchEngine, agentName, contextFileName, presetRules, enabledSkills,
// extraSkillPaths, excludeBuiltinSkills, presetAssistantId, sessionMode,
// isHealthCheck.
type CreateConversationExtra map[string]any

// CreateConversationParams mirrors
// src/process/services/IConversationService.ts CreateConversationParams.
type CreateConversationParams struct {
	Type          AgentType               `json:"type"`
	ID            string                  `json:"id,omitempty"`
	Name          string                  `json:"name,omitempty"`
	Model         TProviderWithModel      `json:"model"`
	Source        ConversationSource      `json:"source,omitempty"`
	ChannelChatID string                  `json:"channelChatId,omitempty"`
	Extra         CreateConversationExtra `json:"extra"`
}

// MigrateConversationParams mirrors
// src/process/services/IConversationService.ts MigrateConversationParams.
type MigrateConversationParams struct {
	Conversation         TChatConversation `json:"conversation"`
	SourceConversationID string            `json:"sourceConversationId,omitempty"`
	MigrateCron          bool              `json:"migrateCron,omitempty"`
}

// IConversationService mirrors src/process/services/IConversationService.ts.
//
// TODO(refactor-go): Replace TChatConversation with the canonical shared
// conversation union once the external storage/config Go mirrors are complete.
type IConversationService interface {
	CreateConversation(params CreateConversationParams) (TChatConversation, error)
	DeleteConversation(id string) error
	UpdateConversation(id string, updates TChatConversation, mergeExtra bool) error
	GetConversation(id string) (TChatConversation, error)
	CreateWithMigration(params MigrateConversationParams) (TChatConversation, error)
	ListAllConversations() ([]TChatConversation, error)
	GetConversationsByCronJob(cronJobID string) ([]TChatConversation, error)
}
