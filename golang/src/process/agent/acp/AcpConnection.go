/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	types "ditto-golang/src/common/types"
	processutils "ditto-golang/src/process/utils"
)

// TODO(refactor-go): This file intentionally keeps direct dependencies on the
// mirrored ACP utility layer to stay 1:1 with src/process/agent/acp/AcpConnection.ts.
// The following helpers are expected to be implemented in
// golang/src/process/agent/acp/utils.go:
// - killChild
// - readTextFile
// - writeTextFile
// - writeJSONRPCMessage
//
// TODO(refactor-go): Replace the map-based MCP server placeholder in
// NewSessionOptions with the concrete mirror from mcpSessionConfig.go once that
// file is implemented.

const (
	defaultPromptTimeout      = 5 * time.Minute
	minimumPromptTimeout      = 30 * time.Second
	defaultRequestTimeout     = time.Minute
	initializeTimeout         = time.Minute
	keepaliveInterval         = time.Minute
	defaultWorkspacePath      = "."
	defaultPermissionOptionID = "allow"
)

var (
	commandNotFoundPattern = regexp.MustCompile(`(?i)not recognized|not found|No such file|command not found|ENOENT`)
	configLoadErrorPattern = regexp.MustCompile(`(?i)error loading config`)
	configPathPattern      = regexp.MustCompile(`(?i)error loading config:\s*([^\s:]+)`)
	staleNpmCachePattern   = regexp.MustCompile(`(?i)notarget|no matching version`)
	corruptedNpxPattern    = regexp.MustCompile(`(?i)ENOENT|ERR_MODULE_NOT_FOUND|Cannot find package`)
	npxBackends            = map[types.AcpBackend]struct{}{
		types.AcpBackendClaude:    {},
		types.AcpBackendCodex:     {},
		types.AcpBackendCodeBuddy: {},
	}
)

type ACPResult map[string]any

type PermissionSelection struct {
	OptionID string `json:"optionId"`
}

type FileOperation struct {
	Method    string  `json:"method"`
	Path      string  `json:"path"`
	Content   *string `json:"content,omitempty"`
	SessionID string  `json:"sessionId"`
}

type DisconnectError struct {
	Code   *int    `json:"code,omitempty"`
	Signal *string `json:"signal,omitempty"`
}

type PendingRequest struct {
	doneCh            chan pendingRequestResult
	timeoutTimer      *time.Timer
	method            string
	isPaused          bool
	startTime         time.Time
	timeoutDuration   time.Duration
	promptOriginTime  time.Time
	completionMu      sync.Mutex
	completionHandled bool
}

type pendingRequestResult struct {
	raw json.RawMessage
	err error
}

type NewSessionOptions struct {
	ResumeSessionID string           `json:"resumeSessionId,omitempty"`
	ForkSession     bool             `json:"forkSession,omitempty"`
	MCPServers      []map[string]any `json:"mcpServers,omitempty"`
}

type textFileReadResult struct {
	Content string `json:"content"`
}

type rawAcpEnvelope struct {
	JSONRPC string                  `json:"jsonrpc"`
	ID      *int                    `json:"id,omitempty"`
	Method  string                  `json:"method,omitempty"`
	Params  json.RawMessage         `json:"params,omitempty"`
	Result  json.RawMessage         `json:"result,omitempty"`
	Error   *types.AcpResponseError `json:"error,omitempty"`
}

type processExitState struct {
	code   *int
	signal *string
	err    error
}

type stderrCapture struct {
	mu   sync.Mutex
	head string
	tail string
}

type permissionOutcome struct {
	Outcome  string `json:"outcome"`
	OptionID string `json:"optionId"`
}

type permissionResult struct {
	Outcome permissionOutcome `json:"outcome"`
}

type fileReadParams struct {
	Path      string `json:"path"`
	SessionID string `json:"sessionId,omitempty"`
}

type fileWriteParams struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	SessionID string `json:"sessionId,omitempty"`
}

type initializeParams struct {
	ProtocolVersion    int                          `json:"protocolVersion"`
	ClientCapabilities initializeClientCapabilities `json:"clientCapabilities"`
}

type initializeClientCapabilities struct {
	FS initializeClientFS `json:"fs"`
}

type initializeClientFS struct {
	ReadTextFile  bool `json:"readTextFile"`
	WriteTextFile bool `json:"writeTextFile"`
}

type promptContentItem struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type promptRequestParams struct {
	SessionID string              `json:"sessionId"`
	Prompt    []promptContentItem `json:"prompt"`
}

type sessionCancelParams struct {
	SessionID string `json:"sessionId"`
}

type sessionModeParams struct {
	SessionID string `json:"sessionId"`
	ModeID    string `json:"modeId"`
}

type sessionModelParams struct {
	SessionID string `json:"sessionId"`
	ModelID   string `json:"modelId"`
}

type sessionConfigOptionParams struct {
	SessionID string `json:"sessionId"`
	ConfigID  string `json:"configId"`
	Value     string `json:"value"`
}

type sessionNewParams struct {
	Cwd             string           `json:"cwd"`
	MCPServers      []map[string]any `json:"mcpServers"`
	Meta            map[string]any   `json:"_meta,omitempty"`
	ResumeSessionID string           `json:"resumeSessionId,omitempty"`
	ForkSession     bool             `json:"forkSession,omitempty"`
}

type sessionLoadParams struct {
	SessionID  string           `json:"sessionId"`
	Cwd        string           `json:"cwd"`
	MCPServers []map[string]any `json:"mcpServers"`
}

type AcpConnection struct {
	mu sync.Mutex

	child           *ChildProcess
	pendingRequests map[int]*PendingRequest
	nextRequestID   int
	sessionID       string
	isInitialized   bool
	backend         *types.AcpBackend

	initializeResponse ACPResult
	workingDir         string

	configOptions []types.AcpSessionConfigOption
	models        *types.AcpSessionModels

	promptTimeout time.Duration

	lastPromptSentAt   time.Time
	firstChunkReceived bool

	OnSessionUpdate     func(data types.AcpSessionUpdate)
	OnPermissionRequest func(data types.AcpPermissionRequest) (PermissionSelection, error)
	OnEndTurn           func()
	OnPromptUsage       func(usage types.AcpPromptResponseUsage)
	OnFileOperation     func(operation FileOperation)
	OnDisconnect        func(err DisconnectError)

	isSetupComplete bool
	isDetached      bool
	isTerminating   bool
	childExited     bool

	promptKeepaliveTicker *time.Ticker
	promptKeepaliveStop   chan struct{}
}

