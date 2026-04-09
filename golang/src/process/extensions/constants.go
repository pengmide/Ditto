/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package extensions

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	AIONUI_EXTENSIONS_PATH_ENV = "AIONUI_EXTENSIONS_PATH"
	AIONUI_STRICT_ENV_ENV      = "AIONUI_STRICT_ENV"
	EXTENSION_MANIFEST_FILE    = "aion-extension.json"
	EXTENSIONS_DIR_NAME        = "extensions"
)

var PATH_SEPARATOR = func() string {
	if runtime.GOOS == "windows" {
		return ";"
	}

	return ":"
}()

func GetUserExtensionsDir() string {
	return filepath.Join(getUserDataDirForExtensionConstants(), EXTENSIONS_DIR_NAME)
}

func GetAppDataExtensionsDir() string {
	return filepath.Join(getAppDataDirForExtensionConstants(), EXTENSIONS_DIR_NAME)
}

func GetEnvExtensionsDirs() []string {
	envPath := os.Getenv(AIONUI_EXTENSIONS_PATH_ENV)
	if envPath == "" {
		return []string{}
	}

	parts := strings.Split(envPath, PATH_SEPARATOR)
	dirs := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		dirs = append(dirs, part)
	}

	return dirs
}

func getAppDataDirForExtensionConstants() string {
	// TODO(refactor-go): Replace this placeholder with the direct call to
	// common/platform.getPlatformServices().paths.getDataDir() once the
	// canonical Go platform getter exists in golang/src/common/platform/index.go.
	panic(constantsTodo("wire common/platform.getPlatformServices().paths.getDataDir()"))
}

func getUserDataDirForExtensionConstants() string {
	// TODO(refactor-go): Replace this placeholder with the direct call to
	// process/utils.GetDataPath() once the process/utils package no longer pulls
	// in placeholder files that break isolated compilation for this file.
	panic(constantsTodo("wire process/utils.GetDataPath()"))
}

func constantsTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
