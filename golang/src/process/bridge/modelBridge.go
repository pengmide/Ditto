/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	neturl "net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"ditto-golang/src/common/adapter"
	commonutils "ditto-golang/src/common/utils"
	processutils "ditto-golang/src/process/utils"
)

const (
	modelBridgeDefaultDetectTimeoutMS = 10000
	modelBridgeMultiKeyConcurrency    = 5
)

// API_PATH_PATTERNS mirrors src/process/bridge/modelBridge.ts.
var API_PATH_PATTERNS = []string{
	"/v1",
	"/api/v1",
	"/openai/v1",
	"/compatible-mode/v1",
	"/compatibility/v1",
	"/v2",
	"/api/v3",
	"/api/paas/v4",
}

// BEDROCK_MODEL_NAMES mirrors src/process/bridge/modelBridge.ts.
var BEDROCK_MODEL_NAMES = map[string]string{
	"anthropic.claude-opus-4-5-20251101-v1:0":      "Claude Opus 4.5",
	"anthropic.claude-sonnet-4-5-20250929-v1:0":    "Claude Sonnet 4.5",
	"anthropic.claude-haiku-4-5-20251001-v1:0":     "Claude Haiku 4.5",
	"anthropic.claude-sonnet-4-20250514-v1:0":      "Claude Sonnet 4",
	"anthropic.claude-3-7-sonnet-20250219-v1:0":    "Claude 3.7 Sonnet",
	"anthropic.claude-3-5-sonnet-20241022-v2:0":    "Claude 3.5 Sonnet v2",
	"anthropic.claude-3-5-sonnet-20240620-v1:0":    "Claude 3.5 Sonnet",
	"anthropic.claude-3-opus-20240229-v1:0":        "Claude 3 Opus",
	"anthropic.claude-3-sonnet-20240229-v1:0":      "Claude 3 Sonnet",
	"anthropic.claude-3-sonnet-20240229-v1:0:28k":  "Claude 3 Sonnet (28k)",
	"anthropic.claude-3-sonnet-20240229-v1:0:200k": "Claude 3 Sonnet (200k)",
	"anthropic.claude-3-haiku-20240307-v1:0":       "Claude 3 Haiku",
}

func init() {
	processutils.RegisterInitBridgeStandaloneModelBridge(func() {
		InitModelBridge()
	})
}

type modelBridgeProtocolTestResult struct {
	Success      bool
	Confidence   int
	Error        *string
	Models       []string
	FixedBaseURL *string
}

