/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package chat

import (
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"strings"
)

var (
	repeatedSlashPattern = regexp.MustCompile(`/+`)
	markdownImagePattern = regexp.MustCompile(`!\[([^\]]*)\]\(([^)]+)\)`)
)

type TMessageType string

const (
	TMessageTypeText              TMessageType = "text"
	TMessageTypeTips              TMessageType = "tips"
	TMessageTypeToolCall          TMessageType = "tool_call"
	TMessageTypeToolGroup         TMessageType = "tool_group"
	TMessageTypeAgentStatus       TMessageType = "agent_status"
	TMessageTypeAcpPermission     TMessageType = "acp_permission"
	TMessageTypeAcpToolCall       TMessageType = "acp_tool_call"
	TMessageTypeCodexPermission   TMessageType = "codex_permission"
	TMessageTypeCodexToolCall     TMessageType = "codex_tool_call"
	TMessageTypePlan              TMessageType = "plan"
	TMessageTypeThinking          TMessageType = "thinking"
	TMessageTypeAvailableCommands TMessageType = "available_commands"
	TMessageTypeSkillSuggest      TMessageType = "skill_suggest"
	TMessageTypeCronTrigger       TMessageType = "cron_trigger"
)

type MessagePosition string

const (
	MessagePositionLeft   MessagePosition = "left"
	MessagePositionRight  MessagePosition = "right"
	MessagePositionCenter MessagePosition = "center"
	MessagePositionPop    MessagePosition = "pop"
)

type MessageStatus string

const (
	MessageStatusFinish  MessageStatus = "finish"
	MessageStatusPending MessageStatus = "pending"
	MessageStatusError   MessageStatus = "error"
	MessageStatusWork    MessageStatus = "work"
)

type MessageHandlerAction string

const (
	MessageHandlerActionUpdate MessageHandlerAction = "update"
	MessageHandlerActionInsert MessageHandlerAction = "insert"
)

type TipsType string

const (
	TipsTypeError   TipsType = "error"
	TipsTypeSuccess TipsType = "success"
	TipsTypeWarning TipsType = "warning"
)

type ToolCallResultStatus string

const (
	ToolCallResultStatusSuccess ToolCallResultStatus = "success"
	ToolCallResultStatusError   ToolCallResultStatus = "error"
)

type ToolGroupStatus string

const (
	ToolGroupStatusExecuting  ToolGroupStatus = "Executing"
	ToolGroupStatusSuccess    ToolGroupStatus = "Success"
	ToolGroupStatusError      ToolGroupStatus = "Error"
	ToolGroupStatusCanceled   ToolGroupStatus = "Canceled"
	ToolGroupStatusPending    ToolGroupStatus = "Pending"
	ToolGroupStatusConfirming ToolGroupStatus = "Confirming"
)

type AgentConnectionStatus string

const (
	AgentConnectionStatusConnecting    AgentConnectionStatus = "connecting"
	AgentConnectionStatusConnected     AgentConnectionStatus = "connected"
	AgentConnectionStatusAuthenticated AgentConnectionStatus = "authenticated"
	AgentConnectionStatusSessionActive AgentConnectionStatus = "session_active"
	AgentConnectionStatusError         AgentConnectionStatus = "error"
)

type CodexToolCallStatus string

const (
	CodexToolCallStatusPending   CodexToolCallStatus = "pending"
	CodexToolCallStatusExecuting CodexToolCallStatus = "executing"
	CodexToolCallStatusSuccess   CodexToolCallStatus = "success"
	CodexToolCallStatusError     CodexToolCallStatus = "error"
	CodexToolCallStatusCanceled  CodexToolCallStatus = "canceled"
)

type CodexToolCallKind string

const (
	CodexToolCallKindExecute   CodexToolCallKind = "execute"
	CodexToolCallKindPatch     CodexToolCallKind = "patch"
	CodexToolCallKindMCP       CodexToolCallKind = "mcp"
	CodexToolCallKindWebSearch CodexToolCallKind = "web_search"
)

type CodexToolCallContentType string

const (
	CodexToolCallContentTypeText   CodexToolCallContentType = "text"
	CodexToolCallContentTypeDiff   CodexToolCallContentType = "diff"
	CodexToolCallContentTypeOutput CodexToolCallContentType = "output"
)

type CodexToolCallUpdateSubtype string

const (
	CodexToolCallUpdateSubtypeExecCommandBegin       CodexToolCallUpdateSubtype = "exec_command_begin"
	CodexToolCallUpdateSubtypeExecCommandOutputDelta CodexToolCallUpdateSubtype = "exec_command_output_delta"
	CodexToolCallUpdateSubtypeExecCommandEnd         CodexToolCallUpdateSubtype = "exec_command_end"
	CodexToolCallUpdateSubtypePatchApplyBegin        CodexToolCallUpdateSubtype = "patch_apply_begin"
	CodexToolCallUpdateSubtypePatchApplyEnd          CodexToolCallUpdateSubtype = "patch_apply_end"
	CodexToolCallUpdateSubtypeMCPToolCallBegin       CodexToolCallUpdateSubtype = "mcp_tool_call_begin"
	CodexToolCallUpdateSubtypeMCPToolCallEnd         CodexToolCallUpdateSubtype = "mcp_tool_call_end"
	CodexToolCallUpdateSubtypeWebSearchBegin         CodexToolCallUpdateSubtype = "web_search_begin"
	CodexToolCallUpdateSubtypeWebSearchEnd           CodexToolCallUpdateSubtype = "web_search_end"
	CodexToolCallUpdateSubtypeTurnDiff               CodexToolCallUpdateSubtype = "turn_diff"
	CodexToolCallUpdateSubtypeGeneric                CodexToolCallUpdateSubtype = "generic"
)

