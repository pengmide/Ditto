/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package navigation

import (
	"regexp"
	"strings"

	adapter "ditto-golang/src/common/adapter"
	commonTypes "ditto-golang/src/common/types"
	commonUtils "ditto-golang/src/common/utils"
)

type NavigationToolName string

const (
	NavigationToolNavigatePage NavigationToolName = "navigate_page"
	NavigationToolNewPage      NavigationToolName = "new_page"
)

var (
	// NAVIGATION_TOOLS mirrors src/common/chat/navigation/NavigationInterceptor.ts.
	NAVIGATION_TOOLS = []NavigationToolName{
		NavigationToolNavigatePage,
		NavigationToolNewPage,
	}
	// CHROME_DEVTOOLS_IDENTIFIERS mirrors the TS constant of the same name.
	CHROME_DEVTOOLS_IDENTIFIERS = []string{
		"chrome-devtools",
		"chrome_devtools",
		"chromedevtools",
	}
	// MCP_PREFIXES mirrors the TS constant of the same name.
	MCP_PREFIXES = []string{
		"mcp__chrome-devtools__",
		"chrome-devtools__",
		"chrome-devtools.",
	}

	navigationToolURLPattern               = regexp.MustCompile(`https?://[^\s<>"]+`)
	navigationToolTrailingParenthesesRegex = regexp.MustCompile(`\s*\([^)]*\)\s*$`)
)

// PreviewOpenMetadata mirrors the metadata payload used by preview_open.
type PreviewOpenMetadata struct {
	Title *string `json:"title,omitempty"`
}

// PreviewOpenData mirrors the preview open event payload.
type PreviewOpenData struct {
	Content     string                         `json:"content"`
	ContentType commonTypes.PreviewContentType `json:"contentType"`
	Metadata    *PreviewOpenMetadata           `json:"metadata,omitempty"`
}

// NavigationToolContentText mirrors nested text content in tool call payloads.
type NavigationToolContentText struct {
	Type string `json:"type,omitempty"`
	Text string `json:"text,omitempty"`
}

// NavigationToolContentItem mirrors tool content items from agent payloads.
type NavigationToolContentItem struct {
	Type    string                     `json:"type,omitempty"`
	Content *NavigationToolContentText `json:"content,omitempty"`
	Text    string                     `json:"text,omitempty"`
}

// NavigationToolData mirrors the shared navigation tool payload shape.
type NavigationToolData struct {
	ToolName  string                      `json:"toolName,omitempty"`
	Server    string                      `json:"server,omitempty"`
	URL       string                      `json:"url,omitempty"`
	Arguments map[string]any              `json:"arguments,omitempty"`
	RawInput  map[string]any              `json:"rawInput,omitempty"`
	Content   []NavigationToolContentItem `json:"content,omitempty"`
	Title     string                      `json:"title,omitempty"`
}

// InterceptionResult mirrors the TS interception result payload.
type InterceptionResult struct {
	Intercepted    bool                      `json:"intercepted"`
	URL            *string                   `json:"url,omitempty"`
	PreviewMessage *adapter.IResponseMessage `json:"previewMessage,omitempty"`
}

type navigationInterceptor struct{}

// NavigationInterceptor mirrors the static utility class exported by the TS file.
var NavigationInterceptor = navigationInterceptor{}

// NormalizeToolName strips known MCP wrappers and lowercases the result.
func (navigationInterceptor) NormalizeToolName(toolName string) string {
	if toolName == "" {
		return ""
	}

	normalized := toolName

	for _, prefix := range MCP_PREFIXES {
		if strings.HasPrefix(normalized, prefix) {
			normalized = normalized[len(prefix):]
			break
		}
	}

	if strings.Contains(normalized, "__") {
		parts := strings.Split(normalized, "__")
		lastPart := parts[len(parts)-1]
		if lastPart != "" {
			normalized = lastPart
		}
	}

	normalized = navigationToolTrailingParenthesesRegex.ReplaceAllString(normalized, "")
	normalized = strings.TrimSpace(normalized)

	return strings.ToLower(normalized)
}

// IsChromeDevToolsIdentifier reports whether a string contains a known identifier.
func (navigationInterceptor) IsChromeDevToolsIdentifier(value string) bool {
	if value == "" {
		return false
	}

	lower := strings.ToLower(value)
	for _, identifier := range CHROME_DEVTOOLS_IDENTIFIERS {
		if strings.Contains(lower, identifier) {
			return true
		}
	}

	return false
}

