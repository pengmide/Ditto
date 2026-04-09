/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"bufio"
	"errors"
	"fmt"
	"io"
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

var (
	_ = adapter.WordPreview
	_ = adapter.ExcelPreview
)

const (
	officeWatchStartTimeout   = 15 * time.Second
	officeWatchPortRetryCount = 150
	officeWatchPortRetryDelay = 100 * time.Millisecond
	officeWatchStopDelay      = 500 * time.Millisecond
)

type officeWatchDocType string

const (
	officeWatchDocTypeWord  officeWatchDocType = "word"
	officeWatchDocTypeExcel officeWatchDocType = "excel"
)

type officeWatchSession struct {
	process *exec.Cmd
	port    int
	aborted bool
	exited  bool
}

var (
	officeWatchMu sync.Mutex

	officeWatchWordSessions  = map[string]*officeWatchSession{}
	officeWatchExcelSessions = map[string]*officeWatchSession{}

	officeWatchWordPendingKills  = map[string]*time.Timer{}
	officeWatchExcelPendingKills = map[string]*time.Timer{}
)

func officeWatchGetSessionMap(docType officeWatchDocType) map[string]*officeWatchSession {
	if docType == officeWatchDocTypeWord {
		return officeWatchWordSessions
	}

	return officeWatchExcelSessions
}

func officeWatchGetPendingKillsMap(docType officeWatchDocType) map[string]*time.Timer {
	if docType == officeWatchDocTypeWord {
		return officeWatchWordPendingKills
	}

	return officeWatchExcelPendingKills
}

func officeWatchFindFreePort() (int, error) {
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

func officeWatchWaitForPort(port int, maxRetries int, interval time.Duration) error {
	for attempt := 0; attempt < maxRetries; attempt++ {
		connection, err := net.DialTimeout(
			"tcp",
			fmt.Sprintf("127.0.0.1:%d", port),
			interval,
		)
		if err == nil {
			_ = connection.Close()
			return nil
		}

		if attempt == maxRetries-1 {
			break
		}

		time.Sleep(interval)
	}

	return fmt.Errorf("port %d not ready after %d attempts", port, maxRetries)
}

func officeWatchKillSession(filePath string, docType officeWatchDocType) {
	officeWatchMu.Lock()
	session := officeWatchGetSessionMap(docType)[filePath]
	if session == nil {
		officeWatchMu.Unlock()
		return
	}

	session.aborted = true
	delete(officeWatchGetSessionMap(docType), filePath)
	process := session.process
	officeWatchMu.Unlock()

	if process == nil || process.Process == nil {
		return
	}

	if err := process.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		var errno syscall.Errno
		if !errors.As(err, &errno) || errno != syscall.ESRCH {
			log.Printf("[officeWatch] Failed to kill officecli watch for %s: %v", filePath, err)
		}
	}
}

func officeWatchInstallOfficecli() bool {
	// TODO(refactor-go): mirror adapter.WordPreview.Status.Emit({state: 'installing'})
	// once common/adapter/ipcBridge.go exports iPreviewStatusEvent.
	// TODO(refactor-go): mirror adapter.ExcelPreview.Status.Emit({state: 'installing'})
	// once common/adapter/ipcBridge.go exports iPreviewStatusEvent.

	var err error
	if runtime.GOOS == "windows" {
		err = officeWatchRunCommandNoOutput(
			"powershell",
			"-Command",
			"irm https://raw.githubusercontent.com/iOfficeAI/OfficeCli/main/install.ps1 | iex",
		)
	} else {
		err = officeWatchRunCommandNoOutput(
			"sh",
			"-c",
			"curl -fsSL https://raw.githubusercontent.com/iOfficeAI/OfficeCli/main/install.sh | bash",
		)
		if err == nil {
			_ = officeWatchRunCommandNoOutput(
				"sh",
				"-c",
				"xattr -cr ~/.local/bin/officecli && codesign -s - --force ~/.local/bin/officecli",
			)
		}
	}

	if err != nil {
		log.Printf("[officeWatch] Failed to install officecli: %v", err)
		return false
	}

	return true
}

