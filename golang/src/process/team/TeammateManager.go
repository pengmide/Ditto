/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package team

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	adapter "ditto-golang/src/common/adapter"
	chat "ditto-golang/src/common/chat"
	commonTypes "ditto-golang/src/common/types"
	commonUtils "ditto-golang/src/common/utils"
	"ditto-golang/src/process/agent/acp"
	processUtils "ditto-golang/src/process/utils"
)

// TODO(refactor-go): Replace the file-local interfaces and placeholders below
// with direct imports from the corresponding Go ports once these files are
// implemented:
// - golang/src/process/task/IWorkerTaskManager.go
// - golang/src/process/team/adapters/PlatformAdapter.go
//
// This file intentionally preserves only the direct TeammateManager dependency
// surface and does not implement external behavior locally.

type SpawnAgentFn func(agentName string, agentType *string) (TeamAgent, error)

type TeammateManagerParams struct {
	TeamID            string
	Agents            []TeamAgent
	Mailbox           *Mailbox
	TaskManager       *TaskManager
	WorkerTaskManager teammateManagerWorkerTaskManager
	SpawnAgent        SpawnAgentFn
	HasMcpTools       *bool
}

type teammateManagerWorkerTaskManager interface {
	GetOrBuildTask(conversationID string) (teammateManagerWorkerTask, error)
}

type teammateManagerWorkerTask interface {
	SendMessage(data any) (any, error)
}

type teammateManagerAvailableAgentType struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

type teammateManagerAgentPayload struct {
	Message string `json:"message"`
}

type teammateManagerAgentResponse struct {
	Text string `json:"text"`
}

type teammateManagerBuildPayloadParams struct {
	Agent               TeamAgent
	MailboxMessages     []MailboxMessage
	Tasks               []TeamTask
	Teammates           []TeamAgent
	AvailableAgentTypes []teammateManagerAvailableAgentType
	RenamedAgents       map[string]string
}

type teammateManagerPlatformAdapter interface {
	BuildPayload(params teammateManagerBuildPayloadParams) teammateManagerAgentPayload
	ParseResponse(response teammateManagerAgentResponse) ([]ParsedAction, error)
}

var teammateManagerMcpCapableTypes = map[string]struct{}{
	"acp": {},
}

const teammateManagerWakeTimeout = 60 * time.Second
const teammateManagerFinalizeTurnDedupWindow = 5 * time.Second

// TeammateManager mirrors src/process/team/TeammateManager.ts.
type TeammateManager struct {
	mu sync.RWMutex

	teamID            string
	agents            []TeamAgent
	mailbox           *Mailbox
	taskManager       *TaskManager
	workerTaskManager teammateManagerWorkerTaskManager
	spawnAgentFn      SpawnAgentFn
	mcpServerStarted  bool

	responseBuffer       map[string]string
	activeWakes          map[string]struct{}
	wakeTimeouts         map[string]*time.Timer
	ownedConversationIDs map[string]struct{}
	finalizedTurns       map[string]struct{}
	renamedAgents        map[string]string

	unsubResponseStream func()
}

// NewTeammateManager mirrors the TypeScript constructor.
func NewTeammateManager(params TeammateManagerParams) *TeammateManager {
	manager := &TeammateManager{
		teamID:               params.TeamID,
		agents:               cloneTeammateManagerAgents(params.Agents),
		mailbox:              params.Mailbox,
		taskManager:          params.TaskManager,
		workerTaskManager:    params.WorkerTaskManager,
		spawnAgentFn:         params.SpawnAgent,
		mcpServerStarted:     params.HasMcpTools != nil && *params.HasMcpTools,
		responseBuffer:       make(map[string]string),
		activeWakes:          make(map[string]struct{}),
		wakeTimeouts:         make(map[string]*time.Timer),
		ownedConversationIDs: make(map[string]struct{}),
		finalizedTurns:       make(map[string]struct{}),
		renamedAgents:        make(map[string]string),
		unsubResponseStream:  func() {},
	}

	for _, agent := range manager.agents {
		manager.ownedConversationIDs[agent.ConversationID] = struct{}{}
	}

	// TODO(refactor-go): Subscribe to TeamEventBus responseStream once
	// golang/src/process/team/teamEventBus.go exposes On/RemoveListener
	// equivalents for same-process event delivery.

	return manager
}

// GetAgents returns the current agents list.
func (manager *TeammateManager) GetAgents() []TeamAgent {
	manager.mu.RLock()
	defer manager.mu.RUnlock()

	return cloneTeammateManagerAgents(manager.agents)
}

func (manager *TeammateManager) SetHasMcpTools(value bool) {
	manager.mu.Lock()
	manager.mcpServerStarted = value
	manager.mu.Unlock()
}

func (manager *TeammateManager) agentHasMcpTools(agent TeamAgent) bool {
	manager.mu.RLock()
	started := manager.mcpServerStarted
	manager.mu.RUnlock()

	_, ok := teammateManagerMcpCapableTypes[agent.ConversationType]
	return started && ok
}

