/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package types

// MessageType mirrors TMessage['type'] from chatLib.ts.
type MessageType string

const (
	MessageTypeText              MessageType = "text"
	MessageTypeTips              MessageType = "tips"
	MessageTypeToolCall          MessageType = "tool_call"
	MessageTypeToolGroup         MessageType = "tool_group"
	MessageTypeAgentStatus       MessageType = "agent_status"
	MessageTypeAcpPermission     MessageType = "acp_permission"
	MessageTypeAcpToolCall       MessageType = "acp_tool_call"
	MessageTypeCodexPermission   MessageType = "codex_permission"
	MessageTypeCodexToolCall     MessageType = "codex_tool_call"
	MessageTypePlan              MessageType = "plan"
	MessageTypeThinking          MessageType = "thinking"
	MessageTypeAvailableCommands MessageType = "available_commands"
	MessageTypeSkillSuggest      MessageType = "skill_suggest"
	MessageTypeCronTrigger       MessageType = "cron_trigger"
)

// TODO(refactor-go): Replace this placeholder with the concrete Go mirror of
// src/common/config/storage.ts once the external shared type file exists.
// A map placeholder keeps the full conversation payload shape without copying
// the large TS discriminated union into this file.
type ChatConversation map[string]any

type MessageSearchItem struct {
	Conversation     ChatConversation `json:"conversation"`
	MessageID        string           `json:"messageId"`
	MessageType      MessageType      `json:"messageType"`
	MessageCreatedAt int64            `json:"messageCreatedAt"`
	PreviewText      string           `json:"previewText"`
}

type MessageSearchResponse struct {
	Items    []MessageSearchItem `json:"items"`
	Total    int                 `json:"total"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"pageSize"`
	HasMore  bool                `json:"hasMore"`
}