type ThinkingStatus string

const (
	ThinkingStatusThinking ThinkingStatus = "thinking"
	ThinkingStatusDone     ThinkingStatus = "done"
)

type cronMessageSource string

const cronMessageSourceCron cronMessageSource = "cron"

// TODO(refactor-go): Wire this to utils.UUID from golang/src/common/utils once
// the utils package stops depending on unresolved placeholder files.
var chatLibUUID func() string

// TODO(refactor-go): Replace the ACP placeholder types below with direct
// imports from golang/src/common/types/acpTypes.go once the surrounding
// golang/src/common/types package no longer contains empty placeholder files.
// This file intentionally keeps only the shapes it directly reads.
type AcpBackend string

type AcpPermissionRequest = any

type ToolCallContentItemType string

const (
	ToolCallContentItemTypeContent ToolCallContentItemType = "content"
	ToolCallContentItemTypeDiff    ToolCallContentItemType = "diff"
)

type ToolCallContentText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type ToolCallContentItem struct {
	Type    ToolCallContentItemType `json:"type"`
	Content *ToolCallContentText    `json:"content,omitempty"`
	Path    string                  `json:"path,omitempty"`
	OldText *string                 `json:"oldText,omitempty"`
	NewText string                  `json:"newText,omitempty"`
}

type ToolCallLocationItem struct {
	Path string `json:"path"`
}

type ToolCallStatus string

const (
	ToolCallStatusPending    ToolCallStatus = "pending"
	ToolCallStatusInProgress ToolCallStatus = "in_progress"
	ToolCallStatusCompleted  ToolCallStatus = "completed"
	ToolCallStatusFailed     ToolCallStatus = "failed"
)

type ToolCallKind string

const (
	ToolCallKindRead    ToolCallKind = "read"
	ToolCallKindEdit    ToolCallKind = "edit"
	ToolCallKindExecute ToolCallKind = "execute"
)

type ToolCallUpdatePayload struct {
	SessionUpdate string                 `json:"sessionUpdate"`
	ToolCallID    string                 `json:"toolCallId"`
	Status        ToolCallStatus         `json:"status"`
	Title         string                 `json:"title"`
	Kind          ToolCallKind           `json:"kind"`
	RawInput      map[string]any         `json:"rawInput,omitempty"`
	Content       []ToolCallContentItem  `json:"content,omitempty"`
	Locations     []ToolCallLocationItem `json:"locations,omitempty"`
}

type ToolCallUpdate struct {
	SessionID string                `json:"sessionId"`
	Update    ToolCallUpdatePayload `json:"update"`
}

type PlanEntry struct {
	Content  string  `json:"content"`
	Status   string  `json:"status"`
	Priority *string `json:"priority,omitempty"`
}

type TMessage interface {
	GetBase() *IMessageBase
	GetContentAny() any
}

type IMessageBase struct {
	ID             string           `json:"id"`
	MsgID          *string          `json:"msg_id,omitempty"`
	ConversationID string           `json:"conversation_id"`
	Type           TMessageType     `json:"type"`
	CreatedAt      *int64           `json:"createdAt,omitempty"`
	Position       *MessagePosition `json:"position,omitempty"`
	Status         *MessageStatus   `json:"status,omitempty"`
	Hidden         *bool            `json:"hidden,omitempty"`
}

type IMessage[Content any] struct {
	IMessageBase
	Content Content `json:"content"`
}

func (message *IMessage[Content]) GetBase() *IMessageBase {
	return &message.IMessageBase
}

func (message *IMessage[Content]) GetContentAny() any {
	return message.Content
}

type CronMessageMeta struct {
	Source      string `json:"source"`
	CronJobID   string `json:"cronJobId"`
	CronJobName string `json:"cronJobName"`
	TriggeredAt int64  `json:"triggeredAt"`
}

type IMessageTextContent struct {
	Content         string           `json:"content"`
	CronMeta        *CronMessageMeta `json:"cronMeta,omitempty"`
	TeammateMessage *bool            `json:"teammateMessage,omitempty"`
	SenderName      *string          `json:"senderName,omitempty"`
	SenderAgentType *string          `json:"senderAgentType,omitempty"`
}

type IMessageText struct {
	IMessage[IMessageTextContent]
}

type IMessageTipsContent struct {
	Content string   `json:"content"`
	Type    TipsType `json:"type"`
}

type IMessageTips struct {
	IMessage[IMessageTipsContent]
}

type IMessageToolCallContent struct {
	CallID string                `json:"callId"`
	Name   string                `json:"name"`
	Args   map[string]any        `json:"args"`
	Error  *string               `json:"error,omitempty"`
	Status *ToolCallResultStatus `json:"status,omitempty"`
}

type IMessageToolCall struct {
	IMessage[IMessageToolCallContent]
}

type IMessageToolGroupResultDisplay interface {
	isIMessageToolGroupResultDisplay()
}

type IMessageToolGroupTextResultDisplay string

func (IMessageToolGroupTextResultDisplay) isIMessageToolGroupResultDisplay() {}

type IMessageToolGroupFileDiffResultDisplay struct {
	FileDiff string `json:"fileDiff"`
	FileName string `json:"fileName"`
}

func (IMessageToolGroupFileDiffResultDisplay) isIMessageToolGroupResultDisplay() {}

type IMessageToolGroupImageResultDisplay struct {
	ImgURL       string `json:"img_url"`
	RelativePath string `json:"relative_path"`
}

