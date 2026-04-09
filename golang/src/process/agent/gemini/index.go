/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package gemini

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const aionuiFilesMarker = "[[AION_FILES]]"

// currentGeminiAgent mirrors the module-global registry used by
// src/process/agent/gemini/index.ts.
var currentGeminiAgent *GeminiAgent

// AuthType mirrors the subset of @office-ai/aioncli-core.AuthType used by the
// TypeScript source. Keep this file-local until the shared Go mirror exists.
type AuthType string

const (
	AuthTypeUseGemini        AuthType = "USE_GEMINI"
	AuthTypeUseVertexAI      AuthType = "USE_VERTEX_AI"
	AuthTypeLoginWithGoogle  AuthType = "LOGIN_WITH_GOOGLE"
	AuthTypeUseOpenAI        AuthType = "USE_OPENAI"
	AuthTypeUseAnthropic     AuthType = "USE_ANTHROPIC"
	AuthTypeUseBedrock       AuthType = "USE_BEDROCK"
	authTypeBedrockAccessKey string   = "accessKey"
	authTypeBedrockProfile   string   = "profile"
)

// StreamEvent mirrors the event object passed to onStreamEvent in the TS code.
type StreamEvent struct {
	Type  string `json:"type"`
	Data  any    `json:"data"`
	MsgID string `json:"msg_id"`
}

// GeminiProviderBedrockConfig mirrors the Bedrock config shape used by the TS
// model object.
type GeminiProviderBedrockConfig struct {
	AuthMethod      string  `json:"authMethod"`
	Region          string  `json:"region"`
	AccessKeyID     *string `json:"accessKeyId,omitempty"`
	SecretAccessKey *string `json:"secretAccessKey,omitempty"`
	Profile         *string `json:"profile,omitempty"`
}

// GeminiProviderWithModel mirrors the subset of TProviderWithModel consumed by
// this file.
type GeminiProviderWithModel struct {
	Platform       string                       `json:"platform"`
	BaseURL        string                       `json:"baseUrl"`
	APIKey         string                       `json:"apiKey"`
	UseModel       string                       `json:"useModel"`
	ModelProtocols map[string]string            `json:"modelProtocols,omitempty"`
	BedrockConfig  *GeminiProviderBedrockConfig `json:"bedrockConfig,omitempty"`
}

// GeminiAgent2Options mirrors the constructor options from the TS file.
type GeminiAgent2Options struct {
	Workspace          string  `json:"workspace"`
	Proxy              *string `json:"proxy,omitempty"`
	Model              GeminiProviderWithModel
	WebSearchEngine    *string        `json:"webSearchEngine,omitempty"`
	YoloMode           bool           `json:"yoloMode,omitempty"`
	GoogleCloudProject *string        `json:"GOOGLE_CLOUD_PROJECT,omitempty"`
	McpServers         map[string]any `json:"mcpServers,omitempty"`
	ContextFileName    *string        `json:"contextFileName,omitempty"`
	OnStreamEvent      func(event StreamEvent)
	PresetRules        *string  `json:"presetRules,omitempty"`
	ContextContent     *string  `json:"contextContent,omitempty"`
	SkillsDir          *string  `json:"skillsDir,omitempty"`
	EnabledSkills      []string `json:"enabledSkills,omitempty"`
}

// TrackedToolCall mirrors the stored tracked call entries in a minimal form.
type TrackedToolCall struct {
	ResponseSubmittedToGemini bool `json:"responseSubmittedToGemini,omitempty"`
}

// ConversationToolConfig preserves the constructor state from the TS file.
type ConversationToolConfig struct {
	Proxy           *string
	WebSearchEngine string
}

// Settings is a file-local placeholder for cli/settings.ts.
type Settings struct {
	ContextFileName *string `json:"contextFileName,omitempty"`
}

// GeminiAgentConfig is a file-local placeholder for the CLI config returned by
// loadCliConfig().
type GeminiAgentConfig struct{}

// GeminiClient is a file-local placeholder for the aioncli-core GeminiClient.
type GeminiClient struct{}

// CoreToolScheduler is a file-local placeholder for the aioncli-core
// CoreToolScheduler.
type CoreToolScheduler struct{}

// AbortController mirrors the subset of AbortController behavior needed by the
// current file.
type AbortController struct {
	mu      sync.RWMutex
	aborted bool
}

