/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package api

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"unicode"
)

// TODO(refactor-go): Replace the file-local abstractions below with the
// concrete Go mirrors of:
// - src/common/api/RotatingApiClient.ts
// - src/common/api/OpenAI2AnthropicConverter.ts
// - src/common/api/ApiKeyManager.ts
// - @anthropic-ai/sdk
// - @office-ai/aioncli-core AuthType.USE_ANTHROPIC
//
// This file intentionally preserves only the current module's control flow and
// dependency edges. The shared rotating base, key manager, converter, and SDK
// bindings must be wired by future files in this package instead of shimmed
// locally here.

const anthropicDefaultModel = "claude-sonnet-4-20250514"

// TODO(refactor-go): Replace this placeholder auth type with the mirrored Go
// enum from @office-ai/aioncli-core once it exists.
type anthropicAuthType string

const anthropicAuthTypeUseAnthropic anthropicAuthType = "USE_ANTHROPIC"

// AnthropicClientConfig mirrors src/common/api/AnthropicRotatingClient.ts.
type AnthropicClientConfig struct {
	Model   string
	BaseURL string
	Timeout int
}

// RotatingApiClientOptions mirrors src/common/api/RotatingApiClient.ts.
type RotatingApiClientOptions struct {
	MaxRetries int
	RetryDelay int
}

// RequestAbortSignal mirrors the `AbortSignal.aborted` check used by TS.
type RequestAbortSignal interface {
	Aborted() bool
}

// AnthropicChatCompletionOptions mirrors the optional request options passed to
// createChatCompletion().
type AnthropicChatCompletionOptions struct {
	Signal  RequestAbortSignal
	Timeout int
}

// OpenAIChatCompletionParams mirrors the minimal request shape used by this
// file and forwarded to OpenAI2AnthropicConverter.
type OpenAIChatCompletionParams struct {
	Model       string
	Messages    []OpenAIChatCompletionMessage
	MaxTokens   *int
	Temperature *float64
	TopP        *float64
	Stop        any
	Stream      *bool
	Tools       []OpenAIChatCompletionTool
	ToolChoice  any
}

type OpenAIChatCompletionMessage struct {
	Role    string
	Content any
}

type OpenAIChatCompletionTool struct {
	Type     string
	Function OpenAIChatCompletionToolFunction
}

type OpenAIChatCompletionToolFunction struct {
	Name        string
	Description string
	Parameters  any
}

// TODO(refactor-go): Move these placeholder aliases to
// OpenAI2AnthropicConverter.go once that file is ported.
type OpenAIChatCompletionResponse = any
type AnthropicMessageCreateParams = any
type AnthropicMessage = any

type anthropicRuntimeClientConfig struct {
	APIKey  string
	BaseURL string
	Timeout int
}

type anthropicConverterConfig struct {
	DefaultModel string
}

type anthropicRuntimeClient interface {
	MessagesCreate(request AnthropicMessageCreateParams) (AnthropicMessage, error)
}

type anthropicMessageConverter interface {
	ConvertRequest(params OpenAIChatCompletionParams) AnthropicMessageCreateParams
	ConvertResponse(response AnthropicMessage, requestedModel string) OpenAIChatCompletionResponse
}

type anthropicCurrentAPIKeySource interface {
	HasMultipleKeys() bool
	GetCurrentKey() string
	GetCurrentAPIKey() string
}

type anthropicRotatingBase interface {
	anthropicCurrentAPIKeySource
	ExecuteWithRetry(
		operation func(client anthropicRuntimeClient) (any, error),
	) (any, error)
	GetKeyStatus() any
}

type anthropicRotatingBaseConfig struct {
	APIKeys              string
	AuthType             anthropicAuthType
	CreateClient         func(apiKey string) (anthropicRuntimeClient, error)
	Options              RotatingApiClientOptions
	ResolveCurrentAPIKey func(source anthropicCurrentAPIKeySource) string
}

type anthropicRotatingClientRuntime interface {
	NewRotatingBase(config anthropicRotatingBaseConfig) anthropicRotatingBase
	NewConverter(config anthropicConverterConfig) anthropicMessageConverter
	NewClient(config anthropicRuntimeClientConfig) (anthropicRuntimeClient, error)
}

var (
	anthropicRotatingClientRuntimeMu sync.RWMutex
	anthropicRotatingClientRuntime   anthropicRotatingClientRuntime
)

// RegisterAnthropicRotatingClientRuntime wires the missing rotating-client,
// converter, key-manager, and SDK dependencies required by this file.
func RegisterAnthropicRotatingClientRuntime(runtime anthropicRotatingClientRuntime) {
	anthropicRotatingClientRuntimeMu.Lock()
	anthropicRotatingClientRuntime = runtime
	anthropicRotatingClientRuntimeMu.Unlock()
}

func currentAnthropicRotatingClientRuntime() anthropicRotatingClientRuntime {
	anthropicRotatingClientRuntimeMu.RLock()
	defer anthropicRotatingClientRuntimeMu.RUnlock()

	return anthropicRotatingClientRuntime
}

