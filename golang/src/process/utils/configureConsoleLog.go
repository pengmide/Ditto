/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import "time"

const (
	configureConsoleLogFileLevel    = "info"
	configureConsoleLogConsoleLevel = "silly"
	configureConsoleLogFileMaxSize  = 10 * 1024 * 1024
)

// Redirect main-process console output to electron-log so that all
// console.log / console.warn / console.error calls are persisted to
// daily log files on disk.
//
// Log file location (managed by electron-log):
//   - macOS:   ~/Library/Logs/AionUi/YYYY-MM-DD.log
//   - Windows: %USERPROFILE%\AppData\Roaming\AionUi\logs\YYYY-MM-DD.log
//   - Linux:   ~/.config/AionUi/logs/YYYY-MM-DD.log
//
// Users can share the relevant date's file for debugging (#1157).
//
// Must be imported as early as possible in the main process entry point,
// BEFORE any other module emits console output.
func init() {
	// Daily log file: e.g. 2026-03-12.log
	today := time.Now().UTC().Format("2006-01-02")
	logFileName := today + ".log"

	// Keep these values explicit in this file so the future logger backend wiring
	// can stay 1:1 with src/process/utils/configureConsoleLog.ts.
	_, _, _, _ = logFileName, configureConsoleLogFileLevel, configureConsoleLogConsoleLevel, configureConsoleLogFileMaxSize

	// TODO(refactor-go): Wire the Go equivalent of `electron-log/main` here and
	// keep the initialization order identical to the TS source:
	// 1. Set the daily log file name to logFileName.
	// 2. Set the file transport level to configureConsoleLogFileLevel.
	// 3. Set the console transport level to configureConsoleLogConsoleLevel.
	// 4. Set the file transport max size to configureConsoleLogFileMaxSize.
	// 5. Initialize the logger backend.
	//
	// TODO(refactor-go): log.initialize() only patches the renderer via preload.
	// Explicitly redirect the Go main-process console/log output to the logger
	// backend here, matching `Object.assign(console, log.functions)`.
}
