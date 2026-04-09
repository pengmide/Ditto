/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package types

import (
	"encoding/json"
	"fmt"
)

type SessionReasoningEffort string

const (
	SessionReasoningEffortMinimal SessionReasoningEffort = "minimal"
	SessionReasoningEffortLow     SessionReasoningEffort = "low"
	SessionReasoningEffortMedium  SessionReasoningEffort = "medium"
	SessionReasoningEffortHigh    SessionReasoningEffort = "high"
)

type InputMessageKind string

const (
	InputMessageKindPlain              InputMessageKind = "plain"
	InputMessageKindUserInstructions   InputMessageKind = "user_instructions"
	InputMessageKindEnvironmentContext InputMessageKind = "environment_context"
)

type ExecOutputStream string

const (
	ExecOutputStreamStdout ExecOutputStream = "stdout"
	ExecOutputStreamStderr ExecOutputStream = "stderr"
)

type ParsedCommandType string

const (
	ParsedCommandTypeRead      ParsedCommandType = "read"
	ParsedCommandTypeListFiles ParsedCommandType = "list_files"
	ParsedCommandTypeSearch    ParsedCommandType = "search"
	ParsedCommandTypeUnknown   ParsedCommandType = "unknown"
)

type FileChangeType string

const (
	FileChangeTypeAdd    FileChangeType = "add"
	FileChangeTypeDelete FileChangeType = "delete"
	FileChangeTypeUpdate FileChangeType = "update"
)

type FileChangeAction string

const (
	FileChangeActionCreate FileChangeAction = "create"
	FileChangeActionModify FileChangeAction = "modify"
	FileChangeActionDelete FileChangeAction = "delete"
	FileChangeActionRename FileChangeAction = "rename"
)

type TurnAbortedReason string

const (
	TurnAbortedReasonInterrupted TurnAbortedReason = "interrupted"
	TurnAbortedReasonReplaced    TurnAbortedReason = "replaced"
)

type StringOrNumber struct {
	String *string  `json:"-"`
	Number *float64 `json:"-"`
}

func (value *StringOrNumber) UnmarshalJSON(data []byte) error {
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}

	*value = StringOrNumber{}

	switch typed := decoded.(type) {
	case nil:
		return nil
	case string:
		value.String = &typed
		return nil
	case float64:
		value.Number = &typed
		return nil
	default:
		return fmt.Errorf("StringOrNumber: unsupported JSON type %T", decoded)
	}
}

func (value StringOrNumber) MarshalJSON() ([]byte, error) {
	if value.String != nil {
		return json.Marshal(*value.String)
	}

	if value.Number != nil {
		return json.Marshal(*value.Number)
	}

	return json.Marshal(nil)
}

type StringOrStringSlice struct {
	String *string  `json:"-"`
	Slice  []string `json:"-"`
}

func (value *StringOrStringSlice) UnmarshalJSON(data []byte) error {
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}

	*value = StringOrStringSlice{}

	switch typed := decoded.(type) {
	case nil:
		return nil
	case string:
		value.String = &typed
		return nil
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			itemString, ok := item.(string)
			if !ok {
				return fmt.Errorf("StringOrStringSlice: expected string item, got %T", item)
			}

			items = append(items, itemString)
		}

		value.Slice = items
		return nil
	default:
		return fmt.Errorf("StringOrStringSlice: unsupported JSON type %T", decoded)
	}
}

func (value StringOrStringSlice) MarshalJSON() ([]byte, error) {
	if value.String != nil {
		return json.Marshal(*value.String)
	}

	if value.Slice != nil {
		return json.Marshal(value.Slice)
	}

	return json.Marshal(nil)
}

type CodexJsonRpcEvent struct {
	JSONRPC string                  `json:"jsonrpc"`
	Method  string                  `json:"method"`
	Params  CodexJsonRpcEventParams `json:"params"`
}

type CodexJsonRpcEventParams struct {
	Meta CodexEventMeta `json:"_meta"`
	ID   string         `json:"id"`
	Msg  CodexEventMsg  `json:"msg"`
}

type CodexEventMeta struct {
	RequestID int     `json:"requestId"`
	Timestamp *int    `json:"timestamp,omitempty"`
	Source    *string `json:"source,omitempty"`
}

