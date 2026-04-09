/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package api

import (
	"fmt"
	"log"
	"math/rand"
	"os"
	"strings"
	"time"

	commonUtils "ditto-golang/src/common/utils"
)

// TODO(refactor-go): Replace commonUtils.AuthType and related constants in this
// file with the mirrored Go version of @office-ai/aioncli-core.AuthType once
// that shared dependency is implemented.

const apiKeyManagerBlacklistDurationMs int64 = 90 * 1000

// ApiKeyManagerStatus mirrors the object returned by
// src/common/api/ApiKeyManager.ts getStatus().
type ApiKeyManagerStatus struct {
	AuthType    commonUtils.AuthType `json:"authType"`
	EnvKey      string               `json:"envKey"`
	Current     int                  `json:"current"`
	Total       int                  `json:"total"`
	Keys        []string             `json:"keys"`
	Blacklisted []int                `json:"blacklisted"`
}

// ApiKeyManager mirrors src/common/api/ApiKeyManager.ts ApiKeyManager.
type ApiKeyManager struct {
	keys              []string
	currentIndex      int
	authType          commonUtils.AuthType
	envKey            string
	blacklistedUntil  map[int]int64
	blacklistDuration int64
}

// NewApiKeyManager mirrors the TypeScript constructor.
func NewApiKeyManager(keysString string, authType commonUtils.AuthType) *ApiKeyManager {
	manager := &ApiKeyManager{
		currentIndex:      0,
		authType:          authType,
		envKey:            getEnvironmentKey(authType),
		blacklistedUntil:  map[int]int64{},
		blacklistDuration: apiKeyManagerBlacklistDurationMs,
	}

	manager.keys = parseKeys(keysString)
	manager.initializeWithRandomKey()

	return manager
}

func getEnvironmentKey(authType commonUtils.AuthType) string {
	switch authType {
	case commonUtils.AuthTypeUseOpenAI:
		return "OPENAI_API_KEY"
	case commonUtils.AuthTypeUseGemini:
		return "GEMINI_API_KEY"
	case commonUtils.AuthTypeUseAnthropic:
		return "ANTHROPIC_API_KEY"
	default:
		panic(fmt.Errorf("Multi-key not supported for auth type: %v", authType))
	}
}

func parseKeys(keysString string) []string {
	if keysString == "" {
		return []string{}
	}

	rawKeys := strings.FieldsFunc(keysString, func(r rune) bool {
		return r == ',' || r == '\n'
	})

	keys := make([]string, 0, len(rawKeys))
	for _, key := range rawKeys {
		trimmedKey := strings.TrimSpace(key)
		if trimmedKey != "" {
			keys = append(keys, trimmedKey)
		}
	}

	return keys
}

func (manager *ApiKeyManager) initializeWithRandomKey() {
	if !manager.HasMultipleKeys() {
		return
	}

	randomizer := rand.New(rand.NewSource(time.Now().UnixNano()))
	manager.currentIndex = randomizer.Intn(len(manager.keys))
	manager.updateEnvironment()
}

func (manager *ApiKeyManager) updateEnvironment() {
	if manager == nil || manager.envKey == "" {
		return
	}

	currentKey := manager.GetCurrentKey()
	if currentKey == "" {
		return
	}

	_ = os.Setenv(manager.envKey, currentKey)
}

// HasMultipleKeys mirrors src/common/api/ApiKeyManager.ts hasMultipleKeys().
func (manager *ApiKeyManager) HasMultipleKeys() bool {
	return manager != nil && len(manager.keys) > 1
}

// RotateKey mirrors src/common/api/ApiKeyManager.ts rotateKey().
func (manager *ApiKeyManager) RotateKey() bool {
	if !manager.HasMultipleKeys() {
		return false
	}

	manager.blacklistCurrentKey()

	availableIndex := manager.findNextAvailableKey()
	if availableIndex != -1 {
		previousIndex := manager.currentIndex
		manager.currentIndex = availableIndex
		manager.updateEnvironment()
		log.Printf(
			"[MultiKey] Rotated %v: #%d -> #%d/%d",
			manager.authType,
			previousIndex+1,
			manager.currentIndex+1,
			len(manager.keys),
		)
		return true
	}

	log.Printf("[MultiKey] All keys blacklisted for %v, falling back", manager.authType)
	return false
}

func (manager *ApiKeyManager) blacklistCurrentKey() {
	recoveryTime := time.Now().UnixMilli() + manager.blacklistDuration
	manager.blacklistedUntil[manager.currentIndex] = recoveryTime

	recoveryDate := time.UnixMilli(recoveryTime)
	log.Printf(
		"[MultiKey] Blacklisted %v key #%d until %s",
		manager.authType,
		manager.currentIndex+1,
		recoveryDate.Format(time.Kitchen),
	)
}

func (manager *ApiKeyManager) isKeyAvailable(index int) bool {
	blacklistedUntil, exists := manager.blacklistedUntil[index]
	if !exists {
		return true
	}

	if time.Now().UnixMilli() >= blacklistedUntil {
		delete(manager.blacklistedUntil, index)
		log.Printf("[MultiKey] %v key #%d recovered from blacklist", manager.authType, index+1)
		return true
	}

	return false
}

func (manager *ApiKeyManager) findNextAvailableKey() int {
	for i := 1; i < len(manager.keys); i++ {
		candidateIndex := (manager.currentIndex + i) % len(manager.keys)
		if manager.isKeyAvailable(candidateIndex) {
			return candidateIndex
		}
	}

	return -1
}

// GetStatus mirrors src/common/api/ApiKeyManager.ts getStatus().
func (manager *ApiKeyManager) GetStatus() ApiKeyManagerStatus {
	now := time.Now().UnixMilli()
	blacklisted := make([]int, 0, len(manager.blacklistedUntil))

	for index := range manager.keys {
		recoveryTime, exists := manager.blacklistedUntil[index]
		if exists && now < recoveryTime {
			blacklisted = append(blacklisted, index+1)
		}
	}

	return ApiKeyManagerStatus{
		AuthType:    manager.authType,
		EnvKey:      manager.envKey,
		Current:     manager.currentIndex + 1,
		Total:       len(manager.keys),
		Keys:        manager.keys,
		Blacklisted: blacklisted,
	}
}

// GetCurrentKey mirrors src/common/api/ApiKeyManager.ts getCurrentKey().
func (manager *ApiKeyManager) GetCurrentKey() string {
	if manager == nil || len(manager.keys) == 0 {
		return ""
	}

	if manager.currentIndex < 0 || manager.currentIndex >= len(manager.keys) {
		return ""
	}

	return manager.keys[manager.currentIndex]
}