// AddAgent adds a new agent to the team and notifies renderer listeners.
func (manager *TeammateManager) AddAgent(agent TeamAgent) {
	manager.mu.Lock()
	manager.agents = append(manager.agents, agent)
	manager.ownedConversationIDs[agent.ConversationID] = struct{}{}
	manager.mu.Unlock()

	_ = adapter.Team.AgentSpawned.Emit(ITeamAgentSpawnedEvent{
		TeamID: manager.teamID,
		Agent:  agent,
	})
}

// Wake mirrors the TypeScript wake(slotId) orchestration flow.
func (manager *TeammateManager) Wake(slotID string) error {
	if manager.hasActiveWake(slotID) {
		log.Printf("[TeammateManager] wake(%s): SKIPPED (activeWakes)", slotID)
		return nil
	}

	agent, ok := manager.findAgentBySlotID(slotID)
	if !ok {
		return nil
	}

	log.Printf(
		"[TeammateManager] wake(%s): status=%s, proceeding",
		agent.AgentName,
		agent.Status,
	)

	manager.markActiveWake(slotID)

	if agent.Status == TeammateStatusPending {
		manager.SetStatus(slotID, TeammateStatusIdle, nil)
	}
	manager.SetStatus(slotID, TeammateStatusActive, nil)

	platformAdapter, err := teammateManagerCreatePlatformAdapter(
		agent.ConversationType,
		manager.agentHasMcpTools(agent),
	)
	if err != nil {
		manager.SetStatus(slotID, TeammateStatusFailed, nil)
		manager.clearActiveWake(slotID)
		return err
	}

	var (
		mailboxMessages []MailboxMessage
		tasks           []TeamTask
		mailboxErr      error
		taskErr         error
	)

	var wait sync.WaitGroup
	wait.Add(2)

	go func() {
		defer wait.Done()
		if manager.mailbox == nil {
			mailboxErr = fmt.Errorf("TODO(refactor-go): wire Mailbox dependency before calling TeammateManager.Wake")
			return
		}
		mailboxMessages, mailboxErr = manager.mailbox.ReadUnread(manager.teamID, slotID)
	}()

	go func() {
		defer wait.Done()
		if manager.taskManager == nil {
			taskErr = fmt.Errorf("TODO(refactor-go): wire TaskManager dependency before calling TeammateManager.Wake")
			return
		}
		tasks, taskErr = manager.taskManager.List(manager.teamID)
	}()

	wait.Wait()

	if mailboxErr != nil {
		manager.SetStatus(slotID, TeammateStatusFailed, nil)
		manager.clearActiveWake(slotID)
		return mailboxErr
	}
	if taskErr != nil {
		manager.SetStatus(slotID, TeammateStatusFailed, nil)
		manager.clearActiveWake(slotID)
		return taskErr
	}

	teammates := manager.teammatesExcluding(slotID)
	if agent.ConversationID != "" && len(mailboxMessages) > 0 && agent.Role != TeammateRoleLead {
		for _, message := range mailboxMessages {
			if message.FromAgentID == "user" {
				continue
			}

			sender, hasSender := manager.findAgentBySlotID(message.FromAgentID)
			senderName := message.FromAgentID
			if hasSender {
				senderName = sender.AgentName
			}

			displayContent := message.Content
			if len(mailboxMessages) > 1 {
				displayContent = fmt.Sprintf("[%s] %s", senderName, message.Content)
			}

			var senderAgentType *string
			if hasSender {
				senderAgentType = teammateManagerStringPtr(sender.AgentType)
			}

			if err := manager.emitTeammateConversationMessage(
				agent.ConversationID,
				displayContent,
				senderName,
				senderAgentType,
			); err != nil {
				log.Printf("[TeammateManager] Failed to emit teammate mailbox message: %v", err)
			}
		}
	}

	availableAgentTypes := teammateManagerDetectedAgentTypes()
	payload := platformAdapter.BuildPayload(teammateManagerBuildPayloadParams{
		Agent:               agent,
		MailboxMessages:     mailboxMessages,
		Tasks:               tasks,
		Teammates:           teammates,
		AvailableAgentTypes: availableAgentTypes,
		RenamedAgents:       manager.snapshotRenamedAgents(),
	})

	manager.setResponseBuffer(agent.ConversationID, "")

	if manager.workerTaskManager == nil {
		manager.SetStatus(slotID, TeammateStatusFailed, nil)
		manager.clearActiveWake(slotID)
		return fmt.Errorf("TODO(refactor-go): wire IWorkerTaskManager before calling TeammateManager.Wake")
	}

	agentTask, err := manager.workerTaskManager.GetOrBuildTask(agent.ConversationID)
	if err != nil {
		manager.SetStatus(slotID, TeammateStatusFailed, nil)
		manager.clearActiveWake(slotID)
		return err
	}

	msgID := commonUtils.UUID(36)
	var messageData any
	if agent.ConversationType == "gemini" {
		messageData = map[string]any{
			"input":  payload.Message,
			"msg_id": msgID,
			"silent": true,
		}
	} else {
		messageData = map[string]any{
			"content": payload.Message,
			"msg_id":  msgID,
			"silent":  true,
		}
	}

	if _, err := agentTask.SendMessage(messageData); err != nil {
		manager.SetStatus(slotID, TeammateStatusFailed, nil)
		manager.clearActiveWake(slotID)
		return err
	}

	manager.clearActiveWake(slotID)

	timeoutHandle := time.AfterFunc(teammateManagerWakeTimeout, func() {
		manager.removeWakeTimeout(slotID)

		currentAgent, exists := manager.findAgentBySlotID(slotID)
		if !exists || currentAgent.Status != TeammateStatusActive {
			return
		}

		lastMessage := "Wake timed out"
		manager.SetStatus(slotID, TeammateStatusIdle, &lastMessage)
	})
	manager.setWakeTimeout(slotID, timeoutHandle)

	return nil
}

