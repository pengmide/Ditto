/**
 * @license
 * Copyright 2025 Google LLC
 * SPDX-License-Identifier: Apache-2.0
 */

package cli

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
)

// This file mirrors src/process/agent/gemini/cli/config.ts.
//
// TODO(refactor-go): Replace the file-local placeholder types and hook
// variables below with direct Go mirrors of the corresponding
// @office-ai/aioncli-core exports once they are available in this repository.

type TelemetryTarget string

type FallbackIntent string

const (
	FallbackIntentRetryAlways FallbackIntent = "retry_always"
	FallbackIntentRetryOnce   FallbackIntent = "retry_once"
	FallbackIntentStop        FallbackIntent = "stop"
	FallbackIntentRetryLater  FallbackIntent = "retry_later"
	FallbackIntentUpgrade     FallbackIntent = "upgrade"
)

type ApprovalMode string

const (
	ApprovalModeDefault ApprovalMode = "DEFAULT"
	ApprovalModeYOLO    ApprovalMode = "YOLO"
)

const (
	DEFAULT_GEMINI_EMBEDDING_MODEL = "text-embedding-004"
	DEFAULT_GEMINI_MODEL           = "gemini-2.5-pro"
	PREVIEW_GEMINI_MODEL_AUTO      = "auto-gemini-3"
	defaultGeminiMdFilename        = "GEMINI.md"
)

type MemoryFileFilteringOptions struct {
	RespectGitIgnore          *bool `json:"respectGitIgnore,omitempty"`
	RespectGeminiIgnore       *bool `json:"respectGeminiIgnore,omitempty"`
	EnableRecursiveFileSearch *bool `json:"enableRecursiveFileSearch,omitempty"`
}

var DEFAULT_MEMORY_FILE_FILTERING_OPTIONS = MemoryFileFilteringOptions{}

type SkillDefinition struct {
	Name string `json:"name"`
}

type GeminiCLIExtension struct {
	Name         string            `json:"name"`
	Version      string            `json:"version,omitempty"`
	IsActive     bool              `json:"isActive"`
	Path         string            `json:"path,omitempty"`
	ContextFiles []string          `json:"contextFiles,omitempty"`
	ID           string            `json:"id,omitempty"`
	Skills       []SkillDefinition `json:"skills,omitempty"`
	McpServers   map[string]any    `json:"mcpServers,omitempty"`
	ExcludeTools []string          `json:"excludeTools,omitempty"`
}

type CliArgs struct {
	Model                 *string  `json:"model,omitempty"`
	Sandbox               any      `json:"sandbox,omitempty"`
	SandboxImage          *string  `json:"sandboxImage,omitempty"`
	Debug                 *bool    `json:"debug,omitempty"`
	Prompt                *string  `json:"prompt,omitempty"`
	PromptInteractive     *string  `json:"promptInteractive,omitempty"`
	AllFiles              *bool    `json:"allFiles,omitempty"`
	All_files             *bool    `json:"all_files,omitempty"`
	ShowMemoryUsage       *bool    `json:"showMemoryUsage,omitempty"`
	Show_memory_usage     *bool    `json:"show_memory_usage,omitempty"`
	Yolo                  *bool    `json:"yolo,omitempty"`
	Telemetry             *bool    `json:"telemetry,omitempty"`
	Checkpointing         *bool    `json:"checkpointing,omitempty"`
	TelemetryTarget       *string  `json:"telemetryTarget,omitempty"`
	TelemetryOtlpEndpoint *string  `json:"telemetryOtlpEndpoint,omitempty"`
	TelemetryLogPrompts   *bool    `json:"telemetryLogPrompts,omitempty"`
	TelemetryOutfile      *string  `json:"telemetryOutfile,omitempty"`
	AllowedMcpServerNames []string `json:"allowedMcpServerNames,omitempty"`
	ExperimentalAcp       *bool    `json:"experimentalAcp,omitempty"`
	Extensions            []string `json:"extensions,omitempty"`
	ListExtensions        *bool    `json:"listExtensions,omitempty"`
	IdeModeFeature        *bool    `json:"ideModeFeature,omitempty"`
	OpenAILogging         *bool    `json:"openaiLogging,omitempty"`
	OpenAIApiKey          *string  `json:"openaiApiKey,omitempty"`
	OpenAIBaseURL         *string  `json:"openaiBaseUrl,omitempty"`
	Proxy                 *string  `json:"proxy,omitempty"`
	IncludeDirectories    []string `json:"includeDirectories,omitempty"`
}

