/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"runtime"
	"sort"
	"strings"

	codextypes "ditto-golang/src/common/types/codex/types"
)

type TranslateFn func(key string, params map[string]string) string

type ToolCategory = codextypes.ToolCategory
type OutputFormat = codextypes.OutputFormat
type RendererType = codextypes.RendererType
type McpInvocation = codextypes.McpInvocation
type McpToolInfo = codextypes.McpToolInfo
type ToolAvailability = codextypes.ToolAvailability
type ToolCapabilities = codextypes.ToolCapabilities
type ToolDefinition = codextypes.ToolDefinition
type ToolRenderer = codextypes.ToolRenderer

const (
	ToolCategoryExecution     = codextypes.ToolCategoryExecution
	ToolCategoryFileOps       = codextypes.ToolCategoryFileOps
	ToolCategorySearch        = codextypes.ToolCategorySearch
	ToolCategoryAnalysis      = codextypes.ToolCategoryAnalysis
	ToolCategoryCommunication = codextypes.ToolCategoryCommunication
	ToolCategoryCustom        = codextypes.ToolCategoryCustom

	OutputFormatText     = codextypes.OutputFormatText
	OutputFormatMarkdown = codextypes.OutputFormatMarkdown
	OutputFormatJSON     = codextypes.OutputFormatJSON
	OutputFormatImage    = codextypes.OutputFormatImage
	OutputFormatChart    = codextypes.OutputFormatChart
	OutputFormatDiagram  = codextypes.OutputFormatDiagram
	OutputFormatTable    = codextypes.OutputFormatTable

	RendererTypeStandard    = codextypes.RendererTypeStandard
	RendererTypeMarkdown    = codextypes.RendererTypeMarkdown
	RendererTypeCode        = codextypes.RendererTypeCode
	RendererTypeChart       = codextypes.RendererTypeChart
	RendererTypeImage       = codextypes.RendererTypeImage
	RendererTypeInteractive = codextypes.RendererTypeInteractive
	RendererTypeComposite   = codextypes.RendererTypeComposite
)

// TODO: TS 中的 EventDataMap 是事件类型到 payload 的映射。
// Go 侧当前没有一一对应的联合类型定义，这里通过 ResolveToolForEvent 的 eventData any
// 接受具体事件负载结构体。

type ToolRegistry struct {
	tools            map[string]ToolDefinition
	toolOrder        []string
	mcpTools         map[string]ToolDefinition
	mcpToolOrder     []string
	eventTypeMapping map[codextypes.CodexAgentEventType][]string
}

func NewToolRegistry() *ToolRegistry {
	registry := &ToolRegistry{
		tools:            make(map[string]ToolDefinition),
		toolOrder:        make([]string, 0),
		mcpTools:         make(map[string]ToolDefinition),
		mcpToolOrder:     make([]string, 0),
		eventTypeMapping: make(map[codextypes.CodexAgentEventType][]string),
	}
	registry.initializeBuiltinTools()
	return registry
}

