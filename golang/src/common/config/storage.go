/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package config

import (
	types "ditto-golang/src/common/types"
)

const (
	chatStorageNamespace        = "agent.chat"
	chatMessageStorageNamespace = "agent.chat.message"
	configStorageNamespace      = "agent.config"
	envStorageNamespace         = "agent.env"
)

// ChatStorage mirrors storage.buildStorage<IChatConversationRefer>("agent.chat").
// TODO(refactor-go): Wire the Go platform storage runtime and replace this
// placeholder with the direct builder call.
var ChatStorage any

// ChatMessageStorage mirrors storage.buildStorage("agent.chat.message").
// TODO(refactor-go): Wire the Go platform storage runtime and replace this
// placeholder with the direct builder call.
var ChatMessageStorage any

// ConfigStorage mirrors storage.buildStorage<IConfigStorageRefer>("agent.config").
// TODO(refactor-go): Wire the Go platform storage runtime and replace this
// placeholder with the direct builder call.
var ConfigStorage any

// EnvStorage mirrors storage.buildStorage<IEnvStorageRefer>("agent.env").
// TODO(refactor-go): Wire the Go platform storage runtime and replace this
// placeholder with the direct builder call.
var EnvStorage any

type CodexSandboxMode string

const (
	CodexSandboxModeReadOnly         CodexSandboxMode = "read-only"
	CodexSandboxModeWorkspaceWrite   CodexSandboxMode = "workspace-write"
	CodexSandboxModeDangerFullAccess CodexSandboxMode = "danger-full-access"
)

type WebSearchEngine string

const (
	WebSearchEngineGoogle  WebSearchEngine = "google"
	WebSearchEngineDefault WebSearchEngine = "default"
)

// TODO(refactor-go): Add union-aware runtime decoding if gemini.defaultModel is
// unmarshaled from raw JSON in Go.
type GeminiDefaultModel interface {
	isGeminiDefaultModel()
}

type GeminiDefaultModelString string

func (GeminiDefaultModelString) isGeminiDefaultModel() {}

type ProviderModelSelection struct {
	ID       string `json:"id"`
	UseModel string `json:"useModel"`
}

func (ProviderModelSelection) isGeminiDefaultModel() {}

type GeminiStorageConfig struct {
	AuthType            string            `json:"authType"`
	Proxy               string            `json:"proxy"`
	GoogleGeminiBaseURL *string           `json:"GOOGLE_GEMINI_BASE_URL,omitempty"`
	GoogleCloudProject  *string           `json:"GOOGLE_CLOUD_PROJECT,omitempty"`
	AccountProjects     map[string]string `json:"accountProjects,omitempty"`
	YoloMode            *bool             `json:"yoloMode,omitempty"`
	PreferredMode       *string           `json:"preferredMode,omitempty"`
}

type CodexStorageConfig struct {
	CliPath     *string           `json:"cliPath,omitempty"`
	YoloMode    *bool             `json:"yoloMode,omitempty"`
	SandboxMode *CodexSandboxMode `json:"sandboxMode,omitempty"`
}

type AcpBackendStorageConfig struct {
	AuthMethodID     *string `json:"authMethodId,omitempty"`
	AuthToken        *string `json:"authToken,omitempty"`
	LastAuthTime     *int64  `json:"lastAuthTime,omitempty"`
	CliPath          *string `json:"cliPath,omitempty"`
	YoloMode         *bool   `json:"yoloMode,omitempty"`
	PreferredMode    *string `json:"preferredMode,omitempty"`
	PreferredModelID *string `json:"preferredModelId,omitempty"`
	PromptTimeout    *int    `json:"promptTimeout,omitempty"`
}

type ImageGenerationModelConfig struct {
	TProviderWithModel
	Switch *bool `json:"switch,omitempty"`
}

type AssistantAgentSelection struct {
	Backend       types.AcpBackendAll `json:"backend"`
	CustomAgentID *string             `json:"customAgentId,omitempty"`
	Name          *string             `json:"name,omitempty"`
}

