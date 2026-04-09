/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package dingtalk

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// ==================== Types ====================

// DingTalkButton represents a DingTalk card button
type DingTalkButton struct {
	Title     string `json:"title"`
	ActionURL string `json:"actionURL"`
}

// DingTalkCard represents DingTalk ActionCard structure
type DingTalkCard struct {
	Title          string            `json:"title"`
	Text           string            `json:"text"`
	BtnOrientation *string           `json:"btnOrientation,omitempty"`
	Btns           *[]DingTalkButton `json:"btns,omitempty"`
	SingleTitle    *string           `json:"singleTitle,omitempty"`
	SingleURL      *string           `json:"singleURL,omitempty"`
}

// AgentDisplayInfo represents agent info for card display
type AgentDisplayInfo struct {
	Type  string `json:"type"` // TODO: 原为 ChannelAgentType，需确认类型定义
	Emoji string `json:"emoji"`
	Name  string `json:"name"`
}

// SessionInfo represents session information for status card
type SessionInfo struct {
	Id           string `json:"id"`
	AgentType    string `json:"agentType"` // TODO: 原为 ChannelAgentType
	CreatedAt    int64  `json:"createdAt"`
	LastActivity int64  `json:"lastActivity"`
}

// ToolOption represents an option for tool confirmation card
type ToolOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// ==================== Helpers ====================

// actionUrl builds a callback action URL for DingTalk card buttons
// Uses a custom protocol that the plugin will intercept
func actionUrl(action string, params *map[string]string) string {
	allParams := map[string]string{
		"action": action,
	}
	if params != nil {
		for k, v := range *params {
			allParams[k] = v
		}
	}
	paramsJSON, _ := json.Marshal(allParams)
	return fmt.Sprintf("dtmd://dingtalkclient/sendMessage?content=%s", url.QueryEscape(string(paramsJSON)))
}

// btn builds button from action info
func btn(label string, action string, params *map[string]string) DingTalkButton {
	return DingTalkButton{
		Title:     label,
		ActionURL: actionUrl(action, params),
	}
}

// ==================== Card Builders ====================

// CreateMainMenuCard creates main menu card
func CreateMainMenuCard() DingTalkCard {
	horiz := "1"
	return DingTalkCard{
		Title:          "AionUi Assistant",
		Text:           "### AionUi Assistant\n\nWelcome! Choose an action below:",
		BtnOrientation: &horiz,
		Btns: &[]DingTalkButton{
			btn("New Chat", "session.new", nil),
			btn("Agent", "agent.show", nil),
			btn("Status", "session.status", nil),
			btn("Help", "help.show", nil),
		},
	}
}

// CreatePairingCard creates pairing card
func CreatePairingCard(pairingCode string) DingTalkCard {
	horiz := "1"
	text := strings.Join([]string{
		"### Pairing Required",
		"",
		"Please pair your account with AionUi:",
		"",
		fmt.Sprintf("**Pairing Code:** `%s`", pairingCode),
		"",
		"1. Open AionUi settings",
		"2. Go to Channels > DingTalk",
		"3. Enter this pairing code",
		"",
		"Code expires in 10 minutes.",
	}, "\n")
	return DingTalkCard{
		Title:          "Pairing Required",
		Text:           text,
		BtnOrientation: &horiz,
		Btns: &[]DingTalkButton{
			btn("Refresh Code", "pairing.refresh", nil),
			btn("Help", "pairing.help", nil),
		},
	}
}

// CreatePairingStatusCard creates pairing status card
func CreatePairingStatusCard(pairingCode string) DingTalkCard {
	horiz := "1"
	text := strings.Join([]string{
		"### Waiting for Approval",
		"",
		"Your pairing request is pending approval.",
		"",
		fmt.Sprintf("**Pairing Code:** `%s`", pairingCode),
		"",
		"Please approve in AionUi settings:",
		"1. Open AionUi app",
		"2. Go to WebUI > Channels",
		"3. Click \"Approve\" for this code",
	}, "\n")
	return DingTalkCard{
		Title:          "Waiting for Approval",
		Text:           text,
		BtnOrientation: &horiz,
		Btns: &[]DingTalkButton{
			btn("Check Status", "pairing.check", nil),
			btn("New Code", "pairing.refresh", nil),
		},
	}
}