func (registry *ToolRegistry) initializeBuiltinTools() {
	registry.RegisterBuiltinTool(ToolDefinition{
		ID:             "shell_exec",
		Name:           "Shell",
		DisplayNameKey: "tools.shell.displayName",
		Category:       ToolCategoryExecution,
		Priority:       10,
		Availability: ToolAvailability{
			Platforms: []string{"darwin", "linux", "win32"},
		},
		Capabilities: ToolCapabilities{
			SupportsStreaming:   true,
			SupportsImages:      false,
			SupportsCharts:      false,
			SupportsMarkdown:    true,
			SupportsInteraction: true,
			OutputFormats:       []OutputFormat{OutputFormatText, OutputFormatMarkdown},
		},
		Renderer: ToolRenderer{
			Type:   RendererTypeStandard,
			Config: map[string]any{"showTimestamp": true},
		},
		Icon:           toolUtilsStringPtr("🔧"),
		DescriptionKey: "tools.shell.description",
	})

	registry.RegisterBuiltinTool(ToolDefinition{
		ID:             "file_operations",
		Name:           "FileOps",
		DisplayNameKey: "tools.fileOps.displayName",
		Category:       ToolCategoryFileOps,
		Priority:       20,
		Availability: ToolAvailability{
			Platforms: []string{"darwin", "linux", "win32"},
		},
		Capabilities: ToolCapabilities{
			SupportsStreaming:   false,
			SupportsImages:      false,
			SupportsCharts:      false,
			SupportsMarkdown:    true,
			SupportsInteraction: true,
			OutputFormats:       []OutputFormat{OutputFormatText, OutputFormatMarkdown},
		},
		Renderer: ToolRenderer{
			Type:   RendererTypeCode,
			Config: map[string]any{"language": "diff"},
		},
		Icon:           toolUtilsStringPtr("📝"),
		DescriptionKey: "tools.fileOps.description",
	})

	registry.RegisterBuiltinTool(ToolDefinition{
		ID:             "web_search",
		Name:           "WebSearch",
		DisplayNameKey: "tools.webSearch.displayName",
		Category:       ToolCategorySearch,
		Priority:       30,
		Availability: ToolAvailability{
			Platforms: []string{"darwin", "linux", "win32"},
		},
		Capabilities: ToolCapabilities{
			SupportsStreaming:   false,
			SupportsImages:      true,
			SupportsCharts:      false,
			SupportsMarkdown:    true,
			SupportsInteraction: false,
			OutputFormats:       []OutputFormat{OutputFormatText, OutputFormatMarkdown},
		},
		Renderer: ToolRenderer{
			Type:   RendererTypeMarkdown,
			Config: map[string]any{"showSources": true},
		},
		Icon:           toolUtilsStringPtr("🔍"),
		DescriptionKey: "tools.webSearch.description",
	})

	registry.eventTypeMapping[codextypes.CodexAgentEventTypeExecCommandBegin] = []string{"shell_exec"}
	registry.eventTypeMapping[codextypes.CodexAgentEventTypeExecCommandOutputDelta] = []string{"shell_exec"}
	registry.eventTypeMapping[codextypes.CodexAgentEventTypeExecCommandEnd] = []string{"shell_exec"}
	registry.eventTypeMapping[codextypes.CodexAgentEventTypeApplyPatchApprovalRequest] = []string{"file_operations"}
	registry.eventTypeMapping[codextypes.CodexAgentEventTypePatchApplyBegin] = []string{"file_operations"}
	registry.eventTypeMapping[codextypes.CodexAgentEventTypePatchApplyEnd] = []string{"file_operations"}
	registry.eventTypeMapping[codextypes.CodexAgentEventTypeWebSearchBegin] = []string{"web_search"}
	registry.eventTypeMapping[codextypes.CodexAgentEventTypeWebSearchEnd] = []string{"web_search"}
}

func (registry *ToolRegistry) RegisterBuiltinTool(tool ToolDefinition) {
	if _, exists := registry.tools[tool.ID]; !exists {
		registry.toolOrder = append(registry.toolOrder, tool.ID)
	}
	registry.tools[tool.ID] = tool
}

func (registry *ToolRegistry) RegisterMcpTool(mcpTool McpToolInfo) {
	toolDef := registry.adaptMcpTool(mcpTool)
	if _, exists := registry.mcpTools[toolDef.ID]; !exists {
		registry.mcpToolOrder = append(registry.mcpToolOrder, toolDef.ID)
	}
	registry.mcpTools[toolDef.ID] = toolDef
}

