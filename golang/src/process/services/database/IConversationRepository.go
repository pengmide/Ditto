/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package database

// PaginatedResult mirrors the local generic pagination shape declared in
// src/process/services/database/IConversationRepository.ts.
type PaginatedResult[T any] struct {
	Data    []T  `json:"data"`
	Total   int  `json:"total"`
	HasMore bool `json:"hasMore"`
}

// TODO(refactor-go): Replace these local search result mirrors with direct
// imports from ditto-golang/src/common/types once that package no longer
// contains package-incomplete placeholder files.
type IMessageSearchItem struct {
	Conversation     TChatConversation `json:"conversation"`
	MessageID        string            `json:"messageId"`
	MessageType      TMessageType      `json:"messageType"`
	MessageCreatedAt int64             `json:"messageCreatedAt"`
	PreviewText      string            `json:"previewText"`
}

type IMessageSearchResponse struct {
	Items    []IMessageSearchItem `json:"items"`
	Total    int                  `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"pageSize"`
	HasMore  bool                 `json:"hasMore"`
}

// IConversationRepository mirrors
// src/process/services/database/IConversationRepository.ts.
//
// Promise<T | undefined> is represented by (*T, error), with nil meaning
// undefined. Promise<void> is represented by error.
type IConversationRepository interface {
	GetConversation(id string) (*TChatConversation, error)
	CreateConversation(conversation TChatConversation) error
	UpdateConversation(id string, updates TChatConversation) error
	DeleteConversation(id string) error
	GetMessages(
		id string,
		page int,
		pageSize int,
		order *string,
	) (PaginatedResult[TMessage], error)
	InsertMessage(message TMessage) error
	GetUserConversations(
		cursor *string,
		offset *int,
		limit *int,
	) (PaginatedResult[TChatConversation], error)
	ListAllConversations() ([]TChatConversation, error)
	SearchMessages(keyword string, page int, pageSize int) (IMessageSearchResponse, error)
	GetConversationsByCronJob(cronJobID string) ([]TChatConversation, error)
}
