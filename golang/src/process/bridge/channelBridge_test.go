/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"errors"
	"testing"

	"ditto-golang/src/common/adapter"
	channels "ditto-golang/src/process/channels"
	processextensions "ditto-golang/src/process/extensions"
)

type channelBridgeTestRepo struct {
	plugins  []channels.ChannelPluginConfig
	pairings []channels.ChannelPairingRequest
	users    []channels.ChannelUser
	sessions []channels.ChannelSession

	pairingsErr error
}

func (repo *channelBridgeTestRepo) GetChannelPlugins() ([]channels.ChannelPluginConfig, error) {
	return append([]channels.ChannelPluginConfig(nil), repo.plugins...), nil
}

func (repo *channelBridgeTestRepo) GetPendingPairingRequests() ([]channels.ChannelPairingRequest, error) {
	if repo.pairingsErr != nil {
		return nil, repo.pairingsErr
	}

	return append([]channels.ChannelPairingRequest(nil), repo.pairings...), nil
}

func (repo *channelBridgeTestRepo) GetChannelUsers() ([]channels.ChannelUser, error) {
	return append([]channels.ChannelUser(nil), repo.users...), nil
}

func (repo *channelBridgeTestRepo) DeleteChannelUser(string) error {
	return nil
}

func (repo *channelBridgeTestRepo) GetChannelSessions() ([]channels.ChannelSession, error) {
	return append([]channels.ChannelSession(nil), repo.sessions...), nil
}

func TestInitChannelBridgeRegistersReadProviders(t *testing.T) {
	runtime := newTaskBridgeTestRuntime()
	adapter.RegisterIPCBridgeRuntime(runtime)
	processextensions.ResetExtensionRegistryInstance()
	t.Cleanup(func() {
		adapter.RegisterIPCBridgeRuntime(nil)
		processextensions.ResetExtensionRegistryInstance()
	})

	token := "bot-token"
	lastConnected := int64(1744290000000)
	displayName := "paired-user"
	workspace := "/tmp/channel-workspace"
	conversationID := "conversation-1"
	chatID := "chat-1"

	repo := &channelBridgeTestRepo{
		plugins: []channels.ChannelPluginConfig{
			{
				ID:      "telegram-default",
				Type:    channels.PluginTypeTelegram,
				Name:    "Telegram",
				Enabled: true,
				Credentials: &channels.PluginCredentials{
					Token: &token,
				},
				Status:        channels.PluginStatusRunning,
				LastConnected: &lastConnected,
			},
		},
		pairings: []channels.ChannelPairingRequest{
			{
				Code:           "ABC123",
				PlatformUserID: "platform-user-1",
				PlatformType:   channels.PluginTypeTelegram,
				DisplayName:    &displayName,
				Status:         channels.PairingStatusPending,
			},
		},
		users: []channels.ChannelUser{
			{
				ID:             "user-1",
				PlatformUserID: "platform-user-1",
				PlatformType:   channels.PluginTypeTelegram,
				DisplayName:    &displayName,
			},
		},
		sessions: []channels.ChannelSession{
			{
				ID:             "session-1",
				UserID:         "user-1",
				AgentType:      channels.ChannelAgentTypeACP,
				ConversationID: &conversationID,
				Workspace:      &workspace,
				ChatID:         &chatID,
			},
		},
	}

	InitChannelBridge(repo)

	pluginResult, err := adapter.Channel.GetPluginStatus.Invoke(struct{}{})
	if err != nil {
		t.Fatalf("GetPluginStatus.Invoke() error = %v", err)
	}
	if !pluginResult.Success || pluginResult.Data == nil {
		t.Fatalf("GetPluginStatus.Invoke() = %+v, want success with data", pluginResult)
	}

	telegramStatus := channelBridgeTestFindStatus(*pluginResult.Data, string(channels.PluginTypeTelegram))
	if telegramStatus == nil {
		t.Fatalf("GetPluginStatus.Invoke() missing telegram status in %+v", *pluginResult.Data)
	}
	if enabled, _ := telegramStatus["enabled"].(bool); !enabled {
		t.Fatalf("telegram status enabled = %v, want true", telegramStatus["enabled"])
	}
	if connected, _ := telegramStatus["connected"].(bool); !connected {
		t.Fatalf("telegram status connected = %v, want true", telegramStatus["connected"])
	}
	if hasToken, ok := telegramStatus["hasToken"].(bool); !ok || !hasToken {
		t.Fatalf("telegram status hasToken = %v, want true", telegramStatus["hasToken"])
	}

	pairingsResult, err := adapter.Channel.GetPendingPairings.Invoke(struct{}{})
	if err != nil {
		t.Fatalf("GetPendingPairings.Invoke() error = %v", err)
	}
	if !pairingsResult.Success || pairingsResult.Data == nil || len(*pairingsResult.Data) != 1 {
		t.Fatalf("GetPendingPairings.Invoke() = %+v, want one item", pairingsResult)
	}

	usersResult, err := adapter.Channel.GetAuthorizedUsers.Invoke(struct{}{})
	if err != nil {
		t.Fatalf("GetAuthorizedUsers.Invoke() error = %v", err)
	}
	if !usersResult.Success || usersResult.Data == nil || len(*usersResult.Data) != 1 {
		t.Fatalf("GetAuthorizedUsers.Invoke() = %+v, want one item", usersResult)
	}

	sessionsResult, err := adapter.Channel.GetActiveSessions.Invoke(struct{}{})
	if err != nil {
		t.Fatalf("GetActiveSessions.Invoke() error = %v", err)
	}
	if !sessionsResult.Success || sessionsResult.Data == nil || len(*sessionsResult.Data) != 1 {
		t.Fatalf("GetActiveSessions.Invoke() = %+v, want one item", sessionsResult)
	}
}

func TestInitChannelBridgeSurfacesReadProviderErrors(t *testing.T) {
	runtime := newTaskBridgeTestRuntime()
	adapter.RegisterIPCBridgeRuntime(runtime)
	processextensions.ResetExtensionRegistryInstance()
	t.Cleanup(func() {
		adapter.RegisterIPCBridgeRuntime(nil)
		processextensions.ResetExtensionRegistryInstance()
	})

	InitChannelBridge(&channelBridgeTestRepo{
		pairingsErr: errors.New("pairing repo offline"),
	})

	result, err := adapter.Channel.GetPendingPairings.Invoke(struct{}{})
	if err != nil {
		t.Fatalf("GetPendingPairings.Invoke() error = %v", err)
	}
	if result.Success {
		t.Fatalf("GetPendingPairings.Invoke() = %+v, want failure response", result)
	}
	if result.Msg == nil || *result.Msg != "pairing repo offline" {
		t.Fatalf("GetPendingPairings.Invoke() msg = %v, want pairing repo offline", result.Msg)
	}
}

func channelBridgeTestFindStatus(
	statuses []adapter.IChannelPluginStatus,
	pluginType string,
) adapter.IChannelPluginStatus {
	for _, status := range statuses {
		if currentType, _ := status["type"].(string); currentType == pluginType {
			return status
		}
	}

	return nil
}