func NewAcpConnection() *AcpConnection {
	return &AcpConnection{
		pendingRequests:    make(map[int]*PendingRequest),
		workingDir:         mustGetWorkingDir(),
		promptTimeout:      defaultPromptTimeout,
		firstChunkReceived: true,
		OnSessionUpdate:    func(data types.AcpSessionUpdate) {},
		OnPermissionRequest: func(data types.AcpPermissionRequest) (PermissionSelection, error) {
			return PermissionSelection{OptionID: defaultPermissionOptionID}, nil
		},
		OnEndTurn:       func() {},
		OnPromptUsage:   func(usage types.AcpPromptResponseUsage) {},
		OnFileOperation: func(operation FileOperation) {},
		OnDisconnect:    func(err DisconnectError) {},
	}
}

// BuildStartupErrorMessage mirrors the TS implementation and is exported for unit testing.
func BuildStartupErrorMessage(
	backend string,
	code *int,
	signal *string,
	stderrCombined string,
	spawnErrorMessage *string,
	resolvedBackend *string,
) string {
	var errMsg string

	switch {
	case stderrCombined != "":
		errMsg = fmt.Sprintf("%s ACP process exited during startup (code: %s):\n%s", backend, formatOptionalInt(code), stderrCombined)
	case code != nil && *code == 0:
		errMsg = fmt.Sprintf(
			"%s ACP process exited during startup (code: 0). This usually means the installed %s CLI version does not support ACP mode. Please upgrade to a newer version that supports ACP.",
			backend,
			backend,
		)
	default:
		errMsg = fmt.Sprintf(
			"%s ACP process exited during startup (code: %s, signal: %s)",
			backend,
			formatOptionalInt(code),
			formatOptionalString(signal),
		)
	}

	if !isZeroOrNil(code) && commandNotFoundPattern.MatchString(stderrCombined+derefString(spawnErrorMessage)) {
		cliHint := backend
		if resolvedBackend != nil && *resolvedBackend != "" {
			cliHint = *resolvedBackend
		}

		errMsg = fmt.Sprintf("'%s' CLI not found. Please install it or update the CLI path in Settings.\n%s", cliHint, stderrCombined)
	}

	if !isZeroOrNil(code) && configLoadErrorPattern.MatchString(stderrCombined) {
		configHint := "the CLI config file"
		if matches := configPathPattern.FindStringSubmatch(stderrCombined); len(matches) > 1 && matches[1] != "" {
			configHint = matches[1]
		}

		errMsg = fmt.Sprintf(
			"%s CLI failed to start due to a config file error. Please review or temporarily rename %s and try again.\n%s",
			backend,
			configHint,
			stderrCombined,
		)
	}

	return errMsg
}

func (c *AcpConnection) SetPromptTimeout(seconds int) {
	if seconds < int(minimumPromptTimeout.Seconds()) {
		seconds = int(minimumPromptTimeout.Seconds())
	}

	c.mu.Lock()
	c.promptTimeout = time.Duration(seconds) * time.Second
	c.mu.Unlock()
}

func (c *AcpConnection) terminateChild() error {
	c.mu.Lock()
	if c.child == nil {
		c.isDetached = false
		c.mu.Unlock()
		return nil
	}

	child := c.child
	isDetached := c.isDetached
	c.isTerminating = true
	c.mu.Unlock()

	killChild(child, isDetached)

	c.mu.Lock()
	c.child = nil
	c.isDetached = false
	c.mu.Unlock()

	return nil
}

func (c *AcpConnection) spawnAndSetup(result SpawnResult, backend string) error {
	c.mu.Lock()
	c.child = result.Child
	c.isDetached = result.IsDetached
	c.isTerminating = false
	c.childExited = false
	c.mu.Unlock()

	return c.setupChildProcessHandlers(backend)
}

func (c *AcpConnection) connectGenericBackend(
	backend string,
	cliPath string,
	workingDir string,
	acpArgs []string,
	customEnv map[string]string,
) error {
	result, err := SpawnGenericBackend(backend, cliPath, workingDir, acpArgs, customEnv)
	if err != nil {
		return err
	}

	return c.spawnAndSetup(result, backend)
}

func (c *AcpConnection) Connect(
	backend types.AcpBackend,
	cliPath string,
	workingDir string,
	acpArgs []string,
	customEnv map[string]string,
) error {
	connectStart := time.Now()
	if ACPPerfLog {
		log.Printf("[ACP-PERF] connect: start backend=%s", backend)
	}

	err := c.doConnect(backend, cliPath, workingDir, acpArgs, customEnv)
	if err != nil {
		errMsg := err.Error()

		if _, ok := npxBackends[backend]; ok && staleNpmCachePattern.MatchString(errMsg) {
			log.Printf("[ACP] Detected stale npm cache for %s, cleaning and retrying...", backend)

			cleanEnv := PrepareCleanEnv()
			npmPath := strings.Replace(processutils.ResolveNpxPath(cleanEnv), "npx.cmd", "npm.cmd", 1)
			npmPath = strings.Replace(npmPath, "npx", "npm", 1)

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			cmd := exec.CommandContext(ctx, npmPath, "cache", "clean", "--force")
			cmd.Env = envMapToSlice(cleanEnv)

			if cleanErr := cmd.Run(); cleanErr != nil {
				log.Printf("[ACP] Failed to clean npm cache: %v", cleanErr)
				return err
			}

			log.Printf("[ACP] npm cache cleaned, retrying connection...")
			if retryErr := c.doConnect(backend, cliPath, workingDir, acpArgs, customEnv); retryErr != nil {
				return retryErr
			}
		} else if _, ok := npxBackends[backend]; ok && strings.Contains(errMsg, "_npx") && corruptedNpxPattern.MatchString(errMsg) {
			log.Printf("[ACP] Detected corrupted npx cache for %s, cleaning _npx and retrying...", backend)

			npxCacheDir := processutils.GetNpxCacheDir()
			if cleanErr := os.RemoveAll(npxCacheDir); cleanErr != nil {
				log.Printf("[ACP] Failed to clean npx cache: %v", cleanErr)
				return err
			}

			log.Printf("[ACP] Cleaned corrupted npx cache: %s", npxCacheDir)
			if retryErr := c.doConnect(backend, cliPath, workingDir, acpArgs, customEnv); retryErr != nil {
				return retryErr
			}
		} else {
			return err
		}
	}

	if ACPPerfLog {
		log.Printf("[ACP-PERF] connect: total %dms", time.Since(connectStart).Milliseconds())
	}

	return nil
}

