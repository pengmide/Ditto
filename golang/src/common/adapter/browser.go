/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package adapter

import (
	"encoding/json"
	"fmt"
	"sync"

	types "ditto-golang/src/common/types"
)

// TODO(refactor-go): Replace the file-local browser bridge abstractions below
// with the concrete Go mirrors of:
// - src/common/adapter/browser.ts
// - src/common/adapter/main.ts
// - src/common/adapter/registry.ts
// - @office-ai/platform bridge/logger bindings
//
// This file intentionally preserves the current module's control flow and
// dependency edges only. Browser globals, WebSocket runtime, timers, location,
// and provider registration must be wired by future JS/WASM/Electron runtime
// files instead of being shimmed locally here.

const (
	browserHeartbeatPingEvent    = "ping"
	browserHeartbeatPongEvent    = "pong"
	browserAuthExpiredEvent      = "auth-expired"
	browserLoginPath             = "/login"
	browserReconnectDelayMinMS   = 500
	browserReconnectDelayMaxMS   = 8000
	browserAuthRedirectDelayMS   = 1000
	browserPolicyRedirectDelayMS = 500
)

// BrowserWebSocketState mirrors the browser WebSocket readyState constants.
type BrowserWebSocketState int

const (
	BrowserWebSocketStateConnecting BrowserWebSocketState = 0
	BrowserWebSocketStateOpen       BrowserWebSocketState = 1
	BrowserWebSocketStateClosing    BrowserWebSocketState = 2
	BrowserWebSocketStateClosed     BrowserWebSocketState = 3
)

// BridgeEmitter mirrors the bridge emitter used by browser.ts.
type BridgeEmitter interface {
	Emit(name string, data any)
}

// BrowserBridgeAdapter mirrors bridge.adapter({ emit, on }).
type BrowserBridgeAdapter struct {
	Emit func(name string, data any) any
	On   func(emitter BridgeEmitter)
}

// BrowserBridgeRuntime registers the bridge adapter.
type BrowserBridgeRuntime interface {
	Adapter(adapter BrowserBridgeAdapter)
}

// BrowserLogEntry mirrors the logger payload shape consumed by browser.ts.
type BrowserLogEntry struct {
	Type string
	Logs []any
}

// BrowserLoggerProvider mirrors logger.provider({ log, path }).
type BrowserLoggerProvider struct {
	Log  func(entry BrowserLogEntry)
	Path func() (string, error)
}

// BrowserLoggerRuntime registers the logger provider.
type BrowserLoggerRuntime interface {
	Provider(provider BrowserLoggerProvider)
}

// BrowserLocation mirrors the subset of window.location used by browser.ts.
type BrowserLocation struct {
	Protocol string
	Host     string
	Hostname string
	Pathname string
	Hash     string
}

// BrowserSocketMessageEvent mirrors the WebSocket message event payload.
type BrowserSocketMessageEvent struct {
	Data string
}

// BrowserSocketCloseEvent mirrors the WebSocket close event payload.
type BrowserSocketCloseEvent struct {
	Code int
}

// BrowserWebSocket exposes the subset of browser WebSocket APIs used here.
type BrowserWebSocket interface {
	ReadyState() BrowserWebSocketState
	Send(message string) error
	Close() error
	OnOpen(handler func())
	OnMessage(handler func(event BrowserSocketMessageEvent))
	OnClose(handler func(event BrowserSocketCloseEvent))
	OnError(handler func(err error))
}

// BrowserHostRuntime groups the browser globals consumed by browser.ts.
type BrowserHostRuntime interface {
	ElectronAPI() *types.ElectronBridgeAPI
	Location() BrowserLocation
	NewWebSocket(url string) (BrowserWebSocket, error)
	SetTimeout(callback func(), delayMS int) any
	ClearTimeout(handle any)
	ConsoleWarn(args ...any)
	ConsoleLog(args ...any)
	Redirect(url string)
	NowUnixMilli() int64
	SetBridgeEmitter(emitter BridgeEmitter)
	SetEmitBridgeCallback(callback func(name string, data any))
	SetWebSocketReconnect(callback func())
}

