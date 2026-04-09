/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package types

// CodexAgentEventType mirrors the TS Codex agent event type enum.
type CodexAgentEventType string

const (
	CodexAgentEventTypeSessionConfigured             CodexAgentEventType = "session_configured"
	CodexAgentEventTypeTaskStarted                   CodexAgentEventType = "task_started"
	CodexAgentEventTypeTaskComplete                  CodexAgentEventType = "task_complete"
	CodexAgentEventTypeAgentMessageDelta             CodexAgentEventType = "agent_message_delta"
	CodexAgentEventTypeAgentMessage                  CodexAgentEventType = "agent_message"
	CodexAgentEventTypeUserMessage                   CodexAgentEventType = "user_message"
	CodexAgentEventTypeAgentReasoning                CodexAgentEventType = "agent_reasoning"
	CodexAgentEventTypeAgentReasoningDelta           CodexAgentEventType = "agent_reasoning_delta"
	CodexAgentEventTypeAgentReasoningRawContent      CodexAgentEventType = "agent_reasoning_raw_content"
	CodexAgentEventTypeAgentReasoningRawContentDelta CodexAgentEventType = "agent_reasoning_raw_content_delta"
	CodexAgentEventTypeAgentReasoningSectionBreak    CodexAgentEventType = "agent_reasoning_section_break"
	CodexAgentEventTypeTokenCount                    CodexAgentEventType = "token_count"
	CodexAgentEventTypeExecCommandBegin              CodexAgentEventType = "exec_command_begin"
	CodexAgentEventTypeExecCommandOutputDelta        CodexAgentEventType = "exec_command_output_delta"
	CodexAgentEventTypeExecCommandEnd                CodexAgentEventType = "exec_command_end"
	CodexAgentEventTypeExecApprovalRequest           CodexAgentEventType = "exec_approval_request"
	CodexAgentEventTypeApplyPatchApprovalRequest     CodexAgentEventType = "apply_patch_approval_request"
	CodexAgentEventTypePatchApplyBegin               CodexAgentEventType = "patch_apply_begin"
	CodexAgentEventTypePatchApplyEnd                 CodexAgentEventType = "patch_apply_end"
	CodexAgentEventTypeMCPToolCallBegin              CodexAgentEventType = "mcp_tool_call_begin"
	CodexAgentEventTypeMCPToolCallEnd                CodexAgentEventType = "mcp_tool_call_end"
	CodexAgentEventTypeMCPListToolsResponse          CodexAgentEventType = "mcp_list_tools_response"
	CodexAgentEventTypeWebSearchBegin                CodexAgentEventType = "web_search_begin"
	CodexAgentEventTypeWebSearchEnd                  CodexAgentEventType = "web_search_end"
	CodexAgentEventTypeTurnDiff                      CodexAgentEventType = "turn_diff"
	CodexAgentEventTypeGetHistoryEntryResponse       CodexAgentEventType = "get_history_entry_response"
	CodexAgentEventTypeListCustomPromptsResponse     CodexAgentEventType = "list_custom_prompts_response"
	CodexAgentEventTypeConversationPath              CodexAgentEventType = "conversation_path"
	CodexAgentEventTypeBackgroundEvent               CodexAgentEventType = "background_event"
	CodexAgentEventTypeTurnAborted                   CodexAgentEventType = "turn_aborted"
)
