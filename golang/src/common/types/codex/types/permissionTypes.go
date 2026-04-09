/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package types

type PermissionType string

const (
	PermissionTypeCommandExecution PermissionType = "command_execution"
	PermissionTypeFileWrite        PermissionType = "file_write"
	PermissionTypeFileRead         PermissionType = "file_read"
)

type PermissionSeverity string

const (
	PermissionSeverityLow      PermissionSeverity = "low"
	PermissionSeverityMedium   PermissionSeverity = "medium"
	PermissionSeverityHigh     PermissionSeverity = "high"
	PermissionSeverityCritical PermissionSeverity = "critical"
)

type CodexPermissionOptionKind string

const (
	CodexPermissionOptionKindAllowOnce    CodexPermissionOptionKind = "allow_once"
	CodexPermissionOptionKindAllowAlways  CodexPermissionOptionKind = "allow_always"
	CodexPermissionOptionKindRejectOnce   CodexPermissionOptionKind = "reject_once"
	CodexPermissionOptionKindRejectAlways CodexPermissionOptionKind = "reject_always"
)

type CodexPermissionDecision string

const (
	CodexPermissionDecisionApproved           CodexPermissionDecision = "approved"
	CodexPermissionDecisionApprovedForSession CodexPermissionDecision = "approved_for_session"
	CodexPermissionDecisionDenied             CodexPermissionDecision = "denied"
	CodexPermissionDecisionAbort              CodexPermissionDecision = "abort"
)

var PermissionDecisionMap = map[CodexPermissionOptionKind]CodexPermissionDecision{
	CodexPermissionOptionKindAllowOnce:    CodexPermissionDecisionApproved,
	CodexPermissionOptionKindAllowAlways:  CodexPermissionDecisionApprovedForSession,
	CodexPermissionOptionKindRejectOnce:   CodexPermissionDecisionDenied,
	CodexPermissionOptionKindRejectAlways: CodexPermissionDecisionAbort,
}

type CodexPermissionOption struct {
	OptionID    string                    `json:"optionId"`
	Name        string                    `json:"name"`
	Kind        CodexPermissionOptionKind `json:"kind"`
	Description *string                   `json:"description,omitempty"`
	Severity    *PermissionSeverity       `json:"severity,omitempty"`
}

type CodexToolCallRawInput struct {
	Command     *StringOrStringSlice `json:"command,omitempty"`
	Cwd         *string              `json:"cwd,omitempty"`
	Description *string              `json:"description,omitempty"`
}

type CodexToolCallKind string

const (
	CodexToolCallKindEdit    CodexToolCallKind = "edit"
	CodexToolCallKindRead    CodexToolCallKind = "read"
	CodexToolCallKindFetch   CodexToolCallKind = "fetch"
	CodexToolCallKindExecute CodexToolCallKind = "execute"
)

type CodexToolCall struct {
	Title      *string                `json:"title,omitempty"`
	ToolCallID string                 `json:"toolCallId"`
	Kind       *CodexToolCallKind     `json:"kind,omitempty"`
	RawInput   *CodexToolCallRawInput `json:"rawInput,omitempty"`
}

type CodexPermissionRequestAgentType string

const (
	CodexPermissionRequestAgentTypeCodex CodexPermissionRequestAgentType = "codex"
)

type BaseCodexPermissionRequest struct {
	Title       *string                          `json:"title,omitempty"`
	Description *string                          `json:"description,omitempty"`
	AgentType   *CodexPermissionRequestAgentType `json:"agentType,omitempty"`
	SessionID   *string                          `json:"sessionId,omitempty"`
	RequestID   *string                          `json:"requestId,omitempty"`
	Options     []CodexPermissionOption          `json:"options"`
}

type CodexPermissionRequestSubtype string

const (
	CodexPermissionRequestSubtypeExecApprovalRequest       CodexPermissionRequestSubtype = "exec_approval_request"
	CodexPermissionRequestSubtypeApplyPatchApprovalRequest CodexPermissionRequestSubtype = "apply_patch_approval_request"
)

// CodexPermissionRequest mirrors the TS union type. Runtime subtype decoding is
// intentionally left to the transport or consuming layer.
type CodexPermissionRequest interface {
	isCodexPermissionRequest()
}

type ExecApprovalCodexPermissionRequest struct {
	BaseCodexPermissionRequest
	Subtype CodexPermissionRequestSubtype `json:"subtype"`
	Data    ExecApprovalRequestData       `json:"data"`
}

func (ExecApprovalCodexPermissionRequest) isCodexPermissionRequest() {}

type ApplyPatchApprovalCodexPermissionRequest struct {
	BaseCodexPermissionRequest
	Subtype CodexPermissionRequestSubtype `json:"subtype"`
	Data    ApplyPatchApprovalRequestData `json:"data"`
}

func (ApplyPatchApprovalCodexPermissionRequest) isCodexPermissionRequest() {}
