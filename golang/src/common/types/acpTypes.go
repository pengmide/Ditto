/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package types

import "sync"

type PresetAgentType string

const (
	PresetAgentTypeGemini    PresetAgentType = "gemini"
	PresetAgentTypeClaude    PresetAgentType = "claude"
	PresetAgentTypeCodex     PresetAgentType = "codex"
	PresetAgentTypeCodeBuddy PresetAgentType = "codebuddy"
	PresetAgentTypeOpenCode  PresetAgentType = "opencode"
	PresetAgentTypeQwen      PresetAgentType = "qwen"
	PresetAgentTypeKiro      PresetAgentType = "kiro"
)

var ACPRoutedPresetTypes = []PresetAgentType{
	PresetAgentTypeClaude,
	PresetAgentTypeCodeBuddy,
	PresetAgentTypeOpenCode,
	PresetAgentTypeCodex,
	PresetAgentTypeQwen,
	PresetAgentTypeKiro,
}

const (
	CodexACPBridgeVersion     = "0.9.5"
	CodexACPNPXPackage        = "@zed-industries/codex-acp@" + CodexACPBridgeVersion
	ClaudeACPBridgeVersion    = "0.21.0"
	ClaudeACPNPXPackage       = "@zed-industries/claude-agent-acp@" + ClaudeACPBridgeVersion
	CodeBuddyACPBridgeVersion = "2.70.1"
	CodeBuddyACPNPXPackage    = "@tencent-ai/codebuddy-code@" + CodeBuddyACPBridgeVersion
)

func IsAcpRoutedPresetType(agentType PresetAgentType) bool {
	for _, routedType := range ACPRoutedPresetTypes {
		if routedType == agentType {
			return true
		}
	}

	return false
}

type AcpBackendAll string

const (
	AcpBackendClaude          AcpBackendAll = "claude"
	AcpBackendGemini          AcpBackendAll = "gemini"
	AcpBackendQwen            AcpBackendAll = "qwen"
	AcpBackendIFlow           AcpBackendAll = "iflow"
	AcpBackendCodex           AcpBackendAll = "codex"
	AcpBackendCodeBuddy       AcpBackendAll = "codebuddy"
	AcpBackendDroid           AcpBackendAll = "droid"
	AcpBackendGoose           AcpBackendAll = "goose"
	AcpBackendAuggie          AcpBackendAll = "auggie"
	AcpBackendKimi            AcpBackendAll = "kimi"
	AcpBackendOpenCode        AcpBackendAll = "opencode"
	AcpBackendCopilot         AcpBackendAll = "copilot"
	AcpBackendQoder           AcpBackendAll = "qoder"
	AcpBackendOpenClawGateway AcpBackendAll = "openclaw-gateway"
	AcpBackendVibe            AcpBackendAll = "vibe"
	AcpBackendNanobot         AcpBackendAll = "nanobot"
	AcpBackendCursor          AcpBackendAll = "cursor"
	AcpBackendKiro            AcpBackendAll = "kiro"
	AcpBackendRemote          AcpBackendAll = "remote"
	AcpBackendAionrs          AcpBackendAll = "aionrs"
	AcpBackendCustom          AcpBackendAll = "custom"
)

type AcpBackend = AcpBackendAll
type AcpBackendID = AcpBackend

type AcpAPIKeyFieldType string

const (
	AcpAPIKeyFieldTypeText     AcpAPIKeyFieldType = "text"
	AcpAPIKeyFieldTypePassword AcpAPIKeyFieldType = "password"
	AcpAPIKeyFieldTypeSelect   AcpAPIKeyFieldType = "select"
	AcpAPIKeyFieldTypeNumber   AcpAPIKeyFieldType = "number"
	AcpAPIKeyFieldTypeBoolean  AcpAPIKeyFieldType = "boolean"
)

type AcpAPIKeyField struct {
	Key      string             `json:"key"`
	Label    string             `json:"label"`
	Type     AcpAPIKeyFieldType `json:"type"`
	Required *bool              `json:"required,omitempty"`
	Options  []string           `json:"options,omitempty"`
	Default  any                `json:"default,omitempty"`
}

type PotentialAcpCli struct {
	Cmd       string        `json:"cmd"`
	Args      []string      `json:"args"`
	Name      string        `json:"name"`
	BackendID AcpBackendAll `json:"backendId"`
}

var defaultACPArgs = []string{"--experimental-acp"}