// Abort marks the controller as aborted.
func (controller *AbortController) Abort() {
	if controller == nil {
		return
	}

	controller.mu.Lock()
	controller.aborted = true
	controller.mu.Unlock()
}

// Aborted reports whether Abort() has been called.
func (controller *AbortController) Aborted() bool {
	if controller == nil {
		return false
	}

	controller.mu.RLock()
	defer controller.mu.RUnlock()
	return controller.aborted
}

// GeminiAgent mirrors src/process/agent/gemini/index.ts GeminiAgent.
type GeminiAgent struct {
	config                   *GeminiAgentConfig
	workspace                *string
	proxy                    *string
	model                    *GeminiProviderWithModel
	webSearchEngine          *string
	yoloMode                 bool
	googleCloudProject       *string
	mcpServers               map[string]any
	geminiClient             *GeminiClient
	authType                 *AuthType
	scheduler                *CoreToolScheduler
	trackedCalls             []TrackedToolCall
	abortController          *AbortController
	activeMsgID              *string
	onStreamEvent            func(event StreamEvent)
	presetRules              *string
	contextContent           *string
	toolConfig               ConversationToolConfig
	apiKeyManager            any
	settings                 *Settings
	historyPrefix            *string
	historyUsedOnce          bool
	skillsIndexPrependedOnce bool
	contextFileName          *string
	skillsDir                *string
	enabledSkills            []string
	bootstrapErr             error
}

// BuildFileServer mirrors the static buildFileServer() entry point.
func BuildFileServer(workspace string) any {
	_ = workspace

	// TODO(refactor-go): Wire process/agent/gemini FileDiscoveryService.
	return nil
}

// NewGeminiAgent mirrors the TS constructor and eagerly initializes the
// instance state.
func NewGeminiAgent(options GeminiAgent2Options) *GeminiAgent {
	agent := &GeminiAgent{
		workspace:          stringPointer(options.Workspace),
		proxy:              options.Proxy,
		model:              &options.Model,
		yoloMode:           options.YoloMode,
		googleCloudProject: options.GoogleCloudProject,
		mcpServers:         map[string]any{},
		onStreamEvent:      options.OnStreamEvent,
		presetRules:        options.PresetRules,
		contextFileName:    options.ContextFileName,
		skillsDir:          options.SkillsDir,
		enabledSkills:      cloneStringSlice(options.EnabledSkills),
		contextContent:     options.ContextContent,
		trackedCalls:       []TrackedToolCall{},
	}

	if options.WebSearchEngine != nil && *options.WebSearchEngine != "" {
		agent.webSearchEngine = stringPointer(*options.WebSearchEngine)
	} else {
		agent.webSearchEngine = stringPointer("default")
	}

	if len(options.McpServers) > 0 {
		agent.mcpServers = cloneMap(options.McpServers)
	}

	if agent.model != nil {
		authType := getProviderAuthType(*agent.model)
		agent.authType = &authType
	}

	if agent.onStreamEvent == nil {
		agent.onStreamEvent = func(StreamEvent) {}
	}

	if agent.presetRules == nil && options.ContextContent != nil {
		agent.contextContent = stringPointer(*options.ContextContent)
	}
	if agent.contextContent == nil && options.PresetRules != nil {
		agent.contextContent = stringPointer(*options.PresetRules)
	}

	agent.initClientEnv()
	agent.toolConfig = ConversationToolConfig{
		Proxy:           agent.proxy,
		WebSearchEngine: derefString(agent.webSearchEngine),
	}

	currentGeminiAgent = agent
	if agent.bootstrapErr == nil {
		agent.bootstrapErr = agent.initialize()
	}
	return agent
}

// HasGoogleOAuthCredentials mirrors hasGoogleOAuthCredentials() from the TS
// file.
func HasGoogleOAuthCredentials() bool {
	homeDir, err := os.UserHomeDir()
	if err != nil || homeDir == "" {
		return false
	}

	credentialsPath := filepath.Join(homeDir, ".gemini", "oauth_creds.json")
	content, err := os.ReadFile(credentialsPath)
	if err != nil || len(content) == 0 {
		return false
	}

	var credentials map[string]any
	if err := json.Unmarshal(content, &credentials); err != nil {
		return false
	}

	_, hasAccessToken := credentials["access_token"]
	_, hasRefreshToken := credentials["refresh_token"]
	return hasAccessToken || hasRefreshToken
}

