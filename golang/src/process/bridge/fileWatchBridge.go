/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

var workspaceOfficeRE = regexp.MustCompile(`(?i)\.(pptx|docx|xlsx)$`)

// FileWatchBridgeWatcher mirrors the closeable fs.FSWatcher instances used by
// src/process/bridge/fileWatchBridge.ts.
type FileWatchBridgeWatcher interface {
	Close() error
}

// FileWatchBridgeResponse mirrors IBridgeResponse used by this file.
type FileWatchBridgeResponse struct {
	Success bool    `json:"success"`
	Msg     *string `json:"msg,omitempty"`
}

// FileWatchStartRequest mirrors { filePath: string }.
type FileWatchStartRequest struct {
	FilePath string `json:"filePath"`
}

// WorkspaceOfficeWatchRequest mirrors { workspace: string }.
type WorkspaceOfficeWatchRequest struct {
	Workspace string `json:"workspace"`
}

// FileWatchChangedEvent mirrors fileWatch.fileChanged.emit payload.
type FileWatchChangedEvent struct {
	FilePath  string `json:"filePath"`
	EventType string `json:"eventType"`
}

// WorkspaceOfficeWatchFileAddedEvent mirrors workspaceOfficeWatch.fileAdded.emit payload.
type WorkspaceOfficeWatchFileAddedEvent struct {
	FilePath  string `json:"filePath"`
	Workspace string `json:"workspace"`
}

// FileWatchBridgeRuntime wires the external bridge registration points and
// watcher backends used by this file.
type FileWatchBridgeRuntime struct {
	RegisterStartWatchProvider        func(handler func(FileWatchStartRequest) (FileWatchBridgeResponse, error)) error
	RegisterStopWatchProvider         func(handler func(FileWatchStartRequest) (FileWatchBridgeResponse, error)) error
	RegisterStopAllWatchesProvider    func(handler func() (FileWatchBridgeResponse, error)) error
	RegisterWorkspaceStartProvider    func(handler func(WorkspaceOfficeWatchRequest) (FileWatchBridgeResponse, error)) error
	RegisterWorkspaceStopProvider     func(handler func(WorkspaceOfficeWatchRequest) (FileWatchBridgeResponse, error)) error
	WatchFile                         func(filePath string, onEvent func(eventType string)) (FileWatchBridgeWatcher, error)
	WatchWorkspace                    func(workspace string, recursive bool, onEvent func(eventType string, filename *string)) (FileWatchBridgeWatcher, error)
	EmitFileChanged                   func(payload FileWatchChangedEvent) error
	EmitWorkspaceOfficeWatchFileAdded func(payload WorkspaceOfficeWatchFileAddedEvent) error
}

type workspaceWatchState struct {
	Watcher FileWatchBridgeWatcher
	Emitted map[string]struct{}
}

var (
	fileWatchBridgeRuntimeMu sync.RWMutex
	fileWatchBridgeRuntime   FileWatchBridgeRuntime

	fileWatchBridgeWatchersMu sync.RWMutex
	fileWatchBridgeWatchers   = map[string]FileWatchBridgeWatcher{}

	fileWatchBridgeWorkspaceMu sync.RWMutex
	fileWatchBridgeWorkspace   = map[string]*workspaceWatchState{}
)

// RegisterFileWatchBridgeRuntime wires the runtime dependencies used by this file.
func RegisterFileWatchBridgeRuntime(runtime FileWatchBridgeRuntime) {
	fileWatchBridgeRuntimeMu.Lock()
	fileWatchBridgeRuntime = runtime
	fileWatchBridgeRuntimeMu.Unlock()
}

func currentFileWatchBridgeRuntime() FileWatchBridgeRuntime {
	fileWatchBridgeRuntimeMu.RLock()
	defer fileWatchBridgeRuntimeMu.RUnlock()

	return fileWatchBridgeRuntime
}

