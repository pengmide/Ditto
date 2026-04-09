/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package api

import (
	"fmt"
	"strings"
	"sync"

	config "ditto-golang/src/common/config"
	commonUtils "ditto-golang/src/common/utils"
)

// TODO(refactor-go): Replace the runtime abstractions below with the concrete
// Go mirrors of:
// - src/common/api/OpenAIRotatingClient.ts
// - src/common/api/GeminiRotatingClient.ts
// - src/common/api/AnthropicRotatingClient.ts
// - https-proxy-agent
//
// This file intentionally preserves only the current factory control flow and
// direct dependency edges. The provider-specific client constructors and proxy
// agent bindings must be wired from their dedicated Go files instead of being
// shimmed locally here.

const (
	clientFactoryAuthTypeUseOpenAI    = "USE_OPENAI"
	clientFactoryAuthTypeUseGemini    = "USE_GEMINI"
	clientFactoryAuthTypeUseVertexAI  = "USE_VERTEX_AI"
	clientFactoryAuthTypeUseAnthropic = "USE_ANTHROPIC"
)

var (
	clientFactoryDefaultMaxRetries = 3
	clientFactoryDefaultRetryDelay = 1000
)

// OpenAIClientConfig mirrors src/common/api/OpenAIRotatingClient.ts.
type OpenAIClientConfig struct {
	BaseURL        string            `json:"baseURL,omitempty"`
	Timeout        *int              `json:"timeout,omitempty"`
	DefaultHeaders map[string]string `json:"defaultHeaders,omitempty"`
	HTTPAgent      any               `json:"httpAgent,omitempty"`
}

// GeminiClientConfig mirrors src/common/api/GeminiRotatingClient.ts.
type GeminiClientConfig struct {
	Model          string         `json:"model,omitempty"`
	BaseURL        string         `json:"baseURL,omitempty"`
	RequestOptions map[string]any `json:"requestOptions,omitempty"`
}

// ClientOptions mirrors src/common/api/ClientFactory.ts ClientOptions.
type ClientOptions struct {
	Timeout         *int                      `json:"timeout,omitempty"`
	Proxy           *string                   `json:"proxy,omitempty"`
	BaseConfig      any                       `json:"baseConfig,omitempty"`
	RotatingOptions *RotatingApiClientOptions `json:"rotatingOptions,omitempty"`
}

// RotatingClient mirrors the TypeScript union return type.
type RotatingClient interface{}

// ClientFactoryRuntime wires the provider-specific client constructors and
// proxy-agent builder consumed by this factory.
type ClientFactoryRuntime interface {
	NewOpenAIRotatingClient(
		apiKeys string,
		config OpenAIClientConfig,
		options *RotatingApiClientOptions,
	) (RotatingClient, error)
	NewGeminiRotatingClient(
		apiKeys string,
		config GeminiClientConfig,
		options *RotatingApiClientOptions,
		authType any,
	) (RotatingClient, error)
	NewAnthropicRotatingClient(
		apiKeys string,
		config AnthropicClientConfig,
		options *RotatingApiClientOptions,
	) (RotatingClient, error)
	NewHTTPSProxyAgent(proxy string) (any, error)
}

// ClientFactory mirrors src/common/api/ClientFactory.ts.
type ClientFactory struct{}

var (
	clientFactoryRuntimeMu sync.RWMutex
	clientFactoryRuntime   ClientFactoryRuntime
)

// RegisterClientFactoryRuntime wires the external constructors used by this
// file without implementing them locally here.
func RegisterClientFactoryRuntime(runtime ClientFactoryRuntime) {
	clientFactoryRuntimeMu.Lock()
	clientFactoryRuntime = runtime
	clientFactoryRuntimeMu.Unlock()
}

func currentClientFactoryRuntime() ClientFactoryRuntime {
	clientFactoryRuntimeMu.RLock()
	defer clientFactoryRuntimeMu.RUnlock()

	return clientFactoryRuntime
}

