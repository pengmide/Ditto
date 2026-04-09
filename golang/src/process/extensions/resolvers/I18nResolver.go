/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package resolvers

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"

	extensions "ditto-golang/src/process/extensions"
	"ditto-golang/src/process/extensions/sandbox"
)

// ExtensionLocaleData mirrors the TS locale -> module -> translations map.
type ExtensionLocaleData map[string]map[string]any

// LoadExtensionLocales mirrors src/process/extensions/resolvers/I18nResolver.ts.
func LoadExtensionLocales(ext extensions.LoadedExtension) ExtensionLocaleData {
	localesDir := "i18n"
	if ext.Manifest.I18n != nil && ext.Manifest.I18n.LocalesDir != nil {
		localesDir = *ext.Manifest.I18n.LocalesDir
	}

	localesRoot := resolveI18nPathAgainstExtensionDir(ext.Directory, localesDir)
	if !sandbox.IsPathWithinDirectory(localesRoot, ext.Directory) {
		log.Printf("[Extensions] i18n localesDir path traversal attempt in %s", ext.Manifest.Name)
		return ExtensionLocaleData{}
	}

	if _, err := os.Stat(localesRoot); err != nil {
		return ExtensionLocaleData{}
	}

	result := make(ExtensionLocaleData)

	localeDirs, err := os.ReadDir(localesRoot)
	if err != nil {
		log.Printf(
			"[Extensions] Failed to read i18n directory for %s: %v",
			ext.Manifest.Name,
			err.Error(),
		)
		return result
	}

	for _, entry := range localeDirs {
		if !entry.IsDir() {
			continue
		}

		locale := entry.Name()
		localeDir := resolveI18nPathAgainstExtensionDir(localesRoot, locale)
		if !sandbox.IsPathWithinDirectory(localeDir, localesRoot) {
			continue
		}

		modules := loadLocaleDir(localeDir)
		if len(modules) > 0 {
			result[locale] = modules
		}
	}

	return result
}

func loadLocaleDir(localeDir string) map[string]any {
	modules := make(map[string]any)

	files, err := os.ReadDir(localeDir)
	if err != nil {
		log.Printf("[Extensions] Failed to read locale directory %s: %v", localeDir, err.Error())
		return modules
	}

	for _, file := range files {
		if !file.Type().IsRegular() {
			continue
		}

		ext := strings.ToLower(filepath.Ext(file.Name()))
		if ext != ".json" && ext != ".jsonc" {
			continue
		}

		moduleName := strings.TrimSuffix(file.Name(), ext)
		filePath := resolveI18nPathAgainstExtensionDir(localeDir, file.Name())

		content, readErr := os.ReadFile(filePath)
		if readErr != nil {
			log.Printf("[Extensions] Failed to parse i18n file %s: %v", filePath, readErr.Error())
			continue
		}

		stripped := stripJSONComments(string(content))
		var parsed any
		if unmarshalErr := json.Unmarshal([]byte(stripped), &parsed); unmarshalErr != nil {
			log.Printf("[Extensions] Failed to parse i18n file %s: %v", filePath, unmarshalErr.Error())
			continue
		}

		modules[moduleName] = parsed
	}

	return modules
}

// ResolveExtensionI18n mirrors src/process/extensions/resolvers/I18nResolver.ts.
func ResolveExtensionI18n(loadedExtensions []extensions.LoadedExtension) extensions.AggregatedExtI18n {
	aggregated := make(extensions.AggregatedExtI18n)

	for _, ext := range loadedExtensions {
		localeData := LoadExtensionLocales(ext)
		namespace := "ext." + ext.Manifest.Name

		for locale, modules := range localeData {
			if _, ok := aggregated[locale]; !ok {
				aggregated[locale] = make(map[string]map[string]any)
			}
			aggregated[locale][namespace] = modules
		}
	}

	return aggregated
}

// GetExtI18nForLocale mirrors src/process/extensions/resolvers/I18nResolver.ts.
func GetExtI18nForLocale(
	aggregated extensions.AggregatedExtI18n,
	locale string,
	defaultLocale ...string,
) map[string]any {
	fallbackLocale := "en-US"
	if len(defaultLocale) > 0 {
		fallbackLocale = defaultLocale[0]
	}

	fallback := aggregated[fallbackLocale]
	target := aggregated[locale]
	merged := make(map[string]any)

	for namespace, modules := range fallback {
		merged[namespace] = cloneI18nModules(modules)
	}

	for namespace, modules := range target {
		if existing, ok := merged[namespace]; ok {
			combined := cloneI18nModules(existing.(map[string]any))
			for key, value := range modules {
				combined[key] = value
			}
			merged[namespace] = combined
			continue
		}

		merged[namespace] = cloneI18nModules(modules)
	}

	return merged
}

func cloneI18nModules(input map[string]any) map[string]any {
	cloned := make(map[string]any, len(input))
	for key, value := range input {
		cloned[key] = value
	}

	return cloned
}

func resolveI18nPathAgainstExtensionDir(baseDir string, relativePath string) string {
	resolvedPath := relativePath
	if !filepath.IsAbs(relativePath) {
		resolvedPath = filepath.Join(baseDir, relativePath)
	}

	if absPath, err := filepath.Abs(resolvedPath); err == nil {
		return absPath
	}

	return resolvedPath
}

func stripJSONComments(input string) string {
	var builder strings.Builder
	builder.Grow(len(input))

	inString := false
	escaped := false
	inLineComment := false
	inBlockComment := false
	stringDelimiter := byte(0)

	for index := 0; index < len(input); index++ {
		char := input[index]

		switch {
		case inLineComment:
			if char == '\n' {
				inLineComment = false
				builder.WriteByte(char)
			}
			continue
		case inBlockComment:
			if char == '*' && index+1 < len(input) && input[index+1] == '/' {
				inBlockComment = false
				index++
			}
			continue
		case inString:
			builder.WriteByte(char)

			if escaped {
				escaped = false
				continue
			}
			if char == '\\' {
				escaped = true
				continue
			}
			if char == stringDelimiter {
				inString = false
			}
			continue
		}

		if char == '"' || char == '\'' {
			inString = true
			stringDelimiter = char
			builder.WriteByte(char)
			continue
		}

		if char == '/' && index+1 < len(input) {
			nextChar := input[index+1]
			if nextChar == '/' {
				inLineComment = true
				index++
				continue
			}
			if nextChar == '*' {
				inBlockComment = true
				index++
				continue
			}
		}

		builder.WriteByte(char)
	}

	return builder.String()
}
