/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package adapter

import "sync"

// TODO(refactor-go): Replace the file-local standalone bridge abstractions
// below with the concrete Go mirrors of:
// - src/common/adapter/standalone.ts
// - src/common/adapter/registry.ts
// - @office-ai/platform bridge bindings
//
// This file intentionally preserves only the current module's control flow and
// direct dependency edges. Shared registry wiring belongs in registry.go once
// that file is ported, and should be injected here instead of shimmed locally.

// StandaloneBridgeEmitter mirrors the bridge emitter used by standalone.ts.
type StandaloneBridgeEmitter interface {
	Emit(name string, data any)
}

// StandaloneBridgeAdapter mirrors bridge.adapter({ emit, on }).
type StandaloneBridgeAdapter struct {
	Emit func(name string, data any) any
	On   func(emitter StandaloneBridgeEmitter)
}

// StandaloneBridgeRuntime registers the standalone bridge adapter.
type StandaloneBridgeRuntime interface {
	Adapter(adapter StandaloneBridgeAdapter)
}

// StandaloneAdapterDependencies collects the external integrations used by
// standalone.go. The registry bindings stay external to preserve file scope.
type StandaloneAdapterDependencies struct {
	Bridge           StandaloneBridgeRuntime
	BroadcastToAll   func(name string, data any)
	SetBridgeEmitter func(emitter StandaloneBridgeEmitter)
}

type standaloneMessage struct {
	Name string
	Data any
}

type standaloneAdapterState struct {
	deps StandaloneAdapterDependencies

	mu               sync.RWMutex
	messageListeners []func(message standaloneMessage)
}

var (
	standaloneAdapterMu    sync.RWMutex
	standaloneAdapterDeps  StandaloneAdapterDependencies
	standaloneAdapterValue *standaloneAdapterState
)

func init() {
	InitStandaloneAdapter()
}

// RegisterStandaloneAdapterDependencies wires the standalone runtime needed by
// this file. The first complete registration initializes the module.
func RegisterStandaloneAdapterDependencies(deps StandaloneAdapterDependencies) {
	standaloneAdapterMu.Lock()
	standaloneAdapterDeps = deps
	alreadyInitialized := standaloneAdapterValue != nil
	standaloneAdapterMu.Unlock()

	if alreadyInitialized {
		return
	}

	InitStandaloneAdapter()
}

// InitStandaloneAdapter mirrors the module side effects in standalone.ts.
func InitStandaloneAdapter() {
	standaloneAdapterMu.Lock()
	if standaloneAdapterValue != nil {
		standaloneAdapterMu.Unlock()
		return
	}

	if standaloneAdapterDeps.Bridge == nil ||
		standaloneAdapterDeps.BroadcastToAll == nil ||
		standaloneAdapterDeps.SetBridgeEmitter == nil {
		standaloneAdapterMu.Unlock()
		return
	}

	state := &standaloneAdapterState{
		deps:             standaloneAdapterDeps,
		messageListeners: make([]func(message standaloneMessage), 0),
	}
	standaloneAdapterValue = state
	standaloneAdapterMu.Unlock()

	state.initialize()
}

func currentStandaloneAdapterState() *standaloneAdapterState {
	standaloneAdapterMu.RLock()
	defer standaloneAdapterMu.RUnlock()

	return standaloneAdapterValue
}

func (state *standaloneAdapterState) initialize() {
	state.deps.Bridge.Adapter(StandaloneBridgeAdapter{
		Emit: func(name string, data any) any {
			// Broadcast to all connected WebSocket clients.
			state.deps.BroadcastToAll(name, data)
			return nil
		},
		On: func(emitter StandaloneBridgeEmitter) {
			// Persist the bridge emitter so the future registry/webserver port can
			// route incoming WS messages into the bridge runtime.
			state.deps.SetBridgeEmitter(emitter)

			// standalone.ts uses an EventEmitter with a max listener cap of 100.
			// The Go port preserves the message fan-out semantics but leaves the
			// listener limit enforcement to the injected runtime.
			state.mu.Lock()
			state.messageListeners = append(state.messageListeners, func(message standaloneMessage) {
				if emitter == nil {
					return
				}

				emitter.Emit(message.Name, message.Data)
			})
			state.mu.Unlock()
		},
	})
}

// DispatchStandaloneMessage mirrors dispatchMessage() in standalone.ts.
func DispatchStandaloneMessage(name string, data any) {
	state := currentStandaloneAdapterState()
	if state == nil {
		return
	}

	state.dispatchMessage(standaloneMessage{
		Name: name,
		Data: data,
	})
}

// DispatchMessage preserves the exported shape closest to the TS source.
func DispatchMessage(name string, data any) {
	DispatchStandaloneMessage(name, data)
}

func (state *standaloneAdapterState) dispatchMessage(message standaloneMessage) {
	state.mu.RLock()
	listeners := append([]func(message standaloneMessage){}, state.messageListeners...)
	state.mu.RUnlock()

	for _, listener := range listeners {
		listener(message)
	}
}
