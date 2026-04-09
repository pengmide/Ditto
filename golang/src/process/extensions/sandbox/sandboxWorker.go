/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package sandbox

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	extensions "ditto-golang/src/process/extensions"
)

/**
 * Extension Worker Script — runs inside a Worker Thread.
 *
 * This file mirrors the TS worker-side control flow while keeping the actual
 * worker/thread runtime, JS global injection, and module loading behind a
 * registered runtime dependency instead of implementing a local shim here.
 *
 * Current isolation model:
 * - Extension code runs with full worker runtime privileges
 * - The `aion` proxy provides structured communication to the host
 * - Only storage permission is enforced at runtime on the worker side
 *
 * TODO(refactor-go): Enforce remaining declared permissions at runtime once
 * the concrete JS worker runtime is wired.
 */

const sandboxWorkerCallMainTimeout = 30_000 * time.Millisecond

// SandboxWorkerPort mirrors the minimal parentPort surface consumed by this
// file.
type SandboxWorkerPort interface {
	PostMessage(message extensions.SandboxMessage) error
	OnMessage(handler func(message extensions.SandboxMessage))
}

// SandboxWorkerMethod mirrors callable extension exports after the external
// runtime has loaded the extension module.
type SandboxWorkerMethod func(args ...any) (any, error)

// SandboxWorkerModule mirrors the loaded extension module surface consumed by
// this file. The concrete JS require/module behavior remains outside this
// single-file migration boundary.
type SandboxWorkerModule struct {
	Exports map[string]SandboxWorkerMethod
	Cleanup func() error
	Dispose func() error
}

// SandboxWorkerRuntime wires the external worker runtime used by this file.
type SandboxWorkerRuntime struct {
	CurrentPort       func() (SandboxWorkerPort, error)
	CurrentWorkerData func() (SandboxWorkerData, error)
	SetGlobal         func(name string, value any) error
	LoadModule        func(entryPath string) (SandboxWorkerModule, error)
	Exit              func(code int) error
}

type sandboxWorkerConsole struct {
	state *sandboxWorkerState
}

type sandboxWorkerPendingCall struct {
	timer  *time.Timer
	result chan sandboxWorkerCallResult
	once   sync.Once
}

type sandboxWorkerCallResult struct {
	value any
	err   error
}

type sandboxWorkerEventHandler func(payload any)

type sandboxWorkerState struct {
	runtime SandboxWorkerRuntime
	port    SandboxWorkerPort
	config  SandboxWorkerData

	mu               sync.Mutex
	callIDCounter    int64
	pendingMainCalls map[string]*sandboxWorkerPendingCall
	eventHandlers    map[string][]sandboxWorkerEventHandler
	extensionMethods map[string]SandboxWorkerMethod
	cleanupFn        func() error
	console          *sandboxWorkerConsole
}

var (
	sandboxWorkerRuntimeMu sync.RWMutex
	sandboxWorkerRuntime   SandboxWorkerRuntime
)

// RegisterSandboxWorkerRuntime wires the external worker runtime dependency.
func RegisterSandboxWorkerRuntime(runtime SandboxWorkerRuntime) {
	sandboxWorkerRuntimeMu.Lock()
	sandboxWorkerRuntime = runtime
	sandboxWorkerRuntimeMu.Unlock()
}

func currentSandboxWorkerRuntime() SandboxWorkerRuntime {
	sandboxWorkerRuntimeMu.RLock()
	defer sandboxWorkerRuntimeMu.RUnlock()

	return sandboxWorkerRuntime
}

// RunSandboxWorker mirrors the TS top-level worker script entry point.
func RunSandboxWorker() error {
	runtime := currentSandboxWorkerRuntime()
	if err := sandboxWorkerValidateRuntime(runtime); err != nil {
		return err
	}

	port, err := runtime.CurrentPort()
	if err != nil {
		return err
	}
	if port == nil {
		return errors.New("This script must be run as a Worker Thread")
	}

	config, err := runtime.CurrentWorkerData()
	if err != nil {
		return err
	}

	state := &sandboxWorkerState{
		runtime:          runtime,
		port:             port,
		config:           config,
		pendingMainCalls: make(map[string]*sandboxWorkerPendingCall),
		eventHandlers:    make(map[string][]sandboxWorkerEventHandler),
		extensionMethods: make(map[string]SandboxWorkerMethod),
	}
	state.console = &sandboxWorkerConsole{state: state}

	port.OnMessage(state.handleMessage)

	if err := state.loadExtension(); err != nil {
		state.console.Error("Failed to load extension:", err)
		_ = port.PostMessage(extensions.SandboxMessage{
			"type":  "log",
			"level": "error",
			"args":  []any{fmt.Sprintf("Failed to load: %v", err)},
		})
		_ = runtime.Exit(1)
		return err
	}

	_ = port.PostMessage(extensions.SandboxMessage{
		"type": "ready",
	})

	return nil
}

