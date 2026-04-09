/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"log"
	"net/url"
	"os/exec"
	"path/filepath"
	"runtime"

	"ditto-golang/src/common/adapter"
)

func runOpen(args []string) error {
	commandName := "xdg-open"
	commandArgs := args

	switch runtime.GOOS {
	case "windows":
		commandName = "cmd"
		commandArgs = append([]string{"/c", "start", ""}, args...)
	case "darwin":
		commandName = "open"
	}

	return exec.Command(commandName, commandArgs...).Run()
}

// InitShellBridgeStandalone mirrors src/process/bridge/shellBridgeStandalone.ts.
func InitShellBridgeStandalone() {
	adapter.Shell.OpenFile.Provider(func(filePath string) (struct{}, error) {
		return struct{}{}, runOpen([]string{filePath})
	})

	adapter.Shell.ShowItemInFolder.Provider(func(filePath string) (struct{}, error) {
		return struct{}{}, runOpen([]string{filepath.Dir(filePath)})
	})

	adapter.Shell.OpenExternal.Provider(func(rawURL string) (struct{}, error) {
		parsedURL, err := url.ParseRequestURI(rawURL)
		if err != nil || parsedURL == nil || parsedURL.Scheme == "" {
			log.Printf("[shellBridge] Invalid URL passed to openExternal: %s", rawURL)
			return struct{}{}, nil
		}

		return struct{}{}, runOpen([]string{rawURL})
	})
}
