/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import "strings"

// AuthType mirrors @office-ai/aioncli-core.AuthType for the subset used by the
// current Go ports.
type AuthType string

const (
	AuthTypeLoginWithGoogle AuthType = "LOGIN_WITH_GOOGLE"
	AuthTypeUseVertexAI     AuthType = "USE_VERTEX_AI"
	AuthTypeUseGemini       AuthType = "USE_GEMINI"
	AuthTypeUseAnthropic    AuthType = "USE_ANTHROPIC"
	AuthTypeUseBedrock      AuthType = "USE_BEDROCK"
	AuthTypeUseOpenAI       AuthType = "USE_OPENAI"
)

// ProviderAuthTypeInput mirrors the anonymous provider object accepted by
// src/common/utils/platformAuthType.ts getProviderAuthType().
type ProviderAuthTypeInput struct {
	Platform       string
	AuthType       *AuthType
	ModelProtocols map[string]string
	UseModel       string
}

// GetAuthTypeFromPlatform mirrors
// src/common/utils/platformAuthType.ts getAuthTypeFromPlatform().
func GetAuthTypeFromPlatform(platform string) AuthType {
	platformLower := strings.ToLower(platform)

	// Gemini-related platforms.
	if strings.Contains(platformLower, "gemini-with-google-auth") {
		return AuthTypeLoginWithGoogle
	}
	if strings.Contains(platformLower, "gemini-vertex-ai") || strings.Contains(platformLower, "vertex-ai") {
		return AuthTypeUseVertexAI
	}
	if strings.Contains(platformLower, "gemini") || strings.Contains(platformLower, "google") {
		return AuthTypeUseGemini
	}

	// Anthropic/Claude-related platforms.
	if strings.Contains(platformLower, "anthropic") || strings.Contains(platformLower, "claude") {
		return AuthTypeUseAnthropic
	}

	// AWS Bedrock platform.
	if strings.Contains(platformLower, "bedrock") {
		return AuthTypeUseBedrock
	}

	// New API gateway defaults to OpenAI compatible. Per-model protocol
	// overrides are handled by GetProviderAuthType.
	return AuthTypeUseOpenAI
}

// GetProviderAuthType mirrors
// src/common/utils/platformAuthType.ts getProviderAuthType().
func GetProviderAuthType(provider ProviderAuthTypeInput) AuthType {
	// If authType is explicitly set, use it directly.
	if provider.AuthType != nil {
		return *provider.AuthType
	}

	// new-api platform: look up per-model protocol override.
	if IsNewAPIPlatform(provider.Platform) && provider.UseModel != "" && provider.ModelProtocols != nil {
		protocol, ok := provider.ModelProtocols[provider.UseModel]
		if ok && protocol != "" {
			return GetAuthTypeFromPlatform(protocol)
		}
	}

	// Otherwise infer from platform.
	return GetAuthTypeFromPlatform(provider.Platform)
}