type AcpBackendConfig struct {
	ID                string              `json:"id"`
	Name              string              `json:"name"`
	NameI18n          map[string]string   `json:"nameI18n,omitempty"`
	Description       string              `json:"description,omitempty"`
	DescriptionI18n   map[string]string   `json:"descriptionI18n,omitempty"`
	Avatar            string              `json:"avatar,omitempty"`
	CLICommand        string              `json:"cliCommand,omitempty"`
	DefaultCLIPath    string              `json:"defaultCliPath,omitempty"`
	AuthRequired      *bool               `json:"authRequired,omitempty"`
	Enabled           *bool               `json:"enabled,omitempty"`
	SupportsStreaming *bool               `json:"supportsStreaming,omitempty"`
	Env               map[string]string   `json:"env,omitempty"`
	APIKeyFields      []AcpAPIKeyField    `json:"apiKeyFields,omitempty"`
	ACPArgs           *[]string           `json:"acpArgs,omitempty"`
	SkillsDirs        []string            `json:"skillsDirs,omitempty"`
	IsPreset          *bool               `json:"isPreset,omitempty"`
	Context           string              `json:"context,omitempty"`
	ContextI18n       map[string]string   `json:"contextI18n,omitempty"`
	Prompts           []string            `json:"prompts,omitempty"`
	PromptsI18n       map[string][]string `json:"promptsI18n,omitempty"`
	PresetAgentType   string              `json:"presetAgentType,omitempty"`
	Models            []string            `json:"models,omitempty"`
	IsBuiltin         *bool               `json:"isBuiltin,omitempty"`
	EnabledSkills     []string            `json:"enabledSkills,omitempty"`
	CustomSkillNames  []string            `json:"customSkillNames,omitempty"`
}

var acpBackendAllOrder = []AcpBackendAll{
	AcpBackendClaude,
	AcpBackendGemini,
	AcpBackendQwen,
	AcpBackendIFlow,
	AcpBackendCodex,
	AcpBackendCodeBuddy,
	AcpBackendDroid,
	AcpBackendGoose,
	AcpBackendAuggie,
	AcpBackendKimi,
	AcpBackendOpenCode,
	AcpBackendCopilot,
	AcpBackendQoder,
	AcpBackendOpenClawGateway,
	AcpBackendVibe,
	AcpBackendNanobot,
	AcpBackendCursor,
	AcpBackendKiro,
	AcpBackendRemote,
	AcpBackendAionrs,
	AcpBackendCustom,
}

