/**
 * @license
 * Copyright 2025 Google LLC
 * SPDX-License-Identifier: Apache-2.0
 */

package cli

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// This file mirrors src/process/agent/gemini/cli/errorParsing.ts.
//
// TODO(refactor-go): Replace the file-local fallback constants, types, and
// helper predicates below with direct Go mirrors of the corresponding
// @office-ai/aioncli-core exports once those shared dependencies exist.

const DEFAULT_GEMINI_FLASH_MODEL = "gemini-2.5-flash"

const (
	AuthTypeUseGemini   AuthType = "USE_GEMINI"
	AuthTypeUseVertexAI AuthType = "USE_VERTEX_AI"
)

type UserTierId string

const (
	UserTierIdLegacy   UserTierId = "LEGACY"
	UserTierIdStandard UserTierId = "STANDARD"
)

type structuredError struct {
	Message string `json:"message"`
	Status  int    `json:"status"`
}

type apiErrorBody struct {
	Message string `json:"message"`
	Status  any    `json:"status"`
	Code    int    `json:"code"`
}

type apiErrorEnvelope struct {
	Error *apiErrorBody `json:"error"`
}

func isProQuotaExceededError(err any) bool {
	if !isObjectLike(err) {
		return false
	}

	errorString, ok := toJSONString(err)
	if !ok {
		return false
	}

	lowercase := strings.ToLower(errorString)
	return strings.Contains(lowercase, "quota") &&
		(strings.Contains(lowercase, "pro") ||
			strings.Contains(lowercase, "2.5") ||
			strings.Contains(lowercase, "gemini-pro"))
}

func isGenericQuotaExceededError(err any) bool {
	if !isObjectLike(err) {
		return false
	}

	errorString, ok := toJSONString(err)
	if !ok {
		return false
	}

	lowercase := strings.ToLower(errorString)
	return strings.Contains(lowercase, "quota") &&
		(strings.Contains(lowercase, "exceeded") ||
			strings.Contains(lowercase, "exhausted") ||
			strings.Contains(lowercase, "limit"))
}

func getRateLimitErrorMessageGoogleFree(fallbackModel string) string {
	if fallbackModel == "" {
		fallbackModel = DEFAULT_GEMINI_FLASH_MODEL
	}
	return fmt.Sprintf(
		"\nPossible quota limitations in place or slow response times detected. Switching to the %s model for the rest of this session.",
		fallbackModel,
	)
}

func getRateLimitErrorMessageGoogleProQuotaFree(currentModel string, fallbackModel string) string {
	if currentModel == "" {
		currentModel = DEFAULT_GEMINI_MODEL
	}
	if fallbackModel == "" {
		fallbackModel = DEFAULT_GEMINI_FLASH_MODEL
	}
	return fmt.Sprintf(
		"\nYou have reached your daily %s quota limit. You will be switched to the %s model for the rest of this session. To increase your limits, upgrade to a Gemini Code Assist Standard or Enterprise plan with higher limits at https://goo.gle/set-up-gemini-code-assist, or use /auth to switch to using a paid API key from AI Studio at https://aistudio.google.com/apikey",
		currentModel,
		fallbackModel,
	)
}

func getRateLimitErrorMessageGoogleGenericQuotaFree() string {
	return "\nYou have reached your daily quota limit. To increase your limits, upgrade to a Gemini Code Assist Standard or Enterprise plan with higher limits at https://goo.gle/set-up-gemini-code-assist, or use /auth to switch to using a paid API key from AI Studio at https://aistudio.google.com/apikey"
}

func getRateLimitErrorMessageGooglePaid(fallbackModel string) string {
	if fallbackModel == "" {
		fallbackModel = DEFAULT_GEMINI_FLASH_MODEL
	}
	return fmt.Sprintf(
		"\nPossible quota limitations in place or slow response times detected. Switching to the %s model for the rest of this session. We appreciate you for choosing Gemini Code Assist and the Gemini CLI.",
		fallbackModel,
	)
}