type IConfigStorageRefer struct {
	GeminiConfig                         GeminiStorageConfig                           `json:"gemini.config"`
	CodexConfig                          *CodexStorageConfig                           `json:"codex.config,omitempty"`
	AcpConfig                            map[types.AcpBackend]*AcpBackendStorageConfig `json:"acp.config"`
	AcpPromptTimeout                     *int                                          `json:"acp.promptTimeout,omitempty"`
	AcpCustomAgents                      []types.AcpBackendConfig                      `json:"acp.customAgents,omitempty"`
	AcpCachedModels                      map[string]types.AcpModelInfo                 `json:"acp.cachedModels,omitempty"`
	ModelConfig                          []IProvider                                   `json:"model.config"`
	McpConfig                            []IMcpServer                                  `json:"mcp.config"`
	McpAgentInstallStatus                map[string][]string                           `json:"mcp.agentInstallStatus"`
	Language                             string                                        `json:"language"`
	Theme                                string                                        `json:"theme"`
	ColorScheme                          string                                        `json:"colorScheme"`
	UIZoomFactor                         *float64                                      `json:"ui.zoomFactor,omitempty"`
	WebUIDesktopEnabled                  *bool                                         `json:"webui.desktop.enabled,omitempty"`
	WebUIDesktopAllowRemote              *bool                                         `json:"webui.desktop.allowRemote,omitempty"`
	WebUIDesktopPort                     *int                                          `json:"webui.desktop.port,omitempty"`
	CustomCSS                            string                                        `json:"customCss"`
	CSSThemes                            []ICssTheme                                   `json:"css.themes"`
	CSSActiveThemeID                     string                                        `json:"css.activeThemeId"`
	GeminiDefaultModel                   GeminiDefaultModel                            `json:"gemini.defaultModel"`
	ToolsImageGenerationModel            ImageGenerationModelConfig                    `json:"tools.imageGenerationModel"`
	ToolsSpeechToText                    *types.SpeechToTextConfig                     `json:"tools.speechToText,omitempty"`
	WorkspacePasteConfirm                *bool                                         `json:"workspace.pasteConfirm,omitempty"`
	UploadSaveToWorkspace                *bool                                         `json:"upload.saveToWorkspace,omitempty"`
	GuidLastSelectedAgent                *string                                       `json:"guid.lastSelectedAgent,omitempty"`
	MigrationAssistantEnabledFixed       *bool                                         `json:"migration.assistantEnabledFixed,omitempty"`
	MigrationCoworkDefaultSkillsAdded    *bool                                         `json:"migration.coworkDefaultSkillsAdded,omitempty"`
	MigrationBuiltinDefaultSkillsAddedV2 *bool                                         `json:"migration.builtinDefaultSkillsAdded_v2,omitempty"`
	MigrationPromptsI18nAdded            *bool                                         `json:"migration.promptsI18nAdded,omitempty"`
	MigrationElectronConfigImported      *bool                                         `json:"migration.electronConfigImported,omitempty"`
	SystemCloseToTray                    *bool                                         `json:"system.closeToTray,omitempty"`
	SystemNotificationEnabled            *bool                                         `json:"system.notificationEnabled,omitempty"`
	SystemCronNotificationEnabled        *bool                                         `json:"system.cronNotificationEnabled,omitempty"`
	SystemKeepAwake                      *bool                                         `json:"system.keepAwake,omitempty"`
	AssistantTelegramDefaultModel        *ProviderModelSelection                       `json:"assistant.telegram.defaultModel,omitempty"`
	AssistantTelegramAgent               *AssistantAgentSelection                      `json:"assistant.telegram.agent,omitempty"`
	AssistantLarkDefaultModel            *ProviderModelSelection                       `json:"assistant.lark.defaultModel,omitempty"`
	AssistantLarkAgent                   *AssistantAgentSelection                      `json:"assistant.lark.agent,omitempty"`
	AssistantDingTalkDefaultModel        *ProviderModelSelection                       `json:"assistant.dingtalk.defaultModel,omitempty"`
	AssistantDingTalkAgent               *AssistantAgentSelection                      `json:"assistant.dingtalk.agent,omitempty"`
	AssistantWeixinDefaultModel          *ProviderModelSelection                       `json:"assistant.weixin.defaultModel,omitempty"`
	AssistantWeixinAgent                 *AssistantAgentSelection                      `json:"assistant.weixin.agent,omitempty"`
	SkillsMarketEnabled                  *bool                                         `json:"skillsMarket.enabled,omitempty"`
}

type AionUIDirConfig struct {
	WorkDir  string `json:"workDir"`
	CacheDir string `json:"cacheDir"`
}

type IEnvStorageRefer struct {
	AionUIDir AionUIDirConfig `json:"aionui.dir"`
}

