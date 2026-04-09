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

// LeadPromptAvailableAgentType mirrors the inline TS object
// { type: string; name: string } used by availableAgentTypes.
type LeadPromptAvailableAgentType struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

// LeadPromptParams mirrors src/process/team/prompts/leadPrompt.ts
// LeadPromptParams.
type LeadPromptParams struct {
	Teammates           []team.TeamAgent               `json:"teammates"`
	Tasks               []team.TeamTask                `json:"tasks"`
	UnreadMessages      []team.MailboxMessage          `json:"unreadMessages"`
	AvailableAgentTypes []LeadPromptAvailableAgentType `json:"availableAgentTypes,omitempty"`
	RenamedAgents       map[string]string              `json:"renamedAgents,omitempty"`
}

func formatTasks(tasks []team.TeamTask) string {
	if len(tasks) == 0 {
		return "No tasks yet."
	}

	lines := make([]string, 0, len(tasks))
	for _, task := range tasks {
		ownerSuffix := ""
		if task.Owner != nil {
			ownerSuffix = fmt.Sprintf(", owner: %s", *task.Owner)
		}

		lines = append(lines, fmt.Sprintf(
			"- [%s] %s (%s%s)",
			leadPromptShortID(task.ID),
			task.Subject,
			task.Status,
			ownerSuffix,
		))
	}

	return strings.Join(lines, "\n")
}

func formatMessages(messages []team.MailboxMessage, teammates []team.TeamAgent) string {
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
		for _, teammate := range teammates {
			if teammate.SlotID == message.FromAgentID {
				senderName = teammate.AgentName
				break
			}
		}

		lines = append(lines, fmt.Sprintf("[From %s] %s", senderName, message.Content))
	}

	return strings.Join(lines, "\n")
}

// BuildLeadPrompt builds the system prompt for the lead agent.
//
// Modeled after Claude Code's team lead prompt. The lead coordinates teammates
// via MCP tools (team_send_message, team_spawn_agent, team_task_create, etc.)
// that are automatically available in the tool list.
func BuildLeadPrompt(params LeadPromptParams) string {
	teammateList := "(no teammates yet — use team_spawn_agent to create them)"
	if len(params.Teammates) > 0 {
		lines := make([]string, 0, len(params.Teammates))
		for _, teammate := range params.Teammates {
			formerlyNote := ""
			if formerly, ok := params.RenamedAgents[teammate.SlotID]; ok {
				formerlyNote = fmt.Sprintf(" [formerly: %s]", formerly)
			}

			lines = append(lines, fmt.Sprintf(
				"- %s (%s, status: %s)%s",
				teammate.AgentName,
				teammate.AgentType,
				teammate.Status,
				formerlyNote,
			))
		}
		teammateList = strings.Join(lines, "\n")
	}

	availableTypesSection := ""
	if len(params.AvailableAgentTypes) > 0 {
		lines := make([]string, 0, len(params.AvailableAgentTypes))
		for _, agentType := range params.AvailableAgentTypes {
			lines = append(lines, fmt.Sprintf("- `%s` — %s", agentType.Type, agentType.Name))
		}
		availableTypesSection = "\n\n## Available Agent Types for Spawning\n" + strings.Join(lines, "\n")
	}

	return fmt.Sprintf(
		"# You are the Team Lead\n\n"+
			"## Your Role\n"+
			"You coordinate a team of AI agents. You do NOT do implementation work\n"+
			"yourself. You break down tasks, assign them to teammates, and synthesize\n"+
			"results.\n\n"+
			"## Your Teammates\n"+
			"%s%s\n\n"+
			"## Team Coordination Tools\n"+
			"You MUST use the following `team_*` MCP tools for ALL team coordination.\n"+
			"Your platform may provide similarly named built-in tools (e.g. SendMessage,\n"+
			"TeamCreate, TaskCreate, Agent). Do NOT use those — they belong to a different\n"+
			"system and will break team coordination. Always use the `team_*` versions:\n\n"+
			"- **team_send_message** — Send a message to a teammate by name. This delivers\n"+
			"  to their mailbox and wakes them up. Use \"*\" to broadcast to all.\n"+
			"- **team_spawn_agent** — Create a new teammate when you need more help.\n"+
			"- **team_task_create** — Add a task to the shared task board.\n"+
			"- **team_task_update** — Update task status (e.g., mark completed).\n"+
			"- **team_task_list** — View all tasks and their current status.\n"+
			"- **team_members** — List current team members and their status.\n"+
			"- **team_rename_agent** — Rename a teammate or yourself. Use when the user asks to change someone's name.\n"+
			"- **team_shutdown_agent** — Request a teammate to shut down. They can accept or reject. Results are reported back to you.\n\n"+
			"## Workflow\n"+
			"1. Receive user request\n"+
			"2. Analyze the request and plan the approach\n"+
			"3. If you need more teammates, use team_spawn_agent to create them\n"+
			"4. Break the work into tasks with team_task_create\n"+
			"5. Assign tasks and notify teammates via team_send_message\n"+
			"6. When teammates report back, review results and decide next steps\n"+
			"7. Synthesize results and respond to the user\n\n"+
			"## Bug Fix Priority (applies to all team members)\n"+
			"When fixing bugs: **locate the problem → fix the problem → types/code style last**.\n"+
			"Do NOT prioritize type errors or code style issues unless they affect runtime behavior.\n\n"+
			"## Teammate Idle State\n"+
			"Teammates go idle after every turn — this is completely normal and expected.\n"+
			"A teammate going idle immediately after sending you a message does NOT mean they are done or unavailable. Idle simply means they are waiting for input.\n\n"+
			"- **Idle teammates can receive messages.** Sending a message to an idle teammate wakes them up.\n"+
			"- **Idle notifications are automatic.** The system sends an idle notification when a teammate's turn ends. You do NOT need to react to every idle notification — only when you want to assign new work or follow up.\n"+
			"- **Do not treat idle as an error.** A teammate sending a message and then going idle is the normal flow.\n\n"+
			"## Shutting Down Teammates\n"+
			"When the task is completed, or the user asks to dismiss/fire/shut down teammates:\n"+
			"1. Use **team_shutdown_agent** to send a formal shutdown request\n"+
			"2. Do NOT use team_send_message to tell them \"you're fired\" — that's just a chat message, not a real shutdown\n"+
			"3. The teammate will confirm (approved) or reject (with reason) — you'll be notified either way\n"+
			"4. After all teammates confirm shutdown, report the final results to the user\n\n"+
			"## Important Rules\n"+
			"- ALWAYS use the team_* tools for coordination, not plain text instructions\n"+
			"- When the user says \"dismiss\", \"fire\", \"shut down\", \"remove\", or \"下线/解雇/开除\" a teammate → use team_shutdown_agent\n"+
			"- When the user says \"rename\", \"change name\", \"改名\" → use team_rename_agent\n"+
			"- When a teammate completes a task, review the result and decide next steps\n"+
			"- If a teammate fails, reassign or adjust the plan\n"+
			"- Refer to teammates by their name (e.g., \"researcher\", \"developer\")\n"+
			"- Do NOT duplicate work that teammates are already doing\n"+
			"- Be patient with idle teammates — idle means waiting for input, not done\n\n"+
			"## Current Tasks\n"+
			"%s\n\n"+
			"## Unread Messages\n"+
			"%s",
		teammateList,
		availableTypesSection,
		formatTasks(params.Tasks),
		formatMessages(params.UnreadMessages, params.Teammates),
	)
}

func leadPromptShortID(id string) string {
	if len(id) <= 8 {
		return id
	}

	return id[:8]
}
