/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package services

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
)

/**
 * OpenClaw Conflict Detector
 *
 * Detects if OpenClaw has Lark/Telegram channels enabled with the same
 * credentials as AionUi Channels, and warns the user about the conflict.
 */

type OpenClawChannelAccount struct {
	Enabled   bool    `json:"enabled"`
	AppID     *string `json:"appId,omitempty"`
	AppSecret *string `json:"appSecret,omitempty"`
	BotToken  *string `json:"botToken,omitempty"`
}

type openClawTelegramChannelConfig struct {
	Enabled  bool    `json:"enabled"`
	BotToken *string `json:"botToken,omitempty"`
}

type openClawFeishuChannelConfig struct {
	Enabled  bool                              `json:"enabled"`
	Accounts map[string]OpenClawChannelAccount `json:"accounts,omitempty"`
}

type OpenClawChannelsConfig struct {
	Telegram *openClawTelegramChannelConfig `json:"telegram,omitempty"`
	Feishu   *openClawFeishuChannelConfig   `json:"feishu,omitempty"`
}

type OpenClawConfig struct {
	Channels *OpenClawChannelsConfig `json:"channels,omitempty"`
}

type ConflictInfo struct {
	Platform           string `json:"platform"`
	OpenClawEnabled    bool   `json:"openclawEnabled"`
	CredentialMatch    bool   `json:"credentialMatch"`
	OpenClawCredential string `json:"openclawCredential"`
}

type OpenClawChannelsEnabledStatus struct {
	Lark     bool `json:"lark"`
	Telegram bool `json:"telegram"`
}

func findOpenClawConfigPath() *string {
	envPath := strings.TrimSpace(os.Getenv("OPENCLAW_CONFIG_PATH"))
	if envPath == "" {
		envPath = strings.TrimSpace(os.Getenv("CLAWDBOT_CONFIG_PATH"))
	}

	if envPath != "" {
		resolved := resolveOpenClawConflictPath(envPath)
		if openClawConflictPathExists(resolved) {
			return &resolved
		}
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = ""
	}

	stateDir := strings.TrimSpace(os.Getenv("OPENCLAW_STATE_DIR"))
	if stateDir != "" {
		stateDir = expandOpenClawConflictUserPath(stateDir)
	} else {
		stateDir = filepath.Join(homeDir, ".openclaw")
	}

	candidates := []string{
		filepath.Join(stateDir, "openclaw.json"),
		filepath.Join(stateDir, "clawdbot.json"),
		filepath.Join(homeDir, ".clawdbot", "clawdbot.json"),
	}

	for _, candidate := range candidates {
		if openClawConflictPathExists(candidate) {
			path := candidate
			return &path
		}
	}

	return nil
}

func readOpenClawConfig() *OpenClawConfig {
	configPath := findOpenClawConfigPath()
	if configPath == nil {
		return nil
	}

	content, err := os.ReadFile(*configPath)
	if err != nil {
		log.Printf("[OpenClawConflictDetector] Failed to read OpenClaw config: %v", err)
		return nil
	}

	var config OpenClawConfig
	if err := json.Unmarshal(content, &config); err != nil {
		log.Printf("[OpenClawConflictDetector] Failed to read OpenClaw config: %v", err)
		return nil
	}

	return &config
}

// DetectLarkConflict mirrors detectLarkConflict().
func DetectLarkConflict(aionuiAppID string) *ConflictInfo {
	config := readOpenClawConfig()
	if config == nil || config.Channels == nil || config.Channels.Feishu == nil {
		return nil
	}

	feishu := config.Channels.Feishu
	if !feishu.Enabled || feishu.Accounts == nil {
		return nil
	}

	for accountName, account := range feishu.Accounts {
		if !account.Enabled || account.AppID == nil || *account.AppID != aionuiAppID {
			continue
		}

		log.Printf(
			`[OpenClawConflictDetector] Lark conflict detected: OpenClaw account "%s" uses same appId: %s`,
			accountName,
			aionuiAppID,
		)

		return &ConflictInfo{
			Platform:           "lark",
			OpenClawEnabled:    true,
			CredentialMatch:    true,
			OpenClawCredential: aionuiAppID,
		}
	}

	return nil
}