// CreatePairingHelpCard creates pairing help card
func CreatePairingHelpCard() DingTalkCard {
	text := strings.Join([]string{
		"### Pairing Help",
		"",
		"**What is pairing?**",
		"Pairing links your DingTalk account with the local AionUi application.",
		"You need to pair before using the AI assistant.",
		"",
		"**How to pair:**",
		"1. Send any message to this bot",
		"2. You will receive a pairing code",
		"3. Open AionUi desktop app",
		"4. Go to WebUI > Channels > DingTalk",
		"5. Click \"Approve\" for your code",
		"",
		"**FAQ:**",
		"- Pairing code valid for 10 minutes",
		"- AionUi app must be running",
		"- One account can only pair once",
	}, "\n")
	return DingTalkCard{
		Title: "Pairing Help",
		Text:  text,
		Btns: &[]DingTalkButton{
			btn("Get Pairing Code", "pairing.show", nil),
		},
	}
}

// CreateAgentSelectionCard creates agent selection card
func CreateAgentSelectionCard(availableAgents []AgentDisplayInfo, currentAgent *string) DingTalkCard {
	currentAgentName := "None"
	for _, agent := range availableAgents {
		if currentAgent != nil && agent.Type == *currentAgent {
			currentAgentName = fmt.Sprintf("%s %s", agent.Emoji, agent.Name)
			break
		}
	}

	agentButtons := make([]DingTalkButton, len(availableAgents))
	for i, agent := range availableAgents {
		var label string
		if currentAgent != nil && *currentAgent == agent.Type {
			label = fmt.Sprintf("[Current] %s %s", agent.Emoji, agent.Name)
		} else {
			label = fmt.Sprintf("%s %s", agent.Emoji, agent.Name)
		}
		params := map[string]string{"agentType": agent.Type}
		agentButtons[i] = btn(label, "agent.select", &params)
	}

	horiz := "0"
	text := strings.Join([]string{
		"### Switch Agent",
		"",
		"Select an AI agent for your conversations:",
		"",
		fmt.Sprintf("Current: **%s**", currentAgentName),
	}, "\n")

	return DingTalkCard{
		Title:          "Switch Agent",
		Text:           text,
		BtnOrientation: &horiz,
		Btns:           &agentButtons,
	}
}

// CreateSessionStatusCard creates session status card
func CreateSessionStatusCard(session *SessionInfo) DingTalkCard {
	if session == nil {
		text := strings.Join([]string{
			"### Session Status",
			"",
			"No active session.",
			"",
			"Send a message to start a new conversation, or tap the \"New Chat\" button.",
		}, "\n")
		return DingTalkCard{
			Title: "Session Status",
			Text:  text,
			Btns: &[]DingTalkButton{
				btn("New Session", "session.new", nil),
			},
		}
	}

	now := time.Now().UnixMilli()
	duration := int((now - session.CreatedAt) / 1000 / 60)
	lastActivity := int((now - session.LastActivity) / 1000)

	sessionIdSuffix := session.Id
	if len(session.Id) > 8 {
		sessionIdSuffix = session.Id[len(session.Id)-8:]
	}

	horiz := "1"
	text := strings.Join([]string{
		"### Session Status",
		"",
		fmt.Sprintf("- **Agent:** %s", session.AgentType),
		fmt.Sprintf("- **Duration:** %d min", duration),
		fmt.Sprintf("- **Last activity:** %d sec ago", lastActivity),
		fmt.Sprintf("- **Session ID:** `%s`", sessionIdSuffix),
	}, "\n")

	return DingTalkCard{
		Title:          "Session Status",
		Text:           text,
		BtnOrientation: &horiz,
		Btns: &[]DingTalkButton{
			btn("New Session", "session.new", nil),
			btn("Refresh", "session.status", nil),
		},
	}
}

// CreateHelpCard creates help card
func CreateHelpCard() DingTalkCard {
	horiz := "0"
	text := strings.Join([]string{
		"### AionUi Assistant Help",
		"",
		"A remote assistant to interact with AionUi via DingTalk.",
		"",
		"**Common Actions:**",
		"- New Chat - Start a new session",
		"- Agent - Switch AI agent",
		"- Status - View current session status",
		"- Help - Show this help message",
		"",
		"Send a message to chat with the AI assistant.",
	}, "\n")
	return DingTalkCard{
		Title:          "AionUi Assistant Help",
		Text:           text,
		BtnOrientation: &horiz,
		Btns: &[]DingTalkButton{
			btn("Features", "help.features", nil),
			btn("Pairing Guide", "help.pairing", nil),
			btn("Tips", "help.tips", nil),
		},
	}
}

