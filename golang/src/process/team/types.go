/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package team

import commonTypes "ditto-golang/src/common/types"

// Re-export shared types from common/types so existing process-side imports
// continue to work. Renderer code should import from common/types/teamTypes.
type TeammateRole = commonTypes.TeammateRole
type TeammateStatus = commonTypes.TeammateStatus
type WorkspaceMode = commonTypes.WorkspaceMode
type TeamAgent = commonTypes.TeamAgent
type TTeam = commonTypes.Team
type ITeamAgentSpawnedEvent = commonTypes.TeamAgentSpawnedEvent
type ITeamAgentStatusEvent = commonTypes.TeamAgentStatusEvent
type ITeamMessageEvent = commonTypes.TeamMessageEvent

const (
	TeammateRoleLead     = commonTypes.TeammateRoleLead
	TeammateRoleTeammate = commonTypes.TeammateRoleTeammate
)

const (
	TeammateStatusPending   = commonTypes.TeammateStatusPending
	TeammateStatusIdle      = commonTypes.TeammateStatusIdle
	TeammateStatusActive    = commonTypes.TeammateStatusActive
	TeammateStatusCompleted = commonTypes.TeammateStatusCompleted
	TeammateStatusFailed    = commonTypes.TeammateStatusFailed
)

const (
	WorkspaceModeShared   = commonTypes.WorkspaceModeShared
	WorkspaceModeIsolated = commonTypes.WorkspaceModeIsolated
)

type MailboxMessageType string

const (
	MailboxMessageTypeMessage          MailboxMessageType = "message"
	MailboxMessageTypeIdleNotification MailboxMessageType = "idle_notification"
	MailboxMessageTypeShutdownRequest  MailboxMessageType = "shutdown_request"
)

// MailboxMessage is an inter-agent mailbox message for asynchronous
// communication between teammates inside a team.
type MailboxMessage struct {
	ID          string             `json:"id"`
	TeamID      string             `json:"teamId"`
	ToAgentID   string             `json:"toAgentId"`
	FromAgentID string             `json:"fromAgentId"`
	Type        MailboxMessageType `json:"type"`
	Content     string             `json:"content"`
	Summary     *string            `json:"summary,omitempty"`
	Read        bool               `json:"read"`
	CreatedAt   int64              `json:"createdAt"`
}

type TeamTaskStatus string

const (
	TeamTaskStatusPending    TeamTaskStatus = "pending"
	TeamTaskStatusInProgress TeamTaskStatus = "in_progress"
	TeamTaskStatusCompleted  TeamTaskStatus = "completed"
	TeamTaskStatusDeleted    TeamTaskStatus = "deleted"
)

// TeamTask is a unit of work tracked inside a team's shared task board.
type TeamTask struct {
	ID          string         `json:"id"`
	TeamID      string         `json:"teamId"`
	Subject     string         `json:"subject"`
	Description *string        `json:"description,omitempty"`
	Status      TeamTaskStatus `json:"status"`
	Owner       *string        `json:"owner,omitempty"`
	BlockedBy   []string       `json:"blockedBy"`
	Blocks      []string       `json:"blocks"`
	Metadata    map[string]any `json:"metadata"`
	CreatedAt   int64          `json:"createdAt"`
	UpdatedAt   int64          `json:"updatedAt"`
}

type IdleReason string

const (
	IdleReasonAvailable   IdleReason = "available"
	IdleReasonInterrupted IdleReason = "interrupted"
	IdleReasonFailed      IdleReason = "failed"
)

type IdleNotificationType string

const (
	IdleNotificationTypeValue IdleNotificationType = "idle_notification"
)

// IdleNotification is sent by an agent when it becomes idle, carrying the
// reason and an optional summary of completed work.
type IdleNotification struct {
	Type            IdleNotificationType `json:"type"`
	IdleReason      IdleReason           `json:"idleReason"`
	Summary         string               `json:"summary"`
	CompletedTaskID *string              `json:"completedTaskId,omitempty"`
	FailureReason   *string              `json:"failureReason,omitempty"`
}

// PlatformCapability contains platform capability flags used by the adapter layer.
type PlatformCapability struct {
	SupportsToolUse   bool `json:"supportsToolUse"`
	SupportsStreaming bool `json:"supportsStreaming"`
}

type ParsedActionType string

const (
	ParsedActionTypeSendMessage      ParsedActionType = "send_message"
	ParsedActionTypeTaskCreate       ParsedActionType = "task_create"
	ParsedActionTypeTaskUpdate       ParsedActionType = "task_update"
	ParsedActionTypeSpawnAgent       ParsedActionType = "spawn_agent"
	ParsedActionTypeIdleNotification ParsedActionType = "idle_notification"
	ParsedActionTypePlainResponse    ParsedActionType = "plain_response"
)

// ParsedAction mirrors the TS discriminated union of all structured actions an
// agent can emit. Runtime subtype decoding is intentionally left to the
// transport or consuming layer.
type ParsedAction interface {
	isParsedAction()
}

type SendMessageParsedAction struct {
	Type    ParsedActionType `json:"type"`
	To      string           `json:"to"`
	Content string           `json:"content"`
	Summary *string          `json:"summary,omitempty"`
}

type TaskCreateParsedAction struct {
	Type        ParsedActionType `json:"type"`
	Subject     string           `json:"subject"`
	Description *string          `json:"description,omitempty"`
	Owner       *string          `json:"owner,omitempty"`
}

type TaskUpdateParsedAction struct {
	Type   ParsedActionType `json:"type"`
	TaskID string           `json:"taskId"`
	Status *string          `json:"status,omitempty"`
	Owner  *string          `json:"owner,omitempty"`
}

type SpawnAgentParsedAction struct {
	Type      ParsedActionType `json:"type"`
	AgentName string           `json:"agentName"`
	AgentType *string          `json:"agentType,omitempty"`
	Role      *string          `json:"role,omitempty"`
}

type IdleNotificationParsedAction struct {
	Type            ParsedActionType `json:"type"`
	Reason          string           `json:"reason"`
	Summary         string           `json:"summary"`
	CompletedTaskID *string          `json:"completedTaskId,omitempty"`
}

type PlainResponseParsedAction struct {
	Type    ParsedActionType `json:"type"`
	Content string           `json:"content"`
}

func (SendMessageParsedAction) isParsedAction()      {}
func (TaskCreateParsedAction) isParsedAction()       {}
func (TaskUpdateParsedAction) isParsedAction()       {}
func (SpawnAgentParsedAction) isParsedAction()       {}
func (IdleNotificationParsedAction) isParsedAction() {}
func (PlainResponseParsedAction) isParsedAction()    {}