// InitModelBridge mirrors src/process/bridge/modelBridge.ts.
func InitModelBridge() {
	// TODO(refactor-go): Register adapter.Mode.FetchModelList.Provider once
	// common/adapter/ipcBridge.go exports iModeFetchModelListRequest and
	// iModeFetchModelListData, and once the direct runtime dependencies used by
	// fetchModelList (OpenAI SDK, AWS Bedrock client, ExtensionRegistry model
	// providers) are mirrored in Go without local shims.

	adapter.Mode.SaveModelConfig.Provider(func(models []adapter.IProvider) (adapter.IBridgeResponse[struct{}], error) {
		if _, err := processutils.ProcessConfig.Set("model.config", models); err != nil {
			msg := commonutils.ParseError(err)
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}

		return adapter.IBridgeResponse[struct{}]{
			Success: true,
		}, nil
	})

	adapter.Mode.GetModelConfig.Provider(func(_ struct{}) ([]adapter.IProvider, error) {
		data, err := processutils.ProcessConfig.Get("model.config")
		if err != nil {
			return []adapter.IProvider{}, nil
		}

		normalizedProviders := modelBridgeNormalizeProviders(data)

		// TODO(refactor-go): Merge ExtensionRegistry contributed model providers
		// here once process/extensions.ExtensionRegistry.getInstance().
		// getModelProviders() is mirrored in Go. For now keep the persisted
		// config normalization path only, matching the TS fallback behavior.
		return normalizedProviders, nil
	})

	adapter.Mode.DetectProtocol.Provider(func(
		request adapter.ProtocolDetectionRequest,
	) (adapter.IBridgeResponse[adapter.ProtocolDetectionResponse], error) {
		timeout := modelBridgeDefaultDetectTimeoutMS
		if request.Timeout != nil && *request.Timeout > 0 {
			timeout = *request.Timeout
		}

		testAllKeys := request.TestAllKeys != nil && *request.TestAllKeys

		baseURL := commonutils.NormalizeBaseURL(request.BaseURL)
		baseURLCandidates := buildBaseURLCandidates(baseURL)
		apiKeys := modelBridgeParseAPIKeys(request.APIKey)

		if baseURL == "" {
			msg := "Base URL is required"
			response := adapter.ProtocolDetectionResponse{
				Success:    false,
				Protocol:   commonutils.ProtocolTypeUnknown,
				Confidence: 0,
				Error:      &msg,
			}
			return adapter.IBridgeResponse[adapter.ProtocolDetectionResponse]{
				Success: false,
				Msg:     &msg,
				Data:    &response,
			}, nil
		}

		if len(apiKeys) == 0 {
			msg := "API Key is required"
			response := adapter.ProtocolDetectionResponse{
				Success:    false,
				Protocol:   commonutils.ProtocolTypeUnknown,
				Confidence: 0,
				Error:      &msg,
			}
			return adapter.IBridgeResponse[adapter.ProtocolDetectionResponse]{
				Success: false,
				Msg:     &msg,
				Data:    &response,
			}, nil
		}

		firstKey := apiKeys[0]
		urlGuess := commonutils.GuessProtocolFromURL(baseURL)
		keyGuess := commonutils.GuessProtocolFromKey(firstKey)

		protocolsToTest := make([]commonutils.ProtocolType, 0, 4)
		modelBridgeAppendUniqueProtocol := func(protocol *commonutils.ProtocolType) {
			if protocol == nil || *protocol == commonutils.ProtocolTypeUnknown {
				return
			}

			for _, existing := range protocolsToTest {
				if existing == *protocol {
					return
				}
			}

			protocolsToTest = append(protocolsToTest, *protocol)
		}

		modelBridgeAppendUniqueProtocol(request.PreferredProtocol)
		modelBridgeAppendUniqueProtocol(urlGuess)
		modelBridgeAppendUniqueProtocol(keyGuess)

		for _, protocol := range []commonutils.ProtocolType{
			commonutils.ProtocolTypeGemini,
			commonutils.ProtocolTypeOpenAI,
			commonutils.ProtocolTypeAnthropic,
		} {
			modelBridgeAppendUniqueProtocol(&protocol)
		}

		detectedProtocol := commonutils.ProtocolTypeUnknown
		confidence := 0
		models := []string{}
		var detectionError *string
		var fixedBaseURL *string
		var detectedBaseURL *string

		for _, protocol := range protocolsToTest {
			for _, candidateBaseURL := range baseURLCandidates {
				result := testProtocol(candidateBaseURL, firstKey, protocol, timeout)
				if result.Success {
					detectedProtocol = protocol
					confidence = result.Confidence
					models = result.Models
					fixedBaseURL = result.FixedBaseURL
					detectedBaseURL = modelBridgeStringPtr(candidateBaseURL)
					break
				}

				if detectionError == nil && result.Error != nil {
					detectionError = result.Error
				}
			}

			if detectedProtocol != commonutils.ProtocolTypeUnknown {
				break
			}
		}

		baseURLForTesting := baseURL
		if detectedBaseURL != nil {
			baseURLForTesting = *detectedBaseURL
		} else if len(baseURLCandidates) > 0 {
			baseURLForTesting = baseURLCandidates[0]
		}

		var multiKeyResult *commonutils.MultiKeyTestResult
		if testAllKeys && len(apiKeys) > 1 && detectedProtocol != commonutils.ProtocolTypeUnknown {
			result := testMultipleKeys(
				baseURLForTesting,
				apiKeys,
				detectedProtocol,
				timeout,
				modelBridgeMultiKeyConcurrency,
			)
			multiKeyResult = &result
		}

		response := adapter.ProtocolDetectionResponse{
			Success:        detectedProtocol != commonutils.ProtocolTypeUnknown,
			Protocol:       detectedProtocol,
			Confidence:     confidence,
			FixedBaseURL:   fixedBaseURL,
			Suggestion:     generateSuggestion(detectedProtocol, confidence, baseURLForTesting, detectionError),
			MultiKeyResult: multiKeyResult,
			Models:         models,
		}
		if detectedProtocol == commonutils.ProtocolTypeUnknown {
			response.Error = detectionError
		}

		return adapter.IBridgeResponse[adapter.ProtocolDetectionResponse]{
			Success: true,
			Data:    &response,
		}, nil
	})
}

