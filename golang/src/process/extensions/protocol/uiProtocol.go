/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package protocol

import (
	"encoding/json"
	"sync"
)

// Extension UI Communication Protocol — Figma-inspired dual-thread model.
//
// Figma separates plugin code into:
//   - `main` (code.js) — logic thread, accesses Figma API
//   - `ui` (ui.html) — iframe UI thread, handles rendering
//   - Communication via `figma.ui.postMessage()` / `figma.ui.onmessage`
//
// AionUI adaptation:
//   - Settings Tab / WebUI extensions render in sandboxed <iframe>
//   - Main process holds the extension's logic and data
//   - Structured message protocol for bidirectional communication
//
// Protocol:
//
//	iframe (UI)                    Main Process (Logic)
//	┌────────────┐                ┌────────────────────┐
//	│ postMessage ├───────────────► onUIMessage        │
//	│            │  ExtUIMessage  │                    │
//	│ onMessage  ◄───────────────┤ postToUI           │
//	└────────────┘                └────────────────────┘

// ============ Message Types ============

// ExtUIMessage is the base message structure for extension UI communication.
// All messages must have a type field for routing.
type ExtUIMessage struct {
	Type          string          `json:"type"`
	Data          json.RawMessage `json:"data,omitempty"`
	RequestID     *string         `json:"requestId,omitempty"`
	ExtensionName *string         `json:"extensionName,omitempty"`
}

// ExtUIResponse is the response message from the main process to the UI.
type ExtUIResponse struct {
	ExtUIMessage
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

// ============ Well-Known Message Types ============

const (
	ExtUIMessageTypeSaveConfig   = "ext:save-config"
	ExtUIMessageTypeLoadConfig   = "ext:load-config"
	ExtUIMessageTypeConfigLoaded = "ext:config-loaded"
	ExtUIMessageTypeConfigSaved  = "ext:config-saved"

	ExtUIMessageTypeThemeInfo    = "ext:theme-info"
	ExtUIMessageTypeThemeChanged = "ext:theme-changed"

	ExtUIMessageTypeWillDeactivate = "ext:will-deactivate"
	ExtUIMessageTypeDidCleanup     = "ext:did-cleanup"

	ExtUIMessageTypeAPICall     = "ext:api-call"
	ExtUIMessageTypeAPIResponse = "ext:api-response"

	ExtUIMessageTypeUIReady = "ext:ui-ready"
	ExtUIMessageTypeResize  = "ext:resize"
)

// extUIMessageTypes mirrors the TS object-shaped message type registry.
type extUIMessageTypes struct {
	SAVE_CONFIG     string
	LOAD_CONFIG     string
	CONFIG_LOADED   string
	CONFIG_SAVED    string
	THEME_INFO      string
	THEME_CHANGED   string
	WILL_DEACTIVATE string
	DID_CLEANUP     string
	API_CALL        string
	API_RESPONSE    string
	UI_READY        string
	RESIZE          string
}

// ExtUIMessageTypes contains the standard message types that all extension UIs can use.
// Extensions can also define custom types.
var ExtUIMessageTypes = extUIMessageTypes{
	SAVE_CONFIG:     ExtUIMessageTypeSaveConfig,
	LOAD_CONFIG:     ExtUIMessageTypeLoadConfig,
	CONFIG_LOADED:   ExtUIMessageTypeConfigLoaded,
	CONFIG_SAVED:    ExtUIMessageTypeConfigSaved,
	THEME_INFO:      ExtUIMessageTypeThemeInfo,
	THEME_CHANGED:   ExtUIMessageTypeThemeChanged,
	WILL_DEACTIVATE: ExtUIMessageTypeWillDeactivate,
	DID_CLEANUP:     ExtUIMessageTypeDidCleanup,
	API_CALL:        ExtUIMessageTypeAPICall,
	API_RESPONSE:    ExtUIMessageTypeAPIResponse,
	UI_READY:        ExtUIMessageTypeUIReady,
	RESIZE:          ExtUIMessageTypeResize,
}

// ============ Message Handler Registry ============

type ExtUIMessageHandler func(message ExtUIMessage, respond func(response ExtUIResponse))

// ExtensionUIBridge manages communication between extension UI (iframe) and main process.
type ExtensionUIBridge struct {
	mu            sync.RWMutex
	handlers      map[string]ExtUIMessageHandler
	extensionName string
	postToUIFn    func(message ExtUIResponse)
}

func NewExtensionUIBridge(extensionName string) *ExtensionUIBridge {
	return &ExtensionUIBridge{
		handlers:      make(map[string]ExtUIMessageHandler),
		extensionName: extensionName,
	}
}

// OnMessage registers a handler for a specific message type.
func (b *ExtensionUIBridge) OnMessage(messageType string, handler ExtUIMessageHandler) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.handlers[messageType] = handler
}

