/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"reflect"
	"regexp"
	"sort"
	"strings"
)

type ProtocolType string

const (
	ProtocolTypeOpenAI    ProtocolType = "openai"
	ProtocolTypeGemini    ProtocolType = "gemini"
	ProtocolTypeAnthropic ProtocolType = "anthropic"
	ProtocolTypeUnknown   ProtocolType = "unknown"
)

type ProtocolDetectionMetadata struct {
	Models       []string `json:"models,omitempty"`
	APIVersion   *string  `json:"apiVersion,omitempty"`
	ProviderName *string  `json:"providerName,omitempty"`
}

type ProtocolDetectionResult struct {
	Protocol     ProtocolType               `json:"protocol"`
	Success      bool                       `json:"success"`
	Confidence   int                        `json:"confidence"`
	Latency      *int                       `json:"latency,omitempty"`
	Error        *string                    `json:"error,omitempty"`
	FixedBaseURL *string                    `json:"fixedBaseUrl,omitempty"`
	Metadata     *ProtocolDetectionMetadata `json:"metadata,omitempty"`
}

type MultiKeyTestDetail struct {
	Index     int     `json:"index"`
	MaskedKey string  `json:"maskedKey"`
	Valid     bool    `json:"valid"`
	Error     *string `json:"error,omitempty"`
	Latency   *int    `json:"latency,omitempty"`
}

type MultiKeyTestResult struct {
	Total   int                  `json:"total"`
	Valid   int                  `json:"valid"`
	Invalid int                  `json:"invalid"`
	Details []MultiKeyTestDetail `json:"details"`
}

type ProtocolDetectionRequest struct {
	BaseURL           string        `json:"baseUrl"`
	APIKey            string        `json:"apiKey"`
	Timeout           *int          `json:"timeout,omitempty"`
	TestAllKeys       *bool         `json:"testAllKeys,omitempty"`
	PreferredProtocol *ProtocolType `json:"preferredProtocol,omitempty"`
}

type ProtocolDetectionSuggestionType string

const (
	ProtocolDetectionSuggestionTypeSwitchPlatform ProtocolDetectionSuggestionType = "switch_platform"
	ProtocolDetectionSuggestionTypeFixURL         ProtocolDetectionSuggestionType = "fix_url"
	ProtocolDetectionSuggestionTypeCheckKey       ProtocolDetectionSuggestionType = "check_key"
	ProtocolDetectionSuggestionTypeNone           ProtocolDetectionSuggestionType = "none"
)

type ProtocolDetectionSuggestion struct {
	Type              ProtocolDetectionSuggestionType `json:"type"`
	Message           string                          `json:"message"`
	SuggestedPlatform *string                         `json:"suggestedPlatform,omitempty"`
	I18nKey           *string                         `json:"i18nKey,omitempty"`
	I18nParams        map[string]string               `json:"i18nParams,omitempty"`
}

type ProtocolDetectionResponse struct {
	Success        bool                         `json:"success"`
	Protocol       ProtocolType                 `json:"protocol"`
	Confidence     int                          `json:"confidence"`
	Error          *string                      `json:"error,omitempty"`
	FixedBaseURL   *string                      `json:"fixedBaseUrl,omitempty"`
	Suggestion     *ProtocolDetectionSuggestion `json:"suggestion,omitempty"`
	MultiKeyResult *MultiKeyTestResult          `json:"multiKeyResult,omitempty"`
	Models         []string                     `json:"models,omitempty"`
}

type ProtocolEndpointMethod string

const (
	ProtocolEndpointMethodGet  ProtocolEndpointMethod = "GET"
	ProtocolEndpointMethodPost ProtocolEndpointMethod = "POST"
)

type HeadersBuilder func(apiKey string) map[string]string

type ResponseValidator func(response any, status int) bool

type ProtocolEndpoint struct {
	Path      string
	Method    ProtocolEndpointMethod
	Headers   HeadersBuilder
	Body      any
	Validator ResponseValidator
}

type ProtocolSignature struct {
	Protocol    ProtocolType
	Endpoints   []ProtocolEndpoint
	KeyPattern  *regexp.Regexp
	URLPatterns []*regexp.Regexp
}

type ThirdPartyKeyPattern struct {
	Pattern  *regexp.Regexp
	Name     string
	Protocol ProtocolType
}