func officeWatchStartWatch(
	filePath string,
	docType officeWatchDocType,
	retry bool,
) (string, error) {
	if resolved, err := filepath.EvalSymlinks(filePath); err == nil {
		filePath = resolved
	}

	officeWatchMu.Lock()
	if pendingTimer := officeWatchGetPendingKillsMap(docType)[filePath]; pendingTimer != nil {
		pendingTimer.Stop()
		delete(officeWatchGetPendingKillsMap(docType), filePath)
	}

	existing := officeWatchGetSessionMap(docType)[filePath]
	if existing != nil && !existing.aborted && !existing.exited {
		url := fmt.Sprintf("http://localhost:%d", existing.port)
		officeWatchMu.Unlock()
		return url, nil
	}
	officeWatchMu.Unlock()

	officeWatchKillSession(filePath, docType)

	port, err := officeWatchFindFreePort()
	if err != nil {
		return "", err
	}

	// TODO(refactor-go): mirror adapter.WordPreview.Status.Emit({state: 'starting'})
	// once common/adapter/ipcBridge.go exports iPreviewStatusEvent.
	// TODO(refactor-go): mirror adapter.ExcelPreview.Status.Emit({state: 'starting'})
	// once common/adapter/ipcBridge.go exports iPreviewStatusEvent.

	command := exec.Command(
		"officecli",
		"watch",
		filePath,
		"--port",
		strconv.Itoa(port),
	)
	command.Env = officeWatchEnvMapToSlice(processutils.GetEnhancedEnv())
	command.Stdout = io.Discard

	stderr, err := command.StderrPipe()
	if err != nil {
		return "", err
	}

	if err := command.Start(); err != nil {
		if officeWatchCommandNotFound(err) && !retry {
			if officeWatchInstallOfficecli() {
				return officeWatchStartWatch(filePath, docType, true)
			}

			return "", errors.New("officecli is not installed and auto-install failed")
		}

		return "", fmt.Errorf("failed to start officecli: %w", err)
	}

	session := &officeWatchSession{
		process: command,
		port:    port,
	}

	officeWatchMu.Lock()
	officeWatchGetSessionMap(docType)[filePath] = session
	officeWatchMu.Unlock()

	type officeWatchStartResult struct {
		url string
		err error
	}

	resultChannel := make(chan officeWatchStartResult, 1)
	var settleOnce sync.Once
	settle := func(url string, err error) {
		settleOnce.Do(func() {
			resultChannel <- officeWatchStartResult{url: url, err: err}
		})
	}

	go func() {
		if err := officeWatchWaitForPort(
			port,
			officeWatchPortRetryCount,
			officeWatchPortRetryDelay,
		); err != nil {
			officeWatchKillSession(filePath, docType)
			settle("", errors.New("officecli watch server did not become ready"))
			return
		}

		if officeWatchSessionAborted(session) {
			settle("", errors.New("watch session was aborted"))
			return
		}

		settle(fmt.Sprintf("http://localhost:%d", port), nil)
	}()

	go officeWatchConsumeStderr(docType, stderr)
	go officeWatchWaitForExit(filePath, docType, command, session, settle)

	timer := time.NewTimer(officeWatchStartTimeout)
	defer timer.Stop()

	select {
	case result := <-resultChannel:
		return result.url, result.err
	case <-timer.C:
		officeWatchKillSession(filePath, docType)
		return "", errors.New("officecli watch timed out")
	}
}

func officeWatchConsumeStderr(
	docType officeWatchDocType,
	stderrPipe interface{ Read([]byte) (int, error) },
) {
	scanner := bufio.NewScanner(stderrPipe)
	for scanner.Scan() {
		text := strings.TrimSpace(scanner.Text())
		if text == "" {
			continue
		}

		log.Printf("[officeWatch] officecli stderr (%s): %s", docType, text)
	}
}

func officeWatchWaitForExit(
	filePath string,
	docType officeWatchDocType,
	command *exec.Cmd,
	session *officeWatchSession,
	settle func(url string, err error),
) {
	err := command.Wait()
	aborted := officeWatchMarkExited(filePath, docType, session)
	if aborted {
		return
	}

	reason := officeWatchExitReason(command, err)
	settle("", fmt.Errorf("officecli exited with %s", reason))
}

