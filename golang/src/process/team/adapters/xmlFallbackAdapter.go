/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package adapters

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	team "ditto-golang/src/process/team"
)

const teamInstructions = `## Team Coordination (XML Fallback)

The team_* MCP tools are NOT available in your current session.
Use these XML tags instead to coordinate with your team:

<send_message to="AgentName">message</send_message>
<task_create subject="..." owner="..." description="..."/>
<task_update task_id="..." status="completed"/>
<spawn_agent name="AgentName" type="agent_type"/>
<idle reason="available" summary="..." completed_task_id="..."/>`

var (
	xmlFallbackSendMessageRe = regexp.MustCompile(`(?s)<send_message\s+to="([^"]+)">(.*?)</send_message>`)
	xmlFallbackTaskCreateRe  = regexp.MustCompile(`<task_create\s+[^>]*\/>`)
	xmlFallbackTaskUpdateRe  = regexp.MustCompile(`<task_update\s+[^>]*\/>`)
	xmlFallbackSpawnAgentRe  = regexp.MustCompile(`<spawn_agent\s+[^>]*\/>`)
	xmlFallbackIdleRe        = regexp.MustCompile(`<idle\s+[^>]*\/>`)
)

type xmlSpan struct {
	Start int
	End   int
}

type parseXMLActionsResult struct {
	Actions       []team.ParsedAction
	ConsumedSpans []xmlSpan
}

// CreateXmlFallbackAdapterOptions mirrors the inline TS options object
// { hasMcpTools?: boolean }.
type CreateXmlFallbackAdapterOptions struct {
	HasMcpTools *bool `json:"hasMcpTools,omitempty"`
}

type xmlFallbackPlatformAdapter struct {
	hasMcpTools *bool
}

// Remove matched XML tag spans from a string and return the remaining text.
func removeXMLSpans(text string, spans []xmlSpan) string {
	if len(spans) == 0 {
		return text
	}

	sortedSpans := append([]xmlSpan(nil), spans...)
	sort.Slice(sortedSpans, func(i int, j int) bool {
		return sortedSpans[i].Start < sortedSpans[j].Start
	})

	var builder strings.Builder
	cursor := 0

	for _, span := range sortedSpans {
		if span.Start > len(text) {
			break
		}
		if span.Start < cursor {
			continue
		}

		builder.WriteString(text[cursor:span.Start])

		if span.End > len(text) {
			cursor = len(text)
			break
		}
		cursor = span.End
	}

	if cursor < len(text) {
		builder.WriteString(text[cursor:])
	}

	return builder.String()
}

// Extract a named attribute value from an XML tag string, order-independent.
func extractAttr(tag string, name string) *string {
	re, err := regexp.Compile(fmt.Sprintf(`(?i)%s="([^"]*)"`, regexp.QuoteMeta(name)))
	if err != nil {
		return nil
	}

	match := re.FindStringSubmatch(tag)
	if len(match) < 2 {
		return nil
	}

	return xmlFallbackStringPtr(match[1])
}

