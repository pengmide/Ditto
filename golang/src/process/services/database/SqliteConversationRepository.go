/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package database

import (
	"fmt"
	"sync"
)

type sqliteConversationRepositoryDatabase interface {
	GetConversation(id string) IQueryResult[TChatConversation]
	CreateConversation(conversation TChatConversation) IQueryResult[TChatConversation]
	UpdateConversation(id string, updates TChatConversation) IQueryResult[bool]
	DeleteConversation(id string) IQueryResult[bool]
	GetConversationMessages(id string, page int, pageSize int, order string) IPaginatedResult[TMessage]
	InsertMessage(message TMessage) IQueryResult[TMessage]
	GetUserConversations(userID *string, page int, pageSize int) IPaginatedResult[TChatConversation]
	SearchConversationMessages(
		keyword string,
		userID *string,
		page int,
		pageSize int,
	) IMessageSearchResponse
	GetConversationsByCronJobID(cronJobID string) []TChatConversation
}

type sqliteConversationRepositoryRuntime interface {
	GetDatabase() (sqliteConversationRepositoryDatabase, error)
}

var (
	sqliteConversationRepositoryRuntimeMu  sync.RWMutex
	sqliteConversationRepositoryRuntimeRef sqliteConversationRepositoryRuntime
)

// RegisterSqliteConversationRepositoryRuntime wires the external database
// runtime for SqliteConversationRepository without implementing it locally.
func RegisterSqliteConversationRepositoryRuntime(runtime sqliteConversationRepositoryRuntime) {
	sqliteConversationRepositoryRuntimeMu.Lock()
	sqliteConversationRepositoryRuntimeRef = runtime
	sqliteConversationRepositoryRuntimeMu.Unlock()
}

func currentSqliteConversationRepositoryRuntime() sqliteConversationRepositoryRuntime {
	sqliteConversationRepositoryRuntimeMu.RLock()
	defer sqliteConversationRepositoryRuntimeMu.RUnlock()

	return sqliteConversationRepositoryRuntimeRef
}

func currentSqliteConversationRepositoryDatabase() (sqliteConversationRepositoryDatabase, error) {
	runtime := currentSqliteConversationRepositoryRuntime()
	if runtime == nil {
		return nil, fmt.Errorf(
			"TODO(refactor-go): wire process/services/database/export.GetDatabase() for SqliteConversationRepository",
		)
	}

	return runtime.GetDatabase()
}

type sqliteConversationRepositoryDatabaseRuntime struct{}

func (sqliteConversationRepositoryDatabaseRuntime) GetDatabase() (sqliteConversationRepositoryDatabase, error) {
	database, err := GetDatabase()
	if err != nil {
		return nil, err
	}

	return sqliteConversationRepositoryDatabaseAdapter{database: database}, nil
}

type sqliteConversationRepositoryDatabaseAdapter struct {
	database *AionUIDatabase
}

func (adapter sqliteConversationRepositoryDatabaseAdapter) GetConversation(id string) IQueryResult[TChatConversation] {
	return adapter.database.GetConversation(id)
}

func (adapter sqliteConversationRepositoryDatabaseAdapter) CreateConversation(
	conversation TChatConversation,
) IQueryResult[TChatConversation] {
	return adapter.database.CreateConversation(conversation)
}

func (adapter sqliteConversationRepositoryDatabaseAdapter) UpdateConversation(
	id string,
	updates TChatConversation,
) IQueryResult[bool] {
	return adapter.database.UpdateConversation(id, updates)
}

func (adapter sqliteConversationRepositoryDatabaseAdapter) DeleteConversation(id string) IQueryResult[bool] {
	return adapter.database.DeleteConversation(id)
}

func (adapter sqliteConversationRepositoryDatabaseAdapter) GetConversationMessages(
	id string,
	page int,
	pageSize int,
	order string,
) IPaginatedResult[TMessage] {
	return adapter.database.GetConversationMessages(id, page, pageSize, order)
}

func (adapter sqliteConversationRepositoryDatabaseAdapter) InsertMessage(message TMessage) IQueryResult[TMessage] {
	return adapter.database.InsertMessage(message)
}

func (adapter sqliteConversationRepositoryDatabaseAdapter) GetUserConversations(
	userID *string,
	page int,
	pageSize int,
) IPaginatedResult[TChatConversation] {
	return adapter.database.GetUserConversations(userID, page, pageSize)
}

func (adapter sqliteConversationRepositoryDatabaseAdapter) SearchConversationMessages(
	keyword string,
	userID *string,
	page int,
	pageSize int,
) IMessageSearchResponse {
	return adapter.database.SearchConversationMessages(keyword, userID, page, pageSize)
}

func (adapter sqliteConversationRepositoryDatabaseAdapter) GetConversationsByCronJobID(
	cronJobID string,
) []TChatConversation {
	return adapter.database.GetConversationsByCronJobID(cronJobID)
}

