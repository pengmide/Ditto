/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package database

import (
	"strings"
	"testing"

	channels "ditto-golang/src/process/channels"
)

type sqliteChannelRepositoryTestDatabase struct {
	plugins        []channels.ChannelPluginConfig
	pairings       []channels.ChannelPairingRequest
	users          []channels.ChannelUser
	sessions       []channels.ChannelSession
	deletedUserIDs []string
}

func (database *sqliteChannelRepositoryTestDatabase) GetChannelPlugins() IQueryResult[[]channels.ChannelPluginConfig] {
	return IQueryResult[[]channels.ChannelPluginConfig]{
		Success: true,
		Data:    sqliteChannelRepositoryTestSlicePtr(database.plugins),
	}
}

func (database *sqliteChannelRepositoryTestDatabase) GetPendingPairingRequests() IQueryResult[[]channels.ChannelPairingRequest] {
	return IQueryResult[[]channels.ChannelPairingRequest]{
		Success: true,
		Data:    sqliteChannelRepositoryTestSlicePtr(database.pairings),
	}
}

func (database *sqliteChannelRepositoryTestDatabase) GetChannelUsers() IQueryResult[[]channels.ChannelUser] {
	return IQueryResult[[]channels.ChannelUser]{
		Success: true,
		Data:    sqliteChannelRepositoryTestSlicePtr(database.users),
	}
}

func (database *sqliteChannelRepositoryTestDatabase) DeleteChannelUser(userID string) IQueryResult[bool] {
	database.deletedUserIDs = append(database.deletedUserIDs, userID)
	deleted := true
	return IQueryResult[bool]{
		Success: true,
		Data:    &deleted,
	}
}

func (database *sqliteChannelRepositoryTestDatabase) GetChannelSessions() IQueryResult[[]channels.ChannelSession] {
	return IQueryResult[[]channels.ChannelSession]{
		Success: true,
		Data:    sqliteChannelRepositoryTestSlicePtr(database.sessions),
	}
}

type sqliteChannelRepositoryTestRuntime struct {
	database sqliteChannelRepositoryDatabase
}

func (runtime sqliteChannelRepositoryTestRuntime) GetDatabase() (sqliteChannelRepositoryDatabase, error) {
	return runtime.database, nil
}

func TestSqliteChannelRepositoryReturnsErrorWithoutRuntime(t *testing.T) {
	previousRuntime := currentSqliteChannelRepositoryRuntime()
	RegisterSqliteChannelRepositoryRuntime(nil)
	t.Cleanup(func() {
		RegisterSqliteChannelRepositoryRuntime(previousRuntime)
	})

	repository := NewSqliteChannelRepository()
	_, err := repository.GetChannelPlugins()
	if err == nil {
		t.Fatal("expected GetChannelPlugins to fail without runtime")
	}
	if !strings.Contains(err.Error(), "wire process/services/database/export.GetDatabase()") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSqliteChannelRepositoryDelegatesToRegisteredRuntime(t *testing.T) {
	previousRuntime := currentSqliteChannelRepositoryRuntime()
	testDatabase := &sqliteChannelRepositoryTestDatabase{
		plugins: []channels.ChannelPluginConfig{
			{
				ID:      "telegram-main",
				Type:    channels.PluginTypeTelegram,
				Name:    "Telegram",
				Enabled: true,
				Status:  channels.PluginStatusRunning,
			},
		},
		pairings: []channels.ChannelPairingRequest{
			{
				Code:           "PAIR01",
				PlatformUserID: "tg-user-1",
				PlatformType:   channels.PluginTypeTelegram,
				Status:         channels.PairingStatusPending,
			},
		},
		users: []channels.ChannelUser{
			{
				ID:             "channel-user-1",
				PlatformUserID: "tg-user-1",
				PlatformType:   channels.PluginTypeTelegram,
			},
		},
		sessions: []channels.ChannelSession{
			{
				ID:        "session-1",
				UserID:    "channel-user-1",
				AgentType: channels.ChannelAgentTypeACP,
			},
		},
	}

	RegisterSqliteChannelRepositoryRuntime(sqliteChannelRepositoryTestRuntime{database: testDatabase})
	t.Cleanup(func() {
		RegisterSqliteChannelRepositoryRuntime(previousRuntime)
	})

	repository := NewSqliteChannelRepository()

	plugins, err := repository.GetChannelPlugins()
	if err != nil {
		t.Fatalf("GetChannelPlugins() error = %v", err)
	}
	if len(plugins) != 1 || plugins[0].ID != "telegram-main" {
		t.Fatalf("GetChannelPlugins() = %+v, want telegram-main", plugins)
	}

	pairings, err := repository.GetPendingPairingRequests()
	if err != nil {
		t.Fatalf("GetPendingPairingRequests() error = %v", err)
	}
	if len(pairings) != 1 || pairings[0].Code != "PAIR01" {
		t.Fatalf("GetPendingPairingRequests() = %+v, want PAIR01", pairings)
	}

	users, err := repository.GetChannelUsers()
	if err != nil {
		t.Fatalf("GetChannelUsers() error = %v", err)
	}
	if len(users) != 1 || users[0].ID != "channel-user-1" {
		t.Fatalf("GetChannelUsers() = %+v, want channel-user-1", users)
	}

	sessions, err := repository.GetChannelSessions()
	if err != nil {
		t.Fatalf("GetChannelSessions() error = %v", err)
	}
	if len(sessions) != 1 || sessions[0].ID != "session-1" {
		t.Fatalf("GetChannelSessions() = %+v, want session-1", sessions)
	}

	if err := repository.DeleteChannelUser("channel-user-1"); err != nil {
		t.Fatalf("DeleteChannelUser() error = %v", err)
	}
	if len(testDatabase.deletedUserIDs) != 1 || testDatabase.deletedUserIDs[0] != "channel-user-1" {
		t.Fatalf("DeleteChannelUser() deleted IDs = %+v, want [channel-user-1]", testDatabase.deletedUserIDs)
	}
}

func sqliteChannelRepositoryTestSlicePtr[T any](value []T) *([]T) {
	copyValue := append([]T(nil), value...)
	return &copyValue
}