var ACPBackendsAll = map[AcpBackendAll]AcpBackendConfig{
	AcpBackendClaude: {
		ID:                "claude",
		Name:              "Claude Code",
		CLICommand:        "claude",
		AuthRequired:      boolPtr(true),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(false),
		SkillsDirs:        []string{".claude/skills"},
	},
	AcpBackendGemini: {
		ID:                "gemini",
		Name:              "Google CLI",
		CLICommand:        "gemini",
		AuthRequired:      boolPtr(true),
		Enabled:           boolPtr(false),
		SupportsStreaming: boolPtr(true),
		SkillsDirs:        []string{".gemini/skills"},
	},
	AcpBackendQwen: {
		ID:                "qwen",
		Name:              "Qwen Code",
		CLICommand:        "qwen",
		DefaultCLIPath:    "npx @qwen-code/qwen-code",
		AuthRequired:      boolPtr(true),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(true),
		ACPArgs:           stringSlicePtr("--acp"),
		SkillsDirs:        []string{".qwen/skills"},
	},
	AcpBackendIFlow: {
		ID:                "iflow",
		Name:              "iFlow CLI",
		CLICommand:        "iflow",
		AuthRequired:      boolPtr(true),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(false),
		SkillsDirs:        []string{".iflow/skills"},
	},
	AcpBackendCodex: {
		ID:                "codex",
		Name:              "Codex",
		CLICommand:        "codex",
		DefaultCLIPath:    "npx " + CodexACPNPXPackage,
		AuthRequired:      boolPtr(true),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(false),
		ACPArgs:           stringSlicePtr(),
		SkillsDirs:        []string{".codex/skills"},
	},
	AcpBackendCodeBuddy: {
		ID:                "codebuddy",
		Name:              "CodeBuddy",
		CLICommand:        "codebuddy",
		DefaultCLIPath:    "npx " + CodeBuddyACPNPXPackage,
		AuthRequired:      boolPtr(true),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(false),
		ACPArgs:           stringSlicePtr("--acp"),
		SkillsDirs:        []string{".codebuddy/skills"},
	},
	AcpBackendGoose: {
		ID:                "goose",
		Name:              "Goose",
		CLICommand:        "goose",
		AuthRequired:      boolPtr(false),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(false),
		ACPArgs:           stringSlicePtr("acp"),
		SkillsDirs:        []string{".goose/skills"},
	},
	AcpBackendAuggie: {
		ID:                "auggie",
		Name:              "Augment Code",
		CLICommand:        "auggie",
		AuthRequired:      boolPtr(false),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(false),
		ACPArgs:           stringSlicePtr("--acp"),
	},
	AcpBackendKimi: {
		ID:                "kimi",
		Name:              "Kimi CLI",
		CLICommand:        "kimi",
		AuthRequired:      boolPtr(false),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(false),
		ACPArgs:           stringSlicePtr("acp"),
		SkillsDirs:        []string{".kimi/skills"},
	},
	AcpBackendOpenCode: {
		ID:                "opencode",
		Name:              "OpenCode",
		CLICommand:        "opencode",
		AuthRequired:      boolPtr(false),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(false),
		ACPArgs:           stringSlicePtr("acp"),
	},
	AcpBackendDroid: {
		ID:                "droid",
		Name:              "Factory Droid",
		CLICommand:        "droid",
		AuthRequired:      boolPtr(false),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(false),
		ACPArgs:           stringSlicePtr("exec", "--output-format", "acp"),
		SkillsDirs:        []string{".factory/skills"},
	},
	AcpBackendCopilot: {
		ID:                "copilot",
		Name:              "GitHub Copilot",
		CLICommand:        "copilot",
		AuthRequired:      boolPtr(false),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(false),
		ACPArgs:           stringSlicePtr("--acp", "--stdio"),
	},
	AcpBackendQoder: {
		ID:                "qoder",
		Name:              "Qoder CLI",
		CLICommand:        "qodercli",
		AuthRequired:      boolPtr(false),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(false),
		ACPArgs:           stringSlicePtr("--acp"),
	},
	AcpBackendOpenClawGateway: {
		ID:                "openclaw-gateway",
		Name:              "OpenClaw",
		CLICommand:        "openclaw",
		AuthRequired:      boolPtr(false),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(true),
		ACPArgs:           stringSlicePtr("gateway"),
	},
	AcpBackendVibe: {
		ID:                "vibe",
		Name:              "Mistral Vibe",
		CLICommand:        "vibe-acp",
		AuthRequired:      boolPtr(false),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(false),
		ACPArgs:           stringSlicePtr(),
		SkillsDirs:        []string{".vibe/skills"},
	},
	AcpBackendNanobot: {
		ID:                "nanobot",
		Name:              "Nano Bot",
		CLICommand:        "nanobot",
		AuthRequired:      boolPtr(false),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(false),
	},
	AcpBackendCursor: {
		ID:                "cursor",
		Name:              "Cursor Agent",
		CLICommand:        "agent",
		AuthRequired:      boolPtr(true),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(false),
		ACPArgs:           stringSlicePtr("acp"),
		SkillsDirs:        []string{".cursor/skills"},
	},
	AcpBackendKiro: {
		ID:                "kiro",
		Name:              "Kiro",
		CLICommand:        "kiro-cli",
		AuthRequired:      boolPtr(true),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(false),
		ACPArgs:           stringSlicePtr("acp"),
	},
	AcpBackendRemote: {
		ID:                "remote",
		Name:              "Remote Agent",
		AuthRequired:      boolPtr(false),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(true),
	},
	AcpBackendAionrs: {
		ID:                "aionrs",
		Name:              "Aion CLI",
		CLICommand:        "aionrs",
		AuthRequired:      boolPtr(false),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(true),
	},
	AcpBackendCustom: {
		ID:                "custom",
		Name:              "Custom Agent",
		AuthRequired:      boolPtr(false),
		Enabled:           boolPtr(true),
		SupportsStreaming: boolPtr(false),
	},
}

var ACPEnabledBackends = buildACPEnabledBackends()

var (
	potentialAcpClisOnce sync.Once
	potentialAcpClis     []PotentialAcpCli
)

func IsValidAcpBackend(backend string) bool {
	_, exists := ACPEnabledBackends[backend]
	return exists
}

func GetAcpBackendConfig(backend AcpBackend) AcpBackendConfig {
	return cloneAcpBackendConfig(ACPEnabledBackends[string(backend)])
}

func GetEnabledAcpBackends() []AcpBackendConfig {
	backends := make([]AcpBackendConfig, 0, len(acpBackendAllOrder))

	for _, backendID := range acpBackendAllOrder {
		config, exists := ACPEnabledBackends[string(backendID)]
		if !exists {
			continue
		}

		backends = append(backends, cloneAcpBackendConfig(config))
	}

	return backends
}

func GetAllAcpBackends() []AcpBackendConfig {
	backends := make([]AcpBackendConfig, 0, len(acpBackendAllOrder))

	for _, backendID := range acpBackendAllOrder {
		config, exists := ACPBackendsAll[backendID]
		if !exists {
			continue
		}

		backends = append(backends, cloneAcpBackendConfig(config))
	}

	return backends
}

func IsAcpBackendEnabled(backend AcpBackendAll) bool {
	config, exists := ACPBackendsAll[backend]
	if !exists {
		return false
	}

	return isConfigEnabled(config)
}

func HasNativeSkillSupport(agentTypeOrBackend string) bool {
	if agentTypeOrBackend == "" {
		return false
	}

	config, exists := ACPBackendsAll[AcpBackendAll(agentTypeOrBackend)]
	if !exists {
		return false
	}

	return len(config.SkillsDirs) > 0
}