func getBedrockModelDisplayName(modelID string) string {
	if displayName, ok := BEDROCK_MODEL_NAMES[modelID]; ok {
		return displayName
	}

	return modelID
}

func buildBaseURLCandidates(baseURL string) []string {
	if baseURL == "" {
		return []string{}
	}

	candidates := make([]string, 0, 4)
	urlsToProcess := []string{baseURL}
	lowerBaseURL := strings.ToLower(baseURL)
	if !strings.HasPrefix(lowerBaseURL, "http://") && !strings.HasPrefix(lowerBaseURL, "https://") {
		urlsToProcess = []string{"https://" + baseURL, "http://" + baseURL}
	}

	for _, targetURL := range urlsToProcess {
		candidates = modelBridgeAppendUniqueString(candidates, targetURL)

		strippedURL := commonutils.RemoveAPIPathSuffix(targetURL)
		if strippedURL != nil && *strippedURL != targetURL {
			candidates = modelBridgeAppendUniqueString(candidates, *strippedURL)
		}
	}

	return candidates
}

func testProtocol(
	baseURL string,
	apiKey string,
	protocol commonutils.ProtocolType,
	timeoutMS int,
) modelBridgeProtocolTestResult {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()

	switch protocol {
	case commonutils.ProtocolTypeGemini:
		return testGeminiProtocol(ctx, baseURL, apiKey)
	case commonutils.ProtocolTypeOpenAI:
		return testOpenAIProtocol(ctx, baseURL, apiKey)
	case commonutils.ProtocolTypeAnthropic:
		return testAnthropicProtocol(ctx, baseURL, apiKey)
	default:
		return modelBridgeProtocolTestResult{
			Success:    false,
			Confidence: 0,
			Error:      modelBridgeStringPtr("Unknown protocol"),
		}
	}
}

func testGeminiProtocol(
	ctx context.Context,
	baseURL string,
	apiKey string,
) modelBridgeProtocolTestResult {
	type endpoint struct {
		URL     string
		Version string
	}

	endpoints := []endpoint{
		{URL: baseURL + "/v1beta/models?key=" + neturl.QueryEscape(apiKey), Version: "v1beta"},
		{URL: baseURL + "/v1/models?key=" + neturl.QueryEscape(apiKey), Version: "v1"},
		{URL: baseURL + "/models?key=" + neturl.QueryEscape(apiKey), Version: "root"},
	}

	for _, endpoint := range endpoints {
		status, payload, err := modelBridgeDoJSONRequest(ctx, http.MethodGet, endpoint.URL, map[string]string{
			"Content-Type": "application/json",
		}, nil)
		if err != nil {
			if ctx.Err() != nil {
				return modelBridgeProtocolTestResult{
					Success:    false,
					Confidence: 0,
					Error:      modelBridgeStringPtr("Request timeout"),
				}
			}
			continue
		}

		if status >= 200 && status < 300 {
			if rawModels, ok := modelBridgeArrayField(payload, "models"); ok {
				models := make([]string, 0, len(rawModels))
				for _, rawModel := range rawModels {
					modelName := modelBridgeLookupString(rawModel, "name")
					if strings.HasPrefix(modelName, "models/") {
						modelName = modelName[7:]
					}
					if modelName != "" {
						models = append(models, modelName)
					}
				}

				result := modelBridgeProtocolTestResult{
					Success:    true,
					Confidence: 95,
					Models:     models,
				}
				if endpoint.Version != "v1beta" {
					result.FixedBaseURL = modelBridgeStringPtr(baseURL)
				}
				return result
			}
		}

		if status == http.StatusBadRequest || status == http.StatusForbidden {
			errorMessage := modelBridgeNestedString(payload, "error", "message")
			if strings.Contains(errorMessage, "API key") {
				return modelBridgeProtocolTestResult{
					Success:    false,
					Confidence: 80,
					Error:      modelBridgeStringPtr("Invalid API key format for Gemini"),
				}
			}
		}
	}

	return modelBridgeProtocolTestResult{
		Success:    false,
		Confidence: 0,
		Error:      modelBridgeStringPtr("Not a Gemini API endpoint"),
	}
}

