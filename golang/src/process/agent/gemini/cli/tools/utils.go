/**
 * @license
 * Copyright 2025 Google LLC
 * SPDX-License-Identifier: Apache-2.0
 */

package tools

import (
	"fmt"
	"strings"
)

// This file mirrors src/process/agent/gemini/cli/tools/utils.ts.
//
// TODO(refactor-go): Replace the file-local placeholder types below with the
// direct Go mirrors of the corresponding @google/genai exports once they are
// available in this repository.

type GenerateContentResponse struct {
	Candidates []GenerateContentCandidate `json:"candidates,omitempty"`
}

type GenerateContentCandidate struct {
	Content *GenerateContentContent `json:"content,omitempty"`
}

type GenerateContentContent struct {
	Parts []GenerateContentPart `json:"parts,omitempty"`
}

type GenerateContentPart struct {
	Text *string `json:"text,omitempty"`
}

func getResponseText(response GenerateContentResponse) *string {
	if len(response.Candidates) == 0 || response.Candidates[0].Content == nil {
		return nil
	}

	parts := response.Candidates[0].Content.Parts
	if len(parts) == 0 {
		return nil
	}

	textSegments := make([]string, 0, len(parts))
	for _, part := range parts {
		if part.Text == nil {
			continue
		}
		textSegments = append(textSegments, *part.Text)
	}

	if len(textSegments) == 0 {
		return nil
	}

	result := strings.Join(textSegments, "")
	return &result
}

func getErrorMessage(err any) string {
	switch value := err.(type) {
	case error:
		return value.Error()
	case string:
		return value
	default:
		return fmt.Sprint(value)
	}
}