type CodexEventMsg struct {
	Type CodexAgentEventType `json:"type"`

	SessionConfigured             *SessionConfiguredData             `json:"-"`
	TaskStarted                   *TaskStartedData                   `json:"-"`
	TaskComplete                  *TaskCompleteData                  `json:"-"`
	AgentMessageDelta             *MessageDeltaData                  `json:"-"`
	AgentMessage                  *MessageData                       `json:"-"`
	UserMessage                   *UserMessageData                   `json:"-"`
	AgentReasoningDelta           *AgentReasoningDeltaData           `json:"-"`
	AgentReasoning                *AgentReasoningData                `json:"-"`
	AgentReasoningRawContent      *AgentReasoningRawContentData      `json:"-"`
	AgentReasoningRawContentDelta *AgentReasoningRawContentDeltaData `json:"-"`
	ExecCommandBegin              *ExecCommandBeginData              `json:"-"`
	ExecCommandOutputDelta        *ExecCommandOutputDeltaData        `json:"-"`
	ExecCommandEnd                *ExecCommandEndData                `json:"-"`
	ExecApprovalRequest           *ExecApprovalRequestData           `json:"-"`
	ApplyPatchApprovalRequest     *PatchApprovalData                 `json:"-"`
	PatchApplyBegin               *PatchApplyBeginData               `json:"-"`
	PatchApplyEnd                 *PatchApplyEndData                 `json:"-"`
	McpToolCallBegin              *McpToolCallBeginData              `json:"-"`
	McpToolCallEnd                *McpToolCallEndData                `json:"-"`
	WebSearchBegin                *WebSearchBeginData                `json:"-"`
	WebSearchEnd                  *WebSearchEndData                  `json:"-"`
	TokenCount                    *TokenCountData                    `json:"-"`
	AgentReasoningSectionBreak    bool                               `json:"-"`
	TurnDiff                      *TurnDiffData                      `json:"-"`
	GetHistoryEntryResponse       *GetHistoryEntryResponseData       `json:"-"`
	McpListToolsResponse          *McpListToolsResponseData          `json:"-"`
	ListCustomPromptsResponse     *ListCustomPromptsResponseData     `json:"-"`
	ConversationPath              *ConversationPathResponseData      `json:"-"`
	BackgroundEventMessage        *string                            `json:"-"`
	TurnAborted                   *TurnAbortedData                   `json:"-"`

	raw json.RawMessage
}