// BrowserAdapterDependencies collects the external runtime integrations used by
// this file.
type BrowserAdapterDependencies struct {
	Host                    BrowserHostRuntime
	Bridge                  BrowserBridgeRuntime
	Logger                  BrowserLoggerRuntime
	ResolveWebUIDefaultPort func() int
}

type browserQueuedMessage struct {
	Name string `json:"name"`
	Data any    `json:"data"`
}

type browserIncomingPayload struct {
	Name string `json:"name"`
	Data any    `json:"data"`
}

type browserReconnectPayload struct {
	Timestamp int64 `json:"timestamp"`
}

type browserAdapterState struct {
	deps BrowserAdapterDependencies

	mu              sync.Mutex
	socket          BrowserWebSocket
	emitterRef      BridgeEmitter
	reconnectTimer  any
	reconnectDelay  int
	shouldReconnect bool
	messageQueue    []browserQueuedMessage
}

var (
	browserAdapterMu    sync.Mutex
	browserAdapterDeps  BrowserAdapterDependencies
	browserAdapterValue *browserAdapterState
)

func init() {
	InitBrowserAdapter()
}

// RegisterBrowserAdapterDependencies wires the browser/Electron runtime needed
// by this file. The first complete registration initializes the module.
func RegisterBrowserAdapterDependencies(deps BrowserAdapterDependencies) {
	browserAdapterMu.Lock()
	browserAdapterDeps = deps
	alreadyInitialized := browserAdapterValue != nil
	browserAdapterMu.Unlock()

	if alreadyInitialized {
		return
	}

	InitBrowserAdapter()
}

// InitBrowserAdapter mirrors the module side effects in browser.ts.
func InitBrowserAdapter() {
	browserAdapterMu.Lock()
	if browserAdapterValue != nil {
		browserAdapterMu.Unlock()
		return
	}

	if browserAdapterDeps.Host == nil || browserAdapterDeps.Bridge == nil || browserAdapterDeps.Logger == nil {
		browserAdapterMu.Unlock()
		return
	}

	state := &browserAdapterState{
		deps:            browserAdapterDeps,
		reconnectDelay:  browserReconnectDelayMinMS,
		shouldReconnect: true,
		messageQueue:    make([]browserQueuedMessage, 0),
	}
	browserAdapterValue = state
	browserAdapterMu.Unlock()

	state.initialize()
}

func (state *browserAdapterState) initialize() {
	win := state.deps.Host
	if win == nil {
		return
	}

	if electronAPI := win.ElectronAPI(); electronAPI != nil {
		state.registerElectronAdapter(electronAPI)
	} else {
		state.registerWebAdapter()
		state.connect()
		win.SetWebSocketReconnect(func() {
			state.mu.Lock()
			state.shouldReconnect = true
			state.reconnectDelay = browserReconnectDelayMinMS
			state.mu.Unlock()
			state.connect()
		})
	}

	state.registerLoggerProvider()
}

func (state *browserAdapterState) registerElectronAdapter(electronAPI *types.ElectronBridgeAPI) {
	state.deps.Bridge.Adapter(BrowserBridgeAdapter{
		Emit: func(name string, data any) any {
			if electronAPI.Emit == nil {
				return nil
			}

			return electronAPI.Emit(name, data)
		},
		On: func(emitter BridgeEmitter) {
			if electronAPI.On == nil {
				return
			}

			electronAPI.On(func(event types.ElectronEvent) {
				var payload browserIncomingPayload
				if err := json.Unmarshal([]byte(event.Value), &payload); err != nil {
					state.warn("JSON parsing error:", err)
					return
				}

				emitter.Emit(payload.Name, payload.Data)
			})
		},
	})
}