var ProtocolSignatures = []ProtocolSignature{
	{
		Protocol:   ProtocolTypeGemini,
		KeyPattern: regexp.MustCompile(`^AIza[A-Za-z0-9_-]{35}$`),
		URLPatterns: []*regexp.Regexp{
			regexp.MustCompile(`generativelanguage\.googleapis\.com`),
			regexp.MustCompile(`aiplatform\.googleapis\.com`),
			regexp.MustCompile(`gemini\.google\.com`),
			regexp.MustCompile(`aistudio\.google\.com`),
		},
		Endpoints: []ProtocolEndpoint{
			{
				Path:    "/v1beta/models",
				Method:  ProtocolEndpointMethodGet,
				Headers: func(_ string) map[string]string { return map[string]string{} },
				Validator: func(response any, status int) bool {
					if status != 200 {
						return false
					}

					return hasArrayField(response, "models")
				},
			},
			{
				Path:    "/v1/models",
				Method:  ProtocolEndpointMethodGet,
				Headers: func(_ string) map[string]string { return map[string]string{} },
				Validator: func(response any, status int) bool {
					if status != 200 {
						return false
					}

					return hasArrayField(response, "models")
				},
			},
		},
	},
	{
		Protocol:   ProtocolTypeOpenAI,
		KeyPattern: regexp.MustCompile(`^sk-[A-Za-z0-9-_]{20,}$`),
		URLPatterns: []*regexp.Regexp{
			regexp.MustCompile(`api\.openai\.com`),
			regexp.MustCompile(`\.openai\.azure\.com`),
			regexp.MustCompile(`api\.deepseek\.com`),
			regexp.MustCompile(`api\.moonshot\.cn`),
			regexp.MustCompile(`api\.moonshot\.ai`),
			regexp.MustCompile(`api\.mistral\.ai`),
			regexp.MustCompile(`api\.groq\.com`),
			regexp.MustCompile(`openrouter\.ai`),
			regexp.MustCompile(`api\.together\.xyz`),
			regexp.MustCompile(`api\.perplexity\.ai`),
			regexp.MustCompile(`dashscope\.aliyuncs\.com`),
			regexp.MustCompile(`aip\.baidubce\.com`),
			regexp.MustCompile(`ark\.cn-beijing\.volces\.com`),
			regexp.MustCompile(`open\.bigmodel\.cn`),
			regexp.MustCompile(`api\.siliconflow\.cn`),
			regexp.MustCompile(`api\.siliconflow\.com`),
			regexp.MustCompile(`api\.lingyiwanwu\.com`),
			regexp.MustCompile(`api\.minimaxi\.com`),
			regexp.MustCompile(`api\.minimax\.io`),
			regexp.MustCompile(`platform\.minimaxi\.com`),
			regexp.MustCompile(`localhost`),
			regexp.MustCompile(`127\.0\.0\.1`),
			regexp.MustCompile(`0\.0\.0\.0`),
		},
		Endpoints: []ProtocolEndpoint{
			{
				Path:   "/models",
				Method: ProtocolEndpointMethodGet,
				Headers: func(apiKey string) map[string]string {
					return map[string]string{
						"Authorization": "Bearer " + apiKey,
					}
				},
				Validator: func(response any, status int) bool {
					if status != 200 {
						return false
					}

					return hasArrayField(response, "data")
				},
			},
			{
				Path:   "/v1/models",
				Method: ProtocolEndpointMethodGet,
				Headers: func(apiKey string) map[string]string {
					return map[string]string{
						"Authorization": "Bearer " + apiKey,
					}
				},
				Validator: func(response any, status int) bool {
					if status != 200 {
						return false
					}

					return hasArrayField(response, "data")
				},
			},
		},
	},
	{
		Protocol:   ProtocolTypeAnthropic,
		KeyPattern: regexp.MustCompile(`^sk-ant-[A-Za-z0-9-]{80,}$`),
		URLPatterns: []*regexp.Regexp{
			regexp.MustCompile(`api\.anthropic\.com`),
			regexp.MustCompile(`claude\.ai`),
		},
		Endpoints: []ProtocolEndpoint{
			{
				Path:   "/v1/messages",
				Method: ProtocolEndpointMethodPost,
				Headers: func(apiKey string) map[string]string {
					return map[string]string{
						"x-api-key":         apiKey,
						"anthropic-version": "2023-06-01",
						"Content-Type":      "application/json",
					}
				},
				Body: map[string]any{
					"model":      "claude-3-haiku-20240307",
					"max_tokens": 1,
					"messages": []map[string]string{
						{
							"role":    "user",
							"content": "test",
						},
					},
				},
				Validator: func(_ any, status int) bool {
					return status == 200 || status == 400
				},
			},
		},
	},
}

