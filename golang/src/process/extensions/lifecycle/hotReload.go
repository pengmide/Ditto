/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package lifecycle

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	extensions "ditto-golang/src/process/extensions"
)

const extensionWatcherDebounce = 1000 * time.Millisecond

// extensionHotReloadWatcher mirrors the closeable fs.FSWatcher instances used
// by src/process/extensions/lifecycle/hotReload.ts.
type extensionHotReloadWatcher interface {
	Close() error
}

// ExtensionWatcherRuntime wires the external directory-watch capability
// consumed by ExtensionWatcher without implementing a local watcher shim here.
type ExtensionWatcherRuntime struct {
	WatchDir func(
		dir string,
		recursive bool,
		onEvent func(eventType string, filename *string),
	) (extensionHotReloadWatcher, error)
}

var (
	extensionWatcherRuntimeMu sync.RWMutex
	extensionWatcherRuntime   ExtensionWatcherRuntime
)

// RegisterExtensionWatcherRuntime wires the watcher backend used by this file.
func RegisterExtensionWatcherRuntime(runtime ExtensionWatcherRuntime) {
	extensionWatcherRuntimeMu.Lock()
	extensionWatcherRuntime = runtime
	extensionWatcherRuntimeMu.Unlock()
}

func currentExtensionWatcherRuntime() ExtensionWatcherRuntime {
	extensionWatcherRuntimeMu.RLock()
	defer extensionWatcherRuntimeMu.RUnlock()

	return extensionWatcherRuntime
}

// ExtensionWatcher mirrors src/process/extensions/lifecycle/hotReload.ts
// ExtensionWatcher.
type ExtensionWatcher struct {
	mu sync.Mutex

	watchers      []extensionHotReloadWatcher
	debounceTimer *time.Timer
}

// NewExtensionWatcher creates a new hot-reload watcher instance.
func NewExtensionWatcher() *ExtensionWatcher {
	return &ExtensionWatcher{
		watchers: make([]extensionHotReloadWatcher, 0),
	}
}

// Start mirrors ExtensionWatcher.start().
func (watcher *ExtensionWatcher) Start() {
	dirs := []string{
		extensions.GetUserExtensionsDir(),
		extensions.GetAppDataExtensionsDir(),
	}
	dirs = append(dirs, extensions.GetEnvExtensionsDirs()...)

	uniqueDirs := extensionWatcherUniqueStrings(dirs)
	for _, dir := range uniqueDirs {
		if !extensionWatcherExists(dir) {
			continue
		}

		watchedDir := dir
		registeredWatcher, err := extensionWatcherWatchDir(
			watchedDir,
			true,
			func(_ string, filename *string) {
				if filename == nil || filepath.Base(*filename) != extensions.EXTENSION_MANIFEST_FILE {
					return
				}

				watcher.scheduleReload()
			},
		)
		if err != nil {
			log.Printf("[Extensions] Failed to watch directory %s: %v", watchedDir, err)
			continue
		}

		watcher.mu.Lock()
		watcher.watchers = append(watcher.watchers, registeredWatcher)
		watcher.mu.Unlock()

		log.Printf("[Extensions] Watching for changes: %s", watchedDir)
	}
}

// Stop mirrors ExtensionWatcher.stop().
func (watcher *ExtensionWatcher) Stop() {
	if watcher == nil {
		return
	}

	watcher.mu.Lock()
	watchers := make([]extensionHotReloadWatcher, 0, len(watcher.watchers))
	watchers = append(watchers, watcher.watchers...)
	timer := watcher.debounceTimer

	watcher.watchers = watcher.watchers[:0]
	watcher.debounceTimer = nil
	watcher.mu.Unlock()

	for _, watched := range watchers {
		if watched != nil {
			_ = watched.Close()
		}
	}

	if timer != nil {
		timer.Stop()
	}
}

func (watcher *ExtensionWatcher) scheduleReload() {
	if watcher == nil {
		return
	}

	watcher.mu.Lock()
	if watcher.debounceTimer != nil {
		watcher.debounceTimer.Stop()
	}

	var timer *time.Timer
	timer = time.AfterFunc(extensionWatcherDebounce, func() {
		watcher.runScheduledReload(timer)
	})
	watcher.debounceTimer = timer
	watcher.mu.Unlock()
}

func (watcher *ExtensionWatcher) runScheduledReload(timer *time.Timer) {
	if watcher == nil {
		return
	}

	watcher.mu.Lock()
	if watcher.debounceTimer == timer {
		watcher.debounceTimer = nil
	}
	watcher.mu.Unlock()

	log.Printf("[Extensions] Detected changes, reinitializing registry...")
	if err := extensions.HotReload(); err != nil {
		log.Printf("[Extensions] Hot-reload failed: %v", err)
		return
	}

	log.Printf("[Extensions] Hot-reload complete.")
}

func extensionWatcherWatchDir(
	dir string,
	recursive bool,
	onEvent func(eventType string, filename *string),
) (extensionHotReloadWatcher, error) {
	runtime := currentExtensionWatcherRuntime()
	if runtime.WatchDir == nil {
		return nil, extensionWatcherTodo(
			"wire process/extensions/lifecycle.ExtensionWatcherRuntime.WatchDir before using ExtensionWatcher.start",
		)
	}

	watcher, err := runtime.WatchDir(dir, recursive, onEvent)
	if err != nil {
		return nil, err
	}
	if watcher == nil {
		return nil, fmt.Errorf("extension watcher runtime returned nil watcher for %s", dir)
	}

	return watcher, nil
}

func extensionWatcherUniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))

	for _, value := range values {
		if _, exists := seen[value]; exists {
			continue
		}

		seen[value] = struct{}{}
		result = append(result, value)
	}

	return result
}

func extensionWatcherExists(dir string) bool {
	if dir == "" {
		return false
	}

	_, err := os.Stat(dir)
	return err == nil
}

func extensionWatcherTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
