/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const fileRefPrefix = "$file:"

var jsonExtensions = map[string]struct{}{
	".json":  {},
	".jsonc": {},
	".json5": {},
}

func isFileRef(value any) bool {
	text, ok := value.(string)
	return ok && strings.HasPrefix(text, fileRefPrefix)
}

func extractFilePath(ref string) string {
	return strings.TrimSpace(strings.TrimPrefix(ref, fileRefPrefix))
}

func ResolveFileRefs(obj any, extensionDir string, resolvedPaths map[string]struct{}) (any, error) {
	visited := resolvedPaths
	if visited == nil {
		visited = make(map[string]struct{})
	}

	switch typed := obj.(type) {
	case string:
		if !isFileRef(typed) {
			return obj, nil
		}

		return resolveFileRefValue(typed, extensionDir, visited)
	case []any:
		resolved := make([]any, len(typed))
		for index, item := range typed {
			value, err := ResolveFileRefs(item, extensionDir, visited)
			if err != nil {
				return nil, err
			}
			resolved[index] = value
		}
		return resolved, nil
	case map[string]any:
		resolved := make(map[string]any, len(typed))
		for key, value := range typed {
			nextValue, err := ResolveFileRefs(value, extensionDir, visited)
			if err != nil {
				return nil, err
			}
			resolved[key] = nextValue
		}
		return resolved, nil
	default:
		return obj, nil
	}
}

func resolveFileRefValue(ref string, extensionDir string, visited map[string]struct{}) (any, error) {
	relativePath := extractFilePath(ref)
	absolutePath, err := resolveAbsoluteFileRefPath(extensionDir, relativePath)
	if err != nil {
		writeFileResolverWarning(
			fmt.Sprintf("[Extensions] Failed to resolve $file:%s: %s", relativePath, err.Error()),
		)
		return ref, nil
	}

	if !isPathWithinDirectory(absolutePath, extensionDir) {
		writeFileResolverWarning(
			fmt.Sprintf("[Extensions] Path traversal attempt in $file: reference: %s", relativePath),
		)
		return ref, nil
	}

	if _, ok := visited[absolutePath]; ok {
		writeFileResolverWarning(
			fmt.Sprintf("[Extensions] Circular $file: reference detected: %s", relativePath),
		)
		return ref, nil
	}

	if _, statErr := os.Stat(absolutePath); statErr != nil {
		writeFileResolverWarning(
			fmt.Sprintf(
				"[Extensions] Referenced file not found: %s (from $file:%s)",
				absolutePath,
				relativePath,
			),
		)
		return ref, nil
	}

	visited[absolutePath] = struct{}{}

	content, readErr := os.ReadFile(absolutePath)
	if readErr != nil {
		writeFileResolverWarning(
			fmt.Sprintf("[Extensions] Failed to resolve $file:%s: %s", relativePath, readErr.Error()),
		)
		return ref, nil
	}

	ext := strings.ToLower(filepath.Ext(absolutePath))
	if _, ok := jsonExtensions[ext]; ok {
		stripped := stripJSONComments(string(content))

		var parsed any
		if unmarshalErr := json.Unmarshal([]byte(stripped), &parsed); unmarshalErr != nil {
			writeFileResolverWarning(
				fmt.Sprintf("[Extensions] Failed to resolve $file:%s: %s", relativePath, unmarshalErr.Error()),
			)
			return ref, nil
		}

		resolved, resolveErr := ResolveFileRefs(parsed, extensionDir, visited)
		if resolveErr != nil {
			writeFileResolverWarning(
				fmt.Sprintf("[Extensions] Failed to resolve $file:%s: %s", relativePath, resolveErr.Error()),
			)
			return ref, nil
		}

		return resolved, nil
	}

	return strings.TrimSuffix(string(content), "\n"), nil
}

func resolveAbsoluteFileRefPath(extensionDir string, relativePath string) (string, error) {
	targetPath := relativePath
	if !filepath.IsAbs(targetPath) {
		targetPath = filepath.Join(extensionDir, relativePath)
	}

	return filepath.Abs(targetPath)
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

func writeFileResolverWarning(message string) {
	_, _ = os.Stderr.WriteString(message + "\n")
}
