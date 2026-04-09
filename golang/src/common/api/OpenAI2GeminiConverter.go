/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package api

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// TODO(refactor-go): Consolidate the package-level OpenAI request/response
// mirror types into this file once the temporary placeholders in
// AnthropicRotatingClient.go are removed. This file intentionally reuses the
// existing OpenAIChatCompletionParams/OpenAIChatCompletionResponse names from
// the package and only ports the Gemini-side conversion logic.

var (
	geminiFunctionNameSanitizer = regexp.MustCompile(`[^a-zA-Z0-9_]`)
	geminiDataURLMimePattern    = regexp.MustCompile(`^data:(.*?);base64$`)
)

// OpenAIChatCompletionContentPart mirrors the OpenAI content-part shape used by
// src/common/api/OpenAI2GeminiConverter.ts.
type OpenAIChatCompletionContentPart struct {
	Type     string                              `json:"type"`
	Text     string                              `json:"text,omitempty"`
	ImageURL *OpenAIChatCompletionImageURLDetail `json:"image_url,omitempty"`
}

// OpenAIChatCompletionImageURLDetail mirrors the nested image_url payload used
// by OpenAI-compatible requests.
type OpenAIChatCompletionImageURLDetail struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"`
}

// OpenAIChatCompletionToolChoiceFunction mirrors the function-specific
// tool_choice shape.
type OpenAIChatCompletionToolChoiceFunction struct {
	Name string `json:"name"`
}

// OpenAIChatCompletionToolChoice mirrors the object-shaped tool_choice value.
type OpenAIChatCompletionToolChoice struct {
	Type     string                                 `json:"type"`
	Function OpenAIChatCompletionToolChoiceFunction `json:"function"`
}

// GeminiRequest mirrors src/common/api/OpenAI2GeminiConverter.ts GeminiRequest.
type GeminiRequest struct {
	Model            string                  `json:"model"`
	Contents         []GeminiRequestContent  `json:"contents"`
	Tools            []GeminiTool            `json:"tools,omitempty"`
	GenerationConfig *GeminiGenerationConfig `json:"generationConfig,omitempty"`
}

type GeminiRequestContent struct {
	Role  string              `json:"role,omitempty"`
	Parts []GeminiRequestPart `json:"parts"`
}

type GeminiRequestPart struct {
	Text       string            `json:"text,omitempty"`
	InlineData *GeminiInlineData `json:"inlineData,omitempty"`
}

type GeminiInlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type GeminiTool struct {
	FunctionDeclarations []GeminiFunctionDeclaration `json:"functionDeclarations"`
}

type GeminiFunctionDeclaration struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Parameters  any    `json:"parameters,omitempty"`
}

type GeminiGenerationConfig struct {
	ResponseModalities []string `json:"responseModalities,omitempty"`
	MaxOutputTokens    *int     `json:"maxOutputTokens,omitempty"`
	Temperature        *float64 `json:"temperature,omitempty"`
}

type geminiResponse struct {
	Candidates    []geminiCandidate   `json:"candidates"`
	UsageMetadata geminiUsageMetadata `json:"usageMetadata"`
}

type geminiCandidate struct {
	Content      *geminiResponseContent `json:"content,omitempty"`
	FinishReason string                 `json:"finishReason,omitempty"`
}

type geminiResponseContent struct {
	Parts []geminiResponsePart `json:"parts,omitempty"`
}

type geminiResponsePart struct {
	Text       string            `json:"text,omitempty"`
	InlineData *GeminiInlineData `json:"inlineData,omitempty"`
}

type geminiUsageMetadata struct {
	PromptTokenCount     int `json:"promptTokenCount"`
	CandidatesTokenCount int `json:"candidatesTokenCount"`
	TotalTokenCount      int `json:"totalTokenCount"`
}

// OpenAI2GeminiConverter mirrors
// src/common/api/OpenAI2GeminiConverter.ts OpenAI2GeminiConverter.
type OpenAI2GeminiConverter struct {
	config ConverterConfig
}

var _ ProtocolConverter[OpenAIChatCompletionParams, GeminiRequest, OpenAIChatCompletionResponse] = (*OpenAI2GeminiConverter)(nil)

// NewOpenAI2GeminiConverter mirrors the TypeScript constructor.
func NewOpenAI2GeminiConverter(config *ConverterConfig) *OpenAI2GeminiConverter {
	resolvedConfig := ConverterConfig{
		DefaultModel: "gemini-1.5-flash",
	}

	if config != nil {
		if config.DefaultModel != "" {
			resolvedConfig.DefaultModel = config.DefaultModel
		}
		if config.ModelMapping != nil {
			resolvedConfig.ModelMapping = config.ModelMapping
		}
		if config.Options != nil {
			resolvedConfig.Options = config.Options
		}
	}

	return &OpenAI2GeminiConverter{
		config: resolvedConfig,
	}
}

