/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package api

import (
	"errors"
	"fmt"
	"log"
	"reflect"
	"strings"
	"time"

	commonUtils "ditto-golang/src/common/utils"
)

// TODO(refactor-go): Replace commonUtils.AuthType with the mirrored Go version
// of @office-ai/aioncli-core.AuthType once that shared dependency is
// implemented.
// TODO(refactor-go): Wire ApiKeyManager from
// golang/src/common/api/ApiKeyManager.go. This file intentionally keeps only
// direct calls to NewApiKeyManager()/HasMultipleKeys()/GetCurrentKey()/
// RotateKey()/GetStatus() and does not provide a local fallback shim.

// UnifiedChatCompletionParams mirrors
// src/common/api/RotatingApiClient.ts UnifiedChatCompletionParams.
type UnifiedChatCompletionParams struct {
	Model    string `json:"model"`
	Messages any    `json:"messages"`
}

type UnifiedChatCompletionImageURL struct {
	URL string `json:"url"`
}

type UnifiedChatCompletionImage struct {
	Type     string                        `json:"type"`
	ImageURL UnifiedChatCompletionImageURL `json:"image_url"`
}

type UnifiedChatCompletionMessage struct {
	Role    string                       `json:"role"`
	Content string                       `json:"content"`
	Images  []UnifiedChatCompletionImage `json:"images,omitempty"`
}

type UnifiedChatCompletionChoice struct {
	Index        int                          `json:"index"`
	Message      UnifiedChatCompletionMessage `json:"message"`
	FinishReason string                       `json:"finish_reason"`
}

type UnifiedChatCompletionUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// UnifiedChatCompletionResponse mirrors
// src/common/api/RotatingApiClient.ts UnifiedChatCompletionResponse.
type UnifiedChatCompletionResponse struct {
	ID      string                        `json:"id"`
	Object  string                        `json:"object"`
	Created int64                         `json:"created"`
	Model   string                        `json:"model"`
	Choices []UnifiedChatCompletionChoice `json:"choices"`
	Usage   *UnifiedChatCompletionUsage   `json:"usage,omitempty"`
}

// RotatingApiClientOptions mirrors
// src/common/api/RotatingApiClient.ts RotatingApiClientOptions.
type RotatingApiClientOptions struct {
	MaxRetries *int `json:"maxRetries,omitempty"`
	RetryDelay *int `json:"retryDelay,omitempty"`
}

const (
	defaultMaxRetries = 3
	defaultRetryDelay = 1000
)

// Reserved for future use, mirroring the TypeScript source constant.
var retryableStatusCodesReserved = map[int]struct{}{
	401: {},
	429: {},
	503: {},
}

// ApiError mirrors the loose TypeScript error shape used by
// src/common/api/RotatingApiClient.ts.
type ApiError interface {
	error
	Status() *int
	Code() *int
}

type rotatingApiClientResolvedOptions struct {
	maxRetries int
	retryDelay int
}

// rotatingApiClientHooks preserves the TypeScript base-class virtual dispatch
// behavior during constructor-time initialization. Future Go rotating clients in
// this package can pass an override hook here instead of relying on embedding
// dispatch, which Go constructors do not provide.
type rotatingApiClientHooks[T any] struct {
	getCurrentAPIKey func(client *RotatingApiClient[T]) string
}

// RotatingApiClient mirrors src/common/api/RotatingApiClient.ts
// RotatingApiClient<T>.
type RotatingApiClient[T any] struct {
	apiKeyManager     *ApiKeyManager
	client            T
	clientInitialized bool
	createClientFn    func(apiKey string) (T, error)
	options           rotatingApiClientResolvedOptions
	originalAPIKeys   string
	hooks             *rotatingApiClientHooks[T]
}

// NewRotatingApiClient mirrors the TypeScript constructor for the base client.
func NewRotatingApiClient[T any](
	apiKeys string,
	authType commonUtils.AuthType,
	createClientFn func(apiKey string) (T, error),
	options *RotatingApiClientOptions,
) (*RotatingApiClient[T], error) {
	return newRotatingApiClient(apiKeys, authType, createClientFn, options, nil)
}

