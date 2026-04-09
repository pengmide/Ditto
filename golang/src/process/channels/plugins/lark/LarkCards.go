/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package lark

import (
	"fmt"
	"strings"
	"time"

	channels "ditto-golang/src/process/channels"
)

// ==================== Types ====================

// LarkCard represents a Lark interactive card structure.
type LarkCard struct {
	Config   *LarkCardConfig   `json:"config,omitempty"`
	Header   *LarkCardHeader   `json:"header,omitempty"`
	Elements []LarkCardElement `json:"elements"`
}

// LarkCardConfig represents card-level configuration.
type LarkCardConfig struct {
	WideScreenMode *bool `json:"wide_screen_mode,omitempty"`
	EnableForward  *bool `json:"enable_forward,omitempty"`
}

// LarkCardHeader represents the optional card header.
type LarkCardHeader struct {
	Title    LarkPlainText `json:"title"`
	Template *string       `json:"template,omitempty"`
}

// LarkCardElement represents any supported Lark card element.
type LarkCardElement = any

// LarkPlainText represents a plain text payload used by multiple card nodes.
type LarkPlainText struct {
	Tag     string `json:"tag"`
	Content string `json:"content"`
}

// LarkMarkdownElement represents a markdown block.
type LarkMarkdownElement struct {
	Tag     string `json:"tag"`
	Content string `json:"content"`
}

// LarkDividerElement represents a divider block.
type LarkDividerElement struct {
	Tag string `json:"tag"`
}

// LarkActionElement represents a row of buttons.
type LarkActionElement struct {
	Tag     string              `json:"tag"`
	Actions []LarkButtonElement `json:"actions"`
}

// LarkButtonElement represents a card button.
type LarkButtonElement struct {
	Tag   string            `json:"tag"`
	Text  LarkPlainText     `json:"text"`
	Type  *string           `json:"type,omitempty"`
	Value map[string]string `json:"value"`
}

// LarkNoteElement represents a note block.
type LarkNoteElement struct {
	Tag      string          `json:"tag"`
	Elements []LarkPlainText `json:"elements"`
}

// AgentDisplayInfo represents agent info for card display.
type AgentDisplayInfo struct {
	Type  channels.ChannelAgentType `json:"type"`
	Emoji string                    `json:"emoji"`
	Name  string                    `json:"name"`
}

// SessionInfo represents session information shown in the status card.
type SessionInfo struct {
	ID           string                    `json:"id"`
	AgentType    channels.ChannelAgentType `json:"agentType"`
	CreatedAt    int64                     `json:"createdAt"`
	LastActivity int64                     `json:"lastActivity"`
}

// ToolOption represents an option for the tool confirmation card.
type ToolOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// ParsedCardButtonValue represents action info extracted from a button value.
type ParsedCardButtonValue struct {
	Action string            `json:"action"`
	Params map[string]string `json:"params"`
}

// ==================== Card Builders ====================

// CreateMainMenuCard creates the main menu card.
func CreateMainMenuCard() LarkCard {
	return LarkCard{
		Config: wideScreenCardConfig(),
		Header: larkCardHeader("AionUi Assistant", "blue"),
		Elements: []LarkCardElement{
			larkMarkdown("Welcome! Choose an action below:"),
			larkAction(
				larkButton("🆕 New Chat", "primary", map[string]string{"action": "session.new"}),
				larkButton("🔄 Agent", "default", map[string]string{"action": "agent.show"}),
			),
			larkAction(
				larkButton("📊 Status", "default", map[string]string{"action": "session.status"}),
				larkButton("❓ Help", "default", map[string]string{"action": "help.show"}),
			),
		},
	}
}

// CreatePairingCard creates the pairing card shown during pairing.
func CreatePairingCard(pairingCode string) LarkCard {
	return LarkCard{
		Config: wideScreenCardConfig(),
		Header: larkCardHeader("🔗 Pairing Required", "yellow"),
		Elements: []LarkCardElement{
			larkMarkdown(strings.Join([]string{
				"Please pair your account with AionUi:",
				"",
				fmt.Sprintf("**Pairing Code:** `%s`", pairingCode),
				"",
				"1. Open AionUi settings",
				"2. Go to Channels → Lark",
				"3. Enter this pairing code",
				"",
				"Code expires in 10 minutes.",
			}, "\n")),
			larkAction(
				larkButton("🔄 Refresh Code", "primary", map[string]string{"action": "pairing.refresh"}),
				larkButton("❓ Help", "default", map[string]string{"action": "pairing.help"}),
			),
		},
	}
}