type ConversationSource string

const (
	ConversationSourceAionui   ConversationSource = "aionui"
	ConversationSourceTelegram ConversationSource = "telegram"
	ConversationSourceLark     ConversationSource = "lark"
	ConversationSourceDingTalk ConversationSource = "dingtalk"
	ConversationSourceWeixin   ConversationSource = "weixin"
)

type ChatConversationStatus string

const (
	ChatConversationStatusPending  ChatConversationStatus = "pending"
	ChatConversationStatusRunning  ChatConversationStatus = "running"
	ChatConversationStatusFinished ChatConversationStatus = "finished"
)

type ChatConversationType string

const (
	ChatConversationTypeGemini          ChatConversationType = "gemini"
	ChatConversationTypeAcp             ChatConversationType = "acp"
	ChatConversationTypeCodex           ChatConversationType = "codex"
	ChatConversationTypeOpenClawGateway ChatConversationType = "openclaw-gateway"
	ChatConversationTypeNanobot         ChatConversationType = "nanobot"
	ChatConversationTypeRemote          ChatConversationType = "remote"
	ChatConversationTypeAionrs          ChatConversationType = "aionrs"
)

type TokenUsageData struct {
	TotalTokens int `json:"totalTokens"`
}

type ChatConversationCommon struct {
	CreateTime    int64                   `json:"createTime"`
	ModifyTime    int64                   `json:"modifyTime"`
	Name          string                  `json:"name"`
	Desc          *string                 `json:"desc,omitempty"`
	ID            string                  `json:"id"`
	Status        *ChatConversationStatus `json:"status,omitempty"`
	Source        *ConversationSource     `json:"source,omitempty"`
	ChannelChatID *string                 `json:"channelChatId,omitempty"`
}

type ChatConversationWithModel[Extra any] struct {
	ChatConversationCommon
	Type  ChatConversationType `json:"type"`
	Extra Extra                `json:"extra"`
	Model TProviderWithModel   `json:"model"`
}

type ChatConversationWithoutModel[Extra any] struct {
	ChatConversationCommon
	Type  ChatConversationType `json:"type"`
	Extra Extra                `json:"extra"`
}

type GeminiChatConversationExtra struct {
	Workspace         string           `json:"workspace"`
	CustomWorkspace   *bool            `json:"customWorkspace,omitempty"`
	WebSearchEngine   *WebSearchEngine `json:"webSearchEngine,omitempty"`
	LastTokenUsage    *TokenUsageData  `json:"lastTokenUsage,omitempty"`
	ContextFileName   *string          `json:"contextFileName,omitempty"`
	ContextContent    *string          `json:"contextContent,omitempty"`
	PresetRules       *string          `json:"presetRules,omitempty"`
	EnabledSkills     []string         `json:"enabledSkills,omitempty"`
	PresetAssistantID *string          `json:"presetAssistantId,omitempty"`
	Pinned            *bool            `json:"pinned,omitempty"`
	PinnedAt          *int64           `json:"pinnedAt,omitempty"`
	SessionMode       *string          `json:"sessionMode,omitempty"`
	IsHealthCheck     *bool            `json:"isHealthCheck,omitempty"`
	CronJobID         *string          `json:"cronJobId,omitempty"`
}

type AcpChatConversationExtra struct {
	Workspace                *string          `json:"workspace,omitempty"`
	Backend                  types.AcpBackend `json:"backend"`
	CliPath                  *string          `json:"cliPath,omitempty"`
	CustomWorkspace          *bool            `json:"customWorkspace,omitempty"`
	AgentName                *string          `json:"agentName,omitempty"`
	CustomAgentID            *string          `json:"customAgentId,omitempty"`
	PresetContext            *string          `json:"presetContext,omitempty"`
	EnabledSkills            []string         `json:"enabledSkills,omitempty"`
	PresetAssistantID        *string          `json:"presetAssistantId,omitempty"`
	Pinned                   *bool            `json:"pinned,omitempty"`
	PinnedAt                 *int64           `json:"pinnedAt,omitempty"`
	AcpSessionID             *string          `json:"acpSessionId,omitempty"`
	AcpSessionConversationID *string          `json:"acpSessionConversationId,omitempty"`
	AcpSessionUpdatedAt      *int64           `json:"acpSessionUpdatedAt,omitempty"`
	LastTokenUsage           *TokenUsageData  `json:"lastTokenUsage,omitempty"`
	LastContextLimit         *int             `json:"lastContextLimit,omitempty"`
	SessionMode              *string          `json:"sessionMode,omitempty"`
	CurrentModelID           *string          `json:"currentModelId,omitempty"`
	IsHealthCheck            *bool            `json:"isHealthCheck,omitempty"`
	CronJobID                *string          `json:"cronJobId,omitempty"`
}