func GetSkillsDirsForBackend(agentTypeOrBackend string) []string {
	if agentTypeOrBackend == "" {
		return nil
	}

	config, exists := ACPBackendsAll[AcpBackendAll(agentTypeOrBackend)]
	if !exists || len(config.SkillsDirs) == 0 {
		return nil
	}

	return cloneStringSlice(config.SkillsDirs)
}

func GetPotentialAcpClis() []PotentialAcpCli {
	potentialAcpClisOnce.Do(func() {
		potentialAcpClis = generatePotentialAcpClis()
	})

	return clonePotentialAcpClis(potentialAcpClis)
}

type AcpErrorType string

const (
	AcpErrorTypeConnectionNotReady   AcpErrorType = "CONNECTION_NOT_READY"
	AcpErrorTypeAuthenticationFailed AcpErrorType = "AUTHENTICATION_FAILED"
	AcpErrorTypeSessionExpired       AcpErrorType = "SESSION_EXPIRED"
	AcpErrorTypeNetworkError         AcpErrorType = "NETWORK_ERROR"
	AcpErrorTypeTimeout              AcpErrorType = "TIMEOUT"
	AcpErrorTypePermissionDenied     AcpErrorType = "PERMISSION_DENIED"
	AcpErrorTypeUnknown              AcpErrorType = "UNKNOWN"
)

type AcpError struct {
	Type      AcpErrorType `json:"type"`
	Code      string       `json:"code"`
	Message   string       `json:"message"`
	Retryable bool         `json:"retryable"`
	Details   any          `json:"details,omitempty"`
}

type AcpResult struct {
	Success bool      `json:"success"`
	Data    any       `json:"data,omitempty"`
	Error   *AcpError `json:"error,omitempty"`
}

func CreateAcpError(errorType AcpErrorType, message string, retryable bool, details any) AcpError {
	return AcpError{
		Type:      errorType,
		Code:      string(errorType),
		Message:   message,
		Retryable: retryable,
		Details:   details,
	}
}

func IsRetryableError(acpError AcpError) bool {
	return acpError.Retryable || acpError.Type == AcpErrorTypeConnectionNotReady
}

const JSONRPCVersion = "2.0"

type AcpRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type AcpResponseError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type AcpResponse struct {
	JSONRPC string            `json:"jsonrpc"`
	ID      int               `json:"id"`
	Result  any               `json:"result,omitempty"`
	Error   *AcpResponseError `json:"error,omitempty"`
}

type AcpNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type BaseSessionUpdate struct {
	SessionID string `json:"sessionId"`
}

type AcpMessageContentType string

const (
	AcpMessageContentTypeText  AcpMessageContentType = "text"
	AcpMessageContentTypeImage AcpMessageContentType = "image"
)

type SessionUpdateType string

const (
	SessionUpdateTypeAgentMessageChunk  SessionUpdateType = "agent_message_chunk"
	SessionUpdateTypeAgentThoughtChunk  SessionUpdateType = "agent_thought_chunk"
	SessionUpdateTypeToolCall           SessionUpdateType = "tool_call"
	SessionUpdateTypeToolCallUpdate     SessionUpdateType = "tool_call_update"
	SessionUpdateTypePlan               SessionUpdateType = "plan"
	SessionUpdateTypeAvailableCommands  SessionUpdateType = "available_commands_update"
	SessionUpdateTypeUserMessageChunk   SessionUpdateType = "user_message_chunk"
	SessionUpdateTypeConfigOptionUpdate SessionUpdateType = "config_option_update"
	SessionUpdateTypeUsageUpdate        SessionUpdateType = "usage_update"
)

type AcpChunkContent struct {
	Type     AcpMessageContentType `json:"type"`
	Text     string                `json:"text,omitempty"`
	Data     string                `json:"data,omitempty"`
	MIMEType string                `json:"mimeType,omitempty"`
	URI      string                `json:"uri,omitempty"`
}

type AgentMessageChunkPayload struct {
	SessionUpdate SessionUpdateType `json:"sessionUpdate"`
	Content       AcpChunkContent   `json:"content"`
}

type AgentMessageChunkUpdate struct {
	BaseSessionUpdate
	Update AgentMessageChunkPayload `json:"update"`
}

type AgentThoughtChunkContent struct {
	Type AcpMessageContentType `json:"type"`
	Text string                `json:"text"`
}

type AgentThoughtChunkPayload struct {
	SessionUpdate SessionUpdateType        `json:"sessionUpdate"`
	Content       AgentThoughtChunkContent `json:"content"`
}

type AgentThoughtChunkUpdate struct {
	BaseSessionUpdate
	Update AgentThoughtChunkPayload `json:"update"`
}

type ToolCallContentItemType string

const (
	ToolCallContentItemTypeContent ToolCallContentItemType = "content"
	ToolCallContentItemTypeDiff    ToolCallContentItemType = "diff"
)

