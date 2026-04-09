/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package services

import (
	"fmt"
	"os"
	"sync"
	"time"
)

// GeminiSubscriptionStatus mirrors
// src/process/services/geminiSubscription.ts GeminiSubscriptionStatus.
type GeminiSubscriptionStatus struct {
	IsSubscriber bool    `json:"isSubscriber"`
	Tier         *string `json:"tier,omitempty"`
	LastChecked  int64   `json:"lastChecked"`
	Message      *string `json:"message,omitempty"`
}

const (
	geminiSubscriptionCacheTTL         = 5 * time.Minute
	geminiSubscriptionDefaultCacheKey  = "default"
	geminiSubscriptionUnknownTierValue = "unknown"
)

type geminiSubscriptionCacheEntry struct {
	Status    GeminiSubscriptionStatus
	ExpiresAt int64
}

type geminiSubscriptionPendingRequest struct {
	done   chan struct{}
	status GeminiSubscriptionStatus
	err    error
}

// Temporary injection points for the Go mirror of @office-ai/aioncli-core.
// This file keeps only direct dependency edges and does not implement local
// OAuth behavior.
var (
	geminiSubscriptionStorageGetOAuthCredsPath func() string
	geminiSubscriptionGetOauthInfoWithCache    func(proxy *string) (any, error)

	geminiSubscriptionRuntimeMu     sync.Mutex
	geminiSubscriptionStatusCache   = map[string]geminiSubscriptionCacheEntry{}
	geminiSubscriptionPendingLookup = map[string]*geminiSubscriptionPendingRequest{}
)

// fetchSubscriptionStatus mirrors the internal helper from the TypeScript
// source. It checks subscription status without triggering the login flow.
func fetchSubscriptionStatus(proxy *string) GeminiSubscriptionStatus {
	credsPath, err := geminiSubscriptionGetOAuthCredsPath()
	if err != nil {
		return geminiSubscriptionErrorStatus(err)
	}

	if _, err := os.Stat(credsPath); err != nil {
		if os.IsNotExist(err) {
			return geminiSubscriptionStatusWithMessage("OAuth credentials file not found")
		}

		return geminiSubscriptionErrorStatus(err)
	}

	oauthInfo, err := geminiSubscriptionFetchOauthInfoWithCache(proxy)
	if err != nil {
		return geminiSubscriptionErrorStatus(err)
	}

	if !geminiSubscriptionHasValue(oauthInfo) {
		return geminiSubscriptionStatusWithMessage("No valid cached credentials")
	}

	// Has valid credentials, but we can't check actual subscription without
	// triggering login. Preserve the TS behavior and return unknown.
	return GeminiSubscriptionStatus{
		IsSubscriber: false,
		Tier:         geminiSubscriptionStringPointer(geminiSubscriptionUnknownTierValue),
		LastChecked:  time.Now().UnixMilli(),
	}
}

// GetGeminiSubscriptionStatus mirrors
// src/process/services/geminiSubscription.ts getGeminiSubscriptionStatus().
func GetGeminiSubscriptionStatus(proxy *string) (GeminiSubscriptionStatus, error) {
	cacheKey := geminiSubscriptionCacheKey(proxy)
	now := time.Now().UnixMilli()

	geminiSubscriptionRuntimeMu.Lock()
	if cached, exists := geminiSubscriptionStatusCache[cacheKey]; exists && cached.ExpiresAt > now {
		geminiSubscriptionRuntimeMu.Unlock()
		return cached.Status, nil
	}

	if pending, exists := geminiSubscriptionPendingLookup[cacheKey]; exists {
		geminiSubscriptionRuntimeMu.Unlock()
		<-pending.done
		return pending.status, pending.err
	}

	pending := &geminiSubscriptionPendingRequest{
		done: make(chan struct{}),
	}
	geminiSubscriptionPendingLookup[cacheKey] = pending
	geminiSubscriptionRuntimeMu.Unlock()

	status := fetchSubscriptionStatus(proxy)

	geminiSubscriptionRuntimeMu.Lock()
	geminiSubscriptionStatusCache[cacheKey] = geminiSubscriptionCacheEntry{
		Status:    status,
		ExpiresAt: time.Now().Add(geminiSubscriptionCacheTTL).UnixMilli(),
	}
	pending.status = status
	pending.err = nil
	delete(geminiSubscriptionPendingLookup, cacheKey)
	close(pending.done)
	geminiSubscriptionRuntimeMu.Unlock()

	return status, nil
}

func geminiSubscriptionGetOAuthCredsPath() (string, error) {
	if geminiSubscriptionStorageGetOAuthCredsPath == nil {
		return "", geminiSubscriptionTodo(
			"wire @office-ai/aioncli-core.Storage.getOAuthCredsPath() before using GetGeminiSubscriptionStatus",
		)
	}

	return geminiSubscriptionStorageGetOAuthCredsPath(), nil
}

func geminiSubscriptionFetchOauthInfoWithCache(proxy *string) (any, error) {
	if geminiSubscriptionGetOauthInfoWithCache == nil {
		return nil, geminiSubscriptionTodo(
			"wire @office-ai/aioncli-core.getOauthInfoWithCache() before using GetGeminiSubscriptionStatus",
		)
	}

	return geminiSubscriptionGetOauthInfoWithCache(proxy)
}

func geminiSubscriptionCacheKey(proxy *string) string {
	if proxy == nil || *proxy == "" {
		return geminiSubscriptionDefaultCacheKey
	}

	return *proxy
}

func geminiSubscriptionStatusWithMessage(message string) GeminiSubscriptionStatus {
	return GeminiSubscriptionStatus{
		IsSubscriber: false,
		Tier:         geminiSubscriptionStringPointer(geminiSubscriptionUnknownTierValue),
		LastChecked:  time.Now().UnixMilli(),
		Message:      geminiSubscriptionStringPointer(message),
	}
}

func geminiSubscriptionErrorStatus(err error) GeminiSubscriptionStatus {
	if err == nil {
		return geminiSubscriptionStatusWithMessage("")
	}

	return geminiSubscriptionStatusWithMessage(err.Error())
}

func geminiSubscriptionHasValue(value any) bool {
	return value != nil
}

func geminiSubscriptionStringPointer(value string) *string {
	return &value
}

func geminiSubscriptionTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