// GetApiKeyManager mirrors the getter used by flashFallbackHandler.
func (agent *GeminiAgent) GetApiKeyManager() any {
	if agent == nil {
		return nil
	}

	return agent.apiKeyManager
}

func (agent *GeminiAgent) createAbortController() *AbortController {
	agent.abortController = &AbortController{}
	return agent.abortController
}

func (agent *GeminiAgent) initClientEnv() {
	if agent == nil || agent.model == nil || agent.authType == nil {
		return
	}

	setFallbackEnv := func(key string, values ...string) {
		for _, value := range values {
			if value == "" || value == "undefined" {
				continue
			}

			_ = os.Setenv(key, value)
		}
	}

	clearAllAuthEnvVars := func() {
		keys := []string{
			"GEMINI_API_KEY",
			"GOOGLE_GEMINI_BASE_URL",
			"GOOGLE_API_KEY",
			"GOOGLE_GENAI_USE_VERTEXAI",
			"GOOGLE_CLOUD_PROJECT",
			"OPENAI_BASE_URL",
			"OPENAI_API_KEY",
			"ANTHROPIC_BASE_URL",
			"ANTHROPIC_API_KEY",
			"AWS_ACCESS_KEY_ID",
			"AWS_SECRET_ACCESS_KEY",
			"AWS_PROFILE",
			"AWS_REGION",
		}

		for _, key := range keys {
			_ = os.Unsetenv(key)
		}
	}

	agent.initializeMultiKeySupport()

	currentAPIKey := func() string {
		// TODO(refactor-go): Replace with direct common/api/ApiKeyManager usage
		// once that package compiles in the shared Go port.
		return agent.model.APIKey
	}

	clearAllAuthEnvVars()

	isNewAPI := isNewAPIPlatform(agent.model.Platform)
	baseURL := agent.model.BaseURL
	if isNewAPI {
		baseURL = normalizeNewAPIBaseURL(agent.model.BaseURL, *agent.authType)
	}

	switch *agent.authType {
	case AuthTypeUseGemini:
		setFallbackEnv("GEMINI_API_KEY", currentAPIKey())
		setFallbackEnv("GOOGLE_GEMINI_BASE_URL", baseURL)
		return
	case AuthTypeUseVertexAI:
		setFallbackEnv("GOOGLE_API_KEY", currentAPIKey())
		_ = os.Setenv("GOOGLE_GENAI_USE_VERTEXAI", "true")
		return
	case AuthTypeLoginWithGoogle:
		if project := strings.TrimSpace(derefString(agent.googleCloudProject)); project != "" {
			_ = os.Setenv("GOOGLE_CLOUD_PROJECT", project)
		}
		return
	case AuthTypeUseOpenAI:
		setFallbackEnv("OPENAI_BASE_URL", baseURL)
		setFallbackEnv("OPENAI_API_KEY", currentAPIKey())
		return
	case AuthTypeUseAnthropic:
		setFallbackEnv("ANTHROPIC_BASE_URL", baseURL)
		setFallbackEnv("ANTHROPIC_API_KEY", currentAPIKey())
		return
	case AuthTypeUseBedrock:
		if agent.model.BedrockConfig == nil {
			agent.bootstrapErr = fmt.Errorf("Bedrock configuration missing")
			return
		}

		_ = os.Setenv("AWS_REGION", agent.model.BedrockConfig.Region)
		switch agent.model.BedrockConfig.AuthMethod {
		case authTypeBedrockAccessKey:
			if derefString(agent.model.BedrockConfig.AccessKeyID) == "" || derefString(agent.model.BedrockConfig.SecretAccessKey) == "" {
				agent.bootstrapErr = fmt.Errorf("AWS credentials missing for access key authentication")
				return
			}

			_ = os.Setenv("AWS_ACCESS_KEY_ID", derefString(agent.model.BedrockConfig.AccessKeyID))
			_ = os.Setenv("AWS_SECRET_ACCESS_KEY", derefString(agent.model.BedrockConfig.SecretAccessKey))
		case authTypeBedrockProfile:
			if strings.TrimSpace(derefString(agent.model.BedrockConfig.Profile)) == "" {
				agent.bootstrapErr = fmt.Errorf("AWS profile name missing")
				return
			}

			_ = os.Setenv("AWS_PROFILE", derefString(agent.model.BedrockConfig.Profile))
			_ = os.Unsetenv("AWS_ACCESS_KEY_ID")
			_ = os.Unsetenv("AWS_SECRET_ACCESS_KEY")
		}
	}
}

