/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import (
	"regexp"
	"strings"
)

var (
	thinkTagPattern                = regexp.MustCompile(`(?i)<\s*\/?\s*think(?:ing)?\s*>`)
	completeThinkBlockPattern      = regexp.MustCompile(`(?is)<\s*think\s*>(.*?)<\s*\/\s*think\s*>`)
	completeThinkingBlockPattern   = regexp.MustCompile(`(?is)<\s*thinking\s*>(.*?)<\s*\/\s*thinking\s*>`)
	leadingOrphanThinkClosePattern = regexp.MustCompile(`(?is)^.*?<\s*\/\s*think(?:ing)?\s*>`)
	remainingThinkCloseTagPattern  = regexp.MustCompile(`(?i)<\s*\/\s*think(?:ing)?\s*>`)
	remainingThinkOpenTagPattern   = regexp.MustCompile(`(?i)<\s*think(?:ing)?\s*>`)
	collapseNewlinesPattern        = regexp.MustCompile(`\n{3,}`)
	orphanThinkContentPattern      = regexp.MustCompile(`(?is)^([\s\S]*?)<\s*\/\s*think(?:ing)?\s*>`)
	strictThinkBlockPattern        = regexp.MustCompile(`(?is)<think>(.*?)<\/think>`)
	strictThinkingBlockPattern     = regexp.MustCompile(`(?is)<thinking>(.*?)<\/thinking>`)
)

// ExtractAndStripThinkTagsResult contains extracted thinking text and cleaned content.
type ExtractAndStripThinkTagsResult struct {
	Thinking string `json:"thinking"`
	Content  string `json:"content"`
}

// HasThinkTags reports whether the content contains think tags.
func HasThinkTags(content string) bool {
	if content == "" {
		return false
	}

	return thinkTagPattern.MatchString(content)
}

// StripThinkTags removes think tags and their content from the provided text.
func StripThinkTags(content string) string {
	if content == "" {
		return content
	}

	if !HasThinkTags(content) {
		return content
	}

	stripped := completeThinkBlockPattern.ReplaceAllString(content, "")
	stripped = completeThinkingBlockPattern.ReplaceAllString(stripped, "")
	stripped = leadingOrphanThinkClosePattern.ReplaceAllString(stripped, "")
	stripped = remainingThinkCloseTagPattern.ReplaceAllString(stripped, "")
	stripped = remainingThinkOpenTagPattern.ReplaceAllString(stripped, "")
	stripped = collapseNewlinesPattern.ReplaceAllString(stripped, "\n\n")

	return stripped
}

// ExtractAndStripThinkTags returns extracted thinking text and cleaned content.
func ExtractAndStripThinkTags(content string) ExtractAndStripThinkTagsResult {
	if content == "" {
		return ExtractAndStripThinkTagsResult{
			Thinking: "",
			Content:  "",
		}
	}

	thinkingParts := make([]string, 0)

	for _, match := range completeThinkBlockPattern.FindAllStringSubmatch(content, -1) {
		if len(match) < 2 {
			continue
		}

		part := strings.TrimSpace(match[1])
		if part != "" {
			thinkingParts = append(thinkingParts, part)
		}
	}

	for _, match := range completeThinkingBlockPattern.FindAllStringSubmatch(content, -1) {
		if len(match) < 2 {
			continue
		}

		part := strings.TrimSpace(match[1])
		if part != "" {
			thinkingParts = append(thinkingParts, part)
		}
	}

	if len(thinkingParts) == 0 {
		orphanMatch := orphanThinkContentPattern.FindStringSubmatch(content)
		if len(orphanMatch) >= 2 {
			part := strings.TrimSpace(orphanMatch[1])
			if part != "" {
				thinkingParts = append(thinkingParts, part)
			}
		}
	}

	return ExtractAndStripThinkTagsResult{
		Thinking: strings.Join(thinkingParts, "\n\n"),
		Content:  StripThinkTags(content),
	}
}

// ExtractThinkContent returns the content contained in complete think blocks.
func ExtractThinkContent(content string) []string {
	if content == "" {
		return []string{}
	}

	results := make([]string, 0)

	for _, match := range strictThinkBlockPattern.FindAllStringSubmatch(content, -1) {
		if len(match) < 2 {
			continue
		}

		thinkContent := strings.TrimSpace(match[1])
		if thinkContent != "" {
			results = append(results, thinkContent)
		}
	}

	for _, match := range strictThinkingBlockPattern.FindAllStringSubmatch(content, -1) {
		if len(match) < 2 {
			continue
		}

		thinkContent := strings.TrimSpace(match[1])
		if thinkContent != "" {
			results = append(results, thinkContent)
		}
	}

	return results
}
