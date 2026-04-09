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
	"runtime"
	"strings"
	"sync"
	"time"

	extensions "ditto-golang/src/process/extensions"
)

// LifecycleHookValue mirrors:
// type LifecycleHookValue = string | { script: string; timeout?: number };
//
// The Go mirror reuses extensions.ExtLifecycleHook, which already decodes both
// the string shorthand and object form.
type LifecycleHookValue = extensions.ExtLifecycleHook

// LifecycleHooks mirrors the TS interface that groups lifecycle hook entries.
type LifecycleHooks = extensions.ExtLifecycle

// LifecycleContext mirrors the payload sent to lifecycleRunner.
type LifecycleContext struct {
	ExtensionName string `json:"extensionName"`
	ExtensionDir  string `json:"extensionDir"`
	Version       string `json:"version"`
}

type lifecycleHookName string

const (
	lifecycleHookOnActivate   lifecycleHookName = "onActivate"
	lifecycleHookOnDeactivate lifecycleHookName = "onDeactivate"
	lifecycleHookOnInstall    lifecycleHookName = "onInstall"
	lifecycleHookOnUninstall  lifecycleHookName = "onUninstall"
)

var defaultHookTimeouts = map[lifecycleHookName]time.Duration{
	lifecycleHookOnInstall:    120_000 * time.Millisecond,
	lifecycleHookOnUninstall:  60_000 * time.Millisecond,
	lifecycleHookOnActivate:   30_000 * time.Millisecond,
	lifecycleHookOnDeactivate: 30_000 * time.Millisecond,
}

// LifecycleRunRequest mirrors the data and process options handed off to the
// external lifecycle runner implementation.
type LifecycleRunRequest struct {
	RunnerScript     string           `json:"runnerScript"`
	ScriptPath       string           `json:"scriptPath"`
	HookName         string           `json:"hookName"`
	Context          LifecycleContext `json:"context"`
	Timeout          time.Duration    `json:"timeout"`
	WorkingDirectory string           `json:"workingDirectory"`
	Environment      []string         `json:"environment,omitempty"`
}

