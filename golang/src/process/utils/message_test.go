/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"testing"

	chat "ditto-golang/src/common/chat"
	"ditto-golang/src/process/services/database"
)

type testMessageCallReceiver struct {
	conversation database.TChatConversation
}

func (receiver *testMessageCallReceiver) CreateConversation(conversation database.TChatConversation) {
	receiver.conversation = conversation
}

func TestMessageCallMethodConvertsConvertibleArgs(t *testing.T) {
	receiver := &testMessageCallReceiver{}

	messageCallMethod(receiver, "CreateConversation", map[string]any{
		"id":   "conversation-1",
		"name": "Smoke Test",
	})

	if receiver.conversation == nil {
		t.Fatal("receiver.conversation is nil")
	}

	if got := receiver.conversation["id"]; got != "conversation-1" {
		t.Fatalf("receiver.conversation[id] = %#v, want %q", got, "conversation-1")
	}
}

func TestMessageToDatabaseMessage(t *testing.T) {
	msgID := "msg-1"
	createdAt := int64(123456789)
	position := chat.MessagePositionRight
	status := chat.MessageStatusPending
	hidden := true

	message := &chat.IMessageText{
		IMessage: chat.IMessage[chat.IMessageTextContent]{
			IMessageBase: chat.IMessageBase{
				ID:             "message-1",
				MsgID:          &msgID,
				ConversationID: "conversation-1",
				Type:           chat.TMessageTypeText,
				CreatedAt:      &createdAt,
				Position:       &position,
				Status:         &status,
				Hidden:         &hidden,
			},
			Content: chat.IMessageTextContent{
				Content: "hello from user",
			},
		},
	}

	converted := messageToDatabaseMessage(message)
	if converted == nil {
		t.Fatal("converted message is nil")
	}

	base := converted.GetBase()
	if base == nil {
		t.Fatal("converted base is nil")
	}

	if base.Type != database.TMessageType(chat.TMessageTypeText) {
		t.Fatalf("base.Type = %q, want %q", base.Type, database.TMessageType(chat.TMessageTypeText))
	}

	if base.Position == nil || *base.Position != database.MessagePosition(position) {
		t.Fatalf("base.Position = %#v, want %q", base.Position, database.MessagePosition(position))
	}

	if base.Status == nil || *base.Status != database.MessageStatus(status) {
		t.Fatalf("base.Status = %#v, want %q", base.Status, database.MessageStatus(status))
	}

	if base.Hidden == nil || !*base.Hidden {
		t.Fatalf("base.Hidden = %#v, want true", base.Hidden)
	}

	content, ok := converted.GetContentAny().(chat.IMessageTextContent)
	if !ok {
		t.Fatalf("content type = %T, want %T", converted.GetContentAny(), chat.IMessageTextContent{})
	}

	if content.Content != "hello from user" {
		t.Fatalf("content.Content = %q, want %q", content.Content, "hello from user")
	}
}

func TestMessageAsTMessageSliceConvertsDatabaseMessages(t *testing.T) {
	msgID := "msg-2"
	createdAt := int64(222)
	position := database.MessagePosition(chat.MessagePositionRight)
	status := database.MessageStatus(chat.MessageStatusFinish)
	hidden := true

	messages := []database.TMessage{
		&database.IMessage[any]{
			IMessageBase: database.IMessageBase{
				ID:             "message-2",
				MsgID:          &msgID,
				ConversationID: "conversation-2",
				Type:           database.TMessageType(chat.TMessageTypeText),
				CreatedAt:      &createdAt,
				Position:       &position,
				Status:         &status,
				Hidden:         &hidden,
			},
			Content: map[string]any{
				"content": "persisted text",
			},
		},
	}

	converted := messageAsTMessageSlice(messages)
	if len(converted) != 1 {
		t.Fatalf("len(converted) = %d, want 1", len(converted))
	}

	textMessage, ok := converted[0].(*chat.IMessageText)
	if !ok {
		t.Fatalf("converted[0] type = %T, want %T", converted[0], &chat.IMessageText{})
	}

	if textMessage.Content.Content != "persisted text" {
		t.Fatalf("textMessage.Content.Content = %q, want %q", textMessage.Content.Content, "persisted text")
	}

	base := textMessage.GetBase()
	if base == nil {
		t.Fatal("converted base is nil")
	}

	if base.Position == nil || *base.Position != chat.MessagePositionRight {
		t.Fatalf("base.Position = %#v, want %q", base.Position, chat.MessagePositionRight)
	}

	if base.Hidden == nil || !*base.Hidden {
		t.Fatalf("base.Hidden = %#v, want true", base.Hidden)
	}
}