// InitFileWatchBridge mirrors src/process/bridge/fileWatchBridge.ts
// initFileWatchBridge().
func InitFileWatchBridge() {
	if err := fileWatchBridgeRegisterStartWatchProvider(fileWatchBridgeHandleStartWatch); err != nil {
		panic(err)
	}

	if err := fileWatchBridgeRegisterStopWatchProvider(fileWatchBridgeHandleStopWatch); err != nil {
		panic(err)
	}

	if err := fileWatchBridgeRegisterStopAllWatchesProvider(fileWatchBridgeHandleStopAllWatches); err != nil {
		panic(err)
	}

	if err := fileWatchBridgeRegisterWorkspaceStartProvider(fileWatchBridgeHandleWorkspaceStart); err != nil {
		panic(err)
	}

	if err := fileWatchBridgeRegisterWorkspaceStopProvider(fileWatchBridgeHandleWorkspaceStop); err != nil {
		panic(err)
	}
}

func fileWatchBridgeHandleStartWatch(
	request FileWatchStartRequest,
) (response FileWatchBridgeResponse, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[FileWatch] Failed to start watching: %v", recovered)
			response = fileWatchBridgeFailure(fileWatchBridgeErrorMessage(recovered))
			err = nil
		}
	}()

	if existing := fileWatchBridgeGetWatcher(request.FilePath); existing != nil {
		if closeErr := existing.Close(); closeErr != nil {
			log.Printf("[FileWatch] Failed to start watching: %v", closeErr)
			return fileWatchBridgeFailure(closeErr.Error()), nil
		}

		fileWatchBridgeDeleteWatcher(request.FilePath)
	}

	watcher, watchErr := fileWatchBridgeWatchFile(request.FilePath, func(eventType string) {
		if emitErr := fileWatchBridgeEmitFileChanged(FileWatchChangedEvent{
			FilePath:  request.FilePath,
			EventType: eventType,
		}); emitErr != nil {
			log.Printf("[FileWatch] Failed to emit file change: %v", emitErr)
		}
	})
	if watchErr != nil {
		log.Printf("[FileWatch] Failed to start watching: %v", watchErr)
		return fileWatchBridgeFailure(watchErr.Error()), nil
	}

	fileWatchBridgeSetWatcher(request.FilePath, watcher)
	return fileWatchBridgeSuccess(), nil
}

func fileWatchBridgeHandleStopWatch(
	request FileWatchStartRequest,
) (response FileWatchBridgeResponse, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[FileWatch] Failed to stop watching: %v", recovered)
			response = fileWatchBridgeFailure(fileWatchBridgeErrorMessage(recovered))
			err = nil
		}
	}()

	watcher := fileWatchBridgeGetWatcher(request.FilePath)
	if watcher == nil {
		return fileWatchBridgeFailure("No watcher found for this file"), nil
	}

	if closeErr := watcher.Close(); closeErr != nil {
		log.Printf("[FileWatch] Failed to stop watching: %v", closeErr)
		return fileWatchBridgeFailure(closeErr.Error()), nil
	}

	fileWatchBridgeDeleteWatcher(request.FilePath)
	return fileWatchBridgeSuccess(), nil
}

func fileWatchBridgeHandleStopAllWatches() (response FileWatchBridgeResponse, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[FileWatch] Failed to stop all watches: %v", recovered)
			response = fileWatchBridgeFailure(fileWatchBridgeErrorMessage(recovered))
			err = nil
		}
	}()

	fileWatchBridgeWatchersMu.RLock()
	watchers := make([]FileWatchBridgeWatcher, 0, len(fileWatchBridgeWatchers))
	for _, watcher := range fileWatchBridgeWatchers {
		watchers = append(watchers, watcher)
	}
	fileWatchBridgeWatchersMu.RUnlock()

	for _, watcher := range watchers {
		if watcher == nil {
			continue
		}

		if closeErr := watcher.Close(); closeErr != nil {
			log.Printf("[FileWatch] Failed to stop all watches: %v", closeErr)
			return fileWatchBridgeFailure(closeErr.Error()), nil
		}
	}

	fileWatchBridgeWatchersMu.Lock()
	fileWatchBridgeWatchers = map[string]FileWatchBridgeWatcher{}
	fileWatchBridgeWatchersMu.Unlock()

	return fileWatchBridgeSuccess(), nil
}