type ToolCallContentText struct {
	Type AcpMessageContentType `json:"type"`
	Text string                `json:"text"`
}

type ToolCallContentItem struct {
	Type    ToolCallContentItemType `json:"type"`
	Content *ToolCallContentText    `json:"content,omitempty"`
	Path    string                  `json:"path,omitempty"`
	OldText *string                 `json:"oldText,omitempty"`
	NewText string                  `json:"newText,omitempty"`
}

type ToolCallLocationItem struct {
	Path string `json:"path"`
}

type ToolCallStatus string

const (
	ToolCallStatusPending    ToolCallStatus = "pending"
	ToolCallStatusInProgress ToolCallStatus = "in_progress"
	ToolCallStatusCompleted  ToolCallStatus = "completed"
	ToolCallStatusFailed     ToolCallStatus = "failed"
)

type ToolCallKind string

const (
	ToolCallKindRead    ToolCallKind = "read"
	ToolCallKindEdit    ToolCallKind = "edit"
	ToolCallKindExecute ToolCallKind = "execute"
)

type ToolCallUpdatePayload struct {
	SessionUpdate SessionUpdateType      `json:"sessionUpdate"`
	ToolCallID    string                 `json:"toolCallId"`
	Status        ToolCallStatus         `json:"status"`
	Title         string                 `json:"title"`
	Kind          ToolCallKind           `json:"kind"`
	RawInput      map[string]any         `json:"rawInput,omitempty"`
	Content       []ToolCallContentItem  `json:"content,omitempty"`
	Locations     []ToolCallLocationItem `json:"locations,omitempty"`
}

type ToolCallUpdate struct {
	BaseSessionUpdate
	Update ToolCallUpdatePayload `json:"update"`
}

type ToolCallUpdateStatusContentItem struct {
	Type    ToolCallContentItemType `json:"type"`
	Content ToolCallContentText     `json:"content"`
}

type ToolCallUpdateStatusPayload struct {
	SessionUpdate SessionUpdateType                 `json:"sessionUpdate"`
	ToolCallID    string                            `json:"toolCallId"`
	Status        ToolCallStatus                    `json:"status"`
	RawInput      map[string]any                    `json:"rawInput,omitempty"`
	Content       []ToolCallUpdateStatusContentItem `json:"content,omitempty"`
}

type ToolCallUpdateStatus struct {
	BaseSessionUpdate
	Update ToolCallUpdateStatusPayload `json:"update"`
}

type PlanEntryStatus string

const (
	PlanEntryStatusPending    PlanEntryStatus = "pending"
	PlanEntryStatusInProgress PlanEntryStatus = "in_progress"
	PlanEntryStatusCompleted  PlanEntryStatus = "completed"
)

type PlanEntryPriority string

const (
	PlanEntryPriorityLow    PlanEntryPriority = "low"
	PlanEntryPriorityMedium PlanEntryPriority = "medium"
	PlanEntryPriorityHigh   PlanEntryPriority = "high"
)

type PlanEntry struct {
	Content  string            `json:"content"`
	Status   PlanEntryStatus   `json:"status"`
	Priority PlanEntryPriority `json:"priority,omitempty"`
}

type PlanUpdatePayload struct {
	SessionUpdate SessionUpdateType `json:"sessionUpdate"`
	Entries       []PlanEntry       `json:"entries"`
}

type PlanUpdate struct {
	BaseSessionUpdate
	Update PlanUpdatePayload `json:"update"`
}

type AvailableCommandInput struct {
	Hint string `json:"hint,omitempty"`
}

type AvailableCommand struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Input       *AvailableCommandInput `json:"input,omitempty"`
}

type AvailableCommandsUpdatePayloadData struct {
	SessionUpdate     SessionUpdateType  `json:"sessionUpdate"`
	AvailableCommands []AvailableCommand `json:"availableCommands"`
}

type AvailableCommandsUpdate struct {
	BaseSessionUpdate
	Update AvailableCommandsUpdatePayloadData `json:"update"`
}

type UserMessageChunkPayload struct {
	SessionUpdate SessionUpdateType `json:"sessionUpdate"`
	Content       AcpChunkContent   `json:"content"`
}

type UserMessageChunkUpdate struct {
	BaseSessionUpdate
	Update UserMessageChunkPayload `json:"update"`
}

type AcpConfigSelectOption struct {
	Value string `json:"value"`
	Name  string `json:"name,omitempty"`
	Label string `json:"label,omitempty"`
}

type AcpSessionConfigOptionType string

const (
	AcpSessionConfigOptionTypeSelect  AcpSessionConfigOptionType = "select"
	AcpSessionConfigOptionTypeBoolean AcpSessionConfigOptionType = "boolean"
	AcpSessionConfigOptionTypeString  AcpSessionConfigOptionType = "string"
)