// SetStatus updates local agent state and emits the same IPC event as TS.
func (manager *TeammateManager) SetStatus(slotID string, status TeammateStatus, lastMessage *string) {
	manager.mu.Lock()
	for index, agent := range manager.agents {
		if agent.SlotID != slotID {
			continue
		}

		manager.agents[index].Status = status
	}
	manager.mu.Unlock()

	_ = adapter.Team.AgentStatusChanged.Emit(ITeamAgentStatusEvent{
		TeamID:      manager.teamID,
		SlotID:      slotID,
		Status:      status,
		LastMessage: teammateManagerCloneStringPtr(lastMessage),
	})

	// TODO(refactor-go): Mirror this.emit('agentStatusChanged', ...) once this
	// package has a concrete Go replacement for the TS-local EventEmitter.
}

// Dispose cleans up timers and same-process subscriptions.
func (manager *TeammateManager) Dispose() {
	manager.mu.Lock()
	unsub := manager.unsubResponseStream
	timeoutHandles := make([]*time.Timer, 0, len(manager.wakeTimeouts))
	for _, handle := range manager.wakeTimeouts {
		timeoutHandles = append(timeoutHandles, handle)
	}
	manager.wakeTimeouts = make(map[string]*time.Timer)
	manager.activeWakes = make(map[string]struct{})
	manager.responseBuffer = make(map[string]string)
	manager.finalizedTurns = make(map[string]struct{})
	manager.mu.Unlock()

	if unsub != nil {
		unsub()
	}

	for _, handle := range timeoutHandles {
		if handle != nil {
			handle.Stop()
		}
	}

	// TODO(refactor-go): Mirror removeAllListeners() once TeammateManager has a
	// concrete Go replacement for the TS-local EventEmitter inheritance.
}

func (manager *TeammateManager) handleResponseStream(msg adapter.IResponseMessage) error {
	if !manager.ownsConversationID(msg.ConversationID) {
		return nil
	}

	agent, ok := manager.findAgentByConversationID(msg.ConversationID)
	if !ok {
		return nil
	}

	if msg.Data != nil && msg.Type != "finish" && msg.Type != "error" {
		_ = adapter.Team.MessageStream.Emit(ITeamMessageEvent{
			TeamID:         manager.teamID,
			SlotID:         agent.SlotID,
			Type:           msg.Type,
			Data:           msg.Data,
			MsgID:          msg.MsgID,
			ConversationID: msg.ConversationID,
		})
	}

	if text := teammateManagerExtractText(msg.Data); text != "" {
		manager.appendResponseBuffer(msg.ConversationID, text)
	}

	if msg.Type == "finish" || msg.Type == "error" {
		if err := manager.finalizeTurn(msg.ConversationID); err != nil {
			return err
		}
	}

	return nil
}

