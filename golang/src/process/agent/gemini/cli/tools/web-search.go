/**
 * @license
 * Copyright 2025 Google LLC
 * SPDX-License-Identifier: Apache-2.0
 */

package tools

import (
	"errors"
	"fmt"
	"strings"
)

// This file mirrors src/process/agent/gemini/cli/tools/web-search.ts.
//
// TODO(refactor-go): Replace the file-local placeholder types and hook
// variables below with direct Go mirrors of the corresponding
// @office-ai/aioncli-core and @google/genai exports once they are available in
// this repository.

type GroundingChunkWeb struct {
	URI   *string `json:"uri,omitempty"`
	Title *string `json:"title,omitempty"`
}

type GroundingChunkItem struct {
	Web *GroundingChunkWeb `json:"web,omitempty"`
}

type GroundingSupportSegment struct {
	StartIndex int     `json:"startIndex"`
	EndIndex   int     `json:"endIndex"`
	Text       *string `json:"text,omitempty"`
}

type GroundingSupportItem struct {
	Segment               *GroundingSupportSegment `json:"segment,omitempty"`
	GroundingChunkIndices []int                    `json:"groundingChunkIndices,omitempty"`
	ConfidenceScores      []float64                `json:"confidenceScores,omitempty"`
}

type WebSearchToolParams struct {
	Query string `json:"query"`
}

type WebSearchToolResult struct {
	ToolResult
	Sources []GroundingChunkItem `json:"sources,omitempty"`
}

func (r WebSearchToolResult) AsToolResult() ToolResult {
	return r.ToolResult
}

type WebSearchConfig interface {
	GetGeminiClient() WebSearchGeminiClient
}

type WebSearchGeminiClient interface {
	GenerateContent(
		config WebSearchModelConfig,
		contents []WebSearchContent,
		signal AbortSignal,
		role LlmRole,
	) (WebSearchGenerateContentResponse, error)
}

type LlmRole string

const (
	LlmRoleUtilityTool LlmRole = "UTILITY_TOOL"
	WebSearchToolName  string  = "gemini_web_search"
)

type WebSearchModelConfig struct {
	Model string `json:"model"`
}

type WebSearchPart struct {
	Text string `json:"text"`
}

type WebSearchContent struct {
	Role  string          `json:"role"`
	Parts []WebSearchPart `json:"parts"`
}

type WebSearchGenerateContentResponse struct {
	Text       string               `json:"text,omitempty"`
	Candidates []WebSearchCandidate `json:"candidates,omitempty"`
}

type WebSearchCandidate struct {
	GroundingMetadata *WebSearchGroundingMetadata `json:"groundingMetadata,omitempty"`
}

type WebSearchGroundingMetadata struct {
	GroundingChunks []GroundingChunkItem `json:"groundingChunks,omitempty"`
}

var webSearchGetResponseText = func(response WebSearchGenerateContentResponse) string {
	// TODO(refactor-go): Wire getResponseText(response) from aioncli-core.
	return response.Text
}

var webSearchGetErrorMessage = func(err error) string {
	// TODO(refactor-go): Wire getErrorMessage(error) from aioncli-core.
	if err == nil {
		return ""
	}

	return err.Error()
}

type WebSearchTool struct {
	*BaseDeclarativeTool[WebSearchToolParams, WebSearchToolResult]
	dedicatedConfig WebSearchConfig
}

func NewWebSearchTool(dedicatedConfig WebSearchConfig, messageBus any) *WebSearchTool {
	_ = messageBus

	tool := &WebSearchTool{
		dedicatedConfig: dedicatedConfig,
	}

	tool.BaseDeclarativeTool = NewBaseDeclarativeTool(
		WebSearchToolName,
		"GoogleSearch",
		"Performs a web search using Google Search (via the Gemini API) and returns the results. This tool is useful for finding information on the internet based on a query.",
		KindSearch,
		map[string]any{
			"type": "OBJECT",
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "STRING",
					"description": "The search query to find information on the web.",
				},
			},
			"required": []string{"query"},
		},
		true,
		false,
		func(params WebSearchToolParams) string {
			return tool.ValidateToolParams(params)
		},
		func(params WebSearchToolParams) (ToolInvocation[WebSearchToolParams, WebSearchToolResult], error) {
			return tool.CreateInvocation(params, messageBus, nil, nil), nil
		},
	)

	return tool
}

func (tool *WebSearchTool) ValidateToolParams(params WebSearchToolParams) string {
	if strings.TrimSpace(params.Query) == "" {
		return "The 'query' parameter cannot be empty."
	}

	return ""
}

func (tool *WebSearchTool) CreateInvocation(
	params WebSearchToolParams,
	messageBus any,
	toolName *string,
	toolDisplayName *string,
) *WebSearchInvocation {
	_ = messageBus
	_ = toolName
	_ = toolDisplayName

	return &WebSearchInvocation{
		BaseToolInvocation: BaseToolInvocation[WebSearchToolParams, WebSearchToolResult]{
			ParamsValue: params,
		},
		dedicatedConfig: tool.dedicatedConfig,
	}
}

type WebSearchInvocation struct {
	BaseToolInvocation[WebSearchToolParams, WebSearchToolResult]
	dedicatedConfig WebSearchConfig
}

func (invocation *WebSearchInvocation) GetDescription() string {
	if invocation == nil {
		return ""
	}

	return fmt.Sprintf(`Searching the web for: "%s"`, invocation.Params().Query)
}