func (c *AcpConnection) doConnect(
	backend types.AcpBackend,
	cliPath string,
	workingDir string,
	acpArgs []string,
	customEnv map[string]string,
) error {
	c.mu.Lock()
	hasChild := c.child != nil
	c.mu.Unlock()

	if hasChild {
		if err := c.Disconnect(); err != nil {
			return err
		}
	}

	c.mu.Lock()
	backendCopy := backend
	c.backend = &backendCopy
	if workingDir != "" {
		c.workingDir = workingDir
	}
	c.mu.Unlock()

	npxHooks := NpxConnectHooks{
		Setup: func(result SpawnResult) error {
			return c.spawnAndSetup(result, string(backend))
		},
		Cleanup: func() error {
			if err := c.terminateChild(); err != nil {
				return err
			}

			c.mu.Lock()
			c.isSetupComplete = false
			c.mu.Unlock()
			return nil
		},
	}

	switch backend {
	case types.AcpBackendClaude:
		return ConnectClaude(workingDir, npxHooks)
	case types.AcpBackendCodeBuddy:
		return ConnectCodebuddy(workingDir, npxHooks)
	case types.AcpBackendCodex:
		return ConnectCodex(workingDir, npxHooks)
	case types.AcpBackendGemini,
		types.AcpBackendQwen,
		types.AcpBackendIFlow,
		types.AcpBackendDroid,
		types.AcpBackendGoose,
		types.AcpBackendAuggie,
		types.AcpBackendKimi,
		types.AcpBackendOpenCode,
		types.AcpBackendCopilot,
		types.AcpBackendQoder,
		types.AcpBackendVibe,
		types.AcpBackendCursor,
		types.AcpBackendKiro:
		if cliPath == "" {
			return fmt.Errorf("CLI path is required for %s backend", backend)
		}
		return c.connectGenericBackend(string(backend), cliPath, workingDir, acpArgs, customEnv)
	case types.AcpBackendCustom:
		if cliPath == "" {
			return errors.New("Custom agent CLI path/command is required")
		}
		return c.connectGenericBackend(string(types.AcpBackendCustom), cliPath, workingDir, acpArgs, customEnv)
	default:
		return fmt.Errorf("unsupported backend: %s", backend)
	}
}

func (c *AcpConnection) setupChildProcessHandlers(backend string) error {
	c.mu.Lock()
	child := c.child
	c.mu.Unlock()

	if child == nil {
		return fmt.Errorf("[ACP %s] child process not initialized", backend)
	}

	stderrState := &stderrCapture{}
	go captureStderr(child.Stderr, backend, stderrState, c.handleRuntimeStderrChunk)
	go c.readStdoutLoop(child.Stdout)

	processExitCh := make(chan processExitState, 1)
	go func() {
		waitErr := child.Cmd.Wait()
		exitState := extractProcessExitState(child.Cmd, waitErr)

		c.mu.Lock()
		setupComplete := c.isSetupComplete
		terminating := c.isTerminating
		if terminating {
			c.isTerminating = false
			c.childExited = true
			c.mu.Unlock()
			return
		}
		c.childExited = true
		c.mu.Unlock()

		if !setupComplete {
			processExitCh <- exitState
			return
		}

		c.handleProcessExit(exitState.code, exitState.signal)
	}()

	if child.Cmd == nil || child.Cmd.Process == nil {
		return fmt.Errorf("%s ACP process failed to start or exited immediately", backend)
	}

	initStart := time.Now()
	initCh := make(chan error, 1)
	go func() {
		_, err := c.initialize()
		initCh <- err
	}()

	select {
	case err := <-initCh:
		if err != nil {
			return err
		}
	case <-time.After(initializeTimeout):
		return errors.New("Initialize timeout after 60 seconds")
	case exitState := <-processExitCh:
		stderrCombined := stderrState.combined()
		errMsg := BuildStartupErrorMessage(
			backend,
			exitState.code,
			exitState.signal,
			stderrCombined,
			nil,
			c.CurrentBackendString(),
		)
		if exitState.err != nil && stderrCombined == "" {
			return fmt.Errorf("%s: %w", errMsg, exitState.err)
		}
		return errors.New(errMsg)
	}

	c.mu.Lock()
	c.isSetupComplete = true
	c.mu.Unlock()

	select {
	case exitState := <-processExitCh:
		c.handleProcessExit(exitState.code, exitState.signal)
		stderrCombined := stderrState.combined()
		errMsg := BuildStartupErrorMessage(
			backend,
			exitState.code,
			exitState.signal,
			stderrCombined,
			nil,
			c.CurrentBackendString(),
		)
		return errors.New(errMsg)
	default:
	}

	if ACPPerfLog {
		log.Printf("[ACP-PERF] connect: protocol initialized %dms", time.Since(initStart).Milliseconds())
	}

	return nil
}

func (c *AcpConnection) handleProcessExit(code *int, signal *string) {
	c.stopPromptKeepalive()

	c.mu.Lock()
	pending := c.drainPendingRequestsLocked()
	c.sessionID = ""
	c.isInitialized = false
	c.isSetupComplete = false
	c.isDetached = false
	c.backend = nil
	c.initializeResponse = nil
	c.configOptions = nil
	c.models = nil
	c.child = nil
	c.childExited = true
	onDisconnect := c.OnDisconnect
	c.mu.Unlock()

	exitErr := fmt.Errorf(
		"ACP process exited unexpectedly (code: %s, signal: %s)",
		formatOptionalInt(code),
		formatOptionalString(signal),
	)
	for _, request := range pending {
		request.complete(nil, exitErr)
	}

	onDisconnect(DisconnectError{Code: code, Signal: signal})
}

func (c *AcpConnection) sendRequest(method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	id := c.nextRequestID
	c.nextRequestID++
	timeoutDuration := defaultRequestTimeout
	if method == "session/prompt" {
		timeoutDuration = c.promptTimeout
	}

	request := &PendingRequest{
		doneCh:           make(chan pendingRequestResult, 1),
		method:           method,
		startTime:        time.Now(),
		timeoutDuration:  timeoutDuration,
		promptOriginTime: time.Now(),
	}
	request.timeoutTimer = time.AfterFunc(timeoutDuration, func() {
		c.mu.Lock()
		current, exists := c.pendingRequests[id]
		c.mu.Unlock()
		if exists && current != nil && !current.isPaused {
			c.handlePromptTimeout(id, current)
		}
	})

	c.pendingRequests[id] = request
	c.mu.Unlock()

	message := types.AcpRequest{
		JSONRPC: types.JSONRPCVersion,
		ID:      id,
		Method:  method,
		Params:  params,
	}

	c.sendMessage(message)

	result := <-request.doneCh
	return result.raw, result.err
}

func (c *AcpConnection) handlePromptTimeout(requestID int, request *PendingRequest) {
	c.mu.Lock()
	current, exists := c.pendingRequests[requestID]
	if !exists || current != request {
		c.mu.Unlock()
		return
	}
	delete(c.pendingRequests, requestID)
	c.mu.Unlock()

	if request.method == "session/prompt" {
		c.CancelPrompt()
	}

	timeoutErr := fmt.Errorf(
		"%s timed out after %d seconds",
		timeoutLabelForMethod(request.method),
		int(request.timeoutDuration.Seconds()),
	)
	request.complete(nil, timeoutErr)
}