type TelemetrySettings struct {
	Enabled      *bool            `json:"enabled,omitempty"`
	Target       *TelemetryTarget `json:"target,omitempty"`
	OtlpEndpoint *string          `json:"otlpEndpoint,omitempty"`
	LogPrompts   *bool            `json:"logPrompts,omitempty"`
	Outfile      *string          `json:"outfile,omitempty"`
}

type CheckpointingSettings struct {
	Enabled *bool `json:"enabled,omitempty"`
}

type Settings struct {
	MemoryImportFormat     *string                     `json:"memoryImportFormat,omitempty"`
	IdeMode                *bool                       `json:"ideMode,omitempty"`
	IdeModeFeature         *bool                       `json:"ideModeFeature,omitempty"`
	ContextFileName        *string                     `json:"contextFileName,omitempty"`
	FileFiltering          *MemoryFileFilteringOptions `json:"fileFiltering,omitempty"`
	MemoryDiscoveryMaxDirs *int                        `json:"memoryDiscoveryMaxDirs,omitempty"`
	McpServers             map[string]any              `json:"mcpServers,omitempty"`
	ExcludeTools           []string                    `json:"excludeTools,omitempty"`
	AllowMCPServers        []string                    `json:"allowMCPServers,omitempty"`
	ExcludeMCPServers      []string                    `json:"excludeMCPServers,omitempty"`
	CoreTools              []string                    `json:"coreTools,omitempty"`
	ToolDiscoveryCommand   *string                     `json:"toolDiscoveryCommand,omitempty"`
	ToolCallCommand        *string                     `json:"toolCallCommand,omitempty"`
	McpServerCommand       *string                     `json:"mcpServerCommand,omitempty"`
	ShowMemoryUsage        *bool                       `json:"showMemoryUsage,omitempty"`
	Accessibility          any                         `json:"accessibility,omitempty"`
	Telemetry              *TelemetrySettings          `json:"telemetry,omitempty"`
	UsageStatisticsEnabled *bool                       `json:"usageStatisticsEnabled,omitempty"`
	Checkpointing          *CheckpointingSettings      `json:"checkpointing,omitempty"`
	BugCommand             *string                     `json:"bugCommand,omitempty"`
	MaxSessionTurns        *int                        `json:"maxSessionTurns,omitempty"`
	SummarizeToolOutput    *bool                       `json:"summarizeToolOutput,omitempty"`
}

type ConversationToolConfigData struct {
	ExcludeTools []string `json:"excludeTools,omitempty"`
}

type ConversationToolConfig interface {
	GetConfig() ConversationToolConfigData
}

type LoadCliConfigOptions struct {
	Workspace              string               `json:"workspace"`
	Settings               Settings             `json:"settings"`
	Extensions             []GeminiCLIExtension `json:"extensions"`
	SessionID              string               `json:"sessionId"`
	Proxy                  *string              `json:"proxy,omitempty"`
	Model                  *string              `json:"model,omitempty"`
	ConversationToolConfig ConversationToolConfig
	YoloMode               *bool          `json:"yoloMode,omitempty"`
	McpServers             map[string]any `json:"mcpServers,omitempty"`
	SkillsDir              *string        `json:"skillsDir,omitempty"`
	EnabledSkills          []string       `json:"enabledSkills,omitempty"`
}

type FileDiscoveryService struct {
	Workspace string `json:"workspace"`
}

func NewFileDiscoveryService(workspace string) *FileDiscoveryService {
	return &FileDiscoveryService{Workspace: workspace}
}

type SimpleExtensionLoader struct {
	Extensions []GeminiCLIExtension `json:"extensions"`
}

