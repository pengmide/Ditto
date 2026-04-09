/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package cron

import (
	"crypto/sha256"
	"encoding/hex"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	adapter "ditto-golang/src/common/adapter"
	commonutils "ditto-golang/src/common/utils"
)

const skillSuggestFilename = "SKILL_SUGGEST.md"

var skillSuggestRetryDelays = []time.Duration{
	1 * time.Second,
	2 * time.Second,
	3 * time.Second,
}

type skillSuggestWatchEntry struct {
	JobID         string
	Workspace     string
	LastHash      *string
	OnFirstFinish func() error
}

// skillSuggestWatcher mirrors the internal TypeScript watcher class.
type skillSuggestWatcher struct {
	mu      sync.RWMutex
	entries map[string]*skillSuggestWatchEntry
}

// SkillSuggestWatcher mirrors the exported TypeScript singleton
// `skillSuggestWatcher`.
var SkillSuggestWatcher = newSkillSuggestWatcher()

func newSkillSuggestWatcher() *skillSuggestWatcher {
	return &skillSuggestWatcher{
		entries: make(map[string]*skillSuggestWatchEntry),
	}
}

// Register registers a conversation for SKILL_SUGGEST.md monitoring.
func (watcher *skillSuggestWatcher) Register(
	conversationID string,
	jobID string,
	workspace string,
	onFirstFinish func() error,
) {
	watcher.mu.Lock()
	defer watcher.mu.Unlock()

	if _, exists := watcher.entries[conversationID]; exists {
		return
	}

	watcher.entries[conversationID] = &skillSuggestWatchEntry{
		JobID:         jobID,
		Workspace:     workspace,
		LastHash:      nil,
		OnFirstFinish: onFirstFinish,
	}
}

// Unregister unregisters a conversation watcher entry.
func (watcher *skillSuggestWatcher) Unregister(conversationID string) {
	watcher.mu.Lock()
	delete(watcher.entries, conversationID)
	watcher.mu.Unlock()
}

// Has reports whether a conversation is registered.
func (watcher *skillSuggestWatcher) Has(conversationID string) bool {
	watcher.mu.RLock()
	_, exists := watcher.entries[conversationID]
	watcher.mu.RUnlock()
	return exists
}

// SetLastHash updates the last emitted content hash for a conversation.
func (watcher *skillSuggestWatcher) SetLastHash(conversationID string, hash string) {
	watcher.mu.Lock()
	defer watcher.mu.Unlock()

	entry := watcher.entries[conversationID]
	if entry == nil {
		return
	}

	clonedHash := hash
	entry.LastHash = &clonedHash
}

// GetLastHash returns the last emitted content hash for a conversation.
func (watcher *skillSuggestWatcher) GetLastHash(conversationID string) *string {
	watcher.mu.RLock()
	defer watcher.mu.RUnlock()

	entry := watcher.entries[conversationID]
	if entry == nil || entry.LastHash == nil {
		return nil
	}

	clonedHash := *entry.LastHash
	return &clonedHash
}

// OnFinish is called when an agent turn finishes for a watched conversation.
func (watcher *skillSuggestWatcher) OnFinish(conversationID string) {
	watcher.mu.Lock()
	entry := watcher.entries[conversationID]
	if entry == nil {
		watcher.mu.Unlock()
		return
	}

	callback := entry.OnFirstFinish
	if callback != nil {
		entry.OnFirstFinish = nil
	}
	watcher.mu.Unlock()

	if callback != nil {
		go func() {
			if err := callback(); err != nil {
				log.Printf(
					"[SkillSuggestWatcher] onFirstFinish callback failed for %s: %v",
					conversationID,
					err,
				)
			}
		}()
		return
	}

	watcher.checkWithRetry(conversationID, entry, 0)
}

func (watcher *skillSuggestWatcher) checkWithRetry(
	conversationID string,
	entry *skillSuggestWatchEntry,
	attempt int,
) {
	if attempt >= len(skillSuggestRetryDelays) {
		return
	}

	time.AfterFunc(skillSuggestRetryDelays[attempt], func() {
		found := watcher.checkAndEmit(conversationID, entry)
		if !found && attempt < len(skillSuggestRetryDelays)-1 {
			watcher.checkWithRetry(conversationID, entry, attempt+1)
		}
	})
}

func (watcher *skillSuggestWatcher) checkAndEmit(
	conversationID string,
	entry *skillSuggestWatchEntry,
) bool {
	filePath := filepath.Join(entry.Workspace, skillSuggestFilename)
	contentBytes, err := os.ReadFile(filePath)
	if err != nil {
		return false
	}

	content := string(contentBytes)
	if strings.TrimSpace(content) == "" {
		return false
	}

	hasSkill, err := HasCronSkillFile(entry.JobID)
	if err != nil {
		log.Printf("[SkillSuggestWatcher] Failed to check SKILL.md for job %s: %v", entry.JobID, err)
	}
	if hasSkill {
		watcher.Unregister(conversationID)
		return true
	}

	hash := skillSuggestContentHash(content)

	watcher.mu.RLock()
	lastHash := entry.LastHash
	watcher.mu.RUnlock()
	if lastHash != nil && *lastHash == hash {
		return true
	}

	validated := ValidateSkillContent(content)
	if validated == nil {
		log.Printf(
			"[SkillSuggestWatcher] %s validation failed for job %s",
			skillSuggestFilename,
			entry.JobID,
		)
		return true
	}

	watcher.mu.Lock()
	clonedHash := hash
	entry.LastHash = &clonedHash
	watcher.mu.Unlock()

	message := adapter.IResponseMessage{
		Type:           "skill_suggest",
		ConversationID: conversationID,
		MsgID:          commonutils.UUID(),
		Data: map[string]any{
			"cronJobId":    entry.JobID,
			"name":         validated.Name,
			"description":  validated.Description,
			"skillContent": content,
		},
	}

	watcher.emitSkillSuggest(message)

	log.Printf(
		"[SkillSuggestWatcher] Emitted skill_suggest for job %s, conversation %s",
		entry.JobID,
		conversationID,
	)

	return true
}

func (watcher *skillSuggestWatcher) emitSkillSuggest(message adapter.IResponseMessage) {
	if err := adapter.Conversation.ResponseStream.Emit(message); err != nil {
		log.Printf("[SkillSuggestWatcher] Failed to emit chat response stream: %v", err)
	}
	if err := adapter.GeminiConversation.ResponseStream.Emit(message); err != nil {
		log.Printf("[SkillSuggestWatcher] Failed to emit gemini response stream: %v", err)
	}
	if err := adapter.AcpConversation.ResponseStream.Emit(message); err != nil {
		log.Printf("[SkillSuggestWatcher] Failed to emit acp response stream: %v", err)
	}
	if err := adapter.OpenclawConversation.ResponseStream.Emit(message); err != nil {
		log.Printf("[SkillSuggestWatcher] Failed to emit openclaw response stream: %v", err)
	}
}

func skillSuggestContentHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}
