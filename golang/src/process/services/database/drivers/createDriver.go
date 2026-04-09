/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package drivers

import "sync"

// TODO(refactor-go): Replace the local runtime contract and `any` return type
// with the shared ISqliteDriver interface once ISqliteDriver.go is migrated and
// the Bun/Better driver method signatures are unified against that interface.

// CreateDriverRuntime mirrors the TS runtime environment check used to decide
// whether the Bun driver should be selected.
type CreateDriverRuntime interface {
	UseBunDriver() bool
}

var (
	createDriverRuntimeMu  sync.RWMutex
	createDriverRuntimeRef CreateDriverRuntime
)

// RegisterCreateDriverRuntime wires the external runtime used by CreateDriver.
func RegisterCreateDriverRuntime(runtime CreateDriverRuntime) {
	createDriverRuntimeMu.Lock()
	createDriverRuntimeRef = runtime
	createDriverRuntimeMu.Unlock()
}

func currentCreateDriverRuntime() CreateDriverRuntime {
	createDriverRuntimeMu.RLock()
	defer createDriverRuntimeMu.RUnlock()

	return createDriverRuntimeRef
}

// CreateDriver mirrors createDriver() from TypeScript.
func CreateDriver(dbPath string) (any, error) {
	runtime := currentCreateDriverRuntime()
	if runtime != nil && runtime.UseBunDriver() {
		return NewBunSqliteDriver(dbPath)
	}

	return NewBetterSqlite3Driver(dbPath)
}