// AnthropicRotatingClient mirrors src/common/api/AnthropicRotatingClient.ts.
type AnthropicRotatingClient struct {
	config    AnthropicClientConfig
	converter anthropicMessageConverter
	base      anthropicRotatingBase
}

// NewAnthropicRotatingClient mirrors the TS constructor.
func NewAnthropicRotatingClient(
	apiKeys string,
	config AnthropicClientConfig,
	options RotatingApiClientOptions,
) *AnthropicRotatingClient {
	client := &AnthropicRotatingClient{
		config: config,
	}

	runtime := currentAnthropicRotatingClientRuntime()
	if runtime == nil {
		return client
	}

	client.converter = runtime.NewConverter(anthropicConverterConfig{
		DefaultModel: defaultAnthropicModelForConfig(config),
	})

	client.base = runtime.NewRotatingBase(anthropicRotatingBaseConfig{
		APIKeys:  apiKeys,
		AuthType: anthropicAuthTypeUseAnthropic,
		CreateClient: func(apiKey string) (anthropicRuntimeClient, error) {
			cleanedAPIKey := sanitizeAnthropicAPIKey(apiKey)

			clientConfig := anthropicRuntimeClientConfig{
				APIKey: cleanedAPIKey,
			}
			if config.BaseURL != "" {
				clientConfig.BaseURL = config.BaseURL
			}
			if config.Timeout != 0 {
				clientConfig.Timeout = config.Timeout
			}

			return runtime.NewClient(clientConfig)
		},
		Options:              options,
		ResolveCurrentAPIKey: resolveAnthropicCurrentAPIKey,
	})

	return client
}

func defaultAnthropicModelForConfig(config AnthropicClientConfig) string {
	if config.Model != "" {
		return config.Model
	}

	return anthropicDefaultModel
}

func sanitizeAnthropicAPIKey(apiKey string) string {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, apiKey)

	return strings.TrimSpace(cleaned)
}

func resolveAnthropicCurrentAPIKey(source anthropicCurrentAPIKeySource) string {
	if source == nil {
		return ""
	}

	if source.HasMultipleKeys() {
		// For Anthropic, try to get from environment first.
		if envAPIKey := os.Getenv("ANTHROPIC_API_KEY"); envAPIKey != "" {
			return envAPIKey
		}

		return source.GetCurrentKey()
	}

	// Use the base rotating-client method for the single-key case.
	return source.GetCurrentAPIKey()
}

func (client *AnthropicRotatingClient) getCurrentAPIKey() string {
	return resolveAnthropicCurrentAPIKey(client.base)
}

func (client *AnthropicRotatingClient) executeWithRetry(
	operation func(runtimeClient anthropicRuntimeClient) (any, error),
) (any, error) {
	if client.base == nil {
		return nil, fmt.Errorf(
			"TODO(refactor-go): wire RotatingApiClient runtime for %T",
			client,
		)
	}

	return client.base.ExecuteWithRetry(operation)
}

func (client *AnthropicRotatingClient) converterOrError() (anthropicMessageConverter, error) {
	if client.converter == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire OpenAI2AnthropicConverter runtime for AnthropicRotatingClient",
		)
	}

	return client.converter, nil
}

// HasMultipleKeys mirrors the shared rotating-client helper.
func (client *AnthropicRotatingClient) HasMultipleKeys() bool {
	if client.base == nil {
		return false
	}

	return client.base.HasMultipleKeys()
}

// GetKeyStatus mirrors the shared rotating-client helper.
func (client *AnthropicRotatingClient) GetKeyStatus() any {
	if client.base == nil {
		return nil
	}

	return client.base.GetKeyStatus()
}

// CreateChatCompletion mirrors createChatCompletion() in the TS source.
func (client *AnthropicRotatingClient) CreateChatCompletion(
	params OpenAIChatCompletionParams,
	options *AnthropicChatCompletionOptions,
) (OpenAIChatCompletionResponse, error) {
	if options != nil && options.Signal != nil && options.Signal.Aborted() {
		return nil, errors.New("Request was aborted")
	}

	converter, err := client.converterOrError()
	if err != nil {
		return nil, err
	}

	result, err := client.executeWithRetry(func(runtimeClient anthropicRuntimeClient) (any, error) {
		anthropicRequest := converter.ConvertRequest(params)

		anthropicResponse, createErr := runtimeClient.MessagesCreate(anthropicRequest)
		if createErr != nil {
			return nil, createErr
		}

		return converter.ConvertResponse(anthropicResponse, params.Model), nil
	})
	if err != nil {
		return nil, err
	}

	return result, nil
}

// CreateMessage mirrors the native createMessage() method in the TS source.
func (client *AnthropicRotatingClient) CreateMessage(
	request AnthropicMessageCreateParams,
) (AnthropicMessage, error) {
	result, err := client.executeWithRetry(func(runtimeClient anthropicRuntimeClient) (any, error) {
		return runtimeClient.MessagesCreate(request)
	})
	if err != nil {
		return nil, err
	}

	return result, nil
}
