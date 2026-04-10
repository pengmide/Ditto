/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package api

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

// TODO(refactor-go): Move the temporary package-level aliases declared in
// AnthropicRotatingClient.go into this file once the shared Anthropic SDK
// mirror types are ported. This file intentionally reuses the existing
// OpenAIChatCompletionParams/OpenAIChatCompletionResponse/
// AnthropicMessageCreateParams/AnthropicMessage names from the package and
// only implements the current converter logic.

var anthropicDataURLMimePattern = regexp.MustCompile(`^data:(.*?);base64$`)

type anthropicMessageRequestPayload struct {
	Model         string                    `json:"model"`
	MaxTokens     int                       `json:"max_tokens"`
	Messages      []anthropicMessageParam   `json:"messages"`
	System        string                    `json:"system,omitempty"`
	Temperature   *float64                  `json:"temperature,omitempty"`
	TopP          *float64                  `json:"top_p,omitempty"`
	StopSequences []string                  `json:"stop_sequences,omitempty"`
	Tools         []anthropicToolDefinition `json:"tools,omitempty"`
}

type anthropicMessageParam struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type anthropicContentBlockParam struct {
	Type   string                `json:"type"`
	Text   string                `json:"text,omitempty"`
	Source *anthropicImageSource `json:"source,omitempty"`
}

type anthropicImageSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

type anthropicToolDefinition struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema any    `json:"input_schema"`
}

type anthropicToolInputSchema struct {
	Type       string         `json:"type"`
	Properties map[string]any `json:"properties"`
}

type anthropicMessageResponsePayload struct {
	ID         string                          `json:"id"`
	Content    []anthropicResponseContentBlock `json:"content"`
	StopReason string                          `json:"stop_reason"`
	Usage      anthropicUsage                  `json:"usage"`
}

type anthropicResponseContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

type anthropicUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// OpenAI2AnthropicConverter mirrors
// src/common/api/OpenAI2AnthropicConverter.ts OpenAI2AnthropicConverter.
type OpenAI2AnthropicConverter struct {
	config ConverterConfig
}

var _ ProtocolConverter[OpenAIChatCompletionParams, AnthropicMessageCreateParams, OpenAIChatCompletionResponse] = (*OpenAI2AnthropicConverter)(nil)