// CreatePairingStatusCard creates the pairing status card.
func CreatePairingStatusCard(pairingCode string) LarkCard {
	return LarkCard{
		Config: wideScreenCardConfig(),
		Header: larkCardHeader("⏳ Waiting for Approval", "orange"),
		Elements: []LarkCardElement{
			larkMarkdown(strings.Join([]string{
				"Your pairing request is pending approval.",
				"",
				fmt.Sprintf("**Pairing Code:** `%s`", pairingCode),
				"",
				"Please approve in AionUi settings:",
				"1. Open AionUi app",
				"2. Go to WebUI → Channels",
				"3. Click \"Approve\" for this code",
			}, "\n")),
			larkAction(
				larkButton("🔄 Check Status", "primary", map[string]string{"action": "pairing.check"}),
				larkButton("🔁 New Code", "default", map[string]string{"action": "pairing.refresh"}),
			),
		},
	}
}

// CreatePairingHelpCard creates the pairing help card.
func CreatePairingHelpCard() LarkCard {
	return LarkCard{
		Config: wideScreenCardConfig(),
		Header: larkCardHeader("❓ Pairing Help", "turquoise"),
		Elements: []LarkCardElement{
			larkMarkdown(strings.Join([]string{
				"**What is pairing?**",
				"Pairing links your Lark/Feishu account with the local AionUi application.",
				"You need to pair before using the AI assistant.",
				"",
				"**How to pair:**",
				"1. Send any message to this bot",
				"2. You will receive a pairing code",
				"3. Open AionUi desktop app",
				"4. Go to WebUI → Channels → Lark",
				"5. Click \"Approve\" for your code",
				"",
				"**FAQ:**",
				"• Pairing code valid for 10 minutes",
				"• AionUi app must be running",
				"• One account can only pair once",
			}, "\n")),
			larkAction(
				larkButton("🔗 Get Pairing Code", "primary", map[string]string{"action": "pairing.show"}),
			),
		},
	}
}

// CreateAgentSelectionCard creates the agent selection card.
func CreateAgentSelectionCard(
	availableAgents []AgentDisplayInfo,
	currentAgent channels.ChannelAgentType,
) LarkCard {
	agentButtons := make([]LarkButtonElement, 0, len(availableAgents))
	for _, agent := range availableAgents {
		label := fmt.Sprintf("%s %s", agent.Emoji, agent.Name)
		buttonType := "default"
		if currentAgent == agent.Type {
			label = "✓ " + label
			buttonType = "primary"
		}

		agentButtons = append(agentButtons, larkButton(label, buttonType, map[string]string{
			"action":    "agent.select",
			"agentType": string(agent.Type),
		}))
	}

	currentAgentName := "None"
	for _, agent := range availableAgents {
		if agent.Type == currentAgent {
			currentAgentName = fmt.Sprintf("%s %s", agent.Emoji, agent.Name)
			break
		}
	}

	elements := []LarkCardElement{
		larkMarkdown(fmt.Sprintf(
			"Select an AI agent for your conversations:\n\nCurrent: **%s**",
			currentAgentName,
		)),
	}
	elements = append(elements, splitLarkButtonRows(agentButtons, 2)...)

	return LarkCard{
		Config:   wideScreenCardConfig(),
		Header:   larkCardHeader("🔄 Switch Agent", "indigo"),
		Elements: elements,
	}
}

// CreateSessionStatusCard creates the session status card.
func CreateSessionStatusCard(session *SessionInfo) LarkCard {
	if session == nil {
		return LarkCard{
			Config: wideScreenCardConfig(),
			Header: larkCardHeader("📊 Session Status", "grey"),
			Elements: []LarkCardElement{
				larkMarkdown("No active session.\n\nSend a message to start a new conversation, or tap the \"New Chat\" button."),
				larkAction(
					larkButton("🆕 New Session", "primary", map[string]string{"action": "session.new"}),
				),
			},
		}
	}

	duration := int64((time.Now().UnixMilli() - session.CreatedAt) / 1000 / 60)
	lastActivity := int64((time.Now().UnixMilli() - session.LastActivity) / 1000)

	return LarkCard{
		Config: wideScreenCardConfig(),
		Header: larkCardHeader("📊 Session Status", "green"),
		Elements: []LarkCardElement{
			larkMarkdown(strings.Join([]string{
				fmt.Sprintf("🤖 **Agent:** %s", session.AgentType),
				fmt.Sprintf("⏱ **Duration:** %d min", duration),
				fmt.Sprintf("📝 **Last activity:** %d sec ago", lastActivity),
				fmt.Sprintf("🔖 **Session ID:** `%s`", lastLarkChars(session.ID, 8)),
			}, "\n")),
			larkAction(
				larkButton("🆕 New Session", "default", map[string]string{"action": "session.new"}),
				larkButton("📊 Refresh", "default", map[string]string{"action": "session.status"}),
			),
		},
	}
}