func (state *browserAdapterState) registerWebAdapter() {
	state.deps.Bridge.Adapter(BrowserBridgeAdapter{
		Emit: func(name string, data any) any {
			message := browserQueuedMessage{
				Name: name,
				Data: data,
			}

			state.ensureSocket()

			state.mu.Lock()
			socket := state.socket
			state.mu.Unlock()

			if socket != nil && socket.ReadyState() == BrowserWebSocketStateOpen {
				encoded, err := json.Marshal(message)
				if err == nil {
					if err = socket.Send(string(encoded)); err == nil {
						return nil
					}

					state.scheduleReconnect()
				}
			}

			state.mu.Lock()
			state.messageQueue = append(state.messageQueue, message)
			state.mu.Unlock()
			return nil
		},
		On: func(emitter BridgeEmitter) {
			state.mu.Lock()
			state.emitterRef = emitter
			state.mu.Unlock()

			win := state.deps.Host
			win.SetBridgeEmitter(emitter)
			win.SetEmitBridgeCallback(func(name string, data any) {
				emitter.Emit(name, data)
			})

			state.ensureSocket()
		},
	})
}

func (state *browserAdapterState) registerLoggerProvider() {
	state.deps.Logger.Provider(BrowserLoggerProvider{
		Log: func(entry BrowserLogEntry) {
			args := make([]any, 0, 2+len(entry.Logs))
			args = append(args, "process.log", entry.Type)
			args = append(args, entry.Logs...)
			state.deps.Host.ConsoleLog(args...)
		},
		Path: func() (string, error) {
			return "", nil
		},
	})
}

func (state *browserAdapterState) flushQueue() {
	for {
		state.mu.Lock()
		socket := state.socket
		if socket == nil || socket.ReadyState() != BrowserWebSocketStateOpen || len(state.messageQueue) == 0 {
			state.mu.Unlock()
			return
		}

		message := state.messageQueue[0]
		state.messageQueue = state.messageQueue[1:]
		state.mu.Unlock()

		encoded, err := json.Marshal(message)
		if err != nil {
			continue
		}

		if err := socket.Send(string(encoded)); err != nil {
			state.mu.Lock()
			state.messageQueue = append([]browserQueuedMessage{message}, state.messageQueue...)
			state.mu.Unlock()
			state.scheduleReconnect()
			return
		}
	}
}

func (state *browserAdapterState) scheduleReconnect() {
	state.mu.Lock()
	if state.reconnectTimer != nil || !state.shouldReconnect {
		state.mu.Unlock()
		return
	}

	delay := state.reconnectDelay
	state.reconnectTimer = state.deps.Host.SetTimeout(func() {
		state.mu.Lock()
		state.reconnectTimer = nil
		state.reconnectDelay = minBrowserReconnectDelay(state.reconnectDelay*2, browserReconnectDelayMaxMS)
		state.mu.Unlock()

		state.connect()
	}, delay)
	state.mu.Unlock()
}

func (state *browserAdapterState) connect() {
	state.mu.Lock()
	socket := state.socket
	if socket != nil {
		readyState := socket.ReadyState()
		if readyState == BrowserWebSocketStateOpen || readyState == BrowserWebSocketStateConnecting {
			state.mu.Unlock()
			return
		}
	}
	state.mu.Unlock()

	socketURL, err := state.resolveSocketURL()
	if err != nil {
		state.warn(err.Error())
		return
	}

	socket, err = state.deps.Host.NewWebSocket(socketURL)
	if err != nil {
		state.scheduleReconnect()
		return
	}

	state.mu.Lock()
	state.socket = socket
	state.mu.Unlock()

	socket.OnOpen(func() {
		state.mu.Lock()
		state.reconnectDelay = browserReconnectDelayMinMS
		state.mu.Unlock()
		state.flushQueue()
	})

	socket.OnMessage(func(event BrowserSocketMessageEvent) {
		state.handleIncomingMessage(event)
	})

	socket.OnClose(func(event BrowserSocketCloseEvent) {
		state.handleSocketClose(event)
	})

	socket.OnError(func(_ error) {
		_ = socket.Close()
	})
}

func (state *browserAdapterState) ensureSocket() {
	state.mu.Lock()
	socket := state.socket
	shouldConnect := socket == nil
	if socket != nil {
		readyState := socket.ReadyState()
		shouldConnect = readyState == BrowserWebSocketStateClosed || readyState == BrowserWebSocketStateClosing
	}
	state.mu.Unlock()

	if shouldConnect {
		state.connect()
	}
}