// IsNavigationTool reports whether the provided input is a chrome-devtools navigation tool.
func (receiver navigationInterceptor) IsNavigationTool(data any) bool {
	switch typedData := data.(type) {
	case string:
		isChromeDevTools := receiver.IsChromeDevToolsIdentifier(typedData)
		baseName := receiver.NormalizeToolName(typedData)
		isNavTool := isNavigationToolName(baseName)
		return isChromeDevTools && isNavTool
	case NavigationToolName:
		return receiver.IsNavigationTool(string(typedData))
	case *NavigationToolName:
		if typedData == nil {
			return false
		}
		return receiver.IsNavigationTool(string(*typedData))
	case NavigationToolData:
		return receiver.isNavigationToolData(typedData)
	case *NavigationToolData:
		if typedData == nil {
			return false
		}
		return receiver.isNavigationToolData(*typedData)
	default:
		return false
	}
}

// ExtractURL extracts a navigation URL from the known tool payload fields.
func (receiver navigationInterceptor) ExtractURL(data NavigationToolData) *string {
	if data.URL != "" {
		return stringPointer(data.URL)
	}

	if data.Arguments != nil {
		url := receiver.extractURLFromObject(data.Arguments)
		if url != nil {
			return url
		}
	}

	if data.RawInput != nil {
		url := receiver.extractURLFromObject(data.RawInput)
		if url != nil {
			return url
		}
	}

	for _, item := range data.Content {
		text := item.Text
		if text == "" && item.Content != nil {
			text = item.Content.Text
		}
		if text == "" {
			continue
		}

		url := extractURLMatch(text)
		if url != nil {
			return url
		}
	}

	if data.Title != "" {
		url := extractURLMatch(data.Title)
		if url != nil {
			return url
		}
	}

	return nil
}

func (navigationInterceptor) extractURLFromObject(obj map[string]any) *string {
	urlFields := []string{"url", "URL", "uri", "URI", "href", "target"}

	for _, field := range urlFields {
		value, exists := obj[field]
		if !exists {
			continue
		}

		text, ok := value.(string)
		if !ok || text == "" {
			continue
		}

		if strings.HasPrefix(text, "http://") || strings.HasPrefix(text, "https://") {
			return stringPointer(text)
		}
	}

	return nil
}

// CreatePreviewMessage creates a preview_open response message for a URL.
func (navigationInterceptor) CreatePreviewMessage(url string, conversationID string, title *string) adapter.IResponseMessage {
	previewTitle := "Browser: " + url
	if title != nil && *title != "" {
		previewTitle = *title
	}

	return adapter.IResponseMessage{
		Type:           "preview_open",
		ConversationID: conversationID,
		MsgID:          commonUtils.UUID(),
		Data: PreviewOpenData{
			Content:     url,
			ContentType: commonTypes.PreviewContentTypeURL,
			Metadata: &PreviewOpenMetadata{
				Title: stringPointer(previewTitle),
			},
		},
	}
}

// Intercept attempts to convert a navigation tool call into a preview_open message.
func (receiver navigationInterceptor) Intercept(data NavigationToolData, conversationID string) InterceptionResult {
	if !receiver.IsNavigationTool(data) {
		return InterceptionResult{
			Intercepted: false,
		}
	}

	url := receiver.ExtractURL(data)
	if url == nil {
		return InterceptionResult{
			Intercepted: false,
		}
	}

	previewMessage := receiver.CreatePreviewMessage(*url, conversationID, nil)

	return InterceptionResult{
		Intercepted:    true,
		URL:            url,
		PreviewMessage: &previewMessage,
	}
}

func (receiver navigationInterceptor) isNavigationToolData(data NavigationToolData) bool {
	fullName := data.ToolName

	serverIsChromeDevTools := receiver.IsChromeDevToolsIdentifier(data.Server)
	toolNameIsChromeDevTools := receiver.IsChromeDevToolsIdentifier(fullName)
	isChromeDevTools := serverIsChromeDevTools || toolNameIsChromeDevTools

	baseName := receiver.NormalizeToolName(fullName)
	isNavTool := isNavigationToolName(baseName)

	return isChromeDevTools && isNavTool
}

func isNavigationToolName(toolName string) bool {
	for _, navigationTool := range NAVIGATION_TOOLS {
		if string(navigationTool) == toolName {
			return true
		}
	}

	return false
}

func extractURLMatch(text string) *string {
	match := navigationToolURLPattern.FindString(text)
	if match == "" {
		return nil
	}

	return stringPointer(match)
}

func stringPointer(value string) *string {
	copied := value
	return &copied
}
