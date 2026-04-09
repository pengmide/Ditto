/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"ditto-golang/src/common/adapter"
)

const shellBridgeRuntimeTODOMessage = "TODO(refactor-go): wire Electron shell runtime for src/process/bridge/shellBridge.ts"

// InitShellBridge mirrors src/process/bridge/shellBridge.ts.
func InitShellBridge() {
	adapter.Shell.OpenFile.Provider(func(targetPath string) (struct{}, error) {
		errorMessage, err := shellBridgeOpenPath(targetPath)
		if err != nil {
			log.Printf("[shellBridge] Failed to open path: %v", err)
			return struct{}{}, nil
		}

		if errorMessage != "" {
			log.Printf("[shellBridge] Failed to open path: %s", errorMessage)
		}

		return struct{}{}, nil
	})

	adapter.Shell.ShowItemInFolder.Provider(func(targetPath string) (struct{}, error) {
		return struct{}{}, shellBridgeShowItemInFolder(targetPath)
	})

	adapter.Shell.OpenExternal.Provider(func(rawURL string) (struct{}, error) {
		parsedURL, err := url.Parse(rawURL)
		if err != nil || parsedURL == nil || parsedURL.Scheme == "" {
			log.Printf("[shellBridge] Invalid URL passed to openExternal: %s", rawURL)
			return struct{}{}, nil
		}

		return struct{}{}, shellBridgeOpenExternal(rawURL)
	})

	adapter.Shell.CheckToolInstalled.Provider(func(request struct {
		Tool string `json:"tool"`
	}) (bool, error) {
		switch request.Tool {
		case "vscode":
			return isVSCodeInstalled(), nil
		case "terminal":
			// On Windows PowerShell is available by default; on macOS/Linux a
			// terminal is assumed to exist just like the TS implementation.
			return true, nil
		case "explorer":
			return true, nil
		default:
			return false, nil
		}
	})

	adapter.Shell.OpenFolderWith.Provider(func(request struct {
		FolderPath string `json:"folderPath"`
		Tool       string `json:"tool"`
	}) (struct{}, error) {
		if err := openFolderWithTool(request.FolderPath, request.Tool); err != nil {
			log.Printf("[shellBridge] Failed to open folder with %s: %v", request.Tool, err)
			_, _ = shellBridgeOpenPath(request.FolderPath)
		}

		return struct{}{}, nil
	})
}

func commandExists(command string) bool {
	checkCommand := "which"
	if runtime.GOOS == "windows" {
		checkCommand = "where"
	}

	return exec.Command(checkCommand, command).Run() == nil
}

func isVSCodeInstalled() bool {
	if commandExists("code") {
		return true
	}

	for _, codePath := range shellBridgeVSCodeCandidatePaths(true) {
		if shellBridgePathExists(codePath) {
			return true
		}
	}

	return false
}

func openFolderWithTool(folderPath string, tool string) error {
	switch tool {
	case "vscode":
		if err := shellBridgeStartDetached("code", folderPath); err == nil {
			return nil
		}

		if codePath := findVSCodeExecutable(); codePath != nil {
			if err := shellBridgeStartDetached(*codePath, folderPath); err == nil {
				return nil
			}
		}

		_, _ = shellBridgeOpenPath(folderPath)
		return nil
	case "terminal":
		return openFolderWithTerminal(folderPath)
	case "explorer":
		fallthrough
	default:
		switch runtime.GOOS {
		case "darwin":
			return shellBridgeStartDetached("open", folderPath)
		case "linux":
			return shellBridgeStartDetached("xdg-open", folderPath)
		default:
			_, _ = shellBridgeOpenPath(folderPath)
			return nil
		}
	}
}

func findVSCodeExecutable() *string {
	for _, codePath := range shellBridgeVSCodeCandidatePaths(false) {
		if shellBridgePathExists(codePath) {
			resolvedPath := codePath
			return &resolvedPath
		}
	}

	return nil
}

func openFolderWithTerminal(folderPath string) error {
	switch runtime.GOOS {
	case "windows":
		escapedPath := strings.ReplaceAll(folderPath, "'", "''")
		return shellBridgeStartDetached(
			"cmd.exe",
			"/c",
			"start",
			"powershell.exe",
			"-NoExit",
			"-Command",
			fmt.Sprintf("Set-Location -LiteralPath '%s'", escapedPath),
		)
	case "darwin":
		return shellBridgeStartDetached("open", "-a", "Terminal", folderPath)
	default:
		terminals := []string{
			"gnome-terminal",
			"konsole",
			"xfce4-terminal",
			"x-terminal-emulator",
			"terminator",
		}

		for _, terminal := range terminals {
			if !commandExists(terminal) {
				continue
			}

			args := []string{folderPath}
			if terminal == "gnome-terminal" {
				args = []string{fmt.Sprintf("--working-directory=%s", folderPath)}
			}

			if err := shellBridgeStartDetached(terminal, args...); err == nil {
				return nil
			}
		}

		_, _ = shellBridgeOpenPath(folderPath)
		return nil
	}
}

func shellBridgeVSCodeCandidatePaths(includeInsiders bool) []string {
	possiblePaths := make([]string, 0, 4)

	switch runtime.GOOS {
	case "windows":
		programFiles := os.Getenv("ProgramFiles")
		programFilesX86 := os.Getenv("ProgramFiles(x86)")
		localAppData := os.Getenv("LOCALAPPDATA")

		if programFiles != "" {
			possiblePaths = append(
				possiblePaths,
				filepath.Join(programFiles, "Microsoft VS Code", "bin", "code.cmd"),
			)
		}

		if programFilesX86 != "" {
			possiblePaths = append(
				possiblePaths,
				filepath.Join(programFilesX86, "Microsoft VS Code", "bin", "code.cmd"),
			)
		}

		if localAppData != "" {
			possiblePaths = append(
				possiblePaths,
				filepath.Join(localAppData, "Programs", "Microsoft VS Code", "bin", "code.cmd"),
			)
		}
	case "darwin":
		possiblePaths = append(
			possiblePaths,
			"/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code",
		)

		if includeInsiders {
			possiblePaths = append(
				possiblePaths,
				"/Applications/Visual Studio Code - Insiders.app/Contents/Resources/app/bin/code",
			)
		}
	default:
		possiblePaths = append(
			possiblePaths,
			"/usr/bin/code",
			"/usr/local/bin/code",
			"/snap/bin/code",
		)
	}

	return possiblePaths
}

func shellBridgePathExists(targetPath string) bool {
	_, err := os.Stat(targetPath)
	return err == nil
}

func shellBridgeStartDetached(name string, args ...string) error {
	command := exec.Command(name, args...)
	if err := command.Start(); err != nil {
		return err
	}

	if command.Process != nil {
		_ = command.Process.Release()
	}

	return nil
}

// TODO(refactor-go): Replace these placeholders with direct Electron shell
// calls once the Go mirror of the main-process Electron runtime is available.
// This file intentionally does not add a local shim for the missing runtime.
func shellBridgeOpenPath(targetPath string) (string, error) {
	_ = targetPath
	return "", fmt.Errorf("%s: shell.openPath", shellBridgeRuntimeTODOMessage)
}

func shellBridgeShowItemInFolder(targetPath string) error {
	_ = targetPath
	return fmt.Errorf("%s: shell.showItemInFolder", shellBridgeRuntimeTODOMessage)
}

func shellBridgeOpenExternal(rawURL string) error {
	_ = rawURL
	return fmt.Errorf("%s: shell.openExternal", shellBridgeRuntimeTODOMessage)
}