type AcpSessionConfigOption struct {
	ID            string                     `json:"id"`
	Name          string                     `json:"name,omitempty"`
	Label         string                     `json:"label,omitempty"`
	Description   string                     `json:"description,omitempty"`
	Category      string                     `json:"category,omitempty"`
	Type          AcpSessionConfigOptionType `json:"type"`
	CurrentValue  string                     `json:"currentValue,omitempty"`
	SelectedValue string                     `json:"selectedValue,omitempty"`
	Options       []AcpConfigSelectOption    `json:"options,omitempty"`
}

type ConfigOptionsUpdatePayloadData struct {
	SessionUpdate SessionUpdateType        `json:"sessionUpdate"`
	ConfigOptions []AcpSessionConfigOption `json:"configOptions"`
}

type ConfigOptionsUpdatePayload struct {
	BaseSessionUpdate
	Update ConfigOptionsUpdatePayloadData `json:"update"`
}

type UsageUpdateCost struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

type UsageUpdatePayloadData struct {
	SessionUpdate SessionUpdateType `json:"sessionUpdate"`
	Used          int               `json:"used"`
	Size          int               `json:"size"`
	Cost          *UsageUpdateCost  `json:"cost,omitempty"`
}

type UsageUpdatePayload struct {
	BaseSessionUpdate
	Update UsageUpdatePayloadData `json:"update"`
}

type AcpPromptResponseUsage struct {
	InputTokens       int  `json:"inputTokens"`
	OutputTokens      int  `json:"outputTokens"`
	TotalTokens       int  `json:"totalTokens"`
	CachedReadTokens  *int `json:"cachedReadTokens,omitempty"`
	CachedWriteTokens *int `json:"cachedWriteTokens,omitempty"`
	ThoughtTokens     *int `json:"thoughtTokens,omitempty"`
}

type AcpAvailableModel struct {
	ID      string `json:"id,omitempty"`
	ModelID string `json:"modelId,omitempty"`
	Name    string `json:"name,omitempty"`
}

type AcpSessionModels struct {
	CurrentModelID  string              `json:"currentModelId,omitempty"`
	AvailableModels []AcpAvailableModel `json:"availableModels,omitempty"`
}

type AcpModelOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type AcpModelInfoSource string

const (
	AcpModelInfoSourceConfigOption AcpModelInfoSource = "configOption"
	AcpModelInfoSourceModels       AcpModelInfoSource = "models"
)

type AcpModelInfo struct {
	CurrentModelID    *string            `json:"currentModelId"`
	CurrentModelLabel *string            `json:"currentModelLabel"`
	AvailableModels   []AcpModelOption   `json:"availableModels"`
	CanSwitch         bool               `json:"canSwitch"`
	Source            AcpModelInfoSource `json:"source"`
	ConfigOptionID    string             `json:"configOptionId,omitempty"`
}

type AcpPermissionOptionKind string

const (
	AcpPermissionOptionKindAllowOnce    AcpPermissionOptionKind = "allow_once"
	AcpPermissionOptionKindAllowAlways  AcpPermissionOptionKind = "allow_always"
	AcpPermissionOptionKindRejectOnce   AcpPermissionOptionKind = "reject_once"
	AcpPermissionOptionKindRejectAlways AcpPermissionOptionKind = "reject_always"
)

type AcpPermissionOption struct {
	OptionID string                  `json:"optionId"`
	Name     string                  `json:"name"`
	Kind     AcpPermissionOptionKind `json:"kind"`
}

type AcpPermissionToolCall struct {
	ToolCallID string                 `json:"toolCallId"`
	RawInput   map[string]any         `json:"rawInput,omitempty"`
	Status     string                 `json:"status,omitempty"`
	Title      string                 `json:"title,omitempty"`
	Kind       string                 `json:"kind,omitempty"`
	Content    []ToolCallContentItem  `json:"content,omitempty"`
	Locations  []ToolCallLocationItem `json:"locations,omitempty"`
}

type AcpPermissionRequest struct {
	SessionID string                `json:"sessionId"`
	Options   []AcpPermissionOption `json:"options"`
	ToolCall  AcpPermissionToolCall `json:"toolCall"`
}

type LegacyAcpPermissionOption map[string]any
type LegacyAcpPermissionToolCall map[string]any

// TODO: Preserve arbitrary legacy fields during unmarshal when ACP compatibility
// layers are implemented in consuming packages.
type LegacyAcpPermissionData struct {
	Options  []LegacyAcpPermissionOption `json:"options,omitempty"`
	ToolCall LegacyAcpPermissionToolCall `json:"toolCall,omitempty"`
}

// TODO: Add method-aware runtime decoding in the ACP transport layer when these
// unions start being unmarshaled from raw JSON in Go.
type AcpMessage interface {
	isAcpMessage()
}