func fileWatchBridgeHandleWorkspaceStart(
	request WorkspaceOfficeWatchRequest,
) (response FileWatchBridgeResponse, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[WorkspaceOfficeWatch] Failed to start watching: %v", recovered)
			response = fileWatchBridgeFailure(fileWatchBridgeErrorMessage(recovered))
			err = nil
		}
	}()

	if existing := fileWatchBridgeGetWorkspaceWatcher(request.Workspace); existing != nil {
		if closeErr := existing.Watcher.Close(); closeErr != nil {
			log.Printf("[WorkspaceOfficeWatch] Failed to start watching: %v", closeErr)
			return fileWatchBridgeFailure(closeErr.Error()), nil
		}

		fileWatchBridgeDeleteWorkspaceWatcher(request.Workspace)
	}

	watcher, watchErr := fileWatchBridgeWatchWorkspace(
		request.Workspace,
		true,
		func(eventType string, filename *string) {
			if filename == nil || eventType != "rename" {
				return
			}

			if !workspaceOfficeRE.MatchString(*filename) {
				return
			}

			fullPath := filepath.Join(request.Workspace, *filename)
			if fileWatchBridgeWorkspaceEmitted(request.Workspace, fullPath) {
				return
			}

			if _, statErr := os.Stat(fullPath); statErr != nil {
				return
			}

			if !fileWatchBridgeAddWorkspaceEmitted(request.Workspace, fullPath) {
				return
			}

			if emitErr := fileWatchBridgeEmitWorkspaceOfficeFileAdded(
				WorkspaceOfficeWatchFileAddedEvent{
					FilePath:  fullPath,
					Workspace: request.Workspace,
				},
			); emitErr != nil {
				log.Printf("[WorkspaceOfficeWatch] Failed to emit file added: %v", emitErr)
			}
		},
	)
	if watchErr != nil {
		log.Printf("[WorkspaceOfficeWatch] Failed to start watching: %v", watchErr)
		return fileWatchBridgeFailure(watchErr.Error()), nil
	}

	fileWatchBridgeSetWorkspaceWatcher(request.Workspace, &workspaceWatchState{
		Watcher: watcher,
		Emitted: map[string]struct{}{},
	})

	return fileWatchBridgeSuccess(), nil
}

func fileWatchBridgeHandleWorkspaceStop(
	request WorkspaceOfficeWatchRequest,
) (response FileWatchBridgeResponse, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[WorkspaceOfficeWatch] Failed to stop watching: %v", recovered)
			response = fileWatchBridgeFailure(fileWatchBridgeErrorMessage(recovered))
			err = nil
		}
	}()

	existing := fileWatchBridgeGetWorkspaceWatcher(request.Workspace)
	if existing == nil {
		return fileWatchBridgeSuccess(), nil
	}

	if closeErr := existing.Watcher.Close(); closeErr != nil {
		log.Printf("[WorkspaceOfficeWatch] Failed to stop watching: %v", closeErr)
		return fileWatchBridgeFailure(closeErr.Error()), nil
	}

	fileWatchBridgeDeleteWorkspaceWatcher(request.Workspace)
	return fileWatchBridgeSuccess(), nil
}

func fileWatchBridgeGetWatcher(filePath string) FileWatchBridgeWatcher {
	fileWatchBridgeWatchersMu.RLock()
	defer fileWatchBridgeWatchersMu.RUnlock()

	return fileWatchBridgeWatchers[filePath]
}

func fileWatchBridgeSetWatcher(filePath string, watcher FileWatchBridgeWatcher) {
	fileWatchBridgeWatchersMu.Lock()
	fileWatchBridgeWatchers[filePath] = watcher
	fileWatchBridgeWatchersMu.Unlock()
}

