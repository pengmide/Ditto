/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package aionrs

// aionrs JSON Stream Protocol types
// Reference: aionrs/docs/json-stream-protocol.md

// ============================================
// Agent -> Client Events (stdout)
// ============================================

type ToolCategory string

const (
	ToolCategoryInfo ToolCategory = "info"
	ToolCategoryEdit ToolCategory = "edit"
	ToolCategoryExec ToolCategory = "exec"
	ToolCategoryMCP  ToolCategory = "mcp"
)

type ToolInfo struct {
	Name        string         `json:"name"`
	Category    ToolCategory   `json:"category"`
	Args        map[string]any `json:"args"`
	Description string         `json:"description"`
}

type TokenUsage struct {
	InputTokens      int  `json:"input_tokens"`
	OutputTokens     int  `json:"output_tokens"`
	CacheReadTokens  *int `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens *int `json:"cache_write_tokens,omitempty"`
}

type AionrsCapabilities struct {
	ToolApproval bool `json:"tool_approval"`
	Thinking     bool `json:"thinking"`
	MCP          bool `json:"mcp"`
}

type ToolResultStatus string

const (
	ToolResultStatusSuccess ToolResultStatus = "success"
	ToolResultStatusError   ToolResultStatus = "error"
)

type ToolResultOutputType string

const (
	ToolResultOutputTypeText  ToolResultOutputType = "text"
	ToolResultOutputTypeDiff  ToolResultOutputType = "diff"
	ToolResultOutputTypeImage ToolResultOutputType = "image"
)

type AionrsErrorDetail struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

type AionrsEventType string

const (
	AionrsEventTypeReady         AionrsEventType = "ready"
	AionrsEventTypeStreamStart   AionrsEventType = "stream_start"
	AionrsEventTypeTextDelta     AionrsEventType = "text_delta"
	AionrsEventTypeThinking      AionrsEventType = "thinking"
	AionrsEventTypeToolRequest   AionrsEventType = "tool_request"
	AionrsEventTypeToolRunning   AionrsEventType = "tool_running"
	AionrsEventTypeToolResult    AionrsEventType = "tool_result"
	AionrsEventTypeToolCancelled AionrsEventType = "tool_cancelled"
	AionrsEventTypeStreamEnd     AionrsEventType = "stream_end"
	AionrsEventTypeError         AionrsEventType = "error"
	AionrsEventTypeInfo          AionrsEventType = "info"
)

// AionrsEvent mirrors the discriminated union declared in
// src/process/agent/aionrs/protocol.ts.
type AionrsEvent struct {
	Type         AionrsEventType      `json:"type"`
	Version      string               `json:"version,omitempty"`
	SessionID    *string              `json:"session_id,omitempty"`
	Capabilities *AionrsCapabilities  `json:"capabilities,omitempty"`
	MsgID        *string              `json:"msg_id,omitempty"`
	Text         string               `json:"text,omitempty"`
	CallID       string               `json:"call_id,omitempty"`
	Tool         *ToolInfo            `json:"tool,omitempty"`
	ToolName     string               `json:"tool_name,omitempty"`
	Status       ToolResultStatus     `json:"status,omitempty"`
	Output       string               `json:"output,omitempty"`
	OutputType   ToolResultOutputType `json:"output_type,omitempty"`
	Metadata     map[string]any       `json:"metadata,omitempty"`
	Reason       string               `json:"reason,omitempty"`
	Usage        *TokenUsage          `json:"usage,omitempty"`
	Error        *AionrsErrorDetail   `json:"error,omitempty"`
	Message      string               `json:"message,omitempty"`
}

// ============================================
// Client -> Agent Commands (stdin)
// ============================================

type ToolApprovalScope string

const (
	ToolApprovalScopeOnce   ToolApprovalScope = "once"
	ToolApprovalScopeAlways ToolApprovalScope = "always"
)

type AionrsMode string

const (
	AionrsModeDefault  AionrsMode = "default"
	AionrsModeAutoEdit AionrsMode = "auto_edit"
	AionrsModeYolo     AionrsMode = "yolo"
)

type AionrsCommandType string

const (
	AionrsCommandTypeMessage     AionrsCommandType = "message"
	AionrsCommandTypeStop        AionrsCommandType = "stop"
	AionrsCommandTypeToolApprove AionrsCommandType = "tool_approve"
	AionrsCommandTypeToolDeny    AionrsCommandType = "tool_deny"
	AionrsCommandTypeInitHistory AionrsCommandType = "init_history"
	AionrsCommandTypeSetMode     AionrsCommandType = "set_mode"
)

// AionrsCommand mirrors the discriminated union declared in
// src/process/agent/aionrs/protocol.ts.
type AionrsCommand struct {
	Type   AionrsCommandType `json:"type"`
	MsgID  string            `json:"msg_id,omitempty"`
	Input  string            `json:"input,omitempty"`
	Files  []string          `json:"files,omitempty"`
	CallID string            `json:"call_id,omitempty"`
	Scope  ToolApprovalScope `json:"scope,omitempty"`
	Reason string            `json:"reason,omitempty"`
	Text   string            `json:"text,omitempty"`
	Mode   AionrsMode        `json:"mode,omitempty"`
}