func (state *browserAdapterState) handleIncomingMessage(event BrowserSocketMessageEvent) {
	state.mu.Lock()
	emitter := state.emitterRef
	socket := state.socket
	state.mu.Unlock()

	if emitter == nil {
		return
	}

	var payload browserIncomingPayload
	if err := json.Unmarshal([]byte(event.Data), &payload); err != nil {
		return
	}

	if payload.Name == browserHeartbeatPingEvent {
		if socket != nil && socket.ReadyState() == BrowserWebSocketStateOpen {
			reply, err := json.Marshal(browserQueuedMessage{
				Name: browserHeartbeatPongEvent,
				Data: browserReconnectPayload{
					Timestamp: state.deps.Host.NowUnixMilli(),
				},
			})
			if err == nil {
				_ = socket.Send(string(reply))
			}
		}
		return
	}

	if payload.Name == browserAuthExpiredEvent {
		state.warn("[WebSocket] Authentication expired, stopping reconnection")

		state.mu.Lock()
		state.shouldReconnect = false
		state.clearReconnectTimerLocked()
		socket = state.socket
		state.mu.Unlock()

		if socket != nil {
			_ = socket.Close()
		}

		state.redirectToLoginIfNeeded(browserAuthRedirectDelayMS)
		return
	}

	emitter.Emit(payload.Name, payload.Data)
}

func (state *browserAdapterState) handleSocketClose(event BrowserSocketCloseEvent) {
	state.mu.Lock()
	state.socket = nil
	shouldReconnect := state.shouldReconnect
	state.mu.Unlock()

	if event.Code == 1008 && !shouldReconnect {
		return
	}

	if event.Code == 1008 {
		state.warn("[WebSocket] Connection rejected by server (policy violation), redirecting to login")

		state.mu.Lock()
		state.shouldReconnect = false
		state.clearReconnectTimerLocked()
		state.mu.Unlock()

		state.redirectToLoginIfNeeded(browserPolicyRedirectDelayMS)
		return
	}

	state.scheduleReconnect()
}

func (state *browserAdapterState) resolveSocketURL() (string, error) {
	if state.deps.ResolveWebUIDefaultPort == nil {
		return "", fmt.Errorf("TODO(refactor-go): wire WEBUI_DEFAULT_PORT from golang/src/common/config/constants.go")
	}

	location := state.deps.Host.Location()
	protocol := "ws:"
	if location.Protocol == "https:" {
		protocol = "wss:"
	}

	defaultHost := fmt.Sprintf("%s:%d", location.Hostname, state.deps.ResolveWebUIDefaultPort())
	host := location.Host
	if host == "" {
		host = defaultHost
	}

	return fmt.Sprintf("%s//%s", protocol, host), nil
}

func (state *browserAdapterState) redirectToLoginIfNeeded(delayMS int) {
	location := state.deps.Host.Location()
	if location.Pathname == browserLoginPath || containsBrowserLoginHash(location.Hash) {
		return
	}

	state.deps.Host.SetTimeout(func() {
		state.deps.Host.Redirect(browserLoginPath)
	}, delayMS)
}

func (state *browserAdapterState) clearReconnectTimerLocked() {
	if state.reconnectTimer == nil {
		return
	}

	state.deps.Host.ClearTimeout(state.reconnectTimer)
	state.reconnectTimer = nil
}

func (state *browserAdapterState) warn(args ...any) {
	if state.deps.Host == nil {
		return
	}

	state.deps.Host.ConsoleWarn(args...)
}

func containsBrowserLoginHash(hash string) bool {
	return len(hash) >= len(browserLoginPath) && containsBrowserLoginPath(hash)
}

func containsBrowserLoginPath(value string) bool {
	for index := 0; index+len(browserLoginPath) <= len(value); index++ {
		if value[index:index+len(browserLoginPath)] == browserLoginPath {
			return true
		}
	}

	return false
}

func minBrowserReconnectDelay(left int, right int) int {
	if left < right {
		return left
	}

	return right
}