// RegisterSqliteConversationRepositoryDatabaseRuntime wires the process
// database singleton into SqliteConversationRepository's runtime adapter.
func RegisterSqliteConversationRepositoryDatabaseRuntime() {
	RegisterSqliteConversationRepositoryRuntime(sqliteConversationRepositoryDatabaseRuntime{})
}

// SqliteConversationRepository mirrors the thin TS delegation wrapper backed by
// the process database singleton.
type SqliteConversationRepository struct{}

var _ IConversationRepository = (*SqliteConversationRepository)(nil)

// NewSqliteConversationRepository creates the process conversation repository
// backed by the shared database singleton.
func NewSqliteConversationRepository() *SqliteConversationRepository {
	return &SqliteConversationRepository{}
}

func (repository *SqliteConversationRepository) getDB() (sqliteConversationRepositoryDatabase, error) {
	return currentSqliteConversationRepositoryDatabase()
}

func (repository *SqliteConversationRepository) GetConversation(id string) (*TChatConversation, error) {
	db, err := repository.getDB()
	if err != nil {
		return nil, err
	}

	result := db.GetConversation(id)
	if !result.Success || result.Data == nil {
		return nil, nil
	}

	return result.Data, nil
}

func (repository *SqliteConversationRepository) CreateConversation(conversation TChatConversation) error {
	db, err := repository.getDB()
	if err != nil {
		return err
	}

	result := db.CreateConversation(conversation)
	if !result.Success {
		return queryResultError(result.Error, "create conversation failed")
	}

	return nil
}

func (repository *SqliteConversationRepository) UpdateConversation(id string, updates TChatConversation) error {
	db, err := repository.getDB()
	if err != nil {
		return err
	}

	result := db.UpdateConversation(id, updates)
	if !result.Success {
		return queryResultError(result.Error, "update conversation failed")
	}

	return nil
}

func (repository *SqliteConversationRepository) DeleteConversation(id string) error {
	db, err := repository.getDB()
	if err != nil {
		return err
	}

	result := db.DeleteConversation(id)
	if !result.Success {
		return queryResultError(result.Error, "delete conversation failed")
	}

	return nil
}

func (repository *SqliteConversationRepository) GetMessages(
	id string,
	page int,
	pageSize int,
	order *string,
) (PaginatedResult[TMessage], error) {
	db, err := repository.getDB()
	if err != nil {
		return PaginatedResult[TMessage]{}, err
	}

	orderValue := "ASC"
	if order != nil {
		orderValue = *order
	}

	result := db.GetConversationMessages(id, page, pageSize, orderValue)
	return PaginatedResult[TMessage]{
		Data:    sliceOrEmpty(result.Data),
		Total:   result.Total,
		HasMore: result.HasMore,
	}, nil
}

func (repository *SqliteConversationRepository) InsertMessage(message TMessage) error {
	db, err := repository.getDB()
	if err != nil {
		return err
	}

	result := db.InsertMessage(message)
	if !result.Success {
		return queryResultError(result.Error, "insert message failed")
	}

	return nil
}

func (repository *SqliteConversationRepository) GetUserConversations(
	_ *string,
	offset *int,
	limit *int,
) (PaginatedResult[TChatConversation], error) {
	db, err := repository.getDB()
	if err != nil {
		return PaginatedResult[TChatConversation]{}, err
	}

	pageSize := 50
	if limit != nil {
		pageSize = *limit
	}

	page := 0
	if offset != nil && pageSize > 0 {
		page = *offset / pageSize
	}

	result := db.GetUserConversations(nil, page, pageSize)
	return PaginatedResult[TChatConversation]{
		Data:    sliceOrEmpty(result.Data),
		Total:   result.Total,
		HasMore: result.HasMore,
	}, nil
}

func (repository *SqliteConversationRepository) ListAllConversations() ([]TChatConversation, error) {
	db, err := repository.getDB()
	if err != nil {
		return nil, err
	}

	result := db.GetUserConversations(nil, 0, 10000)
	return sliceOrEmpty(result.Data), nil
}

func (repository *SqliteConversationRepository) SearchMessages(
	keyword string,
	page int,
	pageSize int,
) (IMessageSearchResponse, error) {
	db, err := repository.getDB()
	if err != nil {
		return IMessageSearchResponse{}, err
	}

	return db.SearchConversationMessages(keyword, nil, page, pageSize), nil
}

func (repository *SqliteConversationRepository) GetConversationsByCronJob(
	cronJobID string,
) ([]TChatConversation, error) {
	db, err := repository.getDB()
	if err != nil {
		return nil, err
	}

	return sliceOrEmpty(db.GetConversationsByCronJobID(cronJobID)), nil
}

func queryResultError(message *string, fallback string) error {
	if message != nil && *message != "" {
		return fmt.Errorf("%s", *message)
	}

	return fmt.Errorf("%s", fallback)
}

func sliceOrEmpty[T any](items []T) []T {
	if items == nil {
		return []T{}
	}

	return items
}
