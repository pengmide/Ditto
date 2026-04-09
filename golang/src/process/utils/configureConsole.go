/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"io"
	"os"
	"os/exec"
	"runtime"
)

// Configure Windows console to use UTF-8 encoding (code page 65001).
// This prevents garbled output for CJK characters and emoji in console logs.
//
// Must be imported as early as possible in the main process entry point.
func init() {
	if runtime.GOOS != "windows" {
		return
	}

	shell := os.Getenv("COMSPEC")
	if shell == "" {
		shell = "cmd.exe"
	}

	cmd := exec.Command(shell, "/c", "chcp", "65001")
	cmd.Stdin = nil
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard

	if err := cmd.Run(); err != nil {
		// Silently ignore — non-critical
		return
	}
}
