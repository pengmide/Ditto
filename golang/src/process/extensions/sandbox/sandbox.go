/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package sandbox

import (
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	extensions "ditto-golang/src/process/extensions"
)

// TODO(refactor-go): Replace the runtime abstraction below with the concrete
// Go mirror of src/process/extensions/sandbox/sandboxWorker.ts once the worker
// runtime is migrated. This file intentionally keeps only the direct dependency
// edges to the worker backend instead of implementing a local shim here.

const (
	sandboxDefaultInitTimeout = 10_000 * time.Millisecond
	sandboxDefaultCallTimeout = 30_000 * time.Millisecond
	sandboxStopGracePeriod    = 3 * time.Second
)

// SandboxWorkerData mirrors the workerData payload passed to sandboxWorker.js.
type SandboxWorkerData struct {
	ExtensionName string                    `json:"extensionName"`
	ExtensionDir  string                    `json:"extensionDir"`
	EntryPoint    string                    `json:"entryPoint"`
	Permissions   extensions.ExtPermissions `json:"permissions"`
}

// SandboxWorkerHandle mirrors the minimal worker surface consumed by this file.
type SandboxWorkerHandle interface {
	PostMessage(message extensions.SandboxMessage) error
	Terminate() error
}

// SandboxWorkerRequest mirrors the worker startup options handed to the
// external runtime implementation.
type SandboxWorkerRequest struct {
	ScriptPath string            `json:"scriptPath"`
	WorkerData SandboxWorkerData `json:"workerData"`
	ExecArgv   []string          `json:"execArgv,omitempty"`
	OnMessage  func(extensions.SandboxMessage)
	OnError    func(error)
	OnExit     func(int)
}

// SandboxRuntime wires the external worker runtime used by this file.
type SandboxRuntime struct {
	CreateWorker func(request SandboxWorkerRequest) (SandboxWorkerHandle, error)
}

type sandboxResolvedHostOptions struct {
	ExtensionName string
	ExtensionDir  string
	EntryPoint    string
	Permissions   extensions.ExtPermissions
	InitTimeout   time.Duration
	CallTimeout   time.Duration
	APIHandlers   map[string]extensions.SandboxApiHandler
	OnUIMessage   extensions.SandboxUIMessageHandler
}

type sandboxPendingCall struct {
	timer  *time.Timer
	result chan sandboxCallResult
	once   sync.Once
}

type sandboxCallResult struct {
	value any
	err   error
}

// SandboxHost mirrors src/process/extensions/sandbox/sandbox.ts SandboxHost.
type SandboxHost struct {
	mu sync.RWMutex

	worker       SandboxWorkerHandle
	pendingCalls map[string]*sandboxPendingCall
	callCounter  int64
	options      sandboxResolvedHostOptions
	running      bool
	exitCh       chan struct{}
}

var (
	sandboxRuntimeMu sync.RWMutex
	sandboxRuntime   SandboxRuntime

	activeSandboxesMu sync.RWMutex
	activeSandboxes   = make(map[string]*SandboxHost)
)

// RegisterSandboxRuntime wires the external worker runtime dependency.
func RegisterSandboxRuntime(runtime SandboxRuntime) {
	sandboxRuntimeMu.Lock()
	sandboxRuntime = runtime
	sandboxRuntimeMu.Unlock()
}

func currentSandboxRuntime() SandboxRuntime {
	sandboxRuntimeMu.RLock()
	defer sandboxRuntimeMu.RUnlock()

	return sandboxRuntime
}

// NewSandboxHost mirrors new SandboxHost(options).
func NewSandboxHost(options extensions.SandboxHostOptions) *SandboxHost {
	return &SandboxHost{
		pendingCalls: make(map[string]*sandboxPendingCall),
		options:      sandboxResolveHostOptions(options),
	}
}

// Running mirrors the TS getter `running`.
func (host *SandboxHost) Running() bool {
	if host == nil {
		return false
	}

	host.mu.RLock()
	defer host.mu.RUnlock()

	return host.running
}

