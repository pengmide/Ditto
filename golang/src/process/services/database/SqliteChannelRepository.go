/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package database

import (
	"fmt"
	"sync"

	channels "ditto-golang/src/process/channels"
)

type sqliteChannelRepositoryDatabase interface {
	GetChannelPlugins() IQueryResult[[]channels.ChannelPluginConfig]
	GetPendingPairingRequests() IQueryResult[[]channels.ChannelPairingRequest]
	GetChannelUsers() IQueryResult[[]channels.ChannelUser]
	DeleteChannelUser(userID string) IQueryResult[bool]
	GetChannelSessions() IQueryResult[[]channels.ChannelSession]
}

type sqliteChannelRepositoryRuntime interface {
	GetDatabase() (sqliteChannelRepositoryDatabase, error)
}

var (
	sqliteChannelRepositoryRuntimeMu  sync.RWMutex
	sqliteChannelRepositoryRuntimeRef sqliteChannelRepositoryRuntime
)

// RegisterSqliteChannelRepositoryRuntime wires the external database runtime
// for SqliteChannelRepository without implementing it locally.
func RegisterSqliteChannelRepositoryRuntime(runtime sqliteChannelRepositoryRuntime) {
	sqliteChannelRepositoryRuntimeMu.Lock()
	sqliteChannelRepositoryRuntimeRef = runtime
	sqliteChannelRepositoryRuntimeMu.Unlock()
}

func currentSqliteChannelRepositoryRuntime() sqliteChannelRepositoryRuntime {
	sqliteChannelRepositoryRuntimeMu.RLock()
	defer sqliteChannelRepositoryRuntimeMu.RUnlock()

	return sqliteChannelRepositoryRuntimeRef
}

func currentSqliteChannelRepositoryDatabase() (sqliteChannelRepositoryDatabase, error) {
	runtime := currentSqliteChannelRepositoryRuntime()
	if runtime == nil {
		return nil, fmt.Errorf(
			"TODO(refactor-go): wire process/services/database/export.GetDatabase() for SqliteChannelRepository",
		)
	}

	return runtime.GetDatabase()
}

type sqliteChannelRepositoryDatabaseRuntime struct{}

func (sqliteChannelRepositoryDatabaseRuntime) GetDatabase() (sqliteChannelRepositoryDatabase, error) {
	database, err := GetDatabase()
	if err != nil {
		return nil, err
	}

	return database, nil
}

// SqliteChannelRepository mirrors the thin TS delegation wrapper around the
// SQLite-backed channel queries.
type SqliteChannelRepository struct{}

var _ IChannelRepository = (*SqliteChannelRepository)(nil)

// NewSqliteChannelRepository creates the process channel repository backed by
// the shared database singleton.
func NewSqliteChannelRepository() *SqliteChannelRepository {
	return &SqliteChannelRepository{}
}

// RegisterSqliteChannelRepositoryDatabaseRuntime wires the process database
// singleton into SqliteChannelRepository's runtime adapter.
func RegisterSqliteChannelRepositoryDatabaseRuntime() {
	RegisterSqliteChannelRepositoryRuntime(sqliteChannelRepositoryDatabaseRuntime{})
}

func (repository *SqliteChannelRepository) getDB() (sqliteChannelRepositoryDatabase, error) {
	return currentSqliteChannelRepositoryDatabase()
}

func (repository *SqliteChannelRepository) GetChannelPlugins() ([]channels.ChannelPluginConfig, error) {
	db, err := repository.getDB()
	if err != nil {
		return nil, err
	}

	result := db.GetChannelPlugins()
	if !result.Success || result.Data == nil {
		return nil, sqliteChannelRepositoryResultError(result.Error, "Failed to get channel plugins")
	}

	return sqliteChannelRepositorySliceOrEmpty(*result.Data), nil
}

func (repository *SqliteChannelRepository) GetPendingPairingRequests() ([]channels.ChannelPairingRequest, error) {
	db, err := repository.getDB()
	if err != nil {
		return nil, err
	}

	result := db.GetPendingPairingRequests()
	if !result.Success || result.Data == nil {
		return nil, sqliteChannelRepositoryResultError(result.Error, "Failed to get pending pairing requests")
	}

	return sqliteChannelRepositorySliceOrEmpty(*result.Data), nil
}

func (repository *SqliteChannelRepository) GetChannelUsers() ([]channels.ChannelUser, error) {
	db, err := repository.getDB()
	if err != nil {
		return nil, err
	}

	result := db.GetChannelUsers()
	if !result.Success || result.Data == nil {
		return nil, sqliteChannelRepositoryResultError(result.Error, "Failed to get channel users")
	}

	return sqliteChannelRepositorySliceOrEmpty(*result.Data), nil
}

func (repository *SqliteChannelRepository) DeleteChannelUser(userID string) error {
	db, err := repository.getDB()
	if err != nil {
		return err
	}

	result := db.DeleteChannelUser(userID)
	if !result.Success {
		return sqliteChannelRepositoryResultError(
			result.Error,
			fmt.Sprintf("Failed to delete channel user %s", userID),
		)
	}

	return nil
}

func (repository *SqliteChannelRepository) GetChannelSessions() ([]channels.ChannelSession, error) {
	db, err := repository.getDB()
	if err != nil {
		return nil, err
	}

	result := db.GetChannelSessions()
	if !result.Success || result.Data == nil {
		return nil, sqliteChannelRepositoryResultError(result.Error, "Failed to get channel sessions")
	}

	return sqliteChannelRepositorySliceOrEmpty(*result.Data), nil
}

func sqliteChannelRepositoryResultError(message *string, fallback string) error {
	if message != nil && *message != "" {
		return fmt.Errorf("%s", *message)
	}

	return fmt.Errorf("%s", fallback)
}

func sqliteChannelRepositorySliceOrEmpty[T any](items []T) []T {
	if items == nil {
		return []T{}
	}

	return items
}
