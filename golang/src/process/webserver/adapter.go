/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package webserver

import (
	"log"
	"net/http"

	"ditto-golang/src/common/adapter"
	"ditto-golang/src/process/webserver/websocket"
)

// TODO(refactor-go): Replace the runtime abstractions below with the concrete
// Go mirrors of the following files once they are migrated:
// - src/common/adapter/registry.ts (registerWebSocketBroadcaster, getBridgeEmitter)
// - src/process/webserver/websocket/WebSocketManager.ts (WebSocketManager class)
//
// This file intentionally mirrors the TS control flow and keeps only the
// direct dependency edges. Missing external behavior is wired through the
// runtime registration point below instead of being shimmed locally here.

// unregisterBroadcaster stores the unregister function for cleanup when server stops.
var unregisterBroadcaster adapter.Unregister

// wsManagerInstance is the module-level reference so cleanupWebAdapter can destroy
// the heartbeat timer, which would otherwise keep the event loop alive after shutdown.
var wsManagerInstance *websocket.WebSocketManager

// WebSocketUpgrader mirrors the WebSocketServer/upgrader type from the TS source.
// TODO(refactor-go): This should be provided by the actual WebSocket implementation.
type WebSocketUpgrader interface {
	// Upgrade upgrades an HTTP connection to WebSocket
	Upgrade(w http.ResponseWriter, r *http.Request, responseHeader http.Header) (websocket.WebSocketConn, error)
}

// InitWebAdapter initializes the Web adapter - establishing bridge communication
// between WebSocket and platform bridge.
//
// 注意：不再调用 bridge.adapter()，而是注册到主适配器
// Note: No longer calling bridge.adapter(), instead registering with main adapter
// 这样可以避免覆盖 Electron IPC 适配器
// This avoids overwriting the Electron IPC adapter
func InitWebAdapter(upgrader websocket.WebSocketUpgrader) {
	wsManager := websocket.NewWebSocketManager(upgrader)
	wsManagerInstance = wsManager
	wsManager.Initialize()

	// 注册 WebSocket 广播函数到主适配器
	// Register WebSocket broadcast function to main adapter
	unregisterBroadcaster = adapter.RegisterWebSocketBroadcaster(func(name string, data any) {
		wsManager.Broadcast(name, data)
	})

	// 设置 WebSocket 消息处理器，将消息转发到 bridge emitter
	// Setup WebSocket message handler to forward messages to bridge emitter
	wsManager.SetupConnectionHandler(func(name string, data any, _ws websocket.WebSocketConn) {
		emitter := adapter.GetBridgeEmitter()
		if emitter != nil {
			emitter.Emit(name, data)
		} else {
			log.Printf("[adapter] Bridge emitter not set, message dropped: %s", name)
		}
	})
}

// CleanupWebAdapter cleans up the Web adapter (called when server stops).
func CleanupWebAdapter() {
	if unregisterBroadcaster != nil {
		unregisterBroadcaster()
		unregisterBroadcaster = nil
	}

	// Destroy the WebSocket manager to clear the heartbeat setInterval,
	// which would otherwise keep the event loop alive after shutdown.
	if wsManagerInstance != nil {
		wsManagerInstance.Destroy()
		wsManagerInstance = nil
	}
}
