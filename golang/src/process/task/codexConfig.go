/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	commonconfig "ditto-golang/src/common/config"
)

type SupportedCodexSandboxMode string

const (
	SupportedCodexSandboxModeWorkspaceWrite   SupportedCodexSandboxMode = "workspace-write"
	SupportedCodexSandboxModeDangerFullAccess SupportedCodexSandboxMode = "danger-full-access"
)

var (
	windowsStylePathPattern  = regexp.MustCompile(`^[a-zA-Z]:[\\/]`)
	codexSandboxLinePattern  = regexp.MustCompile(`(?m)^\s*sandbox_mode\s*=.*$`)
	codexSectionStartPattern = regexp.MustCompile(`(?m)^\s*\[`)
)

func isWindowsStylePath(value string) bool {
	return windowsStylePathPattern.MatchString(value) || strings.HasPrefix(value, `\\`)
}

func getCodexPathJoin(baseDirectory string, paths ...string) string {
	if runtime.GOOS == "windows" || isWindowsStylePath(baseDirectory) {
		return joinWindowsPath(baseDirectory, paths...)
	}

	allParts := append([]string{baseDirectory}, paths...)
	return path.Join(allParts...)
}

func NormalizeCodexSandboxMode(sandboxMode *commonconfig.CodexSandboxMode) SupportedCodexSandboxMode {
	if sandboxMode != nil && *sandboxMode == commonconfig.CodexSandboxModeDangerFullAccess {
		return SupportedCodexSandboxModeDangerFullAccess
	}

	return SupportedCodexSandboxModeWorkspaceWrite
}

func GetCodexSandboxModeForSessionMode(
	mode *string,
	fallbackMode *commonconfig.CodexSandboxMode,
) SupportedCodexSandboxMode {
	if mode != nil && *mode != "" {
		if isCodexNoSandboxMode(*mode) {
			return SupportedCodexSandboxModeDangerFullAccess
		}

		return SupportedCodexSandboxModeWorkspaceWrite
	}

	return NormalizeCodexSandboxMode(fallbackMode)
}

func GetCodexConfigPath() string {
	codexHome := strings.TrimSpace(os.Getenv("CODEX_HOME"))
	if codexHome != "" {
		return getCodexPathJoin(codexHome, "config.toml")
	}

	homeDirectory, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(homeDirectory) == "" {
		homeDirectory = "."
	}

	return getCodexPathJoin(homeDirectory, ".codex", "config.toml")
}

func WriteCodexSandboxMode(sandboxMode commonconfig.CodexSandboxMode) error {
	configPath := GetCodexConfigPath()
	content := ""

	data, err := os.ReadFile(configPath)
	if err == nil {
		content = string(data)
	}

	newline := "\n"
	if strings.Contains(content, "\r\n") {
		newline = "\r\n"
	}

	sandboxLine := `sandbox_mode = "` + string(sandboxMode) + `"`
	var nextContent string

	if codexSandboxLinePattern.MatchString(content) {
		nextContent = codexSandboxLinePattern.ReplaceAllString(content, sandboxLine)
	} else {
		sectionIndex := codexSectionStartPattern.FindStringIndex(content)

		if sectionIndex != nil {
			prefix := strings.TrimRight(content[:sectionIndex[0]], "\r\n\t ")
			suffix := content[sectionIndex[0]:]
			if prefix != "" {
				nextContent = prefix + newline + sandboxLine + newline + newline + suffix
			} else {
				nextContent = sandboxLine + newline + newline + suffix
			}
		} else if strings.TrimSpace(content) != "" {
			nextContent = strings.TrimRight(content, "\r\n\t ") + newline + sandboxLine + newline
		} else {
			nextContent = sandboxLine + newline
		}
	}

	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		return err
	}

	return os.WriteFile(configPath, []byte(nextContent), 0o644)
}

// TODO(refactor-go): Replace this local helper with the Go mirror of
// src/common/types/codex/codexModes.ts isCodexNoSandboxMode().
func isCodexNoSandboxMode(mode string) bool {
	return mode == "yoloNoSandbox"
}

func joinWindowsPath(base string, parts ...string) string {
	joined := strings.ReplaceAll(base, "/", `\`)
	for _, part := range parts {
		if part == "" {
			continue
		}

		normalizedPart := strings.ReplaceAll(part, "/", `\`)
		joined = strings.TrimRight(joined, `\`) + `\` + strings.TrimLeft(normalizedPart, `\`)
	}

	return joined
}