func (manager *TeammateManager) finalizeTurn(conversationID string) error {
	if !manager.markFinalizedTurn(conversationID) {
		return nil
	}

	time.AfterFunc(teammateManagerFinalizeTurnDedupWindow, func() {
		manager.clearFinalizedTurn(conversationID)
	})

	agent, ok := manager.findAgentByConversationID(conversationID)
	if !ok {
		return nil
	}

	accumulatedText := manager.takeResponseBuffer(conversationID)
	manager.clearActiveWake(agent.SlotID)

	if timeoutHandle := manager.takeWakeTimeout(agent.SlotID); timeoutHandle != nil {
		timeoutHandle.Stop()
	}

	platformAdapter, err := teammateManagerCreatePlatformAdapter(
		agent.ConversationType,
		manager.agentHasMcpTools(agent),
	)
	if err != nil {
		manager.SetStatus(agent.SlotID, TeammateStatusFailed, nil)
		return err
	}

	actions, err := platformAdapter.ParseResponse(teammateManagerAgentResponse{
		Text: accumulatedText,
	})
	if err != nil {
		manager.SetStatus(agent.SlotID, TeammateStatusFailed, nil)
		return err
	}

	serialActions := make([]ParsedAction, 0, len(actions))
	sendMessageActions := make([]SendMessageParsedAction, 0)
	hasExplicitIdle := false

	for _, action := range actions {
		actionType := teammateManagerParsedActionType(action)
		if actionType == ParsedActionTypeIdleNotification {
			hasExplicitIdle = true
		}

		if actionType == ParsedActionTypeSendMessage {
			sendAction, ok := teammateManagerAsSendMessageAction(action)
			if ok {
				sendMessageActions = append(sendMessageActions, sendAction)
			}
			continue
		}

		serialActions = append(serialActions, action)
	}

	for _, action := range serialActions {
		if err := manager.executeAction(action, agent.SlotID); err != nil {
			continue
		}
	}

	if (len(sendMessageActions) > 0 || (!hasExplicitIdle && agent.Role != TeammateRoleLead)) && manager.mailbox == nil {
		return fmt.Errorf("TODO(refactor-go): wire Mailbox dependency before finalizing teammate turns")
	}

	if len(sendMessageActions) > 0 {
		wakeTargets := make(map[string]struct{})

		for _, action := range sendMessageActions {
			targetSlotID := manager.resolveSlotID(action.To)
			if targetSlotID == nil {
				continue
			}

			trimmedContent := strings.TrimSpace(action.Content)
			isShutdownApproved := trimmedContent == "shutdown_approved"
			isShutdownRejected := strings.HasPrefix(trimmedContent, "shutdown_rejected")

			if isShutdownApproved || isShutdownRejected {
				leadAgent, hasLead := manager.findLeadAgent()
				memberName := agent.AgentName

				if isShutdownApproved {
					manager.RemoveAgent(agent.SlotID)
					if hasLead {
						if _, err := manager.mailbox.Write(MailboxWriteParams{
							TeamID:      manager.teamID,
							ToAgentID:   leadAgent.SlotID,
							FromAgentID: agent.SlotID,
							Content:     fmt.Sprintf("%s has shut down and been removed from the team.", memberName),
						}); err == nil {
							wakeTargets[leadAgent.SlotID] = struct{}{}
						}
					}
				} else if hasLead {
					reason := teammateManagerShutdownRejectedReason(trimmedContent)
					if _, err := manager.mailbox.Write(MailboxWriteParams{
						TeamID:      manager.teamID,
						ToAgentID:   leadAgent.SlotID,
						FromAgentID: agent.SlotID,
						Content:     fmt.Sprintf("%s refused to shut down. Reason: %s", memberName, reason),
					}); err == nil {
						wakeTargets[leadAgent.SlotID] = struct{}{}
					}
				}
				continue
			}

			if _, err := manager.mailbox.Write(MailboxWriteParams{
				TeamID:      manager.teamID,
				ToAgentID:   *targetSlotID,
				FromAgentID: agent.SlotID,
				Content:     action.Content,
				Summary:     teammateManagerCloneStringPtr(action.Summary),
			}); err != nil {
				continue
			}

			targetAgent, exists := manager.findAgentBySlotID(*targetSlotID)
			if exists && targetAgent.ConversationID != "" {
				if err := manager.emitTeammateConversationMessage(
					targetAgent.ConversationID,
					action.Content,
					agent.AgentName,
					teammateManagerStringPtr(agent.AgentType),
				); err != nil {
					log.Printf("[TeammateManager] Failed to emit dispatched message: %v", err)
				}
			}

			wakeTargets[*targetSlotID] = struct{}{}
		}

		if len(wakeTargets) > 0 {
			var wait sync.WaitGroup
			for targetSlotID := range wakeTargets {
				wait.Add(1)
				go func(slotID string) {
					defer wait.Done()
					if err := manager.Wake(slotID); err != nil {
						log.Printf("[TeammateManager] Failed to wake %s: %v", slotID, err)
					}
				}(targetSlotID)
			}
			wait.Wait()
		}
	}

	currentAgent, exists := manager.findAgentBySlotID(agent.SlotID)
	if exists && currentAgent.Status == TeammateStatusActive {
		manager.SetStatus(agent.SlotID, TeammateStatusIdle, nil)
	}

	if !hasExplicitIdle && agent.Role != TeammateRoleLead {
		leadAgent, hasLead := manager.findLeadAgent()
		if hasLead && leadAgent.SlotID != agent.SlotID {
			idleType := MailboxMessageTypeIdleNotification
			summary := teammateManagerIdleSummary(accumulatedText)
			if _, err := manager.mailbox.Write(MailboxWriteParams{
				TeamID:      manager.teamID,
				ToAgentID:   leadAgent.SlotID,
				FromAgentID: agent.SlotID,
				Content:     summary,
				Type:        &idleType,
			}); err == nil {
				manager.maybeWakeLeaderWhenAllIdle(leadAgent.SlotID)
			}
		}
	}

	return nil
}

