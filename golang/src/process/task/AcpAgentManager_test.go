/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import (
	"fmt"
	"testing"

	commonadapter "ditto-golang/src/common/adapter"
	commonchat "ditto-golang/src/common/chat"
	types "ditto-golang/src/common/types"
)

type acpAgentManagerTestBridgeRuntime struct {
	emitted []acpAgentManagerTestEmittedEvent
}

type acpAgentManagerTestEmittedEvent struct {
	name    string
	payload any
}

func (runtime *acpAgentManagerTestBridgeRuntime) InvokeProvider(name string, request any) (any, error) {
	return nil, fmt.Errorf("provider %s is not implemented in test runtime", name)
}

func (runtime *acpAgentManagerTestBridgeRuntime) RegisterProvider(name string, handler func(request any) (any, error)) {
	_, _ = name, handler
}

func (runtime *acpAgentManagerTestBridgeRuntime) Emit(name string, payload any) error {
	runtime.emitted = append(runtime.emitted, acpAgentManagerTestEmittedEvent{
		name:    name,
		payload: payload,
	})
	return nil
}

func (runtime *acpAgentManagerTestBridgeRuntime) Subscribe(name string, handler func(payload any)) (commonadapter.EmitterUnsubscribe, error) {
	_, _ = name, handler
	return nil, nil
}

func (runtime *acpAgentManagerTestBridgeRuntime) Unsubscribe(name string, handler any) error {
	_, _ = name, handler
	return nil
}

func TestAcpAgentManagerBuildOutgoingUserMessage(t *testing.T) {
	manager := NewAcpAgentManager(AcpAgentManagerData{
		ConversationID: "conversation-1",
		Backend:        types.AcpBackendCodex,
	})

	message := manager.buildOutgoingUserMessage(AcpAgentManagerSendMessageInput{
		Content: "hello from test",
		MsgID:   "msg-1",
	})

	textMessage, ok := message.(*commonchat.IMessageText)
	if !ok {
		t.Fatalf("message type = %T, want *commonchat.IMessageText", message)
	}

	base := textMessage.GetBase()
	if base == nil {
		t.Fatal("expected message base to be non-nil")
	}
	if base.ID != "msg-1" {
		t.Fatalf("base.ID = %q, want msg-1", base.ID)
	}
	if base.MsgID == nil || *base.MsgID != "msg-1" {
		t.Fatalf("base.MsgID = %v, want msg-1", base.MsgID)
	}
	if base.ConversationID != "conversation-1" {
		t.Fatalf("base.ConversationID = %q, want conversation-1", base.ConversationID)
	}
	if base.Type != commonchat.TMessageTypeText {
		t.Fatalf("base.Type = %q, want %q", base.Type, commonchat.TMessageTypeText)
	}
	if base.Position == nil || *base.Position != commonchat.MessagePositionRight {
		t.Fatalf("base.Position = %v, want %q", base.Position, commonchat.MessagePositionRight)
	}
	if base.CreatedAt == nil || *base.CreatedAt <= 0 {
		t.Fatalf("base.CreatedAt = %v, want positive timestamp", base.CreatedAt)
	}
	if textMessage.Content.Content != "hello from test" {
		t.Fatalf("textMessage.Content.Content = %q, want hello from test", textMessage.Content.Content)
	}
}

func TestAcpAgentManagerBuildOutgoingUserResponseMessage(t *testing.T) {
	manager := NewAcpAgentManager(AcpAgentManagerData{
		ConversationID: "conversation-2",
		Backend:        types.AcpBackendCodex,
	})

	message := manager.buildOutgoingUserResponseMessage(AcpAgentManagerSendMessageInput{
		Content: "emit me",
		MsgID:   "msg-2",
		Hidden:  true,
	})

	if message.Type != acpManagerUserContentType {
		t.Fatalf("message.Type = %q, want %q", message.Type, acpManagerUserContentType)
	}
	if message.ConversationID != "conversation-2" {
		t.Fatalf("message.ConversationID = %q, want conversation-2", message.ConversationID)
	}
	if message.MsgID != "msg-2" {
		t.Fatalf("message.MsgID = %q, want msg-2", message.MsgID)
	}
	if !message.Hidden {
		t.Fatalf("message.Hidden = %v, want true", message.Hidden)
	}

	payload, ok := message.Data.(map[string]any)
	if !ok {
		t.Fatalf("message.Data type = %T, want map[string]any", message.Data)
	}
	if payload["content"] != "emit me" {
		t.Fatalf("payload[content] = %v, want emit me", payload["content"])
	}
}

