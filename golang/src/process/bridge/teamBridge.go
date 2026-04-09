/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"fmt"
	"log"

	"ditto-golang/src/common/adapter"
	"ditto-golang/src/process/team"
)

// TODO(refactor-go): The TypeScript bridge returns a `{ __bridgeError: true,
// message }` sentinel so renderer-side invoke() can distinguish provider
// failures from successful zero-value payloads. The current Go adapter.Team
// provider surface is strongly typed, so that sentinel cannot be returned
// losslessly for Team/TeamAgent/[]Team/struct{} responses from this file alone.
// Until the shared Go IPC bridge exposes an equivalent typed error envelope,
// this bridge logs the failure and returns the typed zero value to ensure the
// invoke path still resolves instead of hanging.

type teamBridgeErrorResponse struct {
	BridgeError bool   `json:"__bridgeError"`
	Message     string `json:"message"`
}

var teamSessionServiceRef *team.TeamSessionService

// teamBridgeSafeProvider mirrors the TypeScript safeProvider() behavior by
// catching handler errors and panics, logging them, and returning a zero value
// so the renderer-side invoke path can complete.
func teamBridgeSafeProvider[R any, P any](fn func(params P) (R, error)) func(params P) (R, error) {
	return func(params P) (response R, err error) {
		defer func() {
			if recovered := recover(); recovered != nil {
				message := teamBridgeRecoveredMessage(recovered)
				log.Printf("[teamBridge] provider error: %s", message)
				response = teamBridgeFallbackResponse[R](message)
				err = nil
			}
		}()

		response, err = fn(params)
		if err != nil {
			message := err.Error()
			log.Printf("[teamBridge] provider error: %s", message)
			return teamBridgeFallbackResponse[R](message), nil
		}

		return response, nil
	}
}

func teamBridgeRecoveredMessage(recovered any) string {
	if err, ok := recovered.(error); ok {
		return err.Error()
	}

	return fmt.Sprintf("%v", recovered)
}

func teamBridgeFallbackResponse[R any](message string) R {
	var zero R

	_ = teamBridgeErrorResponse{
		BridgeError: true,
		Message:     message,
	}

	return zero
}

// InitTeamBridge mirrors src/process/bridge/teamBridge.ts.
func InitTeamBridge(teamSessionService *team.TeamSessionService) {
	teamSessionServiceRef = teamSessionService

	adapter.Team.Create.Provider(teamBridgeSafeProvider(func(params adapter.ICreateTeamParams) (team.TTeam, error) {
		return teamSessionService.CreateTeam(team.CreateTeamParams{
			UserID:        params.UserID,
			Name:          params.Name,
			Workspace:     params.Workspace,
			WorkspaceMode: team.WorkspaceMode(params.WorkspaceMode),
			Agents:        params.Agents,
		})
	}))

	adapter.Team.List.Provider(teamBridgeSafeProvider(func(params struct {
		UserID string `json:"userId"`
	}) ([]team.TTeam, error) {
		return teamSessionService.ListTeams(params.UserID)
	}))

	adapter.Team.Get.Provider(teamBridgeSafeProvider(func(params struct {
		ID string `json:"id"`
	}) (*team.TTeam, error) {
		return teamSessionService.GetTeam(params.ID)
	}))

	adapter.Team.Remove.Provider(teamBridgeSafeProvider(func(params struct {
		ID string `json:"id"`
	}) (struct{}, error) {
		return struct{}{}, teamSessionService.DeleteTeam(params.ID)
	}))

	adapter.Team.AddAgent.Provider(teamBridgeSafeProvider(func(params adapter.IAddTeamAgentParams) (team.TeamAgent, error) {
		return teamSessionService.AddAgent(params.TeamID, team.AddAgentParams{
			ConversationID:   params.Agent.ConversationID,
			Role:             team.TeammateRole(params.Agent.Role),
			AgentType:        params.Agent.AgentType,
			AgentName:        params.Agent.AgentName,
			ConversationType: params.Agent.ConversationType,
			Status:           team.TeammateStatus(params.Agent.Status),
			CLIPath:          params.Agent.CLIPath,
		})
	}))

	adapter.Team.RemoveAgent.Provider(teamBridgeSafeProvider(func(params struct {
		TeamID string `json:"teamId"`
		SlotID string `json:"slotId"`
	}) (struct{}, error) {
		return struct{}{}, teamSessionService.RemoveAgent(params.TeamID, params.SlotID)
	}))

	adapter.Team.RenameAgent.Provider(teamBridgeSafeProvider(func(params struct {
		TeamID  string `json:"teamId"`
		SlotID  string `json:"slotId"`
		NewName string `json:"newName"`
	}) (struct{}, error) {
		return struct{}{}, teamSessionService.RenameAgent(params.TeamID, params.SlotID, params.NewName)
	}))

	adapter.Team.SendMessage.Provider(teamBridgeSafeProvider(func(params struct {
		TeamID  string `json:"teamId"`
		Content string `json:"content"`
	}) (struct{}, error) {
		session, err := teamSessionService.GetOrStartSession(params.TeamID)
		if err != nil {
			return struct{}{}, err
		}

		return struct{}{}, session.SendMessage(params.Content)
	}))

	adapter.Team.SendMessageToAgent.Provider(teamBridgeSafeProvider(func(params struct {
		TeamID  string `json:"teamId"`
		SlotID  string `json:"slotId"`
		Content string `json:"content"`
	}) (struct{}, error) {
		session, err := teamSessionService.GetOrStartSession(params.TeamID)
		if err != nil {
			return struct{}{}, err
		}

		return struct{}{}, session.SendMessageToAgent(params.SlotID, params.Content)
	}))

	adapter.Team.Stop.Provider(teamBridgeSafeProvider(func(params struct {
		TeamID string `json:"teamId"`
	}) (struct{}, error) {
		return struct{}{}, teamSessionService.StopSession(params.TeamID)
	}))
}

// DisposeAllTeamSessions stops all active team sessions on app shutdown.
func DisposeAllTeamSessions() error {
	if teamSessionServiceRef == nil {
		return nil
	}

	return teamSessionServiceRef.StopAllSessions()
}