func (state *sandboxWorkerState) loadExtension() error {
	if state == nil {
		return errors.New("sandbox worker state is nil")
	}

	entryPath := filepath.Clean(filepath.Join(state.config.ExtensionDir, state.config.EntryPoint))

	if err := state.runtime.SetGlobal("console", state.console); err != nil {
		return err
	}
	if err := state.runtime.SetGlobal("aion", state.buildAionProxy()); err != nil {
		return err
	}

	module, err := state.runtime.LoadModule(entryPath)
	if err != nil {
		return err
	}

	for key, value := range module.Exports {
		if value != nil {
			state.extensionMethods[key] = value
		}
	}

	if module.Cleanup != nil {
		state.cleanupFn = module.Cleanup
	} else if module.Dispose != nil {
		state.cleanupFn = module.Dispose
	}

	return nil
}

func (state *sandboxWorkerState) buildAionProxy() map[string]any {
	proxy := map[string]any{
		"extensionName": state.config.ExtensionName,
		"extensionDir":  state.config.ExtensionDir,
		"postToUI": func(message any) {
			_ = state.port.PostMessage(sandboxEventMessage("ui-message", message))
		},
		"emitEvent": func(eventName string, payload any) {
			_ = state.port.PostMessage(sandboxEventMessage("ext:"+eventName, payload))
		},
	}

	if HasSandboxStoragePermission(&state.config.Permissions) {
		proxy["storage"] = map[string]any{
			"get": func(key string) (any, error) {
				return state.callMainThread("storage.get", []any{key})
			},
			"set": func(key string, value any) error {
				_, err := state.callMainThread("storage.set", []any{key, value})
				return err
			},
			"delete": func(key string) error {
				_, err := state.callMainThread("storage.delete", []any{key})
				return err
			},
		}
	}

	return proxy
}

func (state *sandboxWorkerState) callMainThread(method string, args []any) (any, error) {
	if state == nil {
		return nil, errors.New("sandbox worker state is nil")
	}

	state.mu.Lock()
	state.callIDCounter++
	id := fmt.Sprintf("w-%d", state.callIDCounter)
	pending := newSandboxWorkerPendingCall(sandboxWorkerCallMainTimeout)
	state.pendingMainCalls[id] = pending
	state.mu.Unlock()

	if err := state.port.PostMessage(sandboxAPICallMessage(id, method, args)); err != nil {
		state.removePendingMainCall(id)
		pending.complete(nil, err)
		result := <-pending.result
		return result.value, result.err
	}

	select {
	case result := <-pending.result:
		return result.value, result.err
	case <-pending.timer.C:
		state.removePendingMainCall(id)
		pending.complete(
			nil,
			fmt.Errorf(
				`[Sandbox Worker] Call "%s" timed out after %dms`,
				method,
				sandboxWorkerCallMainTimeout/time.Millisecond,
			),
		)
		result := <-pending.result
		return result.value, result.err
	}
}

func (state *sandboxWorkerState) handleMessage(message extensions.SandboxMessage) {
	switch sandboxMessageType(message) {
	case "api-call":
		state.handleAPICall(
			sandboxMessageStringField(message, "id"),
			sandboxMessageStringField(message, "method"),
			sandboxMessageArgsField(message),
		)
	case "api-response":
		id := sandboxMessageStringField(message, "id")
		pending := state.takePendingMainCall(id)
		if pending == nil {
			return
		}

		if errorText, ok := sandboxMessageOptionalStringField(message, "error"); ok && errorText != nil {
			pending.complete(nil, errors.New(*errorText))
			return
		}

		pending.complete(message["result"], nil)
	case "event":
		state.dispatchEvent(
			sandboxMessageStringField(message, "name"),
			message["payload"],
		)
	case "shutdown":
		state.cleanup()
		_ = state.runtime.Exit(0)
	default:
		return
	}
}

