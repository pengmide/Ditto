/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package chat

import (
	"regexp"
	"strings"
)

const (
	atCommandPartTypeText   = "text"
	atCommandPartTypeAtPath = "atPath"
)

var atPathEscapePattern = regexp.MustCompile(`\\(.)`)

// AtCommandPart represents a parsed segment from a query string.
type AtCommandPart struct {
	Type    string `json:"type"`
	Content string `json:"content"`
}

// unescapeAtPath removes the leading @ prefix and unescapes backslash-escaped characters.
func unescapeAtPath(rawPath string) string {
	path := rawPath
	if strings.HasPrefix(path, "@") {
		path = path[1:]
	}

	return atPathEscapePattern.ReplaceAllString(path, "$1")
}

// ParseAllAtCommands parses a query string into text and @path segments.
func ParseAllAtCommands(query string) []AtCommandPart {
	parts := make([]AtCommandPart, 0)
	currentIndex := 0

	for currentIndex < len(query) {
		atIndex := findNextUnescapedAt(query, currentIndex)
		if atIndex == -1 {
			if currentIndex < len(query) {
				parts = append(parts, AtCommandPart{
					Type:    atCommandPartTypeText,
					Content: query[currentIndex:],
				})
			}
			break
		}

		if atIndex > currentIndex {
			parts = append(parts, AtCommandPart{
				Type:    atCommandPartTypeText,
				Content: query[currentIndex:atIndex],
			})
		}

		pathEndIndex := atIndex + 1
		inEscape := false

		for pathEndIndex < len(query) {
			char := query[pathEndIndex]

			if inEscape {
				inEscape = false
			} else if char == '\\' {
				inEscape = true
			} else if isAtPathTerminator(char) {
				break
			} else if char == '.' {
				nextIndex := pathEndIndex + 1
				if nextIndex >= len(query) {
					break
				}

				if isASCIIWhitespace(query[nextIndex]) {
					break
				}
			}

			pathEndIndex++
		}

		rawAtPath := query[atIndex:pathEndIndex]
		atPath := unescapeAtPath(rawAtPath)
		parts = append(parts, AtCommandPart{
			Type:    atCommandPartTypeAtPath,
			Content: atPath,
		})
		currentIndex = pathEndIndex
	}

	filteredParts := make([]AtCommandPart, 0, len(parts))
	for _, part := range parts {
		if part.Type == atCommandPartTypeText && strings.TrimSpace(part.Content) == "" {
			continue
		}
		filteredParts = append(filteredParts, part)
	}

	return filteredParts
}

// ExtractAtPaths extracts all non-empty @ file paths from a query string.
func ExtractAtPaths(query string) []string {
	parts := ParseAllAtCommands(query)
	paths := make([]string, 0)

	for _, part := range parts {
		if part.Type == atCommandPartTypeAtPath && part.Content != "" {
			paths = append(paths, part.Content)
		}
	}

	return paths
}

// HasAtReferences reports whether a query contains any @ file references.
func HasAtReferences(query string) bool {
	return len(ExtractAtPaths(query)) > 0
}

// ReconstructQuery rebuilds a query string from parsed parts.
func ReconstructQuery(parts []AtCommandPart, pathReplacer func(path string) string) string {
	var builder strings.Builder

	for _, part := range parts {
		if part.Type == atCommandPartTypeText {
			builder.WriteString(part.Content)
			continue
		}

		if pathReplacer != nil {
			builder.WriteString(pathReplacer(part.Content))
			continue
		}

		builder.WriteByte('@')
		builder.WriteString(part.Content)
	}

	return builder.String()
}

func findNextUnescapedAt(query string, start int) int {
	for index := start; index < len(query); index++ {
		char := query[index]
		if char == '@' && (index == 0 || query[index-1] != '\\') {
			return index
		}
	}

	return -1
}

func isAtPathTerminator(char byte) bool {
	if isASCIIWhitespace(char) {
		return true
	}

	switch char {
	case ',', ';', '!', '?', '(', ')', '[', ']', '{', '}':
		return true
	default:
		return false
	}
}

func isASCIIWhitespace(char byte) bool {
	switch char {
	case ' ', '\t', '\n', '\r', '\v', '\f':
		return true
	default:
		return false
	}
}
