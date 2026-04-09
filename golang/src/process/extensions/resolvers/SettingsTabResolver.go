/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package resolvers

import (
	"log"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	extensions "ditto-golang/src/process/extensions"
	"ditto-golang/src/process/extensions/protocol"
	"ditto-golang/src/process/extensions/resolvers/utils"
	"ditto-golang/src/process/extensions/sandbox"
)

// MergedTab mirrors the TS discriminated union used by mergeSettingsTabs().
type MergedTab struct {
	Type   string                          `json:"type"`
	ID     string                          `json:"id"`
	ExtTab *extensions.ResolvedSettingsTab `json:"extTab,omitempty"`
}

// ResolveSettingsTabs mirrors src/process/extensions/resolvers/SettingsTabResolver.ts.
func ResolveSettingsTabs(loadedExtensions []extensions.LoadedExtension) []extensions.ResolvedSettingsTab {
	result := make([]extensions.ResolvedSettingsTab, 0)
	seenIDs := make(map[string]struct{})

	for _, ext := range loadedExtensions {
		tabs := ext.Manifest.Contributes.SettingsTabs
		if len(tabs) == 0 {
			continue
		}

		extDir := ext.Directory
		extName := ext.Manifest.Name

		for _, tab := range tabs {
			globalID := "ext-" + extName + "-" + tab.ID
			if _, exists := seenIDs[globalID]; exists {
				log.Printf("[Extensions] Duplicate settings tab ID %q, skipping", globalID)
				continue
			}

			entryURL, ok := resolveSettingsTabEntryURL(tab, extDir, extName)
			if !ok {
				continue
			}

			iconURL := resolveSettingsTabIconURL(tab, extDir, extName)
			position := resolveSettingsTabPosition(tab.Position)

			seenIDs[globalID] = struct{}{}
			result = append(result, extensions.ResolvedSettingsTab{
				ID:            globalID,
				Name:          tab.Name,
				Icon:          iconURL,
				EntryURL:      entryURL,
				Position:      position,
				Order:         resolveSettingsTabOrder(tab.Order),
				ExtensionName: extName,
			})
		}
	}

	sort.Slice(result, func(i int, j int) bool {
		if result[i].Order != result[j].Order {
			return result[i].Order < result[j].Order
		}

		return result[i].Name < result[j].Name
	})

	return result
}

// MergeSettingsTabs mirrors src/process/extensions/resolvers/SettingsTabResolver.ts.
func MergeSettingsTabs(
	builtinIDs []string,
	extTabs []extensions.ResolvedSettingsTab,
) []MergedTab {
	result := make([]MergedTab, 0, len(builtinIDs))
	for _, id := range builtinIDs {
		result = append(result, MergedTab{
			Type: "builtin",
			ID:   id,
		})
	}

	beforeMap := make(map[string][]extensions.ResolvedSettingsTab)
	afterMap := make(map[string][]extensions.ResolvedSettingsTab)
	beforeAnchors := make([]string, 0)
	afterAnchors := make([]string, 0)
	unanchored := make([]extensions.ResolvedSettingsTab, 0)

	for _, tab := range extTabs {
		if tab.Position == nil {
			unanchored = append(unanchored, tab)
			continue
		}

		anchor := tab.Position.Anchor
		if tab.Position.Placement == string(extensions.ExtSettingsTabPlacementBefore) {
			beforeAnchors = appendUniqueString(beforeAnchors, anchor)
			beforeMap[anchor] = append(beforeMap[anchor], tab)
			continue
		}

		afterAnchors = appendUniqueString(afterAnchors, anchor)
		afterMap[anchor] = append(afterMap[anchor], tab)
	}

	for i := len(result) - 1; i >= 0; i-- {
		builtinID := result[i].ID

		if afters, ok := afterMap[builtinID]; ok {
			result = insertMergedTabs(result, i+1, toExtensionMergedTabs(afters))
		}

		if befores, ok := beforeMap[builtinID]; ok {
			result = insertMergedTabs(result, i, toExtensionMergedTabs(befores))
		}
	}

	for _, anchor := range afterAnchors {
		if containsString(builtinIDs, anchor) {
			continue
		}

		idx := findMergedTabIndex(result, anchor)
		if idx >= 0 {
			result = insertMergedTabs(result, idx+1, toExtensionMergedTabs(afterMap[anchor]))
		}
	}

	for _, anchor := range beforeAnchors {
		if containsString(builtinIDs, anchor) {
			continue
		}

		idx := findMergedTabIndex(result, anchor)
		if idx >= 0 {
			result = insertMergedTabs(result, idx, toExtensionMergedTabs(beforeMap[anchor]))
		}
	}

	if len(unanchored) > 0 {
		systemIdx := -1
		for i, tab := range result {
			if tab.ID == "system" {
				systemIdx = i
				break
			}
		}

		insertIdx := len(result)
		if systemIdx >= 0 {
			insertIdx = systemIdx
		}

		result = insertMergedTabs(result, insertIdx, toExtensionMergedTabs(unanchored))
	}

	return result
}

