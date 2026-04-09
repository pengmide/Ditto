/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"os"
	"path/filepath"

	"ditto-golang/src/common/adapter"
	processUtils "ditto-golang/src/process/utils"
)

var _ = adapter.Application

// InitApplicationBridgeCore mirrors src/process/bridge/applicationBridgeCore.ts.
//
// TODO(refactor-go): Register the three adapter.Application providers once
// common/adapter/ipcBridge.go exports the application payload types used by
// SystemInfo, UpdateSystemInfo, and GetPath. This file intentionally keeps only
// the direct dependency edges and handler bodies, without adding local shims.
func InitApplicationBridgeCore() {
	// TODO(refactor-go): Register adapter.Application.SystemInfo.Provider with
	// applicationBridgeCoreSystemInfo once the provider payload types are
	// exported from common/adapter/ipcBridge.go.

	// TODO(refactor-go): Register adapter.Application.UpdateSystemInfo.Provider
	// with applicationBridgeCoreUpdateSystemInfo once the provider payload types
	// are exported from common/adapter/ipcBridge.go.

	// TODO(refactor-go): Register adapter.Application.GetPath.Provider with
	// applicationBridgeCoreGetPath once the provider payload types are exported
	// from common/adapter/ipcBridge.go.
}

func applicationBridgeCoreSystemInfo() any {
	return processUtils.GetSystemDir()
}

func applicationBridgeCoreUpdateSystemInfo(
	cacheDir string,
	workDir string,
) (adapter.IBridgeResponse[struct{}], error) {
	oldDir := processUtils.GetSystemDir()
	if oldDir.CacheDir != cacheDir {
		if err := processUtils.CopyDirectoryRecursively(oldDir.CacheDir, cacheDir, nil); err != nil {
			msg := err.Error()
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}
	}

	if _, err := processUtils.ProcessEnv.Set("aionui.dir", map[string]any{
		"cacheDir": cacheDir,
		"workDir":  workDir,
	}); err != nil {
		msg := err.Error()
		return adapter.IBridgeResponse[struct{}]{
			Success: false,
			Msg:     &msg,
		}, nil
	}

	return adapter.IBridgeResponse[struct{}]{
		Success: true,
	}, nil
}

func applicationBridgeCoreGetPath(name string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}

	pathMap := map[string]string{
		"home":      home,
		"desktop":   filepath.Join(home, "Desktop"),
		"downloads": filepath.Join(home, "Downloads"),
	}

	if resolved, ok := pathMap[name]; ok {
		return resolved
	}

	return home
}