func NewSimpleExtensionLoader(extensions []GeminiCLIExtension) *SimpleExtensionLoader {
	return &SimpleExtensionLoader{Extensions: cloneExtensions(extensions)}
}

type LoadServerHierarchicalMemoryResult struct {
	MemoryContent string `json:"memoryContent"`
	FileCount     int    `json:"fileCount"`
}

type BlockedMCPServer struct {
	Name          string `json:"name"`
	ExtensionName string `json:"extensionName"`
}

type ConfigOptions struct {
	SessionID              string                     `json:"sessionId"`
	EmbeddingModel         string                     `json:"embeddingModel"`
	TargetDir              string                     `json:"targetDir"`
	IncludeDirectories     []string                   `json:"includeDirectories,omitempty"`
	DebugMode              bool                       `json:"debugMode"`
	Question               string                     `json:"question"`
	CoreTools              []string                   `json:"coreTools,omitempty"`
	ExcludeTools           []string                   `json:"excludeTools,omitempty"`
	ToolDiscoveryCommand   *string                    `json:"toolDiscoveryCommand,omitempty"`
	ToolCallCommand        *string                    `json:"toolCallCommand,omitempty"`
	MCPServerCommand       *string                    `json:"mcpServerCommand,omitempty"`
	MCPServers             map[string]any             `json:"mcpServers,omitempty"`
	UserMemory             string                     `json:"userMemory,omitempty"`
	GeminiMdFileCount      int                        `json:"geminiMdFileCount"`
	ApprovalMode           ApprovalMode               `json:"approvalMode"`
	Interactive            bool                       `json:"interactive"`
	ShowMemoryUsage        bool                       `json:"showMemoryUsage"`
	Accessibility          any                        `json:"accessibility,omitempty"`
	Telemetry              TelemetrySettings          `json:"telemetry"`
	UsageStatisticsEnabled bool                       `json:"usageStatisticsEnabled"`
	FileFiltering          MemoryFileFilteringOptions `json:"fileFiltering"`
	Checkpointing          bool                       `json:"checkpointing"`
	Proxy                  *string                    `json:"proxy,omitempty"`
	CWD                    string                     `json:"cwd"`
	FileDiscoveryService   *FileDiscoveryService      `json:"fileDiscoveryService,omitempty"`
	BugCommand             *string                    `json:"bugCommand,omitempty"`
	Model                  string                     `json:"model"`
	ExtensionLoader        *SimpleExtensionLoader     `json:"extensionLoader,omitempty"`
	MaxSessionTurns        int                        `json:"maxSessionTurns"`
	ListExtensions         bool                       `json:"listExtensions"`
	NoBrowser              bool                       `json:"noBrowser"`
	SummarizeToolOutput    *bool                      `json:"summarizeToolOutput,omitempty"`
	IdeMode                bool                       `json:"ideMode"`
	SkillsSupport          bool                       `json:"skillsSupport"`
	RetryFetchErrors       bool                       `json:"retryFetchErrors"`
	BlockedMCPServers      []BlockedMCPServer         `json:"blockedMcpServers,omitempty"`
}

type FallbackModelHandler func(currentModel string, fallbackModel string, failure error) *FallbackIntent

type Config struct {
	Options              ConfigOptions        `json:"options"`
	fallbackModelHandler FallbackModelHandler `json:"-"`
}

func NewConfig(options ConfigOptions) *Config {
	return &Config{Options: options}
}

func (config *Config) SetFallbackModelHandler(handler FallbackModelHandler) {
	if config == nil {
		return
	}
	config.fallbackModelHandler = handler
}

type geminiCliAPIKeyManager interface {
	HasMultipleKeys() bool
	RotateKey() bool
}

type geminiCliAgentRuntime interface {
	GetAPIKeyManager() geminiCliAPIKeyManager
}

var geminiCliLoadSkillsFromDir = func(dir string) ([]SkillDefinition, error) {
	_ = dir
	return nil, nil
}

var geminiCliAnnotateActiveExtensions = func(extensions []GeminiCLIExtension, requested []string) []GeminiCLIExtension {
	_ = requested
	return cloneExtensions(extensions)
}

var geminiCliGetCurrentGeminiAgent = func() geminiCliAgentRuntime {
	return nil
}

