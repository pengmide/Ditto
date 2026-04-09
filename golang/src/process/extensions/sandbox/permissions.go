/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package sandbox

import (
	"fmt"
	"strings"

	extensions "ditto-golang/src/process/extensions"
)

const sandboxStoragePermissionDeniedError = `Permission denied: storage access requires "storage: true" in manifest`

// HasSandboxStoragePermission mirrors hasSandboxStoragePermission(permissions?).
func HasSandboxStoragePermission(permissions *extensions.ExtPermissions) bool {
	return permissions != nil && permissions.Storage != nil && *permissions.Storage
}

// GetSandboxPermissionDeniedError mirrors
// getSandboxPermissionDeniedError(method, permissions?).
func GetSandboxPermissionDeniedError(
	method string,
	permissions *extensions.ExtPermissions,
) *string {
	if strings.HasPrefix(method, "storage.") && !HasSandboxStoragePermission(permissions) {
		return sandboxStringPtr(sandboxStoragePermissionDeniedError)
	}

	return nil
}

// AnalyzePermissions mirrors analyzePermissions(permissions?) from the TS
// source and returns the human-readable permission summaries shown in the UI.
func AnalyzePermissions(
	permissions *extensions.ExtPermissions,
) []extensions.PermissionSummary {
	if permissions == nil {
		return []extensions.PermissionSummary{
			{
				Name:        "events",
				Description: "Inter-extension communication",
				Level:       extensions.PermissionLevelSafe,
				Granted:     true,
			},
		}
	}

	summaries := make([]extensions.PermissionSummary, 0, 7)

	summaries = append(summaries, extensions.PermissionSummary{
		Name:        "storage",
		Description: "Read/write persistent storage",
		Level:       extensions.PermissionLevelSafe,
		Granted:     sandboxBoolValue(permissions.Storage, false),
	})

	networkPerm := permissions.Network
	if networkPerm != nil && networkPerm.Boolean != nil {
		summaries = append(summaries, extensions.PermissionSummary{
			Name:        "network",
			Description: sandboxNetworkBooleanDescription(*networkPerm.Boolean),
			Level:       sandboxNetworkBooleanLevel(*networkPerm.Boolean),
			Granted:     *networkPerm.Boolean,
		})
	} else if networkPerm != nil {
		summaries = append(summaries, extensions.PermissionSummary{
			Name:        "network",
			Description: fmt.Sprintf("Network access to: %s", strings.Join(networkPerm.AllowedDomains, ", ")),
			Level:       extensions.PermissionLevelModerate,
			Granted:     true,
		})
	}

	summaries = append(summaries, extensions.PermissionSummary{
		Name:        "shell",
		Description: "Execute system commands",
		Level:       extensions.PermissionLevelDangerous,
		Granted:     sandboxBoolValue(permissions.Shell, false),
	})

	fsPerm := extensions.ExtFilesystemScopeExtensionOnly
	if permissions.Filesystem != nil {
		fsPerm = *permissions.Filesystem
	}

	summaries = append(summaries, extensions.PermissionSummary{
		Name:        "filesystem",
		Description: fmt.Sprintf("Filesystem: %s", fsPerm),
		Level:       sandboxFilesystemLevel(fsPerm),
		Granted:     fsPerm != extensions.ExtFilesystemScopeExtensionOnly,
	})

	summaries = append(summaries, extensions.PermissionSummary{
		Name:        "clipboard",
		Description: "Clipboard access",
		Level:       extensions.PermissionLevelModerate,
		Granted:     sandboxBoolValue(permissions.Clipboard, false),
	})

	summaries = append(summaries, extensions.PermissionSummary{
		Name:        "activeUser",
		Description: "Access current user info",
		Level:       extensions.PermissionLevelModerate,
		Granted:     sandboxBoolValue(permissions.ActiveUser, false),
	})

	summaries = append(summaries, extensions.PermissionSummary{
		Name:        "events",
		Description: "Inter-extension communication",
		Level:       extensions.PermissionLevelSafe,
		Granted:     sandboxBoolValue(permissions.Events, true),
	})

	return summaries
}

// GetOverallRiskLevel mirrors getOverallRiskLevel(permissions?).
func GetOverallRiskLevel(
	permissions *extensions.ExtPermissions,
) extensions.PermissionLevel {
	summaries := AnalyzePermissions(permissions)

	for _, summary := range summaries {
		if summary.Granted && summary.Level == extensions.PermissionLevelDangerous {
			return extensions.PermissionLevelDangerous
		}
	}

	for _, summary := range summaries {
		if summary.Granted && summary.Level == extensions.PermissionLevelModerate {
			return extensions.PermissionLevelModerate
		}
	}

	return extensions.PermissionLevelSafe
}

func sandboxBoolValue(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}

	return *value
}

func sandboxNetworkBooleanDescription(granted bool) string {
	if granted {
		return "Unrestricted network access"
	}

	return "No network access"
}

func sandboxNetworkBooleanLevel(granted bool) extensions.PermissionLevel {
	if granted {
		return extensions.PermissionLevelDangerous
	}

	return extensions.PermissionLevelSafe
}

func sandboxFilesystemLevel(
	scope extensions.ExtFilesystemScope,
) extensions.PermissionLevel {
	switch scope {
	case extensions.ExtFilesystemScopeExtensionOnly:
		return extensions.PermissionLevelSafe
	case extensions.ExtFilesystemScopeWorkspace:
		return extensions.PermissionLevelModerate
	case extensions.ExtFilesystemScopeFull:
		return extensions.PermissionLevelDangerous
	default:
		return extensions.PermissionLevelModerate
	}
}

func sandboxStringPtr(value string) *string {
	return &value
}