func (event *CodexEventMsg) UnmarshalJSON(data []byte) error {
	type codexEventMsgType struct {
		Type CodexAgentEventType `json:"type"`
	}

	var envelope codexEventMsgType
	if err := json.Unmarshal(data, &envelope); err != nil {
		return err
	}

	*event = CodexEventMsg{
		Type: envelope.Type,
		raw:  append(json.RawMessage(nil), data...),
	}

	switch envelope.Type {
	case CodexAgentEventTypeSessionConfigured:
		payload, err := unmarshalPayload[SessionConfiguredData](data)
		if err != nil {
			return err
		}
		event.SessionConfigured = payload
	case CodexAgentEventTypeTaskStarted:
		payload, err := unmarshalPayload[TaskStartedData](data)
		if err != nil {
			return err
		}
		event.TaskStarted = payload
	case CodexAgentEventTypeTaskComplete:
		payload, err := unmarshalPayload[TaskCompleteData](data)
		if err != nil {
			return err
		}
		event.TaskComplete = payload
	case CodexAgentEventTypeAgentMessageDelta:
		payload, err := unmarshalPayload[MessageDeltaData](data)
		if err != nil {
			return err
		}
		event.AgentMessageDelta = payload
	case CodexAgentEventTypeAgentMessage:
		payload, err := unmarshalPayload[MessageData](data)
		if err != nil {
			return err
		}
		event.AgentMessage = payload
	case CodexAgentEventTypeUserMessage:
		payload, err := unmarshalPayload[UserMessageData](data)
		if err != nil {
			return err
		}
		event.UserMessage = payload
	case CodexAgentEventTypeAgentReasoningDelta:
		payload, err := unmarshalPayload[AgentReasoningDeltaData](data)
		if err != nil {
			return err
		}
		event.AgentReasoningDelta = payload
	case CodexAgentEventTypeAgentReasoning:
		payload, err := unmarshalPayload[AgentReasoningData](data)
		if err != nil {
			return err
		}
		event.AgentReasoning = payload
	case CodexAgentEventTypeAgentReasoningRawContent:
		payload, err := unmarshalPayload[AgentReasoningRawContentData](data)
		if err != nil {
			return err
		}
		event.AgentReasoningRawContent = payload
	case CodexAgentEventTypeAgentReasoningRawContentDelta:
		payload, err := unmarshalPayload[AgentReasoningRawContentDeltaData](data)
		if err != nil {
			return err
		}
		event.AgentReasoningRawContentDelta = payload
	case CodexAgentEventTypeExecCommandBegin:
		payload, err := unmarshalPayload[ExecCommandBeginData](data)
		if err != nil {
			return err
		}
		event.ExecCommandBegin = payload
	case CodexAgentEventTypeExecCommandOutputDelta:
		payload, err := unmarshalPayload[ExecCommandOutputDeltaData](data)
		if err != nil {
			return err
		}
		event.ExecCommandOutputDelta = payload
	case CodexAgentEventTypeExecCommandEnd:
		payload, err := unmarshalPayload[ExecCommandEndData](data)
		if err != nil {
			return err
		}
		event.ExecCommandEnd = payload
	case CodexAgentEventTypeExecApprovalRequest:
		payload, err := unmarshalPayload[ExecApprovalRequestData](data)
		if err != nil {
			return err
		}
		event.ExecApprovalRequest = payload
	case CodexAgentEventTypeApplyPatchApprovalRequest:
		payload, err := unmarshalPayload[PatchApprovalData](data)
		if err != nil {
			return err
		}
		event.ApplyPatchApprovalRequest = payload
	case CodexAgentEventTypePatchApplyBegin:
		payload, err := unmarshalPayload[PatchApplyBeginData](data)
		if err != nil {
			return err
		}
		event.PatchApplyBegin = payload
	case CodexAgentEventTypePatchApplyEnd:
		payload, err := unmarshalPayload[PatchApplyEndData](data)
		if err != nil {
			return err
		}
		event.PatchApplyEnd = payload
	case CodexAgentEventTypeMCPToolCallBegin:
		payload, err := unmarshalPayload[McpToolCallBeginData](data)
		if err != nil {
			return err
		}
		event.McpToolCallBegin = payload
	case CodexAgentEventTypeMCPToolCallEnd:
		payload, err := unmarshalPayload[McpToolCallEndData](data)
		if err != nil {
			return err
		}
		event.McpToolCallEnd = payload
	case CodexAgentEventTypeWebSearchBegin:
		payload, err := unmarshalPayload[WebSearchBeginData](data)
		if err != nil {
			return err
		}
		event.WebSearchBegin = payload
	case CodexAgentEventTypeWebSearchEnd:
		payload, err := unmarshalPayload[WebSearchEndData](data)
		if err != nil {
			return err
		}
		event.WebSearchEnd = payload
	case CodexAgentEventTypeTokenCount:
		payload, err := unmarshalPayload[TokenCountData](data)
		if err != nil {
			return err
		}
		event.TokenCount = payload
	case CodexAgentEventTypeAgentReasoningSectionBreak:
		event.AgentReasoningSectionBreak = true
	case CodexAgentEventTypeTurnDiff:
		payload, err := unmarshalPayload[TurnDiffData](data)
		if err != nil {
			return err
		}
		event.TurnDiff = payload
	case CodexAgentEventTypeGetHistoryEntryResponse:
		payload, err := unmarshalPayload[GetHistoryEntryResponseData](data)
		if err != nil {
			return err
		}
		event.GetHistoryEntryResponse = payload
	case CodexAgentEventTypeMCPListToolsResponse:
		payload, err := unmarshalPayload[McpListToolsResponseData](data)
		if err != nil {
			return err
		}
		event.McpListToolsResponse = payload
	case CodexAgentEventTypeListCustomPromptsResponse:
		payload, err := unmarshalPayload[ListCustomPromptsResponseData](data)
		if err != nil {
			return err
		}
		event.ListCustomPromptsResponse = payload
	case CodexAgentEventTypeConversationPath:
		payload, err := unmarshalPayload[ConversationPathResponseData](data)
		if err != nil {
			return err
		}
		event.ConversationPath = payload
	case CodexAgentEventTypeBackgroundEvent:
		payload, err := unmarshalPayload[backgroundEventData](data)
		if err != nil {
			return err
		}
		event.BackgroundEventMessage = &payload.Message
	case CodexAgentEventTypeTurnAborted:
		payload, err := unmarshalPayload[TurnAbortedData](data)
		if err != nil {
			return err
		}
		event.TurnAborted = payload
	default:
		return fmt.Errorf("CodexEventMsg: unsupported event type %q", envelope.Type)
	}

	return nil
}

