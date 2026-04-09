/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package database

import channels "ditto-golang/src/process/channels"

// IChannelRepository mirrors src/process/services/database/IChannelRepository.ts.
//
// Promise<X[]> is represented by ([]X, error), and Promise<void> is represented
// by error.
type IChannelRepository interface {
	GetChannelPlugins() ([]channels.ChannelPluginConfig, error)
	GetPendingPairingRequests() ([]channels.ChannelPairingRequest, error)
	GetChannelUsers() ([]channels.ChannelUser, error)
	DeleteChannelUser(userID string) error
	GetChannelSessions() ([]channels.ChannelSession, error)
}