func testOpenAIProtocol(
	ctx context.Context,
	baseURL string,
	apiKey string,
) modelBridgeProtocolTestResult {
	type endpoint struct {
		URL  string
		Path string
	}

	endpoints := []endpoint{
		{URL: baseURL + "/models", Path: ""},
		{URL: baseURL + "/v1/models", Path: "/v1"},
	}

	headers := map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + apiKey,
	}

	for _, endpoint := range endpoints {
		status, payload, err := modelBridgeDoJSONRequest(ctx, http.MethodGet, endpoint.URL, headers, nil)
		if err != nil {
			if ctx.Err() != nil {
				return modelBridgeProtocolTestResult{
					Success:    false,
					Confidence: 0,
					Error:      modelBridgeStringPtr("Request timeout"),
				}
			}
			continue
		}

		if status >= 200 && status < 300 {
			if rawModels, ok := modelBridgeArrayField(payload, "data"); ok {
				models := make([]string, 0, len(rawModels))
				for _, rawModel := range rawModels {
					modelID := modelBridgeLookupString(rawModel, "id")
					if modelID != "" {
						models = append(models, modelID)
					}
				}

				result := modelBridgeProtocolTestResult{
					Success:    true,
					Confidence: 95,
					Models:     models,
				}
				if endpoint.Path != "" {
					result.FixedBaseURL = modelBridgeStringPtr(baseURL + endpoint.Path)
				}
				return result
			}

			if rawModels, ok := modelBridgeArrayField(payload, "models"); ok {
				models := make([]string, 0, len(rawModels))
				for _, rawModel := range rawModels {
					modelID := modelBridgeLookupString(rawModel, "id")
					if modelID == "" {
						modelID = modelBridgeLookupString(rawModel, "name")
					}
					if modelID != "" {
						models = append(models, modelID)
					}
				}

				result := modelBridgeProtocolTestResult{
					Success:    true,
					Confidence: 85,
					Models:     models,
				}
				if endpoint.Path != "" {
					result.FixedBaseURL = modelBridgeStringPtr(baseURL + endpoint.Path)
				}
				return result
			}
		}

		if status == http.StatusUnauthorized {
			return modelBridgeProtocolTestResult{
				Success:    false,
				Confidence: 70,
				Error:      modelBridgeStringPtr("Invalid API key for OpenAI protocol"),
			}
		}
	}

	chatProbeEndpoints := []endpoint{
		{URL: baseURL + "/chat/completions", Path: ""},
		{URL: baseURL + "/v1/chat/completions", Path: "/v1"},
	}

	for _, endpoint := range chatProbeEndpoints {
		status, payload, err := modelBridgeDoJSONRequest(ctx, http.MethodPost, endpoint.URL, headers, map[string]any{
			"model":      "_probe",
			"messages":   []map[string]string{{"role": "user", "content": ""}},
			"max_tokens": 1,
		})
		if err != nil {
			if ctx.Err() != nil {
				return modelBridgeProtocolTestResult{
					Success:    false,
					Confidence: 0,
					Error:      modelBridgeStringPtr("Request timeout"),
				}
			}
			continue
		}

		if status == http.StatusUnauthorized {
			return modelBridgeProtocolTestResult{
				Success:    false,
				Confidence: 70,
				Error:      modelBridgeStringPtr("Invalid API key for OpenAI protocol"),
			}
		}

		if modelBridgeHasNestedObject(payload, "error") && modelBridgeNestedString(payload, "error", "message") != "" {
			result := modelBridgeProtocolTestResult{
				Success:    true,
				Confidence: 75,
			}
			if endpoint.Path != "" {
				result.FixedBaseURL = modelBridgeStringPtr(baseURL + endpoint.Path)
			}
			return result
		}

		if _, ok := modelBridgeArrayField(payload, "choices"); ok {
			result := modelBridgeProtocolTestResult{
				Success:    true,
				Confidence: 85,
			}
			if endpoint.Path != "" {
				result.FixedBaseURL = modelBridgeStringPtr(baseURL + endpoint.Path)
			}
			return result
		}
	}

	return modelBridgeProtocolTestResult{
		Success:    false,
		Confidence: 0,
		Error:      modelBridgeStringPtr("Not an OpenAI-compatible API endpoint"),
	}
}

