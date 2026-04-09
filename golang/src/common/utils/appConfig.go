/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import "sync"

const (
	defaultAppClientName           = "AionUi"
	defaultAppClientVersion        = "unknown"
	defaultCodexMCPProtocolVersion = "1.0.0"
)

// AppConfig mirrors the shared app info configured by the main process.
type AppConfig struct {
	Name            string
	Version         string
	ProtocolVersion string
}

var (
	appConfig   *AppConfig
	appConfigMu sync.RWMutex
)

// SetAppConfig mirrors src/common/utils/appConfig.ts setAppConfig().
func SetAppConfig(config AppConfig) {
	appConfigMu.Lock()
	defer appConfigMu.Unlock()

	protocolVersion := config.ProtocolVersion
	if protocolVersion == "" {
		protocolVersion = defaultCodexMCPProtocolVersion
	}

	appConfig = &AppConfig{
		Name:            config.Name,
		Version:         config.Version,
		ProtocolVersion: protocolVersion,
	}
}

// GetConfiguredAppClientName mirrors
// src/common/utils/appConfig.ts getConfiguredAppClientName().
func GetConfiguredAppClientName() string {
	appConfigMu.RLock()
	defer appConfigMu.RUnlock()

	if appConfig == nil || appConfig.Name == "" {
		return defaultAppClientName
	}

	return appConfig.Name
}

// GetConfiguredAppClientVersion mirrors
// src/common/utils/appConfig.ts getConfiguredAppClientVersion().
func GetConfiguredAppClientVersion() string {
	appConfigMu.RLock()
	defer appConfigMu.RUnlock()

	if appConfig == nil || appConfig.Version == "" {
		return defaultAppClientVersion
	}

	return appConfig.Version
}

// GetConfiguredCodexMCPProtocolVersion mirrors
// src/common/utils/appConfig.ts getConfiguredCodexMcpProtocolVersion().
func GetConfiguredCodexMCPProtocolVersion() string {
	appConfigMu.RLock()
	defer appConfigMu.RUnlock()

	if appConfig == nil || appConfig.ProtocolVersion == "" {
		return defaultCodexMCPProtocolVersion
	}

	return appConfig.ProtocolVersion
}
