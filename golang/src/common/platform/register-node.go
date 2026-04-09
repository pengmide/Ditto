/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package platform

// Side-effect module. Import this as the FIRST import in server.ts.
// It must have no transitive dependencies that call getPlatformServices().

var (
	// RegisterNodePlatformInitError captures the module side-effect registration
	// failure without crashing package initialization.
	RegisterNodePlatformInitError error
)

func init() {
	RegisterNodePlatformInitError = RegisterNodePlatform()
}

// RegisterNodePlatform mirrors the side effect performed by
// src/common/platform/register-node.ts.
func RegisterNodePlatform() error {
	services := NewNodePlatformServices()
	if services == nil {
		return platformTodo(
			"NewNodePlatformServices() returned <nil> in common/platform/register-node.go",
		)
	}

	RegisterPlatformServices(services)
	return nil
}
