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
	"strings"

	extensions "ditto-golang/src/process/extensions"
	"ditto-golang/src/process/extensions/protocol"
	"ditto-golang/src/process/extensions/sandbox"
)

// ResolveModelProviders mirrors src/process/extensions/resolvers/ModelProviderResolver.ts.
func ResolveModelProviders(loadedExtensions []extensions.LoadedExtension) []extensions.ResolvedModelProvider {
	providers := make([]extensions.ResolvedModelProvider, 0)
	seenIDs := make(map[string]struct{})

	for _, ext := range loadedExtensions {
		declaredProviders := ext.Manifest.Contributes.ModelProviders
		if len(declaredProviders) == 0 {
			continue
		}

		for _, provider := range declaredProviders {
			globalID := "ext-" + ext.Manifest.Name + "-" + provider.ID

			if _, exists := seenIDs[globalID]; exists {
				log.Printf(`[Extensions] Duplicate model provider ID "%s", skipping`, globalID)
				continue
			}

			seenIDs[globalID] = struct{}{}
			providers = append(providers, convertModelProvider(provider, ext, globalID))
		}
	}

	return providers
}

func convertModelProvider(
	provider extensions.ExtModelProvider,
	ext extensions.LoadedExtension,
	globalID string,
) extensions.ResolvedModelProvider {
	var logoURL *string

	if provider.Logo != nil && *provider.Logo != "" {
		if strings.HasPrefix(*provider.Logo, "http://") || strings.HasPrefix(*provider.Logo, "https://") {
			logoURL = provider.Logo
		} else {
			absolutePath := resolveModelProviderPathAgainstExtensionDir(ext.Directory, *provider.Logo)
			if sandbox.IsPathWithinDirectory(absolutePath, ext.Directory) {
				if _, err := os.Stat(absolutePath); err == nil {
					assetURL := protocol.ToAssetURL(absolutePath)
					logoURL = &assetURL
				}
			}
		}
	}

	models := provider.Models
	if models == nil {
		models = []string{}
	}

	return extensions.ResolvedModelProvider{
		ID:            globalID,
		Platform:      provider.Platform,
		Name:          provider.Name,
		BaseURL:       provider.BaseURL,
		Models:        models,
		Logo:          logoURL,
		ExtensionName: ext.Manifest.Name,
	}
}

func resolveModelProviderPathAgainstExtensionDir(extensionDir string, relativePath string) string {
	resolvedPath := relativePath
	if !filepath.IsAbs(relativePath) {
		resolvedPath = filepath.Join(extensionDir, relativePath)
	}

	if absolutePath, err := filepath.Abs(resolvedPath); err == nil {
		return filepath.Clean(absolutePath)
	}

	return filepath.Clean(resolvedPath)
}