func fileWatchBridgeDeleteWatcher(filePath string) {
	fileWatchBridgeWatchersMu.Lock()
	delete(fileWatchBridgeWatchers, filePath)
	fileWatchBridgeWatchersMu.Unlock()
}

func fileWatchBridgeGetWorkspaceWatcher(workspace string) *workspaceWatchState {
	fileWatchBridgeWorkspaceMu.RLock()
	defer fileWatchBridgeWorkspaceMu.RUnlock()

	return fileWatchBridgeWorkspace[workspace]
}

func fileWatchBridgeSetWorkspaceWatcher(workspace string, state *workspaceWatchState) {
	fileWatchBridgeWorkspaceMu.Lock()
	fileWatchBridgeWorkspace[workspace] = state
	fileWatchBridgeWorkspaceMu.Unlock()
}

func fileWatchBridgeDeleteWorkspaceWatcher(workspace string) {
	fileWatchBridgeWorkspaceMu.Lock()
	delete(fileWatchBridgeWorkspace, workspace)
	fileWatchBridgeWorkspaceMu.Unlock()
}

func fileWatchBridgeWorkspaceEmitted(workspace string, filePath string) bool {
	fileWatchBridgeWorkspaceMu.RLock()
	defer fileWatchBridgeWorkspaceMu.RUnlock()

	state := fileWatchBridgeWorkspace[workspace]
	if state == nil {
		return false
	}

	_, exists := state.Emitted[filePath]
	return exists
}

func fileWatchBridgeAddWorkspaceEmitted(workspace string, filePath string) bool {
	fileWatchBridgeWorkspaceMu.Lock()
	defer fileWatchBridgeWorkspaceMu.Unlock()

	state := fileWatchBridgeWorkspace[workspace]
	if state == nil {
		return false
	}

	if _, exists := state.Emitted[filePath]; exists {
		return false
	}

	state.Emitted[filePath] = struct{}{}
	return true
}

func fileWatchBridgeWatchFile(
	filePath string,
	onEvent func(eventType string),
) (FileWatchBridgeWatcher, error) {
	runtime := currentFileWatchBridgeRuntime()
	if runtime.WatchFile == nil {
		return nil, fileWatchBridgeTodo(
			"wire ipcBridge.fileWatch watcher backend before using fileWatch.startWatch",
		)
	}

	watcher, err := runtime.WatchFile(filePath, onEvent)
	if err != nil {
		return nil, err
	}

	if watcher == nil {
		return nil, fmt.Errorf("file watch runtime returned nil watcher for %s", filePath)
	}

	return watcher, nil
}

func fileWatchBridgeWatchWorkspace(
	workspace string,
	recursive bool,
	onEvent func(eventType string, filename *string),
) (FileWatchBridgeWatcher, error) {
	runtime := currentFileWatchBridgeRuntime()
	if runtime.WatchWorkspace == nil {
		return nil, fileWatchBridgeTodo(
			"wire ipcBridge.workspaceOfficeWatch watcher backend before using workspaceOfficeWatch.start",
		)
	}

	watcher, err := runtime.WatchWorkspace(workspace, recursive, onEvent)
	if err != nil {
		return nil, err
	}

	if watcher == nil {
		return nil, fmt.Errorf("workspace watch runtime returned nil watcher for %s", workspace)
	}

	return watcher, nil
}

func fileWatchBridgeEmitFileChanged(payload FileWatchChangedEvent) (err error) {
	runtime := currentFileWatchBridgeRuntime()
	if runtime.EmitFileChanged == nil {
		return fileWatchBridgeTodo(
			"wire ipcBridge.fileWatch.fileChanged.emit(...) before using fileWatchBridge",
		)
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			err = fileWatchBridgeRecoveredError(recovered)
		}
	}()

	return runtime.EmitFileChanged(payload)
}

