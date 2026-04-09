/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package adapters

import (
	"fmt"

	team "ditto-golang/src/process/team"
)

// TODO(refactor-go): Replace the runtime prompt builder hooks below with
// direct imports from:
// - golang/src/process/team/prompts/leadPrompt.go
// - golang/src/process/team/prompts/teammatePrompt.go
//
// The prompt files are still placeholders, so this file keeps only the role
// dispatch and parameter shaping logic from the TypeScript source.

// BuildRolePromptAvailableAgentType mirrors the inline TS object
// { type: string; name: string } used by availableAgentTypes.
type BuildRolePromptAvailableAgentType struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

// BuildRolePromptParams mirrors src/process/team/adapters/buildRolePrompt.ts
// BuildRolePromptParams.
type BuildRolePromptParams struct {
	Agent               team.TeamAgent                      `json:"agent"`
	MailboxMessages     []team.MailboxMessage               `json:"mailboxMessages"`
	Tasks               []team.TeamTask                     `json:"tasks"`
	Teammates           []team.TeamAgent                    `json:"teammates"`
	AvailableAgentTypes []BuildRolePromptAvailableAgentType `json:"availableAgentTypes,omitempty"`
	RenamedAgents       map[string]string                   `json:"renamedAgents,omitempty"`
}

type buildRolePromptLeadPromptParams struct {
	Teammates           []team.TeamAgent                    `json:"teammates"`
	Tasks               []team.TeamTask                     `json:"tasks"`
	UnreadMessages      []team.MailboxMessage               `json:"unreadMessages"`
	AvailableAgentTypes []BuildRolePromptAvailableAgentType `json:"availableAgentTypes,omitempty"`
	RenamedAgents       map[string]string                   `json:"renamedAgents,omitempty"`
}

type buildRolePromptTeammatePromptParams struct {
	Agent          team.TeamAgent        `json:"agent"`
	Lead           team.TeamAgent        `json:"lead"`
	Teammates      []team.TeamAgent      `json:"teammates"`
	AssignedTasks  []team.TeamTask       `json:"assignedTasks"`
	UnreadMessages []team.MailboxMessage `json:"unreadMessages"`
	RenamedAgents  map[string]string     `json:"renamedAgents,omitempty"`
}

var (
	buildRolePromptLeadPromptRuntime func(params buildRolePromptLeadPromptParams) string
	buildRolePromptTeammateRuntime   func(params buildRolePromptTeammatePromptParams) string
)

// BuildRolePrompt mirrors buildRolePrompt().
func BuildRolePrompt(params BuildRolePromptParams) string {
	agent := params.Agent
	mailboxMessages := params.MailboxMessages
	tasks := params.Tasks
	teammates := params.Teammates
	availableAgentTypes := params.AvailableAgentTypes
	renamedAgents := params.RenamedAgents

	if agent.Role == "lead" {
		if buildRolePromptLeadPromptRuntime == nil {
			panic(fmt.Errorf("TODO(refactor-go): wire prompts.BuildLeadPrompt before calling adapters.BuildRolePrompt"))
		}

		return buildRolePromptLeadPromptRuntime(buildRolePromptLeadPromptParams{
			Teammates:           teammates,
			Tasks:               tasks,
			UnreadMessages:      mailboxMessages,
			AvailableAgentTypes: availableAgentTypes,
			RenamedAgents:       renamedAgents,
		})
	}

	lead := agent
	otherTeammates := make([]team.TeamAgent, 0, len(teammates))
	for _, teammate := range teammates {
		if teammate.Role == "lead" {
			lead = teammate
			continue
		}

		otherTeammates = append(otherTeammates, teammate)
	}

	assignedTasks := make([]team.TeamTask, 0, len(tasks))
	for _, task := range tasks {
		if task.Owner == nil {
			continue
		}

		if *task.Owner == agent.SlotID || *task.Owner == agent.AgentName {
			assignedTasks = append(assignedTasks, task)
		}
	}

	if buildRolePromptTeammateRuntime == nil {
		panic(fmt.Errorf("TODO(refactor-go): wire prompts.BuildTeammatePrompt before calling adapters.BuildRolePrompt"))
	}

	return buildRolePromptTeammateRuntime(buildRolePromptTeammatePromptParams{
		Agent:          agent,
		Lead:           lead,
		Teammates:      otherTeammates,
		AssignedTasks:  assignedTasks,
		UnreadMessages: mailboxMessages,
		RenamedAgents:  renamedAgents,
	})
}
