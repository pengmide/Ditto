/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package config

import (
	"os"

	"ditto-golang/src/common/platform"
)

// GetEnvAwareName mirrors src/common/config/appEnv.ts getEnvAwareName().
func GetEnvAwareName(baseName string) string {
	// TODO(refactor-go): implement platform.GetPlatformServices() in
	// golang/src/common/platform/index.go during the platform layer migration.
	if platform.GetPlatformServices().Paths.IsPackaged() {
		return baseName
	}

	suffix := "-dev"
	if os.Getenv("AIONUI_MULTI_INSTANCE") == "1" {
		suffix = "-dev-2"
	}

	return baseName + suffix
}