func isAnthropicResponse(data any) bool {
	object, ok := data.(map[string]any)
	if !ok {
		return false
	}

	if modelBridgeLookupString(object, "type") == "message" {
		id := modelBridgeLookupString(object, "id")
		return strings.HasPrefix(id, "msg_")
	}

	if modelBridgeLookupString(object, "type") != "error" {
		return false
	}

	errorObject, ok := object["error"].(map[string]any)
	if !ok {
		return false
	}

	return modelBridgeLookupString(errorObject, "type") != "" &&
		modelBridgeLookupString(errorObject, "message") != ""
}

func testAnthropicProtocol(
	ctx context.Context,
	baseURL string,
	apiKey string,
) modelBridgeProtocolTestResult {
	type endpoint struct {
		URL  string
		Path string
	}

	endpoints := []endpoint{
		{URL: baseURL + "/v1/messages", Path: "/v1"},
		{URL: baseURL + "/messages", Path: ""},
	}

	defaultModels := []string{
		"claude-3-opus-20240229",
		"claude-3-sonnet-20240229",
		"claude-3-haiku-20240307",
		"claude-3-5-sonnet-20241022",
	}

	for _, endpoint := range endpoints {
		status, payload, err := modelBridgeDoJSONRequest(ctx, http.MethodPost, endpoint.URL, map[string]string{
			"Content-Type":      "application/json",
			"x-api-key":         apiKey,
			"anthropic-version": "2023-06-01",
		}, map[string]any{
			"model":      "claude-3-haiku-20240307",
			"max_tokens": 1,
			"messages":   []map[string]string{{"role": "user", "content": "hi"}},
		})
		if err != nil {
			if ctx.Err() != nil {
				return modelBridgeProtocolTestResult{
					Success:    false,
					Confidence: 0,
					Error:      modelBridgeStringPtr("Request timeout"),
				}
			}
			continue
		}

		if status >= 200 && status < 300 && isAnthropicResponse(payload) {
			result := modelBridgeProtocolTestResult{
				Success:    true,
				Confidence: 95,
				Models:     defaultModels,
			}
			if endpoint.Path != "" {
				result.FixedBaseURL = modelBridgeStringPtr(baseURL + endpoint.Path)
			}
			return result
		}

		if (status == http.StatusBadRequest || status == http.StatusUnauthorized) && isAnthropicResponse(payload) {
			if status == http.StatusUnauthorized {
				return modelBridgeProtocolTestResult{
					Success:    false,
					Confidence: 70,
					Error:      modelBridgeStringPtr("Invalid API key for Anthropic protocol"),
				}
			}

			result := modelBridgeProtocolTestResult{
				Success:    true,
				Confidence: 90,
				Models:     defaultModels,
			}
			if endpoint.Path != "" {
				result.FixedBaseURL = modelBridgeStringPtr(baseURL + endpoint.Path)
			}
			return result
		}
	}

	return modelBridgeProtocolTestResult{
		Success:    false,
		Confidence: 0,
		Error:      modelBridgeStringPtr("Not an Anthropic API endpoint"),
	}
}