type AcpSessionUpdate interface {
	AcpMessage
	isAcpSessionUpdate()
}

type CompatibleAcpPermissionData interface {
	isCompatibleAcpPermissionData()
}

type AcpFileWriteRequestParams struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Content   string `json:"content"`
}

type AcpFileWriteRequest struct {
	JSONRPC string                    `json:"jsonrpc"`
	ID      int                       `json:"id"`
	Method  AcpMethod                 `json:"method"`
	Params  AcpFileWriteRequestParams `json:"params"`
}

type AcpFileReadRequestParams struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
}

type AcpFileReadRequest struct {
	JSONRPC string                   `json:"jsonrpc"`
	ID      int                      `json:"id"`
	Method  AcpMethod                `json:"method"`
	Params  AcpFileReadRequestParams `json:"params"`
}

type AcpMethod string

const (
	AcpMethodSessionUpdate     AcpMethod = "session/update"
	AcpMethodRequestPermission AcpMethod = "session/request_permission"
	AcpMethodReadTextFile      AcpMethod = "fs/read_text_file"
	AcpMethodWriteTextFile     AcpMethod = "fs/write_text_file"
	AcpMethodSetConfigOption   AcpMethod = "session/set_config_option"
)

type ACPMethodsSet struct {
	SessionUpdate     AcpMethod
	RequestPermission AcpMethod
	ReadTextFile      AcpMethod
	WriteTextFile     AcpMethod
	SetConfigOption   AcpMethod
}

var ACPMethods = ACPMethodsSet{
	SessionUpdate:     AcpMethodSessionUpdate,
	RequestPermission: AcpMethodRequestPermission,
	ReadTextFile:      AcpMethodReadTextFile,
	WriteTextFile:     AcpMethodWriteTextFile,
	SetConfigOption:   AcpMethodSetConfigOption,
}

type AcpSessionUpdateNotification struct {
	JSONRPC string           `json:"jsonrpc"`
	Method  AcpMethod        `json:"method"`
	Params  AcpSessionUpdate `json:"params"`
}

type AcpPermissionRequestMessage struct {
	JSONRPC string               `json:"jsonrpc"`
	ID      int                  `json:"id"`
	Method  AcpMethod            `json:"method"`
	Params  AcpPermissionRequest `json:"params"`
}

type AcpFileReadMessageParams struct {
	Path      string `json:"path"`
	SessionID string `json:"sessionId,omitempty"`
}

type AcpFileReadMessage struct {
	JSONRPC string                   `json:"jsonrpc"`
	ID      int                      `json:"id"`
	Method  AcpMethod                `json:"method"`
	Params  AcpFileReadMessageParams `json:"params"`
}

type AcpFileWriteMessageParams struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	SessionID string `json:"sessionId,omitempty"`
}

type AcpFileWriteMessage struct {
	JSONRPC string                    `json:"jsonrpc"`
	ID      int                       `json:"id"`
	Method  AcpMethod                 `json:"method"`
	Params  AcpFileWriteMessageParams `json:"params"`
}

// TODO: Add method-based discriminated union parsing when the transport layer
// starts decoding inbound ACP JSON into concrete Go message types.
type AcpIncomingMessage interface {
	isAcpIncomingMessage()
}

func (AcpRequest) isAcpMessage()                 {}
func (AcpResponse) isAcpMessage()                {}
func (AcpNotification) isAcpMessage()            {}
func (AcpFileWriteRequest) isAcpMessage()        {}
func (AcpFileReadRequest) isAcpMessage()         {}
func (AgentMessageChunkUpdate) isAcpMessage()    {}
func (AgentThoughtChunkUpdate) isAcpMessage()    {}
func (ToolCallUpdate) isAcpMessage()             {}
func (ToolCallUpdateStatus) isAcpMessage()       {}
func (PlanUpdate) isAcpMessage()                 {}
func (AvailableCommandsUpdate) isAcpMessage()    {}
func (UserMessageChunkUpdate) isAcpMessage()     {}
func (ConfigOptionsUpdatePayload) isAcpMessage() {}
func (UsageUpdatePayload) isAcpMessage()         {}

func (AgentMessageChunkUpdate) isAcpSessionUpdate()    {}
func (AgentThoughtChunkUpdate) isAcpSessionUpdate()    {}
func (ToolCallUpdate) isAcpSessionUpdate()             {}
func (ToolCallUpdateStatus) isAcpSessionUpdate()       {}
func (PlanUpdate) isAcpSessionUpdate()                 {}
func (AvailableCommandsUpdate) isAcpSessionUpdate()    {}
func (UserMessageChunkUpdate) isAcpSessionUpdate()     {}
func (ConfigOptionsUpdatePayload) isAcpSessionUpdate() {}
func (UsageUpdatePayload) isAcpSessionUpdate()         {}

func (AcpPermissionRequest) isCompatibleAcpPermissionData()    {}
func (LegacyAcpPermissionData) isCompatibleAcpPermissionData() {}