func (c *AcpConnection) pauseRequestTimeout(requestID int) {
	c.mu.Lock()
	defer c.mu.Unlock()

	request := c.pendingRequests[requestID]
	if request == nil || request.isPaused || request.timeoutTimer == nil {
		return
	}

	request.timeoutTimer.Stop()
	request.isPaused = true
	request.timeoutTimer = nil
}

func (c *AcpConnection) resumeRequestTimeout(requestID int) {
	c.mu.Lock()
	defer c.mu.Unlock()

	request := c.pendingRequests[requestID]
	if request == nil || !request.isPaused {
		return
	}

	request.startTime = time.Now()
	request.promptOriginTime = time.Now()
	request.timeoutTimer = time.AfterFunc(request.timeoutDuration, func() {
		c.mu.Lock()
		current, exists := c.pendingRequests[requestID]
		c.mu.Unlock()
		if exists && current != nil && !current.isPaused {
			c.handlePromptTimeout(requestID, current)
		}
	})
	request.isPaused = false
}

func (c *AcpConnection) pauseSessionPromptTimeouts() {
	c.mu.Lock()
	ids := c.pendingRequestIDsLocked("session/prompt", false)
	c.mu.Unlock()

	for _, id := range ids {
		c.pauseRequestTimeout(id)
	}
}

func (c *AcpConnection) resumeSessionPromptTimeouts() {
	c.mu.Lock()
	ids := c.pendingRequestIDsLocked("session/prompt", true)
	c.mu.Unlock()

	for _, id := range ids {
		c.resumeRequestTimeout(id)
	}
}

func (c *AcpConnection) resetSessionPromptTimeouts() {
	c.mu.Lock()
	defer c.mu.Unlock()

	for id, request := range c.pendingRequests {
		if request.method != "session/prompt" || request.isPaused || request.timeoutTimer == nil {
			continue
		}

		request.timeoutTimer.Stop()
		request.startTime = time.Now()
		requestID := id
		pendingRequest := request
		request.timeoutTimer = time.AfterFunc(request.timeoutDuration, func() {
			c.mu.Lock()
			current, exists := c.pendingRequests[requestID]
			c.mu.Unlock()
			if exists && current == pendingRequest && !pendingRequest.isPaused {
				c.handlePromptTimeout(requestID, pendingRequest)
			}
		})
	}
}

func (c *AcpConnection) isChildAlive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.child != nil &&
		c.child.Cmd != nil &&
		c.child.Cmd.Process != nil &&
		!c.childExited
}

func (c *AcpConnection) startPromptKeepalive() {
	c.stopPromptKeepalive()

	ticker := time.NewTicker(keepaliveInterval)
	stopCh := make(chan struct{})

	c.mu.Lock()
	c.promptKeepaliveTicker = ticker
	c.promptKeepaliveStop = stopCh
	c.mu.Unlock()

	go func() {
		for {
			select {
			case <-ticker.C:
				if !c.isChildAlive() {
					continue
				}

				now := time.Now()
				c.mu.Lock()
				hasEligibleRequest := false
				for _, request := range c.pendingRequests {
					if request.method == "session/prompt" && now.Sub(request.promptOriginTime) < request.timeoutDuration {
						hasEligibleRequest = true
						break
					}
				}
				c.mu.Unlock()

				if hasEligibleRequest {
					c.resetSessionPromptTimeouts()
				}
			case <-stopCh:
				return
			}
		}
	}()
}

func (c *AcpConnection) stopPromptKeepalive() {
	c.mu.Lock()
	ticker := c.promptKeepaliveTicker
	stopCh := c.promptKeepaliveStop
	c.promptKeepaliveTicker = nil
	c.promptKeepaliveStop = nil
	c.mu.Unlock()

	if ticker != nil {
		ticker.Stop()
	}
	if stopCh != nil {
		close(stopCh)
	}
}

func (c *AcpConnection) sendMessage(message any) {
	c.mu.Lock()
	child := c.child
	c.mu.Unlock()

	if child == nil {
		return
	}

	writeJSONRPCMessage(child, message)
}

func (c *AcpConnection) sendResponseMessage(response types.AcpResponse) {
	c.mu.Lock()
	child := c.child
	c.mu.Unlock()

	if child == nil {
		return
	}

	writeJSONRPCMessage(child, response)
}

func (c *AcpConnection) handleMessage(rawLine []byte) {
	var envelope rawAcpEnvelope
	if err := json.Unmarshal(rawLine, &envelope); err != nil {
		return
	}

	if envelope.Method != "" {
		if err := c.handleIncomingRequest(envelope); err != nil {
			log.Printf("[ACP] Failed to handle incoming request: %v", err)
		}
		return
	}

	if envelope.ID == nil {
		return
	}

	c.mu.Lock()
	request, exists := c.pendingRequests[*envelope.ID]
	if exists {
		delete(c.pendingRequests, *envelope.ID)
	}
	c.mu.Unlock()

	if !exists || request == nil {
		return
	}

	if envelope.Error != nil {
		errorMsg := envelope.Error.Message
		if errorMsg == "" {
			errorMsg = "Unknown ACP error"
		}
		request.complete(nil, errors.New(errorMsg))
		return
	}

	if resultMap, err := decodeACPResult(envelope.Result); err == nil {
		if stopReason, _ := resultMap["stopReason"].(string); stopReason == "end_turn" {
			c.OnEndTurn()
		}

		if usageValue, ok := resultMap["usage"]; ok {
			var usage types.AcpPromptResponseUsage
			if decodeErr := decodeViaJSON(usageValue, &usage); decodeErr == nil {
				if _, hasTotalTokens := getIntFromMapKey(usageValue, "totalTokens"); hasTotalTokens {
					c.OnPromptUsage(usage)
				}
			}
		}
	}

	request.complete(envelope.Result, nil)
}

