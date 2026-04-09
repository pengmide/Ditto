/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"ditto-golang/src/common/adapter"
	processutils "ditto-golang/src/process/utils"
)

var _ = adapter.PptPreview

const (
	pptPreviewBridgeStartTimeout     = 15 * time.Second
	pptPreviewBridgePortRetryCount   = 20
	pptPreviewBridgePortRetryDelay   = 100 * time.Millisecond
	pptPreviewBridgeStopDelay        = 500 * time.Millisecond
	pptPreviewBridgeUpdateCheckDelay = 5 * time.Second
	pptPreviewBridgeUpdateCheckTTL   = 24 * time.Hour
)

type PptPreviewBridgeRuntime struct {
	GetDataDir func() string
}

type pptPreviewWatchSession struct {
	process *exec.Cmd
	port    int
	aborted bool
	exited  bool
}

var (
	pptPreviewBridgeRuntimeMu sync.RWMutex
	pptPreviewBridgeRuntime   PptPreviewBridgeRuntime

	pptPreviewMu           sync.Mutex
	pptPreviewSessions     = map[string]*pptPreviewWatchSession{}
	pptPreviewPendingKills = map[string]*time.Timer{}
)

// RegisterPptPreviewBridgeRuntime wires the runtime dependencies used by this file.
func RegisterPptPreviewBridgeRuntime(runtime PptPreviewBridgeRuntime) {
	pptPreviewBridgeRuntimeMu.Lock()
	pptPreviewBridgeRuntime = runtime
	pptPreviewBridgeRuntimeMu.Unlock()
}

func currentPptPreviewBridgeRuntime() PptPreviewBridgeRuntime {
	pptPreviewBridgeRuntimeMu.RLock()
	defer pptPreviewBridgeRuntimeMu.RUnlock()

	return pptPreviewBridgeRuntime
}

func pptPreviewBridgeDataDir() (string, error) {
	runtime := currentPptPreviewBridgeRuntime()
	if runtime.GetDataDir == nil {
		return "", fmt.Errorf(
			"TODO(refactor-go): wire common/platform.getPlatformServices().paths.getDataDir() for pptPreviewBridge",
		)
	}

	dataDir := runtime.GetDataDir()
	if strings.TrimSpace(dataDir) == "" {
		return "", fmt.Errorf(
			"TODO(refactor-go): common/platform.getPlatformServices().paths.getDataDir() returned an empty path for pptPreviewBridge",
		)
	}

	return dataDir, nil
}

func findFreePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()

	address, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("failed to get port")
	}

	return address.Port, nil
}

func waitForPort(port int, maxRetries int, interval time.Duration) error {
	for attempt := 0; attempt < maxRetries; attempt++ {
		conn, err := net.DialTimeout(
			"tcp",
			fmt.Sprintf("127.0.0.1:%d", port),
			interval,
		)
		if err == nil {
			_ = conn.Close()
			return nil
		}

		if attempt == maxRetries-1 {
			break
		}

		time.Sleep(interval)
	}

	return fmt.Errorf("port %d not ready after %d attempts", port, maxRetries)
}

func killSession(filePath string) {
	pptPreviewMu.Lock()
	session := pptPreviewSessions[filePath]
	if session == nil {
		pptPreviewMu.Unlock()
		return
	}

	session.aborted = true
	delete(pptPreviewSessions, filePath)
	process := session.process
	pptPreviewMu.Unlock()

	if process == nil || process.Process == nil {
		return
	}

	if err := process.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		var errno syscall.Errno
		if !errors.As(err, &errno) || errno != syscall.ESRCH {
			log.Printf("[pptPreview] Failed to kill officecli watch for %s: %v", filePath, err)
		}
	}
}

