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
	"ditto-golang/src/process/extensions/resolvers/utils"
	"ditto-golang/src/process/extensions/sandbox"
)

// ResolveWebuiContributions mirrors src/process/extensions/resolvers/WebuiResolver.ts.
func ResolveWebuiContributions(loadedExtensions []extensions.LoadedExtension) []extensions.WebUIContribution {
	result := make([]extensions.WebUIContribution, 0)
	seenAPIRoutes := make(map[string]struct{})
	seenAssetPrefixes := make(map[string]struct{})

	for _, ext := range loadedExtensions {
		webui := ext.Manifest.Contributes.Webui
		if webui == nil {
			continue
		}

		validated := validateWebuiContribution(*webui, ext, seenAPIRoutes, seenAssetPrefixes)
		if validated != nil {
			result = append(result, extensions.WebUIContribution{
				Config:        *validated,
				Directory:     ext.Directory,
				ExtensionName: ext.Manifest.Name,
			})
		}
	}

	return result
}

func normalizeWebuiPath(input string) *string {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return nil
	}

	if strings.HasPrefix(trimmed, "/") {
		return &trimmed
	}

	normalized := "/" + trimmed
	return &normalized
}

func isReservedWebuiPath(pathname string) bool {
	reserved := []string{"/", "/api", "/login", "/logout", "/qr-login", "/static", "/assets"}
	for _, prefix := range reserved {
		if pathname == prefix || strings.HasPrefix(pathname, prefix+"/") {
			return true
		}
	}

	return false
}

func isNamespacedForExtension(pathname string, extensionName string) bool {
	namespace := "/" + extensionName
	return pathname == namespace || strings.HasPrefix(pathname, namespace+"/")
}

