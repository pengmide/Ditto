/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package aionrs

import (
	"net/url"
	"strconv"
	"strings"
)

type AionrsProvider string

const (
	AionrsProviderAnthropic AionrsProvider = "anthropic"
	AionrsProviderOpenAI    AionrsProvider = "openai"
	AionrsProviderBedrock   AionrsProvider = "bedrock"
	AionrsProviderVertex    AionrsProvider = "vertex"
)

type AionrsBedrockConfig struct {
	Region          string `json:"region,omitempty"`
	AuthMethod      string `json:"authMethod,omitempty"`
	AccessKeyID     string `json:"accessKeyId,omitempty"`
	SecretAccessKey string `json:"secretAccessKey,omitempty"`
	Profile         string `json:"profile,omitempty"`
}

type AionrsSpawnModel struct {
	Platform      string               `json:"platform"`
	BaseURL       string               `json:"baseUrl,omitempty"`
	APIKey        string               `json:"apiKey,omitempty"`
	UseModel      string               `json:"useModel"`
	BedrockConfig *AionrsBedrockConfig `json:"bedrockConfig,omitempty"`
}

type BuildSpawnOptions struct {
	Workspace    string  `json:"workspace"`
	MaxTokens    *int    `json:"maxTokens,omitempty"`
	MaxTurns     *int    `json:"maxTurns,omitempty"`
	SystemPrompt *string `json:"systemPrompt,omitempty"`
	AutoApprove  *bool   `json:"autoApprove,omitempty"`
	SessionID    *string `json:"sessionId,omitempty"`
	Resume       *string `json:"resume,omitempty"`
}

type AionrsSpawnConfig struct {
	Args          []string          `json:"args"`
	Env           map[string]string `json:"env"`
	ProjectConfig string            `json:"projectConfig"`
}

const GEMINI_OPENAI_COMPAT_PATH = "/v1beta/openai"

// mapProvider mirrors mapProvider() from TypeScript.
func mapProvider(model AionrsSpawnModel) AionrsProvider {
	mapping := map[string]AionrsProvider{
		"anthropic":        AionrsProviderAnthropic,
		"bedrock":          AionrsProviderBedrock,
		"gemini-vertex-ai": AionrsProviderVertex,
		"gemini":           AionrsProviderOpenAI,
		"custom":           AionrsProviderOpenAI,
		"new-api":          AionrsProviderOpenAI,
	}

	if provider, ok := mapping[model.Platform]; ok {
		return provider
	}

	return AionrsProviderOpenAI
}

func resolveOpenAIBaseURL(model AionrsSpawnModel) string {
	if model.Platform == "gemini" {
		raw := trimTrailingSlashes(model.BaseURL)
		if raw == "" {
			raw = "https://generativelanguage.googleapis.com"
		}

		if strings.HasSuffix(raw, GEMINI_OPENAI_COMPAT_PATH) {
			return raw
		}

		return raw + GEMINI_OPENAI_COMPAT_PATH
	}

	return model.BaseURL
}

func stripTrailingV1(rawURL string) string {
	trimmed := trimTrailingSlashes(rawURL)
	if strings.HasSuffix(trimmed, "/v1") {
		return strings.TrimSuffix(trimmed, "/v1")
	}

	return trimmed
}

// BuildSpawnConfig mirrors buildSpawnConfig() from TypeScript.
func BuildSpawnConfig(model AionrsSpawnModel, options BuildSpawnOptions) AionrsSpawnConfig {
	provider := mapProvider(model)
	env := map[string]string{}
	args := []string{"--json-stream", "--provider", string(provider), "--model", model.UseModel}

	if options.MaxTokens != nil {
		args = append(args, "--max-tokens", intToString(*options.MaxTokens))
	}
	if options.MaxTurns != nil {
		args = append(args, "--max-turns", intToString(*options.MaxTurns))
	}
	if options.SystemPrompt != nil && *options.SystemPrompt != "" {
		args = append(args, "--system-prompt", *options.SystemPrompt)
	}
	if options.AutoApprove != nil && *options.AutoApprove {
		args = append(args, "--auto-approve")
	}

	if options.Resume != nil && *options.Resume != "" {
		args = append(args, "--resume", *options.Resume)
	} else if options.SessionID != nil && *options.SessionID != "" {
		args = append(args, "--session-id", *options.SessionID)
	}

	switch provider {
	case AionrsProviderAnthropic:
		if model.APIKey != "" {
			env["ANTHROPIC_API_KEY"] = model.APIKey
		}
		if model.BaseURL != "" {
			args = append(args, "--base-url", stripTrailingV1(model.BaseURL))
		}

	case AionrsProviderOpenAI:
		if model.APIKey != "" {
			env["OPENAI_API_KEY"] = model.APIKey
		}
		baseURL := resolveOpenAIBaseURL(model)
		if baseURL != "" {
			args = append(args, "--base-url", stripTrailingV1(baseURL))
		}

	case AionrsProviderBedrock:
		if model.BedrockConfig != nil {
			if model.BedrockConfig.Region != "" {
				env["AWS_REGION"] = model.BedrockConfig.Region
			}
			if model.BedrockConfig.AuthMethod == "accessKey" {
				if model.BedrockConfig.AccessKeyID != "" {
					env["AWS_ACCESS_KEY_ID"] = model.BedrockConfig.AccessKeyID
				}
				if model.BedrockConfig.SecretAccessKey != "" {
					env["AWS_SECRET_ACCESS_KEY"] = model.BedrockConfig.SecretAccessKey
				}
			} else if model.BedrockConfig.AuthMethod == "profile" && model.BedrockConfig.Profile != "" {
				env["AWS_PROFILE"] = model.BedrockConfig.Profile
			}
		}

	case AionrsProviderVertex:
		// Vertex uses service account or ADC — no explicit env vars needed.
	}

	projectConfig := buildProjectConfig(model, provider)

	return AionrsSpawnConfig{
		Args:          args,
		Env:           env,
		ProjectConfig: projectConfig,
	}
}

func buildProjectConfig(model AionrsSpawnModel, provider AionrsProvider) string {
	if provider != AionrsProviderOpenAI {
		return ""
	}

	overrides := []string{}

	if model.Platform == "gemini" {
		overrides = append(overrides, `api_path = "/chat/completions"`)
	}

	if model.BaseURL != "" && isOpenAIHost(model.BaseURL) {
		overrides = append(overrides, `max_tokens_field = "max_completion_tokens"`)
	}

	if len(overrides) == 0 {
		return ""
	}

	lines := append([]string{"[providers.openai.compat]"}, overrides...)
	lines = append(lines, "")
	return strings.Join(lines, "\n")
}

func isOpenAIHost(urlString string) bool {
	parsed, err := url.Parse(urlString)
	if err != nil {
		return false
	}

	return parsed.Hostname() == "api.openai.com"
}

func trimTrailingSlashes(value string) string {
	return strings.TrimRight(value, "/")
}

func intToString(value int) string {
	return strconv.Itoa(value)
}