func (manager *TeammateManager) executeAction(action ParsedAction, fromSlotID string) error {
	switch typed := action.(type) {
	case SendMessageParsedAction:
		return manager.executeSendMessageAction(typed, fromSlotID)
	case *SendMessageParsedAction:
		if typed == nil {
			return nil
		}
		return manager.executeSendMessageAction(*typed, fromSlotID)
	case TaskCreateParsedAction:
		return manager.executeTaskCreateAction(typed)
	case *TaskCreateParsedAction:
		if typed == nil {
			return nil
		}
		return manager.executeTaskCreateAction(*typed)
	case TaskUpdateParsedAction:
		return manager.executeTaskUpdateAction(typed)
	case *TaskUpdateParsedAction:
		if typed == nil {
			return nil
		}
		return manager.executeTaskUpdateAction(*typed)
	case SpawnAgentParsedAction:
		return manager.executeSpawnAgentAction(typed, fromSlotID)
	case *SpawnAgentParsedAction:
		if typed == nil {
			return nil
		}
		return manager.executeSpawnAgentAction(*typed, fromSlotID)
	case IdleNotificationParsedAction:
		return manager.executeIdleNotificationAction(typed, fromSlotID)
	case *IdleNotificationParsedAction:
		if typed == nil {
			return nil
		}
		return manager.executeIdleNotificationAction(*typed, fromSlotID)
	case PlainResponseParsedAction, *PlainResponseParsedAction:
		return nil
	default:
		return nil
	}
}

func (manager *TeammateManager) maybeWakeLeaderWhenAllIdle(leadSlotID string) {
	agents := manager.GetAgents()
	nonLeadAgents := make([]TeamAgent, 0, len(agents))
	for _, agent := range agents {
		if agent.Role != TeammateRoleLead {
			nonLeadAgents = append(nonLeadAgents, agent)
		}
	}
	if len(nonLeadAgents) == 0 {
		return
	}

	allSettled := true
	statusSummary := make([]string, 0, len(nonLeadAgents))
	for _, agent := range nonLeadAgents {
		statusSummary = append(statusSummary, fmt.Sprintf("%s:%s", agent.AgentName, agent.Status))
		switch agent.Status {
		case TeammateStatusIdle, TeammateStatusCompleted, TeammateStatusFailed, TeammateStatusPending:
		default:
			allSettled = false
		}
	}

	decision := "SKIP"
	if allSettled {
		decision = "WAKE"
	}
	log.Printf(
		"[TeammateManager] maybeWakeLeaderWhenAllIdle: %s -> %s",
		strings.Join(statusSummary, ", "),
		decision,
	)

	if allSettled {
		if err := manager.Wake(leadSlotID); err != nil {
			log.Printf("[TeammateManager] Failed to wake leader %s: %v", leadSlotID, err)
		}
	}
}

// RemoveAgent removes an agent and clears in-memory wake/buffer state.
func (manager *TeammateManager) RemoveAgent(slotID string) {
	agent, ok := manager.findAgentBySlotID(slotID)
	if !ok {
		return
	}

	if timeoutHandle := manager.takeWakeTimeout(slotID); timeoutHandle != nil {
		timeoutHandle.Stop()
	}
	manager.clearActiveWake(slotID)

	manager.mu.Lock()
	delete(manager.responseBuffer, agent.ConversationID)
	delete(manager.ownedConversationIDs, agent.ConversationID)
	delete(manager.finalizedTurns, agent.ConversationID)

	filtered := make([]TeamAgent, 0, len(manager.agents))
	for _, current := range manager.agents {
		if current.SlotID != slotID {
			filtered = append(filtered, current)
		}
	}
	manager.agents = filtered
	manager.mu.Unlock()

	log.Printf("[TeammateManager] Agent %s (%s) removed", slotID, agent.AgentName)
	_ = adapter.Team.AgentRemoved.Emit(commonTypes.TeamAgentRemovedEvent{
		TeamID: manager.teamID,
		SlotID: slotID,
	})
}

// RenameAgent renames an agent in memory. Persistence is handled elsewhere.
func (manager *TeammateManager) RenameAgent(slotID string, newName string) error {
	trimmed := strings.TrimSpace(newName)
	if trimmed == "" {
		return fmt.Errorf("agent name cannot be empty")
	}

	agent, ok := manager.findAgentBySlotID(slotID)
	if !ok {
		return fmt.Errorf("agent %q not found", slotID)
	}

	needle := teammateManagerNormalize(trimmed)
	agents := manager.GetAgents()
	for _, existing := range agents {
		if existing.SlotID == slotID {
			continue
		}
		if teammateManagerNormalize(existing.AgentName) == needle {
			return fmt.Errorf("agent name %q is already taken by %s", trimmed, existing.SlotID)
		}
	}

	oldName := agent.AgentName

	manager.mu.Lock()
	if _, exists := manager.renamedAgents[slotID]; !exists {
		manager.renamedAgents[slotID] = oldName
	}
	for index, current := range manager.agents {
		if current.SlotID == slotID {
			manager.agents[index].AgentName = trimmed
		}
	}
	manager.mu.Unlock()

	log.Printf("[TeammateManager] Agent %s renamed: %q -> %q", slotID, oldName, trimmed)
	_ = adapter.Team.AgentRenamed.Emit(commonTypes.TeamAgentRenamedEvent{
		TeamID:  manager.teamID,
		SlotID:  slotID,
		OldName: oldName,
		NewName: trimmed,
	})

	return nil
}

