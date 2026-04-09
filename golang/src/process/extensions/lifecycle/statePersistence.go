/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package lifecycle

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	extensions "ditto-golang/src/process/extensions"
	processutils "ditto-golang/src/process/utils"
)

const (
	extensionStatesFileEnv = "AIONUI_EXTENSION_STATES_FILE"
	defaultStatesFile      = "extension-states.json"
	persistedStatesVersion = 1
)

// PersistedStates mirrors the on-disk JSON format used by the TS source.
type PersistedStates struct {
	Version    int                             `json:"version"`
	Extensions map[string]persistedStateRecord `json:"extensions"`
}

type persistedStateRecord struct {
	Enabled        bool    `json:"enabled"`
	DisabledAt     *string `json:"disabledAt,omitempty"`
	DisabledReason *string `json:"disabledReason,omitempty"`
	Installed      bool    `json:"installed,omitempty"`
	LastVersion    *string `json:"lastVersion,omitempty"`
}

func resolveStatesFile() string {
	override := strings.TrimSpace(os.Getenv(extensionStatesFileEnv))
	if override != "" {
		if resolved, err := filepath.Abs(override); err == nil {
			return resolved
		}

		return filepath.Clean(override)
	}

	return filepath.Join(processutils.GetDataPath(), defaultStatesFile)
}

// LoadPersistedStates mirrors loadPersistedStates().
func LoadPersistedStates() map[string]extensions.ExtensionState {
	result := make(map[string]extensions.ExtensionState)
	statesFile := resolveStatesFile()

	if _, err := os.Stat(statesFile); err != nil {
		if os.IsNotExist(err) {
			return result
		}

		log.Printf("[Extensions] Failed to load persisted states: %v", err)
		return result
	}

	raw, err := os.ReadFile(statesFile)
	if err != nil {
		log.Printf("[Extensions] Failed to load persisted states: %v", err)
		return result
	}

	var data PersistedStates
	if err := json.Unmarshal(raw, &data); err != nil {
		log.Printf("[Extensions] Failed to load persisted states: %v", err)
		return result
	}

	if data.Version != persistedStatesVersion {
		log.Printf("[Extensions] Unknown state file version, ignoring persisted states")
		return result
	}

	for name, state := range data.Extensions {
		result[name] = extensions.ExtensionState{
			Enabled:        state.Enabled,
			DisabledAt:     parsePersistedDisabledAt(state.DisabledAt),
			DisabledReason: state.DisabledReason,
			Installed:      state.Installed,
			LastVersion:    state.LastVersion,
		}
	}

	return result
}

// SavePersistedStates mirrors savePersistedStates(states).
func SavePersistedStates(states map[string]extensions.ExtensionState) {
	statesFile := resolveStatesFile()
	statesDir := filepath.Dir(statesFile)

	if err := os.MkdirAll(statesDir, 0o755); err != nil {
		log.Printf("[Extensions] Failed to save persisted states: %v", err)
		return
	}

	data := PersistedStates{
		Version:    persistedStatesVersion,
		Extensions: make(map[string]persistedStateRecord, len(states)),
	}

	for name, state := range states {
		data.Extensions[name] = persistedStateRecord{
			Enabled:        state.Enabled,
			DisabledAt:     formatPersistedDisabledAt(state.DisabledAt),
			DisabledReason: state.DisabledReason,
			Installed:      state.Installed,
			LastVersion:    state.LastVersion,
		}
	}

	content, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		log.Printf("[Extensions] Failed to save persisted states: %v", err)
		return
	}

	tmpFile := statesFile + ".tmp"
	if err := os.WriteFile(tmpFile, content, 0o644); err != nil {
		log.Printf("[Extensions] Failed to save persisted states: %v", err)
		return
	}

	if err := os.Rename(tmpFile, statesFile); err != nil {
		log.Printf("[Extensions] Failed to save persisted states: %v", err)
		return
	}

	ExtensionEventBus.EmitLifecycle(ExtensionSystemEvents.STATES_PERSISTED, ExtensionLifecyclePayload{
		ExtensionName: "*",
		Version:       "0.0.0",
		Timestamp:     time.Now().UnixMilli(),
	})
}

// NeedsInstallHook mirrors needsInstallHook(extensionName, currentVersion, persistedStates).
func NeedsInstallHook(
	extensionName string,
	currentVersion string,
	persistedStates map[string]extensions.ExtensionState,
) (isFirstInstall bool, isUpgrade bool) {
	persisted, exists := persistedStates[extensionName]
	if !exists || !persisted.Installed {
		return true, false
	}

	if persisted.LastVersion != nil && *persisted.LastVersion != currentVersion {
		return false, true
	}

	return false, false
}

func parsePersistedDisabledAt(value *string) *time.Time {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}

	parsed, err := time.Parse(time.RFC3339Nano, *value)
	if err != nil {
		return nil
	}

	return &parsed
}

func formatPersistedDisabledAt(value *time.Time) *string {
	if value == nil {
		return nil
	}

	formatted := value.UTC().Format("2006-01-02T15:04:05.000Z")
	return &formatted
}