func (event CodexEventMsg) MarshalJSON() ([]byte, error) {
	switch event.Type {
	case CodexAgentEventTypeSessionConfigured:
		return marshalCodexEventPayload(event.Type, event.SessionConfigured)
	case CodexAgentEventTypeTaskStarted:
		return marshalCodexEventPayload(event.Type, event.TaskStarted)
	case CodexAgentEventTypeTaskComplete:
		return marshalCodexEventPayload(event.Type, event.TaskComplete)
	case CodexAgentEventTypeAgentMessageDelta:
		return marshalCodexEventPayload(event.Type, event.AgentMessageDelta)
	case CodexAgentEventTypeAgentMessage:
		return marshalCodexEventPayload(event.Type, event.AgentMessage)
	case CodexAgentEventTypeUserMessage:
		return marshalCodexEventPayload(event.Type, event.UserMessage)
	case CodexAgentEventTypeAgentReasoningDelta:
		return marshalCodexEventPayload(event.Type, event.AgentReasoningDelta)
	case CodexAgentEventTypeAgentReasoning:
		return marshalCodexEventPayload(event.Type, event.AgentReasoning)
	case CodexAgentEventTypeAgentReasoningRawContent:
		return marshalCodexEventPayload(event.Type, event.AgentReasoningRawContent)
	case CodexAgentEventTypeAgentReasoningRawContentDelta:
		return marshalCodexEventPayload(event.Type, event.AgentReasoningRawContentDelta)
	case CodexAgentEventTypeExecCommandBegin:
		return marshalCodexEventPayload(event.Type, event.ExecCommandBegin)
	case CodexAgentEventTypeExecCommandOutputDelta:
		return marshalCodexEventPayload(event.Type, event.ExecCommandOutputDelta)
	case CodexAgentEventTypeExecCommandEnd:
		return marshalCodexEventPayload(event.Type, event.ExecCommandEnd)
	case CodexAgentEventTypeExecApprovalRequest:
		return marshalCodexEventPayload(event.Type, event.ExecApprovalRequest)
	case CodexAgentEventTypeApplyPatchApprovalRequest:
		return marshalCodexEventPayload(event.Type, event.ApplyPatchApprovalRequest)
	case CodexAgentEventTypePatchApplyBegin:
		return marshalCodexEventPayload(event.Type, event.PatchApplyBegin)
	case CodexAgentEventTypePatchApplyEnd:
		return marshalCodexEventPayload(event.Type, event.PatchApplyEnd)
	case CodexAgentEventTypeMCPToolCallBegin:
		return marshalCodexEventPayload(event.Type, event.McpToolCallBegin)
	case CodexAgentEventTypeMCPToolCallEnd:
		return marshalCodexEventPayload(event.Type, event.McpToolCallEnd)
	case CodexAgentEventTypeWebSearchBegin:
		return marshalCodexEventPayload(event.Type, event.WebSearchBegin)
	case CodexAgentEventTypeWebSearchEnd:
		return marshalCodexEventPayload(event.Type, event.WebSearchEnd)
	case CodexAgentEventTypeTokenCount:
		return marshalCodexEventPayload(event.Type, event.TokenCount)
	case CodexAgentEventTypeAgentReasoningSectionBreak:
		return json.Marshal(map[string]any{"type": event.Type})
	case CodexAgentEventTypeTurnDiff:
		return marshalCodexEventPayload(event.Type, event.TurnDiff)
	case CodexAgentEventTypeGetHistoryEntryResponse:
		return marshalCodexEventPayload(event.Type, event.GetHistoryEntryResponse)
	case CodexAgentEventTypeMCPListToolsResponse:
		return marshalCodexEventPayload(event.Type, event.McpListToolsResponse)
	case CodexAgentEventTypeListCustomPromptsResponse:
		return marshalCodexEventPayload(event.Type, event.ListCustomPromptsResponse)
	case CodexAgentEventTypeConversationPath:
		return marshalCodexEventPayload(event.Type, event.ConversationPath)
	case CodexAgentEventTypeBackgroundEvent:
		if event.BackgroundEventMessage == nil {
			return nil, fmt.Errorf("CodexEventMsg: background_event requires message")
		}

		return json.Marshal(map[string]any{
			"type":    event.Type,
			"message": *event.BackgroundEventMessage,
		})
	case CodexAgentEventTypeTurnAborted:
		return marshalCodexEventPayload(event.Type, event.TurnAborted)
	default:
		if len(event.raw) > 0 {
			return append([]byte(nil), event.raw...), nil
		}

		return nil, fmt.Errorf("CodexEventMsg: unsupported event type %q", event.Type)
	}
}

