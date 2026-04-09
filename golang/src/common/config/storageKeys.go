/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package config

// StorageKey mirrors the value union of src/common/config/storageKeys.ts
// STORAGE_KEYS.
type StorageKey string

const (
	// StorageKeyWorkspaceTreeCollapse mirrors
	// STORAGE_KEYS.WORKSPACE_TREE_COLLAPSE.
	StorageKeyWorkspaceTreeCollapse StorageKey = "aionui_workspace_collapse_state"

	// StorageKeyWorkspacePanelCollapse mirrors
	// STORAGE_KEYS.WORKSPACE_PANEL_COLLAPSE.
	StorageKeyWorkspacePanelCollapse StorageKey = "aionui_workspace_panel_collapsed"

	// StorageKeyConversationTabs mirrors STORAGE_KEYS.CONVERSATION_TABS.
	StorageKeyConversationTabs StorageKey = "aionui_conversation_tabs"

	// StorageKeySidebarCollapse mirrors STORAGE_KEYS.SIDEBAR_COLLAPSE.
	StorageKeySidebarCollapse StorageKey = "aionui_sider_collapsed"

	// StorageKeyTheme mirrors STORAGE_KEYS.THEME.
	StorageKeyTheme StorageKey = "aionui_theme"

	// StorageKeyLanguage mirrors STORAGE_KEYS.LANGUAGE.
	StorageKeyLanguage StorageKey = "aionui_language"
)

// StorageKeys mirrors the STORAGE_KEYS object from
// src/common/config/storageKeys.ts.
var StorageKeys = struct {
	WorkspaceTreeCollapse  StorageKey
	WorkspacePanelCollapse StorageKey
	ConversationTabs       StorageKey
	SidebarCollapse        StorageKey
	Theme                  StorageKey
	Language               StorageKey
}{
	WorkspaceTreeCollapse:  StorageKeyWorkspaceTreeCollapse,
	WorkspacePanelCollapse: StorageKeyWorkspacePanelCollapse,
	ConversationTabs:       StorageKeyConversationTabs,
	SidebarCollapse:        StorageKeySidebarCollapse,
	Theme:                  StorageKeyTheme,
	Language:               StorageKeyLanguage,
}