func testMultipleKeys(
	baseURL string,
	apiKeys []string,
	protocol commonutils.ProtocolType,
	timeoutMS int,
	concurrency int,
) commonutils.MultiKeyTestResult {
	if concurrency <= 0 {
		concurrency = modelBridgeMultiKeyConcurrency
	}

	results := make([]commonutils.MultiKeyTestDetail, 0, len(apiKeys))

	for batchStart := 0; batchStart < len(apiKeys); batchStart += concurrency {
		batchEnd := batchStart + concurrency
		if batchEnd > len(apiKeys) {
			batchEnd = len(apiKeys)
		}

		batch := apiKeys[batchStart:batchEnd]
		batchResults := make([]commonutils.MultiKeyTestDetail, len(batch))
		var waitGroup sync.WaitGroup

		for batchIndex, key := range batch {
			waitGroup.Add(1)
			go func(index int, apiKey string) {
				defer waitGroup.Done()

				globalIndex := batchStart + index
				startTime := time.Now()
				result := testProtocol(baseURL, apiKey, protocol, timeoutMS)
				latency := int(time.Since(startTime).Milliseconds())

				detail := commonutils.MultiKeyTestDetail{
					Index:     globalIndex,
					MaskedKey: modelBridgeMaskAPIKey(apiKey),
					Valid:     result.Success,
					Latency:   &latency,
				}
				if result.Error != nil {
					detail.Error = result.Error
				}

				batchResults[index] = detail
			}(batchIndex, key)
		}

		waitGroup.Wait()
		results = append(results, batchResults...)
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].Index < results[j].Index
	})

	validCount := 0
	for _, result := range results {
		if result.Valid {
			validCount++
		}
	}

	return commonutils.MultiKeyTestResult{
		Total:   len(apiKeys),
		Valid:   validCount,
		Invalid: len(apiKeys) - validCount,
		Details: results,
	}
}

func isMiniMaxAPI(baseURL string) bool {
	parsedURL, err := neturl.Parse(baseURL)
	if err != nil {
		return false
	}

	hostname := strings.ToLower(parsedURL.Hostname())
	return hostname == "minimaxi.com" ||
		strings.HasSuffix(hostname, ".minimaxi.com") ||
		hostname == "minimax.io" ||
		strings.HasSuffix(hostname, ".minimax.io")
}

func isDashScopeCodingAPI(baseURL string) bool {
	parsedURL, err := neturl.Parse(baseURL)
	if err != nil {
		return false
	}

	hostname := strings.ToLower(parsedURL.Hostname())
	return hostname == "coding.dashscope.aliyuncs.com" ||
		hostname == "coding-intl.dashscope.aliyuncs.com"
}

func isPackyAPI(baseURL string) bool {
	parsedURL, err := neturl.Parse(baseURL)
	if err != nil {
		return false
	}

	hostname := strings.ToLower(parsedURL.Hostname())
	return hostname == "packyapi.com" || strings.HasSuffix(hostname, ".packyapi.com")
}