func fileWatchBridgeEmitWorkspaceOfficeFileAdded(
	payload WorkspaceOfficeWatchFileAddedEvent,
) (err error) {
	runtime := currentFileWatchBridgeRuntime()
	if runtime.EmitWorkspaceOfficeWatchFileAdded == nil {
		return fileWatchBridgeTodo(
			"wire ipcBridge.workspaceOfficeWatch.fileAdded.emit(...) before using fileWatchBridge",
		)
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			err = fileWatchBridgeRecoveredError(recovered)
		}
	}()

	return runtime.EmitWorkspaceOfficeWatchFileAdded(payload)
}

func fileWatchBridgeRegisterStartWatchProvider(
	handler func(FileWatchStartRequest) (FileWatchBridgeResponse, error),
) error {
	runtime := currentFileWatchBridgeRuntime()
	if runtime.RegisterStartWatchProvider == nil {
		return fileWatchBridgeTodo(
			"wire ipcBridge.fileWatch.startWatch.provider(...) before using fileWatchBridge",
		)
	}

	return runtime.RegisterStartWatchProvider(handler)
}

func fileWatchBridgeRegisterStopWatchProvider(
	handler func(FileWatchStartRequest) (FileWatchBridgeResponse, error),
) error {
	runtime := currentFileWatchBridgeRuntime()
	if runtime.RegisterStopWatchProvider == nil {
		return fileWatchBridgeTodo(
			"wire ipcBridge.fileWatch.stopWatch.provider(...) before using fileWatchBridge",
		)
	}

	return runtime.RegisterStopWatchProvider(handler)
}

func fileWatchBridgeRegisterStopAllWatchesProvider(
	handler func() (FileWatchBridgeResponse, error),
) error {
	runtime := currentFileWatchBridgeRuntime()
	if runtime.RegisterStopAllWatchesProvider == nil {
		return fileWatchBridgeTodo(
			"wire ipcBridge.fileWatch.stopAllWatches.provider(...) before using fileWatchBridge",
		)
	}

	return runtime.RegisterStopAllWatchesProvider(handler)
}

func fileWatchBridgeRegisterWorkspaceStartProvider(
	handler func(WorkspaceOfficeWatchRequest) (FileWatchBridgeResponse, error),
) error {
	runtime := currentFileWatchBridgeRuntime()
	if runtime.RegisterWorkspaceStartProvider == nil {
		return fileWatchBridgeTodo(
			"wire ipcBridge.workspaceOfficeWatch.start.provider(...) before using fileWatchBridge",
		)
	}

	return runtime.RegisterWorkspaceStartProvider(handler)
}

func fileWatchBridgeRegisterWorkspaceStopProvider(
	handler func(WorkspaceOfficeWatchRequest) (FileWatchBridgeResponse, error),
) error {
	runtime := currentFileWatchBridgeRuntime()
	if runtime.RegisterWorkspaceStopProvider == nil {
		return fileWatchBridgeTodo(
			"wire ipcBridge.workspaceOfficeWatch.stop.provider(...) before using fileWatchBridge",
		)
	}

	return runtime.RegisterWorkspaceStopProvider(handler)
}

func fileWatchBridgeSuccess() FileWatchBridgeResponse {
	return FileWatchBridgeResponse{Success: true}
}

func fileWatchBridgeFailure(message string) FileWatchBridgeResponse {
	return FileWatchBridgeResponse{
		Success: false,
		Msg:     fileWatchBridgeStringPointer(message),
	}
}

func fileWatchBridgeStringPointer(value string) *string {
	return &value
}

func fileWatchBridgeErrorMessage(value any) string {
	if err, ok := value.(error); ok && err != nil {
		return err.Error()
	}

	if text, ok := value.(string); ok && text != "" {
		return text
	}

	return "Unknown error"
}

func fileWatchBridgeRecoveredError(value any) error {
	if err, ok := value.(error); ok && err != nil {
		return err
	}

	if text, ok := value.(string); ok && text != "" {
		return fmt.Errorf("%s", text)
	}

	return fmt.Errorf("unknown error")
}

func fileWatchBridgeTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
