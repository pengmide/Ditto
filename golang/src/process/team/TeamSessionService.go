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
	"os"
	"reflect"
	"strings"
	"sync"
	"time"

	commonconfig "ditto-golang/src/common/config"
	commontypes "ditto-golang/src/common/types"
	commonutils "ditto-golang/src/common/utils"
	task "ditto-golang/src/process/task"
)

// TODO(refactor-go): Replace the any-based repo and conversationService fields
// with the concrete Go mirrors of:
// - src/process/team/repository/ITeamRepository.ts
// - src/process/services/IConversationService.ts
//
// This file intentionally preserves the direct service orchestration logic and
// keeps unfinished cross-file dependencies as dynamic call sites instead of
// implementing local shims outside this file.

// CreateTeamParams mirrors the anonymous params object accepted by
// src/process/team/TeamSessionService.ts createTeam().
type CreateTeamParams struct {
	UserID        string        `json:"userId"`
	Name          string        `json:"name"`
	Workspace     string        `json:"workspace"`
	WorkspaceMode WorkspaceMode `json:"workspaceMode"`
	Agents        []TeamAgent   `json:"agents"`
}

// AddAgentParams mirrors Omit<TeamAgent, 'slotId'> in
// src/process/team/TeamSessionService.ts addAgent().
type AddAgentParams struct {
	ConversationID   string         `json:"conversationId"`
	Role             TeammateRole   `json:"role"`
	AgentType        string         `json:"agentType"`
	AgentName        string         `json:"agentName"`
	ConversationType string         `json:"conversationType"`
	Status           TeammateStatus `json:"status"`
	CLIPath          *string        `json:"cliPath,omitempty"`
}

// TeamSessionService mirrors src/process/team/TeamSessionService.ts.
type TeamSessionService struct {
	sessions            map[string]*TeamSession
	repo                any
	workerTaskManager   task.IWorkerTaskManagerContract
	conversationService any
}

// NewTeamSessionService mirrors the TS constructor.
func NewTeamSessionService(
	repo any,
	workerTaskManager task.IWorkerTaskManagerContract,
	conversationService any,
) *TeamSessionService {
	return &TeamSessionService{
		sessions:            map[string]*TeamSession{},
		repo:                repo,
		workerTaskManager:   workerTaskManager,
		conversationService: conversationService,
	}
}

// resolveWorkspace keeps the caller-provided workspace unless it is empty,
// then falls back to the current user's home directory.
func (service *TeamSessionService) resolveWorkspace(workspace string) string {
	if strings.TrimSpace(workspace) != "" {
		return workspace
	}

	homeDir, err := os.UserHomeDir()
	if err == nil && strings.TrimSpace(homeDir) != "" {
		return homeDir
	}

	return workspace
}