func getRateLimitErrorMessageGoogleProQuotaPaid(currentModel string, fallbackModel string) string {
	if currentModel == "" {
		currentModel = DEFAULT_GEMINI_MODEL
	}
	if fallbackModel == "" {
		fallbackModel = DEFAULT_GEMINI_FLASH_MODEL
	}
	return fmt.Sprintf(
		"\nYou have reached your daily %s quota limit. You will be switched to the %s model for the rest of this session. We appreciate you for choosing Gemini Code Assist and the Gemini CLI. To continue accessing the %s model today, consider using /auth to switch to using a paid API key from AI Studio at https://aistudio.google.com/apikey",
		currentModel,
		fallbackModel,
		currentModel,
	)
}

func getRateLimitErrorMessageGoogleGenericQuotaPaid(currentModel string) string {
	if currentModel == "" {
		currentModel = DEFAULT_GEMINI_MODEL
	}
	return fmt.Sprintf(
		"\nYou have reached your daily quota limit. We appreciate you for choosing Gemini Code Assist and the Gemini CLI. To continue accessing the %s model today, consider using /auth to switch to using a paid API key from AI Studio at https://aistudio.google.com/apikey",
		currentModel,
	)
}

const RATE_LIMIT_ERROR_MESSAGE_USE_GEMINI = "\nPlease wait and try again later. To increase your limits, request a quota increase through AI Studio, or switch to another /auth method"

const RATE_LIMIT_ERROR_MESSAGE_VERTEX = "\nPlease wait and try again later. To increase your limits, request a quota increase through Vertex, or switch to another /auth method"

func getRateLimitErrorMessageDefault(fallbackModel string) string {
	if fallbackModel == "" {
		fallbackModel = DEFAULT_GEMINI_FLASH_MODEL
	}
	return fmt.Sprintf(
		"\nPossible quota limitations in place or slow response times detected. Switching to the %s model for the rest of this session.",
		fallbackModel,
	)
}

func getRateLimitMessage(
	authType *AuthType,
	err any,
	userTier *UserTierId,
	currentModel *string,
	fallbackModel *string,
) string {
	if authType == nil {
		return getRateLimitErrorMessageDefault(stringOrDefault(fallbackModel, DEFAULT_GEMINI_FLASH_MODEL))
	}

	switch *authType {
	case AuthTypeLoginWithGoogle:
		isPaidTier := userTier != nil && (*userTier == UserTierIdLegacy || *userTier == UserTierIdStandard)

		if isProQuotaExceededError(err) {
			if isPaidTier {
				return getRateLimitErrorMessageGoogleProQuotaPaid(
					stringOrDefault(currentModel, DEFAULT_GEMINI_MODEL),
					stringOrDefault(fallbackModel, DEFAULT_GEMINI_FLASH_MODEL),
				)
			}
			return getRateLimitErrorMessageGoogleProQuotaFree(
				stringOrDefault(currentModel, DEFAULT_GEMINI_MODEL),
				stringOrDefault(fallbackModel, DEFAULT_GEMINI_FLASH_MODEL),
			)
		}

		if isGenericQuotaExceededError(err) {
			if isPaidTier {
				return getRateLimitErrorMessageGoogleGenericQuotaPaid(
					stringOrDefault(currentModel, DEFAULT_GEMINI_MODEL),
				)
			}
			return getRateLimitErrorMessageGoogleGenericQuotaFree()
		}

		if isPaidTier {
			return getRateLimitErrorMessageGooglePaid(
				stringOrDefault(fallbackModel, DEFAULT_GEMINI_FLASH_MODEL),
			)
		}
		return getRateLimitErrorMessageGoogleFree(
			stringOrDefault(fallbackModel, DEFAULT_GEMINI_FLASH_MODEL),
		)
	case AuthTypeUseGemini:
		return RATE_LIMIT_ERROR_MESSAGE_USE_GEMINI
	case AuthTypeUseVertexAI:
		return RATE_LIMIT_ERROR_MESSAGE_VERTEX
	default:
		return getRateLimitErrorMessageDefault(stringOrDefault(fallbackModel, DEFAULT_GEMINI_FLASH_MODEL))
	}
}

