/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package types

type ToolCategory string

const (
	ToolCategoryExecution     ToolCategory = "execution"
	ToolCategoryFileOps       ToolCategory = "file_ops"
	ToolCategorySearch        ToolCategory = "search"
	ToolCategoryAnalysis      ToolCategory = "analysis"
	ToolCategoryCommunication ToolCategory = "communication"
	ToolCategoryCustom        ToolCategory = "custom"
)

type OutputFormat string

const (
	OutputFormatText     OutputFormat = "text"
	OutputFormatMarkdown OutputFormat = "markdown"
	OutputFormatJSON     OutputFormat = "json"
	OutputFormatImage    OutputFormat = "image"
	OutputFormatChart    OutputFormat = "chart"
	OutputFormatDiagram  OutputFormat = "diagram"
	OutputFormatTable    OutputFormat = "table"
)

type RendererType string

const (
	RendererTypeStandard    RendererType = "standard"
	RendererTypeMarkdown    RendererType = "markdown"
	RendererTypeCode        RendererType = "code"
	RendererTypeChart       RendererType = "chart"
	RendererTypeImage       RendererType = "image"
	RendererTypeInteractive RendererType = "interactive"
	RendererTypeComposite   RendererType = "composite"
)

type ToolAvailability struct {
	Platforms    []string `json:"platforms"`
	Requires     []string `json:"requires,omitempty"`
	Experimental *bool    `json:"experimental,omitempty"`
}

type ToolCapabilities struct {
	SupportsStreaming   bool           `json:"supportsStreaming"`
	SupportsImages      bool           `json:"supportsImages"`
	SupportsCharts      bool           `json:"supportsCharts"`
	SupportsMarkdown    bool           `json:"supportsMarkdown"`
	SupportsInteraction bool           `json:"supportsInteraction"`
	OutputFormats       []OutputFormat `json:"outputFormats"`
}

type ToolRenderer struct {
	Type   RendererType   `json:"type"`
	Config map[string]any `json:"config"`
}

type ToolDefinition struct {
	ID             string           `json:"id"`
	Name           string           `json:"name"`
	DisplayNameKey string           `json:"displayNameKey"`
	Category       ToolCategory     `json:"category"`
	Priority       int              `json:"priority"`
	Availability   ToolAvailability `json:"availability"`
	Capabilities   ToolCapabilities `json:"capabilities"`
	Renderer       ToolRenderer     `json:"renderer"`
	Icon           *string          `json:"icon,omitempty"`
	DescriptionKey string           `json:"descriptionKey"`
	Schema         map[string]any   `json:"schema,omitempty"`
}

type McpToolInfo struct {
	Name        string         `json:"name"`
	ServerName  string         `json:"serverName"`
	Description *string        `json:"description,omitempty"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
}
