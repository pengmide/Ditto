/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package websocket

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"ditto-golang/src/common/adapter"
	authmiddleware "ditto-golang/src/process/webserver/auth/middleware"
	webconfig "ditto-golang/src/process/webserver/config"
)

// TODO(refactor-go): WebSocketConn is a placeholder interface for WebSocket connections.
// This should be replaced with the actual WebSocket implementation from:
// - golang/src/process/webserver/websocket/adapter.go (WebSocket adapter)
// - or external library like gorilla/websocket
//
// This interface mirrors the WebSocket API from the 'ws' npm package used in TS.
type WebSocketConn interface {
	// ReadMessage reads a message from the connection
	ReadMessage() (messageType int, data []byte, err error)
	// WriteMessage writes a message to the connection
	WriteMessage(messageType int, data []byte) error
	// Close closes the connection
	Close() error
	// SetCloseHandler sets the handler for close messages
	SetCloseHandler(handler func(code int, text string) error)
	// SetReadLimit sets the maximum size for a message read from the peer
	SetReadLimit(limit int64)
}

// TODO(refactor-go): WebSocketUpgrader is a placeholder interface for upgrading HTTP to WebSocket.
// This should be replaced with the actual WebSocket upgrader implementation.
type WebSocketUpgrader interface {
	Upgrade(w http.ResponseWriter, r *http.Request, responseHeader http.Header) (WebSocketConn, error)
}

// ClientInfo mirrors the ClientInfo interface from the TS source.
type ClientInfo struct {
	Token    string
	LastPing int64
}

// WebSocketManager manages client connections, heartbeat detection, and message handling.
// Mirrors the WebSocketManager class from src/process/webserver/websocket/WebSocketManager.ts
type WebSocketManager struct {
	wss            WebSocketUpgrader
	clients        map[WebSocketConn]*ClientInfo
	clientsMu      sync.RWMutex
	heartbeatTimer *time.Ticker
	heartbeatStop  chan struct{}
	onMessage      OnMessageCallback
}

// NewWebSocketManager creates a new WebSocketManager instance.
func NewWebSocketManager(upgrader WebSocketUpgrader) *WebSocketManager {
	return &WebSocketManager{
		wss:           upgrader,
		clients:       make(map[WebSocketConn]*ClientInfo),
		heartbeatStop: make(chan struct{}),
	}
}

// Initialize initializes the WebSocket manager.
func (manager *WebSocketManager) Initialize() {
	manager.startHeartbeat()
	log.Println("[WebSocketManager] Initialized")
}

// OnMessageCallback is the callback type for message handling.
type OnMessageCallback func(name string, data any, ws WebSocketConn)

// SetupConnectionHandler sets up the connection handler.
func (manager *WebSocketManager) SetupConnectionHandler(onMessage OnMessageCallback) {
	manager.onMessage = onMessage
}

// HandleConnection exposes the external HTTP upgrade entrypoint while keeping
// the mirrored connection lifecycle inside this file.
func (manager *WebSocketManager) HandleConnection(ws WebSocketConn, req *http.Request) {
	if manager == nil || ws == nil || req == nil {
		return
	}

	onMessage := manager.onMessage
	if onMessage == nil {
		onMessage = func(string, any, WebSocketConn) {}
	}

	manager.handleConnection(ws, req, onMessage)
}

// handleConnection handles a new WebSocket connection.
// Mirrors the connection handler logic from setupConnectionHandler in the TS source.
func (manager *WebSocketManager) handleConnection(ws WebSocketConn, req *http.Request, onMessage OnMessageCallback) {
	// Buffer messages that arrive before async auth completes
	pendingMessages := [][]byte{}
	bufferMessage := func(raw []byte) {
		pendingMessages = append(pendingMessages, raw)
	}

	// Set up temporary message handler to buffer messages
	ws.SetReadLimit(512 * 1024) // 512KB limit

	// Extract token from request
	token := authmiddleware.TokenMiddleware.ExtractWebSocketToken(req)

	if !manager.validateConnection(ws, token) {
		ws.Close()
		return
	}

	manager.addClient(ws, *token)
	manager.setupMessageHandler(ws, onMessage)
	manager.setupCloseHandler(ws)
	manager.setupErrorHandler(ws)

	// Replay any messages that arrived during auth validation
	for _, raw := range pendingMessages {
		manager.handleRawMessage(ws, raw, onMessage)
	}

	// TODO(refactor-go): Remove the temporary buffer message handler
	// In Go, we need to handle this differently since we can't dynamically add/remove
	// handlers like in Node.js
	_ = bufferMessage

	log.Println("[WebSocketManager] Client connected")
}

