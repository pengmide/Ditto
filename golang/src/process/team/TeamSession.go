/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package team

import (
	"fmt"
	"log"
	"reflect"
	"time"

	adapter "ditto-golang/src/common/adapter"
	chat "ditto-golang/src/common/chat"
	commonUtils "ditto-golang/src/common/utils"
	"ditto-golang/src/process/agent/acp"
	processUtils "ditto-golang/src/process/utils"
)

// TODO(refactor-go): Replace the weakly typed repo and workerTaskManager
// fields below with the concrete Go mirrors of:
// - src/process/team/repository/ITeamRepository.ts
// - src/process/task/IWorkerTaskManager.ts
//
// This file intentionally keeps only the direct TeamSession coordination logic
// and preserves out-of-file dependencies as dynamic call sites instead of
// implementing local shims.

// TeamSession mirrors src/process/team/TeamSession.ts.
type TeamSession struct {
	TeamID string

	team            TTeam
	repo            any
	mailbox         *Mailbox
	taskManager     *TaskManager
	teammateManager *TeammateManager
	mcpServer       *TeamMcpServer
	mcpStdioConfig  *StdioMcpConfig
}

// NewTeamSession mirrors the TypeScript constructor.
func NewTeamSession(team TTeam, repo any, workerTaskManager any, spawnAgent SpawnAgentFn) *TeamSession {
	var mailbox *Mailbox
	if typedRepo, ok := repo.(mailboxRepository); ok {
		mailbox = NewMailbox(typedRepo)
	}

	var taskManager *TaskManager
	if typedRepo, ok := repo.(taskRepository); ok {
		taskManager = NewTaskManager(typedRepo)
	}

	var typedWorkerTaskManager teammateManagerWorkerTaskManager
	if workerTaskManager != nil {
		if candidate, ok := workerTaskManager.(teammateManagerWorkerTaskManager); ok {
			typedWorkerTaskManager = candidate
		}
	}

	session := &TeamSession{
		TeamID:         team.ID,
		team:           team,
		repo:           repo,
		mailbox:        mailbox,
		taskManager:    taskManager,
		mcpStdioConfig: nil,
	}

	session.teammateManager = NewTeammateManager(TeammateManagerParams{
		TeamID:            team.ID,
		Agents:            cloneTeamSessionAgents(team.Agents),
		Mailbox:           mailbox,
		TaskManager:       taskManager,
		WorkerTaskManager: typedWorkerTaskManager,
		SpawnAgent:        spawnAgent,
	})

	session.mcpServer = NewTeamMcpServer(TeamMcpServerParams{
		TeamID:      team.ID,
		GetAgents:   func() []TeamAgent { return session.teammateManager.GetAgents() },
		Mailbox:     mailbox,
		TaskManager: taskManager,
		SpawnAgent:  spawnAgent,
		RenameAgent: func(slotID string, newName string) error {
			if err := session.teammateManager.RenameAgent(slotID, newName); err != nil {
				return err
			}

			session.persistAgentsUpdateAsync()
			return nil
		},
		RemoveAgent: func(slotID string) {
			session.teammateManager.RemoveAgent(slotID)
			session.persistAgentsUpdateAsync()
		},
		WakeAgent: func(slotID string) error {
			return session.teammateManager.Wake(slotID)
		},
	})

	return session
}

// StartMcpServer starts the team MCP server once and returns its stdio config.
func (session *TeamSession) StartMcpServer() (StdioMcpConfig, error) {
	if session.mcpStdioConfig == nil {
		if session.mcpServer == nil {
			return StdioMcpConfig{}, fmt.Errorf("TODO(refactor-go): wire TeamMcpServer before starting TeamSession MCP server")
		}

		config, err := session.mcpServer.Start()
		if err != nil {
			return StdioMcpConfig{}, err
		}

		session.mcpStdioConfig = teamSessionCloneStdioConfigPtr(&config)
		if session.teammateManager != nil {
			session.teammateManager.SetHasMcpTools(true)
		}
	}

	return *teamSessionCloneStdioConfigPtr(session.mcpStdioConfig), nil
}

