/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package nanobot

import (
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
)

// NanobotConnection mirrors src/process/agent/nanobot/NanobotConnection.ts.
//
// TODO(refactor-go): Replace the file-local getEnhancedEnv injection point
// below with a direct import from golang/src/process/utils/shellEnv.go once
// that package is available without pulling unresolved placeholders into this
// file's compile path.

var (
	nanobotGetEnhancedEnv func() map[string]string

	nanobotBorderLineRegexp  = regexp.MustCompile(`^[┌┐└┘─╭╮╰╯╔╗╚╝═]+$`)
	nanobotEmptyLineRegexp   = regexp.MustCompile(`^[─═┄┈]*$`)
	nanobotLeadingBoxRegexp  = regexp.MustCompile(`^[│║]`)
	nanobotTrailingBoxRegexp = regexp.MustCompile(`[│║]$`)
)

// NanobotConnection spawns the nanobot CLI per message and collects stdout.
//
// Command: nanobot agent -m "<message>" --session <sessionId> --no-markdown
type NanobotConnection struct {
	mu         sync.Mutex
	child      *exec.Cmd
	workingDir string
}

// NewNanobotConnection mirrors new NanobotConnection(workingDir).
func NewNanobotConnection(workingDir string) *NanobotConnection {
	return &NanobotConnection{
		workingDir: workingDir,
	}
}

// SendMessage mirrors sendMessage().
func (c *NanobotConnection) SendMessage(message string, sessionID string) (string, error) {
	env, err := nanobotEnhancedEnv()
	if err != nil {
		return "", err
	}

	// Pass arguments as an array WITHOUT shell mode.
	// With shell: true on Windows, cmd.exe /s /c strips the outer quotes
	// which also removes the quotes protecting multi-word messages.
	// With shell: false (the default), the process receives args directly.
	args := []string{"agent", "-m", fmt.Sprintf(`"%s"`, message), "--session", sessionID, "--no-markdown"}

	cmd := exec.Command("nanobot", args...)
	cmd.Dir = c.workingDir
	cmd.Env = nanobotEnvList(env)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	c.mu.Lock()
	c.child = cmd
	c.mu.Unlock()

	if err := cmd.Run(); err != nil {
		c.clearChild(cmd)

		if startErr, ok := err.(*exec.Error); ok {
			return "", fmt.Errorf("failed to spawn nanobot: %s.", startErr.Error())
		}

		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode := exitErr.ExitCode()
			return "", fmt.Errorf("nanobot exited with code %d: %s", exitCode, strings.TrimSpace(stderr.String()))
		}

		return "", fmt.Errorf("failed to spawn nanobot: %s.", err.Error())
	}

	c.clearChild(cmd)
	return c.ParseOutput(stdout.String()), nil
}

// ParseOutput mirrors parseOutput().
func (c *NanobotConnection) ParseOutput(raw string) string {
	lines := strings.Split(raw, "\n")
	contentLines := make([]string, 0, len(lines))

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		// Skip top/bottom borders.
		if nanobotBorderLineRegexp.MatchString(trimmed) {
			continue
		}

		// Strip leading/trailing box characters (│, ║).
		content := trimmed
		if nanobotLeadingBoxRegexp.MatchString(content) {
			content = nanobotTrimLeadingRune(content)
		}
		if nanobotTrailingBoxRegexp.MatchString(content) {
			content = nanobotTrimTrailingRune(content)
		}

		// Skip if the remaining content is only whitespace or border chars.
		stripped := strings.TrimSpace(content)
		if nanobotEmptyLineRegexp.MatchString(stripped) {
			continue
		}

		if stripped != "" {
			contentLines = append(contentLines, stripped)
		}
	}

	return strings.TrimSpace(strings.Join(contentLines, "\n"))
}

// Kill mirrors kill().
func (c *NanobotConnection) Kill() {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.child != nil && c.child.Process != nil {
		_ = c.child.Process.Kill()
		c.child = nil
	}
}

// IsRunning mirrors the TS isRunning getter.
func (c *NanobotConnection) IsRunning() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.child != nil && c.child.ProcessState == nil
}

func (c *NanobotConnection) clearChild(expected *exec.Cmd) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.child == expected {
		c.child = nil
	}
}

func nanobotEnhancedEnv() (map[string]string, error) {
	if nanobotGetEnhancedEnv == nil {
		return nil, nanobotConnectionTodo("wire process/utils/shellEnv.getEnhancedEnv()")
	}
	return nanobotGetEnhancedEnv(), nil
}

func nanobotEnvList(env map[string]string) []string {
	if len(env) == 0 {
		return []string{}
	}

	result := make([]string, 0, len(env))
	for key, value := range env {
		result = append(result, key+"="+value)
	}
	return result
}

func nanobotConnectionTodo(message string) error {
	return fmt.Errorf("TODO(refactor-go): %s", message)
}

func nanobotTrimLeadingRune(value string) string {
	runes := []rune(value)
	if len(runes) <= 1 {
		return ""
	}
	return string(runes[1:])
}

func nanobotTrimTrailingRune(value string) string {
	runes := []rune(value)
	if len(runes) <= 1 {
		return ""
	}
	return string(runes[:len(runes)-1])
}