func (registry *ToolRegistry) adaptMcpTool(mcpTool McpToolInfo) ToolDefinition {
	fullyQualifiedName := mcpTool.ServerName + "/" + mcpTool.Name
	category := registry.inferCategory(mcpTool)

	return ToolDefinition{
		ID:             fullyQualifiedName,
		Name:           mcpTool.Name,
		DisplayNameKey: "tools.mcp." + mcpTool.ServerName + "." + mcpTool.Name + ".displayName",
		Category:       category,
		Priority:       100,
		Availability: ToolAvailability{
			Platforms:    []string{"darwin", "linux", "win32"},
			Experimental: toolUtilsBoolPtr(true),
		},
		Capabilities:   registry.inferCapabilities(mcpTool.InputSchema),
		Renderer:       registry.selectRenderer(mcpTool),
		Icon:           toolUtilsStringPtr(registry.getIconForCategory(category)),
		DescriptionKey: "tools.mcp." + mcpTool.ServerName + "." + mcpTool.Name + ".description",
		Schema:         mcpTool.InputSchema,
	}
}

func (registry *ToolRegistry) inferCategory(mcpTool McpToolInfo) ToolCategory {
	name := strings.ToLower(mcpTool.Name)
	description := ""
	if mcpTool.Description != nil {
		description = strings.ToLower(*mcpTool.Description)
	}

	if strings.Contains(name, "search") || strings.Contains(name, "find") || strings.Contains(name, "query") || strings.Contains(description, "search") {
		return ToolCategorySearch
	}
	if strings.Contains(name, "file") || strings.Contains(name, "read") || strings.Contains(name, "write") || strings.Contains(name, "edit") {
		return ToolCategoryFileOps
	}
	if strings.Contains(name, "exec") || strings.Contains(name, "run") || strings.Contains(name, "command") || strings.Contains(name, "shell") {
		return ToolCategoryExecution
	}
	if strings.Contains(name, "chart") || strings.Contains(name, "plot") || strings.Contains(name, "analyze") || strings.Contains(name, "graph") {
		return ToolCategoryAnalysis
	}
	if strings.Contains(name, "http") || strings.Contains(name, "api") || strings.Contains(name, "request") || strings.Contains(name, "fetch") {
		return ToolCategoryCommunication
	}

	return ToolCategoryCustom
}

func (registry *ToolRegistry) inferCapabilities(inputSchema map[string]any) ToolCapabilities {
	var properties map[string]any
	if rawProperties, ok := inputSchema["properties"]; ok {
		if typedProperties, ok := rawProperties.(map[string]any); ok {
			properties = typedProperties
		}
	}

	_, hasStreamParam := properties["stream"]
	_, hasImageParam := properties["image"]
	if !hasImageParam {
		_, hasImageParam = properties["img"]
	}

	return ToolCapabilities{
		SupportsStreaming:   hasStreamParam,
		SupportsImages:      hasImageParam,
		SupportsCharts:      false,
		SupportsMarkdown:    true,
		SupportsInteraction: true,
		OutputFormats:       []OutputFormat{OutputFormatText, OutputFormatMarkdown},
	}
}

func (registry *ToolRegistry) selectRenderer(mcpTool McpToolInfo) ToolRenderer {
	category := registry.inferCategory(mcpTool)

	switch category {
	case ToolCategoryFileOps:
		return ToolRenderer{Type: RendererTypeCode, Config: map[string]any{}}
	case ToolCategoryAnalysis:
		return ToolRenderer{Type: RendererTypeChart, Config: map[string]any{}}
	case ToolCategorySearch:
		return ToolRenderer{Type: RendererTypeMarkdown, Config: map[string]any{}}
	default:
		return ToolRenderer{Type: RendererTypeStandard, Config: map[string]any{}}
	}
}

func (registry *ToolRegistry) getIconForCategory(category ToolCategory) string {
	switch category {
	case ToolCategoryExecution:
		return "🔧"
	case ToolCategoryFileOps:
		return "📝"
	case ToolCategorySearch:
		return "🔍"
	case ToolCategoryAnalysis:
		return "📊"
	case ToolCategoryCommunication:
		return "🌐"
	case ToolCategoryCustom:
		return "🔌"
	default:
		return "❓"
	}
}