func (agent *GeminiAgent) initializeMultiKeySupport() {
	if agent == nil || agent.model == nil || agent.authType == nil {
		return
	}

	apiKey := agent.model.APIKey
	if apiKey == "" || (!strings.Contains(apiKey, ",") && !strings.Contains(apiKey, "\n")) {
		return
	}

	switch *agent.authType {
	case AuthTypeUseOpenAI, AuthTypeUseGemini, AuthTypeUseAnthropic:
		// TODO(refactor-go): Wire common/api.NewApiKeyManager(apiKey, authType).
		agent.apiKeyManager = nil
	}
}

func (agent *GeminiAgent) enrichErrorMessage(errorMessage string) string {
	reportPattern := regexp.MustCompile(`(?i)Full report available at:\s*(.+?\.json)`)
	reportMatch := reportPattern.FindStringSubmatch(errorMessage)
	lowerMessage := strings.ToLower(errorMessage)

	if strings.Contains(lowerMessage, "model_capacity_exhausted") ||
		strings.Contains(lowerMessage, "no capacity available") ||
		strings.Contains(lowerMessage, "resource_exhausted") ||
		strings.Contains(lowerMessage, "ratelimitexceeded") {
		return errorMessage + "\nQuota exhausted on this model."
	}

	if len(reportMatch) < 2 || strings.TrimSpace(reportMatch[1]) == "" {
		return errorMessage
	}

	reportContent, err := os.ReadFile(strings.TrimSpace(reportMatch[1]))
	if err != nil {
		return errorMessage
	}

	reportLower := strings.ToLower(string(reportContent))
	if strings.Contains(reportLower, "quota") ||
		strings.Contains(reportLower, "resource_exhausted") ||
		strings.Contains(reportLower, "exhausted") {
		return errorMessage + "\nQuota exhausted on this model."
	}

	return errorMessage
}

func (agent *GeminiAgent) initialize() error {
	if agent == nil || agent.workspace == nil || strings.TrimSpace(*agent.workspace) == "" {
		return geminiTodo("workspace is required for GeminiAgent.initialize()")
	}

	if err := os.MkdirAll(*agent.workspace, 0o755); err != nil {
		return err
	}

	if _, err := filepath.EvalSymlinks(*agent.workspace); err != nil && !os.IsNotExist(err) {
		return err
	}

	settings := &Settings{}
	if agent.contextFileName != nil {
		settings.ContextFileName = stringPointer(*agent.contextFileName)
	}
	agent.settings = settings

	if agent.authType != nil && *agent.authType == AuthTypeLoginWithGoogle && !HasGoogleOAuthCredentials() {
		return fmt.Errorf(
			"Google OAuth authentication not configured. Please run \"gemini\" CLI to authenticate first, or switch to an API key-based agent.",
		)
	}

	// TODO(refactor-go): Wire cli/loadSettings, cli/extension.loadExtensions,
	// cli/config.loadCliConfig, config.initialize(), clearOauthClientCache(),
	// config.refreshAuth(), config.getGeminiClient(), tool registration, and
	// CoreToolScheduler initialization.
	return geminiTodo("wire Gemini CLI bootstrap dependencies in process/agent/gemini/index.go")
}

func (agent *GeminiAgent) initToolScheduler(_settings *Settings) error {
	if agent == nil {
		return geminiTodo("GeminiAgent is nil in initToolScheduler")
	}

	// TODO(refactor-go): Wire aioncli-core CoreToolScheduler and
	// cli/useReactToolScheduler.mapToDisplay handling.
	return geminiTodo("wire CoreToolScheduler in process/agent/gemini/index.go")
}

func (agent *GeminiAgent) handleMessage(
	_stream any,
	msgID string,
	abortController *AbortController,
	_query any,
	_retryCount int,
) error {
	if agent == nil {
		return geminiTodo("GeminiAgent is nil in handleMessage")
	}

	if abortController != nil && abortController.Aborted() {
		return nil
	}

	// TODO(refactor-go): Wire processGeminiStreamEvents(), stream resilience,
	// invalid_stream retries, tool scheduling, tool response compaction, and
	// globalToolCallGuard handling.
	agent.emitStreamEvent("error", geminiTodo("wire Gemini stream processing in process/agent/gemini/index.go").Error(), freshMsgID())
	return nil
}

func (agent *GeminiAgent) isNavigationTool(_toolName string) bool {
	// TODO(refactor-go): Replace with direct common/chat/navigation.
	return false
}