// GetStdioConfig returns the cached MCP stdio config, optionally tagged with a specific agent slot ID.
func (session *TeamSession) GetStdioConfig(agentSlotID *string) *StdioMcpConfig {
	if session.mcpStdioConfig == nil {
		return nil
	}

	if agentSlotID == nil {
		return teamSessionCloneStdioConfigPtr(session.mcpStdioConfig)
	}

	if session.mcpServer == nil {
		return nil
	}

	config := session.mcpServer.GetStdioConfig(agentSlotID)
	return &config
}

// SendMessage sends a user message to the lead agent.
func (session *TeamSession) SendMessage(content string) error {
	if _, err := session.StartMcpServer(); err != nil {
		return err
	}

	if session.mailbox == nil {
		return fmt.Errorf("TODO(refactor-go): wire Mailbox before using TeamSession.SendMessage")
	}
	if session.teammateManager == nil {
		return fmt.Errorf("TODO(refactor-go): wire TeammateManager before using TeamSession.SendMessage")
	}

	leadSlotID := session.team.LeadAgentID
	leadAgent := teamSessionFindAgentBySlotID(session.teammateManager.GetAgents(), leadSlotID)

	if _, err := session.mailbox.Write(MailboxWriteParams{
		TeamID:      session.TeamID,
		ToAgentID:   leadSlotID,
		FromAgentID: "user",
		Content:     content,
	}); err != nil {
		return err
	}

	if leadAgent != nil && leadAgent.ConversationID != "" {
		if err := session.persistUserConversationMessage(leadAgent.ConversationID, content); err != nil {
			return err
		}
	}

	return session.teammateManager.Wake(leadSlotID)
}

// SendMessageToAgent sends a user message directly to a specific agent.
func (session *TeamSession) SendMessageToAgent(slotID string, content string) error {
	if _, err := session.StartMcpServer(); err != nil {
		return err
	}

	if session.mailbox == nil {
		return fmt.Errorf("TODO(refactor-go): wire Mailbox before using TeamSession.SendMessageToAgent")
	}
	if session.teammateManager == nil {
		return fmt.Errorf("TODO(refactor-go): wire TeammateManager before using TeamSession.SendMessageToAgent")
	}

	if _, err := session.mailbox.Write(MailboxWriteParams{
		TeamID:      session.TeamID,
		ToAgentID:   slotID,
		FromAgentID: "user",
		Content:     content,
	}); err != nil {
		return err
	}

	agent := teamSessionFindAgentBySlotID(session.teammateManager.GetAgents(), slotID)
	if agent != nil && agent.ConversationID != "" {
		if err := session.persistUserConversationMessage(agent.ConversationID, content); err != nil {
			return err
		}
	}

	return session.teammateManager.Wake(slotID)
}

// RenameAgent renames an agent and triggers repository persistence.
func (session *TeamSession) RenameAgent(slotID string, newName string) error {
	if session.teammateManager == nil {
		return fmt.Errorf("TODO(refactor-go): wire TeammateManager before using TeamSession.RenameAgent")
	}

	if err := session.teammateManager.RenameAgent(slotID, newName); err != nil {
		return err
	}

	session.persistAgentsUpdateAsync()
	return nil
}

// AddAgent adds a new agent to the team at runtime.
func (session *TeamSession) AddAgent(agent TeamAgent) {
	if session.teammateManager == nil {
		return
	}

	session.teammateManager.AddAgent(agent)
}

// RemoveAgent removes an agent from the team at runtime.
func (session *TeamSession) RemoveAgent(slotID string) {
	if session.teammateManager == nil {
		return
	}

	session.teammateManager.RemoveAgent(slotID)
}

// GetAgents returns current agent states.
func (session *TeamSession) GetAgents() []TeamAgent {
	if session.teammateManager == nil {
		return []TeamAgent{}
	}

	return session.teammateManager.GetAgents()
}

