/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package database

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"time"
)

// TODO(refactor-go): Replace the local placeholder types below with direct
// references to the migrated shared config/storage Go mirrors once the
// external package graph no longer depends on package-incomplete placeholder
// files.
//
// They remain local in this file so the current task can keep single-file
// compilation isolated from unrelated empty placeholder files elsewhere in the
// repository while preserving the open-ended TS payload shapes 1:1.
type ConversationSource string
type TProviderWithModel map[string]any
type TChatConversation map[string]any
type IConfigStorageRefer map[string]any

// TODO(refactor-go): Replace the local message placeholders below with direct
// imports from golang/src/common/chat/chatLib.go once the common/chat package
// stops depending on package-incomplete placeholder files in sibling packages.
// This file only keeps the message fields and interface surface it directly
// reads and writes.
type TMessageType string

type MessagePosition string

type MessageStatus string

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

// IUser mirrors the database-only user account type.
type IUser struct {
	ID           string  `json:"id"`
	Username     string  `json:"username"`
	Email        *string `json:"email,omitempty"`
	PasswordHash string  `json:"password_hash"`
	AvatarPath   *string `json:"avatar_path,omitempty"`
	JWTSecret    *string `json:"jwt_secret,omitempty"`
	CreatedAt    int64   `json:"created_at"`
	UpdatedAt    int64   `json:"updated_at"`
	LastLogin    *int64  `json:"last_login,omitempty"`
}

// IQueryResult mirrors the generic database query result wrapper.
type IQueryResult[T any] struct {
	Success bool    `json:"success"`
	Data    *T      `json:"data,omitempty"`
	Error   *string `json:"error,omitempty"`
}

// IPaginatedResult mirrors the generic paginated query result.
type IPaginatedResult[T any] struct {
	Data     []T  `json:"data"`
	Total    int  `json:"total"`
	Page     int  `json:"page"`
	PageSize int  `json:"pageSize"`
	HasMore  bool `json:"hasMore"`
}

// IConversationRow mirrors the serialized database row for a conversation.
type IConversationRow struct {
	ID            string              `json:"id"`
	UserID        string              `json:"user_id"`
	Name          string              `json:"name"`
	Type          string              `json:"type"`
	Extra         string              `json:"extra"`
	Model         *string             `json:"model,omitempty"`
	Status        *string             `json:"status,omitempty"`
	Source        *ConversationSource `json:"source,omitempty"`
	ChannelChatID *string             `json:"channel_chat_id,omitempty"`
	CreatedAt     int64               `json:"created_at"`
	UpdatedAt     int64               `json:"updated_at"`
}

// IMessageRow mirrors the serialized database row for a message.
type IMessageRow struct {
	ID             string           `json:"id"`
	ConversationID string           `json:"conversation_id"`
	MsgID          *string          `json:"msg_id,omitempty"`
	Type           TMessageType     `json:"type"`
	Content        string           `json:"content"`
	Position       *MessagePosition `json:"position,omitempty"`
	Status         *MessageStatus   `json:"status,omitempty"`
	Hidden         *int             `json:"hidden,omitempty"`
	CreatedAt      int64            `json:"created_at"`
}

// IConfigRow mirrors the serialized key-value config row.
type IConfigRow struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	UpdatedAt int64  `json:"updated_at"`
}

// ConversationToRow converts a chat conversation payload to its database row.
func ConversationToRow(conversation TChatConversation, userID string) (IConversationRow, error) {
	id, err := requiredStringField(conversation, "id")
	if err != nil {
		return IConversationRow{}, err
	}

	name, err := requiredStringField(conversation, "name")
	if err != nil {
		return IConversationRow{}, err
	}

	conversationType, err := requiredStringField(conversation, "type")
	if err != nil {
		return IConversationRow{}, err
	}

	extraValue, ok := conversation["extra"]
	if !ok {
		return IConversationRow{}, fmt.Errorf("conversation.extra is required")
	}

	extraJSON, err := encodeJSON(extraValue)
	if err != nil {
		return IConversationRow{}, fmt.Errorf("marshal conversation.extra: %w", err)
	}

	createdAt, err := requiredInt64Field(conversation, "createTime")
	if err != nil {
		return IConversationRow{}, err
	}

	updatedAt, err := requiredInt64Field(conversation, "modifyTime")
	if err != nil {
		return IConversationRow{}, err
	}

	status, err := optionalStringField(conversation, "status")
	if err != nil {
		return IConversationRow{}, err
	}

	source, err := optionalConversationSourceField(conversation, "source")
	if err != nil {
		return IConversationRow{}, err
	}

	channelChatID, err := optionalStringField(conversation, "channelChatId")
	if err != nil {
		return IConversationRow{}, err
	}

	row := IConversationRow{
		ID:            id,
		UserID:        userID,
		Name:          name,
		Type:          conversationType,
		Extra:         extraJSON,
		Status:        status,
		Source:        source,
		ChannelChatID: channelChatID,
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
	}

	if modelValue, exists := conversation["model"]; exists {
		modelJSON, marshalErr := encodeJSON(modelValue)
		if marshalErr != nil {
			return IConversationRow{}, fmt.Errorf("marshal conversation.model: %w", marshalErr)
		}
		row.Model = ptr(modelJSON)
	}

	return row, nil
}

