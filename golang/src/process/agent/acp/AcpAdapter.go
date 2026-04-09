/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package acp

import (
	"crypto/rand"
	"fmt"
	"log"
	"sync"
	"time"

	types "ditto-golang/src/common/types"
)

const acpToolCallCleanupDelay = time.Minute

// TODO(refactor-go): Replace this file-local message layer with the concrete Go
// mirror of src/common/chat/chatLib.ts once golang/src/common/chat/chatLib.go is
// implemented. These placeholders are intentionally limited to what
// AcpAdapter.go needs for a 1:1 refactor of the current TS file.
type AcpAdapterMessage interface {
	isAcpAdapterMessage()
}

type acpAdapterMessageBase struct {
	ID             string `json:"id"`
	MsgID          string `json:"msg_id,omitempty"`
	ConversationID string `json:"conversation_id"`
	CreatedAt      int64  `json:"createdAt"`
	Position       string `json:"position"`
}

type AcpAdapterTextContent struct {
	Content string `json:"content"`
}

type AcpAdapterTipsContent struct {
	Content string `json:"content"`
	Type    string `json:"type"`
}

type AcpAdapterPlanContent struct {
	SessionID string            `json:"sessionId"`
	Entries   []types.PlanEntry `json:"entries"`
}

// TODO(refactor-go): Replace with IMessageText from the shared chat model.
type AcpAdapterTextMessage struct {
	acpAdapterMessageBase
	Type    types.MessageType     `json:"type"`
	Content AcpAdapterTextContent `json:"content"`
}

// TODO(refactor-go): Replace with the concrete tips message type from the
// shared chat model.
type AcpAdapterTipsMessage struct {
	acpAdapterMessageBase
	Type    types.MessageType     `json:"type"`
	Content AcpAdapterTipsContent `json:"content"`
}

// TODO(refactor-go): Replace with IMessageAcpToolCall from the shared chat
// model.
type AcpAdapterToolCallMessage struct {
	acpAdapterMessageBase
	Type    types.MessageType    `json:"type"`
	Content types.ToolCallUpdate `json:"content"`
}

// TODO(refactor-go): Replace with IMessagePlan from the shared chat model.
type AcpAdapterPlanMessage struct {
	acpAdapterMessageBase
	Type    types.MessageType     `json:"type"`
	Content AcpAdapterPlanContent `json:"content"`
}

func (AcpAdapterTextMessage) isAcpAdapterMessage()     {}
func (AcpAdapterTipsMessage) isAcpAdapterMessage()     {}
func (AcpAdapterToolCallMessage) isAcpAdapterMessage() {}
func (AcpAdapterPlanMessage) isAcpAdapterMessage()     {}

// AcpAdapter converts ACP session updates into the local chat message shape.
type AcpAdapter struct {
	mu               sync.Mutex
	conversationID   string
	backend          types.AcpBackend
	activeToolCalls  map[string]AcpAdapterToolCallMessage
	currentMessageID *string
	currentPlanMsgID *string
}

func NewAcpAdapter(conversationID string, backend types.AcpBackend) *AcpAdapter {
	currentMessageID := newAdapterUUID()

	return &AcpAdapter{
		conversationID:   conversationID,
		backend:          backend,
		activeToolCalls:  make(map[string]AcpAdapterToolCallMessage),
		currentMessageID: &currentMessageID,
	}
}

// ResetMessageTracking resets the accumulated streaming message id for a new AI response.
func (a *AcpAdapter) ResetMessageTracking() {
	a.mu.Lock()
	defer a.mu.Unlock()

	nextID := newAdapterUUID()
	a.currentMessageID = &nextID
}

// ResetPlanTracking resets the stable plan message id for a new turn.
func (a *AcpAdapter) ResetPlanTracking() {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.currentPlanMsgID = nil
}

// GetCurrentMessageID returns the stable message id used to accumulate text chunks.
func (a *AcpAdapter) GetCurrentMessageID() string {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.currentMessageID == nil || *a.currentMessageID == "" {
		nextID := newAdapterUUID()
		a.currentMessageID = &nextID
	}

	return *a.currentMessageID
}

