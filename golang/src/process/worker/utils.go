/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package worker

import fork "ditto-golang/src/process/worker/fork"

type workerTaskFunc func(data any, pipe *fork.Pipe) any

func init() {
	initWorkerUnhandledRejectionHandler()
}

func initWorkerUnhandledRejectionHandler() {
	// TODO(refactor-go): src/process/worker/utils.ts installs a module-level
	// process.on('unhandledRejection', ...) handler that treats specific WASM
	// initialization failures as non-fatal and exits the worker for all other
	// unhandled promise rejections. Go has no 1:1 equivalent for Node's
	// unhandled Promise rejection runtime hook, so keep that behavior documented
	// here until the Go worker runtime exposes a matching integration point.
}

// forkTask mirrors src/process/worker/utils.ts#forkTask.
func forkTask(task workerTaskFunc) any {
	fork.DefaultPipe.On("start", func(data any, deferred *fork.Deferred) {
		deferred.With(task(data, fork.DefaultPipe))
	})

	return nil
}