// NormalizeNewAPIBaseURL mirrors normalizeNewApiBaseUrl() in the TS source.
func NormalizeNewAPIBaseURL(baseURL string, authType any) string {
	if baseURL == "" {
		return baseURL
	}

	rootURL := strings.TrimRight(baseURL, "/")
	rootURL = strings.TrimSuffix(rootURL, "/v1")
	rootURL = strings.TrimSuffix(rootURL, "/v1beta")

	switch clientFactoryAuthTypeString(authType) {
	case clientFactoryAuthTypeUseOpenAI:
		return rootURL + "/v1"
	case clientFactoryAuthTypeUseGemini, clientFactoryAuthTypeUseAnthropic:
		return rootURL
	default:
		return rootURL
	}
}

// CreateRotatingClient mirrors the TS static helper.
func CreateRotatingClient(
	provider config.TProviderWithModel,
	options ClientOptions,
) (RotatingClient, error) {
	return ClientFactory{}.CreateRotatingClient(provider, options)
}

// CreateRotatingClient mirrors ClientFactory.createRotatingClient().
func (ClientFactory) CreateRotatingClient(
	provider config.TProviderWithModel,
	options ClientOptions,
) (RotatingClient, error) {
	runtime := currentClientFactoryRuntime()
	if runtime == nil {
		return nil, fmt.Errorf(
			"TODO(refactor-go): wire common/api client constructors and proxy runtime for %T",
			provider,
		)
	}

	authType := commonUtils.GetProviderAuthType(commonUtils.ProviderAuthTypeInput{
		Platform:       provider.Platform,
		ModelProtocols: provider.ModelProtocols,
		UseModel:       provider.UseModel,
	})
	rotatingOptions := resolveClientFactoryRotatingOptions(options.RotatingOptions)

	baseURL := provider.BaseURL
	if commonUtils.IsNewAPIPlatform(provider.Platform) {
		baseURL = NormalizeNewAPIBaseURL(provider.BaseURL, authType)
	}

	switch clientFactoryAuthTypeString(authType) {
	case clientFactoryAuthTypeUseOpenAI:
		openAIConfig := OpenAIClientConfig{
			BaseURL:        baseURL,
			DefaultHeaders: clientFactoryDefaultHeaders(),
		}
		if options.Timeout != nil {
			openAIConfig.Timeout = options.Timeout
		}
		openAIConfig = mergeOpenAIClientConfig(openAIConfig, extractOpenAIClientConfig(options.BaseConfig))

		if options.Proxy != nil && *options.Proxy != "" {
			httpAgent, err := runtime.NewHTTPSProxyAgent(*options.Proxy)
			if err != nil {
				return nil, err
			}

			openAIConfig.HTTPAgent = httpAgent
		}

		return runtime.NewOpenAIRotatingClient(provider.APIKey, openAIConfig, rotatingOptions)

	case clientFactoryAuthTypeUseGemini:
		geminiConfig := GeminiClientConfig{
			Model:   provider.UseModel,
			BaseURL: baseURL,
		}
		geminiConfig = mergeGeminiClientConfig(geminiConfig, extractGeminiClientConfig(options.BaseConfig))

		return runtime.NewGeminiRotatingClient(provider.APIKey, geminiConfig, rotatingOptions, authType)

	case clientFactoryAuthTypeUseVertexAI:
		geminiConfig := GeminiClientConfig{
			Model: provider.UseModel,
		}
		geminiConfig = mergeGeminiClientConfig(geminiConfig, extractGeminiClientConfig(options.BaseConfig))

		return runtime.NewGeminiRotatingClient(provider.APIKey, geminiConfig, rotatingOptions, authType)

	case clientFactoryAuthTypeUseAnthropic:
		anthropicConfig := AnthropicClientConfig{
			Model:   provider.UseModel,
			BaseURL: baseURL,
		}
		if options.Timeout != nil {
			anthropicConfig.Timeout = *options.Timeout
		}
		anthropicConfig = mergeAnthropicClientConfig(
			anthropicConfig,
			extractAnthropicClientConfig(options.BaseConfig),
		)

		return runtime.NewAnthropicRotatingClient(provider.APIKey, anthropicConfig, rotatingOptions)

	default:
		openAIConfig := OpenAIClientConfig{
			BaseURL:        baseURL,
			DefaultHeaders: clientFactoryDefaultHeaders(),
		}
		if options.Timeout != nil {
			openAIConfig.Timeout = options.Timeout
		}
		openAIConfig = mergeOpenAIClientConfig(openAIConfig, extractOpenAIClientConfig(options.BaseConfig))

		if options.Proxy != nil && *options.Proxy != "" {
			httpAgent, err := runtime.NewHTTPSProxyAgent(*options.Proxy)
			if err != nil {
				return nil, err
			}

			openAIConfig.HTTPAgent = httpAgent
		}

		return runtime.NewOpenAIRotatingClient(provider.APIKey, openAIConfig, rotatingOptions)
	}
}