var geminiCliGetCurrentGeminiMdFilename = func() string {
	return defaultGeminiMdFilename
}

var geminiCliSetServerGeminiMdFilename = func(filename string) {
	_ = filename
}

var geminiCliLoadServerHierarchicalMemory = func(
	workspace string,
	contextPaths []string,
	debugMode bool,
	fileService *FileDiscoveryService,
	extensionLoader *SimpleExtensionLoader,
	folderTrust bool,
	memoryImportFormat string,
	fileFiltering MemoryFileFilteringOptions,
	memoryDiscoveryMaxDirs *int,
) (LoadServerHierarchicalMemoryResult, error) {
	_ = workspace
	_ = contextPaths
	_ = debugMode
	_ = fileService
	_ = extensionLoader
	_ = folderTrust
	_ = memoryImportFormat
	_ = fileFiltering
	_ = memoryDiscoveryMaxDirs
	return LoadServerHierarchicalMemoryResult{}, nil
}

type configLogger struct{}

var logger = configLogger{}

func (configLogger) Debug(args ...any) {
	log.Println(append([]any{"[DEBUG]"}, args...)...)
}

func (configLogger) Warn(args ...any) {
	log.Println(append([]any{"[WARN]"}, args...)...)
}

func (configLogger) Error(args ...any) {
	log.Println(append([]any{"[ERROR]"}, args...)...)
}

