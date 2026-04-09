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

// AgentPayload is the message payload built by the adapter to send to an agent.
type AgentPayload struct {
	Message string           `json:"message"`
	Tools   []ToolDefinition `json:"tools,omitempty"`
}

// ToolDefinition describes a tool injected into platforms that support tool use.
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// AgentToolCall represents a structured tool call returned by an agent.
type AgentToolCall struct {
	Name  string         `json:"name"`
	Input map[string]any `json:"input"`
}

// AgentResponse accumulates the raw text and tool blocks returned by an agent.
type AgentResponse struct {
	Text      string          `json:"text"`
	ToolCalls []AgentToolCall `json:"toolCalls,omitempty"`
}

// BuildPayloadAvailableAgentType mirrors the inline TS object used by
// availableAgentTypes.
type BuildPayloadAvailableAgentType struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

// BuildPayloadParams mirrors src/process/team/adapters/PlatformAdapter.ts
// BuildPayloadParams.
type BuildPayloadParams struct {
	Agent               team.TeamAgent                   `json:"agent"`
	MailboxMessages     []team.MailboxMessage            `json:"mailboxMessages"`
	Tasks               []team.TeamTask                  `json:"tasks"`
	Teammates           []team.TeamAgent                 `json:"teammates"`
	AvailableAgentTypes []BuildPayloadAvailableAgentType `json:"availableAgentTypes,omitempty"`
	RenamedAgents       map[string]string                `json:"renamedAgents,omitempty"`
}

// TeamPlatformAdapter is the unified adapter interface for cross-platform agent
// communication.
type TeamPlatformAdapter interface {
	GetCapability() team.PlatformCapability
	BuildPayload(params BuildPayloadParams) AgentPayload
	ParseResponse(response AgentResponse) ([]team.ParsedAction, error)
}

// CreatePlatformAdapter returns the appropriate adapter for a given
// conversation type.
//
// All conversation types currently use the XML fallback adapter because
// team-specific tools cannot be injected into an existing agent session. XML
// instructions embedded in the message text work across all backends.
func CreatePlatformAdapter(_ string, hasMcpTools *bool) (TeamPlatformAdapter, error) {
	// TODO(refactor-go): return CreateXmlFallbackAdapter(...) once
	// golang/src/process/team/adapters/xmlFallbackAdapter.go is implemented.
	return nil, fmt.Errorf(
		"TODO(refactor-go): wire CreateXmlFallbackAdapter from golang/src/process/team/adapters/xmlFallbackAdapter.go",
	)
}