func checkForUpdate() {
	dataDir, err := pptPreviewBridgeDataDir()
	if err != nil {
		return
	}

	markerPath := filepath.Join(dataDir, ".officecli-update-check")

	if stat, statErr := os.Stat(markerPath); statErr == nil {
		if time.Since(stat.ModTime()) < pptPreviewBridgeUpdateCheckTTL {
			return
		}
	}

	if writeErr := os.WriteFile(markerPath, []byte{}, 0o644); writeErr != nil {
		// Best effort only.
	}

	localVersion, err := pptPreviewRunCommand(
		10*time.Second,
		"officecli",
		"--version",
	)
	if err != nil {
		return
	}

	effectiveURL, err := pptPreviewRunCommand(
		10*time.Second,
		"curl",
		"-fsSL",
		"-o",
		"/dev/null",
		"-w",
		"%{url_effective}",
		"https://github.com/iOfficeAI/OfficeCli/releases/latest",
	)
	if err != nil {
		return
	}

	remoteVersion := strings.TrimPrefix(
		filepath.Base(strings.TrimSpace(effectiveURL)),
		"v",
	)
	if remoteVersion != "" && remoteVersion != strings.TrimSpace(localVersion) {
		installOfficecli()
	}
}

func installOfficecli() bool {
	// TODO(refactor-go): mirror adapter.PptPreview.Status.Emit({state: 'installing'})
	// once common/adapter/ipcBridge.go exports iPreviewStatusEvent.

	var err error
	if runtime.GOOS == "windows" {
		err = pptPreviewRunCommandNoOutput(
			0,
			"powershell",
			"-Command",
			"irm https://raw.githubusercontent.com/iOfficeAI/OfficeCli/main/install.ps1 | iex",
		)
	} else {
		err = pptPreviewRunCommandNoOutput(
			0,
			"sh",
			"-c",
			"curl -fsSL https://raw.githubusercontent.com/iOfficeAI/OfficeCli/main/install.sh | bash",
		)
		if err == nil {
			_ = pptPreviewRunCommandNoOutput(
				0,
				"sh",
				"-c",
				"xattr -cr ~/.local/bin/officecli && codesign -s - --force ~/.local/bin/officecli",
			)
		}
	}

	if err != nil {
		log.Printf("[pptPreview] Failed to install officecli: %v", err)
		return false
	}

	return true
}

func startWatch(filePath string, retry bool) (string, error) {
	if resolved, err := filepath.EvalSymlinks(filePath); err == nil {
		filePath = resolved
	}

	pptPreviewMu.Lock()
	if pendingTimer := pptPreviewPendingKills[filePath]; pendingTimer != nil {
		pendingTimer.Stop()
		delete(pptPreviewPendingKills, filePath)
	}

	existing := pptPreviewSessions[filePath]
	if existing != nil && !existing.aborted && !existing.exited {
		url := fmt.Sprintf("http://localhost:%d", existing.port)
		pptPreviewMu.Unlock()
		return url, nil
	}
	pptPreviewMu.Unlock()

	killSession(filePath)

	port, err := findFreePort()
	if err != nil {
		return "", err
	}

	// TODO(refactor-go): mirror adapter.PptPreview.Status.Emit({state: 'starting'})
	// once common/adapter/ipcBridge.go exports iPreviewStatusEvent.

	command := exec.Command(
		"officecli",
		"watch",
		filePath,
		"--port",
		strconv.Itoa(port),
	)
	command.Env = envMapToSlice(processutils.GetEnhancedEnv())

	stdout, err := command.StdoutPipe()
	if err != nil {
		return "", err
	}

	stderr, err := command.StderrPipe()
	if err != nil {
		return "", err
	}

	if err := command.Start(); err != nil {
		if pptPreviewCommandNotFound(err) && !retry {
			if installOfficecli() {
				return startWatch(filePath, true)
			}
			return "", errors.New("officecli is not installed and auto-install failed")
		}

		return "", fmt.Errorf("failed to start officecli: %w", err)
	}

	session := &pptPreviewWatchSession{
		process: command,
		port:    port,
	}

	pptPreviewMu.Lock()
	pptPreviewSessions[filePath] = session
	pptPreviewMu.Unlock()

	type startResult struct {
		url string
		err error
	}

	resultCh := make(chan startResult, 1)
	var settleOnce sync.Once
	settle := func(url string, err error) {
		settleOnce.Do(func() {
			resultCh <- startResult{url: url, err: err}
		})
	}

	go pptPreviewConsumeStdout(filePath, port, stdout, session, settle)
	go pptPreviewConsumeStderr(stderr)
	go pptPreviewWaitForExit(filePath, command, session, settle)

	timer := time.NewTimer(pptPreviewBridgeStartTimeout)
	defer timer.Stop()

	select {
	case result := <-resultCh:
		return result.url, result.err
	case <-timer.C:
		killSession(filePath)
		return "", errors.New("officecli watch timed out")
	}
}