func LoadCliConfig(options LoadCliConfigOptions) (*Config, error) {
	argv := CliArgs{
		Yolo: options.YoloMode,
	}

	resolvedModel := derefString(options.Model)
	if resolvedModel == "auto" {
		resolvedModel = PREVIEW_GEMINI_MODEL_AUTO
	}

	debugMode := derefBool(argv.Debug) || envTruthy("DEBUG") || envTruthy("DEBUG_MODE")
	memoryImportFormat := derefStringWithDefault(options.Settings.MemoryImportFormat, "tree")
	ideMode := derefBool(options.Settings.IdeMode)
	ideModeFeature := derefBool(firstBoolPtr(argv.IdeModeFeature, options.Settings.IdeModeFeature)) && os.Getenv("SANDBOX") == ""
	_ = ideModeFeature

	builtinSkills := []SkillDefinition{}
	if options.SkillsDir != nil && len(options.EnabledSkills) > 0 {
		topLevelSkills, err := geminiCliLoadSkillsFromDir(*options.SkillsDir)
		if err != nil {
			logger.Warn("[Config] Failed to load builtin skills from", *options.SkillsDir, ":", err)
		} else {
			builtinDir := filepath.Join(*options.SkillsDir, "_builtin")
			builtinDirSkills, builtinErr := geminiCliLoadSkillsFromDir(builtinDir)
			if builtinErr != nil && !errors.Is(builtinErr, fs.ErrNotExist) {
				logger.Warn("[Config] Failed to load skills from", builtinDir, ":", builtinErr)
			}

			allSkills := append(cloneSkills(topLevelSkills), builtinDirSkills...)
			enabledSet := make(map[string]struct{}, len(options.EnabledSkills))
			for _, name := range options.EnabledSkills {
				if name == "" {
					continue
				}
				enabledSet[name] = struct{}{}
			}

			originalCount := len(allSkills)
			for _, skill := range allSkills {
				if _, ok := enabledSet[skill.Name]; ok {
					builtinSkills = append(builtinSkills, skill)
				}
			}

			log.Println("[Config] Filtered skills:", len(builtinSkills), "/", originalCount, "enabled")
		}
	}

	builtinSkillsExtension := GeminiCLIExtension{
		Name:         "aionui-builtin-skills",
		Version:      "1.0.0",
		IsActive:     true,
		Path:         derefString(options.SkillsDir),
		ContextFiles: []string{},
		ID:           "aionui-builtin-skills",
		Skills:       cloneSkills(builtinSkills),
	}

	allExtensions := geminiCliAnnotateActiveExtensions(
		append([]GeminiCLIExtension{builtinSkillsExtension}, cloneExtensions(options.Extensions)...),
		cloneStringSlice(argv.Extensions),
	)

	activeExtensions := make([]GeminiCLIExtension, 0, len(allExtensions))
	for _, extension := range allExtensions {
		if extension.IsActive {
			activeExtensions = append(activeExtensions, extension)
		}
	}

	if argv.OpenAIApiKey != nil {
		_ = os.Setenv("OPENAI_API_KEY", *argv.OpenAIApiKey)
	}

	if argv.OpenAIBaseURL != nil {
		_ = os.Setenv("OPENAI_BASE_URL", *argv.OpenAIBaseURL)
	}

	if options.Settings.ContextFileName != nil && *options.Settings.ContextFileName != "" {
		geminiCliSetServerGeminiMdFilename(*options.Settings.ContextFileName)
	} else {
		geminiCliSetServerGeminiMdFilename(geminiCliGetCurrentGeminiMdFilename())
	}

	fileService := NewFileDiscoveryService(options.Workspace)
	fileFiltering := mergeMemoryFileFilteringOptions(DEFAULT_MEMORY_FILE_FILTERING_OPTIONS, options.Settings.FileFiltering)
	extensionLoader := NewSimpleExtensionLoader(allExtensions)

	memoryResult, err := geminiCliLoadServerHierarchicalMemory(
		options.Workspace,
		[]string{},
		debugMode,
		fileService,
		extensionLoader,
		true,
		memoryImportFormat,
		fileFiltering,
		options.Settings.MemoryDiscoveryMaxDirs,
	)
	if err != nil {
		return nil, err
	}

	mcpServersConfig := mergeMcpServers(options.Settings, activeExtensions, options.McpServers)

	toolConfig := ConversationToolConfigData{}
	if options.ConversationToolConfig != nil {
		toolConfig = options.ConversationToolConfig.GetConfig()
	}

	excludeTools := append(
		mergeExcludeTools(options.Settings, activeExtensions),
		cloneStringSlice(toolConfig.ExcludeTools)...,
	)

	blockedMcpServers := []BlockedMCPServer{}

	if len(argv.AllowedMcpServerNames) == 0 {
		if len(options.Settings.AllowMCPServers) > 0 {
			allowedNames := stringSet(options.Settings.AllowMCPServers)
			if len(allowedNames) > 0 {
				mcpServersConfig = filterMCPServers(mcpServersConfig, func(key string, _ any) bool {
					_, ok := allowedNames[key]
					return ok
				})
			}
		}

		if len(options.Settings.ExcludeMCPServers) > 0 {
			excludedNames := stringSet(options.Settings.ExcludeMCPServers)
			if len(excludedNames) > 0 {
				mcpServersConfig = filterMCPServers(mcpServersConfig, func(key string, _ any) bool {
					_, ok := excludedNames[key]
					return !ok
				})
			}
		}
	}

	if len(argv.AllowedMcpServerNames) > 0 {
		allowedNames := stringSet(argv.AllowedMcpServerNames)
		if len(allowedNames) > 0 {
			filtered := map[string]any{}
			for key, server := range mcpServersConfig {
				if _, ok := allowedNames[key]; ok {
					filtered[key] = server
					continue
				}
				blockedMcpServers = append(blockedMcpServers, BlockedMCPServer{
					Name:          key,
					ExtensionName: getExtensionNameFromMCPServer(server),
				})
			}
			mcpServersConfig = filtered
		} else {
			for key, server := range mcpServersConfig {
				blockedMcpServers = append(blockedMcpServers, BlockedMCPServer{
					Name:          key,
					ExtensionName: getExtensionNameFromMCPServer(server),
				})
			}
			mcpServersConfig = map[string]any{}
		}
	}

	approvalMode := ApprovalModeDefault
	if derefBool(argv.Yolo) {
		approvalMode = ApprovalModeYOLO
	}

	config := NewConfig(ConfigOptions{
		SessionID:            options.SessionID,
		EmbeddingModel:       DEFAULT_GEMINI_EMBEDDING_MODEL,
		TargetDir:            options.Workspace,
		IncludeDirectories:   cloneStringSlice(argv.IncludeDirectories),
		DebugMode:            debugMode,
		Question:             firstNonEmptyString(argv.PromptInteractive, argv.Prompt),
		CoreTools:            cloneStringSlice(options.Settings.CoreTools),
		ExcludeTools:         dedupeStrings(excludeTools),
		ToolDiscoveryCommand: cloneStringPtr(options.Settings.ToolDiscoveryCommand),
		ToolCallCommand:      cloneStringPtr(options.Settings.ToolCallCommand),
		MCPServerCommand:     cloneStringPtr(options.Settings.McpServerCommand),
		MCPServers:           cloneMap(mcpServersConfig),
		UserMemory:           memoryResult.MemoryContent,
		GeminiMdFileCount:    memoryResult.FileCount,
		ApprovalMode:         approvalMode,
		Interactive:          true,
		ShowMemoryUsage:      derefBool(argv.ShowMemoryUsage) || derefBool(argv.Show_memory_usage) || derefBool(options.Settings.ShowMemoryUsage),
		Accessibility:        options.Settings.Accessibility,
		Telemetry: TelemetrySettings{
			Enabled:      firstBoolPtr(argv.Telemetry, telemetryEnabled(options.Settings.Telemetry)),
			Target:       resolveTelemetryTarget(argv.TelemetryTarget, options.Settings.Telemetry),
			OtlpEndpoint: resolveOtlpEndpoint(argv.TelemetryOtlpEndpoint, options.Settings.Telemetry),
			LogPrompts:   firstBoolPtr(argv.TelemetryLogPrompts, telemetryLogPrompts(options.Settings.Telemetry)),
			Outfile:      firstStringPtr(argv.TelemetryOutfile, telemetryOutfile(options.Settings.Telemetry)),
		},
		UsageStatisticsEnabled: derefBoolWithDefault(options.Settings.UsageStatisticsEnabled, true),
		FileFiltering: MemoryFileFilteringOptions{
			RespectGitIgnore:          cloneBoolPtr(fileFiltering.RespectGitIgnore),
			RespectGeminiIgnore:       cloneBoolPtr(fileFiltering.RespectGeminiIgnore),
			EnableRecursiveFileSearch: cloneBoolPtr(fileFiltering.EnableRecursiveFileSearch),
		},
		Checkpointing:        derefBool(argv.Checkpointing) || checkpointingEnabled(options.Settings.Checkpointing),
		Proxy:                cloneStringPtr(options.Proxy),
		CWD:                  options.Workspace,
		FileDiscoveryService: fileService,
		BugCommand:           cloneStringPtr(options.Settings.BugCommand),
		Model:                firstNonEmptyValue(resolvedModel, DEFAULT_GEMINI_MODEL),
		ExtensionLoader:      extensionLoader,
		MaxSessionTurns:      derefIntWithDefault(options.Settings.MaxSessionTurns, -1),
		ListExtensions:       derefBool(argv.ListExtensions),
		NoBrowser:            os.Getenv("NO_BROWSER") != "",
		SummarizeToolOutput:  cloneBoolPtr(options.Settings.SummarizeToolOutput),
		IdeMode:              ideMode,
		SkillsSupport:        true,
		RetryFetchErrors:     true,
		BlockedMCPServers:    blockedMcpServers,
	})

	fallbackModelHandler := func(_ string, _ string, _ error) *FallbackIntent {
		agent := geminiCliGetCurrentGeminiAgent()
		if agent == nil {
			intent := FallbackIntentStop
			return &intent
		}

		apiKeyManager := agent.GetAPIKeyManager()
		if apiKeyManager == nil || !apiKeyManager.HasMultipleKeys() {
			log.Println("[FallbackHandler] Single key mode, stopping retry")
			intent := FallbackIntentStop
			return &intent
		}

		if apiKeyManager.RotateKey() {
			intent := FallbackIntentRetryOnce
			return &intent
		}

		intent := FallbackIntentStop
		return &intent
	}

	config.SetFallbackModelHandler(fallbackModelHandler)
	return config, nil
}

