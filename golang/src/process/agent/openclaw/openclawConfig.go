/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package openclaw

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// OpenClaw Config Reader
//
// Reads OpenClaw configuration from ~/.openclaw/openclaw.json
// to get gateway auth settings.

const (
	defaultGatewayPort = 18789
	configFilename     = "openclaw.json"
)

var (
	defaultOpenClawStateDir = resolveDefaultOpenClawStateDir()
	legacyConfigFilenames   = []string{"clawdbot.json", "moltbot.json", "moldbot.json"}
)

// OpenClawGatewayAuth stores gateway auth settings from the config file.
type OpenClawGatewayAuth struct {
	Mode     *string `json:"mode,omitempty"`
	Token    *string `json:"token,omitempty"`
	Password *string `json:"password,omitempty"`
}

// OpenClawGatewayConfig stores gateway settings from the config file.
type OpenClawGatewayConfig struct {
	Port *float64             `json:"port,omitempty"`
	Auth *OpenClawGatewayAuth `json:"auth,omitempty"`
}

// OpenClawConfig stores the OpenClaw config file structure.
type OpenClawConfig struct {
	Gateway *OpenClawGatewayConfig `json:"gateway,omitempty"`
}

func resolveDefaultOpenClawStateDir() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = ""
	}

	return filepath.Join(homeDir, ".openclaw")
}

// Resolve the state directory (default: ~/.openclaw).
func resolveStateDir() string {
	override := strings.TrimSpace(os.Getenv("OPENCLAW_STATE_DIR"))
	if override == "" {
		override = strings.TrimSpace(os.Getenv("CLAWDBOT_STATE_DIR"))
	}

	if override != "" {
		return resolveUserPath(override)
	}

	newDir := defaultOpenClawStateDir
	legacyDirs := buildLegacyStateDirs()

	if pathExists(newDir) {
		return newDir
	}

	for _, legacyDir := range legacyDirs {
		if pathExists(legacyDir) {
			return legacyDir
		}
	}

	return newDir
}

func buildLegacyStateDirs() []string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = ""
	}

	return []string{
		filepath.Join(homeDir, ".clawdbot"),
		filepath.Join(homeDir, ".moltbot"),
		filepath.Join(homeDir, ".moldbot"),
	}
}

func pathExists(target string) bool {
	if _, err := os.Stat(target); err != nil {
		return false
	}

	return true
}

// Resolve user path (expand ~ to home directory).
func resolveUserPath(input string) string {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return trimmed
	}

	resolvedInput := trimmed
	if strings.HasPrefix(trimmed, "~") {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			homeDir = ""
		}

		if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, "~\\") {
			resolvedInput = homeDir + trimmed[1:]
		}
	}

	absolutePath, err := filepath.Abs(resolvedInput)
	if err != nil {
		return filepath.Clean(resolvedInput)
	}

	return absolutePath
}

// Find the config file path.
func findConfigPath() *string {
	override := strings.TrimSpace(os.Getenv("OPENCLAW_CONFIG_PATH"))
	if override != "" {
		path := resolveUserPath(override)
		return &path
	}

	stateDir := resolveStateDir()
	candidates := make([]string, 0, 1+len(legacyConfigFilenames))
	candidates = append(candidates, filepath.Join(stateDir, configFilename))
	for _, name := range legacyConfigFilenames {
		candidates = append(candidates, filepath.Join(stateDir, name))
	}

	for _, candidate := range candidates {
		if pathExists(candidate) {
			path := candidate
			return &path
		}
	}

	return nil
}

func parseOpenClawConfig(content string) (*OpenClawConfig, error) {
	parsed, err := parseJSONValue(content)
	if err != nil {
		cleanContent := stripJSONComments(content)
		parsed, err = parseJSONValue(cleanContent)
		if err != nil {
			return nil, err
		}
	}

	return normalizeOpenClawConfig(parsed), nil
}

func parseJSONValue(content string) (any, error) {
	var parsed any
	if err := json.Unmarshal([]byte(content), &parsed); err != nil {
		return nil, err
	}

	return parsed, nil
}

func normalizeOpenClawConfig(value any) *OpenClawConfig {
	config := &OpenClawConfig{}

	object, ok := value.(map[string]any)
	if !ok {
		return config
	}

	gatewayValue, exists := object["gateway"]
	if !exists {
		return config
	}

	config.Gateway = normalizeOpenClawGatewayConfig(gatewayValue)

	return config
}