// NewOpenAI2AnthropicConverter mirrors the TypeScript constructor.
func NewOpenAI2AnthropicConverter(config *ConverterConfig) *OpenAI2AnthropicConverter {
	resolvedConfig := ConverterConfig{
		DefaultModel: "claude-sonnet-4-20250514",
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

	return &OpenAI2AnthropicConverter{
		config: resolvedConfig,
	}
}

// ConvertRequest converts OpenAI chat completion params to Anthropic message
// request format.
func (c *OpenAI2AnthropicConverter) ConvertRequest(
	params OpenAIChatCompletionParams,
) AnthropicMessageCreateParams {
	var systemMessage string
	messages := make([]anthropicMessageParam, 0, len(params.Messages))

	for _, msg := range params.Messages {
		switch msg.Role {
		case "system":
			systemMessage = c.extractTextContent(msg.Content)
		case "user", "assistant":
			messages = append(messages, anthropicMessageParam{
				Role:    msg.Role,
				Content: c.convertMessageContent(msg.Content),
			})
		}
	}

	request := anthropicMessageRequestPayload{
		Model:     c.resolveRequestModel(params.Model),
		MaxTokens: resolveAnthropicMaxTokens(params.MaxTokens),
		Messages:  c.ensureAlternatingMessages(messages),
	}

	if systemMessage != "" {
		request.System = systemMessage
	}
	if params.Temperature != nil {
		request.Temperature = params.Temperature
	}
	if params.TopP != nil {
		request.TopP = params.TopP
	}
	if stopSequences, ok := normalizeAnthropicStopSequences(params.Stop); ok {
		request.StopSequences = stopSequences
	}
	if len(params.Tools) > 0 {
		request.Tools = make([]anthropicToolDefinition, 0, len(params.Tools))
		for _, tool := range params.Tools {
			request.Tools = append(request.Tools, anthropicToolDefinition{
				Name:        tool.Function.Name,
				Description: tool.Function.Description,
				InputSchema: resolveAnthropicToolInputSchema(tool.Function.Parameters),
			})
		}
	}

	return request
}

// ConvertResponse converts an Anthropic message response back to the
// OpenAI-compatible chat completion shape used in this package.
func (c *OpenAI2AnthropicConverter) ConvertResponse(
	response AnthropicMessage,
	requestedModel string,
) OpenAIChatCompletionResponse {
	anthropicResponse := decodeAnthropicMessageResponse(response)

	content := ""
	for _, block := range anthropicResponse.Content {
		if block.Type == "text" {
			content += block.Text
		}
	}

	return UnifiedChatCompletionResponse{
		ID:      anthropicResponse.ID,
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   requestedModel,
		Choices: []UnifiedChatCompletionChoice{
			{
				Index: 0,
				Message: UnifiedChatCompletionMessage{
					Role:    "assistant",
					Content: content,
				},
				FinishReason: c.mapStopReason(anthropicResponse.StopReason),
			},
		},
		Usage: &UnifiedChatCompletionUsage{
			PromptTokens:     anthropicResponse.Usage.InputTokens,
			CompletionTokens: anthropicResponse.Usage.OutputTokens,
			TotalTokens:      anthropicResponse.Usage.InputTokens + anthropicResponse.Usage.OutputTokens,
		},
	}
}

func (c *OpenAI2AnthropicConverter) extractTextContent(content any) string {
	if textContent, ok := content.(string); ok {
		return textContent
	}

	parts := decodeOpenAIContentPartsForAnthropic(content)
	textParts := make([]string, 0, len(parts))
	for _, part := range parts {
		if part.Type == "text" && part.Text != "" {
			textParts = append(textParts, part.Text)
		}
	}

	return strings.Join(textParts, "\n")
}

func (c *OpenAI2AnthropicConverter) convertMessageContent(content any) any {
	if textContent, ok := content.(string); ok {
		return textContent
	}

	parts := decodeOpenAIContentPartsForAnthropic(content)
	contentBlocks := make([]anthropicContentBlockParam, 0, len(parts))

	for _, part := range parts {
		if part.Type == "text" && part.Text != "" {
			contentBlocks = append(contentBlocks, anthropicContentBlockParam{
				Type: "text",
				Text: part.Text,
			})
			continue
		}

		if part.Type != "image_url" || part.ImageURL == nil || part.ImageURL.URL == "" {
			continue
		}

		imageURL := part.ImageURL.URL
		if strings.HasPrefix(imageURL, "data:") {
			contentBlocks = append(contentBlocks, anthropicContentBlockParam{
				Type:   "image",
				Source: buildAnthropicBase64ImageSource(imageURL),
			})
			continue
		}

		if strings.HasPrefix(imageURL, "http") {
			contentBlocks = append(contentBlocks, anthropicContentBlockParam{
				Type: "image",
				Source: &anthropicImageSource{
					Type: "url",
					URL:  imageURL,
				},
			})
		}
	}

	if len(contentBlocks) == 1 && contentBlocks[0].Type == "text" {
		return contentBlocks[0].Text
	}

	return contentBlocks
}

func (c *OpenAI2AnthropicConverter) ensureAlternatingMessages(
	messages []anthropicMessageParam,
) []anthropicMessageParam {
	if len(messages) == 0 {
		return []anthropicMessageParam{}
	}

	result := make([]anthropicMessageParam, 0, len(messages))
	for _, msg := range messages {
		if len(result) > 0 && result[len(result)-1].Role == msg.Role {
			lastIndex := len(result) - 1
			lastContent := result[lastIndex].Content
			newContent := msg.Content

			lastString, lastIsString := lastContent.(string)
			newString, newIsString := newContent.(string)
			if lastIsString && newIsString {
				result[lastIndex].Content = lastString + "\n" + newString
				continue
			}

			lastArray := anthropicContentToArray(lastContent)
			newArray := anthropicContentToArray(newContent)
			result[lastIndex].Content = append(lastArray, newArray...)
			continue
		}

		result = append(result, anthropicMessageParam{
			Role:    msg.Role,
			Content: msg.Content,
		})
	}

	if len(result) > 0 && result[0].Role != "user" {
		result = append([]anthropicMessageParam{
			{
				Role:    "user",
				Content: "Continue the conversation.",
			},
		}, result...)
	}

	return result
}

func (c *OpenAI2AnthropicConverter) mapStopReason(stopReason string) string {
	switch stopReason {
	case "end_turn":
		return "stop"
	case "max_tokens":
		return "length"
	case "stop_sequence":
		return "stop"
	case "tool_use":
		return "tool_calls"
	default:
		return "stop"
	}
}

func (c *OpenAI2AnthropicConverter) resolveRequestModel(requestModel string) string {
	if c.config.DefaultModel != "" {
		return c.config.DefaultModel
	}
	if requestModel != "" {
		return requestModel
	}

	return "claude-sonnet-4-20250514"
}

func resolveAnthropicMaxTokens(maxTokens *int) int {
	if maxTokens != nil {
		return *maxTokens
	}

	return 4096
}

func normalizeAnthropicStopSequences(stop any) ([]string, bool) {
	switch value := stop.(type) {
	case nil:
		return nil, false
	case string:
		if value == "" {
			return nil, false
		}
		return []string{value}, true
	case []string:
		return value, true
	case []any:
		sequences := make([]string, 0, len(value))
		for _, item := range value {
			text, ok := item.(string)
			if !ok {
				return nil, false
			}
			sequences = append(sequences, text)
		}
		return sequences, true
	default:
		return nil, false
	}
}

func resolveAnthropicToolInputSchema(parameters any) any {
	if parameters != nil {
		return parameters
	}

	return anthropicToolInputSchema{
		Type:       "object",
		Properties: map[string]any{},
	}
}

func buildAnthropicBase64ImageSource(imageURL string) *anthropicImageSource {
	mimeInfo, base64Data, hasData := strings.Cut(imageURL, ",")
	if !hasData {
		mimeInfo = imageURL
		base64Data = ""
	}

	mediaType := "image/png"
	matches := anthropicDataURLMimePattern.FindStringSubmatch(mimeInfo)
	if len(matches) > 1 && matches[1] != "" {
		mediaType = matches[1]
	}

	return &anthropicImageSource{
		Type:      "base64",
		MediaType: mediaType,
		Data:      base64Data,
	}
}

func anthropicContentToArray(content any) []anthropicContentBlockParam {
	if textContent, ok := content.(string); ok {
		return []anthropicContentBlockParam{
			{
				Type: "text",
				Text: textContent,
			},
		}
	}

	return decodeAnthropicContentBlocks(content)
}

func decodeOpenAIContentPartsForAnthropic(content any) []OpenAIChatCompletionContentPart {
	switch value := content.(type) {
	case []OpenAIChatCompletionContentPart:
		return value
	case []any:
		parts := make([]OpenAIChatCompletionContentPart, 0, len(value))
		for _, item := range value {
			parts = append(parts, decodeSingleOpenAIContentPart(item))
		}
		return parts
	default:
		data, err := json.Marshal(content)
		if err != nil {
			return []OpenAIChatCompletionContentPart{}
		}

		var parts []OpenAIChatCompletionContentPart
		if err := json.Unmarshal(data, &parts); err != nil {
			return []OpenAIChatCompletionContentPart{}
		}

		return parts
	}
}

func decodeSingleOpenAIContentPart(value any) OpenAIChatCompletionContentPart {
	typedPart, ok := value.(OpenAIChatCompletionContentPart)
	if ok {
		return typedPart
	}

	data, err := json.Marshal(value)
	if err != nil {
		return OpenAIChatCompletionContentPart{}
	}

	var decodedPart OpenAIChatCompletionContentPart
	if err := json.Unmarshal(data, &decodedPart); err != nil {
		return OpenAIChatCompletionContentPart{}
	}

	return decodedPart
}

func decodeAnthropicContentBlocks(content any) []anthropicContentBlockParam {
	switch value := content.(type) {
	case []anthropicContentBlockParam:
		return value
	case []any:
		blocks := make([]anthropicContentBlockParam, 0, len(value))
		for _, item := range value {
			blocks = append(blocks, decodeSingleAnthropicContentBlock(item))
		}
		return blocks
	default:
		data, err := json.Marshal(content)
		if err != nil {
			return []anthropicContentBlockParam{}
		}

		var blocks []anthropicContentBlockParam
		if err := json.Unmarshal(data, &blocks); err != nil {
			return []anthropicContentBlockParam{}
		}

		return blocks
	}
}

func decodeSingleAnthropicContentBlock(value any) anthropicContentBlockParam {
	typedBlock, ok := value.(anthropicContentBlockParam)
	if ok {
		return typedBlock
	}

	data, err := json.Marshal(value)
	if err != nil {
		return anthropicContentBlockParam{}
	}

	var decodedBlock anthropicContentBlockParam
	if err := json.Unmarshal(data, &decodedBlock); err != nil {
		return anthropicContentBlockParam{}
	}

	return decodedBlock
}

func decodeAnthropicMessageResponse(response AnthropicMessage) anthropicMessageResponsePayload {
	switch value := response.(type) {
	case anthropicMessageResponsePayload:
		return value
	case *anthropicMessageResponsePayload:
		if value == nil {
			return anthropicMessageResponsePayload{}
		}
		return *value
	default:
		data, err := json.Marshal(response)
		if err != nil {
			return anthropicMessageResponsePayload{}
		}

		var payload anthropicMessageResponsePayload
		if err := json.Unmarshal(data, &payload); err != nil {
			return anthropicMessageResponsePayload{}
		}

		return payload
	}
}