func generateSuggestion(
	protocol commonutils.ProtocolType,
	_confidence int,
	baseURL string,
	errorMessage *string,
) *commonutils.ProtocolDetectionSuggestion {
	if protocol == commonutils.ProtocolTypeUnknown {
		if errorMessage != nil {
			if strings.Contains(*errorMessage, "timeout") || strings.Contains(*errorMessage, "Timeout") {
				return &commonutils.ProtocolDetectionSuggestion{
					Type:    commonutils.ProtocolDetectionSuggestionTypeCheckKey,
					Message: "Connection timeout, please check network or API URL",
					I18nKey: modelBridgeStringPtr("settings.protocolTimeout"),
				}
			}

			if strings.Contains(*errorMessage, "API key") ||
				strings.Contains(*errorMessage, "401") ||
				strings.Contains(*errorMessage, "Unauthorized") {
				return &commonutils.ProtocolDetectionSuggestion{
					Type:    commonutils.ProtocolDetectionSuggestionTypeCheckKey,
					Message: "Invalid API Key, please check your key",
					I18nKey: modelBridgeStringPtr("settings.protocolInvalidKey"),
				}
			}
		}

		return &commonutils.ProtocolDetectionSuggestion{
			Type:    commonutils.ProtocolDetectionSuggestionTypeCheckKey,
			Message: "Unable to identify API protocol, please check configuration",
			I18nKey: modelBridgeStringPtr("settings.protocolCheckConfig"),
		}
	}

	displayName := commonutils.GetProtocolDisplayName(protocol)

	if isPackyAPI(baseURL) {
		if protocol == commonutils.ProtocolTypeOpenAI && strings.Contains(baseURL, "/v1") {
			return &commonutils.ProtocolDetectionSuggestion{
				Type:    commonutils.ProtocolDetectionSuggestionTypeNone,
				Message: "PackyAPI: Detected OpenAI format. For Claude format, use URL without /v1 and select Anthropic platform",
				I18nKey: modelBridgeStringPtr("settings.packyapiOpenAIDetected"),
			}
		}

		if protocol == commonutils.ProtocolTypeAnthropic {
			return &commonutils.ProtocolDetectionSuggestion{
				Type:    commonutils.ProtocolDetectionSuggestionTypeNone,
				Message: "PackyAPI: Detected Claude format. For OpenAI format, add /v1 to URL and select OpenAI/Custom platform",
				I18nKey: modelBridgeStringPtr("settings.packyapiAnthropicDetected"),
			}
		}
	}

	if protocol == commonutils.ProtocolTypeGemini && !commonutils.IsGoogleApisHost(baseURL) {
		return &commonutils.ProtocolDetectionSuggestion{
			Type:              commonutils.ProtocolDetectionSuggestionTypeSwitchPlatform,
			Message:           "Detected " + displayName + " protocol, consider switching to Gemini for better support",
			SuggestedPlatform: modelBridgeStringPtr("gemini"),
			I18nKey:           modelBridgeStringPtr("settings.protocolSwitchSuggestion"),
			I18nParams: map[string]string{
				"protocol": displayName,
				"platform": "Gemini",
			},
		}
	}

	if protocol == commonutils.ProtocolTypeAnthropic {
		return &commonutils.ProtocolDetectionSuggestion{
			Type:              commonutils.ProtocolDetectionSuggestionTypeSwitchPlatform,
			Message:           "Detected " + displayName + " protocol, using custom mode",
			SuggestedPlatform: modelBridgeStringPtr("Anthropic"),
			I18nKey:           modelBridgeStringPtr("settings.protocolSwitchSuggestion"),
			I18nParams: map[string]string{
				"protocol": displayName,
				"platform": "Anthropic",
			},
		}
	}

	if protocol == commonutils.ProtocolTypeOpenAI {
		return &commonutils.ProtocolDetectionSuggestion{
			Type:    commonutils.ProtocolDetectionSuggestionTypeNone,
			Message: "Detected " + displayName + "-compatible protocol, configuration is correct",
			I18nKey: modelBridgeStringPtr("settings.protocolOpenAICompatible"),
		}
	}

	return &commonutils.ProtocolDetectionSuggestion{
		Type:    commonutils.ProtocolDetectionSuggestionTypeNone,
		Message: "Identified as " + displayName + " protocol",
		I18nKey: modelBridgeStringPtr("settings.protocolDetected"),
		I18nParams: map[string]string{
			"protocol": displayName,
		},
	}
}