// CreateTeam mirrors createTeam().
func (service *TeamSessionService) CreateTeam(params CreateTeamParams) (TTeam, error) {
	now := time.Now().UnixMilli()
	teamID := commonutils.UUID(36)
	workspace := service.resolveWorkspace(params.Workspace)

	agentsWithConversations := make([]TeamAgent, len(params.Agents))
	if err := service.buildAgentsWithConversations(
		params.Name,
		teamID,
		workspace,
		params.Agents,
		agentsWithConversations,
	); err != nil {
		return TTeam{}, err
	}

	leadAgent := teamSessionServiceFindLeadAgent(agentsWithConversations)
	if leadAgent == nil {
		return TTeam{}, fmt.Errorf("Team must have at least one lead agent")
	}

	team := TTeam{
		ID:            teamID,
		UserID:        params.UserID,
		Name:          params.Name,
		Workspace:     workspace,
		WorkspaceMode: params.WorkspaceMode,
		LeadAgentID:   leadAgent.SlotID,
		Agents:        agentsWithConversations,
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	if err := teamSessionServiceRepoCreate(service.repo, team); err != nil {
		return TTeam{}, err
	}

	return team, nil
}

// GetTeam mirrors getTeam().
func (service *TeamSessionService) GetTeam(id string) (*TTeam, error) {
	return teamSessionServiceRepoFindByID(service.repo, id)
}

// ListTeams mirrors listTeams().
func (service *TeamSessionService) ListTeams(userID string) ([]TTeam, error) {
	return teamSessionServiceRepoFindAll(service.repo, userID)
}

// DeleteTeam mirrors deleteTeam().
func (service *TeamSessionService) DeleteTeam(id string) error {
	if session := service.getSession(id); session != nil {
		if err := session.Dispose(); err != nil {
			return err
		}
	}
	service.deleteSession(id)

	team, err := teamSessionServiceRepoFindByID(service.repo, id)
	if err != nil {
		return err
	}

	if team != nil {
		service.deleteTeamConversations(*team)
	}

	if err := teamSessionServiceRepoDeleteMailboxByTeam(service.repo, id); err != nil {
		return err
	}

	if err := teamSessionServiceRepoDeleteTasksByTeam(service.repo, id); err != nil {
		return err
	}

	return teamSessionServiceRepoDelete(service.repo, id)
}

// AddAgent mirrors addAgent().
func (service *TeamSessionService) AddAgent(teamID string, agent AddAgentParams) (TeamAgent, error) {
	team, err := teamSessionServiceRepoFindByID(service.repo, teamID)
	if err != nil {
		return TeamAgent{}, err
	}
	if team == nil {
		return TeamAgent{}, fmt.Errorf("Team %q not found", teamID)
	}

	workspace := service.resolveWorkspace(team.Workspace)
	leadAgent := teamSessionServiceFindLeadAgent(team.Agents)

	var inheritedSessionMode *string
	var inheritedModelID *string

	if leadAgent != nil && leadAgent.ConversationID != "" {
		leadConversation, getConversationErr := teamSessionServiceGetConversation(
			service.conversationService,
			leadAgent.ConversationID,
		)
		if getConversationErr != nil {
			return TeamAgent{}, getConversationErr
		}

		leadExtra := teamSessionServiceAsStringAnyMap(leadConversation["extra"])
		if sessionMode := teamSessionServiceStringValue(leadExtra["sessionMode"]); sessionMode != "" {
			inheritedSessionMode = teamSessionServiceStringPtr(sessionMode)
		}

		newMemberBackend := service.resolveBackend(agent.AgentType, team.Agents)
		leadBackend := teamSessionServiceStringValue(leadExtra["backend"])
		if newMemberBackend == leadBackend {
			if currentModelID := teamSessionServiceStringValue(leadExtra["currentModelId"]); currentModelID != "" {
				inheritedModelID = teamSessionServiceStringPtr(currentModelID)
			}
		}
	}

	baseAgent := agent.toTeamAgent()
	conversation, err := service.createConversationForAgent(
		team.Name,
		teamID,
		workspace,
		baseAgent,
		team.Agents,
		inheritedSessionMode,
		inheritedModelID,
	)
	if err != nil {
		return TeamAgent{}, err
	}

	newAgent := TeamAgent{
		SlotID:           "slot-" + commonutils.UUID(8),
		ConversationID:   teamSessionServiceConversationID(conversation),
		Role:             agent.Role,
		AgentType:        service.resolveBackend(agent.AgentType, team.Agents),
		AgentName:        agent.AgentName,
		ConversationType: agent.ConversationType,
		Status:           agent.Status,
		CLIPath:          teamSessionServiceCloneStringPtr(agent.CLIPath),
	}

	updatedAgents := append(cloneTeamSessionAgents(team.Agents), newAgent)
	if err := teamSessionServiceRepoUpdate(service.repo, teamID, map[string]any{
		"agents":    updatedAgents,
		"updatedAt": time.Now().UnixMilli(),
	}); err != nil {
		return TeamAgent{}, err
	}

	if session := service.getSession(teamID); session != nil {
		session.AddAgent(newAgent)
	}

	return newAgent, nil
}

func (service *TeamSessionService) resolveBackend(agentType string, agents []TeamAgent) string {
	if agentType != "acp" {
		return agentType
	}

	lead := teamSessionServiceFindLeadAgent(agents)
	if lead != nil && lead.AgentType != "acp" {
		return lead.AgentType
	}

	return "claude"
}

func (service *TeamSessionService) resolveConversationType(agentType string) task.AgentType {
	switch agentType {
	case "gemini":
		return task.AgentTypeGemini
	case "codex":
		return task.AgentTypeAcp
	case "openclaw-gateway":
		return task.AgentTypeOpenClawGateway
	case "nanobot":
		return task.AgentTypeNanobot
	case "remote":
		return task.AgentTypeRemote
	default:
		return task.AgentTypeAcp
	}
}

// RenameAgent mirrors renameAgent().
func (service *TeamSessionService) RenameAgent(teamID string, slotID string, newName string) error {
	if session := service.getSession(teamID); session != nil {
		return session.RenameAgent(slotID, newName)
	}

	team, err := teamSessionServiceRepoFindByID(service.repo, teamID)
	if err != nil {
		return err
	}
	if team == nil {
		return fmt.Errorf("Team %q not found", teamID)
	}

	updatedAgents := make([]TeamAgent, len(team.Agents))
	for index, existingAgent := range team.Agents {
		updatedAgent := existingAgent
		if existingAgent.SlotID == slotID {
			updatedAgent.AgentName = strings.TrimSpace(newName)
		}

		updatedAgents[index] = updatedAgent
	}

	return teamSessionServiceRepoUpdate(service.repo, teamID, map[string]any{
		"agents":    updatedAgents,
		"updatedAt": time.Now().UnixMilli(),
	})
}

// RemoveAgent mirrors removeAgent().
func (service *TeamSessionService) RemoveAgent(teamID string, slotID string) error {
	team, err := teamSessionServiceRepoFindByID(service.repo, teamID)
	if err != nil {
		return err
	}
	if team == nil {
		return fmt.Errorf("Team %q not found", teamID)
	}

	if session := service.getSession(teamID); session != nil {
		session.RemoveAgent(slotID)
	}

	updatedAgents := make([]TeamAgent, 0, len(team.Agents))
	for _, agent := range team.Agents {
		if agent.SlotID == slotID {
			continue
		}

		updatedAgents = append(updatedAgents, agent)
	}

	return teamSessionServiceRepoUpdate(service.repo, teamID, map[string]any{
		"agents":    updatedAgents,
		"updatedAt": time.Now().UnixMilli(),
	})
}

// GetOrStartSession mirrors getOrStartSession().
func (service *TeamSessionService) GetOrStartSession(teamID string) (*TeamSession, error) {
	if existing := service.getSession(teamID); existing != nil {
		return existing, nil
	}

	team, err := teamSessionServiceRepoFindByID(service.repo, teamID)
	if err != nil {
		return nil, err
	}
	if team == nil {
		return nil, fmt.Errorf("Team %q not found", teamID)
	}

	var session *TeamSession
	spawnAgent := func(agentName string, agentType *string) (TeamAgent, error) {
		resolvedAgentType := "claude"
		if agentType != nil && *agentType != "" {
			resolvedAgentType = *agentType
		}

		newAgent, addAgentErr := service.AddAgent(teamID, AddAgentParams{
			ConversationID:   "",
			Role:             TeammateRoleTeammate,
			AgentType:        resolvedAgentType,
			AgentName:        agentName,
			Status:           TeammateStatusPending,
			ConversationType: string(service.resolveConversationType(resolvedAgentType)),
		})
		if addAgentErr != nil {
			return TeamAgent{}, addAgentErr
		}

		if session != nil && newAgent.ConversationID != "" {
			agentSlotID := newAgent.SlotID
			stdioConfig := session.GetStdioConfig(&agentSlotID)
			if stdioConfig != nil {
				if updateConversationErr := teamSessionServiceUpdateConversation(
					service.conversationService,
					newAgent.ConversationID,
					commontypes.ChatConversation{
						"extra": map[string]any{
							"teamMcpStdioConfig": stdioConfig,
						},
					},
					true,
				); updateConversationErr != nil {
					return TeamAgent{}, updateConversationErr
				}
			}
		}

		return newAgent, nil
	}

	session = NewTeamSession(*team, service.repo, service.workerTaskManager, spawnAgent)
	service.setSession(teamID, session)

	if _, err := session.StartMcpServer(); err != nil {
		return nil, err
	}

	if err := service.injectAgentStdioConfig(team.Agents, session); err != nil {
		return nil, err
	}

	return session, nil
}

// StopSession mirrors stopSession().
func (service *TeamSessionService) StopSession(teamID string) error {
	if session := service.getSession(teamID); session != nil {
		if err := session.Dispose(); err != nil {
			return err
		}
	}

	service.deleteSession(teamID)
	return nil
}

// StopAllSessions mirrors stopAllSessions().
func (service *TeamSessionService) StopAllSessions() error {
	for _, id := range service.sessionIDs() {
		if err := service.StopSession(id); err != nil {
			return err
		}
	}

	return nil
}

func (service *TeamSessionService) buildAgentsWithConversations(
	teamName string,
	teamID string,
	workspace string,
	agents []TeamAgent,
	result []TeamAgent,
) error {
	if len(agents) == 0 {
		return nil
	}

	var waitGroup sync.WaitGroup
	errorChannel := make(chan error, len(agents))

	for index, agent := range agents {
		waitGroup.Add(1)

		go func(index int, agent TeamAgent) {
			defer waitGroup.Done()

			conversation, err := service.createConversationForAgent(
				teamName,
				teamID,
				workspace,
				agent,
				agents,
				nil,
				nil,
			)
			if err != nil {
				errorChannel <- err
				return
			}

			slotID := agent.SlotID
			if slotID == "" {
				slotID = "slot-" + commonutils.UUID(8)
			}

			clonedAgent := agent
			clonedAgent.SlotID = slotID
			clonedAgent.ConversationID = teamSessionServiceConversationID(conversation)
			result[index] = clonedAgent
		}(index, agent)
	}

	waitGroup.Wait()
	close(errorChannel)

	for err := range errorChannel {
		if err != nil {
			return err
		}
	}

	return nil
}

func (service *TeamSessionService) createConversationForAgent(
	teamName string,
	teamID string,
	workspace string,
	agent TeamAgent,
	agents []TeamAgent,
	inheritedSessionMode *string,
	inheritedModelID *string,
) (commontypes.ChatConversation, error) {
	conversationType := service.resolveConversationType(agent.AgentType)
	if agent.ConversationType != "" {
		conversationType = task.AgentType(agent.ConversationType)
	}

	extra := map[string]any{
		"workspace":       workspace,
		"customWorkspace": true,
		"backend":         commontypes.AcpBackendAll(service.resolveBackend(agent.AgentType, agents)),
		"agentName":       agent.AgentName,
		"teamId":          teamID,
	}

	if agent.CLIPath != nil && *agent.CLIPath != "" {
		extra["cliPath"] = *agent.CLIPath
	}
	if inheritedSessionMode != nil {
		extra["sessionMode"] = *inheritedSessionMode
	}
	if inheritedModelID != nil {
		extra["currentModelId"] = *inheritedModelID
	}

	conversation, err := teamSessionServiceCreateConversation(service.conversationService, map[string]any{
		"type":  conversationType,
		"name":  fmt.Sprintf("%s - %s", teamName, agent.AgentName),
		"model": commonconfig.TProviderWithModel{},
		"extra": extra,
	})
	if err != nil {
		return nil, err
	}

	conversationID := teamSessionServiceConversationID(conversation)
	if conversationID == "" {
		return nil, fmt.Errorf("TODO(refactor-go): created conversation is missing id for team %q agent %q", teamID, agent.AgentName)
	}

	if err := teamSessionServiceUpdateConversation(
		service.conversationService,
		conversationID,
		commontypes.ChatConversation{
			"extra": map[string]any{
				"teamId": teamID,
			},
		},
		true,
	); err != nil {
		return nil, err
	}

	return conversation, nil
}

func (service *TeamSessionService) injectAgentStdioConfig(agents []TeamAgent, session *TeamSession) error {
	if len(agents) == 0 {
		return nil
	}

	var waitGroup sync.WaitGroup
	errorChannel := make(chan error, len(agents))

	for _, agent := range agents {
		if agent.ConversationID == "" {
			continue
		}

		waitGroup.Add(1)

		go func(agent TeamAgent) {
			defer waitGroup.Done()

			agentSlotID := agent.SlotID
			agentStdioConfig := session.GetStdioConfig(&agentSlotID)
			if err := teamSessionServiceUpdateConversation(
				service.conversationService,
				agent.ConversationID,
				commontypes.ChatConversation{
					"extra": map[string]any{
						"teamMcpStdioConfig": agentStdioConfig,
					},
				},
				true,
			); err != nil {
				errorChannel <- err
				return
			}

			if teamSessionServiceIsNil(service.workerTaskManager) {
				errorChannel <- fmt.Errorf("TODO(refactor-go): wire IWorkerTaskManager before calling TeamSessionService.GetOrStartSession")
				return
			}

			skipCache := true
			if _, err := service.workerTaskManager.GetOrBuildTask(
				agent.ConversationID,
				&task.BuildConversationOptions{SkipCache: &skipCache},
			); err != nil {
				errorChannel <- err
			}
		}(agent)
	}

	waitGroup.Wait()
	close(errorChannel)

	for err := range errorChannel {
		if err != nil {
			return err
		}
	}

	return nil
}

func (service *TeamSessionService) deleteTeamConversations(team TTeam) {
	var waitGroup sync.WaitGroup
	errorChannel := make(chan error, len(team.Agents))

	for _, agent := range team.Agents {
		if agent.ConversationID == "" {
			continue
		}

		waitGroup.Add(1)

		go func(conversationID string) {
			defer waitGroup.Done()
			if err := teamSessionServiceDeleteConversation(service.conversationService, conversationID); err != nil {
				errorChannel <- err
			}
		}(agent.ConversationID)
	}

	waitGroup.Wait()
	close(errorChannel)

	for err := range errorChannel {
		if err != nil {
			log.Printf("[TeamSessionService] Failed to delete conversation: %v", err)
		}
	}
}

func (service *TeamSessionService) getSession(teamID string) *TeamSession {
	if service == nil || service.sessions == nil {
		return nil
	}

	return service.sessions[teamID]
}

func (service *TeamSessionService) setSession(teamID string, session *TeamSession) {
	if service == nil {
		return
	}

	if service.sessions == nil {
		service.sessions = map[string]*TeamSession{}
	}

	service.sessions[teamID] = session
}

func (service *TeamSessionService) deleteSession(teamID string) {
	if service == nil || service.sessions == nil {
		return
	}

	delete(service.sessions, teamID)
}

func (service *TeamSessionService) sessionIDs() []string {
	if service == nil || service.sessions == nil {
		return []string{}
	}

	ids := make([]string, 0, len(service.sessions))
	for id := range service.sessions {
		ids = append(ids, id)
	}

	return ids
}

func (params AddAgentParams) toTeamAgent() TeamAgent {
	return TeamAgent{
		ConversationID:   params.ConversationID,
		Role:             params.Role,
		AgentType:        params.AgentType,
		AgentName:        params.AgentName,
		ConversationType: params.ConversationType,
		Status:           params.Status,
		CLIPath:          teamSessionServiceCloneStringPtr(params.CLIPath),
	}
}

func teamSessionServiceFindLeadAgent(agents []TeamAgent) *TeamAgent {
	for index := range agents {
		if agents[index].Role == TeammateRoleLead {
			return &agents[index]
		}
	}

	return nil
}

func teamSessionServiceConversationID(conversation commontypes.ChatConversation) string {
	if conversation == nil {
		return ""
	}

	return teamSessionServiceStringValue(conversation["id"])
}

func teamSessionServiceRepoCreate(repo any, team TTeam) error {
	_, err := teamSessionServiceCallMethod(repo, "Create", team)
	return err
}

func teamSessionServiceRepoFindByID(repo any, id string) (*TTeam, error) {
	value, err := teamSessionServiceCallMethod(repo, "FindById", id)
	if err != nil {
		return nil, err
	}
	if teamSessionServiceIsNil(value) {
		return nil, nil
	}

	decoded, ok := teamSessionServiceDecodeJSONValue[TTeam](value)
	if !ok {
		return nil, fmt.Errorf("TODO(refactor-go): decode repo.FindById(%q) result into team.TTeam", id)
	}

	return &decoded, nil
}

func teamSessionServiceRepoFindAll(repo any, userID string) ([]TTeam, error) {
	value, err := teamSessionServiceCallMethod(repo, "FindAll", userID)
	if err != nil {
		return nil, err
	}
	if teamSessionServiceIsNil(value) {
		return []TTeam{}, nil
	}

	decoded, ok := teamSessionServiceDecodeJSONValue[[]TTeam](value)
	if !ok {
		return nil, fmt.Errorf("TODO(refactor-go): decode repo.FindAll(%q) result into []team.TTeam", userID)
	}

	return decoded, nil
}

func teamSessionServiceRepoUpdate(repo any, id string, updates map[string]any) error {
	_, err := teamSessionServiceCallMethod(repo, "Update", id, updates)
	return err
}

func teamSessionServiceRepoDeleteMailboxByTeam(repo any, id string) error {
	_, err := teamSessionServiceCallMethod(repo, "DeleteMailboxByTeam", id)
	return err
}

func teamSessionServiceRepoDeleteTasksByTeam(repo any, id string) error {
	_, err := teamSessionServiceCallMethod(repo, "DeleteTasksByTeam", id)
	return err
}

func teamSessionServiceRepoDelete(repo any, id string) error {
	_, err := teamSessionServiceCallMethod(repo, "Delete", id)
	return err
}

func teamSessionServiceCreateConversation(
	conversationService any,
	params map[string]any,
) (commontypes.ChatConversation, error) {
	value, err := teamSessionServiceCallMethod(conversationService, "CreateConversation", params)
	if err != nil {
		return nil, err
	}
	if teamSessionServiceIsNil(value) {
		return nil, fmt.Errorf("TODO(refactor-go): CreateConversation returned <nil>")
	}

	decoded, ok := teamSessionServiceDecodeJSONValue[commontypes.ChatConversation](value)
	if !ok {
		return nil, fmt.Errorf("TODO(refactor-go): decode conversationService.CreateConversation result into common/types.ChatConversation")
	}

	return decoded, nil
}

func teamSessionServiceGetConversation(
	conversationService any,
	id string,
) (commontypes.ChatConversation, error) {
	value, err := teamSessionServiceCallMethod(conversationService, "GetConversation", id)
	if err != nil {
		return nil, err
	}
	if teamSessionServiceIsNil(value) {
		return nil, nil
	}

	decoded, ok := teamSessionServiceDecodeJSONValue[commontypes.ChatConversation](value)
	if !ok {
		return nil, fmt.Errorf("TODO(refactor-go): decode conversationService.GetConversation(%q) result into common/types.ChatConversation", id)
	}

	return decoded, nil
}

func teamSessionServiceUpdateConversation(
	conversationService any,
	id string,
	updates commontypes.ChatConversation,
	mergeExtra bool,
) error {
	_, err := teamSessionServiceCallMethod(conversationService, "UpdateConversation", id, updates, mergeExtra)
	return err
}

func teamSessionServiceDeleteConversation(conversationService any, id string) error {
	_, err := teamSessionServiceCallMethod(conversationService, "DeleteConversation", id)
	return err
}

func teamSessionServiceCallMethod(target any, methodName string, args ...any) (any, error) {
	if teamSessionServiceIsNil(target) {
		return nil, fmt.Errorf("TODO(refactor-go): cannot call %s on <nil>", methodName)
	}

	targetValue := reflect.ValueOf(target)
	method := targetValue.MethodByName(methodName)
	if !method.IsValid() && targetValue.Kind() != reflect.Pointer && targetValue.CanAddr() {
		method = targetValue.Addr().MethodByName(methodName)
	}

	if !method.IsValid() {
		return nil, fmt.Errorf("TODO(refactor-go): method %s is not available on %T", methodName, target)
	}

	callArgs, err := teamSessionServiceBuildCallArgs(method.Type(), args)
	if err != nil {
		return nil, err
	}

	results := method.Call(callArgs)
	if len(results) == 0 {
		return nil, nil
	}

	errorType := reflect.TypeOf((*error)(nil)).Elem()
	last := results[len(results)-1]
	if last.IsValid() && last.Type().Implements(errorType) {
		if !last.IsNil() {
			return nil, last.Interface().(error)
		}

		if len(results) == 1 {
			return nil, nil
		}

		return results[0].Interface(), nil
	}

	return results[0].Interface(), nil
}

func teamSessionServiceBuildCallArgs(methodType reflect.Type, args []any) ([]reflect.Value, error) {
	if methodType.IsVariadic() {
		return nil, fmt.Errorf("TODO(refactor-go): variadic external methods are not supported")
	}

	if len(args) != methodType.NumIn() {
		return nil, fmt.Errorf("TODO(refactor-go): expected %d args, got %d", methodType.NumIn(), len(args))
	}

	callArgs := make([]reflect.Value, 0, len(args))
	for index, argument := range args {
		paramType := methodType.In(index)
		if argument == nil {
			callArgs = append(callArgs, reflect.Zero(paramType))
			continue
		}

		argumentValue := reflect.ValueOf(argument)
		if argumentValue.IsValid() && argumentValue.Type().AssignableTo(paramType) {
			callArgs = append(callArgs, argumentValue)
			continue
		}

		if argumentValue.IsValid() && argumentValue.Type().ConvertibleTo(paramType) {
			callArgs = append(callArgs, argumentValue.Convert(paramType))
			continue
		}

		converted, ok := teamSessionServiceJSONConvert(argument, paramType)
		if !ok {
			return nil, fmt.Errorf(
				"TODO(refactor-go): cannot convert argument %d (%T) to %s",
				index,
				argument,
				paramType.String(),
			)
		}

		callArgs = append(callArgs, converted)
	}

	return callArgs, nil
}

func teamSessionServiceJSONConvert(value any, targetType reflect.Type) (reflect.Value, bool) {
	if targetType.Kind() == reflect.Interface {
		return reflect.ValueOf(value), true
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return reflect.Value{}, false
	}

	target := reflect.New(targetType)
	if err := json.Unmarshal(raw, target.Interface()); err != nil {
		return reflect.Value{}, false
	}

	if targetType.Kind() == reflect.Pointer {
		return target, true
	}

	return target.Elem(), true
}

func teamSessionServiceDecodeJSONValue[T any](value any) (T, bool) {
	var zero T
	if value == nil {
		return zero, false
	}

	if typed, ok := value.(T); ok {
		return typed, true
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return zero, false
	}

	var decoded T
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return zero, false
	}

	return decoded, true
}

func teamSessionServiceAsStringAnyMap(value any) map[string]any {
	switch typed := value.(type) {
	case nil:
		return nil
	case map[string]any:
		return typed
	case commontypes.ChatConversation:
		return map[string]any(typed)
	default:
		decoded, ok := teamSessionServiceDecodeJSONValue[map[string]any](value)
		if !ok {
			return nil
		}

		return decoded
	}
}

func teamSessionServiceStringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case *string:
		if typed == nil {
			return ""
		}

		return *typed
	default:
		return ""
	}
}

func teamSessionServiceCloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}

func teamSessionServiceStringPtr(value string) *string {
	return &value
}

func teamSessionServiceIsNil(value any) bool {
	if value == nil {
		return true
	}

	inspected := reflect.ValueOf(value)
	switch inspected.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func:
		return inspected.IsNil()
	default:
		return false
	}
}