func (agent *GeminiAgent) emitPreviewForNavigationTools(_toolCallRequests []map[string]any, _msgID string) {
	// TODO(refactor-go): Replace with direct NavigationInterceptor.isNavigationTool()
	// and NavigationInterceptor.extractURL() calls once that package dependency is
	// compiled in the shared Go port.
}

func (agent *GeminiAgent) SubmitQuery(
	query any,
	msgID string,
	abortController *AbortController,
	options *SubmitQueryOptions,
) *string {
	if agent == nil {
		return nil
	}

	agent.activeMsgID = stringPointer(msgID)
	promptID := ""
	if options != nil && options.PromptID != nil {
		promptID = *options.PromptID
	}
	if promptID == "" {
		promptID = freshPromptID()
	}
	if options == nil || !options.IsContinuation {
		// TODO(refactor-go): Wire startNewPrompt() from process/agent/gemini/utils.
	}

	agent.emitStreamEvent("start", "", msgID)

	if err := agent.handleMessage(nil, msgID, abortController, query, 0); err != nil {
		agent.emitStreamEvent("error", agent.enrichErrorMessage(err.Error()), freshMsgID())
	}

	agent.emitStreamEvent("finish", "", msgID)
	return stringPointer(promptID)
}

// SubmitQueryOptions mirrors the optional TS submitQuery() options object.
type SubmitQueryOptions struct {
	PromptID       *string `json:"prompt_id,omitempty"`
	IsContinuation bool    `json:"isContinuation,omitempty"`
}

// Send mirrors GeminiAgent.send() using the currently available Go
// dependencies. The unresolved external CLI processing remains TODO-scoped.
func (agent *GeminiAgent) Send(message any, msgID string, files []string) *string {
	if agent == nil {
		return nil
	}

	if agent.bootstrapErr != nil {
		agent.emitStreamEvent("error", agent.bootstrapErr.Error(), msgID)
		agent.emitStreamEvent("finish", nil, msgID)
		return nil
	}

	abortController := agent.createAbortController()
	normalizedMessage := stripFilesMarkerFromMessage(message)
	normalizedMessage = appendFilesToMessage(normalizedMessage, files)
	normalizedMessage = agent.prependHistoryPrefix(normalizedMessage)
	normalizedMessage = agent.prependRulesPrefix(normalizedMessage)

	if agent.authType != nil && *agent.authType == AuthTypeLoginWithGoogle {
		// TODO(refactor-go): Wire cli/oauthTokenManager.getGlobalTokenManager()
		// and checkAndRefreshIfNeeded().
	}

	// TODO(refactor-go): Wire cli/atCommandProcessor.handleAtCommand() and pass
	// the processed query into geminiClient.sendMessageStream().
	todoErr := geminiTodo("wire @ command processing and Gemini send pipeline in process/agent/gemini/index.go")
	agent.emitStreamEvent("error", todoErr.Error(), msgID)
	agent.emitStreamEvent("finish", nil, msgID)
	_ = normalizedMessage
	_ = abortController
	return nil
}

// Stop mirrors the TS stop() method.
func (agent *GeminiAgent) Stop() {
	if agent == nil || agent.abortController == nil {
		return
	}

	agent.abortController.Abort()
}

// InjectConversationHistory mirrors injectConversationHistory() at the level
// currently possible in this isolated file port.
func (agent *GeminiAgent) InjectConversationHistory(text string) error {
	if agent == nil || agent.workspace == nil || agent.settings == nil {
		return nil
	}

	historyPrefix := fmt.Sprintf("Conversation history (recent):\n%s\n\n", text)
	agent.historyPrefix = stringPointer(historyPrefix)
	agent.historyUsedOnce = false
	agent.skillsIndexPrependedOnce = false

	// TODO(refactor-go): Wire geminiClient.resetChat(),
	// refreshServerHierarchicalMemory(), and config.setUserMemory().
	return nil
}

// GetCurrentGeminiAgent mirrors the helper exported by the TS file.
func GetCurrentGeminiAgent() *GeminiAgent {
	return currentGeminiAgent
}

func (agent *GeminiAgent) prependHistoryPrefix(message any) any {
	if agent == nil || agent.historyPrefix == nil || agent.historyUsedOnce {
		return message
	}

	text := messageToText(message)
	if text == "" {
		return message
	}

	agent.historyUsedOnce = true
	return *agent.historyPrefix + text
}