func pptPreviewConsumeStdout(
	filePath string,
	port int,
	stdoutPipe interface{ Read([]byte) (int, error) },
	session *pptPreviewWatchSession,
	settle func(url string, err error),
) {
	scanner := bufio.NewScanner(stdoutPipe)
	watchDetected := false

	for scanner.Scan() {
		text := scanner.Text()
		if watchDetected || !strings.Contains(text, "Watch:") {
			continue
		}

		watchDetected = true
		if pptPreviewSessionAborted(session) {
			settle("", errors.New("watch session was aborted"))
			continue
		}

		go func() {
			if err := waitForPort(
				port,
				pptPreviewBridgePortRetryCount,
				pptPreviewBridgePortRetryDelay,
			); err != nil {
				killSession(filePath)
				settle("", errors.New("officecli watch server did not become ready"))
				return
			}

			if pptPreviewSessionAborted(session) {
				settle("", errors.New("watch session was aborted"))
				return
			}

			settle(fmt.Sprintf("http://localhost:%d", port), nil)
		}()
	}
}

func pptPreviewConsumeStderr(stderrPipe interface{ Read([]byte) (int, error) }) {
	scanner := bufio.NewScanner(stderrPipe)
	for scanner.Scan() {
		text := strings.TrimSpace(scanner.Text())
		if text == "" {
			continue
		}

		log.Printf("[pptPreview] officecli stderr: %s", text)
	}
}

func pptPreviewWaitForExit(
	filePath string,
	command *exec.Cmd,
	session *pptPreviewWatchSession,
	settle func(url string, err error),
) {
	err := command.Wait()
	aborted := pptPreviewMarkExited(filePath, session)
	if aborted {
		settle("", nil)
		return
	}

	reason := pptPreviewExitReason(command, err)
	settle("", fmt.Errorf("officecli exited with %s", reason))
}