type SessionConfiguredData struct {
	SessionID         string                  `json:"session_id"`
	Model             *string                 `json:"model,omitempty"`
	ReasoningEffort   *SessionReasoningEffort `json:"reasoning_effort,omitempty"`
	HistoryLogID      *int                    `json:"history_log_id,omitempty"`
	HistoryEntryCount *int                    `json:"history_entry_count,omitempty"`
	InitialMessages   []any                   `json:"initial_messages,omitempty"`
	RolloutPath       *string                 `json:"rollout_path,omitempty"`
}

type TaskStartedData struct {
	ModelContextWindow int `json:"model_context_window"`
}

type TaskCompleteData struct {
	LastAgentMessage string `json:"last_agent_message"`
}

type MessageDeltaData struct {
	Delta string `json:"delta"`
}

type CodexEventParams struct {
	Msg          map[string]any `json:"msg,omitempty"`
	Meta         map[string]any `json:"_meta,omitempty"`
	CallID       *string        `json:"call_id,omitempty"`
	CodexCallID  *string        `json:"codex_call_id,omitempty"`
	Changes      map[string]any `json:"changes,omitempty"`
	CodexChanges map[string]any `json:"codex_changes,omitempty"`
}

type MessageData struct {
	Message string `json:"message"`
}

type AgentReasoningData struct {
	Text string `json:"text"`
}

type AgentReasoningDeltaData struct {
	Delta string `json:"delta"`
}

type UserMessageData struct {
	Message string            `json:"message"`
	Kind    *InputMessageKind `json:"kind,omitempty"`
	Images  []string          `json:"images,omitempty"`
}

type StreamErrorData struct {
	Message *string `json:"message,omitempty"`
	Error   *string `json:"error,omitempty"`
	Code    *string `json:"code,omitempty"`
	Details any     `json:"details,omitempty"`
}

type ExecCommandBeginData struct {
	CallID    string          `json:"call_id"`
	Command   []string        `json:"command"`
	Cwd       string          `json:"cwd"`
	ParsedCmd []ParsedCommand `json:"parsed_cmd,omitempty"`
}

type ExecCommandOutputDeltaData struct {
	CallID string           `json:"call_id"`
	Stream ExecOutputStream `json:"stream"`
	Chunk  string           `json:"chunk"`
}

type CommandDurationData struct {
	Secs  int `json:"secs"`
	Nanos int `json:"nanos"`
}

type ExecCommandEndData struct {
	CallID           string               `json:"call_id"`
	Stdout           string               `json:"stdout"`
	Stderr           string               `json:"stderr"`
	AggregatedOutput string               `json:"aggregated_output"`
	ExitCode         int                  `json:"exit_code"`
	Duration         *CommandDurationData `json:"duration,omitempty"`
	FormattedOutput  *string              `json:"formatted_output,omitempty"`
}

type PatchApprovalData struct {
	CallID               string                `json:"call_id"`
	Changes              map[string]FileChange `json:"changes"`
	CodexCallID          *string               `json:"codex_call_id,omitempty"`
	CodexChanges         map[string]FileChange `json:"codex_changes,omitempty"`
	Message              *string               `json:"message,omitempty"`
	Summary              *string               `json:"summary,omitempty"`
	RequiresConfirmation *bool                 `json:"requiresConfirmation,omitempty"`
	Reason               *string               `json:"reason,omitempty"`
	GrantRoot            *string               `json:"grant_root,omitempty"`
}