// RowToConversation converts a database row back to a chat conversation payload.
func RowToConversation(row IConversationRow) (TChatConversation, error) {
	base := TChatConversation{
		"id":            row.ID,
		"name":          row.Name,
		"desc":          nil,
		"createTime":    row.CreatedAt,
		"modifyTime":    row.UpdatedAt,
		"status":        optionalValue(row.Status),
		"source":        optionalValue(row.Source),
		"channelChatId": optionalValue(row.ChannelChatID),
	}

	if row.Type == "gemini" && row.Model != nil && *row.Model != "" {
		extra, err := decodeJSON[any](row.Extra)
		if err != nil {
			return nil, fmt.Errorf("unmarshal conversation.extra: %w", err)
		}

		model, err := decodeJSON[TProviderWithModel](*row.Model)
		if err != nil {
			return nil, fmt.Errorf("unmarshal conversation.model: %w", err)
		}

		base["type"] = "gemini"
		base["extra"] = extra
		base["model"] = model
		return base, nil
	}

	if row.Type == "acp" {
		extra, err := decodeJSON[any](row.Extra)
		if err != nil {
			return nil, fmt.Errorf("unmarshal conversation.extra: %w", err)
		}

		base["type"] = "acp"
		base["extra"] = extra
		return base, nil
	}

	if row.Type == "codex" {
		extra, err := decodeJSON[any](row.Extra)
		if err != nil {
			return nil, fmt.Errorf("unmarshal conversation.extra: %w", err)
		}

		base["type"] = "codex"
		base["extra"] = extra
		return base, nil
	}

	if row.Type == "openclaw-gateway" {
		extra, err := decodeJSON[any](row.Extra)
		if err != nil {
			return nil, fmt.Errorf("unmarshal conversation.extra: %w", err)
		}

		base["type"] = "openclaw-gateway"
		base["extra"] = extra
		return base, nil
	}

	if row.Type == "nanobot" {
		extra, err := decodeJSON[any](row.Extra)
		if err != nil {
			return nil, fmt.Errorf("unmarshal conversation.extra: %w", err)
		}

		base["type"] = "nanobot"
		base["extra"] = extra
		return base, nil
	}

	if row.Type == "aionrs" && row.Model != nil && *row.Model != "" {
		extra, err := decodeJSON[any](row.Extra)
		if err != nil {
			return nil, fmt.Errorf("unmarshal conversation.extra: %w", err)
		}

		model, err := decodeJSON[TProviderWithModel](*row.Model)
		if err != nil {
			return nil, fmt.Errorf("unmarshal conversation.model: %w", err)
		}

		base["type"] = "aionrs"
		base["extra"] = extra
		base["model"] = model
		return base, nil
	}

	if row.Type == "remote" {
		extra, err := decodeJSON[any](row.Extra)
		if err != nil {
			return nil, fmt.Errorf("unmarshal conversation.extra: %w", err)
		}

		base["type"] = "remote"
		base["extra"] = extra
		return base, nil
	}

	return nil, fmt.Errorf("unknown conversation type: %s", row.Type)
}

// MessageToRow converts a message payload to its database row.
func MessageToRow(message TMessage) (IMessageRow, error) {
	if message == nil {
		return IMessageRow{}, fmt.Errorf("message is required")
	}

	base := message.GetBase()
	if base == nil {
		return IMessageRow{}, fmt.Errorf("message base is required")
	}

	contentJSON, err := encodeJSON(message.GetContentAny())
	if err != nil {
		return IMessageRow{}, fmt.Errorf("marshal message.content: %w", err)
	}

	hidden := 0
	if base.Hidden != nil && *base.Hidden {
		hidden = 1
	}

	createdAt := time.Now().UnixMilli()
	if base.CreatedAt != nil {
		createdAt = *base.CreatedAt
	}

	return IMessageRow{
		ID:             base.ID,
		ConversationID: base.ConversationID,
		MsgID:          clonePtr(base.MsgID),
		Type:           base.Type,
		Content:        contentJSON,
		Position:       clonePtr(base.Position),
		Status:         clonePtr(base.Status),
		Hidden:         ptr(hidden),
		CreatedAt:      createdAt,
	}, nil
}