// LifecycleRunResult mirrors the child → parent success/error response shape.
type LifecycleRunResult struct {
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

// LifecycleRuntime wires the external runner used by this file.
type LifecycleRuntime struct {
	RunHook func(request LifecycleRunRequest) (LifecycleRunResult, error)
}

var (
	lifecycleRuntimeMu sync.RWMutex
	lifecycleRuntime   LifecycleRuntime
)

// RegisterLifecycleRuntime wires the external hook runner dependency.
func RegisterLifecycleRuntime(runtime LifecycleRuntime) {
	lifecycleRuntimeMu.Lock()
	lifecycleRuntime = runtime
	lifecycleRuntimeMu.Unlock()
}

func currentLifecycleRuntime() LifecycleRuntime {
	lifecycleRuntimeMu.RLock()
	defer lifecycleRuntimeMu.RUnlock()

	return lifecycleRuntime
}

func runLifecycleHook(
	extension extensions.LoadedExtension,
	hookName lifecycleHookName,
	hookValue *LifecycleHookValue,
) (bool, error) {
	if hookValue == nil {
		return false, nil
	}

	script := strings.TrimSpace(hookValue.Script)
	if script == "" {
		return false, nil
	}

	timeout := resolveLifecycleHookTimeout(hookName, hookValue)
	scriptPath, err := lifecycleResolveHookScriptPath(extension.Directory, script)
	if err != nil {
		log.Printf(
			"[Extension Lifecycle] %s failed for %q: failed to resolve script path: %v",
			hookName,
			extension.Manifest.Name,
			err,
		)
		return false, nil
	}

	if !isPathWithinDirectory(scriptPath, extension.Directory) {
		log.Printf(
			"[Extension Lifecycle] Path traversal detected in %s hook for %q: %s",
			hookName,
			extension.Manifest.Name,
			script,
		)
		return false, nil
	}

	if !lifecyclePathExists(scriptPath) {
		log.Printf(
			"[Extension Lifecycle] Hook script not found for %q: %s",
			extension.Manifest.Name,
			scriptPath,
		)
		return false, nil
	}

	context := LifecycleContext{
		ExtensionName: extension.Manifest.Name,
		ExtensionDir:  extension.Directory,
		Version:       extension.Manifest.Version,
	}

	result, err := lifecycleRunHook(LifecycleRunRequest{
		RunnerScript:     lifecycleRunnerScriptPath(),
		ScriptPath:       scriptPath,
		HookName:         string(hookName),
		Context:          context,
		Timeout:          timeout,
		WorkingDirectory: extension.Directory,
		Environment:      os.Environ(),
	})
	if err != nil {
		return false, err
	}

	if result.Success {
		log.Printf(
			"[Extension Lifecycle] %s completed for %q",
			hookName,
			extension.Manifest.Name,
		)
		return true, nil
	}

	reason := strings.TrimSpace(lifecycleDerefString(result.Error))
	if reason != "" {
		log.Printf(
			"[Extension Lifecycle] %s failed for %q: %s",
			hookName,
			extension.Manifest.Name,
			reason,
		)
	} else {
		log.Printf(
			"[Extension Lifecycle] %s failed for %q",
			hookName,
			extension.Manifest.Name,
		)
	}

	return false, nil
}

// ActivateExtension mirrors activateExtension(extension, isFirstTime).
func ActivateExtension(extension extensions.LoadedExtension, isFirstTime bool) error {
	lifecycle := extension.Manifest.Lifecycle
	payload := ExtensionLifecyclePayload{
		ExtensionName: extension.Manifest.Name,
		Version:       extension.Manifest.Version,
		Timestamp:     time.Now().UnixMilli(),
	}

	if lifecycle != nil {
		if isFirstTime && lifecycle.OnInstall != nil {
			if _, err := runLifecycleHook(extension, lifecycleHookOnInstall, lifecycle.OnInstall); err != nil {
				return err
			}
			ExtensionEventBus.EmitLifecycle(ExtensionSystemEvents.EXTENSION_INSTALLED, payload)
		}

		if lifecycle.OnActivate != nil {
			if _, err := runLifecycleHook(extension, lifecycleHookOnActivate, lifecycle.OnActivate); err != nil {
				return err
			}
		}
	}

	ExtensionEventBus.EmitLifecycle(ExtensionSystemEvents.EXTENSION_ACTIVATED, payload)
	return nil
}

// DeactivateExtension mirrors deactivateExtension(extension).
func DeactivateExtension(extension extensions.LoadedExtension) error {
	lifecycle := extension.Manifest.Lifecycle
	payload := ExtensionLifecyclePayload{
		ExtensionName: extension.Manifest.Name,
		Version:       extension.Manifest.Version,
		Timestamp:     time.Now().UnixMilli(),
	}

	if lifecycle != nil && lifecycle.OnDeactivate != nil {
		if _, err := runLifecycleHook(extension, lifecycleHookOnDeactivate, lifecycle.OnDeactivate); err != nil {
			return err
		}
	}

	ExtensionEventBus.EmitLifecycle(ExtensionSystemEvents.EXTENSION_DEACTIVATED, payload)
	return nil
}

// UninstallExtension mirrors uninstallExtension(extension).
func UninstallExtension(extension extensions.LoadedExtension) error {
	lifecycle := extension.Manifest.Lifecycle
	payload := ExtensionLifecyclePayload{
		ExtensionName: extension.Manifest.Name,
		Version:       extension.Manifest.Version,
		Timestamp:     time.Now().UnixMilli(),
	}

	if lifecycle != nil && lifecycle.OnUninstall != nil {
		if _, err := runLifecycleHook(extension, lifecycleHookOnUninstall, lifecycle.OnUninstall); err != nil {
			return err
		}
	}

	ExtensionEventBus.EmitLifecycle(ExtensionSystemEvents.EXTENSION_UNINSTALLED, payload)
	return nil
}

func lifecycleRunHook(request LifecycleRunRequest) (LifecycleRunResult, error) {
	runtime := currentLifecycleRuntime()
	if runtime.RunHook == nil {
		return LifecycleRunResult{}, lifecycleTodo(
			"wire process/extensions/lifecycle runner before using lifecycle hooks",
		)
	}

	return runtime.RunHook(request)
}

func resolveLifecycleHookTimeout(
	hookName lifecycleHookName,
	hookValue *LifecycleHookValue,
) time.Duration {
	if hookValue != nil && hookValue.Timeout != nil {
		return time.Duration(*hookValue.Timeout) * time.Millisecond
	}

	timeout, exists := defaultHookTimeouts[hookName]
	if exists {
		return timeout
	}

	return 0
}

func lifecycleResolveHookScriptPath(extensionDir string, script string) (string, error) {
	baseDir, err := filepath.Abs(extensionDir)
	if err != nil {
		return "", err
	}

	return filepath.Abs(filepath.Join(baseDir, script))
}

func lifecycleRunnerScriptPath() string {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		return "lifecycleRunner.js"
	}

	return filepath.Join(filepath.Dir(currentFile), "lifecycleRunner.js")
}

func isPathWithinDirectory(targetPath string, baseDir string) bool {
	normalizedTarget, targetErr := filepath.Abs(targetPath)
	normalizedBase, baseErr := filepath.Abs(baseDir)
	if targetErr != nil || baseErr != nil {
		return false
	}

	normalizedTarget = filepath.Clean(normalizedTarget)
	normalizedBase = filepath.Clean(normalizedBase)

	if normalizedTarget == normalizedBase {
		return true
	}

	baseDirWithSep := normalizedBase
	if !strings.HasSuffix(baseDirWithSep, string(filepath.Separator)) {
		baseDirWithSep += string(filepath.Separator)
	}

	return strings.HasPrefix(normalizedTarget, baseDirWithSep)
}

func lifecyclePathExists(path string) bool {
	if path == "" {
		return false
	}

	_, err := os.Stat(path)
	return err == nil
}

func lifecycleDerefString(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func lifecycleTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