// CreateFeaturesCard creates features card
func CreateFeaturesCard() DingTalkCard {
	text := strings.Join([]string{
		"### Features",
		"",
		"**AI Chat**",
		"- Natural language conversation",
		"- Streaming output, real-time display",
		"- Context memory support",
		"",
		"**Session Management**",
		"- Single session mode",
		"- Clear context anytime",
		"- View session status",
		"",
		"**Message Actions**",
		"- Copy reply content",
		"- Regenerate reply",
		"- Continue conversation",
	}, "\n")
	return DingTalkCard{
		Title: "Features",
		Text:  text,
		Btns: &[]DingTalkButton{
			btn("Back to Help", "help.show", nil),
		},
	}
}

// CreatePairingGuideCard creates pairing guide card
func CreatePairingGuideCard() DingTalkCard {
	text := strings.Join([]string{
		"### Pairing Guide",
		"",
		"**First-time Setup:**",
		"1. Send any message to the bot",
		"2. Bot displays pairing code",
		"3. Approve pairing in AionUi settings",
		"4. Ready to use after pairing",
		"",
		"**Notes:**",
		"- Pairing code valid for 10 minutes",
		"- AionUi app must be running",
		"- One DingTalk account can only pair once",
	}, "\n")
	return DingTalkCard{
		Title: "Pairing Guide",
		Text:  text,
		Btns: &[]DingTalkButton{
			btn("Back to Help", "help.show", nil),
		},
	}
}

// CreateTipsCard creates tips card
func CreateTipsCard() DingTalkCard {
	text := strings.Join([]string{
		"### Tips",
		"",
		"**Effective Conversations:**",
		"- Be clear and specific",
		"- Feel free to ask follow-ups",
		"- Regenerate if not satisfied",
		"",
		"**Quick Actions:**",
		"- Use card buttons for quick access",
		"- Tap message buttons for actions",
		"- New chat clears history context",
	}, "\n")
	return DingTalkCard{
		Title: "Tips",
		Text:  text,
		Btns: &[]DingTalkButton{
			btn("Back to Help", "help.show", nil),
		},
	}
}

// CreateResponseActionsCard creates response actions card
// Buttons attached to AI response messages
func CreateResponseActionsCard(text string) DingTalkCard {
	horiz := "1"
	fullText := text + "\n\n---"
	return DingTalkCard{
		Title:          "Response",
		Text:           fullText,
		BtnOrientation: &horiz,
		Btns: &[]DingTalkButton{
			btn("Copy", "chat.copy", nil),
			btn("Regenerate", "chat.regenerate", nil),
			btn("Continue", "chat.continue", nil),
		},
	}
}

// CreateErrorRecoveryCard creates error recovery card
func CreateErrorRecoveryCard(errorMessage *string) DingTalkCard {
	horiz := "1"
	msg := "An error occurred. Please try again."
	if errorMessage != nil {
		msg = *errorMessage
	}
	text := strings.Join([]string{
		"### Error",
		"",
		msg,
	}, "\n")
	return DingTalkCard{
		Title:          "Error",
		Text:           text,
		BtnOrientation: &horiz,
		Btns: &[]DingTalkButton{
			btn("Retry", "error.retry", nil),
			btn("New Session", "session.new", nil),
		},
	}
}

// CreateToolConfirmationCard creates tool confirmation card
func CreateToolConfirmationCard(callId string, title string, description string, options []ToolOption) DingTalkCard {
	buttons := make([]DingTalkButton, len(options))
	for i, opt := range options {
		params := map[string]string{
			"callId": callId,
			"value":  opt.Value,
		}
		buttons[i] = btn(opt.Label, "system.confirm", &params)
	}

	horiz := "0"
	return DingTalkCard{
		Title:          title,
		Text:           description,
		BtnOrientation: &horiz,
		Btns:           &buttons,
	}
}

// CreateSettingsCard creates settings card
func CreateSettingsCard() DingTalkCard {
	text := strings.Join([]string{
		"### Settings",
		"",
		"Channel settings need to be configured in the AionUi app.",
		"",
		"Open AionUi > WebUI > Channels",
	}, "\n")
	return DingTalkCard{
		Title: "Settings",
		Text:  text,
		Btns: &[]DingTalkButton{
			btn("Back", "help.show", nil),
		},
	}
}

// ==================== Utilities ====================

// CreateTextCard creates a simple text card without buttons
func CreateTextCard(text string, title *string) DingTalkCard {
	cardTitle := "Message"
	if title != nil {
		cardTitle = *title
	}
	return DingTalkCard{
		Title: cardTitle,
		Text:  text,
	}
}
