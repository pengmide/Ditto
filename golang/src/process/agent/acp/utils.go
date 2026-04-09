/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package acp

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

type ClaudeSettings struct {
	Env map[string]*string `json:"env,omitempty"`
}

type windowsCommandError struct {
	Err    error
	Stderr []byte
	Code   *int
}

func (e *windowsCommandError) Error() string {
	if e == nil || e.Err == nil {
		return ""
	}

	return e.Err.Error()
}

func (e *windowsCommandError) Unwrap() error {
	if e == nil {
		return nil
	}

	return e.Err
}

// ── Process utilities ───────────────────────────────────────────────

// isProcessAlive checks whether a process with the given PID is still running.
func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}

	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	defer func() {
		_ = process.Release()
	}()

	if runtime.GOOS == "windows" {
		return true
	}

	err = process.Signal(syscall.Signal(0))
	if err == nil {
		return true
	}

	lowerError := strings.ToLower(err.Error())
	return strings.Contains(lowerError, "operation not permitted") ||
		strings.Contains(lowerError, "permission denied")
}

// waitForProcessExit polls until a process exits or the timeout expires.
func waitForProcessExit(pid int, timeoutMs int) {
	start := time.Now()
	for time.Since(start) < time.Duration(timeoutMs)*time.Millisecond {
		if !isProcessAlive(pid) {
			return
		}

		time.Sleep(50 * time.Millisecond)
	}
}

// killChild terminates a child process with platform-specific handling.
func killChild(child *ChildProcess, isDetached bool) {
	pid := childPID(child)

	switch {
	case runtime.GOOS == "windows" && pid > 0:
		command := exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F")
		output, err := command.CombinedOutput()
		if err != nil {
			log.Printf("[ACP] taskkill /T /F failed for PID %d: %s", pid, decodeWindowsError(newWindowsCommandError(err, output)))
		}
	case isDetached && pid > 0:
		if err := exec.Command("kill", "-TERM", fmt.Sprintf("-%d", pid)).Run(); err != nil {
			killProcess(child)
		}
	default:
		killProcess(child)
	}

	if pid > 0 {
		waitForProcessExit(pid, 3000)
	}
}

// decodeWindowsError formats Windows command failures for readable logging.
func decodeWindowsError(err error) string {
	if err == nil {
		return ""
	}

	var commandError *windowsCommandError
	if errors.As(err, &commandError) {
		if decoded := decodeWindowsOutput(commandError.Stderr, commandError.Code); decoded != "" {
			return decoded
		}
	}

	var exitError *exec.ExitError
	if errors.As(err, &exitError) {
		code := exitError.ExitCode()
		if decoded := decodeWindowsOutput(exitError.Stderr, &code); decoded != "" {
			return decoded
		}
	}

	return err.Error()
}

// ── File I/O utilities ──────────────────────────────────────────────

// readTextFile reads a text file from the filesystem.
func readTextFile(filePath string) (textFileReadResult, error) {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return textFileReadResult{}, fmt.Errorf("Failed to read file: %w", err)
	}

	return textFileReadResult{Content: string(content)}, nil
}

// writeTextFile writes a text file and keeps the preview-panel bridge hook in
// the same spot as the TS implementation.
func writeTextFile(filePath string, content string) error {
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return fmt.Errorf("Failed to write file: %w", err)
	}

	if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("Failed to write file: %w", err)
	}

	// TODO(refactor-go): Emit file stream updates through the mirrored
	// common/adapter/ipcBridge once that Go bridge exists. The TS version emits
	// ipcBridge.fileStream.contentUpdate here so the preview panel receives
	// real-time write updates.

	return nil
}

// ── JSON-RPC I/O ────────────────────────────────────────────────────

// writeJSONRPCMessage writes a JSON-RPC message to a child process stdin.
func writeJSONRPCMessage(child *ChildProcess, message any) {
	if child == nil || child.Stdin == nil {
		return
	}

	payload, err := json.Marshal(message)
	if err != nil {
		return
	}

	lineEnding := "\n"
	if runtime.GOOS == "windows" {
		lineEnding = "\r\n"
	}

	_, _ = child.Stdin.Write(append(payload, []byte(lineEnding)...))
}

// ── Agent settings ──────────────────────────────────────────────────

// getClaudeSettingsPath returns the cross-platform Claude settings path.
func getClaudeSettingsPath() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".claude", "settings.json")
	}

	return filepath.Join(homeDir, ".claude", "settings.json")
}

// readClaudeSettings reads Claude settings from settings.json.
func readClaudeSettings() *ClaudeSettings {
	settingsPath := getClaudeSettingsPath()
	content, err := os.ReadFile(settingsPath)
	if err != nil {
		return nil
	}

	var settings ClaudeSettings
	if err := json.Unmarshal(content, &settings); err != nil {
		return nil
	}

	return &settings
}

// getClaudeModel returns ANTHROPIC_MODEL from Claude settings.
func getClaudeModel() *string {
	settings := readClaudeSettings()
	if settings == nil || settings.Env == nil {
		return nil
	}

	return settings.Env["ANTHROPIC_MODEL"]
}

func childPID(child *ChildProcess) int {
	if child == nil || child.Cmd == nil || child.Cmd.Process == nil {
		return 0
	}

	return child.Cmd.Process.Pid
}

func killProcess(child *ChildProcess) {
	if child == nil || child.Cmd == nil || child.Cmd.Process == nil {
		return
	}

	_ = child.Cmd.Process.Signal(syscall.Signal(15))
}

func newWindowsCommandError(err error, stderr []byte) error {
	if err == nil {
		return nil
	}

	commandError := &windowsCommandError{
		Err:    err,
		Stderr: stderr,
	}

	var exitError *exec.ExitError
	if errors.As(err, &exitError) {
		code := exitError.ExitCode()
		commandError.Code = &code
		if len(commandError.Stderr) == 0 {
			commandError.Stderr = exitError.Stderr
		}
	}

	return commandError
}

func decodeWindowsOutput(stderr []byte, code *int) string {
	trimmed := strings.TrimSpace(string(stderr))
	if trimmed == "" {
		if code != nil {
			return fmt.Sprintf("exit code %d", *code)
		}

		return ""
	}

	if utf8.Valid(stderr) && !strings.Contains(trimmed, "\ufffd") {
		return trimmed
	}

	// TODO(refactor-go): Re-decode Windows native encodings such as GBK once a
	// shared Go text-encoding helper is mirrored into the repo.
	if code != nil {
		return fmt.Sprintf("exit code %d", *code)
	}

	return trimmed
}

// --- CodeBuddy settings support ---
// Note: CodeBuddy settings (~/.codebuddy/settings.json) contains sandbox/trust
// config, NOT model preferences. Model selection is handled by the CLI itself.
// MCP servers are configured in ~/.codebuddy/mcp.json