// Start mirrors SandboxHost.start().
func (host *SandboxHost) Start() error {
	if host == nil {
		return fmt.Errorf("[Sandbox] host is nil")
	}

	host.mu.Lock()
	if host.running {
		host.mu.Unlock()
		return nil
	}

	host.ensurePendingCallsLocked()
	host.exitCh = make(chan struct{})
	host.mu.Unlock()

	readyCh := make(chan struct{}, 1)
	errCh := make(chan error, 1)
	var signalOnce sync.Once

	notifyReady := func() {
		signalOnce.Do(func() {
			readyCh <- struct{}{}
		})
	}

	notifyError := func(err error) {
		signalOnce.Do(func() {
			errCh <- err
		})
	}

	worker, err := sandboxCreateWorker(SandboxWorkerRequest{
		ScriptPath: sandboxWorkerScriptPath(),
		WorkerData: SandboxWorkerData{
			ExtensionName: host.options.ExtensionName,
			ExtensionDir:  host.options.ExtensionDir,
			EntryPoint:    host.options.EntryPoint,
			Permissions:   host.options.Permissions,
		},
		ExecArgv: []string{},
		OnMessage: func(message extensions.SandboxMessage) {
			host.handleMessage(message)
			if sandboxMessageType(message) == "ready" {
				host.setRunning(true)
				notifyReady()
			}
		},
		OnError: func(err error) {
			log.Printf(`[Sandbox] Worker error for "%s": %v`, host.options.ExtensionName, err)
			host.setRunning(false)
			notifyError(err)
		},
		OnExit: func(code int) {
			host.handleWorkerExit(code)
		},
	})
	if err != nil {
		host.clearExitChannel()
		return err
	}

	host.mu.Lock()
	host.worker = worker
	host.mu.Unlock()

	timer := time.NewTimer(host.options.InitTimeout)
	defer timer.Stop()

	select {
	case <-readyCh:
		return nil
	case err := <-errCh:
		return err
	case <-timer.C:
		_ = host.Stop()
		return fmt.Errorf(
			`[Sandbox] Worker for "%s" timed out during initialization`,
			host.options.ExtensionName,
		)
	}
}

// Call mirrors SandboxHost.call(method, args).
func (host *SandboxHost) Call(method string, args []any) (any, error) {
	if host == nil {
		return nil, fmt.Errorf("[Sandbox] host is nil")
	}

	host.mu.Lock()
	host.ensurePendingCallsLocked()

	worker := host.worker
	running := host.running
	if worker == nil || !running {
		host.mu.Unlock()
		return nil, fmt.Errorf(`[Sandbox] Worker for "%s" is not running`, host.options.ExtensionName)
	}

	host.callCounter++
	id := fmt.Sprintf("call-%d", host.callCounter)
	pending := newSandboxPendingCall(host.options.CallTimeout)
	host.pendingCalls[id] = pending
	host.mu.Unlock()

	if err := worker.PostMessage(sandboxAPICallMessage(id, method, args)); err != nil {
		host.removePendingCall(id)
		pending.complete(nil, err)
		result := <-pending.result
		return result.value, result.err
	}

	select {
	case result := <-pending.result:
		return result.value, result.err
	case <-pending.timer.C:
		host.removePendingCall(id)
		pending.complete(
			nil,
			fmt.Errorf(
				`[Sandbox] Call "%s" timed out for "%s"`,
				method,
				host.options.ExtensionName,
			),
		)
		result := <-pending.result
		return result.value, result.err
	}
}

// Emit mirrors SandboxHost.emit(eventName, payload).
func (host *SandboxHost) Emit(eventName string, payload any) {
	if host == nil {
		return
	}

	host.mu.RLock()
	worker := host.worker
	running := host.running
	host.mu.RUnlock()

	if worker == nil || !running {
		return
	}

	_ = worker.PostMessage(sandboxEventMessage(eventName, payload))
}

