/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package resolvers

import (
	"log"
	"os"
	"path/filepath"
	"time"

	extensions "ditto-golang/src/process/extensions"
	"ditto-golang/src/process/extensions/protocol"
	"ditto-golang/src/process/extensions/sandbox"
)

// ResolveThemes mirrors src/process/extensions/resolvers/ThemeResolver.ts.
func ResolveThemes(loadedExtensions []extensions.LoadedExtension) []extensions.CSSTheme {
	themes := make([]extensions.CSSTheme, 0)
	seenThemeIDs := make(map[string]struct{})

	for _, ext := range loadedExtensions {
		declaredThemes := ext.Manifest.Contributes.Themes
		if len(declaredThemes) == 0 {
			continue
		}

		for _, theme := range declaredThemes {
			resolved, resolvedID := convertTheme(theme, ext)
			if resolved == nil {
				continue
			}

			if _, exists := seenThemeIDs[resolvedID]; exists {
				log.Printf(
					"[Extensions] Duplicate resolved theme ID %q, skipping (%s)",
					resolvedID,
					ext.Manifest.Name,
				)
				continue
			}

			seenThemeIDs[resolvedID] = struct{}{}
			themes = append(themes, resolved)
		}
	}

	return themes
}

func convertTheme(theme extensions.ExtTheme, ext extensions.LoadedExtension) (extensions.CSSTheme, string) {
	absolutePath := resolveThemePathAgainstExtensionDir(ext.Directory, theme.File)
	if !sandbox.IsPathWithinDirectory(absolutePath, ext.Directory) {
		log.Printf("[Extensions] Theme file path traversal attempt: %s in %s", theme.File, ext.Manifest.Name)
		return nil, ""
	}

	if _, err := os.Stat(absolutePath); err != nil {
		log.Printf("[Extensions] Theme file not found: %s (extension: %s)", absolutePath, ext.Manifest.Name)
		return nil, ""
	}

	cssBytes, err := os.ReadFile(absolutePath)
	if err != nil {
		log.Printf("[Extensions] Failed to read theme file %s: %v", absolutePath, err.Error())
		return nil, ""
	}

	now := time.Now().UnixMilli()
	var cover any
	if theme.Cover != nil {
		coverPath := resolveThemePathAgainstExtensionDir(ext.Directory, *theme.Cover)
		if sandbox.IsPathWithinDirectory(coverPath, ext.Directory) {
			if _, err := os.Stat(coverPath); err == nil {
				cover = protocol.ToAssetURL(coverPath)
			}
		}
	}

	displayName := ext.Manifest.Name
	if ext.Manifest.DisplayName != "" {
		displayName = ext.Manifest.DisplayName
	}

	resolvedID := "ext-" + ext.Manifest.Name + "-" + theme.ID
	return extensions.CSSTheme{
		"id":        resolvedID,
		"name":      theme.Name + " (" + displayName + ")",
		"css":       string(cssBytes),
		"cover":     cover,
		"isPreset":  true,
		"createdAt": now,
		"updatedAt": now,
	}, resolvedID
}

func resolveThemePathAgainstExtensionDir(extensionDir string, relativePath string) string {
	resolvedPath := relativePath
	if !filepath.IsAbs(relativePath) {
		resolvedPath = filepath.Join(extensionDir, relativePath)
	}

	if absPath, err := filepath.Abs(resolvedPath); err == nil {
		return absPath
	}

	return resolvedPath
}
