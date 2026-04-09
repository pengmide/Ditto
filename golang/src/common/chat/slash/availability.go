/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package slash

// SlashCommandListAvailabilityInput mirrors
// src/common/chat/slash/availability.ts
// SlashCommandListAvailabilityInput.
type SlashCommandListAvailabilityInput struct {
	ConversationType *string `json:"conversationType,omitempty"`
	CodexStatus      *string `json:"codexStatus,omitempty"`
}

// IsSlashCommandListEnabled mirrors
// src/common/chat/slash/availability.ts isSlashCommandListEnabled().
func IsSlashCommandListEnabled(input SlashCommandListAvailabilityInput) bool {
	if input.ConversationType == nil || *input.ConversationType != "codex" {
		return true
	}

	return input.CodexStatus != nil && *input.CodexStatus == "session_active"
}