// Parse XML action tags from response text using regex.
func parseXMLActions(text string) parseXMLActionsResult {
	actions := make([]team.ParsedAction, 0)
	consumedSpans := make([]xmlSpan, 0)

	sendMessageMatches := xmlFallbackSendMessageRe.FindAllStringSubmatchIndex(text, -1)
	for _, match := range sendMessageMatches {
		if len(match) < 6 {
			continue
		}

		actions = append(actions, team.SendMessageParsedAction{
			Type:    team.ParsedActionTypeSendMessage,
			To:      text[match[2]:match[3]],
			Content: strings.TrimSpace(text[match[4]:match[5]]),
		})
		consumedSpans = append(consumedSpans, xmlSpan{
			Start: match[0],
			End:   match[1],
		})
	}

	taskCreateMatches := xmlFallbackTaskCreateRe.FindAllStringIndex(text, -1)
	for _, match := range taskCreateMatches {
		if len(match) < 2 {
			continue
		}

		tag := text[match[0]:match[1]]
		subject := extractAttr(tag, "subject")
		if subject == nil || *subject == "" {
			continue
		}

		actions = append(actions, team.TaskCreateParsedAction{
			Type:        team.ParsedActionTypeTaskCreate,
			Subject:     *subject,
			Owner:       extractAttr(tag, "owner"),
			Description: extractAttr(tag, "description"),
		})
		consumedSpans = append(consumedSpans, xmlSpan{
			Start: match[0],
			End:   match[1],
		})
	}

	taskUpdateMatches := xmlFallbackTaskUpdateRe.FindAllStringIndex(text, -1)
	for _, match := range taskUpdateMatches {
		if len(match) < 2 {
			continue
		}

		tag := text[match[0]:match[1]]
		taskID := extractAttr(tag, "task_id")
		if taskID == nil || *taskID == "" {
			continue
		}

		actions = append(actions, team.TaskUpdateParsedAction{
			Type:   team.ParsedActionTypeTaskUpdate,
			TaskID: *taskID,
			Status: extractAttr(tag, "status"),
			Owner:  extractAttr(tag, "owner"),
		})
		consumedSpans = append(consumedSpans, xmlSpan{
			Start: match[0],
			End:   match[1],
		})
	}

	spawnAgentMatches := xmlFallbackSpawnAgentRe.FindAllStringIndex(text, -1)
	for _, match := range spawnAgentMatches {
		if len(match) < 2 {
			continue
		}

		tag := text[match[0]:match[1]]
		agentName := extractAttr(tag, "name")
		if agentName == nil || *agentName == "" {
			continue
		}

		actions = append(actions, team.SpawnAgentParsedAction{
			Type:      team.ParsedActionTypeSpawnAgent,
			AgentName: *agentName,
			AgentType: extractAttr(tag, "type"),
		})
		consumedSpans = append(consumedSpans, xmlSpan{
			Start: match[0],
			End:   match[1],
		})
	}

	idleMatches := xmlFallbackIdleRe.FindAllStringIndex(text, -1)
	for _, match := range idleMatches {
		if len(match) < 2 {
			continue
		}

		tag := text[match[0]:match[1]]
		reason := extractAttr(tag, "reason")
		summary := extractAttr(tag, "summary")
		if reason == nil || *reason == "" || summary == nil {
			continue
		}

		actions = append(actions, team.IdleNotificationParsedAction{
			Type:            team.ParsedActionTypeIdleNotification,
			Reason:          *reason,
			Summary:         *summary,
			CompletedTaskID: extractAttr(tag, "completed_task_id"),
		})
		consumedSpans = append(consumedSpans, xmlSpan{
			Start: match[0],
			End:   match[1],
		})
	}

	return parseXMLActionsResult{
		Actions:       actions,
		ConsumedSpans: consumedSpans,
	}
}

// CreateXmlFallbackAdapter creates an adapter for platforms that do not
// support tool use. Agents communicate structured actions via XML tags
// embedded in plain text.
func CreateXmlFallbackAdapter(options *CreateXmlFallbackAdapterOptions) TeamPlatformAdapter {
	hasMcpTools := (*bool)(nil)
	if options != nil {
		hasMcpTools = options.HasMcpTools
	}

	return &xmlFallbackPlatformAdapter{
		hasMcpTools: hasMcpTools,
	}
}

func (adapter *xmlFallbackPlatformAdapter) GetCapability() team.PlatformCapability {
	return team.PlatformCapability{
		SupportsToolUse:   false,
		SupportsStreaming: true,
	}
}

func (adapter *xmlFallbackPlatformAdapter) BuildPayload(params BuildPayloadParams) AgentPayload {
	sections := make([]string, 0, 2)

	rolePrompt := BuildRolePrompt(BuildRolePromptParams{
		Agent:               params.Agent,
		MailboxMessages:     params.MailboxMessages,
		Tasks:               params.Tasks,
		Teammates:           params.Teammates,
		AvailableAgentTypes: xmlFallbackMapAvailableAgentTypes(params.AvailableAgentTypes),
		RenamedAgents:       params.RenamedAgents,
	})
	sections = append(sections, rolePrompt)

	if adapter.hasMcpTools == nil || !*adapter.hasMcpTools {
		sections = append(sections, teamInstructions)
	}

	return AgentPayload{
		Message: strings.Join(sections, "\n\n"),
	}
}

func (adapter *xmlFallbackPlatformAdapter) ParseResponse(response AgentResponse) ([]team.ParsedAction, error) {
	result := parseXMLActions(response.Text)
	actions := append([]team.ParsedAction(nil), result.Actions...)

	remainingText := strings.TrimSpace(removeXMLSpans(response.Text, result.ConsumedSpans))
	if remainingText != "" {
		actions = append(actions, team.PlainResponseParsedAction{
			Type:    team.ParsedActionTypePlainResponse,
			Content: remainingText,
		})
	}

	return actions, nil
}

func xmlFallbackMapAvailableAgentTypes(
	availableAgentTypes []BuildPayloadAvailableAgentType,
) []BuildRolePromptAvailableAgentType {
	if len(availableAgentTypes) == 0 {
		return nil
	}

	mapped := make([]BuildRolePromptAvailableAgentType, 0, len(availableAgentTypes))
	for _, agentType := range availableAgentTypes {
		mapped = append(mapped, BuildRolePromptAvailableAgentType{
			Type: agentType.Type,
			Name: agentType.Name,
		})
	}

	return mapped
}

func xmlFallbackStringPtr(value string) *string {
	return &value
}