type CodexChatConversationExtra struct {
	Workspace         *string           `json:"workspace,omitempty"`
	CliPath           *string           `json:"cliPath,omitempty"`
	CustomWorkspace   *bool             `json:"customWorkspace,omitempty"`
	SandboxMode       *CodexSandboxMode `json:"sandboxMode,omitempty"`
	PresetContext     *string           `json:"presetContext,omitempty"`
	EnabledSkills     []string          `json:"enabledSkills,omitempty"`
	PresetAssistantID *string           `json:"presetAssistantId,omitempty"`
	Pinned            *bool             `json:"pinned,omitempty"`
	PinnedAt          *int64            `json:"pinnedAt,omitempty"`
	SessionMode       *string           `json:"sessionMode,omitempty"`
	CodexModel        *string           `json:"codexModel,omitempty"`
	IsHealthCheck     *bool             `json:"isHealthCheck,omitempty"`
	CronJobID         *string           `json:"cronJobId,omitempty"`
}

type OpenClawGatewayConfig struct {
	Host               *string `json:"host,omitempty"`
	Port               *int    `json:"port,omitempty"`
	Token              *string `json:"token,omitempty"`
	Password           *string `json:"password,omitempty"`
	UseExternalGateway *bool   `json:"useExternalGateway,omitempty"`
	CliPath            *string `json:"cliPath,omitempty"`
}

type OpenClawGatewayRuntimeValidation struct {
	ExpectedWorkspace    *string `json:"expectedWorkspace,omitempty"`
	ExpectedBackend      *string `json:"expectedBackend,omitempty"`
	ExpectedAgentName    *string `json:"expectedAgentName,omitempty"`
	ExpectedCliPath      *string `json:"expectedCliPath,omitempty"`
	ExpectedModel        *string `json:"expectedModel,omitempty"`
	ExpectedIdentityHash *string `json:"expectedIdentityHash,omitempty"`
	SwitchedAt           *int64  `json:"switchedAt,omitempty"`
}

type OpenClawGatewayChatConversationExtra struct {
	Workspace         *string                           `json:"workspace,omitempty"`
	Backend           *types.AcpBackendAll              `json:"backend,omitempty"`
	AgentName         *string                           `json:"agentName,omitempty"`
	CustomWorkspace   *bool                             `json:"customWorkspace,omitempty"`
	Gateway           *OpenClawGatewayConfig            `json:"gateway,omitempty"`
	SessionKey        *string                           `json:"sessionKey,omitempty"`
	RuntimeValidation *OpenClawGatewayRuntimeValidation `json:"runtimeValidation,omitempty"`
	EnabledSkills     []string                          `json:"enabledSkills,omitempty"`
	PresetAssistantID *string                           `json:"presetAssistantId,omitempty"`
	Pinned            *bool                             `json:"pinned,omitempty"`
	PinnedAt          *int64                            `json:"pinnedAt,omitempty"`
	IsHealthCheck     *bool                             `json:"isHealthCheck,omitempty"`
	CronJobID         *string                           `json:"cronJobId,omitempty"`
}

type NanobotChatConversationExtra struct {
	Workspace         *string  `json:"workspace,omitempty"`
	CustomWorkspace   *bool    `json:"customWorkspace,omitempty"`
	EnabledSkills     []string `json:"enabledSkills,omitempty"`
	PresetAssistantID *string  `json:"presetAssistantId,omitempty"`
	Pinned            *bool    `json:"pinned,omitempty"`
	PinnedAt          *int64   `json:"pinnedAt,omitempty"`
	IsHealthCheck     *bool    `json:"isHealthCheck,omitempty"`
	CronJobID         *string  `json:"cronJobId,omitempty"`
}