type PatchApplyBeginData struct {
	CallID       *string               `json:"call_id,omitempty"`
	AutoApproved *bool                 `json:"auto_approved,omitempty"`
	Changes      map[string]FileChange `json:"changes,omitempty"`
	DryRun       *bool                 `json:"dryRun,omitempty"`
}

type PatchApplyEndData struct {
	CallID         *string  `json:"call_id,omitempty"`
	Success        *bool    `json:"success,omitempty"`
	Error          *string  `json:"error,omitempty"`
	AppliedChanges []string `json:"appliedChanges,omitempty"`
	FailedChanges  []string `json:"failedChanges,omitempty"`
	Stdout         *string  `json:"stdout,omitempty"`
	Stderr         *string  `json:"stderr,omitempty"`
}

type McpToolCallBeginData struct {
	Invocation *McpInvocation `json:"invocation,omitempty"`
	ToolName   *string        `json:"toolName,omitempty"`
	ServerName *string        `json:"serverName,omitempty"`
}

type McpToolCallEndData struct {
	Invocation *McpInvocation  `json:"invocation,omitempty"`
	Result     any             `json:"result,omitempty"`
	Error      *string         `json:"error,omitempty"`
	Duration   *StringOrNumber `json:"duration,omitempty"`
}

type WebSearchBeginData struct {
	CallID *string `json:"call_id,omitempty"`
}

type WebSearchEndData struct {
	CallID  *string        `json:"call_id,omitempty"`
	Query   *string        `json:"query,omitempty"`
	Results []SearchResult `json:"results,omitempty"`
}

type TokenUsage struct {
	InputTokens           *int `json:"input_tokens,omitempty"`
	CachedInputTokens     *int `json:"cached_input_tokens,omitempty"`
	OutputTokens          *int `json:"output_tokens,omitempty"`
	ReasoningOutputTokens *int `json:"reasoning_output_tokens,omitempty"`
	TotalTokens           *int `json:"total_tokens,omitempty"`
}

type TokenCountInfo struct {
	TotalTokenUsage    *TokenUsage `json:"total_token_usage,omitempty"`
	LastTokenUsage     *TokenUsage `json:"last_token_usage,omitempty"`
	ModelContextWindow *int        `json:"model_context_window,omitempty"`
}

type TokenCountData struct {
	Info *TokenCountInfo `json:"info,omitempty"`
}

type FileChangeTextContent struct {
	Content string `json:"content"`
}

type FileChangeUpdateData struct {
	UnifiedDiff string  `json:"unified_diff"`
	MovePath    *string `json:"move_path,omitempty"`
}

type FileChange struct {
	Add    *FileChangeTextContent `json:"add,omitempty"`
	Delete *FileChangeTextContent `json:"delete,omitempty"`
	Update *FileChangeUpdateData  `json:"update,omitempty"`

	Type        *FileChangeType `json:"type,omitempty"`
	Content     *string         `json:"content,omitempty"`
	UnifiedDiff *string         `json:"unified_diff,omitempty"`
	MovePath    *string         `json:"move_path,omitempty"`

	Action   *FileChangeAction `json:"action,omitempty"`
	OldPath  *string           `json:"oldPath,omitempty"`
	NewPath  *string           `json:"newPath,omitempty"`
	Mode     *string           `json:"mode,omitempty"`
	Size     *int              `json:"size,omitempty"`
	Checksum *string           `json:"checksum,omitempty"`

	shape fileChangeShape
}