// Dispose cleans up the teammate manager, MCP server, and local session state.
func (session *TeamSession) Dispose() error {
	if session.teammateManager != nil {
		session.teammateManager.SetHasMcpTools(false)
		session.teammateManager.Dispose()
	}

	var stopErr error
	if session.mcpServer != nil {
		stopErr = session.mcpServer.Stop()
	}

	session.mcpStdioConfig = nil

	// TODO(refactor-go): Mirror removeAllListeners() once TeamSession has a
	// concrete Go replacement for the TS-local EventEmitter inheritance.

	return stopErr
}

func (session *TeamSession) persistUserConversationMessage(conversationID string, content string) error {
	msgID := commonUtils.UUID(36)
	createdAt := time.Now().UnixMilli()
	position := chat.MessagePositionRight

	userMessage := &chat.IMessageText{
		IMessage: chat.IMessage[chat.IMessageTextContent]{
			IMessageBase: chat.IMessageBase{
				ID:             msgID,
				MsgID:          teamSessionStringPtr(msgID),
				ConversationID: conversationID,
				Type:           chat.TMessageTypeText,
				CreatedAt:      &createdAt,
				Position:       &position,
			},
			Content: chat.IMessageTextContent{
				Content: content,
			},
		},
	}

	processUtils.AddMessage(conversationID, userMessage)

	return adapter.Conversation.ResponseStream.Emit(adapter.IResponseMessage{
		Type:           "user_content",
		ConversationID: conversationID,
		MsgID:          msgID,
		Data:           content,
	})
}

func (session *TeamSession) persistAgentsUpdateAsync() {
	if session.repo == nil {
		return
	}

	teamID := session.TeamID
	agents := session.GetAgents()
	updatedAt := time.Now().UnixMilli()

	go func() {
		if err := teamSessionCallRepoUpdate(session.repo, teamID, agents, updatedAt); err != nil {
			log.Printf("[TeamSession] Failed to persist agents update: %v", err)
		}
	}()
}

func teamSessionCallRepoUpdate(repo any, teamID string, agents []TeamAgent, updatedAt int64) (err error) {
	if repo == nil {
		return nil
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf(
				"TODO(refactor-go): wire repo.Update(id, { agents, updatedAt }) for TeamSession persistence: %v",
				recovered,
			)
		}
	}()

	repoValue := reflect.ValueOf(repo)
	if !repoValue.IsValid() {
		return nil
	}

	method := repoValue.MethodByName("Update")
	if !method.IsValid() {
		return fmt.Errorf("TODO(refactor-go): wire repo.Update(id, { agents, updatedAt }) for TeamSession persistence")
	}

	updates := map[string]any{
		"agents":    cloneTeamSessionAgents(agents),
		"updatedAt": updatedAt,
	}

	callArgs := []reflect.Value{
		reflect.ValueOf(teamID),
		reflect.ValueOf(updates),
	}

	results := method.Call(callArgs)
	if len(results) == 0 {
		return nil
	}

	lastResult := results[len(results)-1]
	errorType := reflect.TypeOf((*error)(nil)).Elem()
	if lastResult.Type().Implements(errorType) && !lastResult.IsNil() {
		if err, ok := lastResult.Interface().(error); ok {
			return err
		}
	}

	return nil
}

func teamSessionFindAgentBySlotID(agents []TeamAgent, slotID string) *TeamAgent {
	for index := range agents {
		if agents[index].SlotID == slotID {
			return &agents[index]
		}
	}

	return nil
}

func teamSessionCloneStdioConfigPtr(config *StdioMcpConfig) *StdioMcpConfig {
	if config == nil {
		return nil
	}

	cloned := StdioMcpConfig{
		Name:    config.Name,
		Command: config.Command,
		Args:    append([]string{}, config.Args...),
		Env:     append([]acp.AcpSessionMcpNameValue{}, config.Env...),
	}

	return &cloned
}

func cloneTeamSessionAgents(agents []TeamAgent) []TeamAgent {
	if len(agents) == 0 {
		return []TeamAgent{}
	}

	cloned := make([]TeamAgent, len(agents))
	copy(cloned, agents)
	return cloned
}

func teamSessionStringPtr(value string) *string {
	return &value
}
