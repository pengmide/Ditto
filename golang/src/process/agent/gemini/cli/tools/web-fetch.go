/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package tools

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// This file mirrors src/process/agent/gemini/cli/tools/web-fetch.ts.
//
// TODO(refactor-go): Replace the file-local placeholder types and hook
// variables below with direct Go mirrors of the corresponding
// @office-ai/aioncli-core, @google/genai, and html-to-text exports once they
// are available in this repository.

const (
	webFetchURLFetchTimeoutMS        = 10000
	webFetchMaxContentLength         = 100000
	webFetchDefaultFlashModel        = "gemini-2.5-flash"
	WebFetchToolName          string = "aionui_web_fetch"
)

type WebFetchToolParams struct {
	URL    string `json:"url"`
	Prompt string `json:"prompt"`
}

type WebFetchGeminiClient interface {
	GenerateContent(
		config WebFetchModelConfig,
		contents []WebFetchContent,
		signal AbortSignal,
		role LlmRole,
	) (WebFetchGenerateContentResponse, error)
}

type WebFetchModelConfig struct {
	Model string `json:"model"`
}

type WebFetchPart struct {
	Text string `json:"text"`
}

type WebFetchContent struct {
	Role  string         `json:"role"`
	Parts []WebFetchPart `json:"parts"`
}

type WebFetchResponsePart struct {
	Text *string `json:"text,omitempty"`
}

type WebFetchCandidateContent struct {
	Parts []WebFetchResponsePart `json:"parts,omitempty"`
}

type WebFetchCandidate struct {
	Content *WebFetchCandidateContent `json:"content,omitempty"`
}

type WebFetchGenerateContentResponse struct {
	Text       string              `json:"text,omitempty"`
	Candidates []WebFetchCandidate `json:"candidates,omitempty"`
}

var webFetchGetResponseText = func(response WebFetchGenerateContentResponse) string {
	if len(response.Candidates) > 0 && response.Candidates[0].Content != nil {
		parts := response.Candidates[0].Content.Parts
		textSegments := make([]string, 0, len(parts))
		for _, part := range parts {
			if part.Text == nil {
				continue
			}
			textSegments = append(textSegments, *part.Text)
		}
		if len(textSegments) > 0 {
			return strings.Join(textSegments, "")
		}
	}

	return response.Text
}

var webFetchGetErrorMessage = func(err error) string {
	if err == nil {
		return ""
	}

	return err.Error()
}

var webFetchConvertHTMLToText = func(html string) (string, error) {
	_ = html
	return "", errors.New(
		"TODO(refactor-go): wire html-to-text convert() for process/agent/gemini/cli/tools/web-fetch.go",
	)
}

type WebFetchTool struct {
	*BaseDeclarativeTool[WebFetchToolParams, ToolResult]
	geminiClient WebFetchGeminiClient
}

func NewWebFetchTool(geminiClient WebFetchGeminiClient, messageBus any) *WebFetchTool {
	tool := &WebFetchTool{
		geminiClient: geminiClient,
	}

	tool.BaseDeclarativeTool = NewBaseDeclarativeTool(
		WebFetchToolName,
		"WebFetch",
		"Fetches content from a specified URL and processes it using an AI model\n- Takes a URL and a prompt as input\n- Fetches the URL content, converts HTML to markdown\n- Processes the content with the prompt using a small, fast model\n- Returns the model's response about the content\n- Use this tool when you need to retrieve and analyze web content\n\nUsage notes:\n  - The URL must be a fully-formed valid URL\n  - The prompt should describe what information you want to extract from the page\n  - This tool is read-only and does not modify any files\n  - Results may be summarized if the content is very large",
		KindFetch,
		map[string]any{
			"type": "OBJECT",
			"properties": map[string]any{
				"url": map[string]any{
					"type":        "STRING",
					"description": "The URL to fetch content from",
				},
				"prompt": map[string]any{
					"type":        "STRING",
					"description": "The prompt to run on the fetched content",
				},
			},
			"required": []string{"url", "prompt"},
		},
		true,
		false,
		func(params WebFetchToolParams) string {
			return tool.ValidateToolParams(params)
		},
		func(params WebFetchToolParams) (ToolInvocation[WebFetchToolParams, ToolResult], error) {
			return tool.CreateInvocation(params, messageBus, nil, nil), nil
		},
	)

	return tool
}

func (tool *WebFetchTool) ValidateToolParams(params WebFetchToolParams) string {
	if strings.TrimSpace(params.URL) == "" {
		return "The 'url' parameter cannot be empty."
	}
	if !strings.HasPrefix(params.URL, "http://") && !strings.HasPrefix(params.URL, "https://") {
		return "The 'url' must start with http:// or https://."
	}
	if strings.TrimSpace(params.Prompt) == "" {
		return "The 'prompt' parameter cannot be empty."
	}

	return ""
}

func (tool *WebFetchTool) CreateInvocation(
	params WebFetchToolParams,
	messageBus any,
	toolName *string,
	toolDisplayName *string,
) *WebFetchInvocation {
	_ = messageBus
	_ = toolName
	_ = toolDisplayName

	return &WebFetchInvocation{
		BaseToolInvocation: BaseToolInvocation[WebFetchToolParams, ToolResult]{
			ParamsValue: params,
		},
		geminiClient: tool.geminiClient,
	}
}