// validateConnection validates the WebSocket connection.
func (manager *WebSocketManager) validateConnection(ws WebSocketConn, token *string) bool {
	if token == nil {
		// Send close message with policy violation code
		// TODO(refactor-go): WebSocket close codes need proper implementation
		// websocket.CloseMessage = 8, websocket.FormatCloseMessage needs replacement
		log.Println("[WebSocketManager] No token provided, closing connection")
		ws.Close()
		return false
	}

	if !authmiddleware.TokenMiddleware.ValidateWebSocketToken(token) {
		// Send auth-expired before closing so the client can redirect to login
		// instead of entering an infinite reconnection loop.
		authExpiredMsg := map[string]any{
			"name": "auth-expired",
			"data": map[string]string{"message": "Token expired, please login again"},
		}
		msgBytes, _ := json.Marshal(authExpiredMsg)
		// TextMessage = 1
		ws.WriteMessage(1, msgBytes)

		log.Println("[WebSocketManager] Invalid or expired token, closing connection")
		ws.Close()
		return false
	}

	return true
}

// addClient adds a client to the manager.
func (manager *WebSocketManager) addClient(ws WebSocketConn, token string) {
	manager.clientsMu.Lock()
	defer manager.clientsMu.Unlock()

	manager.clients[ws] = &ClientInfo{
		Token:    token,
		LastPing: time.Now().UnixMilli(),
	}
}

// setupMessageHandler sets up the message handler for a client.
func (manager *WebSocketManager) setupMessageHandler(ws WebSocketConn, onMessage OnMessageCallback) {
	go func() {
		for {
			// TextMessage = 1
			messageType, rawData, err := ws.ReadMessage()
			if err != nil {
				// Connection closed or error
				return
			}

			if messageType == 1 { // TextMessage
				manager.handleRawMessage(ws, rawData, onMessage)
			}
		}
	}()
}

// handleRawMessage processes a raw message from a client.
func (manager *WebSocketManager) handleRawMessage(ws WebSocketConn, rawData []byte, onMessage OnMessageCallback) {
	var parsed struct {
		Name string `json:"name"`
		Data any    `json:"data"`
	}

	if err := json.Unmarshal(rawData, &parsed); err != nil {
		// Invalid message format
		errorMsg := map[string]any{
			"error":    "Invalid message format",
			"expected": `{ "name": "event-name", "data": {...} }`,
		}
		msgBytes, _ := json.Marshal(errorMsg)
		// TextMessage = 1
		ws.WriteMessage(1, msgBytes)
		return
	}

	// Handle pong response - update last ping time
	if parsed.Name == "pong" {
		manager.updateLastPing(ws)
		return
	}

	// Handle file selection request - forward to client
	if parsed.Name == "subscribe-show-open" {
		manager.handleFileSelection(ws, parsed.Data)
		return
	}

	// Forward other messages to bridge system
	onMessage(parsed.Name, parsed.Data, ws)
}

// handleFileSelection handles file selection requests.
func (manager *WebSocketManager) handleFileSelection(ws WebSocketConn, data any) {
	// Extract properties from nested data structure
	dataMap, ok := data.(map[string]any)
	if !ok {
		return
	}

	actualData := dataMap["data"]
	if actualData == nil {
		actualData = data
	}

	actualDataMap, ok := actualData.(map[string]any)
	if !ok {
		return
	}

	properties, ok := actualDataMap["properties"].([]any)
	if !ok {
		return
	}

	// Determine if this is file selection mode
	hasOpenFile := false
	hasOpenDirectory := false
	for _, prop := range properties {
		if propStr, ok := prop.(string); ok {
			if propStr == "openFile" {
				hasOpenFile = true
			}
			if propStr == "openDirectory" {
				hasOpenDirectory = true
			}
		}
	}
	isFileMode := hasOpenFile && !hasOpenDirectory

	// Send file selection request to client with isFileMode flag
	response := map[string]any{
		"name": adapter.SHOW_OPEN_REQUEST_EVENT,
		"data": mergeMaps(dataMap, map[string]any{"isFileMode": isFileMode}),
	}
	msgBytes, _ := json.Marshal(response)
	// TextMessage = 1
	ws.WriteMessage(1, msgBytes)
}

// mergeMaps merges two maps, with values from the second map taking precedence.
func mergeMaps(m1, m2 map[string]any) map[string]any {
	result := make(map[string]any)
	for k, v := range m1 {
		result[k] = v
	}
	for k, v := range m2 {
		result[k] = v
	}
	return result
}