func (c *AcpConnection) handleIncomingRequest(envelope rawAcpEnvelope) error {
	var result any

	switch envelope.Method {
	case string(types.ACPMethods.SessionUpdate):
		if !c.firstChunkReceived && !c.lastPromptSentAt.IsZero() {
			c.firstChunkReceived = true
			if ACPPerfLog {
				log.Printf(
					"[ACP-PERF] stream: first chunk received %dms (since prompt sent)",
					time.Since(c.lastPromptSentAt).Milliseconds(),
				)
			}
		}

		c.resetSessionPromptTimeouts()

		sessionUpdate, err := decodeSessionUpdate(envelope.Params)
		if err != nil {
			return err
		}

		if configUpdate, ok := sessionUpdate.(types.ConfigOptionsUpdatePayload); ok {
			c.mu.Lock()
			c.configOptions = cloneConfigOptions(configUpdate.Update.ConfigOptions)
			c.mu.Unlock()
		}

		c.OnSessionUpdate(sessionUpdate)
	case string(types.ACPMethods.RequestPermission):
		var params types.AcpPermissionRequest
		if err := json.Unmarshal(envelope.Params, &params); err != nil {
			return err
		}

		permissionResult, err := c.handlePermissionRequest(params)
		if err != nil {
			return err
		}
		result = permissionResult
	case string(types.ACPMethods.ReadTextFile):
		var params fileReadParams
		if err := json.Unmarshal(envelope.Params, &params); err != nil {
			return err
		}

		readResult, err := c.handleReadOperation(params)
		if err != nil {
			return err
		}
		result = readResult
	case string(types.ACPMethods.WriteTextFile):
		var params fileWriteParams
		if err := json.Unmarshal(envelope.Params, &params); err != nil {
			return err
		}

		writeResult, err := c.handleWriteOperation(params)
		if err != nil {
			return err
		}
		result = writeResult
	default:
		return nil
	}

	if envelope.ID != nil {
		c.sendResponseMessage(types.AcpResponse{
			JSONRPC: types.JSONRPCVersion,
			ID:      *envelope.ID,
			Result:  result,
		})
	}

	return nil
}

func (c *AcpConnection) handlePermissionRequest(params types.AcpPermissionRequest) (permissionResult, error) {
	c.pauseSessionPromptTimeouts()
	defer c.resumeSessionPromptTimeouts()

	response, err := c.OnPermissionRequest(params)
	if err != nil {
		log.Printf("Permission request failed: %v", err)
		return permissionResult{
			Outcome: permissionOutcome{
				Outcome:  "rejected",
				OptionID: "reject_once",
			},
		}, nil
	}

	outcome := "selected"
	if strings.Contains(response.OptionID, "reject") {
		outcome = "rejected"
	}

	return permissionResult{
		Outcome: permissionOutcome{
			Outcome:  outcome,
			OptionID: response.OptionID,
		},
	}, nil
}

func (c *AcpConnection) resolveWorkspacePath(targetPath string) string {
	c.mu.Lock()
	workingDir := c.workingDir
	c.mu.Unlock()

	if targetPath == "" {
		return workingDir
	}

	if filepath.IsAbs(targetPath) {
		return targetPath
	}

	return filepath.Join(workingDir, targetPath)
}

func (c *AcpConnection) initialize() (ACPResult, error) {
	raw, err := c.sendRequest("initialize", initializeParams{
		ProtocolVersion: 1,
		ClientCapabilities: initializeClientCapabilities{
			FS: initializeClientFS{
				ReadTextFile:  true,
				WriteTextFile: true,
			},
		},
	})
	if err != nil {
		return nil, err
	}

	response, err := decodeACPResult(raw)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	c.isInitialized = true
	c.initializeResponse = cloneACPResult(response)
	c.mu.Unlock()

	return response, nil
}

func (c *AcpConnection) Authenticate(methodID string) (ACPResult, error) {
	var params any
	if methodID != "" {
		params = map[string]any{"methodId": methodID}
	}

	raw, err := c.sendRequest("authenticate", params)
	if err != nil {
		return nil, err
	}

	return decodeACPResult(raw)
}

func (c *AcpConnection) NewSession(cwd string, options *NewSessionOptions) (ACPResult, error) {
	normalizedCwd := c.normalizeCwdForAgent(cwd)

	var meta map[string]any
	if backend := c.CurrentBackend(); backend != nil &&
		(*backend == types.AcpBackendClaude || *backend == types.AcpBackendCodeBuddy) &&
		options != nil &&
		options.ResumeSessionID != "" {
		meta = map[string]any{
			"claudeCode": map[string]any{
				"options": map[string]any{
					"resume": options.ResumeSessionID,
				},
			},
		}
	}

	params := sessionNewParams{
		Cwd:        normalizedCwd,
		MCPServers: emptyMCPServers(options),
		Meta:       meta,
	}

	if backend := c.CurrentBackend(); backend != nil &&
		*backend != types.AcpBackendClaude &&
		*backend != types.AcpBackendCodeBuddy &&
		options != nil &&
		options.ResumeSessionID != "" {
		params.ResumeSessionID = options.ResumeSessionID
	}
	if options != nil && options.ForkSession {
		params.ForkSession = true
	}

	raw, err := c.sendRequest("session/new", params)
	if err != nil {
		return nil, err
	}

	response, err := decodeACPResult(raw)
	if err != nil {
		return nil, err
	}

	if sessionID := getStringFromResult(response, "sessionId"); sessionID != "" {
		c.mu.Lock()
		c.sessionID = sessionID
		c.mu.Unlock()
	}

	c.parseSessionCapabilities(response)

	if ACPPerfLog {
		if serialized, marshalErr := json.MarshalIndent(response, "", "  "); marshalErr == nil {
			log.Printf("[ACP %s] session/new response: %s", derefBackend(c.CurrentBackend()), string(serialized))
		}
	}

	return response, nil
}

func (c *AcpConnection) LoadSession(sessionID string, cwd string) (ACPResult, error) {
	normalizedCwd := c.normalizeCwdForAgent(cwd)

	raw, err := c.sendRequest("session/load", sessionLoadParams{
		SessionID:  sessionID,
		Cwd:        normalizedCwd,
		MCPServers: []map[string]any{},
	})
	if err != nil {
		return nil, err
	}

	response, err := decodeACPResult(raw)
	if err != nil {
		return nil, err
	}

	resolvedSessionID := getStringFromResult(response, "sessionId")
	if resolvedSessionID == "" {
		resolvedSessionID = sessionID
	}

	c.mu.Lock()
	c.sessionID = resolvedSessionID
	c.mu.Unlock()

	processutils.MainLog("[ACP "+derefBackend(c.CurrentBackend())+"]", "session/load completed", map[string]any{
		"sessionId": resolvedSessionID,
	})

	c.parseSessionCapabilities(response)
	return response, nil
}