// Stop mirrors SandboxHost.stop().
func (host *SandboxHost) Stop() error {
	if host == nil {
		return nil
	}

	host.mu.RLock()
	worker := host.worker
	exitCh := host.exitCh
	host.mu.RUnlock()

	if worker == nil {
		return nil
	}

	_ = worker.PostMessage(sandboxShutdownMessage())

	if exitCh != nil {
		select {
		case <-exitCh:
		case <-time.After(sandboxStopGracePeriod):
			_ = worker.Terminate()
		}
	} else {
		_ = worker.Terminate()
	}

	host.mu.Lock()
	if host.worker == worker {
		host.worker = nil
	}
	host.running = false
	host.exitCh = nil
	host.mu.Unlock()

	return nil
}

func (host *SandboxHost) handleMessage(message extensions.SandboxMessage) {
	switch sandboxMessageType(message) {
	case "api-call":
		host.handleWorkerAPICall(
			sandboxMessageStringField(message, "id"),
			sandboxMessageStringField(message, "method"),
			sandboxMessageArgsField(message),
		)
	case "api-response":
		id := sandboxMessageStringField(message, "id")
		pending := host.takePendingCall(id)
		if pending == nil {
			return
		}

		if errorText, ok := sandboxMessageOptionalStringField(message, "error"); ok && errorText != nil {
			pending.complete(nil, errors.New(*errorText))
			return
		}

		pending.complete(message["result"], nil)
	case "log":
		host.forwardWorkerLog(message)
	case "event":
		name := sandboxMessageStringField(message, "name")
		payload := message["payload"]
		switch {
		case name == "ui-message":
			if host.options.OnUIMessage != nil {
				host.options.OnUIMessage(host.options.ExtensionName, payload)
			}
		case strings.HasPrefix(name, "ext:"):
			extensions.GetExtensionEventBus().EmitExtensionEvent(
				host.options.ExtensionName,
				strings.TrimPrefix(name, "ext:"),
				payload,
			)
		}
	default:
		return
	}
}

func (host *SandboxHost) handleWorkerAPICall(id string, method string, args []any) {
	permissionError := GetSandboxPermissionDeniedError(method, &host.options.Permissions)
	if permissionError != nil {
		host.postMessage(sandboxAPIErrorMessage(id, *permissionError))
		return
	}

	handler := host.options.APIHandlers[method]
	if handler == nil {
		host.postMessage(
			sandboxAPIErrorMessage(id, fmt.Sprintf(`No handler registered for "%s"`, method)),
		)
		return
	}

	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				host.postMessage(sandboxAPIErrorMessage(id, fmt.Sprint(recovered)))
			}
		}()

		result, err := handler(args...)
		if err != nil {
			host.postMessage(sandboxAPIErrorMessage(id, fmt.Sprint(err)))
			return
		}

		host.postMessage(sandboxAPIResultMessage(id, result))
	}()
}

func (host *SandboxHost) handleWorkerExit(code int) {
	host.setRunning(false)

	if code != 0 {
		log.Printf(`[Sandbox] Worker for "%s" exited with code %d`, host.options.ExtensionName, code)
	}

	host.failPendingCalls(errors.New("Worker exited"))
	host.clearExitChannel()
}

func (host *SandboxHost) forwardWorkerLog(message extensions.SandboxMessage) {
	prefix := fmt.Sprintf("[Sandbox:%s]", host.options.ExtensionName)
	level := sandboxMessageStringField(message, "level")
	logLine := sandboxFormatLogArgs(sandboxMessageArgsField(message))

	switch level {
	case "error":
		log.Printf("%s ERROR %s", prefix, logLine)
	case "warn":
		log.Printf("%s WARN %s", prefix, logLine)
	default:
		log.Printf("%s %s", prefix, logLine)
	}
}

func (host *SandboxHost) postMessage(message extensions.SandboxMessage) {
	if host == nil {
		return
	}

	host.mu.RLock()
	worker := host.worker
	host.mu.RUnlock()

	if worker == nil {
		return
	}

	_ = worker.PostMessage(message)
}