func validateWebuiContribution(
	webui extensions.ExtWebui,
	ext extensions.LoadedExtension,
	seenAPIRoutes map[string]struct{},
	seenAssetPrefixes map[string]struct{},
) *extensions.ExtWebui {
	extDir := ext.Directory
	extName := ext.Manifest.Name
	sanitized := extensions.ExtWebui{}

	if len(webui.WSHandlers) > 0 || len(webui.Middleware) > 0 {
		log.Printf(
			"[Extensions] WebUI wsHandlers/middleware are declared but not yet supported at runtime: %s",
			extName,
		)
	}

	if len(webui.APIRoutes) > 0 {
		validAPIRoutes := make([]extensions.ExtApiRoute, 0)
		for _, route := range webui.APIRoutes {
			routePath := normalizeWebuiPath(route.Path)
			if routePath == nil {
				log.Printf("[Extensions] WebUI API route has empty path in %s, skipping", extName)
				continue
			}

			if !isNamespacedForExtension(*routePath, extName) || isReservedWebuiPath(*routePath) {
				log.Printf(
					"[Extensions] WebUI API route must be namespaced under \"/%s\" and avoid reserved prefixes: %s",
					extName,
					*routePath,
				)
				continue
			}

			if _, exists := seenAPIRoutes[*routePath]; exists {
				log.Printf(
					"[Extensions] Duplicate WebUI API route across extensions: %s, skipping (%s)",
					*routePath,
					extName,
				)
				continue
			}

			absPath := utils.ResolveRuntimeEntryPath(extDir, route.EntryPoint)
			if absPath == nil {
				rawPath := resolveAgainstExtensionDir(extDir, route.EntryPoint)
				if !sandbox.IsPathWithinDirectory(rawPath, extDir) {
					log.Printf(
						"[Extensions] WebUI API route path traversal attempt: %s in %s, skipping",
						route.EntryPoint,
						extName,
					)
					continue
				}

				log.Printf(
					"[Extensions] WebUI API route entryPoint not found (dist/source): %s (extension: %s), skipping",
					route.EntryPoint,
					extName,
				)
				continue
			}

			if !sandbox.IsPathWithinDirectory(*absPath, extDir) {
				log.Printf(
					"[Extensions] WebUI API route path traversal attempt: %s in %s, skipping",
					route.EntryPoint,
					extName,
				)
				continue
			}

			sanitizedRoute := route
			sanitizedRoute.Path = *routePath
			sanitizedRoute.EntryPoint = *absPath

			validAPIRoutes = append(validAPIRoutes, sanitizedRoute)
			seenAPIRoutes[*routePath] = struct{}{}
		}

		if len(validAPIRoutes) > 0 {
			sanitized.APIRoutes = validAPIRoutes
		}
	}

	if len(webui.WSHandlers) > 0 {
		for _, handler := range webui.WSHandlers {
			absPath := utils.ResolveRuntimeEntryPath(extDir, handler.EntryPoint)
			if absPath == nil {
				rawPath := resolveAgainstExtensionDir(extDir, handler.EntryPoint)
				if !sandbox.IsPathWithinDirectory(rawPath, extDir) {
					log.Printf(
						"[Extensions] WebUI WS handler path traversal attempt: %s in %s",
						handler.EntryPoint,
						extName,
					)
					continue
				}

				log.Printf(
					"[Extensions] WebUI WS handler entryPoint not found (dist/source): %s (extension: %s)",
					handler.EntryPoint,
					extName,
				)
				continue
			}

			if !sandbox.IsPathWithinDirectory(*absPath, extDir) {
				log.Printf(
					"[Extensions] WebUI WS handler path traversal attempt: %s in %s",
					handler.EntryPoint,
					extName,
				)
			}
		}
	}

	if len(webui.Middleware) > 0 {
		for _, middleware := range webui.Middleware {
			absPath := utils.ResolveRuntimeEntryPath(extDir, middleware.EntryPoint)
			if absPath == nil {
				rawPath := resolveAgainstExtensionDir(extDir, middleware.EntryPoint)
				if !sandbox.IsPathWithinDirectory(rawPath, extDir) {
					log.Printf(
						"[Extensions] WebUI middleware path traversal attempt: %s in %s",
						middleware.EntryPoint,
						extName,
					)
					continue
				}

				log.Printf(
					"[Extensions] WebUI middleware entryPoint not found (dist/source): %s (extension: %s)",
					middleware.EntryPoint,
					extName,
				)
				continue
			}

			if !sandbox.IsPathWithinDirectory(*absPath, extDir) {
				log.Printf(
					"[Extensions] WebUI middleware path traversal attempt: %s in %s",
					middleware.EntryPoint,
					extName,
				)
			}
		}
	}

	if len(webui.StaticAssets) > 0 {
		validStaticAssets := make([]extensions.ExtStaticAsset, 0)
		for _, asset := range webui.StaticAssets {
			urlPrefix := normalizeWebuiPath(asset.URLPrefix)
			if urlPrefix == nil {
				log.Printf("[Extensions] WebUI static asset has empty urlPrefix in %s, skipping", extName)
				continue
			}

			if !isNamespacedForExtension(*urlPrefix, extName) || isReservedWebuiPath(*urlPrefix) {
				log.Printf(
					"[Extensions] WebUI static asset prefix must be namespaced under \"/%s\" and avoid reserved prefixes: %s",
					extName,
					*urlPrefix,
				)
				continue
			}

			if _, exists := seenAssetPrefixes[*urlPrefix]; exists {
				log.Printf(
					"[Extensions] Duplicate WebUI static asset prefix across extensions: %s, skipping (%s)",
					*urlPrefix,
					extName,
				)
				continue
			}

			absPath := resolveAgainstExtensionDir(extDir, asset.Directory)
			if !sandbox.IsPathWithinDirectory(absPath, extDir) {
				log.Printf(
					"[Extensions] WebUI static asset path traversal attempt: %s in %s, skipping",
					asset.Directory,
					extName,
				)
				continue
			}

			if _, err := os.Stat(absPath); err != nil {
				log.Printf(
					"[Extensions] WebUI static asset directory not found: %s (extension: %s), skipping",
					absPath,
					extName,
				)
				continue
			}

			sanitizedAsset := asset
			sanitizedAsset.URLPrefix = *urlPrefix

			validStaticAssets = append(validStaticAssets, sanitizedAsset)
			seenAssetPrefixes[*urlPrefix] = struct{}{}
		}

		if len(validStaticAssets) > 0 {
			sanitized.StaticAssets = validStaticAssets
		}
	}

	if len(sanitized.APIRoutes) == 0 && len(sanitized.StaticAssets) == 0 {
		return nil
	}

	return &sanitized
}

func resolveAgainstExtensionDir(extensionDir string, relativePath string) string {
	resolvedPath := relativePath
	if !filepath.IsAbs(relativePath) {
		resolvedPath = filepath.Join(extensionDir, relativePath)
	}

	if absPath, err := filepath.Abs(resolvedPath); err == nil {
		return absPath
	}

	return resolvedPath
}