func (IMessageToolGroupImageResultDisplay) isIMessageToolGroupResultDisplay() {}

type IMessageToolGroupConfirmationDetails interface {
	isIMessageToolGroupConfirmationDetails()
}

type IMessageToolGroupEditConfirmationDetails struct {
	Type        string `json:"type"`
	Title       string `json:"title"`
	FileName    string `json:"fileName"`
	FileDiff    string `json:"fileDiff"`
	IsModifying *bool  `json:"isModifying,omitempty"`
}

func (IMessageToolGroupEditConfirmationDetails) isIMessageToolGroupConfirmationDetails() {}

type IMessageToolGroupExecConfirmationDetails struct {
	Type        string `json:"type"`
	Title       string `json:"title"`
	RootCommand string `json:"rootCommand"`
	Command     string `json:"command"`
}

func (IMessageToolGroupExecConfirmationDetails) isIMessageToolGroupConfirmationDetails() {}

type IMessageToolGroupInfoConfirmationDetails struct {
	Type   string   `json:"type"`
	Title  string   `json:"title"`
	URLs   []string `json:"urls,omitempty"`
	Prompt string   `json:"prompt"`
}

func (IMessageToolGroupInfoConfirmationDetails) isIMessageToolGroupConfirmationDetails() {}

type IMessageToolGroupMCPConfirmationDetails struct {
	Type            string `json:"type"`
	Title           string `json:"title"`
	ToolName        string `json:"toolName"`
	ToolDisplayName string `json:"toolDisplayName"`
	ServerName      string `json:"serverName"`
}

func (IMessageToolGroupMCPConfirmationDetails) isIMessageToolGroupConfirmationDetails() {}

type IMessageToolGroupItem struct {
	CallID                 string          `json:"callId"`
	Description            string          `json:"description"`
	Name                   string          `json:"name"`
	RenderOutputAsMarkdown bool            `json:"renderOutputAsMarkdown"`
	ResultDisplay          any             `json:"resultDisplay,omitempty"`
	Status                 ToolGroupStatus `json:"status"`
	ConfirmationDetails    any             `json:"confirmationDetails,omitempty"`
}

type IMessageToolGroup struct {
	IMessage[[]IMessageToolGroupItem]
}

type IMessageAgentStatusContent struct {
	Backend          AcpBackend            `json:"backend"`
	Status           AgentConnectionStatus `json:"status"`
	AgentName        *string               `json:"agentName,omitempty"`
	SessionID        *string               `json:"sessionId,omitempty"`
	IsConnected      *bool                 `json:"isConnected,omitempty"`
	HasActiveSession *bool                 `json:"hasActiveSession,omitempty"`
}

type IMessageAgentStatus struct {
	IMessage[IMessageAgentStatusContent]
}

type IMessageAcpPermission struct {
	IMessage[AcpPermissionRequest]
}

type IMessageAcpToolCall struct {
	IMessage[ToolCallUpdate]
}

type IMessageCodexPermission struct {
	IMessage[any]
}

type CodexToolCallContentItem struct {
	Type     CodexToolCallContentType `json:"type"`
	Text     *string                  `json:"text,omitempty"`
	Output   *string                  `json:"output,omitempty"`
	FilePath *string                  `json:"filePath,omitempty"`
	OldText  *string                  `json:"oldText,omitempty"`
	NewText  *string                  `json:"newText,omitempty"`
}

type BaseCodexToolCallUpdate struct {
	ToolCallID  string                     `json:"toolCallId"`
	Status      CodexToolCallStatus        `json:"status"`
	Title       *string                    `json:"title,omitempty"`
	Kind        CodexToolCallKind          `json:"kind"`
	Description *string                    `json:"description,omitempty"`
	Content     []CodexToolCallContentItem `json:"content,omitempty"`
	StartTime   *int64                     `json:"startTime,omitempty"`
	EndTime     *int64                     `json:"endTime,omitempty"`
}

type CodexToolCallUpdate struct {
	BaseCodexToolCallUpdate
	Subtype CodexToolCallUpdateSubtype `json:"subtype"`
	Data    any                        `json:"data,omitempty"`
}

type IMessageCodexToolCall struct {
	IMessage[CodexToolCallUpdate]
}

type IMessagePlanContent struct {
	SessionID string      `json:"sessionId"`
	Entries   []PlanEntry `json:"entries"`
}

type IMessagePlan struct {
	IMessage[IMessagePlanContent]
}

type IMessageThinkingContent struct {
	Content  string         `json:"content"`
	Subject  *string        `json:"subject,omitempty"`
	Duration *int64         `json:"duration,omitempty"`
	Status   ThinkingStatus `json:"status"`
}

type IMessageThinking struct {
	IMessage[IMessageThinkingContent]
}

type AvailableCommand struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Hint        *string `json:"hint,omitempty"`
}

type IMessageAvailableCommandsContent struct {
	Commands []AvailableCommand `json:"commands"`
}

type IMessageAvailableCommands struct {
	IMessage[IMessageAvailableCommandsContent]
}