func (host *SandboxHost) setRunning(running bool) {
	host.mu.Lock()
	host.running = running
	host.mu.Unlock()
}

func (host *SandboxHost) ensurePendingCallsLocked() {
	if host.pendingCalls == nil {
		host.pendingCalls = make(map[string]*sandboxPendingCall)
	}
}

func (host *SandboxHost) takePendingCall(id string) *sandboxPendingCall {
	if id == "" {
		return nil
	}

	host.mu.Lock()
	defer host.mu.Unlock()

	host.ensurePendingCallsLocked()

	pending := host.pendingCalls[id]
	delete(host.pendingCalls, id)
	return pending
}

func (host *SandboxHost) removePendingCall(id string) {
	if id == "" {
		return
	}

	host.mu.Lock()
	host.ensurePendingCallsLocked()
	delete(host.pendingCalls, id)
	host.mu.Unlock()
}

func (host *SandboxHost) failPendingCalls(err error) {
	host.mu.Lock()
	host.ensurePendingCallsLocked()

	pendingCalls := make([]*sandboxPendingCall, 0, len(host.pendingCalls))
	for id, pending := range host.pendingCalls {
		delete(host.pendingCalls, id)
		pendingCalls = append(pendingCalls, pending)
	}
	host.mu.Unlock()

	for _, pending := range pendingCalls {
		pending.complete(nil, err)
	}
}

func (host *SandboxHost) clearExitChannel() {
	host.mu.Lock()
	exitCh := host.exitCh
	host.exitCh = nil
	host.mu.Unlock()

	if exitCh != nil {
		close(exitCh)
	}
}

// GetSandbox mirrors getSandbox(extensionName).
func GetSandbox(extensionName string) *SandboxHost {
	activeSandboxesMu.RLock()
	defer activeSandboxesMu.RUnlock()

	return activeSandboxes[extensionName]
}

// CreateSandbox mirrors createSandbox(options).
func CreateSandbox(options extensions.SandboxHostOptions) (*SandboxHost, error) {
	existing := GetSandbox(options.ExtensionName)
	if existing != nil && existing.Running() {
		if err := existing.Stop(); err != nil {
			return nil, err
		}
	}

	host := NewSandboxHost(options)
	if err := host.Start(); err != nil {
		return nil, err
	}

	activeSandboxesMu.Lock()
	activeSandboxes[options.ExtensionName] = host
	activeSandboxesMu.Unlock()

	return host, nil
}

// DestroySandbox mirrors destroySandbox(extensionName).
func DestroySandbox(extensionName string) error {
	host := GetSandbox(extensionName)
	if host != nil {
		if err := host.Stop(); err != nil {
			return err
		}
	}

	activeSandboxesMu.Lock()
	delete(activeSandboxes, extensionName)
	activeSandboxesMu.Unlock()

	return nil
}

// DestroyAllSandboxes mirrors destroyAllSandboxes().
func DestroyAllSandboxes() error {
	activeSandboxesMu.RLock()
	hosts := make([]*SandboxHost, 0, len(activeSandboxes))
	for _, host := range activeSandboxes {
		hosts = append(hosts, host)
	}
	activeSandboxesMu.RUnlock()

	for _, host := range hosts {
		if err := host.Stop(); err != nil {
			log.Printf("[Sandbox] Failed to stop sandbox during shutdown: %v", err)
		}
	}

	activeSandboxesMu.Lock()
	clear(activeSandboxes)
	activeSandboxesMu.Unlock()

	return nil
}

