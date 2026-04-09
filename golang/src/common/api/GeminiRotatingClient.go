/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package api

import (
	"errors"
	"os"
	"strings"
	"sync"
	"unicode"

	commonUtils "ditto-golang/src/common/utils"
)

// TODO(refactor-go): Replace the file-local runtime interfaces below with the
// concrete Go mirrors of:
// - src/common/api/OpenAI2GeminiConverter.ts
// - @google/genai
// - @office-ai/aioncli-core AuthType.USE_GEMINI / USE_VERTEX_AI
//
// This file intentionally keeps only the current module's control flow and
// direct dependency edges. The shared rotating base is reused from
// RotatingApiClient.go; the Gemini SDK and converter are left as direct runtime
// dependencies instead of being shimmed locally.

const geminiDefaultModel = "gemini-1.5-flash"

// GeminiClientConfig mirrors src/common/api/GeminiRotatingClient.ts.
type GeminiClientConfig struct {
	Model          string         `json:"model,omitempty"`
	BaseURL        string         `json:"baseURL,omitempty"`
	RequestOptions map[string]any `json:"requestOptions,omitempty"`
}

// GeminiChatCompletionOptions mirrors the optional request options passed to
// createChatCompletion().
type GeminiChatCompletionOptions struct {
	Signal  RequestAbortSignal `json:"signal,omitempty"`
	Timeout int                `json:"timeout,omitempty"`
}

type geminiRuntimeClientConfig struct {
	APIKey   *string
	VertexAI bool
	BaseURL  string
}

type geminiConverterConfig struct {
	DefaultModel string
}

type geminiRuntimeModels interface {
	GenerateContent(request any) (any, error)
}

type geminiRuntimeClient interface {
	Models() geminiRuntimeModels
}

type geminiMessageConverter interface {
	ConvertRequest(params OpenAIChatCompletionParams) any
	ConvertResponse(response any, requestedModel string) OpenAIChatCompletionResponse
}

type geminiRotatingClientRuntime interface {
	NewClient(config geminiRuntimeClientConfig) (geminiRuntimeClient, error)
	NewConverter(config geminiConverterConfig) geminiMessageConverter
}

var (
	geminiRotatingClientRuntimeMu sync.RWMutex
	geminiRotatingClientRuntime   geminiRotatingClientRuntime
)

// RegisterGeminiRotatingClientRuntime wires the missing Gemini SDK and
// converter dependencies required by this file.
func RegisterGeminiRotatingClientRuntime(runtime geminiRotatingClientRuntime) {
	geminiRotatingClientRuntimeMu.Lock()
	geminiRotatingClientRuntime = runtime
	geminiRotatingClientRuntimeMu.Unlock()
}

func currentGeminiRotatingClientRuntime() geminiRotatingClientRuntime {
	geminiRotatingClientRuntimeMu.RLock()
	defer geminiRotatingClientRuntimeMu.RUnlock()

	return geminiRotatingClientRuntime
}

// GeminiRotatingClient mirrors src/common/api/GeminiRotatingClient.ts.
type GeminiRotatingClient struct {
	config    GeminiClientConfig
	converter geminiMessageConverter
	base      *RotatingApiClient[geminiRuntimeClient]
	initErr   error
}

// NewGeminiRotatingClient mirrors the TS constructor.
func NewGeminiRotatingClient(
	apiKeys string,
	config GeminiClientConfig,
	options RotatingApiClientOptions,
	authType commonUtils.AuthType,
) *GeminiRotatingClient {
	client := &GeminiRotatingClient{
		config: config,
	}

	resolvedAuthType := resolveGeminiAuthType(authType)
	runtime := currentGeminiRotatingClientRuntime()
	if runtime == nil {
		return client
	}

	client.converter = runtime.NewConverter(geminiConverterConfig{
		DefaultModel: defaultGeminiModelForConfig(config),
	})

	base, err := newRotatingApiClient[geminiRuntimeClient](
		apiKeys,
		resolvedAuthType,
		func(apiKey string) (geminiRuntimeClient, error) {
			cleanedAPIKey := sanitizeGeminiAPIKey(apiKey)

			clientConfig := geminiRuntimeClientConfig{
				VertexAI: resolvedAuthType == commonUtils.AuthTypeUseVertexAI,
			}
			if cleanedAPIKey != "" {
				clientConfig.APIKey = &cleanedAPIKey
			}
			if config.BaseURL != "" {
				clientConfig.BaseURL = config.BaseURL
			}

			return runtime.NewClient(clientConfig)
		},
		&options,
		&rotatingApiClientHooks[geminiRuntimeClient]{
			getCurrentAPIKey: resolveGeminiCurrentAPIKey,
		},
	)
	if err != nil {
		client.initErr = err
		return client
	}

	client.base = base
	return client
}

