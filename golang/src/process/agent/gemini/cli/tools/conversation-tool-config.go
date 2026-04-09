/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package tools

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
)

type AuthType string

const (
	AuthTypeLoginWithGoogle AuthType = "LOGIN_WITH_GOOGLE"
	AuthTypeUseVertexAI     AuthType = "USE_VERTEX_AI"
)

const (
	conversationToolConfigWebSearchGoogle  = "google"
	conversationToolConfigWebSearchDefault = "default"
)

type ConversationToolConfigOptions struct {
	Proxy           string  `json:"proxy"`
	WebSearchEngine *string `json:"webSearchEngine,omitempty"`
}

type TProviderWithModel struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	BaseURL  string `json:"baseUrl"`
	APIKey   string `json:"apiKey"`
	UseModel string `json:"useModel"`
}

type ConversationToolConfigData struct {
	UseGeminiWebSearch bool                `json:"useGeminiWebSearch"`
	UseAionuiWebFetch  bool                `json:"useAionuiWebFetch"`
	GeminiModel        *TProviderWithModel `json:"geminiModel,omitempty"`
	ExcludeTools       []string            `json:"excludeTools,omitempty"`
}

type DedicatedConfigOptions struct {
	SessionID         string `json:"sessionId"`
	TargetDir         string `json:"targetDir"`
	CWD               string `json:"cwd"`
	DebugMode         bool   `json:"debugMode"`
	Question          string `json:"question"`
	UserMemory        string `json:"userMemory"`
	GeminiMdFileCount int    `json:"geminiMdFileCount"`
	Model             string `json:"model"`
}

type ConversationToolRegistry interface {
	RegisterTool(tool any)
}

type ConversationToolGeminiClient interface {
	SetTools() error
}

type ConversationToolConfigRuntime interface {
	GetToolRegistry() (ConversationToolRegistry, error)
	GetMessageBus() any
	Initialize() error
	RefreshAuth(authType AuthType) error
	GetGeminiClient() ConversationToolGeminiClient
}

var (
	// TODO(refactor-go): Wire common/platform.getPlatformServices().paths.getDataDir().
	conversationToolConfigGetDataDir func() (string, error)
	// TODO(refactor-go): Wire uuid() from common/utils.
	conversationToolConfigUUID func() string
	// TODO(refactor-go): Wire cli.NewConfig(...) or the direct Config constructor.
	conversationToolConfigNewDedicatedConfig func(options DedicatedConfigOptions) (ConversationToolConfigRuntime, error)
	// TODO(refactor-go): Wire WebFetchTool constructor from web-fetch.go.
	conversationToolConfigNewWebFetchTool func(geminiClient ConversationToolGeminiClient, messageBus any) any
	// TODO(refactor-go): Wire WebSearchTool constructor from web-search.go.
	conversationToolConfigNewWebSearchTool func(config ConversationToolConfigRuntime, messageBus any) any
)

func getGeminiWebSearchRuntimeDir() (string, error) {
	if conversationToolConfigGetDataDir == nil {
		return "", conversationToolConfigTODO(
			"wire common/platform.getPlatformServices().paths.getDataDir()",
		)
	}

	dataDir, err := conversationToolConfigGetDataDir()
	if err != nil {
		return "", err
	}

	if dataDir == "" {
		return "", conversationToolConfigTODO(
			"common/platform.getPlatformServices().paths.getDataDir() returned an empty path",
		)
	}

	return filepath.Join(dataDir, "runtime", "gemini-websearch"), nil
}

// ConversationToolConfig mirrors src/process/agent/gemini/cli/tools/conversation-tool-config.ts.
type ConversationToolConfig struct {
	useGeminiWebSearch    bool
	useAionuiWebFetch     bool
	geminiModel           *TProviderWithModel
	excludeTools          []string
	dedicatedGeminiClient ConversationToolGeminiClient
	dedicatedConfig       ConversationToolConfigRuntime
	webSearchEngine       string
	proxy                 string
}

func NewConversationToolConfig(options ConversationToolConfigOptions) *ConversationToolConfig {
	webSearchEngine := conversationToolConfigWebSearchDefault
	if options.WebSearchEngine != nil && *options.WebSearchEngine != "" {
		webSearchEngine = *options.WebSearchEngine
	}

	return &ConversationToolConfig{
		webSearchEngine: webSearchEngine,
		proxy:           options.Proxy,
		excludeTools:    []string{},
	}
}

// InitializeForConversation decides the tool configuration once per conversation.
func (config *ConversationToolConfig) InitializeForConversation(authType AuthType) error {
	if config == nil {
		return nil
	}

	config.useAionuiWebFetch = true
	config.excludeTools = append(config.excludeTools, "web_fetch")

	if config.webSearchEngine == conversationToolConfigWebSearchGoogle {
		if authType == AuthTypeLoginWithGoogle || authType == AuthTypeUseVertexAI {
			config.useGeminiWebSearch = true
			config.excludeTools = append(config.excludeTools, "google_web_search")
		} else {
			config.useGeminiWebSearch = false
		}
	}

	return nil
}