// RowToMessage converts a database row back to a generic chat message payload.
func RowToMessage(row IMessageRow) (TMessage, error) {
	content, err := decodeJSON[any](row.Content)
	if err != nil {
		return nil, fmt.Errorf("unmarshal message.content: %w", err)
	}

	return &IMessage[any]{
		IMessageBase: IMessageBase{
			ID:             row.ID,
			MsgID:          clonePtr(row.MsgID),
			ConversationID: row.ConversationID,
			Type:           row.Type,
			CreatedAt:      ptr(row.CreatedAt),
			Position:       clonePtr(row.Position),
			Status:         clonePtr(row.Status),
			Hidden:         hiddenBool(row.Hidden),
		},
		Content: content,
	}, nil
}

func encodeJSON(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}

	return string(encoded), nil
}

func decodeJSON[T any](value string) (T, error) {
	var decoded T
	if err := json.Unmarshal([]byte(value), &decoded); err != nil {
		return decoded, err
	}
	return decoded, nil
}

func requiredStringField(object map[string]any, key string) (string, error) {
	value, ok := object[key]
	if !ok {
		return "", fmt.Errorf("conversation.%s is required", key)
	}

	switch typed := value.(type) {
	case string:
		return typed, nil
	default:
		return "", fmt.Errorf("conversation.%s must be a string", key)
	}
}

func requiredInt64Field(object map[string]any, key string) (int64, error) {
	value, ok := object[key]
	if !ok {
		return 0, fmt.Errorf("conversation.%s is required", key)
	}

	converted, err := int64FromValue(value)
	if err != nil {
		return 0, fmt.Errorf("conversation.%s must be a number: %w", key, err)
	}

	return converted, nil
}

func optionalStringField(object map[string]any, key string) (*string, error) {
	value, ok := object[key]
	if !ok || value == nil {
		return nil, nil
	}

	switch typed := value.(type) {
	case string:
		return ptr(typed), nil
	default:
		return nil, fmt.Errorf("conversation.%s must be a string", key)
	}
}

func optionalConversationSourceField(object map[string]any, key string) (*ConversationSource, error) {
	value, ok := object[key]
	if !ok || value == nil {
		return nil, nil
	}

	switch typed := value.(type) {
	case string:
		return ptr(ConversationSource(typed)), nil
	case ConversationSource:
		return ptr(typed), nil
	default:
		reflected := reflect.ValueOf(value)
		if reflected.IsValid() && reflected.Kind() == reflect.String {
			return ptr(ConversationSource(reflected.String())), nil
		}

		return nil, fmt.Errorf("conversation.%s must be a ConversationSource", key)
	}
}

func int64FromValue(value any) (int64, error) {
	switch typed := value.(type) {
	case int:
		return int64(typed), nil
	case int8:
		return int64(typed), nil
	case int16:
		return int64(typed), nil
	case int32:
		return int64(typed), nil
	case int64:
		return typed, nil
	case uint:
		if uint64(typed) > math.MaxInt64 {
			return 0, fmt.Errorf("value overflows int64")
		}
		return int64(typed), nil
	case uint8:
		return int64(typed), nil
	case uint16:
		return int64(typed), nil
	case uint32:
		return int64(typed), nil
	case uint64:
		if typed > math.MaxInt64 {
			return 0, fmt.Errorf("value overflows int64")
		}
		return int64(typed), nil
	case float32:
		return int64(typed), nil
	case float64:
		return int64(typed), nil
	case json.Number:
		if integer, err := typed.Int64(); err == nil {
			return integer, nil
		}

		floatValue, err := typed.Float64()
		if err != nil {
			return 0, err
		}
		return int64(floatValue), nil
	default:
		return 0, fmt.Errorf("unsupported numeric type %T", value)
	}
}

func hiddenBool(value *int) *bool {
	if value != nil && *value == 1 {
		return ptr(true)
	}
	return nil
}

func optionalValue[T any](value *T) any {
	if value == nil {
		return nil
	}
	return *value
}

func ptr[T any](value T) *T {
	return &value
}

func clonePtr[T any](value *T) *T {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}
