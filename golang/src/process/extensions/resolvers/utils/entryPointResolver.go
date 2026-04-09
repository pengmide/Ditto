/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"os"
	"path/filepath"
	"strings"
)

func normalizeRelativePath(input string) string {
	normalized := strings.ReplaceAll(input, "\\", "/")

	if strings.HasPrefix(normalized, "./") {
		return normalized[2:]
	}

	if strings.HasPrefix(normalized, "/") {
		return normalized[1:]
	}

	return normalized
}

func toDistCandidate(entryPoint string) string {
	normalized := normalizeRelativePath(entryPoint)
	if strings.HasPrefix(normalized, "dist/") {
		return normalized
	}

	withoutSrc := normalized
	if strings.HasPrefix(normalized, "src/") {
		withoutSrc = normalized[4:]
	}

	return "dist/" + withoutSrc
}

func withCompiledExtension(relPath string) string {
	lowerPath := strings.ToLower(relPath)

	switch {
	case strings.HasSuffix(lowerPath, ".tsx"):
		return relPath[:len(relPath)-4] + ".js"
	case strings.HasSuffix(lowerPath, ".ts"):
		return relPath[:len(relPath)-3] + ".js"
	case strings.HasSuffix(lowerPath, ".mts"):
		return relPath[:len(relPath)-4] + ".mjs"
	case strings.HasSuffix(lowerPath, ".cts"):
		return relPath[:len(relPath)-4] + ".cjs"
	default:
		return relPath
	}
}

func ResolveRuntimeEntryPath(extensionDir string, entryPoint string) *string {
	declaredRel := normalizeRelativePath(entryPoint)
	distRel := toDistCandidate(entryPoint)
	candidates := []string{
		withCompiledExtension(distRel),
		withCompiledExtension(declaredRel),
		distRel,
		declaredRel,
	}
	seen := make(map[string]struct{}, len(candidates))

	for _, rel := range candidates {
		if rel == "" {
			continue
		}
		if _, ok := seen[rel]; ok {
			continue
		}
		seen[rel] = struct{}{}

		absPath, err := filepath.Abs(filepath.Join(extensionDir, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		if !isPathWithinDirectory(absPath, extensionDir) {
			continue
		}
		if _, err := os.Stat(absPath); err != nil {
			continue
		}

		return &absPath
	}

	return nil
}

func isPathWithinDirectory(targetPath string, baseDir string) bool {
	normalizedTarget, targetErr := filepath.Abs(targetPath)
	normalizedBase, baseErr := filepath.Abs(baseDir)
	if targetErr != nil || baseErr != nil {
		return false
	}

	normalizedTarget = filepath.Clean(normalizedTarget)
	normalizedBase = filepath.Clean(normalizedBase)

	if normalizedTarget == normalizedBase {
		return true
	}

	baseDirWithSep := normalizedBase
	if !strings.HasSuffix(baseDirWithSep, string(filepath.Separator)) {
		baseDirWithSep += string(filepath.Separator)
	}

	return strings.HasPrefix(normalizedTarget, baseDirWithSep)
}