func (invocation *WebSearchInvocation) ToolLocations() []ToolLocation {
	return []ToolLocation{}
}

func (invocation *WebSearchInvocation) ShouldConfirmExecute(
	_abortSignal AbortSignal,
) (ToolCallConfirmationDetails, bool, error) {
	return nil, false, nil
}

func (invocation *WebSearchInvocation) Execute(
	signal AbortSignal,
	updateOutput func(output string),
) (WebSearchToolResult, error) {
	if isWebSearchSignalAborted(signal) {
		return WebSearchToolResult{
			ToolResult: ToolResult{
				LlmContent:    "Web search was cancelled by user before it could start.",
				ReturnDisplay: "Operation cancelled by user.",
			},
		}, nil
	}

	if invocation == nil {
		return webSearchExecutionFailureResult(errors.New(
			"TODO(refactor-go): WebSearchInvocation is nil",
		)), nil
	}

	query := invocation.Params().Query
	if updateOutput != nil {
		updateOutput(fmt.Sprintf(`Searching the web for: "%s"`, query))
	}

	if invocation.dedicatedConfig == nil {
		return webSearchExecutionFailureResult(errors.New(
			"TODO(refactor-go): WebSearchConfig.GetGeminiClient is not wired",
		)), nil
	}

	geminiClient := invocation.dedicatedConfig.GetGeminiClient()
	if geminiClient == nil {
		return webSearchExecutionFailureResult(errors.New(
			"TODO(refactor-go): WebSearchConfig.GetGeminiClient returned nil",
		)), nil
	}

	response, err := geminiClient.GenerateContent(
		WebSearchModelConfig{Model: "web-search"},
		[]WebSearchContent{
			{
				Role: "user",
				Parts: []WebSearchPart{
					{Text: query},
				},
			},
		},
		signal,
		LlmRoleUtilityTool,
	)
	if err != nil {
		if isWebSearchSignalAborted(signal) {
			return WebSearchToolResult{
				ToolResult: ToolResult{
					LlmContent:    "Web search was cancelled by user.",
					ReturnDisplay: "Operation cancelled by user.",
				},
				Sources: []GroundingChunkItem{},
			}, nil
		}

		return webSearchExecutionFailureResult(err), nil
	}

	responseText := webSearchGetResponseText(response)
	sources := webSearchExtractSources(response)

	if responseText == "" {
		errorMsg := "No search results received"
		return WebSearchToolResult{
			ToolResult: ToolResult{
				LlmContent:    fmt.Sprintf("Error: %s", errorMsg),
				ReturnDisplay: errorMsg,
				Error: &ToolResultError{
					Message: errorMsg,
					Type:    toolErrorTypePtr(ToolErrorTypeExecutionFailed),
				},
			},
			Sources: []GroundingChunkItem{},
		}, nil
	}

	displayContent := responseText
	if len(sources) > 0 {
		displayContent += "\n\n**Sources:**\n"
		for index, chunk := range sources {
			if chunk.Web == nil || chunk.Web.URI == nil {
				continue
			}

			if chunk.Web.Title != nil && *chunk.Web.Title != "" {
				displayContent += fmt.Sprintf("%d. [%s](%s)\n", index+1, *chunk.Web.Title, *chunk.Web.URI)
			} else {
				displayContent += fmt.Sprintf("%d. %s\n", index+1, *chunk.Web.URI)
			}
		}
	}

	if updateOutput != nil {
		updateOutput("Search completed successfully")
	}

	return WebSearchToolResult{
		ToolResult: ToolResult{
			LlmContent:    responseText,
			ReturnDisplay: displayContent,
		},
		Sources: sources,
	}, nil
}

func webSearchExtractSources(response WebSearchGenerateContentResponse) []GroundingChunkItem {
	if len(response.Candidates) == 0 {
		return []GroundingChunkItem{}
	}

	groundingMetadata := response.Candidates[0].GroundingMetadata
	if groundingMetadata == nil || len(groundingMetadata.GroundingChunks) == 0 {
		return []GroundingChunkItem{}
	}

	sources := make([]GroundingChunkItem, len(groundingMetadata.GroundingChunks))
	copy(sources, groundingMetadata.GroundingChunks)
	return sources
}

func webSearchExecutionFailureResult(err error) WebSearchToolResult {
	errorMessage := webSearchGetErrorMessage(err)
	return WebSearchToolResult{
		ToolResult: ToolResult{
			LlmContent:    fmt.Sprintf("Error performing web search: %s", errorMessage),
			ReturnDisplay: fmt.Sprintf("Error: %s", errorMessage),
			Error: &ToolResultError{
				Message: errorMessage,
				Type:    toolErrorTypePtr(ToolErrorTypeExecutionFailed),
			},
		},
		Sources: []GroundingChunkItem{},
	}
}

func isWebSearchSignalAborted(signal AbortSignal) bool {
	if signal == nil {
		return false
	}

	type abortSignalWithAbortedMethod interface {
		Aborted() bool
	}

	if typedSignal, ok := signal.(abortSignalWithAbortedMethod); ok {
		return typedSignal.Aborted()
	}

	type abortSignalWithIsAbortedMethod interface {
		IsAborted() bool
	}

	if typedSignal, ok := signal.(abortSignalWithIsAbortedMethod); ok {
		return typedSignal.IsAborted()
	}

	return false
}
