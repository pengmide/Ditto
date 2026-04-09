/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package lifecycle

import (
	"fmt"
	"sync"
	"time"
)

type lifecycleRunnerRequest struct {
	ScriptPath string           `json:"scriptPath"`
	HookName   string           `json:"hookName"`
	Context    LifecycleContext `json:"context"`
}

type lifecycleRunnerModuleResult struct {
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

// LifecycleRunnerRuntime wires the external JS hook invocation capability used
// by this file. The actual module loading behavior remains outside this single-
// file migration boundary.
type LifecycleRunnerRuntime struct {
	InvokeHookModule func(
		scriptPath string,
		hookName string,
		context LifecycleContext,
		cwd string,
		timeout time.Duration,
		env []string,
	) error
}

var (
	lifecycleRunnerRuntimeMu sync.RWMutex
	lifecycleRunnerRuntime   LifecycleRunnerRuntime
)

// RegisterLifecycleRunnerRuntime wires the external module runner used by this
// file without adding a local JS execution shim.
func RegisterLifecycleRunnerRuntime(runtime LifecycleRunnerRuntime) {
	lifecycleRunnerRuntimeMu.Lock()
	lifecycleRunnerRuntime = runtime
	lifecycleRunnerRuntimeMu.Unlock()
}

func currentLifecycleRunnerRuntime() LifecycleRunnerRuntime {
	lifecycleRunnerRuntimeMu.RLock()
	defer lifecycleRunnerRuntimeMu.RUnlock()

	return lifecycleRunnerRuntime
}

// RunLifecycleRunner mirrors the TS lifecycleRunner child-process message
// handler body after the message payload has been decoded.
func RunLifecycleRunner(request LifecycleRunRequest) (LifecycleRunResult, error) {
	normalized := lifecycleRunnerRequest{
		ScriptPath: request.ScriptPath,
		HookName:   request.HookName,
		Context:    request.Context,
	}

	runtime := currentLifecycleRunnerRuntime()
	if runtime.InvokeHookModule == nil {
		return LifecycleRunResult{}, lifecycleRunnerTodo(
			"wire process/extensions/lifecycle lifecycleRunner module invoker before using lifecycleRunner",
		)
	}

	if err := runtime.InvokeHookModule(
		normalized.ScriptPath,
		normalized.HookName,
		normalized.Context,
		request.WorkingDirectory,
		request.Timeout,
		request.Environment,
	); err != nil {
		message := lifecycleRunnerErrorMessage(err)
		return lifecycleRunResultFromModuleResult(lifecycleRunnerModuleResult{
			Success: false,
			Error:   &message,
		}), nil
	}

	return lifecycleRunResultFromModuleResult(lifecycleRunnerModuleResult{
		Success: true,
	}), nil
}

// HandleLifecycleRunnerMessage mirrors the TS process.on('message', ...) entry
// point and always converts failures into the success/error payload shape.
func HandleLifecycleRunnerMessage(request LifecycleRunRequest) LifecycleRunResult {
	result, err := RunLifecycleRunner(request)
	if err == nil {
		return result
	}

	message := lifecycleRunnerErrorMessage(err)
	return lifecycleRunResultFromModuleResult(lifecycleRunnerModuleResult{
		Success: false,
		Error:   &message,
	})
}

func lifecycleRunResultFromModuleResult(result lifecycleRunnerModuleResult) LifecycleRunResult {
	return LifecycleRunResult{
		Success: result.Success,
		Error:   result.Error,
	}
}

func lifecycleRunnerErrorMessage(err error) string {
	if err == nil {
		return ""
	}

	return err.Error()
}

func lifecycleRunnerTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