func resolveGeminiAuthType(authType commonUtils.AuthType) commonUtils.AuthType {
	if authType == "" {
		return commonUtils.AuthTypeUseGemini
	}

	return authType
}

func defaultGeminiModelForConfig(config GeminiClientConfig) string {
	if config.Model != "" {
		return config.Model
	}

	return geminiDefaultModel
}

func sanitizeGeminiAPIKey(apiKey string) string {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, apiKey)

	return strings.TrimSpace(cleaned)
}

func resolveGeminiCurrentAPIKey(base *RotatingApiClient[geminiRuntimeClient]) string {
	if base == nil {
		return ""
	}

	if base.apiKeyManager != nil && base.apiKeyManager.HasMultipleKeys() {
		// For Gemini, try to get from environment first.
		if envAPIKey := os.Getenv("GEMINI_API_KEY"); envAPIKey != "" {
			return envAPIKey
		}

		return base.apiKeyManager.GetCurrentKey()
	}

	// Use the base rotating-client method for the single-key case.
	return base.getCurrentAPIKeyBase()
}

func (client *GeminiRotatingClient) getCurrentAPIKey() string {
	return resolveGeminiCurrentAPIKey(client.base)
}

func (client *GeminiRotatingClient) baseOrError() (*RotatingApiClient[geminiRuntimeClient], error) {
	if client == nil {
		return nil, errors.New("GeminiRotatingClient is nil")
	}

	if client.initErr != nil {
		return nil, client.initErr
	}

	if client.base == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire Gemini rotating client runtime for GeminiRotatingClient",
		)
	}

	return client.base, nil
}

func (client *GeminiRotatingClient) converterOrError() (geminiMessageConverter, error) {
	if client.converter == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire OpenAI2GeminiConverter runtime for GeminiRotatingClient",
		)
	}

	return client.converter, nil
}

func geminiModelsOrError(runtimeClient geminiRuntimeClient) (geminiRuntimeModels, error) {
	if runtimeClient == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire @google/genai runtime client for GeminiRotatingClient",
		)
	}

	models := runtimeClient.Models()
	if models == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire @google/genai models runtime for GeminiRotatingClient",
		)
	}

	return models, nil
}

// HasMultipleKeys mirrors the shared rotating-client helper.
func (client *GeminiRotatingClient) HasMultipleKeys() bool {
	if client == nil || client.base == nil {
		return false
	}

	return client.base.HasMultipleKeys()
}

// GetKeyStatus mirrors the shared rotating-client helper.
func (client *GeminiRotatingClient) GetKeyStatus() any {
	if client == nil || client.base == nil {
		return nil
	}

	return client.base.GetKeyStatus()
}

// GenerateContent mirrors generateContent() in the TS source.
func (client *GeminiRotatingClient) GenerateContent(
	prompt string,
	config map[string]any,
) (any, error) {
	base, err := client.baseOrError()
	if err != nil {
		return nil, err
	}

	request := map[string]any{
		"model": defaultGeminiModelForConfig(client.config),
		"contents": []map[string]any{
			{
				"role": "user",
				"parts": []map[string]any{
					{"text": prompt},
				},
			},
		},
	}

	for key, value := range config {
		request[key] = value
	}

	return executeWithRetry(base, func(runtimeClient geminiRuntimeClient) (any, error) {
		models, modelsErr := geminiModelsOrError(runtimeClient)
		if modelsErr != nil {
			return nil, modelsErr
		}

		return models.GenerateContent(request)
	})
}

// CreateChatCompletion mirrors createChatCompletion() in the TS source.
func (client *GeminiRotatingClient) CreateChatCompletion(
	params OpenAIChatCompletionParams,
	options *GeminiChatCompletionOptions,
) (OpenAIChatCompletionResponse, error) {
	if options != nil && options.Signal != nil && options.Signal.Aborted() {
		return nil, errors.New("Request was aborted")
	}

	base, err := client.baseOrError()
	if err != nil {
		return nil, err
	}

	converter, err := client.converterOrError()
	if err != nil {
		return nil, err
	}

	return executeWithRetry(base, func(runtimeClient geminiRuntimeClient) (OpenAIChatCompletionResponse, error) {
		models, modelsErr := geminiModelsOrError(runtimeClient)
		if modelsErr != nil {
			return nil, modelsErr
		}

		geminiRequest := converter.ConvertRequest(params)

		geminiResponse, generateErr := models.GenerateContent(geminiRequest)
		if generateErr != nil {
			return nil, generateErr
		}

		return converter.ConvertResponse(geminiResponse, params.Model), nil
	})
}
