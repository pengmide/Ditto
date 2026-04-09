/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package slash

// SlashCommandKind mirrors src/common/chat/slash/types.ts SlashCommandKind.
type SlashCommandKind string

const (
	SlashCommandKindTemplate SlashCommandKind = "template"
	SlashCommandKindBuiltin  SlashCommandKind = "builtin"
)

// SlashCommandSelectionBehavior mirrors
// src/common/chat/slash/types.ts SlashCommandSelectionBehavior.
type SlashCommandSelectionBehavior string

const (
	SlashCommandSelectionBehaviorExecute SlashCommandSelectionBehavior = "execute"
	SlashCommandSelectionBehaviorInsert  SlashCommandSelectionBehavior = "insert"
)

// SlashCommandSource mirrors src/common/chat/slash/types.ts SlashCommandSource.
type SlashCommandSource string

const (
	SlashCommandSourceAcp     SlashCommandSource = "acp"
	SlashCommandSourceBuiltin SlashCommandSource = "builtin"
)

// SlashCommandItem mirrors src/common/chat/slash/types.ts SlashCommandItem.
type SlashCommandItem struct {
	Name              string                         `json:"name"`
	Description       string                         `json:"description"`
	Kind              SlashCommandKind               `json:"kind"`
	Source            SlashCommandSource             `json:"source"`
	Hint              *string                        `json:"hint,omitempty"`
	SelectionBehavior *SlashCommandSelectionBehavior `json:"selectionBehavior,omitempty"`
}
