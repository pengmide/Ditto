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
// - openai
// - @office-ai/aioncli-core AuthType.USE_OPENAI
//
// This file intentionally keeps only the current module's control flow and
// direct dependency edges. The shared rotating base is reused from
// RotatingApiClient.go; the OpenAI SDK binding is left as a direct runtime
// dependency instead of being shimmed locally.

type openAIRuntimeClientConfig struct {
	BaseURL        string
	APIKey         string
	DefaultHeaders map[string]string
	HTTPAgent      any
}

type openAIRuntimeChatCompletions interface {
	Create(params any, options any) (any, error)
}

type openAIRuntimeChat interface {
	Completions() openAIRuntimeChatCompletions
}

type openAIRuntimeImages interface {
	Generate(params any, options any) (any, error)
}

type openAIRuntimeEmbeddings interface {
	Create(params any, options any) (any, error)
}

type openAIRuntimeClient interface {
	Chat() openAIRuntimeChat
	Images() openAIRuntimeImages
	Embeddings() openAIRuntimeEmbeddings
}

type openAIRotatingClientRuntime interface {
	NewClient(config openAIRuntimeClientConfig) (openAIRuntimeClient, error)
}

var (
	openAIRotatingClientRuntimeMu    sync.RWMutex
	openAIRotatingClientRuntimeValue openAIRotatingClientRuntime
)

// RegisterOpenAIRotatingClientRuntime wires the missing OpenAI SDK dependency
// required by this file.
func RegisterOpenAIRotatingClientRuntime(runtime openAIRotatingClientRuntime) {
	openAIRotatingClientRuntimeMu.Lock()
	openAIRotatingClientRuntimeValue = runtime
	openAIRotatingClientRuntimeMu.Unlock()
}

func currentOpenAIRotatingClientRuntime() openAIRotatingClientRuntime {
	openAIRotatingClientRuntimeMu.RLock()
	defer openAIRotatingClientRuntimeMu.RUnlock()

	return openAIRotatingClientRuntimeValue
}

// OpenAIRotatingClient mirrors src/common/api/OpenAIRotatingClient.ts.
type OpenAIRotatingClient struct {
	baseConfig OpenAIClientConfig
	base       *RotatingApiClient[openAIRuntimeClient]
	initErr    error
}

// NewOpenAIRotatingClient mirrors the TS constructor.
func NewOpenAIRotatingClient(
	apiKeys string,
	config OpenAIClientConfig,
	options RotatingApiClientOptions,
) *OpenAIRotatingClient {
	client := &OpenAIRotatingClient{
		baseConfig: config,
	}

	runtime := currentOpenAIRotatingClientRuntime()
	if runtime == nil {
		return client
	}

	base, err := newRotatingApiClient[openAIRuntimeClient](
		apiKeys,
		commonUtils.AuthTypeUseOpenAI,
		func(apiKey string) (openAIRuntimeClient, error) {
			cleanedAPIKey := sanitizeOpenAIAPIKey(apiKey)
			clientConfig := openAIRuntimeClientConfig{
				BaseURL:        config.BaseURL,
				APIKey:         cleanedAPIKey,
				DefaultHeaders: config.DefaultHeaders,
			}

			if config.HTTPAgent != nil {
				clientConfig.HTTPAgent = config.HTTPAgent
			}

			return runtime.NewClient(clientConfig)
		},
		&options,
		&rotatingApiClientHooks[openAIRuntimeClient]{
			getCurrentAPIKey: resolveOpenAICurrentAPIKey,
		},
	)
	if err != nil {
		client.initErr = err
		return client
	}

	client.base = base
	return client
}

func sanitizeOpenAIAPIKey(apiKey string) string {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}

		return r
	}, apiKey)

	return strings.TrimSpace(cleaned)
}

func resolveOpenAICurrentAPIKey(base *RotatingApiClient[openAIRuntimeClient]) string {
	if base == nil {
		return ""
	}

	if base.apiKeyManager != nil && base.apiKeyManager.HasMultipleKeys() {
		// For OpenAI, try to get from environment first.
		if envAPIKey := os.Getenv("OPENAI_API_KEY"); envAPIKey != "" {
			return envAPIKey
		}

		return base.apiKeyManager.GetCurrentKey()
	}

	// Use the base rotating-client method for the single-key case.
	return base.getCurrentAPIKeyBase()
}