// OffMessage removes a handler for a specific message type.
func (b *ExtensionUIBridge) OffMessage(messageType string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	delete(b.handlers, messageType)
}

// SetPostToUI sets the function used to post messages to the UI (iframe).
// Called by the hosting component.
func (b *ExtensionUIBridge) SetPostToUI(fn func(message ExtUIResponse)) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.postToUIFn = fn
}

// PostToUI sends a message to the extension UI.
func (b *ExtensionUIBridge) PostToUI(message ExtUIResponse) {
	b.mu.RLock()
	postToUIFn := b.postToUIFn
	extensionName := b.extensionName
	b.mu.RUnlock()

	if postToUIFn == nil {
		return
	}

	messageToSend := message
	messageToSend.ExtensionName = stringPtr(extensionName)
	postToUIFn(messageToSend)
}

// HandleUIMessage handles an incoming message from the UI.
func (b *ExtensionUIBridge) HandleUIMessage(message ExtUIMessage) {
	b.mu.RLock()
	handler := b.handlers[message.Type]
	if handler == nil {
		handler = b.handlers["*"]
	}
	b.mu.RUnlock()

	if handler == nil {
		return
	}

	handler(message, func(response ExtUIResponse) {
		b.PostToUI(response)
	})
}

// Dispose disposes of all handlers.
func (b *ExtensionUIBridge) Dispose() {
	b.mu.Lock()
	defer b.mu.Unlock()

	clear(b.handlers)
	b.postToUIFn = nil
}

// ============ Bridge Registry ============

var (
	uiBridgesMu sync.RWMutex
	uiBridges   = make(map[string]*ExtensionUIBridge)
)

// GetUIBridge gets or creates a UI bridge for an extension.
func GetUIBridge(extensionName string) *ExtensionUIBridge {
	uiBridgesMu.Lock()
	defer uiBridgesMu.Unlock()

	bridge := uiBridges[extensionName]
	if bridge == nil {
		bridge = NewExtensionUIBridge(extensionName)
		uiBridges[extensionName] = bridge
	}

	return bridge
}

// DisposeUIBridge disposes a UI bridge for an extension.
func DisposeUIBridge(extensionName string) {
	uiBridgesMu.Lock()
	bridge := uiBridges[extensionName]
	if bridge != nil {
		delete(uiBridges, extensionName)
	}
	uiBridgesMu.Unlock()

	if bridge != nil {
		bridge.Dispose()
	}
}

// DisposeAllUIBridges disposes all UI bridges.
func DisposeAllUIBridges() {
	uiBridgesMu.Lock()
	bridges := make([]*ExtensionUIBridge, 0, len(uiBridges))
	for _, bridge := range uiBridges {
		bridges = append(bridges, bridge)
	}
	clear(uiBridges)
	uiBridgesMu.Unlock()

	for _, bridge := range bridges {
		if bridge != nil {
			bridge.Dispose()
		}
	}
}

func stringPtr(value string) *string {
	return &value
}