type WebFetchInvocation struct {
	BaseToolInvocation[WebFetchToolParams, ToolResult]
	geminiClient WebFetchGeminiClient
}

func (invocation *WebFetchInvocation) GetDescription() string {
	if invocation == nil {
		return ""
	}

	displayPrompt := invocation.Params().Prompt
	if len(displayPrompt) > 100 {
		displayPrompt = displayPrompt[:97] + "..."
	}

	return fmt.Sprintf(
		`Fetching content from %s and processing with prompt: "%s"`,
		invocation.Params().URL,
		displayPrompt,
	)
}

func (invocation *WebFetchInvocation) ToolLocations() []ToolLocation {
	return []ToolLocation{}
}

func (invocation *WebFetchInvocation) ShouldConfirmExecute(
	_abortSignal AbortSignal,
) (ToolCallConfirmationDetails, bool, error) {
	return nil, false, nil
}

func (invocation *WebFetchInvocation) Execute(
	signal AbortSignal,
	updateOutput func(output string),
) (ToolResult, error) {
	if isWebFetchSignalAborted(signal) {
		return ToolResult{
			LlmContent:    "Web fetch was cancelled by user before it could start.",
			ReturnDisplay: "Operation cancelled by user.",
		}, nil
	}

	if updateOutput != nil {
		updateOutput(fmt.Sprintf("Fetching content from %s...", invocation.Params().URL))
	}

	result := invocation.executeFetch(signal)
	return result, nil
}

func (invocation *WebFetchInvocation) executeFetch(signal AbortSignal) ToolResult {
	if invocation == nil {
		return webFetchExecutionFailedResult(
			"",
			errors.New("TODO(refactor-go): WebFetchInvocation is nil"),
		)
	}

	targetURL := invocation.Params().URL
	originalURL := targetURL
	prompt := invocation.Params().Prompt

	targetURL = normalizeWebFetchURL(targetURL)

	if invocation.geminiClient == nil {
		return webFetchExecutionFailedResult(
			targetURL,
			errors.New("TODO(refactor-go): WebFetchGeminiClient is not wired"),
		)
	}

	response, err := fetchWithTimeout(targetURL, webFetchTimeoutDuration())
	if err != nil {
		return webFetchExecutionFailedResult(targetURL, err)
	}
	defer response.Body.Close()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return webFetchExecutionFailedResult(
			targetURL,
			fmt.Errorf(
				"Request failed with status code %d %s",
				response.StatusCode,
				http.StatusText(response.StatusCode),
			),
		)
	}

	htmlBytes, err := io.ReadAll(response.Body)
	if err != nil {
		return webFetchExecutionFailedResult(targetURL, err)
	}

	textContent, err := webFetchConvertHTMLToText(string(htmlBytes))
	if err != nil {
		return webFetchExecutionFailedResult(targetURL, err)
	}
	textContent = truncateWebFetchString(textContent, webFetchMaxContentLength)

	processPrompt := fmt.Sprintf(
		"The user requested the following: %q.\n\nI have fetched the content from %s. Please use the following content to answer the user's request.\n\n---\n%s\n---",
		prompt,
		originalURL,
		textContent,
	)

	result, err := invocation.geminiClient.GenerateContent(
		WebFetchModelConfig{Model: webFetchDefaultFlashModel},
		[]WebFetchContent{
			{
				Role: "user",
				Parts: []WebFetchPart{
					{Text: processPrompt},
				},
			},
		},
		signal,
		LlmRoleUtilityTool,
	)
	if err != nil {
		return webFetchExecutionFailedResult(targetURL, err)
	}

	resultText := webFetchGetResponseText(result)
	return ToolResult{
		LlmContent:    resultText,
		ReturnDisplay: fmt.Sprintf("Content from %s processed successfully.", originalURL),
	}
}

func fetchWithTimeout(targetURL string, timeout time.Duration) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("Request timeout after %dms", timeout.Milliseconds())
		}
		return nil, err
	}

	return response, nil
}

func normalizeWebFetchURL(rawURL string) string {
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}

	if (parsedURL.Hostname() == "github.com" || parsedURL.Hostname() == "www.github.com") &&
		strings.Contains(parsedURL.Path, "/blob/") {
		return strings.Replace(
			strings.Replace(rawURL, "github.com", "raw.githubusercontent.com", 1),
			"/blob/",
			"/",
			1,
		)
	}

	return rawURL
}

func truncateWebFetchString(value string, limit int) string {
	if limit <= 0 {
		return ""
	}

	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}

	return string(runes[:limit])
}

func webFetchTimeoutDuration() time.Duration {
	return time.Duration(webFetchURLFetchTimeoutMS) * time.Millisecond
}

func webFetchExecutionFailedResult(targetURL string, err error) ToolResult {
	errorMessage := fmt.Sprintf(
		"Error during fetch for %s: %s",
		targetURL,
		webFetchGetErrorMessage(err),
	)

	return ToolResult{
		LlmContent:    fmt.Sprintf("Error: %s", errorMessage),
		ReturnDisplay: fmt.Sprintf("Error: %s", errorMessage),
		Error: &ToolResultError{
			Message: errorMessage,
			Type:    toolErrorTypePtr(ToolErrorTypeExecutionFailed),
		},
	}
}

func isWebFetchSignalAborted(signal AbortSignal) bool {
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