func (registry *ToolRegistry) ResolveToolForEvent(eventType codextypes.CodexAgentEventType, eventData any) *ToolDefinition {
	if eventType == codextypes.CodexAgentEventTypeMCPToolCallBegin || eventType == codextypes.CodexAgentEventTypeMCPToolCallEnd {
		var invocation *McpInvocation

		switch typed := eventData.(type) {
		case *codextypes.McpToolCallBeginData:
			invocation = typed.Invocation
		case codextypes.McpToolCallBeginData:
			invocation = typed.Invocation
		case *codextypes.McpToolCallEndData:
			invocation = typed.Invocation
		case codextypes.McpToolCallEndData:
			invocation = typed.Invocation
		}

		if invocation != nil {
			toolID := registry.inferMcpToolID(*invocation)
			if toolID != "" {
				if tool, ok := registry.mcpTools[toolID]; ok {
					return toolUtilsToolPtr(tool)
				}
			}
		}

		genericTool := registry.createGenericMcpTool(invocation)
		return &genericTool
	}

	candidateIDs := registry.eventTypeMapping[eventType]
	availableTools := make([]ToolDefinition, 0, len(candidateIDs))

	for _, id := range candidateIDs {
		if tool, ok := registry.tools[id]; ok && registry.isToolAvailable(tool) {
			availableTools = append(availableTools, tool)
			continue
		}

		if tool, ok := registry.mcpTools[id]; ok && registry.isToolAvailable(tool) {
			availableTools = append(availableTools, tool)
		}
	}

	sort.Slice(availableTools, func(i, j int) bool {
		return availableTools[i].Priority < availableTools[j].Priority
	})

	if len(availableTools) > 0 {
		return toolUtilsToolPtr(availableTools[0])
	}

	defaultTool := registry.getDefaultTool(eventType)
	return &defaultTool
}

func (registry *ToolRegistry) inferMcpToolID(invocation McpInvocation) string {
	method := registry.extractMethodFromInvocation(invocation)
	if method == "" {
		return ""
	}

	for toolID, tool := range registry.mcpTools {
		if strings.HasSuffix(toolID, "/"+method) || tool.Name == method {
			return toolID
		}
	}

	return ""
}

func (registry *ToolRegistry) extractMethodFromInvocation(invocation McpInvocation) string {
	if invocation.Method != nil && *invocation.Method != "" {
		return *invocation.Method
	}
	if invocation.Name != nil && *invocation.Name != "" {
		return *invocation.Name
	}
	return ""
}

func (registry *ToolRegistry) createGenericMcpTool(invocation *McpInvocation) ToolDefinition {
	method := "McpTool"
	if invocation != nil {
		if extractedMethod := registry.extractMethodFromInvocation(*invocation); extractedMethod != "" {
			method = extractedMethod
		}
	}

	return ToolDefinition{
		ID:             "generic_mcp_" + method,
		Name:           method,
		DisplayNameKey: "tools.mcp.generic.displayName",
		Category:       ToolCategoryCustom,
		Priority:       200,
		Availability: ToolAvailability{
			Platforms:    []string{"darwin", "linux", "win32"},
			Experimental: toolUtilsBoolPtr(true),
		},
		Capabilities: ToolCapabilities{
			SupportsStreaming:   false,
			SupportsImages:      true,
			SupportsCharts:      true,
			SupportsMarkdown:    true,
			SupportsInteraction: false,
			OutputFormats:       []OutputFormat{OutputFormatText, OutputFormatMarkdown, OutputFormatJSON},
		},
		Renderer: ToolRenderer{
			Type:   RendererTypeStandard,
			Config: map[string]any{},
		},
		Icon:           toolUtilsStringPtr("🔌"),
		DescriptionKey: "tools.mcp.generic.description",
	}
}

func (registry *ToolRegistry) isToolAvailable(tool ToolDefinition) bool {
	currentPlatform := toolUtilsCurrentPlatform()
	for _, platform := range tool.Availability.Platforms {
		if platform == currentPlatform {
			return true
		}
	}
	return false
}