// SanitizeGeminiFunctionName normalizes tool names to Gemini's
// ^[a-zA-Z_][a-zA-Z0-9_]*$ requirement.
func SanitizeGeminiFunctionName(name string) string {
	sanitized := geminiFunctionNameSanitizer.ReplaceAllString(name, "_")
	if sanitized != "" && sanitized[0] >= '0' && sanitized[0] <= '9' {
		sanitized = "_" + sanitized
	}
	if sanitized == "" {
		return "_unnamed"
	}

	return sanitized
}

// ConvertRequest converts OpenAI chat completion params to Gemini request
// format.
func (c *OpenAI2GeminiConverter) ConvertRequest(params OpenAIChatCompletionParams) GeminiRequest {
	message, ok := firstOpenAIChatCompletionMessage(params)
	if !ok || !hasGeminiConvertibleContent(message.Content) {
		panic("Invalid message format for Gemini conversion")
	}

	parts := buildGeminiRequestParts(message.Content)

	request := GeminiRequest{
		Model: resolveGeminiModel(params.Model, c.config.DefaultModel),
		Contents: []GeminiRequestContent{
			{
				Role:  "user",
				Parts: parts,
			},
		},
	}

	if shouldRequestGeminiImageOutput(parts) {
		request.GenerationConfig = &GeminiGenerationConfig{
			ResponseModalities: []string{"IMAGE", "TEXT"},
		}
	}

	if len(params.Tools) > 0 {
		functionDeclarations := make([]GeminiFunctionDeclaration, 0, len(params.Tools))
		for _, tool := range params.Tools {
			functionDeclarations = append(functionDeclarations, GeminiFunctionDeclaration{
				Name:        SanitizeGeminiFunctionName(tool.Function.Name),
				Description: tool.Function.Description,
				Parameters:  tool.Function.Parameters,
			})
		}

		request.Tools = []GeminiTool{
			{
				FunctionDeclarations: functionDeclarations,
			},
		}
	}

	return request
}

// ConvertResponse converts a Gemini response back to the OpenAI-compatible chat
// completion shape already mirrored in this package.
func (c *OpenAI2GeminiConverter) ConvertResponse(
	response any,
	requestedModel string,
) OpenAIChatCompletionResponse {
	parsed := decodeGeminiResponse(response)
	now := time.Now()

	result := UnifiedChatCompletionResponse{
		ID:      fmt.Sprintf("gemini-%d", now.UnixMilli()),
		Object:  "chat.completion",
		Created: now.Unix(),
		Model:   requestedModel,
		Usage: &UnifiedChatCompletionUsage{
			PromptTokens:     parsed.UsageMetadata.PromptTokenCount,
			CompletionTokens: parsed.UsageMetadata.CandidatesTokenCount,
			TotalTokens:      parsed.UsageMetadata.TotalTokenCount,
		},
	}

	if len(parsed.Candidates) == 0 {
		result.Choices = []UnifiedChatCompletionChoice{}
		return result
	}

	candidate := parsed.Candidates[0]
	content := ""
	images := make([]UnifiedChatCompletionImage, 0)

	if candidate.Content != nil {
		for _, part := range candidate.Content.Parts {
			if part.Text != "" {
				content += part.Text
			}
			if part.InlineData != nil {
				images = append(images, UnifiedChatCompletionImage{
					Type: "image_url",
					ImageURL: UnifiedChatCompletionImageURL{
						URL: fmt.Sprintf(
							"data:%s;base64,%s",
							part.InlineData.MimeType,
							part.InlineData.Data,
						),
					},
				})
			}
		}
	}

	message := UnifiedChatCompletionMessage{
		Role:    "assistant",
		Content: content,
	}
	if message.Content == "" {
		message.Content = "Image generated successfully."
	}
	if len(images) > 0 {
		message.Images = images
	}

	result.Choices = []UnifiedChatCompletionChoice{
		{
			Index:        0,
			Message:      message,
			FinishReason: c.mapFinishReason(candidate.FinishReason),
		},
	}

	return result
}

func firstOpenAIChatCompletionMessage(params OpenAIChatCompletionParams) (OpenAIChatCompletionMessage, bool) {
	if len(params.Messages) == 0 {
		return OpenAIChatCompletionMessage{}, false
	}

	return params.Messages[0], true
}