func TestAcpAgentManagerHandleSendFailureEmitsErrorAndFinish(t *testing.T) {
	runtime := &acpAgentManagerTestBridgeRuntime{}
	commonadapter.RegisterIPCBridgeRuntime(runtime)
	t.Cleanup(func() {
		commonadapter.RegisterIPCBridgeRuntime(nil)
	})

	manager := NewAcpAgentManager(AcpAgentManagerData{
		ConversationID: "conversation-error",
		Backend:        types.AcpBackendCodex,
	})

	result := manager.handleSendFailure(fmt.Errorf("init failed"), "msg-error")
	if result.Success {
		t.Fatalf("result.Success = %v, want false", result.Success)
	}
	if result.Msg != "init failed" {
		t.Fatalf("result.Msg = %q, want init failed", result.Msg)
	}
	if result.Message != "init failed" {
		t.Fatalf("result.Message = %q, want init failed", result.Message)
	}

	if len(runtime.emitted) != 2 {
		t.Fatalf("len(runtime.emitted) = %d, want 2", len(runtime.emitted))
	}

	if runtime.emitted[0].name != "chat.response.stream" {
		t.Fatalf("runtime.emitted[0].name = %q, want chat.response.stream", runtime.emitted[0].name)
	}
	errorPayload, ok := runtime.emitted[0].payload.(commonadapter.IResponseMessage)
	if !ok {
		t.Fatalf("runtime.emitted[0].payload type = %T, want commonadapter.IResponseMessage", runtime.emitted[0].payload)
	}
	if errorPayload.Type != acpManagerErrorType {
		t.Fatalf("errorPayload.Type = %q, want %q", errorPayload.Type, acpManagerErrorType)
	}
	if errorPayload.ConversationID != "conversation-error" {
		t.Fatalf("errorPayload.ConversationID = %q, want conversation-error", errorPayload.ConversationID)
	}
	if errorPayload.MsgID != "msg-error" {
		t.Fatalf("errorPayload.MsgID = %q, want msg-error", errorPayload.MsgID)
	}
	if errorPayload.Data != "init failed" {
		t.Fatalf("errorPayload.Data = %#v, want init failed", errorPayload.Data)
	}

	finishPayload, ok := runtime.emitted[1].payload.(commonadapter.IResponseMessage)
	if !ok {
		t.Fatalf("runtime.emitted[1].payload type = %T, want commonadapter.IResponseMessage", runtime.emitted[1].payload)
	}
	if finishPayload.Type != acpManagerFinishType {
		t.Fatalf("finishPayload.Type = %q, want %q", finishPayload.Type, acpManagerFinishType)
	}
	if finishPayload.ConversationID != "conversation-error" {
		t.Fatalf("finishPayload.ConversationID = %q, want conversation-error", finishPayload.ConversationID)
	}
	if finishPayload.MsgID == "" {
		t.Fatal("finishPayload.MsgID is empty")
	}
}

func TestAcpAgentManagerBuildBufferedAssistantMessage(t *testing.T) {
	manager := NewAcpAgentManager(AcpAgentManagerData{
		ConversationID: "conversation-assistant",
		Backend:        types.AcpBackendCodex,
	})

	message := manager.buildBufferedAssistantMessage(AcpManagerTextMessage{
		ID:             "assistant-1",
		MsgID:          "assistant-1",
		Type:           "text",
		Position:       "left",
		ConversationID: "conversation-assistant",
		Content:        "OK",
		CreatedAt:      123456,
	})

	textMessage, ok := message.(*commonchat.IMessageText)
	if !ok {
		t.Fatalf("message type = %T, want *commonchat.IMessageText", message)
	}

	base := textMessage.GetBase()
	if base == nil {
		t.Fatal("expected message base to be non-nil")
	}
	if base.ID != "assistant-1" {
		t.Fatalf("base.ID = %q, want assistant-1", base.ID)
	}
	if base.MsgID == nil || *base.MsgID != "assistant-1" {
		t.Fatalf("base.MsgID = %v, want assistant-1", base.MsgID)
	}
	if base.Position == nil || *base.Position != commonchat.MessagePositionLeft {
		t.Fatalf("base.Position = %v, want %q", base.Position, commonchat.MessagePositionLeft)
	}
	if base.CreatedAt == nil || *base.CreatedAt != 123456 {
		t.Fatalf("base.CreatedAt = %v, want 123456", base.CreatedAt)
	}
	if textMessage.Content.Content != "OK" {
		t.Fatalf("textMessage.Content.Content = %q, want OK", textMessage.Content.Content)
	}
}