func (config *ConversationToolConfig) findBestGeminiModel() *TProviderWithModel {
	if config == nil {
		return nil
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[ConversationTools] Error finding Gemini model: %v", recovered)
		}
	}()

	hasGoogleAuth := config.webSearchEngine == conversationToolConfigWebSearchGoogle
	if !hasGoogleAuth {
		return nil
	}

	if conversationToolConfigUUID == nil {
		log.Printf(
			"[ConversationTools] Error finding Gemini model: %v",
			conversationToolConfigTODO("wire uuid() from common/utils"),
		)
		return nil
	}

	return &TProviderWithModel{
		ID:       conversationToolConfigUUID(),
		Name:     "Gemini Google Auth",
		Platform: "gemini-with-google-auth",
		BaseURL:  "",
		APIKey:   "",
		UseModel: "gemini-2.5-flash",
	}
}

func (config *ConversationToolConfig) createDedicatedGeminiConfig(
	geminiModel *TProviderWithModel,
) (ConversationToolConfigRuntime, error) {
	runtimeDir, err := getGeminiWebSearchRuntimeDir()
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		return nil, err
	}

	if conversationToolConfigNewDedicatedConfig == nil {
		return nil, conversationToolConfigTODO(
			"wire cli.NewConfig(...) or the direct Config constructor",
		)
	}

	return conversationToolConfigNewDedicatedConfig(DedicatedConfigOptions{
		SessionID:         fmt.Sprintf("gemini-websearch-%d", time.Now().UnixMilli()),
		TargetDir:         runtimeDir,
		CWD:               runtimeDir,
		DebugMode:         false,
		Question:          "",
		UserMemory:        "",
		GeminiMdFileCount: 0,
		Model:             geminiModel.UseModel,
	})
}

// GetConfig returns the current tool configuration snapshot.
func (config *ConversationToolConfig) GetConfig() ConversationToolConfigData {
	if config == nil {
		return ConversationToolConfigData{}
	}

	return ConversationToolConfigData{
		UseGeminiWebSearch: config.useGeminiWebSearch,
		UseAionuiWebFetch:  config.useAionuiWebFetch,
		GeminiModel:        config.geminiModel,
		ExcludeTools:       append([]string{}, config.excludeTools...),
	}
}

// RegisterCustomTools registers the custom tools for the conversation.
func (config *ConversationToolConfig) RegisterCustomTools(
	runtimeConfig ConversationToolConfigRuntime,
	geminiClient ConversationToolGeminiClient,
) error {
	if config == nil {
		return nil
	}

	if runtimeConfig == nil {
		return conversationToolConfigTODO("runtime config is required")
	}

	if geminiClient == nil {
		return conversationToolConfigTODO("gemini client is required")
	}

	toolRegistry, err := runtimeConfig.GetToolRegistry()
	if err != nil {
		return err
	}

	if config.useAionuiWebFetch {
		if conversationToolConfigNewWebFetchTool == nil {
			return conversationToolConfigTODO("wire WebFetchTool constructor from web-fetch.go")
		}

		customWebFetchTool := conversationToolConfigNewWebFetchTool(
			geminiClient,
			runtimeConfig.GetMessageBus(),
		)
		toolRegistry.RegisterTool(customWebFetchTool)
	}

	if config.useGeminiWebSearch {
		if err := config.registerGeminiWebSearchTool(toolRegistry); err != nil {
			log.Printf("Failed to register gemini_web_search tool: %v", err)
		}
	}

	return geminiClient.SetTools()
}

func (config *ConversationToolConfig) registerGeminiWebSearchTool(
	toolRegistry ConversationToolRegistry,
) error {
	if config == nil {
		return nil
	}

	if config.dedicatedConfig == nil {
		geminiModel := config.findBestGeminiModel()
		if geminiModel != nil {
			config.geminiModel = geminiModel

			dedicatedConfig, err := config.createDedicatedGeminiConfig(geminiModel)
			if err != nil {
				return err
			}

			config.dedicatedConfig = dedicatedConfig
			authType := AuthTypeLoginWithGoogle

			if err := config.dedicatedConfig.Initialize(); err != nil {
				return err
			}
			if err := config.dedicatedConfig.RefreshAuth(authType); err != nil {
				return err
			}

			config.dedicatedGeminiClient = config.dedicatedConfig.GetGeminiClient()
		}
	}

	if config.dedicatedConfig != nil && config.dedicatedGeminiClient != nil {
		if conversationToolConfigNewWebSearchTool == nil {
			return conversationToolConfigTODO("wire WebSearchTool constructor from web-search.go")
		}

		customWebSearchTool := conversationToolConfigNewWebSearchTool(
			config.dedicatedConfig,
			config.dedicatedConfig.GetMessageBus(),
		)
		toolRegistry.RegisterTool(customWebSearchTool)
	}

	return nil
}

func conversationToolConfigTODO(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