func (c *AcpConnection) parseSessionCapabilities(response ACPResult) {
	if response == nil {
		return
	}

	if value, ok := response["configOptions"]; ok {
		var configOptions []types.AcpSessionConfigOption
		if err := decodeViaJSON(value, &configOptions); err == nil {
			c.mu.Lock()
			c.configOptions = cloneConfigOptions(configOptions)
			c.mu.Unlock()
		}
	}

	var models *types.AcpSessionModels
	if value, ok := response["models"]; ok {
		var decoded types.AcpSessionModels
		if err := decodeViaJSON(value, &decoded); err == nil {
			models = &decoded
		}
	} else if metaValue, ok := response["_meta"]; ok {
		metaMap, _ := metaValue.(map[string]any)
		if metaModels, ok := metaMap["models"]; ok {
			var decoded types.AcpSessionModels
			if err := decodeViaJSON(metaModels, &decoded); err == nil {
				models = &decoded
			}
		}
	}

	if models != nil {
		c.mu.Lock()
		c.models = cloneSessionModels(models)
		c.mu.Unlock()
	}

	backend := c.CurrentBackend()
	if backend != nil && *backend == types.AcpBackendCodex {
		c.mu.Lock()
		configOptions := cloneConfigOptions(c.configOptions)
		modelsCopy := cloneSessionModels(c.models)
		c.mu.Unlock()

		unifiedModelInfo := BuildAcpModelInfo(configOptions, modelsCopy)
		var configOptionModelCount int
		for _, option := range configOptions {
			if option.Category == "model" && option.Type == types.AcpSessionConfigOptionTypeSelect {
				configOptionModelCount = len(option.Options)
				break
			}
		}

		processutils.MainLog("[ACP codex]", "session capabilities parsed", map[string]any{
			"rawCurrentModelId":      currentModelIDOrNil(modelsCopy),
			"rawAvailableModelCount": availableModelCount(modelsCopy),
			"configOptionModelCount": configOptionModelCount,
			"unified":                SummarizeAcpModelInfo(unifiedModelInfo),
		})
	}
}

func (c *AcpConnection) normalizeCwdForAgent(cwd string) string {
	if cwd == "" {
		return defaultWorkspacePath
	}

	backend := c.CurrentBackend()
	if backend != nil && (*backend == types.AcpBackendCopilot || *backend == types.AcpBackendCodex) {
		absPath, err := filepath.Abs(cwd)
		if err != nil {
			return cwd
		}
		return absPath
	}

	c.mu.Lock()
	workingDir := c.workingDir
	c.mu.Unlock()

	workspaceRoot, err := filepath.Abs(workingDir)
	if err != nil {
		log.Printf("[ACP] Failed to normalize cwd for agent, using default \".\": %v", err)
		return defaultWorkspacePath
	}

	requested, err := filepath.Abs(cwd)
	if err != nil {
		log.Printf("[ACP] Failed to normalize cwd for agent, using default \".\": %v", err)
		return defaultWorkspacePath
	}

	relative, err := filepath.Rel(workspaceRoot, requested)
	if err != nil {
		log.Printf("[ACP] Failed to normalize cwd for agent, using default \".\": %v", err)
		return defaultWorkspacePath
	}

	if relative == "." {
		return defaultWorkspacePath
	}

	if relative != "" && !strings.HasPrefix(relative, "..") && !filepath.IsAbs(relative) {
		return relative
	}

	return defaultWorkspacePath
}

func (c *AcpConnection) SendPrompt(prompt string) (ACPResult, error) {
	c.mu.Lock()
	sessionID := c.sessionID
	c.lastPromptSentAt = time.Now()
	c.firstChunkReceived = false
	backend := derefBackend(c.backend)
	c.mu.Unlock()

	if sessionID == "" {
		return nil, errors.New("No active ACP session")
	}

	if ACPPerfLog {
		log.Printf("[ACP-PERF] send: prompt sent to %s", backend)
	}

	c.startPromptKeepalive()
	defer c.stopPromptKeepalive()

	raw, err := c.sendRequest("session/prompt", promptRequestParams{
		SessionID: sessionID,
		Prompt: []promptContentItem{
			{Type: "text", Text: prompt},
		},
	})
	if err != nil {
		return nil, err
	}

	return decodeACPResult(raw)
}

func (c *AcpConnection) CancelPrompt() {
	c.mu.Lock()
	sessionID := c.sessionID
	if sessionID == "" {
		c.mu.Unlock()
		return
	}

	pendingToResolve := make([]*PendingRequest, 0)
	for id, request := range c.pendingRequests {
		if request.method != "session/prompt" {
			continue
		}
		if request.timeoutTimer != nil {
			request.timeoutTimer.Stop()
		}
		delete(c.pendingRequests, id)
		pendingToResolve = append(pendingToResolve, request)
	}
	c.mu.Unlock()

	c.sendMessage(types.AcpNotification{
		JSONRPC: types.JSONRPCVersion,
		Method:  "session/cancel",
		Params: sessionCancelParams{
			SessionID: sessionID,
		},
	})

	for _, request := range pendingToResolve {
		request.complete(nil, nil)
	}
}

func (c *AcpConnection) SetSessionMode(modeID string) (ACPResult, error) {
	c.mu.Lock()
	sessionID := c.sessionID
	c.mu.Unlock()

	if sessionID == "" {
		return nil, errors.New("No active ACP session")
	}

	raw, err := c.sendRequest("session/set_mode", sessionModeParams{
		SessionID: sessionID,
		ModeID:    modeID,
	})
	if err != nil {
		return nil, err
	}

	return decodeACPResult(raw)
}

func (c *AcpConnection) SetModel(modelID string) (ACPResult, error) {
	c.mu.Lock()
	sessionID := c.sessionID
	c.mu.Unlock()

	if sessionID == "" {
		return nil, errors.New("No active ACP session")
	}

	raw, err := c.sendRequest("session/set_model", sessionModelParams{
		SessionID: sessionID,
		ModelID:   modelID,
	})
	if err != nil {
		return nil, err
	}

	response, err := decodeACPResult(raw)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	if c.models != nil {
		modelsCopy := *c.models
		modelsCopy.CurrentModelID = modelID
		c.models = &modelsCopy
	}

	if c.configOptions != nil {
		updated := make([]types.AcpSessionConfigOption, 0, len(c.configOptions))
		for _, option := range c.configOptions {
			if option.Category == "model" {
				option.CurrentValue = modelID
				option.SelectedValue = modelID
			}
			updated = append(updated, option)
		}
		c.configOptions = updated
	}
	c.mu.Unlock()

	return response, nil
}

func (c *AcpConnection) SetConfigOption(configID string, value string) (ACPResult, error) {
	c.mu.Lock()
	sessionID := c.sessionID
	c.mu.Unlock()

	if sessionID == "" {
		return nil, errors.New("No active ACP session")
	}

	raw, err := c.sendRequest(string(types.ACPMethods.SetConfigOption), sessionConfigOptionParams{
		SessionID: sessionID,
		ConfigID:  configID,
		Value:     value,
	})
	if err != nil {
		return nil, err
	}

	response, err := decodeACPResult(raw)
	if err != nil {
		return nil, err
	}

	if value, ok := response["configOptions"]; ok {
		var configOptions []types.AcpSessionConfigOption
		if decodeErr := decodeViaJSON(value, &configOptions); decodeErr == nil {
			c.mu.Lock()
			c.configOptions = cloneConfigOptions(configOptions)
			c.mu.Unlock()
			return response, nil
		}
	}

	c.mu.Lock()
	if c.configOptions != nil {
		updated := make([]types.AcpSessionConfigOption, 0, len(c.configOptions))
		for _, option := range c.configOptions {
			if option.ID == configID {
				option.CurrentValue = value
				option.SelectedValue = value
			}
			updated = append(updated, option)
		}
		c.configOptions = updated
	}
	c.mu.Unlock()

	return response, nil
}