func newRotatingApiClient[T any](
	apiKeys string,
	authType commonUtils.AuthType,
	createClientFn func(apiKey string) (T, error),
	options *RotatingApiClientOptions,
	hooks *rotatingApiClientHooks[T],
) (*RotatingApiClient[T], error) {
	client := &RotatingApiClient[T]{
		createClientFn:  createClientFn,
		options:         resolveRotatingAPIClientOptions(options),
		originalAPIKeys: apiKeys,
		hooks:           hooks,
	}

	if apiKeys != "" && (strings.Contains(apiKeys, ",") || strings.Contains(apiKeys, "\n")) {
		client.apiKeyManager = NewApiKeyManager(apiKeys, authType)
	}

	if err := client.initializeClient(); err != nil {
		return nil, err
	}

	return client, nil
}

func resolveRotatingAPIClientOptions(options *RotatingApiClientOptions) rotatingApiClientResolvedOptions {
	resolved := rotatingApiClientResolvedOptions{
		maxRetries: defaultMaxRetries,
		retryDelay: defaultRetryDelay,
	}

	if options == nil {
		return resolved
	}

	if options.MaxRetries != nil {
		resolved.maxRetries = *options.MaxRetries
	}

	if options.RetryDelay != nil {
		resolved.retryDelay = *options.RetryDelay
	}

	return resolved
}

func (client *RotatingApiClient[T]) initializeClient() error {
	apiKey := client.getCurrentAPIKey()

	if apiKey == "" {
		var zeroClient T
		client.client = zeroClient
		client.clientInitialized = false
		return nil
	}

	createdClient, err := client.createClientFn(apiKey)
	if err != nil {
		var zeroClient T
		client.client = zeroClient
		client.clientInitialized = false
		log.Printf("[RotatingApiClient] Client initialization failed: %v", err)
		return err
	}

	client.client = createdClient
	client.clientInitialized = true

	return nil
}

func (client *RotatingApiClient[T]) getCurrentAPIKey() string {
	if client != nil && client.hooks != nil && client.hooks.getCurrentAPIKey != nil {
		return client.hooks.getCurrentAPIKey(client)
	}

	return client.getCurrentAPIKeyBase()
}

func (client *RotatingApiClient[T]) getCurrentAPIKeyBase() string {
	if client == nil {
		return ""
	}

	if client.apiKeyManager != nil && client.apiKeyManager.HasMultipleKeys() {
		return client.apiKeyManager.GetCurrentKey()
	}

	return client.extractFirstKey()
}

func (client *RotatingApiClient[T]) extractFirstKey() string {
	if client == nil || client.originalAPIKeys == "" {
		return ""
	}

	if client.isSingleKey() {
		return strings.TrimSpace(client.originalAPIKeys)
	}

	keys := client.parseMultipleKeys()
	if len(keys) == 0 {
		return ""
	}

	return keys[0]
}

func (client *RotatingApiClient[T]) isSingleKey() bool {
	if client == nil {
		return true
	}

	return !strings.Contains(client.originalAPIKeys, ",") && !strings.Contains(client.originalAPIKeys, "\n")
}

func (client *RotatingApiClient[T]) parseMultipleKeys() []string {
	if client == nil || client.originalAPIKeys == "" {
		return nil
	}

	parsedKeys := strings.FieldsFunc(client.originalAPIKeys, func(r rune) bool {
		return r == ',' || r == '\n'
	})

	keys := make([]string, 0, len(parsedKeys))
	for _, key := range parsedKeys {
		trimmed := strings.TrimSpace(key)
		if trimmed != "" {
			keys = append(keys, trimmed)
		}
	}

	return keys
}

func (client *RotatingApiClient[T]) isRetryableError(err error) bool {
	status, ok := extractAPIErrorStatus(err)
	if !ok {
		return false
	}

	return status == 401 || status == 429 || status == 503 || (status >= 500 && status < 600)
}

func (client *RotatingApiClient[T]) delay(ms int) {
	if ms <= 0 {
		return
	}

	time.Sleep(time.Duration(ms) * time.Millisecond)
}