func (agent *GeminiAgent) prependRulesPrefix(message any) any {
	if agent == nil || agent.skillsIndexPrependedOnce {
		return message
	}

	rulesContent := derefString(agent.presetRules)
	if rulesContent == "" {
		rulesContent = derefString(agent.contextContent)
	}

	agent.skillsIndexPrependedOnce = true
	if rulesContent == "" {
		return message
	}

	text := messageToText(message)
	if text == "" {
		return message
	}

	prefix := "[Assistant Rules - You MUST follow these instructions]\n" + rulesContent + "\n\n[User Request]\n"
	return prefix + text
}

func (agent *GeminiAgent) emitStreamEvent(eventType string, data any, msgID string) {
	if agent == nil || agent.onStreamEvent == nil {
		return
	}

	agent.onStreamEvent(StreamEvent{
		Type:  eventType,
		Data:  data,
		MsgID: msgID,
	})
}

func messageToText(message any) string {
	switch typedMessage := message.(type) {
	case string:
		return typedMessage
	case *string:
		return derefString(typedMessage)
	case []map[string]string:
		if len(typedMessage) == 0 {
			return ""
		}
		return typedMessage[0]["text"]
	case []map[string]any:
		if len(typedMessage) == 0 {
			return ""
		}
		if text, ok := typedMessage[0]["text"].(string); ok {
			return text
		}
		return ""
	default:
		return ""
	}
}

func stripFilesMarkerFromMessage(message any) any {
	text := messageToText(message)
	if text == "" {
		return message
	}

	markerIndex := strings.Index(text, aionuiFilesMarker)
	if markerIndex == -1 {
		return message
	}

	return strings.TrimRight(text[:markerIndex], " \t\r\n")
}

func appendFilesToMessage(message any, files []string) any {
	if len(files) == 0 {
		return message
	}

	text := messageToText(message)
	if text == "" {
		return message
	}

	refs := make([]string, 0, len(files))
	for _, filePath := range files {
		if strings.TrimSpace(filePath) == "" {
			continue
		}
		refs = append(refs, "@"+filePath)
	}

	if len(refs) == 0 {
		return message
	}

	return text + " " + strings.Join(refs, " ")
}

func getProviderAuthType(provider GeminiProviderWithModel) AuthType {
	if isNewAPIPlatform(provider.Platform) && provider.UseModel != "" && provider.ModelProtocols != nil {
		if protocol, ok := provider.ModelProtocols[provider.UseModel]; ok && protocol != "" {
			return getAuthTypeFromPlatform(protocol)
		}
	}

	return getAuthTypeFromPlatform(provider.Platform)
}

func getAuthTypeFromPlatform(platform string) AuthType {
	platformLower := strings.ToLower(platform)

	switch {
	case strings.Contains(platformLower, "gemini-with-google-auth"):
		return AuthTypeLoginWithGoogle
	case strings.Contains(platformLower, "gemini-vertex-ai"), strings.Contains(platformLower, "vertex-ai"):
		return AuthTypeUseVertexAI
	case strings.Contains(platformLower, "gemini"), strings.Contains(platformLower, "google"):
		return AuthTypeUseGemini
	case strings.Contains(platformLower, "anthropic"), strings.Contains(platformLower, "claude"):
		return AuthTypeUseAnthropic
	case strings.Contains(platformLower, "bedrock"):
		return AuthTypeUseBedrock
	default:
		return AuthTypeUseOpenAI
	}
}

func isNewAPIPlatform(platform string) bool {
	return platform == "new-api"
}

func normalizeNewAPIBaseURL(baseURL string, authType AuthType) string {
	if baseURL == "" {
		return baseURL
	}

	rootURL := strings.TrimRight(baseURL, "/")
	rootURL = strings.TrimSuffix(rootURL, "/v1")
	rootURL = strings.TrimSuffix(rootURL, "/v1beta")

	switch authType {
	case AuthTypeUseOpenAI:
		return rootURL + "/v1"
	case AuthTypeUseGemini, AuthTypeUseAnthropic:
		return rootURL
	default:
		return rootURL
	}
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
		return nil
	}

	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func stringPointer(value string) *string {
	return &value
}

func freshPromptID() string {
	return fmt.Sprintf("prompt-%d", time.Now().UnixNano())
}

func freshMsgID() string {
	return fmt.Sprintf("msg-%d", time.Now().UnixNano())
}

func geminiTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