func normalizeOpenClawGatewayConfig(value any) *OpenClawGatewayConfig {
	if value == nil {
		return nil
	}

	config := &OpenClawGatewayConfig{}

	object, ok := value.(map[string]any)
	if !ok {
		return config
	}

	if portValue, exists := object["port"]; exists {
		if port, ok := portValue.(float64); ok {
			config.Port = &port
		}
	}

	if authValue, exists := object["auth"]; exists {
		config.Auth = normalizeOpenClawGatewayAuth(authValue)
	}

	return config
}

func normalizeOpenClawGatewayAuth(value any) *OpenClawGatewayAuth {
	if value == nil {
		return nil
	}

	auth := &OpenClawGatewayAuth{}

	object, ok := value.(map[string]any)
	if !ok {
		return auth
	}

	if modeValue, exists := object["mode"]; exists {
		if mode, ok := modeValue.(string); ok {
			auth.Mode = &mode
		}
	}

	if tokenValue, exists := object["token"]; exists {
		if token, ok := tokenValue.(string); ok {
			auth.Token = &token
		}
	}

	if passwordValue, exists := object["password"]; exists {
		if password, ok := passwordValue.(string); ok {
			auth.Password = &password
		}
	}

	return auth
}

func stripJSONComments(content string) string {
	var builder strings.Builder
	builder.Grow(len(content))

	inString := false
	escaped := false
	inLineComment := false
	inBlockComment := false

	for index := 0; index < len(content); index++ {
		char := content[index]

		if inLineComment {
			if char == '\n' || char == '\r' {
				inLineComment = false
				builder.WriteByte(char)
			}
			continue
		}

		if inBlockComment {
			if char == '*' && index+1 < len(content) && content[index+1] == '/' {
				inBlockComment = false
				index++
			}
			continue
		}

		if inString {
			builder.WriteByte(char)
			if escaped {
				escaped = false
				continue
			}

			if char == '\\' {
				escaped = true
				continue
			}

			if char == '"' {
				inString = false
			}
			continue
		}

		if char == '"' {
			inString = true
			builder.WriteByte(char)
			continue
		}

		if char == '/' && index+1 < len(content) {
			next := content[index+1]
			if next == '/' {
				inLineComment = true
				index++
				continue
			}

			if next == '*' {
				inBlockComment = true
				index++
				continue
			}
		}

		builder.WriteByte(char)
	}

	return builder.String()
}

// ReadOpenClawConfig reads OpenClaw config from file.
func ReadOpenClawConfig() *OpenClawConfig {
	configPath := findConfigPath()
	if configPath == nil {
		return nil
	}

	content, err := os.ReadFile(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[OpenClawConfig] Failed to read config: %v\n", err)
		return nil
	}

	config, err := parseOpenClawConfig(string(content))
	if err != nil {
		fmt.Fprintf(os.Stderr, "[OpenClawConfig] Failed to read config: %v\n", err)
		return nil
	}

	return config
}

// GetGatewayAuthFromConfig gets gateway auth settings from config.
func GetGatewayAuthFromConfig() *OpenClawGatewayAuth {
	config := ReadOpenClawConfig()
	if config == nil || config.Gateway == nil || config.Gateway.Auth == nil {
		return nil
	}

	return config.Gateway.Auth
}

// GetGatewayAuthToken gets gateway auth token from config.
func GetGatewayAuthToken() *string {
	auth := GetGatewayAuthFromConfig()
	if auth != nil && auth.Mode != nil && *auth.Mode == "token" && auth.Token != nil && *auth.Token != "" {
		return auth.Token
	}

	return nil
}

// GetGatewayAuthPassword gets gateway auth password from config.
func GetGatewayAuthPassword() *string {
	auth := GetGatewayAuthFromConfig()
	if auth != nil && auth.Mode != nil && *auth.Mode == "password" && auth.Password != nil && *auth.Password != "" {
		return auth.Password
	}

	return nil
}

// GetGatewayPort gets gateway port from config.
func GetGatewayPort() int {
	config := ReadOpenClawConfig()
	if config == nil || config.Gateway == nil || config.Gateway.Port == nil {
		return defaultGatewayPort
	}

	port := *config.Gateway.Port
	if !math.IsNaN(port) && !math.IsInf(port, 0) && port > 0 {
		return int(port)
	}

	return defaultGatewayPort
}
