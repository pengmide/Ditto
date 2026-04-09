/**
 * @license
 * Copyright 2025 Google LLC
 * SPDX-License-Identifier: Apache-2.0
 */

package cli

import "time"

// TODO(refactor-go): Replace the file-local placeholder types below with the
// direct Go mirrors of the corresponding @office-ai/aioncli-core exports once
// they are available in this repository.
type SerializableConfirmationDetails any
type ToolCallConfirmationDetails any
type ToolResultDisplay any

// Only defining the state enum needed by the UI
type StreamingState string

const (
	StreamingStateIdle                   StreamingState = "idle"
	StreamingStateResponding             StreamingState = "responding"
	StreamingStateWaitingForConfirmation StreamingState = "waiting_for_confirmation"
)

// Copied from server/src/core/turn.ts for CLI usage
type GeminiEventType string

const (
	GeminiEventTypeContent         GeminiEventType = "content"
	GeminiEventTypeToolCallRequest GeminiEventType = "tool_call_request"
)

type ToolCallStatus string

const (
	ToolCallStatusPending    ToolCallStatus = "Pending"
	ToolCallStatusCanceled   ToolCallStatus = "Canceled"
	ToolCallStatusConfirming ToolCallStatus = "Confirming"
	ToolCallStatusExecuting  ToolCallStatus = "Executing"
	ToolCallStatusSuccess    ToolCallStatus = "Success"
	ToolCallStatusError      ToolCallStatus = "Error"
)

type ToolCallEvent struct {
	Type                string              `json:"type"`
	Status              ToolCallStatus      `json:"status"`
	CallID              string              `json:"callId"`
	Name                string              `json:"name"`
	Args                map[string]struct{} `json:"args"`
	ResultDisplay       any                 `json:"resultDisplay,omitempty"`
	ConfirmationDetails any                 `json:"confirmationDetails,omitempty"`
}

type IndividualToolCallDisplay struct {
	CallID                 string         `json:"callId"`
	Name                   string         `json:"name"`
	Description            string         `json:"description"`
	ResultDisplay          any            `json:"resultDisplay,omitempty"`
	Status                 ToolCallStatus `json:"status"`
	ConfirmationDetails    any            `json:"confirmationDetails,omitempty"`
	RenderOutputAsMarkdown *bool          `json:"renderOutputAsMarkdown,omitempty"`
}

type CompressionProps struct {
	IsPending          bool   `json:"isPending"`
	OriginalTokenCount *int64 `json:"originalTokenCount,omitempty"`
	NewTokenCount      *int64 `json:"newTokenCount,omitempty"`
}

type HistoryItemBase struct {
	Text *string `json:"text,omitempty"`
}

type HistoryItemWithoutId struct {
	HistoryItemBase
	Type string `json:"type"`

	CLIVersion       *string                     `json:"cliVersion,omitempty"`
	OSVersion        *string                     `json:"osVersion,omitempty"`
	SandboxEnv       *string                     `json:"sandboxEnv,omitempty"`
	ModelVersion     *string                     `json:"modelVersion,omitempty"`
	SelectedAuthType *string                     `json:"selectedAuthType,omitempty"`
	GCPProject       *string                     `json:"gcpProject,omitempty"`
	Timestamp        *time.Time                  `json:"timestamp,omitempty"`
	Duration         *string                     `json:"duration,omitempty"`
	Tools            []IndividualToolCallDisplay `json:"tools,omitempty"`
	Compression      *CompressionProps           `json:"compression,omitempty"`
}

type HistoryItem struct {
	HistoryItemWithoutId
	ID int64 `json:"id"`
}

// Message types used by internal command feedback (subset of HistoryItem types)
type MessageType string

const (
	MessageTypeInfo        MessageType = "info"
	MessageTypeError       MessageType = "error"
	MessageTypeUser        MessageType = "user"
	MessageTypeAbout       MessageType = "about"
	MessageTypeHelp        MessageType = "help"
	MessageTypeStats       MessageType = "stats"
	MessageTypeModelStats  MessageType = "model_stats"
	MessageTypeToolStats   MessageType = "tool_stats"
	MessageTypeQuit        MessageType = "quit"
	MessageTypeGemini      MessageType = "gemini"
	MessageTypeCompression MessageType = "compression"
)

// Simplified message structure for internal feedback
type Message struct {
	Type MessageType `json:"type"`

	Content          *string           `json:"content,omitempty"`
	Timestamp        time.Time         `json:"timestamp"`
	CLIVersion       *string           `json:"cliVersion,omitempty"`
	OSVersion        *string           `json:"osVersion,omitempty"`
	SandboxEnv       *string           `json:"sandboxEnv,omitempty"`
	ModelVersion     *string           `json:"modelVersion,omitempty"`
	SelectedAuthType *string           `json:"selectedAuthType,omitempty"`
	GCPProject       *string           `json:"gcpProject,omitempty"`
	Duration         *string           `json:"duration,omitempty"`
	Compression      *CompressionProps `json:"compression,omitempty"`
}

type ConsoleMessageType string

const (
	ConsoleMessageTypeLog   ConsoleMessageType = "log"
	ConsoleMessageTypeWarn  ConsoleMessageType = "warn"
	ConsoleMessageTypeError ConsoleMessageType = "error"
	ConsoleMessageTypeDebug ConsoleMessageType = "debug"
	ConsoleMessageTypeInfo  ConsoleMessageType = "info"
)

type ConsoleMessageItem struct {
	Type    ConsoleMessageType `json:"type"`
	Content string             `json:"content"`
	Count   int                `json:"count"`
}

/**
 * Result type for a slash command that should immediately result in a prompt
 * being submitted to the Gemini model.
 */
type SubmitPromptResult struct {
	Type    string `json:"type"`
	Content string `json:"content"`
}

/**
 * Defines the result of the slash command processor for its consumer (useGeminiStream).
 */
type SlashCommandProcessorResult struct {
	Type     string         `json:"type"`
	ToolName *string        `json:"toolName,omitempty"`
	ToolArgs map[string]any `json:"toolArgs,omitempty"`
	Content  *string        `json:"content,omitempty"`
}