func (client *OpenAIRotatingClient) getCurrentAPIKey() string {
	return resolveOpenAICurrentAPIKey(client.base)
}

func (client *OpenAIRotatingClient) baseOrError() (*RotatingApiClient[openAIRuntimeClient], error) {
	if client == nil {
		return nil, errors.New("OpenAIRotatingClient is nil")
	}

	if client.initErr != nil {
		return nil, client.initErr
	}

	if client.base == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire OpenAI rotating client runtime for OpenAIRotatingClient",
		)
	}

	return client.base, nil
}

func openAIChatCompletionsOrError(runtimeClient openAIRuntimeClient) (openAIRuntimeChatCompletions, error) {
	if runtimeClient == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire openai runtime client for OpenAIRotatingClient",
		)
	}

	chat := runtimeClient.Chat()
	if chat == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire openai chat runtime for OpenAIRotatingClient",
		)
	}

	completions := chat.Completions()
	if completions == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire openai chat.completions runtime for OpenAIRotatingClient",
		)
	}

	return completions, nil
}

func openAIImagesOrError(runtimeClient openAIRuntimeClient) (openAIRuntimeImages, error) {
	if runtimeClient == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire openai runtime client for OpenAIRotatingClient",
		)
	}

	images := runtimeClient.Images()
	if images == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire openai images runtime for OpenAIRotatingClient",
		)
	}

	return images, nil
}

func openAIEmbeddingsOrError(runtimeClient openAIRuntimeClient) (openAIRuntimeEmbeddings, error) {
	if runtimeClient == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire openai runtime client for OpenAIRotatingClient",
		)
	}

	embeddings := runtimeClient.Embeddings()
	if embeddings == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire openai embeddings runtime for OpenAIRotatingClient",
		)
	}

	return embeddings, nil
}

// HasMultipleKeys mirrors the shared rotating-client helper.
func (client *OpenAIRotatingClient) HasMultipleKeys() bool {
	if client == nil || client.base == nil {
		return false
	}

	return client.base.HasMultipleKeys()
}

// GetKeyStatus mirrors the shared rotating-client helper.
func (client *OpenAIRotatingClient) GetKeyStatus() any {
	if client == nil || client.base == nil {
		return nil
	}

	return client.base.GetKeyStatus()
}

// CreateChatCompletion mirrors createChatCompletion() in the TS source.
func (client *OpenAIRotatingClient) CreateChatCompletion(params any, options any) (any, error) {
	base, err := client.baseOrError()
	if err != nil {
		return nil, err
	}

	return executeWithRetry(base, func(runtimeClient openAIRuntimeClient) (any, error) {
		completions, completionsErr := openAIChatCompletionsOrError(runtimeClient)
		if completionsErr != nil {
			return nil, completionsErr
		}

		return completions.Create(params, options)
	})
}

// CreateImage mirrors createImage() in the TS source.
func (client *OpenAIRotatingClient) CreateImage(params any, options any) (any, error) {
	base, err := client.baseOrError()
	if err != nil {
		return nil, err
	}

	return executeWithRetry(base, func(runtimeClient openAIRuntimeClient) (any, error) {
		images, imagesErr := openAIImagesOrError(runtimeClient)
		if imagesErr != nil {
			return nil, imagesErr
		}

		return images.Generate(params, options)
	})
}

// CreateEmbedding mirrors createEmbedding() in the TS source.
func (client *OpenAIRotatingClient) CreateEmbedding(params any, options any) (any, error) {
	base, err := client.baseOrError()
	if err != nil {
		return nil, err
	}

	return executeWithRetry(base, func(runtimeClient openAIRuntimeClient) (any, error) {
		embeddings, embeddingsErr := openAIEmbeddingsOrError(runtimeClient)
		if embeddingsErr != nil {
			return nil, embeddingsErr
		}

		return embeddings.Create(params, options)
	})
}