func (c *AcpConnection) GetConfigOptions() []types.AcpSessionConfigOption {
	c.mu.Lock()
	defer c.mu.Unlock()

	return cloneConfigOptions(c.configOptions)
}

func (c *AcpConnection) GetModels() *types.AcpSessionModels {
	c.mu.Lock()
	defer c.mu.Unlock()

	return cloneSessionModels(c.models)
}

func (c *AcpConnection) Disconnect() error {
	c.stopPromptKeepalive()
	if err := c.terminateChild(); err != nil {
		return err
	}

	c.mu.Lock()
	for _, request := range c.pendingRequests {
		if request.timeoutTimer != nil {
			request.timeoutTimer.Stop()
		}
	}
	c.pendingRequests = make(map[int]*PendingRequest)
	c.sessionID = ""
	c.isInitialized = false
	c.isSetupComplete = false
	c.isDetached = false
	c.backend = nil
	c.initializeResponse = nil
	c.configOptions = nil
	c.models = nil
	c.childExited = false
	c.isTerminating = false
	c.mu.Unlock()

	return nil
}

func (c *AcpConnection) IsConnected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.child != nil && !c.childExited
}

func (c *AcpConnection) HasActiveSession() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.sessionID != ""
}

func (c *AcpConnection) CurrentSessionID() *string {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.sessionID == "" {
		return nil
	}
	return stringPtr(c.sessionID)
}

func (c *AcpConnection) CurrentBackend() *types.AcpBackend {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.backend == nil {
		return nil
	}

	backendCopy := *c.backend
	return &backendCopy
}

func (c *AcpConnection) CurrentBackendString() *string {
	backend := c.CurrentBackend()
	if backend == nil {
		return nil
	}

	value := string(*backend)
	return &value
}

func (c *AcpConnection) GetInitializeResponse() ACPResult {
	c.mu.Lock()
	defer c.mu.Unlock()

	return cloneACPResult(c.initializeResponse)
}

func (c *AcpConnection) handleReadOperation(params fileReadParams) (textFileReadResult, error) {
	resolvedReadPath := c.resolveWorkspacePath(params.Path)
	c.OnFileOperation(FileOperation{
		Method:    "fs/read_text_file",
		Path:      resolvedReadPath,
		SessionID: params.SessionID,
	})

	return readTextFile(resolvedReadPath)
}

func (c *AcpConnection) handleWriteOperation(params fileWriteParams) (any, error) {
	resolvedWritePath := c.resolveWorkspacePath(params.Path)
	content := params.Content
	c.OnFileOperation(FileOperation{
		Method:    "fs/write_text_file",
		Path:      resolvedWritePath,
		Content:   &content,
		SessionID: params.SessionID,
	})

	if err := writeTextFile(resolvedWritePath, params.Content); err != nil {
		return nil, err
	}

	return nil, nil
}

func (r *PendingRequest) complete(raw json.RawMessage, err error) {
	r.completionMu.Lock()
	if r.completionHandled {
		r.completionMu.Unlock()
		return
	}
	r.completionHandled = true
	if r.timeoutTimer != nil {
		r.timeoutTimer.Stop()
	}
	r.completionMu.Unlock()

	r.doneCh <- pendingRequestResult{
		raw: cloneRawMessage(raw),
		err: err,
	}
}

func (c *AcpConnection) pendingRequestIDsLocked(method string, paused bool) []int {
	ids := make([]int, 0)
	for id, request := range c.pendingRequests {
		if request.method == method && request.isPaused == paused {
			ids = append(ids, id)
		}
	}
	return ids
}

func (c *AcpConnection) drainPendingRequestsLocked() []*PendingRequest {
	pending := make([]*PendingRequest, 0, len(c.pendingRequests))
	for id, request := range c.pendingRequests {
		if request.timeoutTimer != nil {
			request.timeoutTimer.Stop()
		}
		pending = append(pending, request)
		delete(c.pendingRequests, id)
	}
	return pending
}

func (c *AcpConnection) failPendingRequestsByMethod(method string, err error) bool {
	if strings.TrimSpace(method) == "" || err == nil {
		return false
	}

	c.mu.Lock()
	pending := make([]*PendingRequest, 0)
	for id, request := range c.pendingRequests {
		if request == nil || request.method != method {
			continue
		}

		pending = append(pending, request)
		delete(c.pendingRequests, id)
	}
	c.mu.Unlock()

	for _, request := range pending {
		request.complete(nil, err)
	}

	return len(pending) > 0
}

func (c *AcpConnection) readStdoutLoop(stdout io.ReadCloser) {
	if stdout == nil {
		return
	}

	reader := bufio.NewReader(stdout)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := strings.TrimSpace(string(line))
			if trimmed != "" {
				handleStart := time.Now()
				c.handleMessage([]byte(trimmed))
				if ACPPerfLog && time.Since(handleStart) > 5*time.Millisecond {
					log.Printf("[ACP-PERF] stream: handleMessage %dms", time.Since(handleStart).Milliseconds())
				}
			}
		}

		if err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			log.Printf("[ACP] Failed reading stdout: %v", err)
			return
		}
	}
}

func (c *AcpConnection) handleRuntimeStderrChunk(chunk string) {
	runtimeErr := acpRuntimeStderrError(chunk)
	if runtimeErr == nil {
		return
	}

	if c.failPendingRequestsByMethod("session/prompt", runtimeErr) {
		c.stopPromptKeepalive()
	}
}

func captureStderr(stderr io.ReadCloser, backend string, state *stderrCapture, onChunk func(chunk string)) {
	if stderr == nil {
		return
	}

	const stderrHeadMax = 512
	const stderrTailMax = 1536

	reader := bufio.NewReader(stderr)
	for {
		chunk, err := reader.ReadString('\n')
		if chunk != "" {
			log.Printf("[ACP %s STDERR]: %s", backend, strings.TrimRight(chunk, "\n"))
			if onChunk != nil {
				onChunk(chunk)
			}
			if state != nil {
				state.mu.Lock()
				if len(state.head) < stderrHeadMax {
					state.head += chunk
					if len(state.head) > stderrHeadMax {
						state.head = state.head[:stderrHeadMax]
					}
				}

				state.tail += chunk
				if len(state.tail) > stderrTailMax {
					state.tail = state.tail[len(state.tail)-stderrTailMax:]
				}
				state.mu.Unlock()
			}
		}

		if err != nil {
			return
		}
	}
}