func clientFactoryAuthTypeString(authType any) string {
	return fmt.Sprint(authType)
}

func resolveClientFactoryRotatingOptions(options *RotatingApiClientOptions) *RotatingApiClientOptions {
	if options != nil {
		return options
	}

	return &RotatingApiClientOptions{
		MaxRetries: &clientFactoryDefaultMaxRetries,
		RetryDelay: &clientFactoryDefaultRetryDelay,
	}
}

func clientFactoryDefaultHeaders() map[string]string {
	return map[string]string{
		"HTTP-Referer": "https://aionui.com",
		"X-Title":      "AionUi",
	}
}

func cloneStringMap(input map[string]string) map[string]string {
	if input == nil {
		return nil
	}

	cloned := make(map[string]string, len(input))
	for key, value := range input {
		cloned[key] = value
	}

	return cloned
}

func cloneAnyMap(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}

	cloned := make(map[string]any, len(input))
	for key, value := range input {
		cloned[key] = value
	}

	return cloned
}

func extractOpenAIClientConfig(baseConfig any) OpenAIClientConfig {
	switch typed := baseConfig.(type) {
	case OpenAIClientConfig:
		return typed
	case *OpenAIClientConfig:
		if typed != nil {
			return *typed
		}
	}

	return OpenAIClientConfig{}
}

func mergeOpenAIClientConfig(base OpenAIClientConfig, override OpenAIClientConfig) OpenAIClientConfig {
	if override.BaseURL != "" {
		base.BaseURL = override.BaseURL
	}
	if override.Timeout != nil {
		base.Timeout = override.Timeout
	}
	if override.DefaultHeaders != nil {
		base.DefaultHeaders = cloneStringMap(override.DefaultHeaders)
	}
	if override.HTTPAgent != nil {
		base.HTTPAgent = override.HTTPAgent
	}

	return base
}

func extractGeminiClientConfig(baseConfig any) GeminiClientConfig {
	switch typed := baseConfig.(type) {
	case GeminiClientConfig:
		return typed
	case *GeminiClientConfig:
		if typed != nil {
			return *typed
		}
	}

	return GeminiClientConfig{}
}

func mergeGeminiClientConfig(base GeminiClientConfig, override GeminiClientConfig) GeminiClientConfig {
	if override.Model != "" {
		base.Model = override.Model
	}
	if override.BaseURL != "" {
		base.BaseURL = override.BaseURL
	}
	if override.RequestOptions != nil {
		base.RequestOptions = cloneAnyMap(override.RequestOptions)
	}

	return base
}

func extractAnthropicClientConfig(baseConfig any) AnthropicClientConfig {
	switch typed := baseConfig.(type) {
	case AnthropicClientConfig:
		return typed
	case *AnthropicClientConfig:
		if typed != nil {
			return *typed
		}
	}

	return AnthropicClientConfig{}
}

func mergeAnthropicClientConfig(base AnthropicClientConfig, override AnthropicClientConfig) AnthropicClientConfig {
	if override.Model != "" {
		base.Model = override.Model
	}
	if override.BaseURL != "" {
		base.BaseURL = override.BaseURL
	}
	if override.Timeout != 0 {
		base.Timeout = override.Timeout
	}

	return base
}
