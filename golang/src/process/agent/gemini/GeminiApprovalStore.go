/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package gemini

import (
	"regexp"
	"strings"

	approval "ditto-golang/src/common/chat/approval"
)

var geminiValidCommandNamePattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_-]*$`)

// GeminiApprovalKey is the Gemini-specific approval cache key.
// It supports exec, edit, and info action types.
type GeminiApprovalKey struct {
	approval.IApprovalKey
}

// GeminiApprovalStore is the session-level approval cache for Gemini permissions.
// It stores "always allow" decisions so identical operations can be auto-approved.
type GeminiApprovalStore struct {
	approval.BaseApprovalStore[GeminiApprovalKey]
}

// CreateKeysFromConfirmation creates approval keys from confirmation data.
// For exec confirmations with multiple commands, it returns one key per command.
func CreateKeysFromConfirmation(action string, commandType *string) []GeminiApprovalKey {
	if action == "exec" && commandType != nil {
		commands := parseCommandTypes(*commandType)
		keys := make([]GeminiApprovalKey, 0, len(commands))
		for _, command := range commands {
			keys = append(keys, GeminiApprovalKey{
				IApprovalKey: approval.IApprovalKey{
					Action:     "exec",
					Identifier: stringPointer(command),
				},
			})
		}
		return keys
	}

	if action == "edit" {
		return []GeminiApprovalKey{
			{
				IApprovalKey: approval.IApprovalKey{
					Action: "edit",
				},
			},
		}
	}

	if action == "info" {
		return []GeminiApprovalKey{
			{
				IApprovalKey: approval.IApprovalKey{
					Action: "info",
				},
			},
		}
	}

	return []GeminiApprovalKey{}
}

// CreateExecKeys creates exec approval keys from a command list.
func CreateExecKeys(commands []string) []GeminiApprovalKey {
	keys := make([]GeminiApprovalKey, 0, len(commands))
	for _, command := range commands {
		if !isValidCommandName(command) {
			continue
		}

		keys = append(keys, GeminiApprovalKey{
			IApprovalKey: approval.IApprovalKey{
				Action:     "exec",
				Identifier: stringPointer(command),
			},
		})
	}

	return keys
}

// Validate if a string is a valid command name for storage.
// Valid command names start with a letter or underscore and contain only
// alphanumeric, underscore, or hyphen characters.
func isValidCommandName(name string) bool {
	return geminiValidCommandNamePattern.MatchString(name)
}

// Parse commandType into individual commands.
// It handles comma-separated commands from piped operations and filters out
// invalid command names.
func parseCommandTypes(commandType string) []string {
	parts := strings.Split(commandType, ",")
	commands := make([]string, 0, len(parts))

	for _, command := range parts {
		trimmed := strings.TrimSpace(command)
		if trimmed == "" || !isValidCommandName(trimmed) {
			continue
		}

		commands = append(commands, trimmed)
	}

	return commands
}

func stringPointer(value string) *string {
	copied := value
	return &copied
}