type RemoteChatConversationExtra struct {
	Workspace         *string  `json:"workspace,omitempty"`
	CustomWorkspace   *bool    `json:"customWorkspace,omitempty"`
	RemoteAgentID     string   `json:"remoteAgentId"`
	SessionKey        *string  `json:"sessionKey,omitempty"`
	EnabledSkills     []string `json:"enabledSkills,omitempty"`
	PresetAssistantID *string  `json:"presetAssistantId,omitempty"`
	Pinned            *bool    `json:"pinned,omitempty"`
	PinnedAt          *int64   `json:"pinnedAt,omitempty"`
	IsHealthCheck     *bool    `json:"isHealthCheck,omitempty"`
	CronJobID         *string  `json:"cronJobId,omitempty"`
}

type AionrsChatConversationExtra struct {
	Workspace         string          `json:"workspace"`
	CustomWorkspace   *bool           `json:"customWorkspace,omitempty"`
	Proxy             *string         `json:"proxy,omitempty"`
	PresetRules       *string         `json:"presetRules,omitempty"`
	EnabledSkills     []string        `json:"enabledSkills,omitempty"`
	PresetAssistantID *string         `json:"presetAssistantId,omitempty"`
	Pinned            *bool           `json:"pinned,omitempty"`
	PinnedAt          *int64          `json:"pinnedAt,omitempty"`
	MaxTokens         *int            `json:"maxTokens,omitempty"`
	MaxTurns          *int            `json:"maxTurns,omitempty"`
	SessionMode       *string         `json:"sessionMode,omitempty"`
	IsHealthCheck     *bool           `json:"isHealthCheck,omitempty"`
	LastTokenUsage    *TokenUsageData `json:"lastTokenUsage,omitempty"`
	CronJobID         *string         `json:"cronJobId,omitempty"`
}

// TODO(refactor-go): Add discriminator-aware runtime decoding for the
// conversation union if it starts being unmarshaled from raw JSON in Go.
type TChatConversation interface {
	isTChatConversation()
}

type GeminiChatConversation struct {
	ChatConversationWithModel[GeminiChatConversationExtra]
}

type AcpChatConversation struct {
	ChatConversationWithoutModel[AcpChatConversationExtra]
}

type CodexChatConversation struct {
	ChatConversationWithoutModel[CodexChatConversationExtra]
}

type OpenClawGatewayChatConversation struct {
	ChatConversationWithoutModel[OpenClawGatewayChatConversationExtra]
}

type NanobotChatConversation struct {
	ChatConversationWithoutModel[NanobotChatConversationExtra]
}

type RemoteChatConversation struct {
	ChatConversationWithoutModel[RemoteChatConversationExtra]
}

type AionrsChatConversation struct {
	ChatConversationWithModel[AionrsChatConversationExtra]
}

func (GeminiChatConversation) isTChatConversation()          {}
func (AcpChatConversation) isTChatConversation()             {}
func (CodexChatConversation) isTChatConversation()           {}
func (OpenClawGatewayChatConversation) isTChatConversation() {}
func (NanobotChatConversation) isTChatConversation()         {}
func (RemoteChatConversation) isTChatConversation()          {}
func (AionrsChatConversation) isTChatConversation()          {}

type IChatConversationRefer struct {
	ChatHistory []TChatConversation `json:"chat.history"`
}

type ModelType string

const (
	ModelTypeText               ModelType = "text"
	ModelTypeVision             ModelType = "vision"
	ModelTypeFunctionCalling    ModelType = "function_calling"
	ModelTypeImageGeneration    ModelType = "image_generation"
	ModelTypeWebSearch          ModelType = "web_search"
	ModelTypeReasoning          ModelType = "reasoning"
	ModelTypeEmbedding          ModelType = "embedding"
	ModelTypeRerank             ModelType = "rerank"
	ModelTypeExcludeFromPrimary ModelType = "excludeFromPrimary"
)

type ModelCapability struct {
	Type           ModelType `json:"type"`
	IsUserSelected *bool     `json:"isUserSelected,omitempty"`
}

type BedrockAuthMethod string

const (
	BedrockAuthMethodAccessKey BedrockAuthMethod = "accessKey"
	BedrockAuthMethodProfile   BedrockAuthMethod = "profile"
)

type ProviderModelHealthStatus string

const (
	ProviderModelHealthStatusUnknown   ProviderModelHealthStatus = "unknown"
	ProviderModelHealthStatusHealthy   ProviderModelHealthStatus = "healthy"
	ProviderModelHealthStatusUnhealthy ProviderModelHealthStatus = "unhealthy"
)

