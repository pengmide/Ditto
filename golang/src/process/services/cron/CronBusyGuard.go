/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package cron

import (
	"fmt"
	"sync"
	"time"
)

const (
	defaultWaitForIdleTimeoutMs = int64(60000)
	waitForIdlePollIntervalMs   = int64(1000)
	defaultCleanupOlderThanMs   = int64(3600000)
)

// ConversationState tracks busy/idle state for a conversation.
type ConversationState struct {
	IsProcessing bool
	LastActiveAt int64
}

// IdleCallback is fired once a conversation becomes idle.
type IdleCallback func()

// CronBusyGuard tracks conversation busy state for cron execution.
type CronBusyGuard struct {
	mu            sync.RWMutex
	states        map[string]ConversationState
	idleCallbacks map[string][]IdleCallback
}

// NewCronBusyGuard creates a guard with initialized state maps.
func NewCronBusyGuard() *CronBusyGuard {
	return &CronBusyGuard{
		states:        make(map[string]ConversationState),
		idleCallbacks: make(map[string][]IdleCallback),
	}
}

// IsProcessing reports whether a conversation is currently processing.
func (guard *CronBusyGuard) IsProcessing(conversationID string) bool {
	guard.mu.RLock()
	defer guard.mu.RUnlock()

	state, exists := guard.states[conversationID]
	return exists && state.IsProcessing
}

// SetProcessing sets the busy state for a conversation.
func (guard *CronBusyGuard) SetProcessing(conversationID string, value bool) {
	guard.mu.Lock()

	state, exists := guard.states[conversationID]
	if !exists {
		state = ConversationState{
			IsProcessing: false,
			LastActiveAt: 0,
		}
	}

	state.IsProcessing = value
	if value {
		state.LastActiveAt = time.Now().UnixMilli()
	}

	guard.states[conversationID] = state

	var callbacks []IdleCallback
	if !value {
		callbacks = guard.idleCallbacks[conversationID]
		delete(guard.idleCallbacks, conversationID)
	}

	guard.mu.Unlock()

	for _, callback := range callbacks {
		callback()
	}
}

// OnceIdle registers a one-time callback for when a conversation becomes idle.
func (guard *CronBusyGuard) OnceIdle(conversationID string, callback IdleCallback) {
	guard.mu.Lock()

	state, exists := guard.states[conversationID]
	if !exists || !state.IsProcessing {
		guard.mu.Unlock()
		callback()
		return
	}

	guard.idleCallbacks[conversationID] = append(guard.idleCallbacks[conversationID], callback)
	guard.mu.Unlock()
}

// GetLastActiveAt returns the last active timestamp for a conversation.
func (guard *CronBusyGuard) GetLastActiveAt(conversationID string) *int64 {
	guard.mu.RLock()
	defer guard.mu.RUnlock()

	state, exists := guard.states[conversationID]
	if !exists {
		return nil
	}

	lastActiveAt := state.LastActiveAt
	return &lastActiveAt
}

// WaitForIdle waits until a conversation becomes idle or times out.
func (guard *CronBusyGuard) WaitForIdle(conversationID string, timeoutMs ...int64) error {
	effectiveTimeoutMs := defaultWaitForIdleTimeoutMs
	if len(timeoutMs) > 0 {
		effectiveTimeoutMs = timeoutMs[0]
	}

	start := time.Now().UnixMilli()

	for guard.IsProcessing(conversationID) {
		if time.Now().UnixMilli()-start > effectiveTimeoutMs {
			return fmt.Errorf("Timeout waiting for conversation %s to be idle", conversationID)
		}

		time.Sleep(time.Duration(waitForIdlePollIntervalMs) * time.Millisecond)
	}

	return nil
}

// GetAllStates returns a copy of all tracked conversation states.
func (guard *CronBusyGuard) GetAllStates() map[string]ConversationState {
	guard.mu.RLock()
	defer guard.mu.RUnlock()

	states := make(map[string]ConversationState, len(guard.states))
	for id, state := range guard.states {
		states[id] = state
	}

	return states
}

// Cleanup removes stale idle states older than the provided threshold.
func (guard *CronBusyGuard) Cleanup(olderThanMs ...int64) {
	effectiveOlderThanMs := defaultCleanupOlderThanMs
	if len(olderThanMs) > 0 {
		effectiveOlderThanMs = olderThanMs[0]
	}

	now := time.Now().UnixMilli()

	guard.mu.Lock()
	defer guard.mu.Unlock()

	for id, state := range guard.states {
		if !state.IsProcessing && now-state.LastActiveAt > effectiveOlderThanMs {
			delete(guard.states, id)
		}
	}
}

// Remove deletes state for a specific conversation.
func (guard *CronBusyGuard) Remove(conversationID string) {
	guard.mu.Lock()
	defer guard.mu.Unlock()

	delete(guard.states, conversationID)
}

// Clear removes all tracked states.
func (guard *CronBusyGuard) Clear() {
	guard.mu.Lock()
	defer guard.mu.Unlock()

	guard.states = make(map[string]ConversationState)
}

// CronBusyGuardInstance is the shared singleton guard used across cron services.
var CronBusyGuardInstance = NewCronBusyGuard()
