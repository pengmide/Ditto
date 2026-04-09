/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package platform

import "fmt"

// Side-effect module. Import this as the FIRST import in the Electron process
// startup path, mirroring src/common/platform/register-electron.ts.

var (
	// RegisterElectronPlatformInitError captures the module side-effect
	// registration failure without crashing package initialization.
	RegisterElectronPlatformInitError error
)

func init() {
	RegisterElectronPlatformInitError = RegisterElectronPlatform()
}

// RegisterElectronPlatform mirrors the side effect performed by
// src/common/platform/register-electron.ts.
func RegisterElectronPlatform() error {
	services := NewElectronPlatformServices()
	if services == nil {
		return registerElectronTodo(
			"NewElectronPlatformServices() returned <nil> in common/platform/register-electron.go",
		)
	}

	return registerElectronPlatformServices(services)
}

func registerElectronPlatformServices(services *ElectronPlatformServices) error {
	_ = services

	// TODO(refactor-go): Replace the placeholder below with the direct call:
	// registerPlatformServices(services)
	return registerElectronTodo(
		"wire common/platform.registerPlatformServices(new ElectronPlatformServices()) in common/platform/register-electron.go",
	)
}

func registerElectronTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
