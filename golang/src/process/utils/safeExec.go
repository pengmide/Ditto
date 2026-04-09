/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"syscall"
	"time"
)

// ExecResult mirrors the resolved payload of safeExec/safeExecFile.
type ExecResult struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
}

// SafeExecOptions mirrors the TS options bag.
// Timeout uses milliseconds to stay aligned with the source API.
type SafeExecOptions struct {
	Timeout int64             `json:"timeout,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// SafeExecError mirrors the extra fields attached to rejected TS Error objects.
type SafeExecError struct {
	Message string `json:"message"`
	Stdout  string `json:"stdout,omitempty"`
	Stderr  string `json:"stderr,omitempty"`
	Code    *int   `json:"code,omitempty"`
	Killed  bool   `json:"killed,omitempty"`
	Cause   error  `json:"-"`
}

func (err *SafeExecError) Error() string {
	if err == nil {
		return ""
	}

	return err.Message
}

func (err *SafeExecError) Unwrap() error {
	if err == nil {
		return nil
	}

	return err.Cause
}

// Kill a child process and its descendants.
// On Windows, detached is false so negative-PID process group kill is not
// available; use taskkill /T /F to terminate the entire tree instead.
// On POSIX, kill the process group via negative PID.
func killChild(cmd *exec.Cmd, isWindows bool) {
	if cmd == nil || cmd.Process == nil {
		return
	}

	pid := cmd.Process.Pid

	if isWindows && pid > 0 {
		taskkill := exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F")
		_ = taskkill.Run()
		return
	}

	if pid > 0 {
		if err := syscall.Kill(-pid, syscall.SIGTERM); err == nil {
			return
		}
	}

	_ = cmd.Process.Signal(syscall.SIGTERM)
}

// SafeExec is the shell-based replacement for child_process.exec.
// It runs the command in `sh -c` (POSIX) or `cmd.exe /c` (Windows).
func SafeExec(command string, options ...SafeExecOptions) (ExecResult, error) {
	resolved := resolveSafeExecOptions(options)
	isWindows := runtime.GOOS == "windows"

	shellCmd := "sh"
	shellArgs := []string{"-c", command}
	if isWindows {
		shellCmd = os.Getenv("COMSPEC")
		if shellCmd == "" {
			shellCmd = "cmd.exe"
		}
		shellArgs = []string{"/c", command}
	}

	cmd := exec.Command(shellCmd, shellArgs...)
	prepareSafeExecCommand(cmd, resolved.Env, isWindows)

	return runSafeExecCommand(cmd, resolved.Timeout, isWindows)
}

// SafeExecFile is the direct executable replacement for child_process.execFile.
// It does not use a shell.
func SafeExecFile(file string, args []string, options ...SafeExecOptions) (ExecResult, error) {
	resolved := resolveSafeExecOptions(options)
	isWindows := runtime.GOOS == "windows"

	cmd := exec.Command(file, args...)
	prepareSafeExecCommand(cmd, resolved.Env, isWindows)

	return runSafeExecCommand(cmd, resolved.Timeout, isWindows)
}

func resolveSafeExecOptions(options []SafeExecOptions) SafeExecOptions {
	if len(options) == 0 {
		return SafeExecOptions{}
	}

	return options[0]
}

func prepareSafeExecCommand(cmd *exec.Cmd, env map[string]string, isWindows bool) {
	if cmd == nil {
		return
	}

	if env != nil {
		cmd.Env = envMapToSlice(env)
	}

	if !isWindows {
		// Match child_process.spawn({ detached: true }) on POSIX by creating a
		// separate process group so timeout cleanup can target the whole tree.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}

	// Node's windowsHide option has no direct Go equivalent here; no local shim.
}

func runSafeExecCommand(cmd *exec.Cmd, timeoutMs int64, isWindows bool) (ExecResult, error) {
	if cmd == nil {
		return ExecResult{}, errors.New("nil command")
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return ExecResult{}, err
	}

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	result := ExecResult{}

	if timeoutMs > 0 {
		timer := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
		defer timer.Stop()

		select {
		case err := <-waitCh:
			result.Stdout = stdout.String()
			result.Stderr = stderr.String()
			return finalizeSafeExecResult(cmd, err, result)
		case <-timer.C:
			killChild(cmd, isWindows)
			waitErr := <-waitCh
			result.Stdout = stdout.String()
			result.Stderr = stderr.String()
			return result, &SafeExecError{
				Message: fmt.Sprintf("Command timed out after %dms", timeoutMs),
				Stdout:  result.Stdout,
				Stderr:  result.Stderr,
				Killed:  true,
				Cause:   waitErr,
			}
		}
	}

	err := <-waitCh
	result.Stdout = stdout.String()
	result.Stderr = stderr.String()
	return finalizeSafeExecResult(cmd, err, result)
}

func finalizeSafeExecResult(cmd *exec.Cmd, err error, result ExecResult) (ExecResult, error) {
	if err == nil {
		return result, nil
	}

	exitCode := exitCodeFromCommand(cmd, err)
	message := "Command failed"
	if exitCode != nil {
		message = fmt.Sprintf("Command failed with exit code %d", *exitCode)
	}

	return result, &SafeExecError{
		Message: message,
		Stdout:  result.Stdout,
		Stderr:  result.Stderr,
		Code:    exitCode,
		Cause:   err,
	}
}

func exitCodeFromCommand(cmd *exec.Cmd, err error) *int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code := exitErr.ExitCode()
		return &code
	}

	if cmd != nil && cmd.ProcessState != nil {
		code := cmd.ProcessState.ExitCode()
		if code >= 0 {
			return &code
		}
	}

	return nil
}

func envMapToSlice(env map[string]string) []string {
	if env == nil {
		return nil
	}

	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	values := make([]string, 0, len(keys))
	for _, key := range keys {
		values = append(values, key+"="+env[key])
	}

	return values
}
