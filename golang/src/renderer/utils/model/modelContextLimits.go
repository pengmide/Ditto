/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package model

import "strings"

// modelContextLimits stores the known context window sizes for supported
// models.
var modelContextLimits = map[string]int{
	// Gemini series
	"gemini-3.1-pro-preview":     1_048_576,
	"gemini-3-pro-preview":       1_048_576,
	"gemini-3-flash-preview":     1_048_576,
	"gemini-3-pro-image-preview": 65_536,
	"gemini-2.5-pro":             1_048_576,
	"gemini-2.5-flash":           1_048_576,
	"gemini-2.5-flash-lite":      1_048_576,
	"gemini-2.5-flash-image":     32_768,
	"gemini-2.0-flash":           1_048_576,
	"gemini-2.0-flash-lite":      1_048_576,
	"gemini-1.5-pro":             2_097_152,
	"gemini-1.5-flash":           1_048_576,

	// OpenAI series
	"gpt-5.1":             400_000,
	"gpt-5.1-chat":        128_000,
	"gpt-5":               400_000,
	"gpt-5-chat":          128_000,
	"gpt-4o":              128_000,
	"gpt-4o-mini":         128_000,
	"gpt-4-turbo":         128_000,
	"gpt-4-turbo-preview": 128_000,
	"gpt-4":               8_192,
	"gpt-3.5-turbo":       16_385,
	"gpt-3.5-turbo-16k":   16_385,
	"o1":                  200_000,
	"o1-preview":          128_000,
	"o1-mini":             128_000,
	"o3":                  200_000,
	"o3-mini":             200_000,

	// Claude series
	"claude-opus-4.5":   200_000,
	"claude-haiku-4.5":  200_000,
	"claude-sonnet-4.5": 1_000_000,
	"claude-opus-4.1":   200_000,
	"claude-opus-4":     200_000,
	"claude-sonnet-4":   1_000_000,
	"claude-3.7-sonnet": 200_000,
	"claude-3.5-haiku":  200_000,
	"claude-3-opus":     200_000,
	"claude-3-haiku":    200_000,
}

// DefaultContextLimit is used when the model name is empty or unknown.
const DefaultContextLimit = 1_048_576

// GetModelContextLimit returns the context limit for a model name.
// It supports fuzzy matching, so "gemini-2.5-pro-latest" matches
// "gemini-2.5-pro".
func GetModelContextLimit(modelName *string) int {
	if modelName == nil || *modelName == "" {
		return DefaultContextLimit
	}

	lowerModelName := strings.ToLower(*modelName)

	if limit, ok := modelContextLimits[lowerModelName]; ok {
		return limit
	}

	bestMatch := ""
	bestLimit := DefaultContextLimit

	for key, limit := range modelContextLimits {
		if strings.Contains(lowerModelName, key) && len(key) > len(bestMatch) {
			bestMatch = key
			bestLimit = limit
		}
	}

	return bestLimit
}