func (registry *ToolRegistry) getDefaultTool(_ codextypes.CodexAgentEventType) ToolDefinition {
	return ToolDefinition{
		ID:             "unknown",
		Name:           "Unknown",
		DisplayNameKey: "tools.unknown.displayName",
		Category:       ToolCategoryCustom,
		Priority:       999,
		Availability: ToolAvailability{
			Platforms: []string{"darwin", "linux", "win32"},
		},
		Capabilities: ToolCapabilities{
			SupportsStreaming:   false,
			SupportsImages:      false,
			SupportsCharts:      false,
			SupportsMarkdown:    false,
			SupportsInteraction: false,
			OutputFormats:       []OutputFormat{OutputFormatText},
		},
		Renderer: ToolRenderer{
			Type:   RendererTypeStandard,
			Config: map[string]any{},
		},
		Icon:           toolUtilsStringPtr("❓"),
		DescriptionKey: "tools.unknown.description",
	}
}

func (registry *ToolRegistry) GetAllTools() []ToolDefinition {
	tools := make([]ToolDefinition, 0, len(registry.tools)+len(registry.mcpTools))

	for _, toolID := range registry.toolOrder {
		if tool, ok := registry.tools[toolID]; ok {
			tools = append(tools, tool)
		}
	}
	for _, toolID := range registry.mcpToolOrder {
		if tool, ok := registry.mcpTools[toolID]; ok {
			tools = append(tools, tool)
		}
	}

	return tools
}

func (registry *ToolRegistry) GetToolsByCategory(category ToolCategory) []ToolDefinition {
	allTools := registry.GetAllTools()
	tools := make([]ToolDefinition, 0)

	for _, tool := range allTools {
		if tool.Category == category {
			tools = append(tools, tool)
		}
	}

	return tools
}

func (registry *ToolRegistry) GetTool(id string) *ToolDefinition {
	if tool, ok := registry.tools[id]; ok {
		return toolUtilsToolPtr(tool)
	}
	if tool, ok := registry.mcpTools[id]; ok {
		return toolUtilsToolPtr(tool)
	}
	return nil
}

func (registry *ToolRegistry) GetToolDisplayName(tool ToolDefinition, fallbackParams map[string]string, t TranslateFn) string {
	if t != nil {
		if translated, ok := toolUtilsSafeTranslate(t, tool.DisplayNameKey, toolUtilsNormalizeParams(fallbackParams)); ok {
			return translated
		}
	}

	return tool.Name
}

func (registry *ToolRegistry) GetToolDescription(tool ToolDefinition, fallbackParams map[string]string, t TranslateFn) string {
	if t != nil {
		if translated, ok := toolUtilsSafeTranslate(t, tool.DescriptionKey, toolUtilsNormalizeParams(fallbackParams)); ok {
			return translated
		}
	}

	return "Tool: " + tool.Name
}

func (registry *ToolRegistry) GetMcpToolI18nParams(tool ToolDefinition) map[string]string {
	if strings.Contains(tool.ID, "/") {
		parts := strings.SplitN(tool.ID, "/", 2)
		return map[string]string{
			"toolName":   parts[1],
			"serverName": parts[0],
		}
	}

	return map[string]string{
		"toolName": tool.Name,
	}
}

func toolUtilsCurrentPlatform() string {
	switch runtime.GOOS {
	case "windows":
		return "win32"
	case "darwin":
		return "darwin"
	case "linux":
		return "linux"
	default:
		return runtime.GOOS
	}
}

func toolUtilsNormalizeParams(params map[string]string) map[string]string {
	if params == nil {
		return map[string]string{}
	}
	return params
}

func toolUtilsSafeTranslate(t TranslateFn, key string, params map[string]string) (_ string, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()

	return t(key, params), true
}

func toolUtilsBoolPtr(value bool) *bool {
	return &value
}

func toolUtilsStringPtr(value string) *string {
	return &value
}

func toolUtilsToolPtr(tool ToolDefinition) *ToolDefinition {
	cloned := tool
	return &cloned
}
