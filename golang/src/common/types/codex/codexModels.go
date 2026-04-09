/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package codex

// This file mirrors src/common/types/codex/codexModels.ts.

type CodexModelOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// Default Codex model list maintained by AionUi.
// These are known models that Codex CLI supports.
// Validation is done by Codex CLI itself — AionUi only passes the model name.
//
// The first entry is used as the default when the user hasn't made a selection.
var DEFAULT_CODEX_MODELS = []CodexModelOption{
	{ID: "gpt-5.3-codex", Label: "gpt-5.3-codex", Description: "Latest frontier agentic coding model"},
	{ID: "gpt-5.4", Label: "gpt-5.4", Description: "Latest frontier agentic coding model"},
	{ID: "gpt-5.2-codex", Label: "gpt-5.2-codex", Description: "Frontier agentic coding model"},
	{
		ID:          "gpt-5.1-codex-max",
		Label:       "gpt-5.1-codex-max",
		Description: "Codex-optimized flagship for deep and fast reasoning",
	},
	{
		ID:          "gpt-5.2",
		Label:       "gpt-5.2",
		Description: "Latest frontier model with improvements across knowledge, reasoning and coding",
	},
	{
		ID:          "gpt-5.1-codex-mini",
		Label:       "gpt-5.1-codex-mini",
		Description: "Optimized for codex. Cheaper, faster, but less capable",
	},
}

// The default model ID (first entry in the list).
var DEFAULT_CODEX_MODEL_ID = DEFAULT_CODEX_MODELS[0].ID