func (manager *TeammateManager) resolveSlotID(nameOrSlotID string) *string {
	agents := manager.GetAgents()
	for _, agent := range agents {
		if agent.SlotID == nameOrSlotID {
			return teammateManagerStringPtr(agent.SlotID)
		}
	}

	needle := teammateManagerNormalize(nameOrSlotID)
	for _, agent := range agents {
		if teammateManagerNormalize(agent.AgentName) == needle {
			return teammateManagerStringPtr(agent.SlotID)
		}
	}

	return nil
}

func (manager *TeammateManager) executeSendMessageAction(action SendMessageParsedAction, fromSlotID string) error {
	targetSlotID := manager.resolveSlotID(action.To)
	if targetSlotID == nil {
		return nil
	}

	if manager.mailbox == nil {
		return fmt.Errorf("TODO(refactor-go): wire Mailbox dependency before executing send_message")
	}

	if _, err := manager.mailbox.Write(MailboxWriteParams{
		TeamID:      manager.teamID,
		ToAgentID:   *targetSlotID,
		FromAgentID: fromSlotID,
		Content:     action.Content,
		Summary:     teammateManagerCloneStringPtr(action.Summary),
	}); err != nil {
		return err
	}

	targetAgent, exists := manager.findAgentBySlotID(*targetSlotID)
	if exists && targetAgent.ConversationID != "" {
		fromAgent, _ := manager.findAgentBySlotID(fromSlotID)
		var senderName *string
		var senderAgentType *string
		if fromAgent.AgentName != "" {
			senderName = teammateManagerStringPtr(fromAgent.AgentName)
		}
		if fromAgent.AgentType != "" {
			senderAgentType = teammateManagerStringPtr(fromAgent.AgentType)
		}

		if err := manager.emitTeammateConversationMessageWithOptionalSender(
			targetAgent.ConversationID,
			action.Content,
			senderName,
			senderAgentType,
		); err != nil {
			log.Printf("[TeammateManager] Failed to emit executed send_message: %v", err)
		}
	}

	return manager.Wake(*targetSlotID)
}

func (manager *TeammateManager) executeTaskCreateAction(action TaskCreateParsedAction) error {
	if manager.taskManager == nil {
		return fmt.Errorf("TODO(refactor-go): wire TaskManager dependency before executing task_create")
	}

	_, err := manager.taskManager.Create(CreateTaskParams{
		TeamID:      manager.teamID,
		Subject:     action.Subject,
		Description: teammateManagerCloneStringPtr(action.Description),
		Owner:       teammateManagerCloneStringPtr(action.Owner),
	})
	return err
}

func (manager *TeammateManager) executeTaskUpdateAction(action TaskUpdateParsedAction) error {
	if manager.taskManager == nil {
		return fmt.Errorf("TODO(refactor-go): wire TaskManager dependency before executing task_update")
	}

	status := teammateManagerTaskStatusPtr(action.Status)
	if _, err := manager.taskManager.Update(action.TaskID, UpdateTaskParams{
		Status: status,
		Owner:  teammateManagerCloneStringPtr(action.Owner),
	}); err != nil {
		return err
	}

	if status != nil && *status == TeamTaskStatusCompleted {
		_, err := manager.taskManager.CheckUnblocks(action.TaskID)
		return err
	}

	return nil
}

func (manager *TeammateManager) executeSpawnAgentAction(action SpawnAgentParsedAction, fromSlotID string) error {
	if manager.spawnAgentFn == nil {
		log.Printf("[TeammateManager] spawnAgent not available")
		return nil
	}
	if manager.mailbox == nil {
		return fmt.Errorf("TODO(refactor-go): wire Mailbox dependency before executing spawn_agent")
	}

	newAgent, err := manager.spawnAgentFn(action.AgentName, teammateManagerCloneStringPtr(action.AgentType))
	if err != nil {
		return err
	}

	_, err = manager.mailbox.Write(MailboxWriteParams{
		TeamID:      manager.teamID,
		ToAgentID:   fromSlotID,
		FromAgentID: newAgent.SlotID,
		Content: fmt.Sprintf(
			`Teammate "%s" (%s) has been created and is ready.`,
			action.AgentName,
			newAgent.SlotID,
		),
	})
	return err
}

func (manager *TeammateManager) executeIdleNotificationAction(action IdleNotificationParsedAction, fromSlotID string) error {
	summary := action.Summary
	manager.SetStatus(fromSlotID, TeammateStatusIdle, &summary)

	leadAgent, ok := manager.findLeadAgent()
	if !ok {
		return nil
	}
	if manager.mailbox == nil {
		return fmt.Errorf("TODO(refactor-go): wire Mailbox dependency before executing idle_notification")
	}

	idleType := MailboxMessageTypeIdleNotification
	if _, err := manager.mailbox.Write(MailboxWriteParams{
		TeamID:      manager.teamID,
		ToAgentID:   leadAgent.SlotID,
		FromAgentID: fromSlotID,
		Content:     action.Summary,
		Type:        &idleType,
	}); err != nil {
		return err
	}

	manager.maybeWakeLeaderWhenAllIdle(leadAgent.SlotID)
	return nil
}