func (AcpSessionUpdateNotification) isAcpIncomingMessage() {}
func (AcpPermissionRequestMessage) isAcpIncomingMessage()  {}
func (AcpFileReadMessage) isAcpIncomingMessage()           {}
func (AcpFileWriteMessage) isAcpIncomingMessage()          {}

func buildACPEnabledBackends() map[string]AcpBackendConfig {
	enabledBackends := make(map[string]AcpBackendConfig, len(acpBackendAllOrder))

	for _, backendID := range acpBackendAllOrder {
		config, exists := ACPBackendsAll[backendID]
		if !exists || !isConfigEnabled(config) {
			continue
		}

		enabledBackends[string(backendID)] = cloneAcpBackendConfig(config)
	}

	return enabledBackends
}

func generatePotentialAcpClis() []PotentialAcpCli {
	clis := make([]PotentialAcpCli, 0, len(acpBackendAllOrder))

	for _, backendID := range acpBackendAllOrder {
		config, exists := ACPBackendsAll[backendID]
		if !exists || config.CLICommand == "" {
			continue
		}

		if backendID == AcpBackendGemini || backendID == AcpBackendCustom || backendID == AcpBackendAionrs {
			continue
		}

		if !isConfigEnabled(config) {
			continue
		}

		args := cloneStringSlice(defaultACPArgs)
		if config.ACPArgs != nil {
			args = cloneStringSlice(*config.ACPArgs)
		}

		clis = append(clis, PotentialAcpCli{
			Cmd:       config.CLICommand,
			Args:      args,
			Name:      config.Name,
			BackendID: backendID,
		})
	}

	return clis
}

func isConfigEnabled(config AcpBackendConfig) bool {
	return config.Enabled != nil && *config.Enabled
}

func boolPtr(value bool) *bool {
	return &value
}

func stringSlicePtr(values ...string) *[]string {
	cloned := cloneStringSlice(values)
	return &cloned
}

func cloneBoolPtr(value *bool) *bool {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}

func cloneStringSlice(values []string) []string {
	if values == nil {
		return nil
	}

	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func cloneStringMap(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}

	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}

	return cloned
}

func cloneStringSliceMap(values map[string][]string) map[string][]string {
	if values == nil {
		return nil
	}

	cloned := make(map[string][]string, len(values))
	for key, value := range values {
		cloned[key] = cloneStringSlice(value)
	}

	return cloned
}

func cloneAcpAPIKeyFields(fields []AcpAPIKeyField) []AcpAPIKeyField {
	if fields == nil {
		return nil
	}

	cloned := make([]AcpAPIKeyField, len(fields))
	for index, field := range fields {
		fieldClone := field
		fieldClone.Required = cloneBoolPtr(field.Required)
		fieldClone.Options = cloneStringSlice(field.Options)
		cloned[index] = fieldClone
	}

	return cloned
}

func cloneAcpBackendConfig(config AcpBackendConfig) AcpBackendConfig {
	cloned := config
	cloned.NameI18n = cloneStringMap(config.NameI18n)
	cloned.DescriptionI18n = cloneStringMap(config.DescriptionI18n)
	cloned.AuthRequired = cloneBoolPtr(config.AuthRequired)
	cloned.Enabled = cloneBoolPtr(config.Enabled)
	cloned.SupportsStreaming = cloneBoolPtr(config.SupportsStreaming)
	cloned.Env = cloneStringMap(config.Env)
	cloned.APIKeyFields = cloneAcpAPIKeyFields(config.APIKeyFields)
	if config.ACPArgs != nil {
		args := cloneStringSlice(*config.ACPArgs)
		cloned.ACPArgs = &args
	} else {
		cloned.ACPArgs = nil
	}
	cloned.SkillsDirs = cloneStringSlice(config.SkillsDirs)
	cloned.IsPreset = cloneBoolPtr(config.IsPreset)
	cloned.ContextI18n = cloneStringMap(config.ContextI18n)
	cloned.Prompts = cloneStringSlice(config.Prompts)
	cloned.PromptsI18n = cloneStringSliceMap(config.PromptsI18n)
	cloned.Models = cloneStringSlice(config.Models)
	cloned.IsBuiltin = cloneBoolPtr(config.IsBuiltin)
	cloned.EnabledSkills = cloneStringSlice(config.EnabledSkills)
	cloned.CustomSkillNames = cloneStringSlice(config.CustomSkillNames)

	return cloned
}

func clonePotentialAcpClis(clis []PotentialAcpCli) []PotentialAcpCli {
	if clis == nil {
		return nil
	}

	cloned := make([]PotentialAcpCli, len(clis))
	for index, cli := range clis {
		cliClone := cli
		cliClone.Args = cloneStringSlice(cli.Args)
		cloned[index] = cliClone
	}

	return cloned
}