// ConvertSessionUpdate converts an ACP session update to zero or more local chat messages.
func (a *AcpAdapter) ConvertSessionUpdate(sessionUpdate types.AcpSessionUpdate) []AcpAdapterMessage {
	messages := make([]AcpAdapterMessage, 0, 1)

	switch update := sessionUpdate.(type) {
	case types.AgentMessageChunkUpdate:
		if !isZeroAcpChunkContent(update.Update.Content) {
			message := a.convertSessionUpdateChunk(update.Update)
			if message != nil {
				messages = append(messages, message)
			}
		}
	case *types.AgentMessageChunkUpdate:
		if update != nil && !isZeroAcpChunkContent(update.Update.Content) {
			message := a.convertSessionUpdateChunk(update.Update)
			if message != nil {
				messages = append(messages, message)
			}
		}
	case types.AgentThoughtChunkUpdate:
		a.ResetMessageTracking()
		if update.Update.Content.Text != "" {
			message := a.convertThoughtChunk(update.Update)
			if message != nil {
				messages = append(messages, message)
			}
		}
	case *types.AgentThoughtChunkUpdate:
		a.ResetMessageTracking()
		if update != nil && update.Update.Content.Text != "" {
			message := a.convertThoughtChunk(update.Update)
			if message != nil {
				messages = append(messages, message)
			}
		}
	case types.ToolCallUpdate:
		message := a.createOrUpdateAcpToolCall(update)
		if message != nil {
			messages = append(messages, message)
		}
	case *types.ToolCallUpdate:
		if update != nil {
			message := a.createOrUpdateAcpToolCall(*update)
			if message != nil {
				messages = append(messages, message)
			}
		}
	case types.ToolCallUpdateStatus:
		message := a.updateAcpToolCall(update)
		if message != nil {
			messages = append(messages, message)
		}
	case *types.ToolCallUpdateStatus:
		if update != nil {
			message := a.updateAcpToolCall(*update)
			if message != nil {
				messages = append(messages, message)
			}
		}
	case types.PlanUpdate:
		message := a.convertPlanUpdate(update)
		if message != nil {
			messages = append(messages, message)
		}
	case *types.PlanUpdate:
		if update != nil {
			message := a.convertPlanUpdate(*update)
			if message != nil {
				messages = append(messages, message)
			}
		}
	case types.ConfigOptionsUpdatePayload, *types.ConfigOptionsUpdatePayload:
	case types.UsageUpdatePayload, *types.UsageUpdatePayload:
	case types.AvailableCommandsUpdate, *types.AvailableCommandsUpdate:
	case types.UserMessageChunkUpdate, *types.UserMessageChunkUpdate:
	default:
		log.Printf("Unknown session update type: %T", sessionUpdate)
	}

	return messages
}

func (a *AcpAdapter) convertSessionUpdateChunk(update types.AgentMessageChunkPayload) AcpAdapterMessage {
	msgID := a.GetCurrentMessageID()
	text := a.extractTextFromAgentMessageChunk(update)
	if text == nil {
		return nil
	}

	return AcpAdapterTextMessage{
		acpAdapterMessageBase: acpAdapterMessageBase{
			ID:             newAdapterUUID(),
			MsgID:          msgID,
			ConversationID: a.conversationID,
			CreatedAt:      time.Now().UnixMilli(),
			Position:       "left",
		},
		Type: types.MessageTypeText,
		Content: AcpAdapterTextContent{
			Content: *text,
		},
	}
}

func (a *AcpAdapter) extractTextFromAgentMessageChunk(update types.AgentMessageChunkPayload) *string {
	content := update.Content
	if isZeroAcpChunkContent(content) {
		log.Printf("[AcpAdapter] Dropped agent_message_chunk: missing content payload")
		return nil
	}

	if content.Type == types.AcpMessageContentTypeText {
		text := content.Text
		return &text
	}

	log.Printf("[AcpAdapter] Dropped non-text chunk: content.type=%s", content.Type)
	return nil
}

func (a *AcpAdapter) convertThoughtChunk(update types.AgentThoughtChunkPayload) AcpAdapterMessage {
	if update.Content.Text == "" {
		return nil
	}

	return AcpAdapterTipsMessage{
		acpAdapterMessageBase: acpAdapterMessageBase{
			ID:             newAdapterUUID(),
			ConversationID: a.conversationID,
			CreatedAt:      time.Now().UnixMilli(),
			Position:       "center",
		},
		Type: types.MessageTypeTips,
		Content: AcpAdapterTipsContent{
			Content: update.Content.Text,
			Type:    "warning",
		},
	}
}