func (state *sandboxWorkerState) handleAPICall(id string, method string, args []any) {
	fn := state.extensionMethods[method]
	if fn == nil {
		_ = state.port.PostMessage(
			sandboxAPIErrorMessage(id, fmt.Sprintf(`Method "%s" not found in extension`, method)),
		)
		return
	}

	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				_ = state.port.PostMessage(sandboxAPIErrorMessage(id, fmt.Sprint(recovered)))
			}
		}()

		result, err := fn(args...)
		if err != nil {
			_ = state.port.PostMessage(sandboxAPIErrorMessage(id, fmt.Sprint(err)))
			return
		}

		_ = state.port.PostMessage(sandboxAPIResultMessage(id, result))
	}()
}

func (state *sandboxWorkerState) dispatchEvent(name string, payload any) {
	state.mu.Lock()
	handlers := append([]sandboxWorkerEventHandler(nil), state.eventHandlers[name]...)
	state.mu.Unlock()

	for _, handler := range handlers {
		func(eventHandler sandboxWorkerEventHandler) {
			defer func() {
				if recovered := recover(); recovered != nil {
					state.console.Error(fmt.Sprintf(`Event handler error for "%s":`, name), recovered)
				}
			}()
			eventHandler(payload)
		}(handler)
	}
}

func (state *sandboxWorkerState) cleanup() {
	if state == nil || state.cleanupFn == nil {
		return
	}

	if err := state.cleanupFn(); err != nil {
		state.console.Error("Cleanup error:", err)
	}
}

func (state *sandboxWorkerState) takePendingMainCall(id string) *sandboxWorkerPendingCall {
	if id == "" {
		return nil
	}

	state.mu.Lock()
	defer state.mu.Unlock()

	pending := state.pendingMainCalls[id]
	delete(state.pendingMainCalls, id)
	return pending
}

func (state *sandboxWorkerState) removePendingMainCall(id string) {
	if id == "" {
		return
	}

	state.mu.Lock()
	delete(state.pendingMainCalls, id)
	state.mu.Unlock()
}

func (console *sandboxWorkerConsole) Log(args ...any) {
	console.post("log", args...)
}

func (console *sandboxWorkerConsole) Warn(args ...any) {
	console.post("warn", args...)
}

func (console *sandboxWorkerConsole) Error(args ...any) {
	console.post("error", args...)
}

func (console *sandboxWorkerConsole) Info(args ...any) {
	console.post("log", args...)
}

func (console *sandboxWorkerConsole) post(level string, args ...any) {
	if console == nil || console.state == nil || console.state.port == nil {
		return
	}

	stringified := make([]any, 0, len(args))
	for _, arg := range args {
		stringified = append(stringified, fmt.Sprint(arg))
	}

	_ = console.state.port.PostMessage(extensions.SandboxMessage{
		"type":  "log",
		"level": level,
		"args":  stringified,
	})
}

func newSandboxWorkerPendingCall(timeout time.Duration) *sandboxWorkerPendingCall {
	return &sandboxWorkerPendingCall{
		timer:  time.NewTimer(timeout),
		result: make(chan sandboxWorkerCallResult, 1),
	}
}

func (pending *sandboxWorkerPendingCall) complete(value any, err error) {
	if pending == nil {
		return
	}

	pending.once.Do(func() {
		if pending.timer != nil {
			if !pending.timer.Stop() {
				select {
				case <-pending.timer.C:
				default:
				}
			}
		}

		pending.result <- sandboxWorkerCallResult{
			value: value,
			err:   err,
		}
	})
}

func sandboxWorkerValidateRuntime(runtime SandboxWorkerRuntime) error {
	switch {
	case runtime.CurrentPort == nil:
		return sandboxWorkerTodo(
			"wire worker_threads parentPort getter for src/process/extensions/sandbox/sandboxWorker.ts",
		)
	case runtime.CurrentWorkerData == nil:
		return sandboxWorkerTodo(
			"wire worker_threads workerData getter for src/process/extensions/sandbox/sandboxWorker.ts",
		)
	case runtime.SetGlobal == nil:
		return sandboxWorkerTodo(
			"wire JS globalThis injection for src/process/extensions/sandbox/sandboxWorker.ts",
		)
	case runtime.LoadModule == nil:
		return sandboxWorkerTodo(
			"wire native require/module loader for src/process/extensions/sandbox/sandboxWorker.ts",
		)
	case runtime.Exit == nil:
		return sandboxWorkerTodo(
			"wire worker process exit for src/process/extensions/sandbox/sandboxWorker.ts",
		)
	default:
		return nil
	}
}

func sandboxWorkerTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