func officeWatchExitReason(command *exec.Cmd, err error) string {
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

func officeWatchCommandNotFound(err error) bool {
	var execErr *exec.Error
	if errors.As(err, &execErr) {
		return errors.Is(execErr.Err, exec.ErrNotFound)
	}

	return errors.Is(err, exec.ErrNotFound)
}

func officeWatchSessionAborted(session *officeWatchSession) bool {
	officeWatchMu.Lock()
	defer officeWatchMu.Unlock()

	return session != nil && session.aborted
}

func officeWatchMarkExited(
	filePath string,
	docType officeWatchDocType,
	session *officeWatchSession,
) bool {
	officeWatchMu.Lock()
	defer officeWatchMu.Unlock()

	if session == nil {
		return false
	}

	session.exited = true
	aborted := session.aborted
	if current := officeWatchGetSessionMap(docType)[filePath]; current == session {
		delete(officeWatchGetSessionMap(docType), filePath)
	}

	return aborted
}

func officeWatchRunCommandNoOutput(name string, args ...string) error {
	command := exec.Command(name, args...)
	command.Env = officeWatchEnvMapToSlice(processutils.GetEnhancedEnv())
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	return command.Run()
}

func officeWatchEnvMapToSlice(env map[string]string) []string {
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

// IsActiveOfficeWatchPort mirrors isActiveOfficeWatchPort() from
// src/process/bridge/officeWatchBridge.ts.
func IsActiveOfficeWatchPort(port int) bool {
	officeWatchMu.Lock()
	defer officeWatchMu.Unlock()

	for _, session := range officeWatchWordSessions {
		if session.port == port && !session.aborted && !session.exited {
			return true
		}
	}

	for _, session := range officeWatchExcelSessions {
		if session.port == port && !session.aborted && !session.exited {
			return true
		}
	}

	return false
}

// StopAllOfficeWatchSessions mirrors stopAllOfficeWatchSessions() from
// src/process/bridge/officeWatchBridge.ts.
func StopAllOfficeWatchSessions() {
	officeWatchMu.Lock()
	wordFilePaths := make([]string, 0, len(officeWatchWordSessions))
	for filePath := range officeWatchWordSessions {
		wordFilePaths = append(wordFilePaths, filePath)
	}

	excelFilePaths := make([]string, 0, len(officeWatchExcelSessions))
	for filePath := range officeWatchExcelSessions {
		excelFilePaths = append(excelFilePaths, filePath)
	}
	officeWatchMu.Unlock()

	for _, filePath := range wordFilePaths {
		officeWatchKillSession(filePath, officeWatchDocTypeWord)
	}

	for _, filePath := range excelFilePaths {
		officeWatchKillSession(filePath, officeWatchDocTypeExcel)
	}
}

// InitOfficeWatchBridge mirrors src/process/bridge/officeWatchBridge.ts.
func InitOfficeWatchBridge() {
	// TODO(refactor-go): Register adapter.WordPreview.Start.Provider once
	// common/adapter/ipcBridge.go exports iPreviewStartResponse, or an
	// equivalent public response type.
	//
	// The intended handler mirrors the TS behavior exactly:
	// func(request struct {
	//   FilePath string `json:"filePath"`
	// }) (<exported-preview-start-response-type>, error) {
	//   url, err := officeWatchStartWatch(request.FilePath, officeWatchDocTypeWord, false)
	//   if err != nil {
	//     log.Printf("[officeWatch] word start failed: %v", err)
	//     return <response>{URL: "", Error: err.Error()}, nil
	//   }
	//   return <response>{URL: url}, nil
	// }
	//
	// The Status emitter remains blocked on the unexported adapter payload type.

	adapter.WordPreview.Stop.Provider(func(request struct {
		FilePath string `json:"filePath"`
	}) (struct{}, error) {
		filePath := request.FilePath
		if resolved, err := filepath.EvalSymlinks(filePath); err == nil {
			filePath = resolved
		}

		timer := time.AfterFunc(officeWatchStopDelay, func() {
			officeWatchMu.Lock()
			delete(officeWatchWordPendingKills, filePath)
			officeWatchMu.Unlock()

			officeWatchKillSession(filePath, officeWatchDocTypeWord)
		})

		officeWatchMu.Lock()
		officeWatchWordPendingKills[filePath] = timer
		officeWatchMu.Unlock()

		return struct{}{}, nil
	})

	// TODO(refactor-go): Register adapter.ExcelPreview.Start.Provider once
	// common/adapter/ipcBridge.go exports iPreviewStartResponse, or an
	// equivalent public response type.
	//
	// The intended handler mirrors the TS behavior exactly:
	// func(request struct {
	//   FilePath string `json:"filePath"`
	// }) (<exported-preview-start-response-type>, error) {
	//   url, err := officeWatchStartWatch(request.FilePath, officeWatchDocTypeExcel, false)
	//   if err != nil {
	//     log.Printf("[officeWatch] excel start failed: %v", err)
	//     return <response>{URL: "", Error: err.Error()}, nil
	//   }
	//   return <response>{URL: url}, nil
	// }
	//
	// The Status emitter remains blocked on the unexported adapter payload type.

	adapter.ExcelPreview.Stop.Provider(func(request struct {
		FilePath string `json:"filePath"`
	}) (struct{}, error) {
		filePath := request.FilePath
		if resolved, err := filepath.EvalSymlinks(filePath); err == nil {
			filePath = resolved
		}

		timer := time.AfterFunc(officeWatchStopDelay, func() {
			officeWatchMu.Lock()
			delete(officeWatchExcelPendingKills, filePath)
			officeWatchMu.Unlock()

			officeWatchKillSession(filePath, officeWatchDocTypeExcel)
		})

		officeWatchMu.Lock()
		officeWatchExcelPendingKills[filePath] = timer
		officeWatchMu.Unlock()

		return struct{}{}, nil
	})
}