var ThirdPartyKeyPatterns = []ThirdPartyKeyPattern{
	{
		Pattern:  regexp.MustCompile(`^sk-[A-Za-z0-9-_]{20,}$`),
		Name:     "OpenAI/Compatible",
		Protocol: ProtocolTypeOpenAI,
	},
	{
		Pattern:  regexp.MustCompile(`^AIza[A-Za-z0-9_-]{35}$`),
		Name:     "Google/Gemini",
		Protocol: ProtocolTypeGemini,
	},
	{
		Pattern:  regexp.MustCompile(`^sk-ant-[A-Za-z0-9-]{80,}$`),
		Name:     "Anthropic",
		Protocol: ProtocolTypeAnthropic,
	},
	{
		Pattern:  regexp.MustCompile(`^gsk_[A-Za-z0-9]{52}$`),
		Name:     "Groq",
		Protocol: ProtocolTypeOpenAI,
	},
	{
		Pattern:  regexp.MustCompile(`^pplx-[A-Za-z0-9]{48}$`),
		Name:     "Perplexity",
		Protocol: ProtocolTypeOpenAI,
	},
	{
		Pattern:  regexp.MustCompile(`^[A-Za-z0-9]{32}$`),
		Name:     "DeepSeek/Moonshot",
		Protocol: ProtocolTypeOpenAI,
	},
	{
		Pattern:  regexp.MustCompile(`^[A-Za-z0-9]{64}$`),
		Name:     "SiliconFlow/Together",
		Protocol: ProtocolTypeOpenAI,
	},
}

var APIPathSuffixes = []string{
	"/v1beta/models",
	"/v1/models",
	"/models",
	"/v1/chat/completions",
	"/chat/completions",
	"/v1/completions",
	"/completions",
	"/v1/embeddings",
	"/embeddings",
	"/v1/messages",
	"/messages",
}

func ParseAPIKeys(apiKeyString string) []string {
	if apiKeyString == "" {
		return []string{}
	}

	parts := strings.FieldsFunc(apiKeyString, func(r rune) bool {
		return r == ',' || r == '\n'
	})

	keys := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			keys = append(keys, trimmed)
		}
	}

	return keys
}

func MaskAPIKey(apiKey string) string {
	if len(apiKey) <= 8 {
		return "***"
	}

	return apiKey[:4] + "..." + apiKey[len(apiKey)-4:]
}

func NormalizeBaseURL(baseURL string) string {
	if baseURL == "" {
		return ""
	}

	url := strings.TrimSpace(baseURL)
	return strings.TrimRight(url, "/")
}

func RemoveAPIPathSuffix(baseURL string) *string {
	if baseURL == "" {
		return nil
	}

	url := strings.TrimRight(baseURL, "/")
	suffixes := make([]string, len(APIPathSuffixes))
	copy(suffixes, APIPathSuffixes)
	sort.Slice(suffixes, func(i, j int) bool {
		return len(suffixes[i]) > len(suffixes[j])
	})

	lowerURL := strings.ToLower(url)
	for _, suffix := range suffixes {
		if strings.HasSuffix(lowerURL, strings.ToLower(suffix)) {
			trimmed := strings.TrimRight(url[:len(url)-len(suffix)], "/")
			return stringPtr(trimmed)
		}
	}

	return nil
}

func GuessProtocolFromURL(baseURL string) *ProtocolType {
	url := strings.ToLower(baseURL)

	for _, signature := range ProtocolSignatures {
		for _, pattern := range signature.URLPatterns {
			if pattern.MatchString(url) {
				return protocolPtr(signature.Protocol)
			}
		}
	}

	return nil
}

func GuessProtocolFromKey(apiKey string) *ProtocolType {
	for _, signature := range ProtocolSignatures {
		if signature.KeyPattern != nil && signature.KeyPattern.MatchString(apiKey) {
			return protocolPtr(signature.Protocol)
		}
	}

	for _, pattern := range ThirdPartyKeyPatterns {
		if pattern.Pattern.MatchString(apiKey) {
			return protocolPtr(pattern.Protocol)
		}
	}

	return nil
}

func IdentifyProviderFromKey(apiKey string) *string {
	for _, pattern := range ThirdPartyKeyPatterns {
		if pattern.Pattern.MatchString(apiKey) {
			return stringPtr(pattern.Name)
		}
	}

	return nil
}

func GetProtocolDisplayName(protocol ProtocolType) string {
	switch protocol {
	case ProtocolTypeOpenAI:
		return "OpenAI"
	case ProtocolTypeGemini:
		return "Gemini"
	case ProtocolTypeAnthropic:
		return "Anthropic"
	case ProtocolTypeUnknown:
		return "Unknown"
	default:
		return string(protocol)
	}
}

func GetRecommendedPlatform(protocol ProtocolType) *string {
	switch protocol {
	case ProtocolTypeGemini:
		return stringPtr("gemini")
	case ProtocolTypeAnthropic:
		return stringPtr("Anthropic")
	default:
		return nil
	}
}

func hasArrayField(response any, field string) bool {
	responseMap, ok := response.(map[string]any)
	if !ok {
		return false
	}

	value, exists := responseMap[field]
	if !exists || value == nil {
		return false
	}

	valueType := reflect.TypeOf(value)
	if valueType == nil {
		return false
	}

	return valueType.Kind() == reflect.Slice || valueType.Kind() == reflect.Array
}

func protocolPtr(protocol ProtocolType) *ProtocolType {
	return &protocol
}

func stringPtr(value string) *string {
	return &value
}