func loadCliConfig(options LoadCliConfigOptions) (*Config, error) {
	return LoadCliConfig(options)
}

func mergeMcpServers(settings Settings, extensions []GeminiCLIExtension, uiMcpServers map[string]any) map[string]any {
	mcpServers := cloneMap(settings.McpServers)

	for _, extension := range extensions {
		for key, server := range extension.McpServers {
			if _, exists := mcpServers[key]; exists {
				logger.Warn(`Skipping extension MCP config for server with key "` + key + `" as it already exists.`)
				continue
			}
			mcpServers[key] = attachExtensionToMCPServer(server, extension)
		}
	}

	if uiMcpServers != nil {
		for key, server := range uiMcpServers {
			if _, exists := mcpServers[key]; exists {
				logger.Warn(`Overriding existing MCP config for server with key "` + key + `" with UI configuration.`)
			}
			mcpServers[key] = server
			log.Println("[MCP] Added UI-configured server:", key)
		}
	}

	return mcpServers
}

func mergeExcludeTools(settings Settings, extensions []GeminiCLIExtension) []string {
	combined := stringSet(settings.ExcludeTools)
	for _, extension := range extensions {
		for _, tool := range extension.ExcludeTools {
			if tool == "" {
				continue
			}
			combined[tool] = struct{}{}
		}
	}
	return flattenExcludeTools(settings.ExcludeTools, extensions, combined)
}

