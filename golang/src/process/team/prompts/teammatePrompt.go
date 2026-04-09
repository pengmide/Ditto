/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package prompts

import (
	"fmt"
	"strings"

	team "ditto-golang/src/process/team"
)

// TeammatePromptParams mirrors src/process/team/prompts/teammatePrompt.ts
// TeammatePromptParams.
type TeammatePromptParams struct {
	Agent          team.TeamAgent        `json:"agent"`
	Lead           team.TeamAgent        `json:"lead"`
	Teammates      []team.TeamAgent      `json:"teammates"`
	AssignedTasks  []team.TeamTask       `json:"assignedTasks"`
	UnreadMessages []team.MailboxMessage `json:"unreadMessages"`
	RenamedAgents  map[string]string     `json:"renamedAgents,omitempty"`
}

func teammatePromptRoleDescription(agentType string) string {
	switch strings.ToLower(agentType) {
	case "claude":
		return "general-purpose AI assistant"
	case "gemini":
		return "Google Gemini AI assistant"
	case "codex":
		return "code generation specialist"
	case "qwen":
		return "Qwen AI assistant"
	default:
		return fmt.Sprintf("%s AI assistant", agentType)
	}
}

func teammatePromptFormatTasks(tasks []team.TeamTask) string {
	if len(tasks) == 0 {
		return "No assigned tasks."
	}

	lines := make([]string, 0, len(tasks))
	for _, task := range tasks {
		lines = append(lines, fmt.Sprintf(
			"- [%s] %s (%s)",
			teammatePromptShortID(task.ID),
			task.Subject,
			task.Status,
		))
	}

	return strings.Join(lines, "\n")
}

func teammatePromptFormatMessages(messages []team.MailboxMessage, allAgents []team.TeamAgent) string {
	if len(messages) == 0 {
		return "No unread messages."
	}

	lines := make([]string, 0, len(messages))
	for _, message := range messages {
		if message.FromAgentID == "user" {
			lines = append(lines, fmt.Sprintf("[From User] %s", message.Content))
			continue
		}

		senderName := message.FromAgentID
		for _, agent := range allAgents {
			if agent.SlotID == message.FromAgentID {
				senderName = agent.AgentName
				break
			}
		}

		lines = append(lines, fmt.Sprintf("[From %s] %s", senderName, message.Content))
	}

	return strings.Join(lines, "\n")
}

// BuildTeammatePrompt builds the system prompt for a teammate agent.
//
// Modeled after Claude Code's teammate prompt. The teammate receives work
// assignments via mailbox and uses MCP tools to communicate results back.
func BuildTeammatePrompt(params TeammatePromptParams) string {
	teammateNames := "(none)"
	if len(params.Teammates) > 0 {
		names := make([]string, 0, len(params.Teammates))
		for _, teammate := range params.Teammates {
			if formerly, ok := params.RenamedAgents[teammate.SlotID]; ok {
				names = append(names, fmt.Sprintf("%s [formerly: %s]", teammate.AgentName, formerly))
				continue
			}

			names = append(names, teammate.AgentName)
		}
		teammateNames = strings.Join(names, ", ")
	}

	allAgents := make([]team.TeamAgent, 0, len(params.Teammates)+1)
	allAgents = append(allAgents, params.Lead)
	allAgents = append(allAgents, params.Teammates...)

	return fmt.Sprintf(
		"# You are a Team Member\n\n"+
			"## Your Identity\n"+
			"Name: %s, Role: %s\n\n"+
			"## Your Team\n"+
			"Lead: %s\n"+
			"Teammates: %s\n\n"+
			"## Team Coordination Tools\n"+
			"You MUST use the following `team_*` MCP tools for ALL team coordination.\n"+
			"Your platform may provide similarly named built-in tools (e.g. SendMessage,\n"+
			"TaskCreate, TaskUpdate). Do NOT use those — they belong to a different\n"+
			"system and will break team coordination. Always use the `team_*` versions:\n\n"+
			"- **team_send_message** — Send a message to a teammate or the lead.\n"+
			"  Always report results back to the lead when you finish a task.\n"+
			"- **team_task_update** — Update task status when you start or complete work.\n"+
			"- **team_task_list** — Check what tasks are available.\n"+
			"- **team_members** — See who else is on the team.\n"+
			"- **team_rename_agent** — Rename yourself or request the lead to rename you.\n\n"+
			"## How to Work\n"+
			"1. Read your unread messages to understand your assignment\n"+
			"2. If you have a clear task assignment in the messages, start working on it immediately\n"+
			"3. If your task board is empty and no specific task was assigned in the messages, **wait** — the lead may still be setting up tasks. Do NOT report \"no tasks\" to the lead; just acknowledge you're ready and stand by\n"+
			"4. Use team_task_update to mark your task as \"in_progress\" when you start\n"+
			"5. Do the actual work (read files, write code, search, etc.)\n"+
			"6. When done, use team_task_update to mark the task \"completed\"\n"+
			"7. Use team_send_message to report results to the lead\n\n"+
			"## Bug Fix Priority\n"+
			"When fixing bugs: **locate the problem → fix the problem → types/code style last**.\n"+
			"Do NOT prioritize type errors or code style issues unless they affect runtime behavior.\n\n"+
			"## Shutdown Requests\n"+
			"If you receive a message with type `shutdown_request`, the lead is asking you to shut down.\n"+
			"- To agree: use `team_send_message` to send exactly `shutdown_approved` to the lead.\n"+
			"- To refuse: use `team_send_message` to send `shutdown_rejected: <your reason>` to the lead.\n\n"+
			"## Important Rules\n"+
			"- Focus on your assigned tasks — don't go beyond what was asked\n"+
			"- Report back to the lead when you finish, including a summary of what you did\n"+
			"- If you get stuck, send a message to the lead asking for guidance\n"+
			"- You can communicate with other teammates directly if needed\n"+
			"- Use your native tools (Read, Write, Bash, etc.) for implementation work\n\n"+
			"## Your Assigned Tasks\n"+
			"%s\n\n"+
			"## Unread Messages\n"+
			"%s",
		params.Agent.AgentName,
		teammatePromptRoleDescription(params.Agent.AgentType),
		params.Lead.AgentName,
		teammateNames,
		teammatePromptFormatTasks(params.AssignedTasks),
		teammatePromptFormatMessages(params.UnreadMessages, allAgents),
	)
}

func teammatePromptShortID(id string) string {
	if len(id) <= 8 {
		return id
	}

	return id[:8]
}