type IMessageSkillSuggestContent struct {
	CronJobID    string `json:"cronJobId"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	SkillContent string `json:"skillContent"`
}

type IMessageSkillSuggest struct {
	IMessage[IMessageSkillSuggestContent]
}

type IMessageCronTriggerContent struct {
	CronJobID   string `json:"cronJobId"`
	CronJobName string `json:"cronJobName"`
	TriggeredAt int64  `json:"triggeredAt"`
}

type IMessageCronTrigger struct {
	IMessage[IMessageCronTriggerContent]
}

type IConfirmationOption[Option any] struct {
	Label  string            `json:"label"`
	Value  Option            `json:"value"`
	Params map[string]string `json:"params,omitempty"`
}

type IConfirmation[Option any] struct {
	Title       *string                       `json:"title,omitempty"`
	ID          string                        `json:"id"`
	Action      *string                       `json:"action,omitempty"`
	Description string                        `json:"description"`
	CallID      string                        `json:"callId"`
	Options     []IConfirmationOption[Option] `json:"options"`
	CommandType *string                       `json:"commandType,omitempty"`
}

type IResponseMessage struct {
	Type           string `json:"type"`
	Data           any    `json:"data"`
	MsgID          string `json:"msg_id"`
	ConversationID string `json:"conversation_id"`
	Hidden         *bool  `json:"hidden,omitempty"`
}

type transformRichTextData struct {
	Content  string           `json:"content"`
	CronMeta *CronMessageMeta `json:"cronMeta,omitempty"`
}

type transformThinkingData struct {
	Content  string         `json:"content"`
	Subject  *string        `json:"subject,omitempty"`
	Duration *int64         `json:"duration,omitempty"`
	Status   ThinkingStatus `json:"status"`
}

func JoinPath(basePath string, relativePath string) string {
	normalizePath := func(path string) string {
		return strings.ReplaceAll(path, "\\", "/")
	}

	base := normalizePath(basePath)
	relative := normalizePath(relativePath)
	cleanBase := strings.TrimRight(base, "/")

	parts := strings.Split(relative, "/")
	resultParts := make([]string, 0, len(parts))

	for _, part := range parts {
		switch part {
		case ".", "":
			continue
		case "..":
			if len(resultParts) > 0 {
				resultParts = resultParts[:len(resultParts)-1]
			}
		default:
			resultParts = append(resultParts, part)
		}
	}

	result := cleanBase + "/" + strings.Join(resultParts, "/")
	return repeatedSlashPattern.ReplaceAllString(result, "/")
}

func TransformMessage(message IResponseMessage) TMessage {
	switch message.Type {
	case "error":
		return &IMessageTips{
			IMessage: IMessage[IMessageTipsContent]{
				IMessageBase: newMessageBase(message, TMessageTypeTips),
				Content: IMessageTipsContent{
					Content: stringFromAny(message.Data),
					Type:    TipsTypeError,
				},
			},
		}
	case "content", "user_content":
		content := IMessageTextContent{}
		if richData, ok := decodeRichTextData(message.Data); ok {
			content.Content = richData.Content
			content.CronMeta = richData.CronMeta
		} else {
			content.Content = stringFromAny(message.Data)
		}

		base := newMessageBase(message, TMessageTypeText)
		if message.Type == "content" {
			base.Position = messagePositionPtr(MessagePositionLeft)
		} else {
			base.Position = messagePositionPtr(MessagePositionRight)
		}
		if message.Hidden != nil && *message.Hidden {
			base.Hidden = boolPtr(true)
		}

		return &IMessageText{
			IMessage: IMessage[IMessageTextContent]{
				IMessageBase: base,
				Content:      content,
			},
		}
	case "tool_call":
		content, _ := decodeJSON[IMessageToolCallContent](message.Data)
		return &IMessageToolCall{
			IMessage: IMessage[IMessageToolCallContent]{
				IMessageBase: newPositionedMessageBase(message, TMessageTypeToolCall, MessagePositionLeft),
				Content:      content,
			},
		}
	case "tool_group":
		content, _ := decodeJSON[[]IMessageToolGroupItem](message.Data)
		return &IMessageToolGroup{
			IMessage: IMessage[[]IMessageToolGroupItem]{
				IMessageBase: newMessageBase(message, TMessageTypeToolGroup),
				Content:      content,
			},
		}
	case "agent_status":
		content, _ := decodeJSON[IMessageAgentStatusContent](message.Data)
		return &IMessageAgentStatus{
			IMessage: IMessage[IMessageAgentStatusContent]{
				IMessageBase: newPositionedMessageBase(message, TMessageTypeAgentStatus, MessagePositionCenter),
				Content:      content,
			},
		}
	case "acp_permission":
		content := message.Data
		return &IMessageAcpPermission{
			IMessage: IMessage[AcpPermissionRequest]{
				IMessageBase: newPositionedMessageBase(message, TMessageTypeAcpPermission, MessagePositionLeft),
				Content:      content,
			},
		}
	case "acp_tool_call":
		content, _ := decodeJSON[ToolCallUpdate](message.Data)
		return &IMessageAcpToolCall{
			IMessage: IMessage[ToolCallUpdate]{
				IMessageBase: newPositionedMessageBase(message, TMessageTypeAcpToolCall, MessagePositionLeft),
				Content:      content,
			},
		}
	case "codex_permission":
		return &IMessageCodexPermission{
			IMessage: IMessage[any]{
				IMessageBase: newPositionedMessageBase(message, TMessageTypeCodexPermission, MessagePositionLeft),
				Content:      message.Data,
			},
		}
	case "codex_tool_call":
		content, _ := decodeJSON[CodexToolCallUpdate](message.Data)
		return &IMessageCodexToolCall{
			IMessage: IMessage[CodexToolCallUpdate]{
				IMessageBase: newPositionedMessageBase(message, TMessageTypeCodexToolCall, MessagePositionLeft),
				Content:      content,
			},
		}
	case "plan":
		content, _ := decodeJSON[IMessagePlanContent](message.Data)
		return &IMessagePlan{
			IMessage: IMessage[IMessagePlanContent]{
				IMessageBase: newPositionedMessageBase(message, TMessageTypePlan, MessagePositionLeft),
				Content:      content,
			},
		}
	case "thinking":
		content, _ := decodeJSON[transformThinkingData](message.Data)
		return &IMessageThinking{
			IMessage: IMessage[IMessageThinkingContent]{
				IMessageBase: newPositionedMessageBase(message, TMessageTypeThinking, MessagePositionLeft),
				Content: IMessageThinkingContent{
					Content:  content.Content,
					Subject:  cloneStringPtr(content.Subject),
					Duration: cloneInt64Ptr(content.Duration),
					Status:   content.Status,
				},
			},
		}
	case "available_commands":
		return nil
	case "skill_suggest":
		content, _ := decodeJSON[IMessageSkillSuggestContent](message.Data)
		return &IMessageSkillSuggest{
			IMessage: IMessage[IMessageSkillSuggestContent]{
				IMessageBase: newPositionedMessageBase(message, TMessageTypeSkillSuggest, MessagePositionCenter),
				Content:      content,
			},
		}
	case "cron_trigger":
		content, _ := decodeJSON[IMessageCronTriggerContent](message.Data)
		return &IMessageCronTrigger{
			IMessage: IMessage[IMessageCronTriggerContent]{
				IMessageBase: newPositionedMessageBase(message, TMessageTypeCronTrigger, MessagePositionCenter),
				Content:      content,
			},
		}
	case "start", "finish", "thought", "info", "system", "acp_model_info", "codex_model_info", "acp_context_usage", "request_trace":
		return nil
	default:
		log.Printf("[TransformMessage] Unsupported message type %q. All non-standard message types should be pre-processed by respective AgentManagers.", message.Type)
		return nil
	}
}

func ComposeMessage(message TMessage, list []TMessage, messageHandler func(action MessageHandlerAction, message TMessage)) []TMessage {
	if messageHandler == nil {
		messageHandler = func(MessageHandlerAction, TMessage) {}
	}

	if message == nil {
		if list != nil {
			return list
		}
		return []TMessage{}
	}

	if len(list) == 0 {
		messageHandler(MessageHandlerActionInsert, message)
		return []TMessage{message}
	}

	updateMessage := func(index int, next TMessage, change bool) []TMessage {
		next.GetBase().ID = list[index].GetBase().ID
		updated := append([]TMessage(nil), list...)
		updated[index] = next
		if change {
			messageHandler(MessageHandlerActionUpdate, next)
		}
		return updated
	}

	pushMessage := func(next TMessage) []TMessage {
		updated := append(append([]TMessage(nil), list...), next)
		messageHandler(MessageHandlerActionInsert, next)
		return updated
	}

	switch incoming := message.(type) {
	case *IMessageToolGroup:
		if len(incoming.Content) == 0 {
			return list
		}

		remainingToolsMap := make(map[string]IMessageToolGroupItem, len(incoming.Content))
		toolOrder := make([]string, 0, len(incoming.Content))
		for _, tool := range incoming.Content {
			remainingToolsMap[tool.CallID] = tool
			toolOrder = append(toolOrder, tool.CallID)
		}

		updatedList := append([]TMessage(nil), list...)
		updatesToReport := make([]TMessage, 0)

		for index, existingMessage := range list {
			groupMessage, ok := existingMessage.(*IMessageToolGroup)
			if !ok || len(groupMessage.Content) == 0 {
				continue
			}

			didMergeIntoThisMessage := false
			newContent := make([]IMessageToolGroupItem, len(groupMessage.Content))
			for toolIndex, tool := range groupMessage.Content {
				newToolData, exists := remainingToolsMap[tool.CallID]
				if !exists {
					newContent[toolIndex] = tool
					continue
				}

				didMergeIntoThisMessage = true
				delete(remainingToolsMap, tool.CallID)
				newContent[toolIndex] = mergeToolGroupItem(tool, newToolData)
			}

			if !didMergeIntoThisMessage {
				continue
			}

			updatedMessage := &IMessageToolGroup{
				IMessage: IMessage[[]IMessageToolGroupItem]{
					IMessageBase: cloneMessageBase(groupMessage.GetBase()),
					Content:      newContent,
				},
			}
			updatedList[index] = updatedMessage
			updatesToReport = append(updatesToReport, updatedMessage)
		}

		didUpdateExisting := len(updatesToReport) > 0
		for _, updatedMessage := range updatesToReport {
			messageHandler(MessageHandlerActionUpdate, updatedMessage)
		}

		baseList := list
		if didUpdateExisting {
			baseList = updatedList
		}

		if len(remainingToolsMap) > 0 {
			newTools := make([]IMessageToolGroupItem, 0, len(remainingToolsMap))
			for _, callID := range toolOrder {
				tool, exists := remainingToolsMap[callID]
				if exists {
					newTools = append(newTools, tool)
				}
			}

			insertMessage := &IMessageToolGroup{
				IMessage: IMessage[[]IMessageToolGroupItem]{
					IMessageBase: cloneMessageBase(incoming.GetBase()),
					Content:      newTools,
				},
			}
			messageHandler(MessageHandlerActionInsert, insertMessage)
			return append(append([]TMessage(nil), baseList...), insertMessage)
		}

		if didUpdateExisting {
			return baseList
		}

		return list
	case *IMessageToolCall:
		for index, existingMessage := range list {
			toolCallMessage, ok := existingMessage.(*IMessageToolCall)
			if !ok || toolCallMessage.Content.CallID != incoming.Content.CallID {
				continue
			}

			updatedMessage := &IMessageToolCall{
				IMessage: IMessage[IMessageToolCallContent]{
					IMessageBase: cloneMessageBase(toolCallMessage.GetBase()),
					Content:      mergeToolCallContent(toolCallMessage.Content, incoming.Content),
				},
			}
			return updateMessage(index, updatedMessage, true)
		}

		return pushMessage(message)
	case *IMessageCodexToolCall:
		for index, existingMessage := range list {
			codexMessage, ok := existingMessage.(*IMessageCodexToolCall)
			if !ok || codexMessage.Content.ToolCallID != incoming.Content.ToolCallID {
				continue
			}

			updatedMessage := &IMessageCodexToolCall{
				IMessage: IMessage[CodexToolCallUpdate]{
					IMessageBase: cloneMessageBase(codexMessage.GetBase()),
					Content:      mergeCodexToolCallUpdate(codexMessage.Content, incoming.Content),
				},
			}
			return updateMessage(index, updatedMessage, true)
		}

		return pushMessage(message)
	case *IMessageAcpToolCall:
		for index, existingMessage := range list {
			acpMessage, ok := existingMessage.(*IMessageAcpToolCall)
			if !ok || acpMessage.Content.Update.ToolCallID != incoming.Content.Update.ToolCallID {
				continue
			}

			updatedMessage := &IMessageAcpToolCall{
				IMessage: IMessage[ToolCallUpdate]{
					IMessageBase: cloneMessageBase(acpMessage.GetBase()),
					Content:      mergeAcpToolCallUpdate(acpMessage.Content, incoming.Content),
				},
			}
			return updateMessage(index, updatedMessage, true)
		}

		return pushMessage(message)
	case *IMessagePlan:
		for index, existingMessage := range list {
			planMessage, ok := existingMessage.(*IMessagePlan)
			if !ok || planMessage.Content.SessionID != incoming.Content.SessionID {
				continue
			}

			updatedMessage := &IMessagePlan{
				IMessage: IMessage[IMessagePlanContent]{
					IMessageBase: cloneMessageBase(planMessage.GetBase()),
					Content:      mergePlanContent(planMessage.Content, incoming.Content),
				},
			}
			return updateMessage(index, updatedMessage, true)
		}

		return pushMessage(message)
	case *IMessageThinking:
		for index := len(list) - 1; index >= 0; index-- {
			thinkingMessage, ok := list[index].(*IMessageThinking)
			if !ok || !optionalStringEqual(thinkingMessage.GetBase().MsgID, incoming.GetBase().MsgID) {
				continue
			}

			merged := thinkingMessage.Content
			if incoming.Content.Status == ThinkingStatusDone {
				merged.Status = ThinkingStatusDone
				merged.Duration = cloneInt64Ptr(incoming.Content.Duration)
			} else {
				merged.Content = thinkingMessage.Content.Content + incoming.Content.Content
				if incoming.Content.Subject != nil {
					merged.Subject = cloneStringPtr(incoming.Content.Subject)
				}
			}

			updatedMessage := &IMessageThinking{
				IMessage: IMessage[IMessageThinkingContent]{
					IMessageBase: cloneMessageBase(thinkingMessage.GetBase()),
					Content:      merged,
				},
			}
			return updateMessage(index, updatedMessage, true)
		}

		return pushMessage(message)
	}

	last := list[len(list)-1]
	if last == nil || last.GetBase().Type != message.GetBase().Type || !optionalStringEqual(last.GetBase().MsgID, message.GetBase().MsgID) {
		return pushMessage(message)
	}

	finalMessage := message
	if incomingText, ok := message.(*IMessageText); ok {
		lastText, lastOk := last.(*IMessageText)
		if lastOk {
			mergedText := *incomingText
			mergedText.Content = incomingText.Content
			mergedText.Content.Content = lastText.Content.Content + incomingText.Content.Content
			finalMessage = &mergedText
		}
	}

	return updateMessage(len(list)-1, mergeTopLevelMessage(last, finalMessage), true)
}

func HandleImageGenerationWithWorkspace(message TMessage, workspace string) TMessage {
	textMessage, ok := message.(*IMessageText)
	if !ok {
		return message
	}

	processedMessage := *textMessage
	processedMessage.Content = textMessage.Content
	processedMessage.Content.Content = markdownImagePattern.ReplaceAllStringFunc(textMessage.Content.Content, func(match string) string {
		matches := markdownImagePattern.FindStringSubmatch(match)
		if len(matches) != 3 {
			return match
		}

		alt := matches[1]
		imagePath := matches[2]
		if isAbsoluteImagePath(imagePath) {
			return match
		}

		absolutePath := JoinPath(workspace, imagePath)
		return fmt.Sprintf("![%s](%s)", alt, encodeURIPath(absolutePath))
	})

	return &processedMessage
}

func mergeToolGroupItem(existing IMessageToolGroupItem, incoming IMessageToolGroupItem) IMessageToolGroupItem {
	merged := existing
	if incoming.CallID != "" {
		merged.CallID = incoming.CallID
	}
	if incoming.Description != "" {
		merged.Description = incoming.Description
	}
	if incoming.Name != "" {
		merged.Name = incoming.Name
	}
	merged.RenderOutputAsMarkdown = incoming.RenderOutputAsMarkdown
	if incoming.ResultDisplay != nil {
		merged.ResultDisplay = incoming.ResultDisplay
	}
	if incoming.Status != "" {
		merged.Status = incoming.Status
	}
	if incoming.ConfirmationDetails != nil {
		merged.ConfirmationDetails = incoming.ConfirmationDetails
	}
	return merged
}

func mergeToolCallContent(existing IMessageToolCallContent, incoming IMessageToolCallContent) IMessageToolCallContent {
	merged := existing
	if incoming.CallID != "" {
		merged.CallID = incoming.CallID
	}
	if incoming.Name != "" {
		merged.Name = incoming.Name
	}
	if incoming.Args != nil {
		merged.Args = incoming.Args
	}
	if incoming.Error != nil {
		merged.Error = cloneStringPtr(incoming.Error)
	}
	if incoming.Status != nil {
		merged.Status = cloneToolCallResultStatusPtr(incoming.Status)
	}
	return merged
}

func mergeCodexToolCallUpdate(existing CodexToolCallUpdate, incoming CodexToolCallUpdate) CodexToolCallUpdate {
	merged := existing
	if incoming.ToolCallID != "" {
		merged.ToolCallID = incoming.ToolCallID
	}
	if incoming.Status != "" {
		merged.Status = incoming.Status
	}
	if incoming.Title != nil {
		merged.Title = cloneStringPtr(incoming.Title)
	}
	if incoming.Kind != "" {
		merged.Kind = incoming.Kind
	}
	if incoming.Description != nil {
		merged.Description = cloneStringPtr(incoming.Description)
	}
	if incoming.Content != nil {
		merged.Content = incoming.Content
	}
	if incoming.StartTime != nil {
		merged.StartTime = cloneInt64Ptr(incoming.StartTime)
	}
	if incoming.EndTime != nil {
		merged.EndTime = cloneInt64Ptr(incoming.EndTime)
	}
	if incoming.Subtype != "" {
		merged.Subtype = incoming.Subtype
	}
	if incoming.Data != nil {
		merged.Data = incoming.Data
	}
	return merged
}

func mergeAcpToolCallUpdate(existing ToolCallUpdate, incoming ToolCallUpdate) ToolCallUpdate {
	merged := existing
	if incoming.SessionID != "" {
		merged.SessionID = incoming.SessionID
	}
	if incoming.Update.SessionUpdate != "" {
		merged.Update.SessionUpdate = incoming.Update.SessionUpdate
	}
	if incoming.Update.ToolCallID != "" {
		merged.Update.ToolCallID = incoming.Update.ToolCallID
	}
	if incoming.Update.Status != "" {
		merged.Update.Status = incoming.Update.Status
	}
	if incoming.Update.Title != "" {
		merged.Update.Title = incoming.Update.Title
	}
	if incoming.Update.Kind != "" {
		merged.Update.Kind = incoming.Update.Kind
	}
	if incoming.Update.RawInput != nil {
		merged.Update.RawInput = incoming.Update.RawInput
	}
	if incoming.Update.Content != nil {
		merged.Update.Content = incoming.Update.Content
	}
	if incoming.Update.Locations != nil {
		merged.Update.Locations = incoming.Update.Locations
	}
	return merged
}

func mergePlanContent(existing IMessagePlanContent, incoming IMessagePlanContent) IMessagePlanContent {
	merged := existing
	if incoming.SessionID != "" {
		merged.SessionID = incoming.SessionID
	}
	if incoming.Entries != nil {
		merged.Entries = incoming.Entries
	}
	return merged
}

func mergeTopLevelMessage(existing TMessage, incoming TMessage) TMessage {
	switch message := incoming.(type) {
	case *IMessageText:
		merged := *message
		merged.IMessageBase = mergeMessageBase(existing.GetBase(), message.GetBase())
		return &merged
	case *IMessageTips:
		merged := *message
		merged.IMessageBase = mergeMessageBase(existing.GetBase(), message.GetBase())
		return &merged
	case *IMessageToolCall:
		merged := *message
		merged.IMessageBase = mergeMessageBase(existing.GetBase(), message.GetBase())
		return &merged
	case *IMessageToolGroup:
		merged := *message
		merged.IMessageBase = mergeMessageBase(existing.GetBase(), message.GetBase())
		return &merged
	case *IMessageAgentStatus:
		merged := *message
		merged.IMessageBase = mergeMessageBase(existing.GetBase(), message.GetBase())
		return &merged
	case *IMessageAcpPermission:
		merged := *message
		merged.IMessageBase = mergeMessageBase(existing.GetBase(), message.GetBase())
		return &merged
	case *IMessageAcpToolCall:
		merged := *message
		merged.IMessageBase = mergeMessageBase(existing.GetBase(), message.GetBase())
		return &merged
	case *IMessageCodexPermission:
		merged := *message
		merged.IMessageBase = mergeMessageBase(existing.GetBase(), message.GetBase())
		return &merged
	case *IMessageCodexToolCall:
		merged := *message
		merged.IMessageBase = mergeMessageBase(existing.GetBase(), message.GetBase())
		return &merged
	case *IMessagePlan:
		merged := *message
		merged.IMessageBase = mergeMessageBase(existing.GetBase(), message.GetBase())
		return &merged
	case *IMessageThinking:
		merged := *message
		merged.IMessageBase = mergeMessageBase(existing.GetBase(), message.GetBase())
		return &merged
	case *IMessageAvailableCommands:
		merged := *message
		merged.IMessageBase = mergeMessageBase(existing.GetBase(), message.GetBase())
		return &merged
	case *IMessageSkillSuggest:
		merged := *message
		merged.IMessageBase = mergeMessageBase(existing.GetBase(), message.GetBase())
		return &merged
	case *IMessageCronTrigger:
		merged := *message
		merged.IMessageBase = mergeMessageBase(existing.GetBase(), message.GetBase())
		return &merged
	default:
		return incoming
	}
}

func newMessageBase(message IResponseMessage, messageType TMessageType) IMessageBase {
	return IMessageBase{
		ID:             nextChatLibUUID(),
		MsgID:          stringPtr(message.MsgID),
		ConversationID: message.ConversationID,
		Type:           messageType,
	}
}

func newPositionedMessageBase(message IResponseMessage, messageType TMessageType, position MessagePosition) IMessageBase {
	base := newMessageBase(message, messageType)
	base.Position = messagePositionPtr(position)
	return base
}

func decodeRichTextData(value any) (transformRichTextData, bool) {
	if !hasJSONField(value, "content") {
		return transformRichTextData{}, false
	}
	return decodeJSON[transformRichTextData](value)
}

func hasJSONField(value any, field string) bool {
	encoded, err := json.Marshal(value)
	if err != nil {
		return false
	}

	var object map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &object); err != nil {
		return false
	}

	_, exists := object[field]
	return exists
}

func decodeJSON[T any](value any) (T, bool) {
	var zero T
	if value == nil {
		return zero, false
	}

	encoded, err := json.Marshal(value)
	if err != nil {
		return zero, false
	}

	var decoded T
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return zero, false
	}

	return decoded, true
}

func stringFromAny(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	default:
		return fmt.Sprint(typed)
	}
}

func cloneMessageBase(base *IMessageBase) IMessageBase {
	if base == nil {
		return IMessageBase{}
	}

	return IMessageBase{
		ID:             base.ID,
		MsgID:          cloneStringPtr(base.MsgID),
		ConversationID: base.ConversationID,
		Type:           base.Type,
		CreatedAt:      cloneInt64Ptr(base.CreatedAt),
		Position:       cloneMessagePositionPtr(base.Position),
		Status:         cloneMessageStatusPtr(base.Status),
		Hidden:         cloneBoolPtr(base.Hidden),
	}
}

func mergeMessageBase(existing *IMessageBase, incoming *IMessageBase) IMessageBase {
	merged := cloneMessageBase(existing)
	if incoming == nil {
		return merged
	}

	if incoming.ID != "" {
		merged.ID = incoming.ID
	}
	if incoming.MsgID != nil {
		merged.MsgID = cloneStringPtr(incoming.MsgID)
	}
	if incoming.ConversationID != "" {
		merged.ConversationID = incoming.ConversationID
	}
	if incoming.Type != "" {
		merged.Type = incoming.Type
	}
	if incoming.CreatedAt != nil {
		merged.CreatedAt = cloneInt64Ptr(incoming.CreatedAt)
	}
	if incoming.Position != nil {
		merged.Position = cloneMessagePositionPtr(incoming.Position)
	}
	if incoming.Status != nil {
		merged.Status = cloneMessageStatusPtr(incoming.Status)
	}
	if incoming.Hidden != nil {
		merged.Hidden = cloneBoolPtr(incoming.Hidden)
	}

	return merged
}

func optionalStringEqual(left *string, right *string) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

func cloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneBoolPtr(value *bool) *bool {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneInt64Ptr(value *int64) *int64 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneMessagePositionPtr(value *MessagePosition) *MessagePosition {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneMessageStatusPtr(value *MessageStatus) *MessageStatus {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneToolCallResultStatusPtr(value *ToolCallResultStatus) *ToolCallResultStatus {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func stringPtr(value string) *string {
	return &value
}

func boolPtr(value bool) *bool {
	return &value
}

func messagePositionPtr(value MessagePosition) *MessagePosition {
	return &value
}

func isAbsoluteImagePath(imagePath string) bool {
	if strings.HasPrefix(imagePath, "http") ||
		strings.HasPrefix(imagePath, "data:") ||
		strings.HasPrefix(imagePath, "/") ||
		strings.HasPrefix(imagePath, "file:") ||
		strings.HasPrefix(imagePath, "\\") {
		return true
	}

	return len(imagePath) >= 2 && isASCIIAlpha(imagePath[0]) && imagePath[1] == ':'
}

func encodeURIPath(value string) string {
	encoded := (&url.URL{Path: value}).String()
	if strings.HasPrefix(encoded, "./") && len(value) >= 2 && isASCIIAlpha(value[0]) && value[1] == ':' {
		return encoded[2:]
	}
	return encoded
}

func isASCIIAlpha(char byte) bool {
	return ('a' <= char && char <= 'z') || ('A' <= char && char <= 'Z')
}

func nextChatLibUUID() string {
	if chatLibUUID == nil {
		return ""
	}

	return chatLibUUID()
}

var (
	_ TMessage = (*IMessageText)(nil)
	_ TMessage = (*IMessageTips)(nil)
	_ TMessage = (*IMessageToolCall)(nil)
	_ TMessage = (*IMessageToolGroup)(nil)
	_ TMessage = (*IMessageAgentStatus)(nil)
	_ TMessage = (*IMessageAcpPermission)(nil)
	_ TMessage = (*IMessageAcpToolCall)(nil)
	_ TMessage = (*IMessageCodexPermission)(nil)
	_ TMessage = (*IMessageCodexToolCall)(nil)
	_ TMessage = (*IMessagePlan)(nil)
	_ TMessage = (*IMessageThinking)(nil)
	_ TMessage = (*IMessageAvailableCommands)(nil)
	_ TMessage = (*IMessageSkillSuggest)(nil)
	_ TMessage = (*IMessageCronTrigger)(nil)
)
