/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package repository

import team "ditto-golang/src/process/team"

// This file mirrors src/process/team/repository/ITeamRepository.ts.
//
// TODO(refactor-go): Keep the patch structs in sync with the canonical
// team-level types while the Go port is still migrating file-by-file. This
// file intentionally defines only repository contracts and patch payloads; it
// does not implement any repository behavior locally.

// TeamPatch mirrors Partial<TTeam> for repository update calls.
type TeamPatch struct {
	UserID        *string             `json:"userId,omitempty"`
	Name          *string             `json:"name,omitempty"`
	Workspace     *string             `json:"workspace,omitempty"`
	WorkspaceMode *team.WorkspaceMode `json:"workspaceMode,omitempty"`
	LeadAgentID   *string             `json:"leadAgentId,omitempty"`
	Agents        *[]team.TeamAgent   `json:"agents,omitempty"`
	CreatedAt     *int64              `json:"createdAt,omitempty"`
	UpdatedAt     *int64              `json:"updatedAt,omitempty"`
}

// TeamTaskPatch mirrors Partial<TeamTask> for repository update calls.
type TeamTaskPatch struct {
	TeamID      *string              `json:"teamId,omitempty"`
	Subject     *string              `json:"subject,omitempty"`
	Description *string              `json:"description,omitempty"`
	Status      *team.TeamTaskStatus `json:"status,omitempty"`
	Owner       *string              `json:"owner,omitempty"`
	BlockedBy   *[]string            `json:"blockedBy,omitempty"`
	Blocks      *[]string            `json:"blocks,omitempty"`
	Metadata    *map[string]any      `json:"metadata,omitempty"`
	CreatedAt   *int64               `json:"createdAt,omitempty"`
	UpdatedAt   *int64               `json:"updatedAt,omitempty"`
}

// ITeamCrudRepository mirrors the team CRUD and cascade-delete methods from
// src/process/team/repository/ITeamRepository.ts.
type ITeamCrudRepository interface {
	Create(teamValue team.TTeam) (team.TTeam, error)
	FindByID(id string) (*team.TTeam, error)
	FindAll(userID string) ([]team.TTeam, error)
	Update(id string, updates TeamPatch) (team.TTeam, error)
	Delete(id string) error
	DeleteMailboxByTeam(teamID string) error
	DeleteTasksByTeam(teamID string) error
}

// IMailboxRepository mirrors mailbox message persistence methods.
type IMailboxRepository interface {
	WriteMessage(message team.MailboxMessage) (team.MailboxMessage, error)
	ReadUnread(teamID string, toAgentID string) ([]team.MailboxMessage, error)
	MarkRead(messageID string) error
	GetMailboxHistory(teamID string, toAgentID string, limit *int) ([]team.MailboxMessage, error)
}

// ITaskRepository mirrors task board persistence methods.
type ITaskRepository interface {
	CreateTask(task team.TeamTask) (team.TeamTask, error)
	FindTaskByID(id string) (*team.TeamTask, error)
	UpdateTask(id string, updates TeamTaskPatch) (team.TeamTask, error)
	FindTasksByTeam(teamID string) ([]team.TeamTask, error)
	FindTasksByOwner(teamID string, owner string) ([]team.TeamTask, error)
	DeleteTask(id string) error
}

// ITeamRepository combines all repository contracts for backward
// compatibility, matching the TypeScript intersection type.
type ITeamRepository interface {
	ITeamCrudRepository
	IMailboxRepository
	ITaskRepository
}