func (manager *TeammateManager) emitTeammateConversationMessage(
	conversationID string,
	content string,
	senderName string,
	senderAgentType *string,
) error {
	return manager.emitTeammateConversationMessageWithOptionalSender(
		conversationID,
		content,
		teammateManagerStringPtr(senderName),
		senderAgentType,
	)
}

func (manager *TeammateManager) emitTeammateConversationMessageWithOptionalSender(
	conversationID string,
	content string,
	senderName *string,
	senderAgentType *string,
) error {
	msgID := commonUtils.UUID(36)
	createdAt := time.Now().UnixMilli()
	position := chat.MessagePositionLeft
	teammateMessage := true

	message := &chat.IMessageText{
		IMessage: chat.IMessage[chat.IMessageTextContent]{
			IMessageBase: chat.IMessageBase{
				ID:             msgID,
				MsgID:          teammateManagerStringPtr(msgID),
				ConversationID: conversationID,
				Type:           chat.TMessageTypeText,
				CreatedAt:      &createdAt,
				Position:       &position,
			},
			Content: chat.IMessageTextContent{
				Content:         content,
				TeammateMessage: &teammateMessage,
				SenderName:      teammateManagerCloneStringPtr(senderName),
				SenderAgentType: teammateManagerCloneStringPtr(senderAgentType),
			},
		},
	}

	processUtils.AddMessage(conversationID, message)

	return adapter.AcpConversation.ResponseStream.Emit(adapter.IResponseMessage{
		Type:           "teammate_message",
		ConversationID: conversationID,
		MsgID:          msgID,
		Data:           message,
	})
}

func (manager *TeammateManager) hasActiveWake(slotID string) bool {
	manager.mu.RLock()
	defer manager.mu.RUnlock()

	_, ok := manager.activeWakes[slotID]
	return ok
}

func (manager *TeammateManager) markActiveWake(slotID string) {
	manager.mu.Lock()
	manager.activeWakes[slotID] = struct{}{}
	manager.mu.Unlock()
}

func (manager *TeammateManager) clearActiveWake(slotID string) {
	manager.mu.Lock()
	delete(manager.activeWakes, slotID)
	manager.mu.Unlock()
}

func (manager *TeammateManager) setWakeTimeout(slotID string, handle *time.Timer) {
	manager.mu.Lock()
	if existing := manager.wakeTimeouts[slotID]; existing != nil {
		existing.Stop()
	}
	manager.wakeTimeouts[slotID] = handle
	manager.mu.Unlock()
}

func (manager *TeammateManager) takeWakeTimeout(slotID string) *time.Timer {
	manager.mu.Lock()
	defer manager.mu.Unlock()

	handle := manager.wakeTimeouts[slotID]
	delete(manager.wakeTimeouts, slotID)
	return handle
}

func (manager *TeammateManager) removeWakeTimeout(slotID string) {
	manager.mu.Lock()
	delete(manager.wakeTimeouts, slotID)
	manager.mu.Unlock()
}

func (manager *TeammateManager) ownsConversationID(conversationID string) bool {
	manager.mu.RLock()
	defer manager.mu.RUnlock()

	_, ok := manager.ownedConversationIDs[conversationID]
	return ok
}

func (manager *TeammateManager) setResponseBuffer(conversationID string, value string) {
	manager.mu.Lock()
	manager.responseBuffer[conversationID] = value
	manager.mu.Unlock()
}

func (manager *TeammateManager) appendResponseBuffer(conversationID string, text string) {
	manager.mu.Lock()
	manager.responseBuffer[conversationID] = manager.responseBuffer[conversationID] + text
	manager.mu.Unlock()
}

func (manager *TeammateManager) takeResponseBuffer(conversationID string) string {
	manager.mu.Lock()
	defer manager.mu.Unlock()

	value := manager.responseBuffer[conversationID]
	delete(manager.responseBuffer, conversationID)
	return value
}

func (manager *TeammateManager) markFinalizedTurn(conversationID string) bool {
	manager.mu.Lock()
	defer manager.mu.Unlock()

	if _, exists := manager.finalizedTurns[conversationID]; exists {
		return false
	}

	manager.finalizedTurns[conversationID] = struct{}{}
	return true
}

func (manager *TeammateManager) clearFinalizedTurn(conversationID string) {
	manager.mu.Lock()
	delete(manager.finalizedTurns, conversationID)
	manager.mu.Unlock()
}

func (manager *TeammateManager) snapshotRenamedAgents() map[string]string {
	manager.mu.RLock()
	defer manager.mu.RUnlock()

	cloned := make(map[string]string, len(manager.renamedAgents))
	for key, value := range manager.renamedAgents {
		cloned[key] = value
	}
	return cloned
}

func (manager *TeammateManager) teammatesExcluding(slotID string) []TeamAgent {
	manager.mu.RLock()
	defer manager.mu.RUnlock()

	teammates := make([]TeamAgent, 0, len(manager.agents))
	for _, agent := range manager.agents {
		if agent.SlotID != slotID {
			teammates = append(teammates, agent)
		}
	}
	return teammates
}