// ExecuteWithRetry mirrors the TypeScript instance method. Because Go methods
// cannot declare additional type parameters, this exported method returns any.
// Same-package callers that want typed results can use executeWithRetry().
func (client *RotatingApiClient[T]) ExecuteWithRetry(operation func(client T) (any, error)) (any, error) {
	if client == nil || !client.clientInitialized {
		return nil, errors.New("Client not initialized - no valid API key provided")
	}

	var lastError error
	for attempt := 0; attempt < client.options.maxRetries; attempt++ {
		result, err := operation(client.client)
		if err == nil {
			return result, nil
		}

		lastError = err

		isLastAttempt := attempt == client.options.maxRetries-1
		canRotateKey := client.apiKeyManager != nil &&
			client.apiKeyManager.HasMultipleKeys() &&
			client.isRetryableError(err) &&
			!isLastAttempt

		if canRotateKey && client.apiKeyManager.RotateKey() {
			if initErr := client.initializeClient(); initErr != nil {
				return nil, initErr
			}

			client.delay(client.options.retryDelay * (attempt + 1))
			continue
		}

		if !client.isRetryableError(err) || isLastAttempt {
			break
		}

		client.delay(client.options.retryDelay * (attempt + 1))
	}

	if lastError != nil {
		return nil, lastError
	}

	return nil, errors.New("Retry operation failed: no attempts executed")
}

func executeWithRetry[T any, R any](
	client *RotatingApiClient[T],
	operation func(client T) (R, error),
) (R, error) {
	var zeroResult R

	result, err := client.ExecuteWithRetry(func(currentClient T) (any, error) {
		return operation(currentClient)
	})
	if err != nil {
		return zeroResult, err
	}

	if result == nil {
		return zeroResult, nil
	}

	typedResult, ok := result.(R)
	if !ok {
		return zeroResult, fmt.Errorf("unexpected retry result type: %T", result)
	}

	return typedResult, nil
}

func (client *RotatingApiClient[T]) HasMultipleKeys() bool {
	return client != nil && client.apiKeyManager != nil && client.apiKeyManager.HasMultipleKeys()
}

func (client *RotatingApiClient[T]) GetKeyStatus() any {
	if client == nil || client.apiKeyManager == nil {
		return nil
	}

	return client.apiKeyManager.GetStatus()
}

func extractAPIErrorStatus(err error) (int, bool) {
	for current := err; current != nil; current = errors.Unwrap(current) {
		if apiErr, ok := current.(ApiError); ok {
			if status := apiErr.Status(); status != nil {
				return *status, true
			}
			if code := apiErr.Code(); code != nil {
				return *code, true
			}
		}

		if statusCarrier, ok := current.(interface{ StatusCode() int }); ok {
			return statusCarrier.StatusCode(), true
		}
		if codeCarrier, ok := current.(interface{ ErrorCode() int }); ok {
			return codeCarrier.ErrorCode(), true
		}
		if statusCarrier, ok := current.(interface{ GetStatus() int }); ok {
			return statusCarrier.GetStatus(), true
		}
		if codeCarrier, ok := current.(interface{ GetCode() int }); ok {
			return codeCarrier.GetCode(), true
		}
		if statusCarrier, ok := current.(interface{ HTTPStatus() int }); ok {
			return statusCarrier.HTTPStatus(), true
		}
		if statusCarrier, ok := current.(interface{ Status() int }); ok {
			return statusCarrier.Status(), true
		}
		if codeCarrier, ok := current.(interface{ Code() int }); ok {
			return codeCarrier.Code(), true
		}

		if status, ok := extractErrorIntField(current, "Status"); ok {
			return status, true
		}
		if code, ok := extractErrorIntField(current, "Code"); ok {
			return code, true
		}
	}

	return 0, false
}

func extractErrorIntField(value any, fieldName string) (int, bool) {
	reflected := reflect.ValueOf(value)
	for reflected.IsValid() && (reflected.Kind() == reflect.Pointer || reflected.Kind() == reflect.Interface) {
		if reflected.IsNil() {
			return 0, false
		}
		reflected = reflected.Elem()
	}

	if !reflected.IsValid() || reflected.Kind() != reflect.Struct {
		return 0, false
	}

	field := reflected.FieldByName(fieldName)
	if !field.IsValid() {
		return 0, false
	}

	for field.IsValid() && field.Kind() == reflect.Pointer {
		if field.IsNil() {
			return 0, false
		}
		field = field.Elem()
	}

	if !field.IsValid() {
		return 0, false
	}

	switch field.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if field.CanInt() {
			return int(field.Int()), true
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		if field.CanUint() {
			return int(field.Uint()), true
		}
	}

	return 0, false
}
