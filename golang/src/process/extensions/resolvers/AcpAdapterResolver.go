/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package resolvers

import (
	"path/filepath"
	"strings"

	extensions "ditto-golang/src/process/extensions"
	"ditto-golang/src/process/extensions/protocol"
)

// ResolveAcpAdapters mirrors src/process/extensions/resolvers/AcpAdapterResolver.ts.
func ResolveAcpAdapters(loadedExtensions []extensions.LoadedExtension) []map[string]any {
	adapters := make([]map[string]any, 0)

	for _, ext := range loadedExtensions {
		declaredAdapters := ext.Manifest.Contributes.ACPAdapters
		if len(declaredAdapters) == 0 {
			continue
		}

		for _, adapter := range declaredAdapters {
			adapters = append(adapters, convertAcpAdapter(adapter, ext))
		}
	}

	return adapters
}

func convertAcpAdapter(
	adapter extensions.ExtAcpAdapter,
	ext extensions.LoadedExtension,
) map[string]any {
	connectionType := string(extensions.ExtAcpConnectionTypeCLI)
	if adapter.ConnectionType != nil {
		connectionType = string(*adapter.ConnectionType)
	}

	supportsStreaming := false
	if adapter.SupportsStreaming != nil {
		supportsStreaming = *adapter.SupportsStreaming
	}

	resolved := map[string]any{
		"id":                adapter.ID,
		"name":              adapter.Name,
		"supportsStreaming": supportsStreaming,
		"connectionType":    connectionType,
		"isPreset":          false,
		"isBuiltin":         false,
		"enabled":           true,
		"_source":           "extension",
		"_extensionName":    ext.Manifest.Name,
	}

	if adapter.Description != nil {
		resolved["description"] = *adapter.Description
	}

	if adapter.CLICommand != nil {
		resolved["cliCommand"] = *adapter.CLICommand
	}

	if defaultCLIPath := resolveDefaultCLIPath(adapter); defaultCLIPath != "" {
		// defaultCliPath: explicit config > cliCommand fallback (for CLI agents)
		resolved["defaultCliPath"] = defaultCLIPath
	}

	if adapter.ACPArgs != nil {
		resolved["acpArgs"] = adapter.ACPArgs
	}

	if adapter.Env != nil {
		resolved["env"] = adapter.Env
	}

	if adapter.Icon != nil && *adapter.Icon != "" {
		resolved["avatar"] = resolveIconPath(*adapter.Icon, ext.Directory)
	}

	if adapter.AuthRequired != nil {
		resolved["authRequired"] = *adapter.AuthRequired
	}

	if adapter.Endpoint != nil {
		resolved["endpoint"] = *adapter.Endpoint
	}

	if adapter.Models != nil {
		resolved["models"] = adapter.Models
	}

	if adapter.YoloMode != nil {
		resolved["yoloMode"] = *adapter.YoloMode
	}

	if adapter.HealthCheck != nil {
		resolved["healthCheck"] = *adapter.HealthCheck
	}

	if adapter.APIKeyFields != nil {
		resolved["apiKeyFields"] = adapter.APIKeyFields
	}

	return resolved
}

func resolveDefaultCLIPath(adapter extensions.ExtAcpAdapter) string {
	if adapter.DefaultCLIPath != nil && *adapter.DefaultCLIPath != "" {
		return *adapter.DefaultCLIPath
	}

	if adapter.CLICommand != nil && *adapter.CLICommand != "" {
		return *adapter.CLICommand
	}

	return ""
}

func resolveIconPath(icon string, extensionDir string) string {
	if strings.HasPrefix(icon, "http://") || strings.HasPrefix(icon, "https://") {
		return icon
	}

	if !strings.Contains(icon, "/") && !strings.Contains(icon, `\`) && !strings.Contains(icon, ".") {
		return icon
	}

	absPath := icon
	if !filepath.IsAbs(absPath) {
		absPath = filepath.Join(extensionDir, icon)
	}

	if normalizedAbsPath, err := filepath.Abs(absPath); err == nil {
		absPath = normalizedAbsPath
	}

	// Use aion-asset:// protocol to bypass file:// security restrictions in dev mode.
	return protocol.ToAssetURL(absPath)
}
