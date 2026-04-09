/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package team

import (
	"time"

	commonUtils "ditto-golang/src/common/utils"
)

// TODO(refactor-go): Replace this file-local repository interface with the Go
// mirror of src/process/team/repository/ITeamRepository.ts once that file is
// ported. This file intentionally keeps only the direct mailbox persistence
// methods used by Mailbox and does not implement any repository behavior
// locally.

// mailboxRepository mirrors the minimal repository surface consumed by
// src/process/team/Mailbox.ts.
type mailboxRepository interface {
	WriteMessage(message MailboxMessage) (MailboxMessage, error)
	ReadUnread(teamID string, toAgentID string) ([]MailboxMessage, error)
	MarkRead(messageID string) error
	GetMailboxHistory(teamID string, toAgentID string, limit *int) ([]MailboxMessage, error)
}

// MailboxWriteParams mirrors the write(params) input object from
// src/process/team/Mailbox.ts.
type MailboxWriteParams struct {
	TeamID      string
	ToAgentID   string
	FromAgentID string
	Content     string
	Type        *MailboxMessageType
	Summary     *string
}

// Mailbox mirrors src/process/team/Mailbox.ts Mailbox.
type Mailbox struct {
	repo mailboxRepository
}

// NewMailbox mirrors the TypeScript constructor.
func NewMailbox(repo mailboxRepository) *Mailbox {
	return &Mailbox{repo: repo}
}

// Write writes a message to an agent's mailbox and returns the persisted
// message.
func (mailbox *Mailbox) Write(params MailboxWriteParams) (MailboxMessage, error) {
	messageType := MailboxMessageTypeMessage
	if params.Type != nil {
		messageType = *params.Type
	}

	message := MailboxMessage{
		ID:          commonUtils.UUID(36),
		TeamID:      params.TeamID,
		ToAgentID:   params.ToAgentID,
		FromAgentID: params.FromAgentID,
		Type:        messageType,
		Content:     params.Content,
		Summary:     params.Summary,
		Read:        false,
		CreatedAt:   time.Now().UnixMilli(),
	}

	return mailbox.repo.WriteMessage(message)
}

// ReadUnread reads all unread messages for an agent and marks them as read.
func (mailbox *Mailbox) ReadUnread(teamID string, agentID string) ([]MailboxMessage, error) {
	messages, err := mailbox.repo.ReadUnread(teamID, agentID)
	if err != nil {
		return nil, err
	}

	for _, message := range messages {
		if err := mailbox.repo.MarkRead(message.ID); err != nil {
			return nil, err
		}
	}

	return messages, nil
}

// GetHistory returns mailbox history for an agent, newest first.
func (mailbox *Mailbox) GetHistory(teamID string, agentID string, limit *int) ([]MailboxMessage, error) {
	return mailbox.repo.GetMailboxHistory(teamID, agentID, limit)
}