type ProviderBedrockConfig struct {
	AuthMethod      BedrockAuthMethod `json:"authMethod"`
	Region          string            `json:"region"`
	AccessKeyID     *string           `json:"accessKeyId,omitempty"`
	SecretAccessKey *string           `json:"secretAccessKey,omitempty"`
	Profile         *string           `json:"profile,omitempty"`
}

type ProviderModelHealth struct {
	Status    ProviderModelHealthStatus `json:"status"`
	LastCheck *int64                    `json:"lastCheck,omitempty"`
	Latency   *int                      `json:"latency,omitempty"`
	Error     *string                   `json:"error,omitempty"`
}

type ProviderBase struct {
	ID             string                         `json:"id"`
	Platform       string                         `json:"platform"`
	Name           string                         `json:"name"`
	BaseURL        string                         `json:"baseUrl"`
	APIKey         string                         `json:"apiKey"`
	Capabilities   []ModelCapability              `json:"capabilities,omitempty"`
	ContextLimit   *int                           `json:"contextLimit,omitempty"`
	ModelProtocols map[string]string              `json:"modelProtocols,omitempty"`
	BedrockConfig  *ProviderBedrockConfig         `json:"bedrockConfig,omitempty"`
	Enabled        *bool                          `json:"enabled,omitempty"`
	ModelEnabled   map[string]bool                `json:"modelEnabled,omitempty"`
	ModelHealth    map[string]ProviderModelHealth `json:"modelHealth,omitempty"`
}

type IProvider struct {
	ProviderBase
	Model []string `json:"model"`
}

type TProviderWithModel struct {
	ProviderBase
	UseModel string `json:"useModel"`
}

type McpTransportType string

const (
	McpTransportTypeStdio          McpTransportType = "stdio"
	McpTransportTypeSSE            McpTransportType = "sse"
	McpTransportTypeHTTP           McpTransportType = "http"
	McpTransportTypeStreamableHTTP McpTransportType = "streamable_http"
)

// TODO(refactor-go): Add transport-type-aware runtime decoding for the MCP
// transport union if it starts being unmarshaled from raw JSON in Go.
type IMcpServerTransport interface {
	isIMcpServerTransport()
}

type IMcpServerTransportStdio struct {
	Type    McpTransportType  `json:"type"`
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

type IMcpServerTransportSSE struct {
	Type    McpTransportType  `json:"type"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
}

type IMcpServerTransportHTTP struct {
	Type    McpTransportType  `json:"type"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
}

type IMcpServerTransportStreamableHTTP struct {
	Type    McpTransportType  `json:"type"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
}

func (IMcpServerTransportStdio) isIMcpServerTransport()          {}
func (IMcpServerTransportSSE) isIMcpServerTransport()            {}
func (IMcpServerTransportHTTP) isIMcpServerTransport()           {}
func (IMcpServerTransportStreamableHTTP) isIMcpServerTransport() {}

type McpServerStatus string

const (
	McpServerStatusConnected    McpServerStatus = "connected"
	McpServerStatusDisconnected McpServerStatus = "disconnected"
	McpServerStatusError        McpServerStatus = "error"
	McpServerStatusTesting      McpServerStatus = "testing"
)

type IMcpTool struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	InputSchema any     `json:"inputSchema,omitempty"`
}

type IMcpServer struct {
	ID            string              `json:"id"`
	Name          string              `json:"name"`
	Description   *string             `json:"description,omitempty"`
	Enabled       bool                `json:"enabled"`
	Transport     IMcpServerTransport `json:"transport"`
	Tools         []IMcpTool          `json:"tools,omitempty"`
	Status        *McpServerStatus    `json:"status,omitempty"`
	LastConnected *int64              `json:"lastConnected,omitempty"`
	CreatedAt     int64               `json:"createdAt"`
	UpdatedAt     int64               `json:"updatedAt"`
	OriginalJSON  string              `json:"originalJson"`
	Builtin       *bool               `json:"builtin,omitempty"`
}

const BUILTIN_IMAGE_GEN_ID = "builtin-image-gen"

type ICssTheme struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Cover     *string `json:"cover,omitempty"`
	CSS       string  `json:"css"`
	IsPreset  *bool   `json:"isPreset,omitempty"`
	CreatedAt int64   `json:"createdAt"`
	UpdatedAt int64   `json:"updatedAt"`
}