// setupCloseHandler sets up the close handler for a client.
func (manager *WebSocketManager) setupCloseHandler(ws WebSocketConn) {
	// The close handler is implicitly handled by the read loop in setupMessageHandler
	// We add a cleanup function that will be called when the connection closes
	ws.SetCloseHandler(func(code int, text string) error {
		manager.clientsMu.Lock()
		delete(manager.clients, ws)
		manager.clientsMu.Unlock()
		log.Println("[WebSocketManager] Client disconnected")
		return nil
	})
}

// setupErrorHandler sets up the error handler for a client.
func (manager *WebSocketManager) setupErrorHandler(ws WebSocketConn) {
	// Errors are handled in the read loop in setupMessageHandler
	// We just need to ensure cleanup happens on error
	go func() {
		// Wait for the connection to close
		<-manager.heartbeatStop
		manager.clientsMu.Lock()
		delete(manager.clients, ws)
		manager.clientsMu.Unlock()
	}()
}

// updateLastPing updates the last ping time for a client.
func (manager *WebSocketManager) updateLastPing(ws WebSocketConn) {
	manager.clientsMu.Lock()
	defer manager.clientsMu.Unlock()

	if clientInfo, ok := manager.clients[ws]; ok {
		clientInfo.LastPing = time.Now().UnixMilli()
	}
}

// startHeartbeat starts the heartbeat detection.
func (manager *WebSocketManager) startHeartbeat() {
	interval := time.Duration(webconfig.WEBSOCKET_CONFIG.HEARTBEAT_INTERVAL) * time.Millisecond
	manager.heartbeatTimer = time.NewTicker(interval)

	go func() {
		for {
			select {
			case <-manager.heartbeatTimer.C:
				manager.checkClients()
			case <-manager.heartbeatStop:
				return
			}
		}
	}()
}

// checkClients checks all clients for heartbeat timeout and token validity.
func (manager *WebSocketManager) checkClients() {
	now := time.Now().UnixMilli()
	timeout := webconfig.WEBSOCKET_CONFIG.HEARTBEAT_TIMEOUT

	manager.clientsMu.Lock()
	defer manager.clientsMu.Unlock()

	for ws, clientInfo := range manager.clients {
		// Check if client timed out
		if now-clientInfo.LastPing > timeout {
			log.Println("[WebSocketManager] Client heartbeat timeout, closing connection")
			// CloseMessage = 8
			ws.Close()
			delete(manager.clients, ws)
			continue
		}

		// Validate if WebSocket token is still valid
		token := clientInfo.Token
		if !authmiddleware.TokenMiddleware.ValidateWebSocketToken(&token) {
			log.Println("[WebSocketManager] Token expired, closing connection")

			// Send auth-expired message before closing
			authExpiredMsg := map[string]any{
				"name": "auth-expired",
				"data": map[string]string{"message": "Token expired, please login again"},
			}
			msgBytes, _ := json.Marshal(authExpiredMsg)
			// TextMessage = 1
			ws.WriteMessage(1, msgBytes)

			// CloseMessage = 8
			ws.Close()
			delete(manager.clients, ws)
			continue
		}

		// Send heartbeat ping
		manager.sendHeartbeat(ws)
	}
}

// sendHeartbeat sends a heartbeat ping to a client.
func (manager *WebSocketManager) sendHeartbeat(ws WebSocketConn) {
	pingMsg := map[string]any{
		"name": "ping",
		"data": map[string]int64{"timestamp": time.Now().UnixMilli()},
	}
	msgBytes, _ := json.Marshal(pingMsg)
	// TextMessage = 1
	ws.WriteMessage(1, msgBytes)
}

// Broadcast broadcasts a message to all connected clients.
func (manager *WebSocketManager) Broadcast(name string, data any) {
	message := map[string]any{
		"name": name,
		"data": data,
	}
	msgBytes, _ := json.Marshal(message)

	manager.clientsMu.RLock()
	defer manager.clientsMu.RUnlock()

	for ws := range manager.clients {
		// TextMessage = 1
		ws.WriteMessage(1, msgBytes)
	}
}

// GetConnectedClientsCount returns the number of connected clients.
func (manager *WebSocketManager) GetConnectedClientsCount() int {
	manager.clientsMu.RLock()
	defer manager.clientsMu.RUnlock()

	return len(manager.clients)
}

// Destroy cleans up resources.
func (manager *WebSocketManager) Destroy() {
	if manager.heartbeatTimer != nil {
		manager.heartbeatTimer.Stop()
		close(manager.heartbeatStop)
	}

	// Close all connections
	manager.clientsMu.Lock()
	defer manager.clientsMu.Unlock()

	for ws := range manager.clients {
		// CloseMessage = 8
		ws.Close()
	}

	manager.clients = make(map[WebSocketConn]*ClientInfo)
	log.Println("[WebSocketManager] Destroyed")
}