func resolveSettingsTabEntryURL(
	tab extensions.ExtSettingsTab,
	extDir string,
	extName string,
) (string, bool) {
	if isExternalSettingsTabEntry(tab.EntryPoint) {
		external, err := url.Parse(tab.EntryPoint)
		if err != nil {
			log.Printf(
				"[Extensions] Invalid settings tab external URL: %s (extension: %s)",
				tab.EntryPoint,
				extName,
			)
			return "", false
		}

		if external.Host == "" {
			log.Printf(
				"[Extensions] Invalid settings tab external URL: %s (extension: %s)",
				tab.EntryPoint,
				extName,
			)
			return "", false
		}

		if external.Scheme != "http" && external.Scheme != "https" {
			log.Printf(
				"[Extensions] Unsupported settings tab external protocol: %s (extension: %s)",
				tab.EntryPoint,
				extName,
			)
			return "", false
		}

		return external.String(), true
	}

	absEntry := utils.ResolveRuntimeEntryPath(extDir, tab.EntryPoint)
	if absEntry == nil {
		rawPath := resolveSettingsTabPathAgainstExtensionDir(extDir, tab.EntryPoint)
		if !sandbox.IsPathWithinDirectory(rawPath, extDir) {
			log.Printf("[Extensions] Settings tab path traversal attempt: %s in %s", tab.EntryPoint, extName)
			return "", false
		}

		log.Printf(
			"[Extensions] Settings tab entryPoint not found (dist/source): %s (extension: %s)",
			tab.EntryPoint,
			extName,
		)
		return "", false
	}

	if !sandbox.IsPathWithinDirectory(*absEntry, extDir) {
		log.Printf("[Extensions] Settings tab path traversal attempt: %s in %s", tab.EntryPoint, extName)
		return "", false
	}

	return protocol.ToAssetURL(*absEntry), true
}

func resolveSettingsTabIconURL(
	tab extensions.ExtSettingsTab,
	extDir string,
	extName string,
) *string {
	if tab.Icon == nil {
		return nil
	}

	absIcon := resolveSettingsTabPathAgainstExtensionDir(extDir, *tab.Icon)
	if sandbox.IsPathWithinDirectory(absIcon, extDir) {
		if _, err := os.Stat(absIcon); err == nil {
			iconURL := protocol.ToAssetURL(absIcon)
			return &iconURL
		}
	}

	log.Printf("[Extensions] Settings tab icon not found or invalid: %s in %s", *tab.Icon, extName)
	return nil
}

func resolveSettingsTabPosition(
	position *extensions.ExtSettingsTabPosition,
) *extensions.ResolvedSettingsTabAnchor {
	if position == nil {
		return nil
	}

	return &extensions.ResolvedSettingsTabAnchor{
		Anchor:    position.Anchor,
		Placement: string(position.Placement),
	}
}

func resolveSettingsTabOrder(order *float64) int {
	if order == nil {
		return 100
	}

	return int(*order)
}

func isExternalSettingsTabEntry(entryPoint string) bool {
	lowerEntry := strings.ToLower(entryPoint)
	return strings.HasPrefix(lowerEntry, "http://") || strings.HasPrefix(lowerEntry, "https://")
}

func resolveSettingsTabPathAgainstExtensionDir(extensionDir string, relativePath string) string {
	resolvedPath := relativePath
	if !filepath.IsAbs(relativePath) {
		resolvedPath = filepath.Join(extensionDir, relativePath)
	}

	if absPath, err := filepath.Abs(resolvedPath); err == nil {
		return absPath
	}

	return resolvedPath
}

func appendUniqueString(items []string, value string) []string {
	for _, item := range items {
		if item == value {
			return items
		}
	}

	return append(items, value)
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}

	return false
}

func findMergedTabIndex(items []MergedTab, anchor string) int {
	for index, item := range items {
		if item.ID == anchor || item.ID == "ext-"+anchor {
			return index
		}
	}

	return -1
}

func toExtensionMergedTabs(tabs []extensions.ResolvedSettingsTab) []MergedTab {
	merged := make([]MergedTab, 0, len(tabs))
	for _, tab := range tabs {
		tabCopy := tab
		merged = append(merged, MergedTab{
			Type:   "extension",
			ID:     tabCopy.ID,
			ExtTab: &tabCopy,
		})
	}

	return merged
}

func insertMergedTabs(items []MergedTab, index int, inserted []MergedTab) []MergedTab {
	if len(inserted) == 0 {
		return items
	}

	result := make([]MergedTab, 0, len(items)+len(inserted))
	result = append(result, items[:index]...)
	result = append(result, inserted...)
	result = append(result, items[index:]...)
	return result
}