func sandboxResolveHostOptions(options extensions.SandboxHostOptions) sandboxResolvedHostOptions {
	resolved := sandboxResolvedHostOptions{
		ExtensionName: options.ExtensionName,
		ExtensionDir:  options.ExtensionDir,
		EntryPoint:    options.EntryPoint,
		Permissions:   options.Permissions,
		InitTimeout:   sandboxDefaultInitTimeout,
		CallTimeout:   sandboxDefaultCallTimeout,
		APIHandlers:   make(map[string]extensions.SandboxApiHandler),
		OnUIMessage:   options.OnUIMessage,
	}

	if options.InitTimeout != nil {
		resolved.InitTimeout = time.Duration(*options.InitTimeout) * time.Millisecond
	}

	if options.CallTimeout != nil {
		resolved.CallTimeout = time.Duration(*options.CallTimeout) * time.Millisecond
	}

	if options.APIHandlers != nil {
		resolved.APIHandlers = options.APIHandlers
	}

	return resolved
}

func sandboxCreateWorker(request SandboxWorkerRequest) (SandboxWorkerHandle, error) {
	runtime := currentSandboxRuntime()
	if runtime.CreateWorker == nil {
		return nil, sandboxTodo(
			"wire worker_threads runtime for src/process/extensions/sandbox/sandbox.ts",
		)
	}

	return runtime.CreateWorker(request)
}

func sandboxWorkerScriptPath() string {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		return "sandboxWorker.js"
	}

	return filepath.Join(filepath.Dir(currentFile), "sandboxWorker.js")
}

func sandboxMessageType(message extensions.SandboxMessage) string {
	return sandboxMessageStringField(message, "type")
}

func sandboxMessageStringField(message extensions.SandboxMessage, field string) string {
	if message == nil {
		return ""
	}

	value, _ := message[field].(string)
	return value
}

func sandboxMessageOptionalStringField(
	message extensions.SandboxMessage,
	field string,
) (*string, bool) {
	if message == nil {
		return nil, false
	}

	raw, exists := message[field]
	if !exists {
		return nil, false
	}

	if raw == nil {
		return nil, true
	}

	value, ok := raw.(string)
	if !ok {
		return nil, false
	}

	return &value, true
}

func sandboxMessageArgsField(message extensions.SandboxMessage) []any {
	if message == nil {
		return nil
	}

	raw, exists := message["args"]
	if !exists || raw == nil {
		return nil
	}

	switch typed := raw.(type) {
	case []any:
		return typed
	case []string:
		args := make([]any, len(typed))
		for index, value := range typed {
			args[index] = value
		}
		return args
	default:
		return nil
	}
}

func sandboxAPICallMessage(id string, method string, args []any) extensions.SandboxMessage {
	return extensions.SandboxMessage{
		"type":   "api-call",
		"id":     id,
		"method": method,
		"args":   args,
	}
}

func sandboxAPIResultMessage(id string, result any) extensions.SandboxMessage {
	return extensions.SandboxMessage{
		"type":   "api-response",
		"id":     id,
		"result": result,
	}
}

func sandboxAPIErrorMessage(id string, errorText string) extensions.SandboxMessage {
	return extensions.SandboxMessage{
		"type":  "api-response",
		"id":    id,
		"error": errorText,
	}
}

func sandboxEventMessage(name string, payload any) extensions.SandboxMessage {
	return extensions.SandboxMessage{
		"type":    "event",
		"name":    name,
		"payload": payload,
	}
}

func sandboxShutdownMessage() extensions.SandboxMessage {
	return extensions.SandboxMessage{
		"type": "shutdown",
	}
}

func sandboxFormatLogArgs(args []any) string {
	if len(args) == 0 {
		return ""
	}

	parts := make([]string, 0, len(args))
	for _, arg := range args {
		parts = append(parts, fmt.Sprint(arg))
	}

	return strings.Join(parts, " ")
}

func newSandboxPendingCall(timeout time.Duration) *sandboxPendingCall {
	return &sandboxPendingCall{
		timer:  time.NewTimer(timeout),
		result: make(chan sandboxCallResult, 1),
	}
}

func (pending *sandboxPendingCall) complete(value any, err error) {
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

		pending.result <- sandboxCallResult{
			value: value,
			err:   err,
		}
	})
}

func sandboxTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
