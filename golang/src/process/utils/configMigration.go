/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
)

// Keys allowed to migrate from Electron config to server config.
// UI-only keys (theme, language, webui.desktop.*) and caches
// (acp.cachedModels) are intentionally excluded.
var MIGRATABLE_KEYS = []string{
	"model.config",
	"gemini.config",
	"acp.config",
	"tools.imageGenerationModel",
	"mcp.config",
	"acp.customAgents",
}

const electronConfigImportedKey = "migration.electronConfigImported"

// TODO(refactor-go): Replace these file-local placeholders with the mirrored Go
// config model from golang/src/common/config/storage.go once the shared config
// layer defines concrete IConfigStorageRefer / IMcpServer types.
type IConfigStorageRefer map[string]any
type IMcpServer map[string]any

// ConfigStore is the minimal config storage interface needed by this file.
// It stays local until the shared Go config store abstraction is available.
type ConfigStore interface {
	Get(key string) (any, error)
	Set(key string, value any) (any, error)
}

// Returns candidate Electron config file paths for the current platform.
// Always returns two candidates (packaged + dev app name) since the server
// cannot determine which Electron build the user ran.
func GetElectronConfigCandidatePaths() []string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = ""
	}

	switch runtime.GOOS {
	case "darwin":
		return []string{
			filepath.Join(homeDir, ".aionui-config", "aionui-config.txt"),
			filepath.Join(homeDir, ".aionui-config-dev", "aionui-config.txt"),
		}
	case "windows":
		appData := strings.TrimSpace(os.Getenv("APPDATA"))
		if appData == "" {
			appData = filepath.Join(homeDir, "AppData", "Roaming")
		}

		return []string{
			filepath.Join(appData, "AionUi", "config", "aionui-config.txt"),
			filepath.Join(appData, "AionUi-Dev", "config", "aionui-config.txt"),
		}
	default:
		return []string{
			filepath.Join(homeDir, ".config", "AionUi", "config", "aionui-config.txt"),
			filepath.Join(homeDir, ".config", "AionUi-Dev", "config", "aionui-config.txt"),
		}
	}
}

// Decode a config file written by JsonFileBuilder (base64 -> URL-decode ->
// JSON). Returns {} on any error (missing file, corrupted content, invalid
// JSON).
func DecodeConfigFile(filePath string) IConfigStorageRefer {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return IConfigStorageRefer{}
	}

	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return IConfigStorageRefer{}
	}

	decodedBase64, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return IConfigStorageRefer{}
	}

	decoded, err := url.PathUnescape(string(decodedBase64))
	if err != nil {
		return IConfigStorageRefer{}
	}

	if strings.TrimSpace(decoded) == "" {
		return IConfigStorageRefer{}
	}

	var parsed IConfigStorageRefer
	if err := json.Unmarshal([]byte(decoded), &parsed); err != nil {
		return IConfigStorageRefer{}
	}

	if parsed == nil {
		return IConfigStorageRefer{}
	}

	return parsed
}

// Filter mcp.config: remove builtin entries (their command paths are
// machine-local and are recreated by ensureBuiltinMcpServers on every startup
// anyway).
func filterMcpConfig(servers []IMcpServer) []IMcpServer {
	if len(servers) == 0 {
		return []IMcpServer{}
	}

	filtered := make([]IMcpServer, 0, len(servers))
	for _, server := range servers {
		if mcpServerBuiltin(server) {
			continue
		}

		filtered = append(filtered, server)
	}

	return filtered
}

// Auto-migration: on first server startup, copy whitelisted keys from the
// Electron desktop config file (if present) to the server config store.
// Uses a migration flag to run only once.
func MigrateFromElectronConfig(configStore ConfigStore) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[AionUi] Config migration from Electron failed: %v", recovered)
		}
	}()

	if err := migrateFromElectronConfig(configStore); err != nil {
		log.Printf("[AionUi] Config migration from Electron failed: %v", err)
	}
}

// Manual import: copy whitelisted keys from a specified config file into the
// server config store. Runs on every startup when IMPORT_CONFIG_FROM is set.
func ImportConfigFromFile(sourcePath string, overwrite bool, configStore ConfigStore) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[AionUi] IMPORT_CONFIG_FROM failed: %v", recovered)
		}
	}()

	if err := importConfigFromFile(sourcePath, overwrite, configStore); err != nil {
		log.Printf("[AionUi] IMPORT_CONFIG_FROM failed: %v", err)
	}
}

func migrateFromElectronConfig(configStore ConfigStore) error {
	if configStore == nil {
		return errors.New("nil config store")
	}

	alreadyMigrated, err := configStore.Get(electronConfigImportedKey)
	if err == nil && isTruthy(alreadyMigrated) {
		return nil
	}

	sourcePath := firstExistingPath(GetElectronConfigCandidatePaths())
	if sourcePath == "" {
		return nil
	}

	sourceData := DecodeConfigFile(sourcePath)
	if len(sourceData) == 0 {
		log.Printf("[AionUi] Config migration: source file appears empty or corrupted, will retry next startup")
		return nil
	}

	if err := copyMigratableKeys(sourceData, false, configStore); err != nil {
		return err
	}

	if _, err := configStore.Set(electronConfigImportedKey, true); err != nil {
		return err
	}

	log.Printf("[AionUi] Config migrated from Electron desktop config: %s", sourcePath)
	return nil
}