type mergedMCPServer struct {
	Value     any
	Extension *GeminiCLIExtension
}

func attachExtensionToMCPServer(server any, extension GeminiCLIExtension) any {
	switch value := server.(type) {
	case map[string]any:
		cloned := cloneMap(value)
		cloned["extension"] = extension
		return cloned
	default:
		extensionCopy := extension
		return mergedMCPServer{
			Value:     value,
			Extension: &extensionCopy,
		}
	}
}

func getExtensionNameFromMCPServer(server any) string {
	switch value := server.(type) {
	case map[string]any:
		if extension, ok := value["extension"]; ok {
			return getExtensionName(extension)
		}
	case mergedMCPServer:
		if value.Extension != nil {
			return value.Extension.Name
		}
	case *mergedMCPServer:
		if value != nil && value.Extension != nil {
			return value.Extension.Name
		}
	}
	return ""
}

func getExtensionName(value any) string {
	switch extension := value.(type) {
	case GeminiCLIExtension:
		return extension.Name
	case *GeminiCLIExtension:
		if extension != nil {
			return extension.Name
		}
	}
	return ""
}

func mergeMemoryFileFilteringOptions(defaults MemoryFileFilteringOptions, override *MemoryFileFilteringOptions) MemoryFileFilteringOptions {
	merged := MemoryFileFilteringOptions{
		RespectGitIgnore:          cloneBoolPtr(defaults.RespectGitIgnore),
		RespectGeminiIgnore:       cloneBoolPtr(defaults.RespectGeminiIgnore),
		EnableRecursiveFileSearch: cloneBoolPtr(defaults.EnableRecursiveFileSearch),
	}
	if override == nil {
		return merged
	}
	if override.RespectGitIgnore != nil {
		merged.RespectGitIgnore = cloneBoolPtr(override.RespectGitIgnore)
	}
	if override.RespectGeminiIgnore != nil {
		merged.RespectGeminiIgnore = cloneBoolPtr(override.RespectGeminiIgnore)
	}
	if override.EnableRecursiveFileSearch != nil {
		merged.EnableRecursiveFileSearch = cloneBoolPtr(override.EnableRecursiveFileSearch)
	}
	return merged
}

func telemetryEnabled(settings *TelemetrySettings) *bool {
	if settings == nil {
		return nil
	}
	return settings.Enabled
}

func telemetryLogPrompts(settings *TelemetrySettings) *bool {
	if settings == nil {
		return nil
	}
	return settings.LogPrompts
}

func telemetryOutfile(settings *TelemetrySettings) *string {
	if settings == nil {
		return nil
	}
	return settings.Outfile
}

func checkpointingEnabled(settings *CheckpointingSettings) bool {
	return settings != nil && derefBool(settings.Enabled)
}