func (manager *TeammateManager) findAgentBySlotID(slotID string) (TeamAgent, bool) {
	manager.mu.RLock()
	defer manager.mu.RUnlock()

	for _, agent := range manager.agents {
		if agent.SlotID == slotID {
			return agent, true
		}
	}

	return TeamAgent{}, false
}

func (manager *TeammateManager) findAgentByConversationID(conversationID string) (TeamAgent, bool) {
	manager.mu.RLock()
	defer manager.mu.RUnlock()

	for _, agent := range manager.agents {
		if agent.ConversationID == conversationID {
			return agent, true
		}
	}

	return TeamAgent{}, false
}

func (manager *TeammateManager) findLeadAgent() (TeamAgent, bool) {
	manager.mu.RLock()
	defer manager.mu.RUnlock()

	for _, agent := range manager.agents {
		if agent.Role == TeammateRoleLead {
			return agent, true
		}
	}

	return TeamAgent{}, false
}

func cloneTeammateManagerAgents(agents []TeamAgent) []TeamAgent {
	if len(agents) == 0 {
		return []TeamAgent{}
	}

	cloned := make([]TeamAgent, len(agents))
	copy(cloned, agents)
	return cloned
}

func teammateManagerCreatePlatformAdapter(
	_ string,
	_ bool,
) (teammateManagerPlatformAdapter, error) {
	return nil, fmt.Errorf(
		"TODO(refactor-go): wire createPlatformAdapter from golang/src/process/team/adapters/PlatformAdapter.go",
	)
}

func teammateManagerDetectedAgentTypes() []teammateManagerAvailableAgentType {
	detectedAgents := acp.AcpDetectorInstance.GetDetectedAgents()
	available := make([]teammateManagerAvailableAgentType, 0, len(detectedAgents))
	for _, agent := range detectedAgents {
		available = append(available, teammateManagerAvailableAgentType{
			Type: string(agent.Backend),
			Name: agent.Name,
		})
	}
	return available
}

func teammateManagerExtractText(data any) string {
	if data == nil {
		return ""
	}

	if value, ok := data.(map[string]any); ok {
		text, _ := value["text"].(string)
		return text
	}

	var payload struct {
		Text *string `json:"text"`
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		return ""
	}
	if err := json.Unmarshal(encoded, &payload); err != nil || payload.Text == nil {
		return ""
	}

	return *payload.Text
}

func teammateManagerParsedActionType(action ParsedAction) ParsedActionType {
	switch typed := action.(type) {
	case SendMessageParsedAction:
		return typed.Type
	case *SendMessageParsedAction:
		if typed != nil {
			return typed.Type
		}
	case TaskCreateParsedAction:
		return typed.Type
	case *TaskCreateParsedAction:
		if typed != nil {
			return typed.Type
		}
	case TaskUpdateParsedAction:
		return typed.Type
	case *TaskUpdateParsedAction:
		if typed != nil {
			return typed.Type
		}
	case SpawnAgentParsedAction:
		return typed.Type
	case *SpawnAgentParsedAction:
		if typed != nil {
			return typed.Type
		}
	case IdleNotificationParsedAction:
		return typed.Type
	case *IdleNotificationParsedAction:
		if typed != nil {
			return typed.Type
		}
	case PlainResponseParsedAction:
		return typed.Type
	case *PlainResponseParsedAction:
		if typed != nil {
			return typed.Type
		}
	}

	return ""
}

func teammateManagerAsSendMessageAction(action ParsedAction) (SendMessageParsedAction, bool) {
	switch typed := action.(type) {
	case SendMessageParsedAction:
		return typed, true
	case *SendMessageParsedAction:
		if typed != nil {
			return *typed, true
		}
	}

	return SendMessageParsedAction{}, false
}

func teammateManagerTaskStatusPtr(status *string) *TeamTaskStatus {
	if status == nil {
		return nil
	}

	converted := TeamTaskStatus(*status)
	return &converted
}

func teammateManagerNormalize(value string) string {
	replaced := strings.NewReplacer(
		"\u00a0", " ",
		"\u200b", " ",
		"\u200c", " ",
		"\u200d", " ",
		"\ufeff", " ",
		"\u201c", "",
		"\u201d", "",
		"\u201e", "",
		"\u2018", "",
		"\u2019", "",
		`"`, "",
		`'`, "",
	).Replace(strings.TrimSpace(value))

	return strings.ToLower(strings.Join(strings.Fields(replaced), " "))
}

func teammateManagerShutdownRejectedReason(content string) string {
	trimmed := strings.TrimSpace(content)
	remainder := strings.TrimPrefix(trimmed, "shutdown_rejected")
	remainder = strings.TrimLeft(remainder, ": ")
	remainder = strings.TrimSpace(remainder)
	if remainder == "" {
		return "No reason given."
	}
	return remainder
}

func teammateManagerIdleSummary(text string) string {
	summary := strings.TrimSpace(teammateManagerFirstRunes(text, 200))
	if summary == "" {
		return "Turn completed"
	}
	return summary
}

func teammateManagerFirstRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}

	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func teammateManagerCloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}

func teammateManagerStringPtr(value string) *string {
	return &value
}