func importConfigFromFile(sourcePath string, overwrite bool, configStore ConfigStore) error {
	if configStore == nil {
		return errors.New("nil config store")
	}

	if !filepath.IsAbs(sourcePath) {
		resolved := resolveImportSourcePath(sourcePath)
		log.Printf("[AionUi] IMPORT_CONFIG_FROM: relative path provided, resolving to: %s", resolved)
		sourcePath = resolved
	}

	sourceData := DecodeConfigFile(sourcePath)
	if len(sourceData) == 0 {
		log.Printf("[AionUi] IMPORT_CONFIG_FROM: file is missing, empty, or corrupted: %s", sourcePath)
		return nil
	}

	if err := copyMigratableKeys(sourceData, overwrite, configStore); err != nil {
		return err
	}

	log.Printf("[AionUi] Config imported from: %s (overwrite: %t)", sourcePath, overwrite)
	return nil
}

func copyMigratableKeys(sourceData IConfigStorageRefer, overwrite bool, configStore ConfigStore) error {
	for _, key := range MIGRATABLE_KEYS {
		sourceValue, exists := sourceData[key]
		if !exists {
			continue
		}

		if !overwrite {
			existing, err := configStore.Get(key)
			if err == nil && isDefinedConfigValue(existing) {
				continue
			}
		}

		if key == "mcp.config" && isSliceLike(sourceValue) {
			filtered := filterMcpConfig(configMigrationDecodeMcpServers(sourceValue))
			if len(filtered) > 0 {
				if _, err := configStore.Set(key, filtered); err != nil {
					return err
				}
			}

			continue
		}

		if _, err := configStore.Set(key, sourceValue); err != nil {
			return err
		}
	}

	return nil
}

func firstExistingPath(candidates []string) string {
	for _, candidate := range candidates {
		if configMigrationPathExists(candidate) {
			return candidate
		}
	}

	return ""
}

func configMigrationPathExists(target string) bool {
	if _, err := os.Stat(target); err != nil {
		return false
	}

	return true
}

func resolveImportSourcePath(sourcePath string) string {
	resolved, err := filepath.Abs(sourcePath)
	if err == nil {
		return resolved
	}

	cwd, cwdErr := os.Getwd()
	if cwdErr != nil {
		return sourcePath
	}

	return filepath.Join(cwd, sourcePath)
}

func configMigrationDecodeMcpServers(value any) []IMcpServer {
	switch typed := value.(type) {
	case nil:
		return []IMcpServer{}
	case []IMcpServer:
		return append([]IMcpServer{}, typed...)
	case []map[string]any:
		result := make([]IMcpServer, 0, len(typed))
		for _, item := range typed {
			result = append(result, IMcpServer(item))
		}
		return result
	case []any:
		result := make([]IMcpServer, 0, len(typed))
		for _, item := range typed {
			server, ok := coerceIMcpServer(item)
			if !ok {
				continue
			}

			result = append(result, server)
		}
		return result
	default:
		server, ok := coerceIMcpServer(value)
		if !ok {
			return []IMcpServer{}
		}

		return []IMcpServer{server}
	}
}

func coerceIMcpServer(value any) (IMcpServer, bool) {
	switch typed := value.(type) {
	case nil:
		return nil, false
	case IMcpServer:
		return typed, true
	case map[string]any:
		return IMcpServer(typed), true
	case IConfigStorageRefer:
		return IMcpServer(typed), true
	default:
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, false
		}

		var decoded map[string]any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return nil, false
		}

		if decoded == nil {
			return nil, false
		}

		return IMcpServer(decoded), true
	}
}

func mcpServerBuiltin(server IMcpServer) bool {
	if len(server) == 0 {
		return false
	}

	return isTruthy(server["builtin"])
}

func isSliceLike(value any) bool {
	if !isDefinedConfigValue(value) {
		return false
	}

	kind := reflect.ValueOf(value).Kind()
	return kind == reflect.Array || kind == reflect.Slice
}

func isDefinedConfigValue(value any) bool {
	if value == nil {
		return false
	}

	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return !reflected.IsNil()
	default:
		return true
	}
}

func isTruthy(value any) bool {
	if !isDefinedConfigValue(value) {
		return false
	}

	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return typed != ""
	case int:
		return typed != 0
	case int8:
		return typed != 0
	case int16:
		return typed != 0
	case int32:
		return typed != 0
	case int64:
		return typed != 0
	case uint:
		return typed != 0
	case uint8:
		return typed != 0
	case uint16:
		return typed != 0
	case uint32:
		return typed != 0
	case uint64:
		return typed != 0
	case uintptr:
		return typed != 0
	case float32:
		return typed != 0 && !math.IsNaN(float64(typed))
	case float64:
		return typed != 0 && !math.IsNaN(typed)
	default:
		return true
	}
}