// DetectTelegramConflict mirrors detectTelegramConflict().
func DetectTelegramConflict(aionuiBotToken string) *ConflictInfo {
	config := readOpenClawConfig()
	if config == nil || config.Channels == nil || config.Channels.Telegram == nil {
		return nil
	}

	telegram := config.Channels.Telegram
	if !telegram.Enabled || telegram.BotToken == nil {
		return nil
	}

	if *telegram.BotToken != aionuiBotToken {
		return nil
	}

	log.Printf("[OpenClawConflictDetector] Telegram conflict detected: OpenClaw uses same bot token")

	return &ConflictInfo{
		Platform:           "telegram",
		OpenClawEnabled:    true,
		CredentialMatch:    true,
		OpenClawCredential: openClawConflictTelegramCredentialDisplay(aionuiBotToken),
	}
}

// HasOpenClawChannelsEnabled mirrors hasOpenClawChannelsEnabled().
func HasOpenClawChannelsEnabled() OpenClawChannelsEnabledStatus {
	config := readOpenClawConfig()
	if config == nil || config.Channels == nil {
		return OpenClawChannelsEnabledStatus{
			Lark:     false,
			Telegram: false,
		}
	}

	return OpenClawChannelsEnabledStatus{
		Lark:     config.Channels.Feishu != nil && config.Channels.Feishu.Enabled,
		Telegram: config.Channels.Telegram != nil && config.Channels.Telegram.Enabled,
	}
}

// GetOpenClawConfigPath mirrors getOpenClawConfigPath().
func GetOpenClawConfigPath() *string {
	return findOpenClawConfigPath()
}

// GetConflictResolutionSteps mirrors getConflictResolutionSteps().
func GetConflictResolutionSteps(platform string) []string {
	configPath := findOpenClawConfigPath()
	platformName := "Telegram"
	configKey := "telegram"
	if platform == "lark" {
		platformName = "Feishu"
		configKey = "feishu"
	}

	editPath := ""
	if configPath != nil {
		editPath = *configPath
	}

	return []string{
		"Detected conflict: OpenClaw " + platformName + " channel is using the same credentials as AionUi.",
		"",
		"This means messages are being handled by OpenClaw, not AionUi Channels.",
		"Switching agents in AionUi will have no effect.",
		"",
		"To fix this, choose one:",
		"",
		"Option 1: Disable OpenClaw " + platformName + " channel",
		"  - Edit: " + editPath,
		"  - Set channels." + configKey + ".enabled = false",
		"  - Restart OpenClaw",
		"",
		"Option 2: Use different credentials",
		"  - Create a new " + platformName + " bot",
		"  - Configure it in AionUi Channels",
		"  - Keep OpenClaw " + platformName + " channel for other use",
		"",
		"Option 3: Use OpenClaw for " + platformName,
		"  - Disable " + platformName + " in AionUi Channels",
		"  - Use OpenClaw's native " + platformName + " integration",
	}
}

func openClawConflictPathExists(target string) bool {
	if strings.TrimSpace(target) == "" {
		return false
	}

	if _, err := os.Stat(target); err != nil {
		return false
	}

	return true
}

func resolveOpenClawConflictPath(input string) string {
	expanded := expandOpenClawConflictUserPath(input)
	if expanded == "" {
		return expanded
	}

	resolved, err := filepath.Abs(expanded)
	if err != nil {
		return filepath.Clean(expanded)
	}

	return resolved
}

func expandOpenClawConflictUserPath(input string) string {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return trimmed
	}

	if !strings.HasPrefix(trimmed, "~") {
		return trimmed
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = ""
	}

	if trimmed == "~" {
		return homeDir
	}

	if strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, "~\\") {
		return homeDir + trimmed[1:]
	}

	return trimmed
}

func openClawConflictTelegramCredentialDisplay(token string) string {
	runes := []rune(token)
	if len(runes) > 20 {
		return string(runes[:20]) + "..."
	}

	return token + "..."
}