func modelBridgeNormalizeProviders(value any) []adapter.IProvider {
	sourceList := modelBridgeDecodeProviderList(value)
	normalizedProviders := make([]adapter.IProvider, 0, len(sourceList))

	for _, source := range sourceList {
		provider := modelBridgeCopyMap(source)

		id := modelBridgeMapString(provider, "id")
		if id == "" {
			id = commonutils.UUID()
		}
		provider["id"] = id

		if _, hasSelectedModel := provider["selectedModel"]; hasSelectedModel {
			if _, hasUseModel := provider["useModel"]; !hasUseModel {
				provider["useModel"] = provider["selectedModel"]
			}
			if _, hasCapabilities := provider["capabilities"]; !hasCapabilities {
				provider["capabilities"] = []any{}
			}
		}

		if modelBridgeMapString(provider, "useModel") == "" {
			if selectedModel, ok := provider["selectedModel"]; ok {
				if selectedModelString, ok := selectedModel.(string); ok && selectedModelString != "" {
					provider["useModel"] = selectedModelString
				} else {
					provider["useModel"] = ""
				}
			} else {
				provider["useModel"] = ""
			}
		}

		normalizedProviders = append(normalizedProviders, provider)
	}

	return normalizedProviders
}

func modelBridgeDecodeProviderList(value any) []adapter.IProvider {
	if value == nil {
		return []adapter.IProvider{}
	}

	encoded, err := json.Marshal(value)
	if err != nil {
		return []adapter.IProvider{}
	}

	var providers []adapter.IProvider
	if err := json.Unmarshal(encoded, &providers); err != nil {
		return []adapter.IProvider{}
	}

	return providers
}

func modelBridgeDoJSONRequest(
	ctx context.Context,
	method string,
	targetURL string,
	headers map[string]string,
	body any,
) (int, any, error) {
	var requestBody io.Reader
	if body != nil {
		encodedBody, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		requestBody = bytes.NewReader(encodedBody)
	}

	request, err := http.NewRequestWithContext(ctx, method, targetURL, requestBody)
	if err != nil {
		return 0, nil, err
	}

	for name, value := range headers {
		request.Header.Set(name, value)
	}

	client := &http.Client{}
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()

	bodyBytes, err := io.ReadAll(response.Body)
	if err != nil {
		return response.StatusCode, nil, err
	}

	if len(bodyBytes) == 0 {
		return response.StatusCode, nil, nil
	}

	var payload any
	if err := json.Unmarshal(bodyBytes, &payload); err != nil {
		return response.StatusCode, nil, err
	}

	return response.StatusCode, payload, nil
}

func modelBridgeParseAPIKeys(apiKeyString string) []string {
	if apiKeyString == "" {
		return []string{}
	}

	rawKeys := strings.FieldsFunc(apiKeyString, func(r rune) bool {
		return r == ',' || r == '\n'
	})

	keys := make([]string, 0, len(rawKeys))
	for _, rawKey := range rawKeys {
		key := strings.TrimSpace(rawKey)
		if key != "" {
			keys = append(keys, key)
		}
	}

	return keys
}

func modelBridgeMaskAPIKey(apiKey string) string {
	if len(apiKey) <= 8 {
		return "***"
	}

	return apiKey[:4] + "..." + apiKey[len(apiKey)-4:]
}

func modelBridgeAppendUniqueString(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}

	return append(values, value)
}

func modelBridgeCopyMap(source adapter.IProvider) adapter.IProvider {
	target := make(adapter.IProvider, len(source))
	for key, value := range source {
		target[key] = value
	}
	return target
}

func modelBridgeMapString(source map[string]any, key string) string {
	value, ok := source[key]
	if !ok {
		return ""
	}

	text, ok := value.(string)
	if !ok {
		return ""
	}

	return text
}

func modelBridgeStringPtr(value string) *string {
	return &value
}

func modelBridgeLookupString(value any, key string) string {
	object, ok := value.(map[string]any)
	if !ok {
		return ""
	}

	return modelBridgeMapString(object, key)
}

func modelBridgeNestedString(value any, keys ...string) string {
	current := value
	for _, key := range keys {
		object, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		current = object[key]
	}

	text, ok := current.(string)
	if !ok {
		return ""
	}

	return text
}

func modelBridgeHasNestedObject(value any, key string) bool {
	object, ok := value.(map[string]any)
	if !ok {
		return false
	}

	_, ok = object[key].(map[string]any)
	return ok
}

func modelBridgeArrayField(value any, key string) ([]any, bool) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, false
	}

	arrayValue, ok := object[key].([]any)
	if !ok {
		return nil, false
	}

	return arrayValue, true
}