// CreateHelpCard creates the help menu card.
func CreateHelpCard() LarkCard {
	return LarkCard{
		Config: wideScreenCardConfig(),
		Header: larkCardHeader("❓ AionUi Assistant Help", "turquoise"),
		Elements: []LarkCardElement{
			larkMarkdown(strings.Join([]string{
				"A remote assistant to interact with AionUi via Lark.",
				"",
				"**Common Actions:**",
				"• 🆕 New Chat - Start a new session",
				"• 🔄 Agent - Switch AI agent",
				"• 📊 Status - View current session status",
				"• ❓ Help - Show this help message",
				"",
				"Send a message to chat with the AI assistant.",
			}, "\n")),
			larkAction(
				larkButton("🤖 Features", "default", map[string]string{"action": "help.features"}),
				larkButton("🔗 Pairing Guide", "default", map[string]string{"action": "help.pairing"}),
			),
			larkAction(
				larkButton("💬 Tips", "default", map[string]string{"action": "help.tips"}),
			),
		},
	}
}

// CreateFeaturesCard creates the features card.
func CreateFeaturesCard() LarkCard {
	return LarkCard{
		Config: wideScreenCardConfig(),
		Header: larkCardHeader("🤖 Features", "blue"),
		Elements: []LarkCardElement{
			larkMarkdown(strings.Join([]string{
				"**AI Chat**",
				"• Natural language conversation",
				"• Streaming output, real-time display",
				"• Context memory support",
				"",
				"**Session Management**",
				"• Single session mode",
				"• Clear context anytime",
				"• View session status",
				"",
				"**Message Actions**",
				"• Copy reply content",
				"• Regenerate reply",
				"• Continue conversation",
			}, "\n")),
			larkAction(
				larkButton("← Back to Help", "default", map[string]string{"action": "help.show"}),
			),
		},
	}
}

// CreatePairingGuideCard creates the pairing guide card.
func CreatePairingGuideCard() LarkCard {
	return LarkCard{
		Config: wideScreenCardConfig(),
		Header: larkCardHeader("🔗 Pairing Guide", "orange"),
		Elements: []LarkCardElement{
			larkMarkdown(strings.Join([]string{
				"**First-time Setup:**",
				"1. Send any message to the bot",
				"2. Bot displays pairing code",
				"3. Approve pairing in AionUi settings",
				"4. Ready to use after pairing",
				"",
				"**Notes:**",
				"• Pairing code valid for 10 minutes",
				"• AionUi app must be running",
				"• One Lark account can only pair once",
			}, "\n")),
			larkAction(
				larkButton("← Back to Help", "default", map[string]string{"action": "help.show"}),
			),
		},
	}
}

// CreateTipsCard creates the tips card.
func CreateTipsCard() LarkCard {
	return LarkCard{
		Config: wideScreenCardConfig(),
		Header: larkCardHeader("💬 Tips", "purple"),
		Elements: []LarkCardElement{
			larkMarkdown(strings.Join([]string{
				"**Effective Conversations:**",
				"• Be clear and specific",
				"• Feel free to ask follow-ups",
				"• Regenerate if not satisfied",
				"",
				"**Quick Actions:**",
				"• Use card buttons for quick access",
				"• Tap message buttons for actions",
				"• New chat clears history context",
			}, "\n")),
			larkAction(
				larkButton("← Back to Help", "default", map[string]string{"action": "help.show"}),
			),
		},
	}
}

// CreateResponseActionsCard creates response actions card.
func CreateResponseActionsCard(text string) LarkCard {
	return LarkCard{
		Config: wideScreenCardConfig(),
		Elements: []LarkCardElement{
			larkMarkdown(text),
			larkDivider(),
			larkAction(
				larkButton("📋 Copy", "default", map[string]string{"action": "chat.copy"}),
				larkButton("🔄 Regenerate", "default", map[string]string{"action": "chat.regenerate"}),
				larkButton("💬 Continue", "default", map[string]string{"action": "chat.continue"}),
			),
		},
	}
}

// CreateErrorRecoveryCard creates the error recovery card.
func CreateErrorRecoveryCard(errorMessage *string) LarkCard {
	message := "An error occurred. Please try again."
	if errorMessage != nil {
		message = *errorMessage
	}

	return LarkCard{
		Config: wideScreenCardConfig(),
		Header: larkCardHeader("⚠️ Error", "red"),
		Elements: []LarkCardElement{
			larkMarkdown(message),
			larkAction(
				larkButton("🔄 Retry", "primary", map[string]string{"action": "error.retry"}),
				larkButton("🆕 New Session", "default", map[string]string{"action": "session.new"}),
			),
		},
	}
}

