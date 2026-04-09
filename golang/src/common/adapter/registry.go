/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package adapter

import (
	"log"
	"sync"
)

// TODO(refactor-go): Replace the file-local registry abstractions below with
// the concrete Go mirrors consumed by the main/standalone adapter ports.
// This file intentionally preserves only the shared registry state from
// src/common/adapter/registry.ts without adding local shims for missing
// external runtimes.

// WebSocketBroadcastFn mirrors the broadcaster callback stored in registry.ts.
type WebSocketBroadcastFn func(name string, data any)

// RegistryBridgeEmitter mirrors the shared bridge emitter reference stored in
// registry.ts.
type RegistryBridgeEmitter interface {
	Emit(name string, data any)
}

// Unregister removes a previously registered broadcaster.
type Unregister func()

type webSocketBroadcasterEntry struct {
	id int64
	fn WebSocketBroadcastFn
}

var (
	registryMu             sync.RWMutex
	webSocketBroadcasters  []webSocketBroadcasterEntry
	bridgeEmitter          RegistryBridgeEmitter
	nextBroadcasterEntryID int64
)

// RegisterWebSocketBroadcaster mirrors registerWebSocketBroadcaster() from the
// TS source and returns an idempotent unregister callback.
func RegisterWebSocketBroadcaster(fn WebSocketBroadcastFn) Unregister {
	registryMu.Lock()
	entryID := nextBroadcasterEntryID
	nextBroadcasterEntryID++
	webSocketBroadcasters = append(webSocketBroadcasters, webSocketBroadcasterEntry{
		id: entryID,
		fn: fn,
	})
	registryMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			registryMu.Lock()
			defer registryMu.Unlock()

			for idx, entry := range webSocketBroadcasters {
				if entry.id != entryID {
					continue
				}

				webSocketBroadcasters = append(webSocketBroadcasters[:idx], webSocketBroadcasters[idx+1:]...)
				return
			}
		})
	}
}

// BroadcastToAll mirrors broadcastToAll() from the TS source.
func BroadcastToAll(name string, data any) {
	registryMu.RLock()
	broadcasters := append([]webSocketBroadcasterEntry(nil), webSocketBroadcasters...)
	registryMu.RUnlock()

	for _, broadcaster := range broadcasters {
		if broadcaster.fn == nil {
			continue
		}

		func(fn WebSocketBroadcastFn) {
			defer func() {
				if recovered := recover(); recovered != nil {
					log.Printf("[registry] WebSocket broadcast error: %v", recovered)
				}
			}()

			fn(name, data)
		}(broadcaster.fn)
	}
}

// GetBridgeEmitter mirrors getBridgeEmitter() from the TS source.
func GetBridgeEmitter() RegistryBridgeEmitter {
	registryMu.RLock()
	defer registryMu.RUnlock()

	return bridgeEmitter
}

// SetBridgeEmitter mirrors setBridgeEmitter() from the TS source.
func SetBridgeEmitter(emitter RegistryBridgeEmitter) {
	registryMu.Lock()
	bridgeEmitter = emitter
	registryMu.Unlock()
}