func ParseAndFormatApiError(
	err any,
	authType *AuthType,
	userTier *UserTierId,
	currentModel *string,
	fallbackModel *string,
) string {
	if parsedStructuredError, ok := parseStructuredError(err); ok {
		text := fmt.Sprintf("[API Error: %s]", parsedStructuredError.Message)
		if parsedStructuredError.Status == 429 {
			text += getRateLimitMessage(authType, err, userTier, currentModel, fallbackModel)
		}
		return text
	}

	errorString, ok := err.(string)
	if !ok {
		return "[API Error: An unknown error occurred.]"
	}

	jsonStart := strings.Index(errorString, "{")
	if jsonStart == -1 {
		return fmt.Sprintf("[API Error: %s]", errorString)
	}

	jsonString := errorString[jsonStart:]
	parsedAPIError, ok := parseAPIErrorFromJSON(jsonString)
	if !ok {
		return fmt.Sprintf("[API Error: %s]", errorString)
	}

	finalMessage := parsedAPIError.Error.Message
	if nestedAPIError, nestedOK := parseAPIErrorFromJSON(finalMessage); nestedOK {
		finalMessage = nestedAPIError.Error.Message
	}

	text := fmt.Sprintf(
		"[API Error: %s (Status: %s)]",
		finalMessage,
		formatAPIStatus(parsedAPIError.Error.Status),
	)
	if parsedAPIError.Error.Code == 429 {
		text += getRateLimitMessage(authType, parsedAPIError, userTier, currentModel, fallbackModel)
	}
	return text
}

func isApiError(err any) bool {
	_, ok := parseAPIError(err)
	return ok
}

func isStructuredError(err any) bool {
	_, ok := parseStructuredError(err)
	return ok
}

func parseStructuredError(err any) (structuredError, bool) {
	buffer, ok := toJSONBytes(err)
	if !ok {
		return structuredError{}, false
	}

	var parsed structuredError
	if unmarshalErr := json.Unmarshal(buffer, &parsed); unmarshalErr != nil {
		return structuredError{}, false
	}
	if parsed.Message == "" || parsed.Status == 0 {
		return structuredError{}, false
	}
	return parsed, true
}

func parseAPIError(err any) (apiErrorEnvelope, bool) {
	buffer, ok := toJSONBytes(err)
	if !ok {
		return apiErrorEnvelope{}, false
	}

	var parsed apiErrorEnvelope
	if unmarshalErr := json.Unmarshal(buffer, &parsed); unmarshalErr != nil {
		return apiErrorEnvelope{}, false
	}
	if parsed.Error == nil || parsed.Error.Message == "" {
		return apiErrorEnvelope{}, false
	}
	return parsed, true
}

func parseAPIErrorFromJSON(value string) (apiErrorEnvelope, bool) {
	var parsed any
	if err := json.Unmarshal([]byte(value), &parsed); err != nil {
		return apiErrorEnvelope{}, false
	}
	return parseAPIError(parsed)
}

func formatAPIStatus(status any) string {
	switch typed := status.(type) {
	case nil:
		return ""
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(typed), 'f', -1, 32)
	case int:
		return strconv.Itoa(typed)
	case int8:
		return strconv.FormatInt(int64(typed), 10)
	case int16:
		return strconv.FormatInt(int64(typed), 10)
	case int32:
		return strconv.FormatInt(int64(typed), 10)
	case int64:
		return strconv.FormatInt(typed, 10)
	case uint:
		return strconv.FormatUint(uint64(typed), 10)
	case uint8:
		return strconv.FormatUint(uint64(typed), 10)
	case uint16:
		return strconv.FormatUint(uint64(typed), 10)
	case uint32:
		return strconv.FormatUint(uint64(typed), 10)
	case uint64:
		return strconv.FormatUint(typed, 10)
	default:
		return fmt.Sprintf("%v", status)
	}
}

func isObjectLike(value any) bool {
	if value == nil {
		return false
	}

	valueType := reflect.TypeOf(value)
	for valueType.Kind() == reflect.Pointer {
		valueType = valueType.Elem()
	}

	switch valueType.Kind() {
	case reflect.Map, reflect.Struct, reflect.Slice, reflect.Array:
		return true
	default:
		return false
	}
}

func toJSONString(value any) (string, bool) {
	buffer, ok := toJSONBytes(value)
	if !ok {
		return "", false
	}
	return string(buffer), true
}

func toJSONBytes(value any) ([]byte, bool) {
	if value == nil {
		return nil, false
	}

	buffer, err := json.Marshal(value)
	if err != nil {
		return nil, false
	}
	return buffer, true
}

func stringOrDefault(value *string, fallback string) string {
	if value == nil || *value == "" {
		return fallback
	}
	return *value
}