func resolveTelemetryTarget(argvTarget *string, telemetry *TelemetrySettings) *TelemetryTarget {
	if argvTarget != nil && *argvTarget != "" {
		target := TelemetryTarget(*argvTarget)
		return &target
	}
	if telemetry == nil || telemetry.Target == nil {
		return nil
	}
	target := *telemetry.Target
	return &target
}

func resolveOtlpEndpoint(argvEndpoint *string, telemetry *TelemetrySettings) *string {
	if argvEndpoint != nil && *argvEndpoint != "" {
		return cloneStringPtr(argvEndpoint)
	}
	if envEndpoint := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"); envEndpoint != "" {
		return &envEndpoint
	}
	if telemetry == nil {
		return nil
	}
	return cloneStringPtr(telemetry.OtlpEndpoint)
}

func filterMCPServers(source map[string]any, keep func(key string, server any) bool) map[string]any {
	filtered := make(map[string]any, len(source))
	for key, server := range source {
		if keep(key, server) {
			filtered[key] = server
		}
	}
	return filtered
}

func flattenExcludeTools(base []string, extensions []GeminiCLIExtension, all map[string]struct{}) []string {
	result := make([]string, 0, len(all))
	seen := map[string]struct{}{}

	appendIfNeeded := func(value string) {
		if value == "" {
			return
		}
		if _, ok := all[value]; !ok {
			return
		}
		if _, exists := seen[value]; exists {
			return
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}

	for _, value := range base {
		appendIfNeeded(value)
	}
	for _, extension := range extensions {
		for _, value := range extension.ExcludeTools {
			appendIfNeeded(value)
		}
	}

	return result
}

func cloneExtensions(extensions []GeminiCLIExtension) []GeminiCLIExtension {
	if len(extensions) == 0 {
		return []GeminiCLIExtension{}
	}
	cloned := make([]GeminiCLIExtension, 0, len(extensions))
	for _, extension := range extensions {
		cloned = append(cloned, GeminiCLIExtension{
			Name:         extension.Name,
			Version:      extension.Version,
			IsActive:     extension.IsActive,
			Path:         extension.Path,
			ContextFiles: cloneStringSlice(extension.ContextFiles),
			ID:           extension.ID,
			Skills:       cloneSkills(extension.Skills),
			McpServers:   cloneMap(extension.McpServers),
			ExcludeTools: cloneStringSlice(extension.ExcludeTools),
		})
	}
	return cloned
}

func cloneSkills(skills []SkillDefinition) []SkillDefinition {
	if len(skills) == 0 {
		return []SkillDefinition{}
	}
	cloned := make([]SkillDefinition, len(skills))
	copy(cloned, skills)
	return cloned
}

func cloneMap(source map[string]any) map[string]any {
	if len(source) == 0 {
		return map[string]any{}
	}
	cloned := make(map[string]any, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func cloneStringSlice(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func dedupeStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	seen := map[string]struct{}{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func stringSet(values []string) map[string]struct{} {
	result := map[string]struct{}{}
	for _, value := range values {
		if value == "" {
			continue
		}
		result[value] = struct{}{}
	}
	return result
}

func cloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneBoolPtr(value *bool) *bool {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func firstStringPtr(values ...*string) *string {
	for _, value := range values {
		if value != nil && *value != "" {
			return cloneStringPtr(value)
		}
	}
	return nil
}

func firstBoolPtr(values ...*bool) *bool {
	for _, value := range values {
		if value != nil {
			return cloneBoolPtr(value)
		}
	}
	return nil
}

func firstNonEmptyString(values ...*string) string {
	for _, value := range values {
		if value != nil && *value != "" {
			return *value
		}
	}
	return ""
}

func firstNonEmptyValue(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func derefStringWithDefault(value *string, fallback string) string {
	if value == nil || *value == "" {
		return fallback
	}
	return *value
}

func derefBool(value *bool) bool {
	return value != nil && *value
}

func derefBoolWithDefault(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func derefIntWithDefault(value *int, fallback int) int {
	if value == nil {
		return fallback
	}
	return *value
}

func envTruthy(key string) bool {
	value := os.Getenv(key)
	return value == "true" || value == "1"
}