func acpRuntimeStderrError(chunk string) error {
	trimmed := strings.TrimSpace(chunk)
	if trimmed == "" {
		return nil
	}

	lower := strings.ToLower(trimmed)
	switch {
	case strings.Contains(lower, "usagelimitexceeded"),
		strings.Contains(lower, "you've hit your usage limit"),
		strings.Contains(lower, "purchase more credits"),
		strings.Contains(lower, "upgrade to pro"):
		return errors.New(acpCleanRuntimeStderrMessage(trimmed))
	case strings.Contains(lower, "authentication failed"),
		strings.Contains(lower, "not authenticated"),
		strings.Contains(lower, "invalid api key"),
		strings.Contains(lower, "api key not found"):
		return errors.New(acpCleanRuntimeStderrMessage(trimmed))
	default:
		return nil
	}
}

func acpCleanRuntimeStderrMessage(message string) string {
	const turnErrorPrefix = "Unhandled error during turn:"

	trimmed := strings.TrimSpace(message)
	if index := strings.Index(trimmed, turnErrorPrefix); index >= 0 {
		trimmed = strings.TrimSpace(trimmed[index+len(turnErrorPrefix):])
	}

	return trimmed
}

func (s *stderrCapture) combined() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.tail == "" {
		return s.head
	}
	if strings.HasSuffix(s.head, s.tail) {
		return s.head
	}
	return s.head + "\n…\n" + s.tail
}

func decodeSessionUpdate(raw json.RawMessage) (types.AcpSessionUpdate, error) {
	var probe struct {
		Update struct {
			SessionUpdate types.SessionUpdateType `json:"sessionUpdate"`
		} `json:"update"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, err
	}

	switch probe.Update.SessionUpdate {
	case types.SessionUpdateTypeAgentMessageChunk:
		var update types.AgentMessageChunkUpdate
		return update, json.Unmarshal(raw, &update)
	case types.SessionUpdateTypeAgentThoughtChunk:
		var update types.AgentThoughtChunkUpdate
		return update, json.Unmarshal(raw, &update)
	case types.SessionUpdateTypeToolCall:
		var update types.ToolCallUpdate
		return update, json.Unmarshal(raw, &update)
	case types.SessionUpdateTypeToolCallUpdate:
		var update types.ToolCallUpdateStatus
		return update, json.Unmarshal(raw, &update)
	case types.SessionUpdateTypePlan:
		var update types.PlanUpdate
		return update, json.Unmarshal(raw, &update)
	case types.SessionUpdateTypeAvailableCommands:
		var update types.AvailableCommandsUpdate
		return update, json.Unmarshal(raw, &update)
	case types.SessionUpdateTypeUserMessageChunk:
		var update types.UserMessageChunkUpdate
		return update, json.Unmarshal(raw, &update)
	case types.SessionUpdateTypeConfigOptionUpdate:
		var update types.ConfigOptionsUpdatePayload
		return update, json.Unmarshal(raw, &update)
	case types.SessionUpdateTypeUsageUpdate:
		var update types.UsageUpdatePayload
		return update, json.Unmarshal(raw, &update)
	default:
		return nil, fmt.Errorf("unsupported session update type: %s", probe.Update.SessionUpdate)
	}
}

func decodeACPResult(raw json.RawMessage) (ACPResult, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}

	var result ACPResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func decodeViaJSON(value any, target any) error {
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(payload, target)
}

func extractProcessExitState(cmd *exec.Cmd, waitErr error) processExitState {
	state := processExitState{
		err: waitErr,
	}

	if cmd == nil || cmd.ProcessState == nil {
		return state
	}

	exitCode := cmd.ProcessState.ExitCode()
	if exitCode >= 0 {
		state.code = intPtr(exitCode)
	}

	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			if waitStatus, ok := exitErr.Sys().(syscall.WaitStatus); ok && waitStatus.Signaled() {
				signal := waitStatus.Signal().String()
				state.signal = &signal
			}
		}
	}

	return state
}

func timeoutLabelForMethod(method string) string {
	if method == "session/prompt" {
		return "LLM request"
	}
	return "Request " + method
}

func getIntFromMapKey(value any, key string) (int, bool) {
	valueMap, ok := value.(map[string]any)
	if !ok {
		return 0, false
	}

	rawValue, exists := valueMap[key]
	if !exists {
		return 0, false
	}

	switch typed := rawValue.(type) {
	case float64:
		return int(typed), true
	case int:
		return typed, true
	case int32:
		return int(typed), true
	case int64:
		return int(typed), true
	default:
		return 0, false
	}
}

func getStringFromResult(result ACPResult, key string) string {
	if result == nil {
		return ""
	}

	value, _ := result[key].(string)
	return value
}

func cloneACPResult(source ACPResult) ACPResult {
	if source == nil {
		return nil
	}

	cloned := make(ACPResult, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func cloneConfigOptions(source []types.AcpSessionConfigOption) []types.AcpSessionConfigOption {
	if source == nil {
		return nil
	}

	cloned := make([]types.AcpSessionConfigOption, 0, len(source))
	for _, option := range source {
		copied := option
		if option.Options != nil {
			copied.Options = append([]types.AcpConfigSelectOption(nil), option.Options...)
		}
		cloned = append(cloned, copied)
	}
	return cloned
}

func cloneSessionModels(source *types.AcpSessionModels) *types.AcpSessionModels {
	if source == nil {
		return nil
	}

	cloned := *source
	cloned.AvailableModels = append([]types.AcpAvailableModel(nil), source.AvailableModels...)
	return &cloned
}

func cloneRawMessage(source json.RawMessage) json.RawMessage {
	if source == nil {
		return nil
	}

	return append(json.RawMessage(nil), source...)
}

func emptyMCPServers(options *NewSessionOptions) []map[string]any {
	if options == nil || options.MCPServers == nil {
		return []map[string]any{}
	}
	return options.MCPServers
}

func envMapToSlice(env map[string]string) []string {
	if env == nil {
		return nil
	}

	values := make([]string, 0, len(env))
	for key, value := range env {
		values = append(values, key+"="+value)
	}
	return values
}

func mustGetWorkingDir() string {
	workingDir, err := os.Getwd()
	if err != nil {
		return defaultWorkspacePath
	}
	return workingDir
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func derefBackend(value *types.AcpBackend) string {
	if value == nil {
		return ""
	}
	return string(*value)
}

func intPtr(value int) *int {
	return &value
}

func stringPtr(value string) *string {
	return &value
}

func stringOrNil(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func currentModelIDOrNil(models *types.AcpSessionModels) *string {
	if models == nil {
		return nil
	}

	return stringOrNil(models.CurrentModelID)
}

func availableModelCount(models *types.AcpSessionModels) int {
	if models == nil {
		return 0
	}

	return len(models.AvailableModels)
}

func formatOptionalInt(value *int) string {
	if value == nil {
		return "null"
	}
	return fmt.Sprintf("%d", *value)
}

func formatOptionalString(value *string) string {
	if value == nil {
		return "null"
	}
	return *value
}

func isZeroOrNil(value *int) bool {
	return value == nil || *value == 0
}