func (a *AcpAdapter) createOrUpdateAcpToolCall(update types.ToolCallUpdate) AcpAdapterMessage {
	toolCallID := update.Update.ToolCallID
	message := AcpAdapterToolCallMessage{
		acpAdapterMessageBase: acpAdapterMessageBase{
			ID:             newAdapterUUID(),
			MsgID:          toolCallID,
			ConversationID: a.conversationID,
			CreatedAt:      time.Now().UnixMilli(),
			Position:       "left",
		},
		Type:    types.MessageTypeAcpToolCall,
		Content: update,
	}

	a.mu.Lock()
	a.activeToolCalls[toolCallID] = message
	a.mu.Unlock()

	return message
}

func (a *AcpAdapter) updateAcpToolCall(update types.ToolCallUpdateStatus) AcpAdapterMessage {
	toolCallData := update.Update
	toolCallID := toolCallData.ToolCallID

	a.mu.Lock()
	existingMessage, exists := a.activeToolCalls[toolCallID]
	if !exists {
		a.mu.Unlock()
		log.Printf("No existing tool call found for ID: %s", toolCallID)
		return nil
	}

	updatedContent := existingMessage.Content
	updatedContent.Update.Status = toolCallData.Status
	if toolCallData.Content != nil {
		updatedContent.Update.Content = convertToolCallStatusContentItems(toolCallData.Content)
	}
	if toolCallData.RawInput != nil {
		updatedContent.Update.RawInput = toolCallData.RawInput
	}

	updatedMessage := existingMessage
	updatedMessage.MsgID = toolCallID
	updatedMessage.Content = updatedContent
	updatedMessage.CreatedAt = time.Now().UnixMilli()
	a.activeToolCalls[toolCallID] = updatedMessage
	a.mu.Unlock()

	if toolCallData.Status == types.ToolCallStatusCompleted || toolCallData.Status == types.ToolCallStatusFailed {
		time.AfterFunc(acpToolCallCleanupDelay, func() {
			a.mu.Lock()
			delete(a.activeToolCalls, toolCallID)
			a.mu.Unlock()
		})
	}

	return updatedMessage
}

func (a *AcpAdapter) convertPlanUpdate(update types.PlanUpdate) AcpAdapterMessage {
	planData := update.Update
	if len(planData.Entries) == 0 {
		return nil
	}

	planMessageID := a.getOrCreatePlanMessageID()

	return AcpAdapterPlanMessage{
		acpAdapterMessageBase: acpAdapterMessageBase{
			ID:             planMessageID,
			MsgID:          planMessageID,
			ConversationID: a.conversationID,
			CreatedAt:      time.Now().UnixMilli(),
			Position:       "left",
		},
		Type: types.MessageTypePlan,
		Content: AcpAdapterPlanContent{
			SessionID: update.SessionID,
			Entries:   planData.Entries,
		},
	}
}

func (a *AcpAdapter) getOrCreatePlanMessageID() string {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.currentPlanMsgID == nil || *a.currentPlanMsgID == "" {
		nextID := newAdapterUUID()
		a.currentPlanMsgID = &nextID
	}

	return *a.currentPlanMsgID
}

func convertToolCallStatusContentItems(items []types.ToolCallUpdateStatusContentItem) []types.ToolCallContentItem {
	content := make([]types.ToolCallContentItem, 0, len(items))
	for _, item := range items {
		textContent := item.Content
		content = append(content, types.ToolCallContentItem{
			Type: item.Type,
			Content: &types.ToolCallContentText{
				Type: textContent.Type,
				Text: textContent.Text,
			},
		})
	}

	return content
}

func isZeroAcpChunkContent(content types.AcpChunkContent) bool {
	return content.Type == "" &&
		content.Text == "" &&
		content.Data == "" &&
		content.MIMEType == "" &&
		content.URI == ""
}

func newAdapterUUID() string {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return fmt.Sprintf("acp-%d", time.Now().UnixNano())
	}

	buffer[6] = (buffer[6] & 0x0f) | 0x40
	buffer[8] = (buffer[8] & 0x3f) | 0x80

	return fmt.Sprintf(
		"%x-%x-%x-%x-%x",
		buffer[0:4],
		buffer[4:6],
		buffer[6:8],
		buffer[8:10],
		buffer[10:16],
	)
}
