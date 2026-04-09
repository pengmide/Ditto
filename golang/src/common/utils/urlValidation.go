/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import "net/url"

// APIProviderHostGroup mirrors single-host provider groups such as OpenAI and
// Anthropic.
type APIProviderHostGroup struct {
	API string
}

// GoogleAPIProviderHostGroup mirrors the Google host configuration object.
type GoogleAPIProviderHostGroup struct {
	Gemini   string
	VertexAI string
}

// APIHostConfig mirrors the top-level API host configuration object.
type APIHostConfig struct {
	Google    GoogleAPIProviderHostGroup
	OpenAI    APIProviderHostGroup
	Anthropic APIProviderHostGroup
}

// APIHostConfigValue centralizes official API hostnames for supported
// providers.
var APIHostConfigValue = APIHostConfig{
	Google: GoogleAPIProviderHostGroup{
		Gemini:   "generativelanguage.googleapis.com",
		VertexAI: "aiplatform.googleapis.com",
	},
	OpenAI: APIProviderHostGroup{
		API: "api.openai.com",
	},
	Anthropic: APIProviderHostGroup{
		API: "api.anthropic.com",
	},
}

// GoogleAPIHosts is the whitelist of official Google API hosts derived from
// APIHostConfigValue.
var GoogleAPIHosts = []string{
	APIHostConfigValue.Google.Gemini,
	APIHostConfigValue.Google.VertexAI,
}

var openAIAPIHosts = []string{
	APIHostConfigValue.OpenAI.API,
}

var anthropicAPIHosts = []string{
	APIHostConfigValue.Anthropic.API,
}

// IsOfficialHost safely validates whether the URL uses an allowed official
// hostname.
func IsOfficialHost(urlString string, allowedHosts []string) bool {
	parsedURL, err := url.Parse(urlString)
	if err != nil || parsedURL.Host == "" {
		return false
	}

	hostname := parsedURL.Hostname()
	for _, allowedHost := range allowedHosts {
		if hostname == allowedHost {
			return true
		}
	}

	return false
}

// IsGoogleApisHost safely validates whether the URL is a Google APIs host.
// It uses URL parsing rather than string contains checks to avoid malicious URL
// bypasses.
func IsGoogleApisHost(urlString string) bool {
	return IsOfficialHost(urlString, GoogleAPIHosts)
}

// IsOpenAIHost validates whether the URL is an official OpenAI host.
func IsOpenAIHost(urlString string) bool {
	return IsOfficialHost(urlString, openAIAPIHosts)
}

// IsAnthropicHost validates whether the URL is an official Anthropic host.
func IsAnthropicHost(urlString string) bool {
	return IsOfficialHost(urlString, anthropicAPIHosts)
}
