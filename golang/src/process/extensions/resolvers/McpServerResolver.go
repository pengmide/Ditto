/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package resolvers

import (
	"encoding/json"
	"time"

	extensions "ditto-golang/src/process/extensions"
)

// ResolveMcpServers mirrors src/process/extensions/resolvers/McpServerResolver.ts.
func ResolveMcpServers(loadedExtensions []extensions.LoadedExtension) []map[string]any {
	servers := make([]map[string]any, 0)
	now := time.Now().UnixMilli()

	for _, ext := range loadedExtensions {
		declaredServers := ext.Manifest.Contributes.MCPServers
		if len(declaredServers) == 0 {
			continue
		}

		for _, server := range declaredServers {
			servers = append(servers, convertMcpServer(server, ext, now))
		}
	}

	return servers
}

func convertMcpServer(
	server extensions.ExtMcpServer,
	ext extensions.LoadedExtension,
	timestamp int64,
) map[string]any {
	var description any
	if server.Description != nil {
		description = *server.Description
	}

	var enabled any
	if server.Enabled != nil {
		enabled = *server.Enabled
	}

	return map[string]any{
		"id":             "ext-" + ext.Manifest.Name + "-" + server.Name,
		"name":           server.Name,
		"description":    description,
		"enabled":        enabled,
		"transport":      server.Transport,
		"createdAt":      timestamp,
		"updatedAt":      timestamp,
		"originalJson":   marshalMcpServerOriginalJSON(server),
		"_source":        "extension",
		"_extensionName": ext.Manifest.Name,
	}
}

func marshalMcpServerOriginalJSON(server extensions.ExtMcpServer) string {
	raw, err := json.MarshalIndent(server, "", "  ")
	if err != nil {
		return ""
	}

	return string(raw)
}
