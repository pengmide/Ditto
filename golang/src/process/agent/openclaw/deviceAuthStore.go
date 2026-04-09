/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package openclaw

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Device Auth Store for OpenClaw Gateway Authentication
//
// Based on OpenClaw's device-auth-store implementation.
// Stores device tokens for role-based authentication.
//
// Storage location: ~/.openclaw/identity/device-auth.json

const (
	deviceAuthStoreVersion = 1
	deviceAuthFile         = "device-auth.json"
)

var defaultStateDir = resolveDefaultStateDir()

// DeviceAuthEntry stores the auth token payload for a device role.
type DeviceAuthEntry struct {
	Token       string   `json:"token"`
	Role        string   `json:"role"`
	Scopes      []string `json:"scopes"`
	UpdatedAtMs int64    `json:"updatedAtMs"`
}

type deviceAuthStore struct {
	Version  int                        `json:"version"`
	DeviceID string                     `json:"deviceId"`
	Tokens   map[string]json.RawMessage `json:"tokens"`
}

type deviceAuthStoreRaw struct {
	Version  *int            `json:"version"`
	DeviceID *string         `json:"deviceId"`
	Tokens   json.RawMessage `json:"tokens"`
}

func resolveDefaultStateDir() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = ""
	}

	return filepath.Join(homeDir, ".openclaw")
}

func resolveDeviceAuthPath() string {
	// Check for OPENCLAW_STATE_DIR override.
	stateDir := strings.TrimSpace(os.Getenv("OPENCLAW_STATE_DIR"))
	if stateDir == "" {
		stateDir = defaultStateDir
	}

	return filepath.Join(stateDir, "identity", deviceAuthFile)
}

func normalizeRole(role string) string {
	return strings.TrimSpace(role)
}

func normalizeScopes(scopes []string) []string {
	if len(scopes) == 0 {
		return []string{}
	}

	seen := make(map[string]struct{}, len(scopes))
	out := make([]string, 0, len(scopes))

	for _, scope := range scopes {
		trimmed := strings.TrimSpace(scope)
		if trimmed == "" {
			continue
		}

		if _, exists := seen[trimmed]; exists {
			continue
		}

		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}

	sort.Strings(out)

	return out
}

func readStore(filePath string) *deviceAuthStore {
	if _, err := os.Stat(filePath); err != nil {
		return nil
	}

	raw, err := os.ReadFile(filePath)
	if err != nil {
		return nil
	}

	var parsed deviceAuthStoreRaw
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}

	if parsed.Version == nil || *parsed.Version != deviceAuthStoreVersion || parsed.DeviceID == nil {
		return nil
	}

	tokens := parseDeviceAuthTokens(parsed.Tokens)
	if tokens == nil {
		return nil
	}

	return &deviceAuthStore{
		Version:  *parsed.Version,
		DeviceID: *parsed.DeviceID,
		Tokens:   tokens,
	}
}

func parseDeviceAuthTokens(raw json.RawMessage) map[string]json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}

	switch trimmed[0] {
	case '{':
		var tokens map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &tokens); err != nil {
			return nil
		}

		if tokens == nil {
			return nil
		}

		return tokens
	case '[':
		var tokensList []json.RawMessage
		if err := json.Unmarshal(trimmed, &tokensList); err != nil {
			return nil
		}

		tokens := make(map[string]json.RawMessage, len(tokensList))
		for index, entry := range tokensList {
			tokens[strconv.Itoa(index)] = entry
		}

		return tokens
	default:
		return nil
	}
}

func writeStore(filePath string, store deviceAuthStore) {
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return
	}

	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		// Silently ignore write failures (EROFS, EACCES, ENOSPC, etc.)
		// The user will simply need to re-authenticate next session.
		return
	}

	if err := os.WriteFile(filePath, append(data, '\n'), 0o600); err != nil {
		// Silently ignore write failures (EROFS, EACCES, ENOSPC, etc.)
		// The user will simply need to re-authenticate next session.
		return
	}

	if err := os.Chmod(filePath, 0o600); err != nil {
		// best-effort
	}
}

func cloneTokenMap(tokens map[string]json.RawMessage) map[string]json.RawMessage {
	cloned := make(map[string]json.RawMessage, len(tokens))
	for key, value := range tokens {
		if value == nil {
			cloned[key] = nil
			continue
		}

		copied := make(json.RawMessage, len(value))
		copy(copied, value)
		cloned[key] = copied
	}

	return cloned
}

func decodeDeviceAuthEntry(raw json.RawMessage) *DeviceAuthEntry {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil
	}

	tokenRaw, exists := fields["token"]
	if !exists {
		return nil
	}

	var token string
	if err := json.Unmarshal(tokenRaw, &token); err != nil {
		return nil
	}

	entry := &DeviceAuthEntry{
		Token: token,
	}

	if roleRaw, exists := fields["role"]; exists {
		_ = json.Unmarshal(roleRaw, &entry.Role)
	}

	if scopesRaw, exists := fields["scopes"]; exists {
		_ = json.Unmarshal(scopesRaw, &entry.Scopes)
	}

	if updatedAtRaw, exists := fields["updatedAtMs"]; exists {
		_ = json.Unmarshal(updatedAtRaw, &entry.UpdatedAtMs)
	}

	return entry
}

// LoadDeviceAuthToken loads the device auth token for a specific device and role.
func LoadDeviceAuthToken(deviceID string, role string) *DeviceAuthEntry {
	filePath := resolveDeviceAuthPath()
	store := readStore(filePath)
	if store == nil {
		return nil
	}

	if store.DeviceID != deviceID {
		return nil
	}

	entry := decodeDeviceAuthEntry(store.Tokens[normalizeRole(role)])
	if entry == nil {
		return nil
	}

	return entry
}

// StoreDeviceAuthToken stores the device auth token for a specific device and role.
func StoreDeviceAuthToken(deviceID string, role string, token string, scopes []string) DeviceAuthEntry {
	filePath := resolveDeviceAuthPath()
	existing := readStore(filePath)
	normalizedRole := normalizeRole(role)

	nextTokens := make(map[string]json.RawMessage)
	if existing != nil && existing.DeviceID == deviceID && existing.Tokens != nil {
		nextTokens = cloneTokenMap(existing.Tokens)
	}

	entry := DeviceAuthEntry{
		Token:       token,
		Role:        normalizedRole,
		Scopes:      normalizeScopes(scopes),
		UpdatedAtMs: time.Now().UnixMilli(),
	}

	entryRaw, err := json.Marshal(entry)
	if err == nil {
		nextTokens[normalizedRole] = entryRaw
	}

	writeStore(filePath, deviceAuthStore{
		Version:  deviceAuthStoreVersion,
		DeviceID: deviceID,
		Tokens:   nextTokens,
	})

	return entry
}

// ClearDeviceAuthToken clears the device auth token for a specific device and role.
func ClearDeviceAuthToken(deviceID string, role string) {
	filePath := resolveDeviceAuthPath()
	store := readStore(filePath)
	if store == nil || store.DeviceID != deviceID {
		return
	}

	normalizedRole := normalizeRole(role)
	if _, exists := store.Tokens[normalizedRole]; !exists {
		return
	}

	nextTokens := cloneTokenMap(store.Tokens)
	delete(nextTokens, normalizedRole)

	writeStore(filePath, deviceAuthStore{
		Version:  deviceAuthStoreVersion,
		DeviceID: store.DeviceID,
		Tokens:   nextTokens,
	})
}