func (change *FileChange) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	*change = FileChange{}

	if payloadRaw, ok := raw["add"]; ok {
		payload, err := unmarshalPayload[FileChangeTextContent](payloadRaw)
		if err != nil {
			return err
		}

		change.Add = payload
		change.shape = fileChangeShapeNested
		return nil
	}

	if payloadRaw, ok := raw["delete"]; ok {
		payload, err := unmarshalPayload[FileChangeTextContent](payloadRaw)
		if err != nil {
			return err
		}

		change.Delete = payload
		change.shape = fileChangeShapeNested
		return nil
	}

	if payloadRaw, ok := raw["update"]; ok {
		payload, err := unmarshalPayload[FileChangeUpdateData](payloadRaw)
		if err != nil {
			return err
		}

		change.Update = payload
		change.shape = fileChangeShapeNested
		return nil
	}

	if _, ok := raw["type"]; ok {
		type legacyFileChange struct {
			Type        FileChangeType `json:"type"`
			Content     *string        `json:"content,omitempty"`
			UnifiedDiff *string        `json:"unified_diff,omitempty"`
			MovePath    *string        `json:"move_path,omitempty"`
		}

		payload, err := unmarshalPayload[legacyFileChange](data)
		if err != nil {
			return err
		}

		change.Type = &payload.Type
		change.Content = payload.Content
		change.UnifiedDiff = payload.UnifiedDiff
		change.MovePath = payload.MovePath
		change.shape = fileChangeShapeLegacy
		return nil
	}

	type compatFileChange struct {
		Action   *FileChangeAction `json:"action,omitempty"`
		Content  *string           `json:"content,omitempty"`
		OldPath  *string           `json:"oldPath,omitempty"`
		NewPath  *string           `json:"newPath,omitempty"`
		Mode     *string           `json:"mode,omitempty"`
		Size     *int              `json:"size,omitempty"`
		Checksum *string           `json:"checksum,omitempty"`
	}

	payload, err := unmarshalPayload[compatFileChange](data)
	if err != nil {
		return err
	}

	if payload.Action == nil &&
		payload.Content == nil &&
		payload.OldPath == nil &&
		payload.NewPath == nil &&
		payload.Mode == nil &&
		payload.Size == nil &&
		payload.Checksum == nil {
		return fmt.Errorf("FileChange: unsupported payload shape")
	}

	change.Action = payload.Action
	change.Content = payload.Content
	change.OldPath = payload.OldPath
	change.NewPath = payload.NewPath
	change.Mode = payload.Mode
	change.Size = payload.Size
	change.Checksum = payload.Checksum
	change.shape = fileChangeShapeCompat

	return nil
}

func (change FileChange) MarshalJSON() ([]byte, error) {
	shape := change.shape
	if shape == "" {
		shape = inferFileChangeShape(change)
	}

	switch shape {
	case fileChangeShapeNested:
		switch {
		case change.Add != nil:
			return json.Marshal(map[string]any{"add": change.Add})
		case change.Delete != nil:
			return json.Marshal(map[string]any{"delete": change.Delete})
		case change.Update != nil:
			return json.Marshal(map[string]any{"update": change.Update})
		default:
			return nil, fmt.Errorf("FileChange: nested shape requires add, delete, or update")
		}
	case fileChangeShapeLegacy:
		if change.Type == nil {
			return nil, fmt.Errorf("FileChange: legacy shape requires type")
		}

		payload := map[string]any{"type": *change.Type}
		if change.Content != nil {
			payload["content"] = *change.Content
		}
		if change.UnifiedDiff != nil {
			payload["unified_diff"] = *change.UnifiedDiff
		}
		if change.MovePath != nil {
			payload["move_path"] = *change.MovePath
		}

		return json.Marshal(payload)
	case fileChangeShapeCompat:
		payload := map[string]any{}
		if change.Action != nil {
			payload["action"] = *change.Action
		}
		if change.Content != nil {
			payload["content"] = *change.Content
		}
		if change.OldPath != nil {
			payload["oldPath"] = *change.OldPath
		}
		if change.NewPath != nil {
			payload["newPath"] = *change.NewPath
		}
		if change.Mode != nil {
			payload["mode"] = *change.Mode
		}
		if change.Size != nil {
			payload["size"] = *change.Size
		}
		if change.Checksum != nil {
			payload["checksum"] = *change.Checksum
		}

		return json.Marshal(payload)
	default:
		return nil, fmt.Errorf("FileChange: unsupported shape")
	}
}

type McpInvocation struct {
	Server    *string        `json:"server,omitempty"`
	Tool      *string        `json:"tool,omitempty"`
	Arguments map[string]any `json:"arguments,omitempty"`
	Method    *string        `json:"method,omitempty"`
	Name      *string        `json:"name,omitempty"`
	ToolID    *string        `json:"toolId,omitempty"`
	ServerID  *string        `json:"serverId,omitempty"`
}