// CreateToolConfirmationCard creates the tool confirmation card.
func CreateToolConfirmationCard(
	callID string,
	title string,
	description string,
	options []ToolOption,
) LarkCard {
	buttons := make([]LarkButtonElement, 0, len(options))
	for _, option := range options {
		buttons = append(buttons, larkButton(option.Label, "default", map[string]string{
			"action": "system.confirm",
			"callId": callID,
			"value":  option.Value,
		}))
	}

	elements := []LarkCardElement{
		larkMarkdown(description),
	}
	elements = append(elements, splitLarkButtonRows(buttons, 2)...)

	return LarkCard{
		Config:   wideScreenCardConfig(),
		Header:   larkCardHeader(title, "yellow"),
		Elements: elements,
	}
}

// CreateConfirmationCard creates a generic confirmation card.
func CreateConfirmationCard(message string, confirmAction string, cancelAction string) LarkCard {
	return LarkCard{
		Config: wideScreenCardConfig(),
		Elements: []LarkCardElement{
			larkMarkdown(message),
			larkAction(
				larkButton("✅ Confirm", "primary", map[string]string{"action": confirmAction}),
				larkButton("❌ Cancel", "danger", map[string]string{"action": cancelAction}),
			),
		},
	}
}

// CreateSettingsCard creates the settings card.
func CreateSettingsCard() LarkCard {
	return LarkCard{
		Config: wideScreenCardConfig(),
		Header: larkCardHeader("⚙️ Settings", "grey"),
		Elements: []LarkCardElement{
			larkMarkdown(strings.Join([]string{
				"Channel settings need to be configured in the AionUi app.",
				"",
				"Open AionUi → WebUI → Channels",
			}, "\n")),
			larkAction(
				larkButton("← Back", "default", map[string]string{"action": "help.show"}),
			),
		},
	}
}

// ==================== Utilities ====================

// CreateTextCard creates a simple text card without buttons.
func CreateTextCard(text string, title *string, template *string) LarkCard {
	card := LarkCard{
		Config: wideScreenCardConfig(),
		Elements: []LarkCardElement{
			larkMarkdown(text),
		},
	}

	if title != nil && *title != "" {
		templateValue := "blue"
		if template != nil && *template != "" {
			templateValue = *template
		}

		card.Header = larkCardHeader(*title, templateValue)
	}

	return card
}

// ParseCardButtonValue extracts action info from card button value.
func ParseCardButtonValue(value map[string]string) *ParsedCardButtonValue {
	if value == nil {
		return nil
	}

	action := value["action"]
	if action == "" {
		return nil
	}

	params := make(map[string]string)
	for key, item := range value {
		if key == "action" {
			continue
		}

		params[key] = item
	}

	return &ParsedCardButtonValue{
		Action: action,
		Params: params,
	}
}

func wideScreenCardConfig() *LarkCardConfig {
	return &LarkCardConfig{
		WideScreenMode: larkCardsBoolPtr(true),
	}
}

func larkCardHeader(title string, template string) *LarkCardHeader {
	return &LarkCardHeader{
		Title: LarkPlainText{
			Tag:     "plain_text",
			Content: title,
		},
		Template: larkCardsStringPtr(template),
	}
}

func larkMarkdown(content string) LarkMarkdownElement {
	return LarkMarkdownElement{
		Tag:     "markdown",
		Content: content,
	}
}

func larkDivider() LarkDividerElement {
	return LarkDividerElement{
		Tag: "hr",
	}
}

func larkAction(buttons ...LarkButtonElement) LarkActionElement {
	return LarkActionElement{
		Tag:     "action",
		Actions: buttons,
	}
}

func larkButton(label string, buttonType string, value map[string]string) LarkButtonElement {
	button := LarkButtonElement{
		Tag: "button",
		Text: LarkPlainText{
			Tag:     "plain_text",
			Content: label,
		},
		Value: value,
	}

	if buttonType != "" {
		button.Type = larkCardsStringPtr(buttonType)
	}

	return button
}

func splitLarkButtonRows(buttons []LarkButtonElement, rowSize int) []LarkCardElement {
	if rowSize <= 0 {
		rowSize = 2
	}

	rows := make([]LarkCardElement, 0, (len(buttons)+rowSize-1)/rowSize)
	for index := 0; index < len(buttons); index += rowSize {
		end := index + rowSize
		if end > len(buttons) {
			end = len(buttons)
		}

		rows = append(rows, larkAction(buttons[index:end]...))
	}

	return rows
}

func lastLarkChars(value string, count int) string {
	if count <= 0 || len(value) <= count {
		return value
	}

	return value[len(value)-count:]
}

func larkCardsBoolPtr(value bool) *bool {
	result := value
	return &result
}

func larkCardsStringPtr(value string) *string {
	result := value
	return &result
}