func hasGeminiConvertibleContent(content any) bool {
	switch value := content.(type) {
	case nil:
		return false
	case string:
		return value != ""
	default:
		return true
	}
}

func buildGeminiRequestParts(content any) []GeminiRequestPart {
	if textContent, ok := content.(string); ok {
		return []GeminiRequestPart{
			{
				Text: textContent,
			},
		}
	}

	inputParts := decodeOpenAIContentParts(content)
	parts := make([]GeminiRequestPart, 0, len(inputParts))

	for _, part := range inputParts {
		if part.Type == "text" && part.Text != "" {
			parts = append(parts, GeminiRequestPart{
				Text: part.Text,
			})
			continue
		}

		if part.Type != "image_url" || part.ImageURL == nil || part.ImageURL.URL == "" {
			continue
		}

		imageURL := part.ImageURL.URL
		if strings.HasPrefix(imageURL, "data:") {
			parts = append(parts, GeminiRequestPart{
				InlineData: buildGeminiInlineData(imageURL),
			})
			continue
		}

		if strings.HasPrefix(imageURL, "http") {
			panic("HTTP image URLs not yet supported in Gemini integration. Please use base64 data URLs.")
		}
	}

	return parts
}

func decodeOpenAIContentParts(content any) []OpenAIChatCompletionContentPart {
	switch value := content.(type) {
	case []OpenAIChatCompletionContentPart:
		return value
	case []any:
		parsed := make([]OpenAIChatCompletionContentPart, 0, len(value))
		for _, item := range value {
			parsed = append(parsed, decodeOpenAIContentPart(item))
		}
		return parsed
	default:
		data, err := json.Marshal(content)
		if err != nil {
			panic("Invalid message format for Gemini conversion")
		}

		var parsed []OpenAIChatCompletionContentPart
		if err := json.Unmarshal(data, &parsed); err != nil {
			panic("Invalid message format for Gemini conversion")
		}

		return parsed
	}
}

func decodeOpenAIContentPart(value any) OpenAIChatCompletionContentPart {
	part, ok := value.(OpenAIChatCompletionContentPart)
	if ok {
		return part
	}

	data, err := json.Marshal(value)
	if err != nil {
		panic("Invalid message format for Gemini conversion")
	}

	var parsed OpenAIChatCompletionContentPart
	if err := json.Unmarshal(data, &parsed); err != nil {
		panic("Invalid message format for Gemini conversion")
	}

	return parsed
}

func buildGeminiInlineData(imageURL string) *GeminiInlineData {
	mimeInfo, base64Data, hasData := strings.Cut(imageURL, ",")
	if !hasData {
		mimeInfo = imageURL
		base64Data = ""
	}

	mimeType := "image/png"
	matches := geminiDataURLMimePattern.FindStringSubmatch(mimeInfo)
	if len(matches) > 1 && matches[1] != "" {
		mimeType = matches[1]
	}

	return &GeminiInlineData{
		MimeType: mimeType,
		Data:     base64Data,
	}
}

func shouldRequestGeminiImageOutput(parts []GeminiRequestPart) bool {
	for _, part := range parts {
		if part.Text == "" {
			continue
		}

		lowerText := strings.ToLower(part.Text)
		if strings.Contains(lowerText, "generate image") ||
			strings.Contains(lowerText, "create image") ||
			strings.Contains(lowerText, "draw") ||
			strings.Contains(lowerText, "make image") {
			return true
		}
	}

	return false
}

func resolveGeminiModel(requestedModel string, defaultModel string) string {
	if requestedModel != "" {
		return requestedModel
	}
	if defaultModel != "" {
		return defaultModel
	}

	return "gemini-1.5-flash"
}

func decodeGeminiResponse(response any) geminiResponse {
	switch value := response.(type) {
	case geminiResponse:
		return value
	case *geminiResponse:
		if value == nil {
			return geminiResponse{}
		}
		return *value
	case nil:
		return geminiResponse{}
	default:
		data, err := json.Marshal(response)
		if err != nil {
			return geminiResponse{}
		}

		var parsed geminiResponse
		if err := json.Unmarshal(data, &parsed); err != nil {
			return geminiResponse{}
		}

		return parsed
	}
}

func (c *OpenAI2GeminiConverter) mapFinishReason(geminiReason string) string {
	switch geminiReason {
	case "STOP":
		return "stop"
	case "MAX_TOKENS":
		return "length"
	case "SAFETY", "RECITATION":
		return "content_filter"
	default:
		return "stop"
	}
}