type SearchResult struct {
	Title    *string        `json:"title,omitempty"`
	URL      *string        `json:"url,omitempty"`
	Snippet  *string        `json:"snippet,omitempty"`
	Score    *float64       `json:"score,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

type ParsedCommand struct {
	Type  ParsedCommandType `json:"type"`
	Cmd   string            `json:"cmd"`
	Name  *string           `json:"name,omitempty"`
	Path  *string           `json:"path,omitempty"`
	Query *string           `json:"query,omitempty"`
}

func (command *ParsedCommand) UnmarshalJSON(data []byte) error {
	type parsedCommandPayload struct {
		Type  ParsedCommandType `json:"type"`
		Cmd   string            `json:"cmd"`
		Name  *string           `json:"name,omitempty"`
		Path  *string           `json:"path,omitempty"`
		Query *string           `json:"query,omitempty"`
	}

	var payload parsedCommandPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return err
	}

	if payload.Type == "" {
		return fmt.Errorf("ParsedCommand: missing type")
	}

	if payload.Cmd == "" {
		return fmt.Errorf("ParsedCommand: missing cmd")
	}

	switch payload.Type {
	case ParsedCommandTypeRead:
		if payload.Name == nil {
			return fmt.Errorf("ParsedCommand: read command requires name")
		}
	case ParsedCommandTypeListFiles:
	case ParsedCommandTypeSearch:
	case ParsedCommandTypeUnknown:
	default:
		return fmt.Errorf("ParsedCommand: unsupported type %q", payload.Type)
	}

	*command = ParsedCommand(payload)
	return nil
}

type AgentReasoningRawContentData struct {
	Text string `json:"text"`
}

type AgentReasoningRawContentDeltaData struct {
	Delta string `json:"delta"`
}

type ExecApprovalRequestData struct {
	CallID  string   `json:"call_id"`
	Command []string `json:"command"`
	Cwd     string   `json:"cwd"`
	Reason  *string  `json:"reason,omitempty"`
}

type TurnDiffData struct {
	UnifiedDiff string `json:"unified_diff"`
}

type ConversationPathResponseData struct {
	ConversationID string `json:"conversation_id"`
	Path           string `json:"path"`
}

type GetHistoryEntryResponseData struct {
	Offset int `json:"offset"`
	LogID  int `json:"log_id"`
	Entry  any `json:"entry,omitempty"`
}

type McpListToolsResponseData struct {
	Tools map[string]any `json:"tools"`
}

type ListCustomPromptsResponseData struct {
	CustomPrompts []any `json:"custom_prompts"`
}

type TurnAbortedData struct {
	Reason TurnAbortedReason `json:"reason"`
}

type ApplyPatchApprovalRequestData = PatchApprovalData

type ElicitationCreateData struct {
	CodexElicitation string                `json:"codex_elicitation"`
	Message          *string               `json:"message,omitempty"`
	CodexCommand     *StringOrStringSlice  `json:"codex_command,omitempty"`
	CodexCwd         *string               `json:"codex_cwd,omitempty"`
	CodexCallID      *string               `json:"codex_call_id,omitempty"`
	CodexChanges     map[string]FileChange `json:"codex_changes,omitempty"`
}

type fileChangeShape string

const (
	fileChangeShapeNested fileChangeShape = "nested"
	fileChangeShapeLegacy fileChangeShape = "legacy"
	fileChangeShapeCompat fileChangeShape = "compat"
)

type backgroundEventData struct {
	Message string `json:"message"`
}

func inferFileChangeShape(change FileChange) fileChangeShape {
	switch {
	case change.Add != nil || change.Delete != nil || change.Update != nil:
		return fileChangeShapeNested
	case change.Type != nil:
		return fileChangeShapeLegacy
	case change.Action != nil ||
		change.Content != nil ||
		change.OldPath != nil ||
		change.NewPath != nil ||
		change.Mode != nil ||
		change.Size != nil ||
		change.Checksum != nil:
		return fileChangeShapeCompat
	default:
		return ""
	}
}

func marshalCodexEventPayload(eventType CodexAgentEventType, payload any) ([]byte, error) {
	if payload == nil {
		return nil, fmt.Errorf("CodexEventMsg: event %q requires payload", eventType)
	}

	fields := map[string]any{
		"type": eventType,
	}

	if err := mergeStructFields(fields, payload); err != nil {
		return nil, err
	}

	return json.Marshal(fields)
}

func mergeStructFields(target map[string]any, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}

	for key, value := range fields {
		target[key] = value
	}

	return nil
}

func unmarshalPayload[T any](data []byte) (*T, error) {
	var payload T
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}

	return &payload, nil
}