func pptPreviewExitReason(command *exec.Cmd, err error) string {
	if err == nil {
		return "code 0"
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ProcessState != nil {
		if waitStatus, ok := exitErr.ProcessState.Sys().(syscall.WaitStatus); ok && waitStatus.Signaled() {
			return fmt.Sprintf("signal %s", waitStatus.Signal())
		}

		return fmt.Sprintf("code %d", exitErr.ProcessState.ExitCode())
	}

	if command != nil && command.ProcessState != nil {
		if waitStatus, ok := command.ProcessState.Sys().(syscall.WaitStatus); ok && waitStatus.Signaled() {
			return fmt.Sprintf("signal %s", waitStatus.Signal())
		}

		return fmt.Sprintf("code %d", command.ProcessState.ExitCode())
	}

	return err.Error()
}

func pptPreviewCommandNotFound(err error) bool {
	var execErr *exec.Error
	if errors.As(err, &execErr) {
		return errors.Is(execErr.Err, exec.ErrNotFound)
	}

	return errors.Is(err, exec.ErrNotFound)
}

func pptPreviewSessionAborted(session *pptPreviewWatchSession) bool {
	pptPreviewMu.Lock()
	defer pptPreviewMu.Unlock()

	return session != nil && session.aborted
}

func pptPreviewMarkExited(filePath string, session *pptPreviewWatchSession) bool {
	pptPreviewMu.Lock()
	defer pptPreviewMu.Unlock()

	if session == nil {
		return false
	}

	session.exited = true
	aborted := session.aborted
	if current := pptPreviewSessions[filePath]; current == session {
		delete(pptPreviewSessions, filePath)
	}

	return aborted
}

func pptPreviewRunCommand(timeout time.Duration, name string, args ...string) (string, error) {
	var command *exec.Cmd
	var cancel context.CancelFunc
	if timeout > 0 {
		command, cancel = pptPreviewCommandWithTimeout(timeout, name, args...)
		defer cancel()
	} else {
		command = exec.Command(name, args...)
	}

	command.Env = envMapToSlice(processutils.GetEnhancedEnv())
	output, err := command.Output()
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(string(output)), nil
}

func pptPreviewCommandWithTimeout(
	timeout time.Duration,
	name string,
	args ...string,
) (*exec.Cmd, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	return exec.CommandContext(ctx, name, args...), cancel
}

func pptPreviewRunCommandNoOutput(timeout time.Duration, name string, args ...string) error {
	var command *exec.Cmd
	var cancel context.CancelFunc

	if timeout > 0 {
		command, cancel = pptPreviewCommandWithTimeout(timeout, name, args...)
		defer cancel()
	} else {
		command = exec.Command(name, args...)
	}

	command.Env = envMapToSlice(processutils.GetEnhancedEnv())
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	return command.Run()
}

func envMapToSlice(env map[string]string) []string {
	if len(env) == 0 {
		return nil
	}

	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	result := make([]string, 0, len(keys))
	for _, key := range keys {
		result = append(result, key+"="+env[key])
	}

	return result
}

// IsActivePreviewPort mirrors isActivePreviewPort() from
// src/process/bridge/pptPreviewBridge.ts.
func IsActivePreviewPort(port int) bool {
	pptPreviewMu.Lock()
	defer pptPreviewMu.Unlock()

	for _, session := range pptPreviewSessions {
		if session.port == port && !session.aborted && !session.exited {
			return true
		}
	}

	return false
}

// StopAllWatchSessions mirrors stopAllWatchSessions() from
// src/process/bridge/pptPreviewBridge.ts.
func StopAllWatchSessions() {
	pptPreviewMu.Lock()
	filePaths := make([]string, 0, len(pptPreviewSessions))
	for filePath := range pptPreviewSessions {
		filePaths = append(filePaths, filePath)
	}
	pptPreviewMu.Unlock()

	for _, filePath := range filePaths {
		killSession(filePath)
	}
}

// InitPptPreviewBridge mirrors src/process/bridge/pptPreviewBridge.ts.
func InitPptPreviewBridge() {
	go func() {
		time.Sleep(pptPreviewBridgeUpdateCheckDelay)
		checkForUpdate()
	}()

	// TODO(refactor-go): Register adapter.PptPreview.Start.Provider once
	// common/adapter/ipcBridge.go exports iPreviewStartResponse.
	//
	// The intended handler mirrors the TS behavior exactly:
	// func(request struct {
	//   FilePath string `json:"filePath"`
	// }) (<exported-preview-start-response-type>, error) {
	//   url, err := startWatch(request.FilePath, false)
	//   if err != nil {
	//     log.Printf("[pptPreview] start failed: %v", err)
	//     return <response>{URL: "", Error: err.Error()}, nil
	//   }
	//   return <response>{URL: url}, nil
	// }
	//
	// The Status emitter also remains blocked on the same unexported adapter
	// payload type; this file keeps the direct dependency edge only.

	adapter.PptPreview.Stop.Provider(func(request struct {
		FilePath string `json:"filePath"`
	}) (struct{}, error) {
		filePath := request.FilePath
		if resolved, err := filepath.EvalSymlinks(filePath); err == nil {
			filePath = resolved
		}

		timer := time.AfterFunc(pptPreviewBridgeStopDelay, func() {
			pptPreviewMu.Lock()
			delete(pptPreviewPendingKills, filePath)
			pptPreviewMu.Unlock()

			killSession(filePath)
		})

		pptPreviewMu.Lock()
		pptPreviewPendingKills[filePath] = timer
		pptPreviewMu.Unlock()

		return struct{}{}, nil
	})
}
