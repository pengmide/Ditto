/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package types

type TeammateRole string

const (
	TeammateRoleLead     TeammateRole = "lead"
	TeammateRoleTeammate TeammateRole = "teammate"
)

type TeammateStatus string

const (
	TeammateStatusPending   TeammateStatus = "pending"
	TeammateStatusIdle      TeammateStatus = "idle"
	TeammateStatusActive    TeammateStatus = "active"
	TeammateStatusCompleted TeammateStatus = "completed"
	TeammateStatusFailed    TeammateStatus = "failed"
)

type WorkspaceMode string

const (
	WorkspaceModeShared   WorkspaceMode = "shared"
	WorkspaceModeIsolated WorkspaceMode = "isolated"
)

type TeamAgent struct {
	SlotID           string         `json:"slotId"`
	ConversationID   string         `json:"conversationId"`
	Role             TeammateRole   `json:"role"`
	AgentType        string         `json:"agentType"`
	AgentName        string         `json:"agentName"`
	ConversationType string         `json:"conversationType"`
	Status           TeammateStatus `json:"status"`
	CLIPath          *string        `json:"cliPath,omitempty"`
}

type Team struct {
	ID            string        `json:"id"`
	UserID        string        `json:"userId"`
	Name          string        `json:"name"`
	Workspace     string        `json:"workspace"`
	WorkspaceMode WorkspaceMode `json:"workspaceMode"`
	LeadAgentID   string        `json:"leadAgentId"`
	Agents        []TeamAgent   `json:"agents"`
	CreatedAt     int64         `json:"createdAt"`
	UpdatedAt     int64         `json:"updatedAt"`
}

type TeamAgentStatusEvent struct {
	TeamID      string         `json:"teamId"`
	SlotID      string         `json:"slotId"`
	Status      TeammateStatus `json:"status"`
	LastMessage *string        `json:"lastMessage,omitempty"`
}

type TeamAgentSpawnedEvent struct {
	TeamID string    `json:"teamId"`
	Agent  TeamAgent `json:"agent"`
}

type TeamAgentRemovedEvent struct {
	TeamID string `json:"teamId"`
	SlotID string `json:"slotId"`
}

type TeamAgentRenamedEvent struct {
	TeamID  string `json:"teamId"`
	SlotID  string `json:"slotId"`
	OldName string `json:"oldName"`
	NewName string `json:"newName"`
}

type TeamMessageEvent struct {
	TeamID         string `json:"teamId"`
	SlotID         string `json:"slotId"`
	Type           string `json:"type"`
	Data           any    `json:"data"`
	MsgID          string `json:"msg_id"`
	ConversationID string `json:"conversation_id"`
}
