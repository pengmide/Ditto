/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package adapter

import (
	"encoding/json"
	"fmt"
	"sync"

	commonTypes "ditto-golang/src/common/types"
	commonUpdate "ditto-golang/src/common/update"
	commonUtils "ditto-golang/src/common/utils"
)

// TODO(refactor-go): Replace the file-local bridge/runtime abstractions and
// placeholder shared types in this file with the concrete Go mirrors of:
// - src/common/adapter/ipcBridge.ts
// - src/common/chat/chatLib.ts
// - src/common/chat/slash/types.ts
// - src/common/config/storage.ts
// - src/process/services/mcpServices/McpProtocol.ts
// - src/process/agent/remote/types.ts
// - src/process/channels/types.ts
// - src/process/team/types.ts
//
// This file intentionally preserves the IPC protocol surface only. It does not
// implement the underlying bridge runtime or provide local shims for missing
// external dependencies.

type EmitterUnsubscribe func()

type IPCBridgeRuntime interface {
	InvokeProvider(name string, request any) (any, error)
	RegisterProvider(name string, handler func(request any) (any, error))
	Emit(name string, payload any) error
	Subscribe(name string, handler func(payload any)) (EmitterUnsubscribe, error)
	Unsubscribe(name string, handler any) error
}

var (
	ipcBridgeRuntimeMu sync.RWMutex
	ipcBridgeRuntime   IPCBridgeRuntime
)

func RegisterIPCBridgeRuntime(runtime IPCBridgeRuntime) {
	ipcBridgeRuntimeMu.Lock()
	ipcBridgeRuntime = runtime
	ipcBridgeRuntimeMu.Unlock()
}

func currentIPCBridgeRuntime() IPCBridgeRuntime {
	ipcBridgeRuntimeMu.RLock()
	defer ipcBridgeRuntimeMu.RUnlock()
	return ipcBridgeRuntime
}

func decodeIPCBridgeValue[Target any](value any) (Target, error) {
	var zero Target

	if value == nil {
		return zero, nil
	}

	if typed, ok := value.(Target); ok {
		return typed, nil
	}

	encoded, err := json.Marshal(value)
	if err != nil {
		return zero, err
	}

	if err := json.Unmarshal(encoded, &zero); err != nil {
		return zero, err
	}

	return zero, nil
}

type IPCBridgeProvider[Response any, Request any] struct {
	Name string
}

func buildProvider[Response any, Request any](name string) IPCBridgeProvider[Response, Request] {
	return IPCBridgeProvider[Response, Request]{Name: name}
}

func (provider IPCBridgeProvider[Response, Request]) Invoke(request Request) (Response, error) {
	var zero Response

	runtime := currentIPCBridgeRuntime()
	if runtime == nil {
		return zero, fmt.Errorf("TODO(refactor-go): wire invoke runtime for provider %q", provider.Name)
	}

	result, err := runtime.InvokeProvider(provider.Name, request)
	if err != nil {
		return zero, err
	}

	typed, err := decodeIPCBridgeValue[Response](result)
	if err != nil {
		return zero, fmt.Errorf(
			"decode provider %q response from %T: %w",
			provider.Name,
			result,
			err,
		)
	}

	return typed, nil
}

func (provider IPCBridgeProvider[Response, Request]) Provider(
	handler func(request Request) (Response, error),
) {
	runtime := currentIPCBridgeRuntime()
	if runtime == nil {
		return
	}

	runtime.RegisterProvider(provider.Name, func(rawRequest any) (any, error) {
		request, err := decodeIPCBridgeValue[Request](rawRequest)
		if err != nil {
			return nil, fmt.Errorf(
				"decode provider %q request from %T: %w",
				provider.Name,
				rawRequest,
				err,
			)
		}

		return handler(request)
	})
}

type IPCBridgeEmitter[Payload any] struct {
	Name string
}

func buildEmitter[Payload any](name string) IPCBridgeEmitter[Payload] {
	return IPCBridgeEmitter[Payload]{Name: name}
}

func (emitter IPCBridgeEmitter[Payload]) Emit(payload Payload) error {
	runtime := currentIPCBridgeRuntime()
	if runtime == nil {
		return fmt.Errorf("TODO(refactor-go): wire emit runtime for event %q", emitter.Name)
	}

	return runtime.Emit(emitter.Name, payload)
}

func (emitter IPCBridgeEmitter[Payload]) On(handler func(payload Payload)) EmitterUnsubscribe {
	runtime := currentIPCBridgeRuntime()
	if runtime == nil {
		return nil
	}

	unsubscribe, err := runtime.Subscribe(emitter.Name, func(rawPayload any) {
		payload, err := decodeIPCBridgeValue[Payload](rawPayload)
		if err != nil {
			return
		}

		handler(payload)
	})
	if err != nil {
		return nil
	}

	return unsubscribe
}

func (emitter IPCBridgeEmitter[Payload]) Off(handler func(payload Payload)) {
	runtime := currentIPCBridgeRuntime()
	if runtime == nil {
		return
	}

	_ = runtime.Unsubscribe(emitter.Name, handler)
}

type AcpBackend = commonTypes.AcpBackend
type AcpBackendAll = commonTypes.AcpBackendAll
type AcpModelInfo = commonTypes.AcpModelInfo
type PresetAgentType = commonTypes.PresetAgentType

type TChatConversation = commonTypes.ChatConversation
type IMessageSearchResponse = commonTypes.MessageSearchResponse

type PreviewHistoryTarget = commonTypes.PreviewHistoryTarget
type PreviewSnapshotInfo = commonTypes.PreviewSnapshotInfo
type PreviewContentType = commonTypes.PreviewContentType
type SnapshotInfo = commonTypes.SnapshotInfo
type CompareResult = commonTypes.CompareResult
type FileChangeOperation = commonTypes.FileChangeOperation

type UpdateCheckRequest = commonUpdate.UpdateCheckRequest
type UpdateCheckResult = commonUpdate.UpdateCheckResult
type UpdateDownloadProgressEvent = commonUpdate.UpdateDownloadProgressEvent
type UpdateDownloadRequest = commonUpdate.UpdateDownloadRequest
type UpdateDownloadResult = commonUpdate.UpdateDownloadResult
type AutoUpdateStatus = commonUpdate.AutoUpdateStatus

type ProtocolDetectionRequest = commonUtils.ProtocolDetectionRequest
type ProtocolDetectionResponse = commonUtils.ProtocolDetectionResponse

type SpeechToTextRequest = commonTypes.SpeechToTextRequest
type SpeechToTextResult = commonTypes.SpeechToTextResult

type DocumentConversionRequest = commonTypes.DocumentConversionRequest
type DocumentConversionResponse = commonTypes.DocumentConversionResponse

type IWebUIStatus = commonTypes.WebUIStatus

type McpSource string

type IMcpServer map[string]any
type IProvider map[string]any
type TProviderWithModel map[string]any
type ICssTheme map[string]any
type TMessage map[string]any
type RemoteAgentConfig map[string]any
type RemoteAgentInput map[string]any
type IChannelPairingRequest map[string]any
type IChannelPluginStatus map[string]any
type IChannelSession map[string]any
type IChannelUser map[string]any

type SlashCommandItem struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Hint        *string `json:"hint,omitempty"`
	Kind        string  `json:"kind"`
	Source      string  `json:"source"`
}

type IConfirmation[T any] struct {
	ID          string           `json:"id,omitempty"`
	Title       string           `json:"title,omitempty"`
	Action      string           `json:"action,omitempty"`
	Description string           `json:"description,omitempty"`
	CallID      string           `json:"callId,omitempty"`
	Data        T                `json:"data,omitempty"`
	Options     []map[string]any `json:"options,omitempty"`
	Raw         map[string]any   `json:"raw,omitempty"`
}

type IBridgeResponse[D any] struct {
	Success bool    `json:"success"`
	Data    *D      `json:"data,omitempty"`
	Msg     *string `json:"msg,omitempty"`
}

type ICdpStatus struct {
	Enabled        bool                 `json:"enabled"`
	Port           *int                 `json:"port,omitempty"`
	StartupEnabled bool                 `json:"startupEnabled"`
	Instances      []ICdpStatusInstance `json:"instances"`
	ConfigEnabled  bool                 `json:"configEnabled"`
	IsDevMode      bool                 `json:"isDevMode"`
}

type ICdpStatusInstance struct {
	PID       int    `json:"pid"`
	Port      int    `json:"port"`
	Cwd       string `json:"cwd"`
	StartTime int64  `json:"startTime"`
}

type ICdpConfig struct {
	Enabled *bool `json:"enabled,omitempty"`
	Port    *int  `json:"port,omitempty"`
}

type IStartOnBootStatus struct {
	Supported  bool   `json:"supported"`
	Enabled    bool   `json:"enabled"`
	IsPackaged bool   `json:"isPackaged"`
	Platform   string `json:"platform"`
}

type INotificationOptions struct {
	Title          string  `json:"title"`
	Body           string  `json:"body"`
	Icon           *string `json:"icon,omitempty"`
	ConversationID *string `json:"conversationId,omitempty"`
}

type ICronScheduleKind string

const (
	ICronScheduleKindAt    ICronScheduleKind = "at"
	ICronScheduleKindEvery ICronScheduleKind = "every"
	ICronScheduleKindCron  ICronScheduleKind = "cron"
)

type ICronSchedule struct {
	Kind        ICronScheduleKind `json:"kind"`
	AtMS        *int64            `json:"atMs,omitempty"`
	EveryMS     *int64            `json:"everyMs,omitempty"`
	Expr        *string           `json:"expr,omitempty"`
	TZ          *string           `json:"tz,omitempty"`
	Description string            `json:"description"`
}

type ICronJobExecutionMode string

const (
	ICronJobExecutionModeExisting        ICronJobExecutionMode = "existing"
	ICronJobExecutionModeNewConversation ICronJobExecutionMode = "new_conversation"
)

type ICronJobRunStatus string

const (
	ICronJobRunStatusOK      ICronJobRunStatus = "ok"
	ICronJobRunStatusError   ICronJobRunStatus = "error"
	ICronJobRunStatusSkipped ICronJobRunStatus = "skipped"
	ICronJobRunStatusMissed  ICronJobRunStatus = "missed"
)

type ICronCreatedBy string

const (
	ICronCreatedByUser  ICronCreatedBy = "user"
	ICronCreatedByAgent ICronCreatedBy = "agent"
)

type ICronAgentConfig struct {
	Backend         AcpBackendAll `json:"backend"`
	Name            string        `json:"name"`
	CLIPath         *string       `json:"cliPath,omitempty"`
	IsPreset        *bool         `json:"isPreset,omitempty"`
	CustomAgentID   *string       `json:"customAgentId,omitempty"`
	PresetAgentType *string       `json:"presetAgentType,omitempty"`
}

type ICronJob struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Enabled  bool             `json:"enabled"`
	Schedule ICronSchedule    `json:"schedule"`
	Target   ICronJobTarget   `json:"target"`
	Metadata ICronJobMetadata `json:"metadata"`
	State    ICronJobState    `json:"state"`
}

type ICronJobTarget struct {
	Payload       ICronJobPayload        `json:"payload"`
	ExecutionMode *ICronJobExecutionMode `json:"executionMode,omitempty"`
}

type ICronJobPayload struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

type ICronJobMetadata struct {
	ConversationID    string            `json:"conversationId"`
	ConversationTitle *string           `json:"conversationTitle,omitempty"`
	AgentType         AcpBackendAll     `json:"agentType"`
	CreatedBy         ICronCreatedBy    `json:"createdBy"`
	CreatedAt         int64             `json:"createdAt"`
	UpdatedAt         int64             `json:"updatedAt"`
	AgentConfig       *ICronAgentConfig `json:"agentConfig,omitempty"`
}

type ICronJobState struct {
	NextRunAtMS *int64             `json:"nextRunAtMs,omitempty"`
	LastRunAtMS *int64             `json:"lastRunAtMs,omitempty"`
	LastStatus  *ICronJobRunStatus `json:"lastStatus,omitempty"`
	LastError   *string            `json:"lastError,omitempty"`
	RunCount    int                `json:"runCount"`
	RetryCount  int                `json:"retryCount"`
	MaxRetries  int                `json:"maxRetries"`
}

type ICreateCronJobParams struct {
	Name              string                 `json:"name"`
	Description       *string                `json:"description,omitempty"`
	Schedule          ICronSchedule          `json:"schedule"`
	Prompt            *string                `json:"prompt,omitempty"`
	Message           *string                `json:"message,omitempty"`
	ConversationID    string                 `json:"conversationId"`
	ConversationTitle *string                `json:"conversationTitle,omitempty"`
	AgentType         AcpBackendAll          `json:"agentType"`
	CreatedBy         ICronCreatedBy         `json:"createdBy"`
	ExecutionMode     *ICronJobExecutionMode `json:"executionMode,omitempty"`
	AgentConfig       *ICronAgentConfig      `json:"agentConfig,omitempty"`
}

type IConfirmMessageParams struct {
	ConfirmKey     string `json:"confirmKey"`
	MsgID          string `json:"msg_id"`
	ConversationID string `json:"conversation_id"`
	CallID         string `json:"callId"`
}

type ConversationType string

const (
	ConversationTypeGemini          ConversationType = "gemini"
	ConversationTypeAcp             ConversationType = "acp"
	ConversationTypeCodex           ConversationType = "codex"
	ConversationTypeOpenclawGateway ConversationType = "openclaw-gateway"
	ConversationTypeNanobot         ConversationType = "nanobot"
	ConversationTypeRemote          ConversationType = "remote"
	ConversationTypeAionrs          ConversationType = "aionrs"
)

type ICreateConversationParams struct {
	Type  ConversationType         `json:"type"`
	ID    *string                  `json:"id,omitempty"`
	Name  *string                  `json:"name,omitempty"`
	Model TProviderWithModel       `json:"model"`
	Extra ICreateConversationExtra `json:"extra"`
}

type ICreateConversationExtra struct {
	Workspace            *string                        `json:"workspace,omitempty"`
	CustomWorkspace      *bool                          `json:"customWorkspace,omitempty"`
	DefaultFiles         []string                       `json:"defaultFiles,omitempty"`
	Backend              *AcpBackendAll                 `json:"backend,omitempty"`
	CLIPath              *string                        `json:"cliPath,omitempty"`
	WebSearchEngine      *string                        `json:"webSearchEngine,omitempty"`
	AgentName            *string                        `json:"agentName,omitempty"`
	CustomAgentID        *string                        `json:"customAgentId,omitempty"`
	Context              *string                        `json:"context,omitempty"`
	ContextFileName      *string                        `json:"contextFileName,omitempty"`
	PresetRules          *string                        `json:"presetRules,omitempty"`
	EnabledSkills        []string                       `json:"enabledSkills,omitempty"`
	PresetContext        *string                        `json:"presetContext,omitempty"`
	PresetAssistantID    *string                        `json:"presetAssistantId,omitempty"`
	SessionMode          *string                        `json:"sessionMode,omitempty"`
	CodexModel           *string                        `json:"codexModel,omitempty"`
	CurrentModelID       *string                        `json:"currentModelId,omitempty"`
	RuntimeValidation    *ConversationRuntimeValidation `json:"runtimeValidation,omitempty"`
	IsHealthCheck        *bool                          `json:"isHealthCheck,omitempty"`
	RemoteAgentID        *string                        `json:"remoteAgentId,omitempty"`
	ExtraSkillPaths      []string                       `json:"extraSkillPaths,omitempty"`
	ExcludeBuiltinSkills []string                       `json:"excludeBuiltinSkills,omitempty"`
	TeamID               *string                        `json:"teamId,omitempty"`
}

type ConversationRuntimeValidation struct {
	ExpectedWorkspace    *string `json:"expectedWorkspace,omitempty"`
	ExpectedBackend      *string `json:"expectedBackend,omitempty"`
	ExpectedAgentName    *string `json:"expectedAgentName,omitempty"`
	ExpectedCLIPath      *string `json:"expectedCliPath,omitempty"`
	ExpectedModel        *string `json:"expectedModel,omitempty"`
	ExpectedIdentityHash *string `json:"expectedIdentityHash,omitempty"`
	SwitchedAt           *int64  `json:"switchedAt,omitempty"`
}

type IDirOrFile struct {
	Name         string       `json:"name"`
	FullPath     string       `json:"fullPath"`
	RelativePath string       `json:"relativePath"`
	IsDir        bool         `json:"isDir"`
	IsFile       bool         `json:"isFile"`
	Children     []IDirOrFile `json:"children,omitempty"`
}

type IFileMetadata struct {
	Name         string `json:"name"`
	Path         string `json:"path"`
	Size         int64  `json:"size"`
	Type         string `json:"type"`
	LastModified int64  `json:"lastModified"`
	IsDirectory  *bool  `json:"isDirectory,omitempty"`
}

type IResponseMessage struct {
	Type           string `json:"type"`
	Data           any    `json:"data"`
	MsgID          string `json:"msg_id"`
	ConversationID string `json:"conversation_id"`
	Hidden         *bool  `json:"hidden,omitempty"`
}

type IConversationTurnCompletedEvent struct {
	SessionID      string                         `json:"sessionId"`
	Status         string                         `json:"status"`
	State          string                         `json:"state"`
	Detail         string                         `json:"detail"`
	CanSendMessage bool                           `json:"canSendMessage"`
	Runtime        IConversationTurnRuntime       `json:"runtime"`
	Workspace      string                         `json:"workspace"`
	Model          IConversationTurnModel         `json:"model"`
	LastMessage    IConversationTurnCompletedLast `json:"lastMessage"`
}

type IConversationTurnRuntime struct {
	HasTask              bool    `json:"hasTask"`
	TaskStatus           *string `json:"taskStatus,omitempty"`
	IsProcessing         bool    `json:"isProcessing"`
	PendingConfirmations int     `json:"pendingConfirmations"`
	DBStatus             *string `json:"dbStatus,omitempty"`
}

type IConversationTurnModel struct {
	Platform string `json:"platform"`
	Name     string `json:"name"`
	UseModel string `json:"useModel"`
}

type IConversationTurnCompletedLast struct {
	ID        *string `json:"id,omitempty"`
	Type      *string `json:"type,omitempty"`
	Content   any     `json:"content"`
	Status    *string `json:"status,omitempty"`
	CreatedAt int64   `json:"createdAt"`
}

type IConversationListChangedEvent struct {
	ConversationID string  `json:"conversationId"`
	Action         string  `json:"action"`
	Source         *string `json:"source,omitempty"`
}

type ConversationSideQuestionResult struct {
	Status string  `json:"status"`
	Answer *string `json:"answer,omitempty"`
	Reason *string `json:"reason,omitempty"`
}

type IExtensionInfo struct {
	Name         string  `json:"name"`
	DisplayName  string  `json:"displayName"`
	Version      string  `json:"version"`
	Description  *string `json:"description,omitempty"`
	Source       string  `json:"source"`
	Directory    string  `json:"directory"`
	Enabled      bool    `json:"enabled"`
	RiskLevel    string  `json:"riskLevel"`
	HasLifecycle bool    `json:"hasLifecycle"`
}

type IExtensionPermissionSummary struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Level       string `json:"level"`
	Granted     bool   `json:"granted"`
}

type IExtensionSettingsTab struct {
	ID            string                       `json:"id"`
	Name          string                       `json:"name"`
	Icon          *string                      `json:"icon,omitempty"`
	EntryURL      string                       `json:"entryUrl"`
	Position      *IExtensionSettingsTabAnchor `json:"position,omitempty"`
	Order         int                          `json:"order"`
	ExtensionName string                       `json:"_extensionName"`
}

type IExtensionSettingsTabAnchor struct {
	Anchor    string `json:"anchor"`
	Placement string `json:"placement"`
}

type IExtensionWebuiContribution struct {
	ExtensionName string                       `json:"extensionName"`
	APIRoutes     []IExtensionWebuiRoute       `json:"apiRoutes"`
	StaticAssets  []IExtensionWebuiStaticAsset `json:"staticAssets"`
}

type IExtensionWebuiRoute struct {
	Path string `json:"path"`
	Auth bool   `json:"auth"`
}

type IExtensionWebuiStaticAsset struct {
	URLPrefix string `json:"urlPrefix"`
	Directory string `json:"directory"`
}

type AgentActivityState string

const (
	AgentActivityStateIdle        AgentActivityState = "idle"
	AgentActivityStateWriting     AgentActivityState = "writing"
	AgentActivityStateResearching AgentActivityState = "researching"
	AgentActivityStateExecuting   AgentActivityState = "executing"
	AgentActivityStateSyncing     AgentActivityState = "syncing"
	AgentActivityStateError       AgentActivityState = "error"
)

type IExtensionAgentActivityEvent struct {
	ConversationID string `json:"conversationId"`
	At             int64  `json:"at"`
	Kind           string `json:"kind"`
	Text           string `json:"text"`
}

type IExtensionAgentActivityItem struct {
	ID                  string                         `json:"id"`
	Backend             string                         `json:"backend"`
	AgentName           string                         `json:"agentName"`
	State               AgentActivityState             `json:"state"`
	RuntimeStatus       string                         `json:"runtimeStatus"`
	Conversations       int                            `json:"conversations"`
	ActiveConversations int                            `json:"activeConversations"`
	LastActiveAt        int64                          `json:"lastActiveAt"`
	LastStatus          *string                        `json:"lastStatus,omitempty"`
	CurrentTask         *string                        `json:"currentTask,omitempty"`
	RecentEvents        []IExtensionAgentActivityEvent `json:"recentEvents"`
}

type IExtensionAgentActivitySnapshot struct {
	GeneratedAt          int64                         `json:"generatedAt"`
	TotalConversations   int                           `json:"totalConversations"`
	RunningConversations int                           `json:"runningConversations"`
	Agents               []IExtensionAgentActivityItem `json:"agents"`
}

type ICreateTeamParams struct {
	UserID        string                  `json:"userId"`
	Name          string                  `json:"name"`
	Workspace     string                  `json:"workspace"`
	WorkspaceMode string                  `json:"workspaceMode"`
	Agents        []commonTypes.TeamAgent `json:"agents"`
}

type IAddTeamAgentParams struct {
	TeamID string               `json:"teamId"`
	Agent  IAddTeamAgentPayload `json:"agent"`
}

type IAddTeamAgentPayload struct {
	ConversationID   string  `json:"conversationId"`
	Role             string  `json:"role"`
	AgentType        string  `json:"agentType"`
	AgentName        string  `json:"agentName"`
	ConversationType string  `json:"conversationType"`
	Status           string  `json:"status"`
	CLIPath          *string `json:"cliPath,omitempty"`
}

type iCreateWithConversationRequest struct {
	Conversation         TChatConversation `json:"conversation"`
	SourceConversationID *string           `json:"sourceConversationId,omitempty"`
	MigrateCron          *bool             `json:"migrateCron,omitempty"`
}

type iUpdateConversationRequest struct {
	ID         string         `json:"id"`
	Updates    map[string]any `json:"updates"`
	MergeExtra *bool          `json:"mergeExtra,omitempty"`
}

type iResetConversationParams struct {
	ID     *string                   `json:"id,omitempty"`
	Gemini *iResetConversationGemini `json:"gemini,omitempty"`
}

type iResetConversationGemini struct {
	ClearCachedCredentialFile *bool `json:"clearCachedCredentialFile,omitempty"`
}

type iSendMessageParams struct {
	Input          string   `json:"input"`
	MsgID          string   `json:"msg_id"`
	ConversationID string   `json:"conversation_id"`
	Files          []string `json:"files,omitempty"`
	LoadingID      *string  `json:"loading_id,omitempty"`
	InjectSkills   []string `json:"injectSkills,omitempty"`
}

type iConversationConfirmationEvent struct {
	ConversationID string             `json:"conversation_id"`
	Confirmation   IConfirmation[any] `json:"confirmation"`
}

type iConversationConfirmationListRequest struct {
	ConversationID string `json:"conversation_id"`
}

type iConversationConfirmationConfirmRequest struct {
	ConversationID string `json:"conversation_id"`
	MsgID          string `json:"msg_id"`
	Data           any    `json:"data"`
	CallID         string `json:"callId"`
}

type iConversationConfirmationRemoveEvent struct {
	ConversationID string `json:"conversation_id"`
	ID             string `json:"id"`
}

type iConversationApprovalCheckRequest struct {
	ConversationID string  `json:"conversation_id"`
	Action         string  `json:"action"`
	CommandType    *string `json:"commandType,omitempty"`
}

type iApplicationSystemInfo struct {
	CacheDir string `json:"cacheDir"`
	WorkDir  string `json:"workDir"`
	LogDir   string `json:"logDir"`
	Platform string `json:"platform"`
	Arch     string `json:"arch"`
}

type iApplicationGetPathRequest struct {
	Name string `json:"name"`
}

type iApplicationUpdateSystemInfoRequest struct {
	CacheDir string `json:"cacheDir"`
	WorkDir  string `json:"workDir"`
}

type iApplicationSetZoomFactorRequest struct {
	Factor float64 `json:"factor"`
}

type iApplicationLogStreamEvent struct {
	Level   string `json:"level"`
	Tag     string `json:"tag"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type iApplicationDevToolsStateChangedEvent struct {
	IsOpen bool `json:"isOpen"`
}

type iUpdateOpenEvent struct {
	Source *string `json:"source,omitempty"`
}

type iAutoUpdateCheckRequest struct {
	IncludePrerelease *bool `json:"includePrerelease,omitempty"`
}

type iAutoUpdateCheckData struct {
	UpdateInfo *iAutoUpdateUpdateInfo `json:"updateInfo,omitempty"`
}

type iAutoUpdateUpdateInfo struct {
	Version      string  `json:"version"`
	ReleaseDate  *string `json:"releaseDate,omitempty"`
	ReleaseNotes *string `json:"releaseNotes,omitempty"`
}

type iStarOfficeDetectURLRequest struct {
	PreferredURL *string `json:"preferredUrl,omitempty"`
	Force        *bool   `json:"force,omitempty"`
	TimeoutMS    *int    `json:"timeoutMs,omitempty"`
}

type iStarOfficeDetectURLData struct {
	URL *string `json:"url,omitempty"`
}

type iOpenDialogFilter struct {
	Name       string   `json:"name"`
	Extensions []string `json:"extensions"`
}

type iDialogShowOpenRequest struct {
	DefaultPath *string             `json:"defaultPath,omitempty"`
	Properties  []string            `json:"properties,omitempty"`
	Filters     []iOpenDialogFilter `json:"filters,omitempty"`
}

type iFSCreateZipRequest struct {
	Path      string              `json:"path"`
	RequestID *string             `json:"requestId,omitempty"`
	Files     []iFSCreateZipEntry `json:"files"`
}

type iFSCreateZipEntry struct {
	Name       string  `json:"name"`
	Content    any     `json:"content,omitempty"`
	SourcePath *string `json:"sourcePath,omitempty"`
}

type iFSCopyFilesToWorkspaceRequest struct {
	FilePaths  []string `json:"filePaths"`
	Workspace  string   `json:"workspace"`
	SourceRoot *string  `json:"sourceRoot,omitempty"`
}

type iFSCopyFilesToWorkspaceResult struct {
	CopiedFiles []string                            `json:"copiedFiles"`
	FailedFiles []iFSCopyFilesToWorkspaceFailedFile `json:"failedFiles,omitempty"`
}

type iFSCopyFilesToWorkspaceFailedFile struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

type iFSRenameEntryResult struct {
	NewPath string `json:"newPath"`
}

type iFSAvailableSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Location    string `json:"location"`
	IsCustom    bool   `json:"isCustom"`
}

type iFSSkillInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type iFSImportSkillResult struct {
	SkillName string `json:"skillName"`
}

type iFSScannedSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
}

type iFSNamedPath struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type iFSExternalSkillSource struct {
	Name   string            `json:"name"`
	Path   string            `json:"path"`
	Source string            `json:"source"`
	Skills []iFSScannedSkill `json:"skills"`
}

type iFSSkillPaths struct {
	UserSkillsDir    string `json:"userSkillsDir"`
	BuiltinSkillsDir string `json:"builtinSkillsDir"`
}

type iFileWatchChangedEvent struct {
	FilePath  string `json:"filePath"`
	EventType string `json:"eventType"`
}

type iWorkspaceOfficeFileAddedEvent struct {
	FilePath  string `json:"filePath"`
	Workspace string `json:"workspace"`
}

type iFileStreamContentUpdateEvent struct {
	FilePath     string `json:"filePath"`
	Content      string `json:"content"`
	Workspace    string `json:"workspace"`
	RelativePath string `json:"relativePath"`
	Operation    string `json:"operation"`
}

type iGoogleAuthStatusData struct {
	Account string `json:"account"`
}

type iGeminiSubscriptionStatusData struct {
	IsSubscriber bool    `json:"isSubscriber"`
	Tier         *string `json:"tier,omitempty"`
	LastChecked  int64   `json:"lastChecked"`
	Message      *string `json:"message,omitempty"`
}

type iBedrockConfig struct {
	AuthMethod      string  `json:"authMethod"`
	Region          string  `json:"region"`
	AccessKeyID     *string `json:"accessKeyId,omitempty"`
	SecretAccessKey *string `json:"secretAccessKey,omitempty"`
	Profile         *string `json:"profile,omitempty"`
}

type iBedrockTestConnectionRequest struct {
	BedrockConfig iBedrockConfig `json:"bedrockConfig"`
}

type iBedrockTestConnectionData struct {
	Msg *string `json:"msg,omitempty"`
}

type iModeFetchModelListRequest struct {
	BaseURL       *string         `json:"base_url,omitempty"`
	APIKey        string          `json:"api_key"`
	TryFix        *bool           `json:"try_fix,omitempty"`
	Platform      *string         `json:"platform,omitempty"`
	BedrockConfig *iBedrockConfig `json:"bedrockConfig,omitempty"`
}

type iModeModelInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type iModeFetchModelListData struct {
	Mode       []any   `json:"mode"`
	FixBaseURL *string `json:"fix_base_url,omitempty"`
}

type iAcpAvailableAgent struct {
	Backend             AcpBackend `json:"backend"`
	Name                string     `json:"name"`
	CLIPath             *string    `json:"cliPath,omitempty"`
	CustomAgentID       *string    `json:"customAgentId,omitempty"`
	IsPreset            *bool      `json:"isPreset,omitempty"`
	Context             *string    `json:"context,omitempty"`
	Avatar              *string    `json:"avatar,omitempty"`
	PresetAgentType     *string    `json:"presetAgentType,omitempty"`
	SupportedTransports []string   `json:"supportedTransports,omitempty"`
	IsExtension         *bool      `json:"isExtension,omitempty"`
	ExtensionName       *string    `json:"extensionName,omitempty"`
}

type iAcpCheckEnvResponse struct {
	Env map[string]string `json:"env"`
}

type iAcpTestCustomAgentRequest struct {
	Command string            `json:"command"`
	ACPArgs []string          `json:"acpArgs,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

type iAcpTestCustomAgentData struct {
	Step  string  `json:"step"`
	Error *string `json:"error,omitempty"`
}

type iAcpCheckAgentHealthData struct {
	Available bool    `json:"available"`
	Latency   *int    `json:"latency,omitempty"`
	Error     *string `json:"error,omitempty"`
}

type iAcpSetModeRequest struct {
	ConversationID string `json:"conversationId"`
	Mode           string `json:"mode"`
}

type iAcpGetModeData struct {
	Mode        string `json:"mode"`
	Initialized bool   `json:"initialized"`
}

type iAcpModelInfoData struct {
	ModelInfo *AcpModelInfo `json:"modelInfo,omitempty"`
}

type iAcpProbeModelInfoRequest struct {
	Backend AcpBackend `json:"backend"`
}

type iAcpSetModelRequest struct {
	ConversationID string `json:"conversationId"`
	ModelID        string `json:"modelId"`
}

type iAcpGetConfigOptionsData struct {
	ConfigOptions []map[string]any `json:"configOptions"`
}

type iAcpSetConfigOptionRequest struct {
	ConversationID string `json:"conversationId"`
	ConfigID       string `json:"configId"`
	Value          string `json:"value"`
}

type ISendMessageParams = iSendMessageParams
type IAcpAvailableAgent = iAcpAvailableAgent
type IAcpCheckEnvResponse = iAcpCheckEnvResponse
type IAcpTestCustomAgentRequest = iAcpTestCustomAgentRequest
type IAcpTestCustomAgentData = iAcpTestCustomAgentData
type IAcpCheckAgentHealthData = iAcpCheckAgentHealthData
type IAcpSetModeRequest = iAcpSetModeRequest
type IAcpGetModeData = iAcpGetModeData
type IAcpModelInfoData = iAcpModelInfoData
type IAcpProbeModelInfoRequest = iAcpProbeModelInfoRequest
type IAcpSetModelRequest = iAcpSetModelRequest
type IAcpGetConfigOptionsData = iAcpGetConfigOptionsData
type IAcpSetConfigOptionRequest = iAcpSetConfigOptionRequest

type iAgentDescriptor struct {
	Backend AcpBackend `json:"backend"`
	Name    string     `json:"name"`
	CLIPath *string    `json:"cliPath,omitempty"`
}

type iMcpAgentConfigGroup struct {
	Source  McpSource    `json:"source"`
	Servers []IMcpServer `json:"servers"`
}

type iMcpTestConnectionResult struct {
	Success         bool           `json:"success"`
	Tools           []iMcpToolInfo `json:"tools,omitempty"`
	Error           *string        `json:"error,omitempty"`
	NeedsAuth       *bool          `json:"needsAuth,omitempty"`
	AuthMethod      *string        `json:"authMethod,omitempty"`
	WWWAuthenticate *string        `json:"wwwAuthenticate,omitempty"`
}

type iMcpToolInfo struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
}

type iMcpSyncToAgentsRequest struct {
	McpServers []IMcpServer       `json:"mcpServers"`
	Agents     []iAgentDescriptor `json:"agents"`
}

type iMcpRemoveFromAgentsRequest struct {
	McpServerName string             `json:"mcpServerName"`
	Agents        []iAgentDescriptor `json:"agents"`
}

type iMcpSyncResult struct {
	Success bool                 `json:"success"`
	Results []iMcpSyncResultItem `json:"results"`
}

type iMcpSyncResultItem struct {
	Agent   string  `json:"agent"`
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

type iMcpOAuthStatusResult struct {
	IsAuthenticated bool    `json:"isAuthenticated"`
	NeedsLogin      bool    `json:"needsLogin"`
	Error           *string `json:"error,omitempty"`
}

type iMcpOAuthLoginRequest struct {
	Server IMcpServer `json:"server"`
	Config any        `json:"config,omitempty"`
}

type iMcpOAuthLoginResult struct {
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

type iOpenclawRuntimeRequest struct {
	ConversationID string `json:"conversation_id"`
}

type iOpenclawRuntimeResponse struct {
	ConversationID string                    `json:"conversationId"`
	Runtime        iOpenclawRuntimeState     `json:"runtime"`
	Expected       *iOpenclawExpectedRuntime `json:"expected,omitempty"`
}

type iOpenclawRuntimeState struct {
	Workspace        *string `json:"workspace,omitempty"`
	Backend          *string `json:"backend,omitempty"`
	AgentName        *string `json:"agentName,omitempty"`
	CLIPath          *string `json:"cliPath,omitempty"`
	Model            *string `json:"model,omitempty"`
	SessionKey       *string `json:"sessionKey,omitempty"`
	IsConnected      *bool   `json:"isConnected,omitempty"`
	HasActiveSession *bool   `json:"hasActiveSession,omitempty"`
	IdentityHash     *string `json:"identityHash,omitempty"`
}

type iOpenclawExpectedRuntime struct {
	ExpectedWorkspace    *string `json:"expectedWorkspace,omitempty"`
	ExpectedBackend      *string `json:"expectedBackend,omitempty"`
	ExpectedAgentName    *string `json:"expectedAgentName,omitempty"`
	ExpectedCLIPath      *string `json:"expectedCliPath,omitempty"`
	ExpectedModel        *string `json:"expectedModel,omitempty"`
	ExpectedIdentityHash *string `json:"expectedIdentityHash,omitempty"`
	SwitchedAt           *int64  `json:"switchedAt,omitempty"`
}

type iRemoteAgentTestConnectionRequest struct {
	URL           string  `json:"url"`
	AuthType      string  `json:"authType"`
	AuthToken     *string `json:"authToken,omitempty"`
	AllowInsecure *bool   `json:"allowInsecure,omitempty"`
}

type iRemoteAgentTestConnectionResult struct {
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

type iRemoteAgentHandshakeResult struct {
	Status string  `json:"status"`
	Error  *string `json:"error,omitempty"`
}

type iPreviewContentResult struct {
	Snapshot PreviewSnapshotInfo `json:"snapshot"`
	Content  string              `json:"content"`
}

type iPreviewOpenPayload struct {
	Content     string                `json:"content"`
	ContentType PreviewContentType    `json:"contentType"`
	Metadata    *iPreviewOpenMetadata `json:"metadata,omitempty"`
}

type iPreviewOpenMetadata struct {
	Title    *string `json:"title,omitempty"`
	FileName *string `json:"fileName,omitempty"`
}

type iPreviewStatusEvent struct {
	State   string  `json:"state"`
	Message *string `json:"message,omitempty"`
}

type iPreviewStartResponse struct {
	URL string `json:"url"`
}

type iDeepLinkReceivedEvent struct {
	Action string            `json:"action"`
	Params map[string]string `json:"params"`
}

type iWindowControlsMaximizedChangedEvent struct {
	IsMaximized bool `json:"isMaximized"`
}

type iNotificationClickedEvent struct {
	ConversationID *string `json:"conversationId,omitempty"`
}

type iTaskCountResponse struct {
	Success bool `json:"success"`
	Count   int  `json:"count"`
}

type TaskCountResponse = iTaskCountResponse

type iWebUIStartRequest struct {
	Port        *int  `json:"port,omitempty"`
	AllowRemote *bool `json:"allowRemote,omitempty"`
}

type iWebUIStartData struct {
	Port            int     `json:"port"`
	LocalURL        string  `json:"localUrl"`
	NetworkURL      *string `json:"networkUrl,omitempty"`
	LANIP           *string `json:"lanIP,omitempty"`
	InitialPassword *string `json:"initialPassword,omitempty"`
}

type iWebUIChangeUsernameData struct {
	Username string `json:"username"`
}

type iWebUIGenerateQRTokenData struct {
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expiresAt"`
	QRURL     string `json:"qrUrl"`
}

type iWebUIVerifyQRTokenRequest struct {
	QRToken string `json:"qrToken"`
}

type iWebUIVerifyQRTokenData struct {
	SessionToken string `json:"sessionToken"`
	Username     string `json:"username"`
}

type iWebUIStatusChangedEvent struct {
	Running    bool    `json:"running"`
	Port       *int    `json:"port,omitempty"`
	LocalURL   *string `json:"localUrl,omitempty"`
	NetworkURL *string `json:"networkUrl,omitempty"`
}

type iWebUIResetPasswordResultEvent struct {
	Success     bool    `json:"success"`
	NewPassword *string `json:"newPassword,omitempty"`
	Msg         *string `json:"msg,omitempty"`
}

type iCronUpdateJobRequest struct {
	JobID   string         `json:"jobId"`
	Updates map[string]any `json:"updates"`
}

type iCronRunNowResponse struct {
	ConversationID string `json:"conversationId"`
}

type iCronSaveSkillRequest struct {
	JobID   string `json:"jobId"`
	Content string `json:"content"`
}

type iCronJobRemovedEvent struct {
	JobID string `json:"jobId"`
}

type iCronJobExecutedEvent struct {
	JobID  string  `json:"jobId"`
	Status string  `json:"status"`
	Error  *string `json:"error,omitempty"`
}

type iExtensionsSkillInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Location    string `json:"location"`
}

type iExtensionsStateChangedEvent struct {
	Name    string  `json:"name"`
	Enabled bool    `json:"enabled"`
	Reason  *string `json:"reason,omitempty"`
}

type iChannelEnablePluginRequest struct {
	PluginID string         `json:"pluginId"`
	Config   map[string]any `json:"config"`
}

type iChannelTestPluginRequest struct {
	PluginID    string                   `json:"pluginId"`
	Token       string                   `json:"token"`
	ExtraConfig *iChannelTestExtraConfig `json:"extraConfig,omitempty"`
}

type iChannelTestExtraConfig struct {
	AppID     *string `json:"appId,omitempty"`
	AppSecret *string `json:"appSecret,omitempty"`
}

type iChannelTestPluginData struct {
	Success     bool    `json:"success"`
	BotUsername *string `json:"botUsername,omitempty"`
	Error       *string `json:"error,omitempty"`
}

type iChannelSyncSettingsRequest struct {
	Platform string                   `json:"platform"`
	Agent    iChannelSyncAgentConfig  `json:"agent"`
	Model    *iChannelSyncModelConfig `json:"model,omitempty"`
}

type iChannelSyncAgentConfig struct {
	Backend       string  `json:"backend"`
	CustomAgentID *string `json:"customAgentId,omitempty"`
	Name          *string `json:"name,omitempty"`
}

type iChannelSyncModelConfig struct {
	ID       string `json:"id"`
	UseModel string `json:"useModel"`
}

type iChannelPluginStatusChangedEvent struct {
	PluginID string               `json:"pluginId"`
	Status   IChannelPluginStatus `json:"status"`
}

type ShellNamespace struct {
	OpenFile           IPCBridgeProvider[struct{}, string]
	ShowItemInFolder   IPCBridgeProvider[struct{}, string]
	OpenExternal       IPCBridgeProvider[struct{}, string]
	CheckToolInstalled IPCBridgeProvider[bool, struct {
		Tool string `json:"tool"`
	}]
	OpenFolderWith IPCBridgeProvider[struct{}, struct {
		FolderPath string `json:"folderPath"`
		Tool       string `json:"tool"`
	}]
}

type ConversationConfirmationNamespace struct {
	Add     IPCBridgeEmitter[iConversationConfirmationEvent]
	Update  IPCBridgeEmitter[iConversationConfirmationEvent]
	Confirm IPCBridgeProvider[IBridgeResponse[struct{}], iConversationConfirmationConfirmRequest]
	List    IPCBridgeProvider[[]IConfirmation[any], iConversationConfirmationListRequest]
	Remove  IPCBridgeEmitter[iConversationConfirmationRemoveEvent]
}

type ConversationApprovalNamespace struct {
	Check IPCBridgeProvider[bool, iConversationApprovalCheckRequest]
}

type ConversationNamespace struct {
	Create                 IPCBridgeProvider[TChatConversation, ICreateConversationParams]
	CreateWithConversation IPCBridgeProvider[TChatConversation, iCreateWithConversationRequest]
	Get                    IPCBridgeProvider[TChatConversation, struct {
		ID string `json:"id"`
	}]
	GetAssociateConversation IPCBridgeProvider[[]TChatConversation, struct {
		ConversationID string `json:"conversation_id"`
	}]
	ListByCronJob IPCBridgeProvider[[]TChatConversation, struct {
		CronJobID string `json:"cronJobId"`
	}]
	Remove IPCBridgeProvider[bool, struct {
		ID string `json:"id"`
	}]
	Update IPCBridgeProvider[bool, iUpdateConversationRequest]
	Reset  IPCBridgeProvider[struct{}, iResetConversationParams]
	Warmup IPCBridgeProvider[struct{}, struct {
		ConversationID string `json:"conversation_id"`
	}]
	Stop IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		ConversationID string `json:"conversation_id"`
	}]
	SendMessage      IPCBridgeProvider[IBridgeResponse[struct{}], iSendMessageParams]
	GetSlashCommands IPCBridgeProvider[IBridgeResponse[struct {
		Commands []SlashCommandItem `json:"commands"`
	}], struct {
		ConversationID string `json:"conversation_id"`
	}]
	AskSideQuestion IPCBridgeProvider[IBridgeResponse[ConversationSideQuestionResult], struct {
		ConversationID string `json:"conversation_id"`
		Question       string `json:"question"`
	}]
	ConfirmMessage IPCBridgeProvider[IBridgeResponse[struct{}], IConfirmMessageParams]
	ResponseStream IPCBridgeEmitter[IResponseMessage]
	TurnCompleted  IPCBridgeEmitter[IConversationTurnCompletedEvent]
	ListChanged    IPCBridgeEmitter[IConversationListChangedEvent]
	GetWorkspace   IPCBridgeProvider[[]IDirOrFile, struct {
		ConversationID string  `json:"conversation_id"`
		Workspace      string  `json:"workspace"`
		Path           string  `json:"path"`
		Search         *string `json:"search,omitempty"`
	}]
	ResponseSearchWorkSpace IPCBridgeProvider[struct{}, struct {
		File  int         `json:"file"`
		Dir   int         `json:"dir"`
		Match *IDirOrFile `json:"match,omitempty"`
	}]
	ReloadContext IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		ConversationID string `json:"conversation_id"`
	}]
	Confirmation ConversationConfirmationNamespace
	Approval     ConversationApprovalNamespace
}

type GeminiConversationNamespace struct {
	SendMessage    IPCBridgeProvider[IBridgeResponse[struct{}], iSendMessageParams]
	ConfirmMessage IPCBridgeProvider[IBridgeResponse[struct{}], IConfirmMessageParams]
	ResponseStream IPCBridgeEmitter[IResponseMessage]
}

type ApplicationNamespace struct {
	Restart              IPCBridgeProvider[struct{}, struct{}]
	OpenDevTools         IPCBridgeProvider[bool, struct{}]
	IsDevToolsOpened     IPCBridgeProvider[bool, struct{}]
	SystemInfo           IPCBridgeProvider[iApplicationSystemInfo, struct{}]
	GetPath              IPCBridgeProvider[string, iApplicationGetPathRequest]
	UpdateSystemInfo     IPCBridgeProvider[IBridgeResponse[struct{}], iApplicationUpdateSystemInfoRequest]
	GetZoomFactor        IPCBridgeProvider[float64, struct{}]
	SetZoomFactor        IPCBridgeProvider[float64, iApplicationSetZoomFactorRequest]
	GetCdpStatus         IPCBridgeProvider[IBridgeResponse[ICdpStatus], struct{}]
	UpdateCdpConfig      IPCBridgeProvider[IBridgeResponse[ICdpConfig], ICdpConfig]
	GetStartOnBootStatus IPCBridgeProvider[IBridgeResponse[IStartOnBootStatus], struct{}]
	SetStartOnBoot       IPCBridgeProvider[IBridgeResponse[IStartOnBootStatus], struct {
		Enabled bool `json:"enabled"`
	}]
	LogStream            IPCBridgeEmitter[iApplicationLogStreamEvent]
	DevToolsStateChanged IPCBridgeEmitter[iApplicationDevToolsStateChangedEvent]
}

type UpdateNamespace struct {
	Open             IPCBridgeEmitter[iUpdateOpenEvent]
	Check            IPCBridgeProvider[IBridgeResponse[UpdateCheckResult], UpdateCheckRequest]
	Download         IPCBridgeProvider[IBridgeResponse[UpdateDownloadResult], UpdateDownloadRequest]
	DownloadProgress IPCBridgeEmitter[UpdateDownloadProgressEvent]
}

type AutoUpdateNamespace struct {
	Check          IPCBridgeProvider[IBridgeResponse[iAutoUpdateCheckData], iAutoUpdateCheckRequest]
	Download       IPCBridgeProvider[IBridgeResponse[struct{}], struct{}]
	QuitAndInstall IPCBridgeProvider[struct{}, struct{}]
	Status         IPCBridgeEmitter[AutoUpdateStatus]
}

type StarOfficeNamespace struct {
	DetectURL IPCBridgeProvider[IBridgeResponse[iStarOfficeDetectURLData], iStarOfficeDetectURLRequest]
}

type DialogNamespace struct {
	ShowOpen IPCBridgeProvider[[]string, iDialogShowOpenRequest]
}

type FSNamespace struct {
	GetFilesByDir IPCBridgeProvider[[]IDirOrFile, struct {
		Dir  string `json:"dir"`
		Root string `json:"root"`
	}]
	GetImageBase64 IPCBridgeProvider[string, struct {
		Path string `json:"path"`
	}]
	FetchRemoteImage IPCBridgeProvider[string, struct {
		URL string `json:"url"`
	}]
	ReadFile IPCBridgeProvider[string, struct {
		Path string `json:"path"`
	}]
	ReadFileBuffer IPCBridgeProvider[[]byte, struct {
		Path string `json:"path"`
	}]
	CreateTempFile IPCBridgeProvider[string, struct {
		FileName string `json:"fileName"`
	}]
	WriteFile IPCBridgeProvider[bool, struct {
		Path string `json:"path"`
		Data any    `json:"data"`
	}]
	CreateZip IPCBridgeProvider[bool, iFSCreateZipRequest]
	CancelZip IPCBridgeProvider[bool, struct {
		RequestID string `json:"requestId"`
	}]
	GetFileMetadata IPCBridgeProvider[IFileMetadata, struct {
		Path string `json:"path"`
	}]
	CopyFilesToWorkspace IPCBridgeProvider[IBridgeResponse[iFSCopyFilesToWorkspaceResult], iFSCopyFilesToWorkspaceRequest]
	RemoveEntry          IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		Path string `json:"path"`
	}]
	RenameEntry IPCBridgeProvider[IBridgeResponse[iFSRenameEntryResult], struct {
		Path    string `json:"path"`
		NewName string `json:"newName"`
	}]
	ReadBuiltinRule IPCBridgeProvider[string, struct {
		FileName string `json:"fileName"`
	}]
	ReadBuiltinSkill IPCBridgeProvider[string, struct {
		FileName string `json:"fileName"`
	}]
	ReadAssistantRule IPCBridgeProvider[string, struct {
		AssistantID string  `json:"assistantId"`
		Locale      *string `json:"locale,omitempty"`
	}]
	WriteAssistantRule IPCBridgeProvider[bool, struct {
		AssistantID string  `json:"assistantId"`
		Content     string  `json:"content"`
		Locale      *string `json:"locale,omitempty"`
	}]
	DeleteAssistantRule IPCBridgeProvider[bool, struct {
		AssistantID string `json:"assistantId"`
	}]
	ReadAssistantSkill IPCBridgeProvider[string, struct {
		AssistantID string  `json:"assistantId"`
		Locale      *string `json:"locale,omitempty"`
	}]
	WriteAssistantSkill IPCBridgeProvider[bool, struct {
		AssistantID string  `json:"assistantId"`
		Content     string  `json:"content"`
		Locale      *string `json:"locale,omitempty"`
	}]
	DeleteAssistantSkill IPCBridgeProvider[bool, struct {
		AssistantID string `json:"assistantId"`
	}]
	ListAvailableSkills IPCBridgeProvider[[]iFSAvailableSkill, struct{}]
	ReadSkillInfo       IPCBridgeProvider[IBridgeResponse[iFSSkillInfo], struct {
		SkillPath string `json:"skillPath"`
	}]
	ImportSkill IPCBridgeProvider[IBridgeResponse[iFSImportSkillResult], struct {
		SkillPath string `json:"skillPath"`
	}]
	ScanForSkills IPCBridgeProvider[IBridgeResponse[[]iFSScannedSkill], struct {
		FolderPath string `json:"folderPath"`
	}]
	DetectCommonSkillPaths       IPCBridgeProvider[IBridgeResponse[[]iFSNamedPath], struct{}]
	DetectAndCountExternalSkills IPCBridgeProvider[IBridgeResponse[[]iFSExternalSkillSource], struct{}]
	ImportSkillWithSymlink       IPCBridgeProvider[IBridgeResponse[iFSImportSkillResult], struct {
		SkillPath string `json:"skillPath"`
	}]
	DeleteSkill IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		SkillName string `json:"skillName"`
	}]
	GetSkillPaths          IPCBridgeProvider[iFSSkillPaths, struct{}]
	ExportSkillWithSymlink IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		SkillPath string `json:"skillPath"`
		TargetDir string `json:"targetDir"`
	}]
	GetCustomExternalPaths IPCBridgeProvider[[]iFSNamedPath, struct{}]
	AddCustomExternalPath  IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}]
	RemoveCustomExternalPath IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		Path string `json:"path"`
	}]
	EnableSkillsMarket  IPCBridgeProvider[IBridgeResponse[struct{}], struct{}]
	DisableSkillsMarket IPCBridgeProvider[IBridgeResponse[struct{}], struct{}]
}

type SpeechToTextNamespace struct {
	Transcribe IPCBridgeProvider[SpeechToTextResult, SpeechToTextRequest]
}

type FileWatchNamespace struct {
	StartWatch IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		FilePath string `json:"filePath"`
	}]
	StopWatch IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		FilePath string `json:"filePath"`
	}]
	StopAllWatches IPCBridgeProvider[IBridgeResponse[struct{}], struct{}]
	FileChanged    IPCBridgeEmitter[iFileWatchChangedEvent]
}

type WorkspaceOfficeWatchNamespace struct {
	Start IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		Workspace string `json:"workspace"`
	}]
	Stop IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		Workspace string `json:"workspace"`
	}]
	FileAdded IPCBridgeEmitter[iWorkspaceOfficeFileAddedEvent]
}

type FileStreamNamespace struct {
	ContentUpdate IPCBridgeEmitter[iFileStreamContentUpdateEvent]
}

type FileSnapshotNamespace struct {
	Init IPCBridgeProvider[SnapshotInfo, struct {
		Workspace string `json:"workspace"`
	}]
	Compare IPCBridgeProvider[CompareResult, struct {
		Workspace string `json:"workspace"`
	}]
	GetBaselineContent IPCBridgeProvider[*string, struct {
		Workspace string `json:"workspace"`
		FilePath  string `json:"filePath"`
	}]
	GetInfo IPCBridgeProvider[SnapshotInfo, struct {
		Workspace string `json:"workspace"`
	}]
	Dispose IPCBridgeProvider[struct{}, struct {
		Workspace string `json:"workspace"`
	}]
	StageFile IPCBridgeProvider[struct{}, struct {
		Workspace string `json:"workspace"`
		FilePath  string `json:"filePath"`
	}]
	StageAll IPCBridgeProvider[struct{}, struct {
		Workspace string `json:"workspace"`
	}]
	UnstageFile IPCBridgeProvider[struct{}, struct {
		Workspace string `json:"workspace"`
		FilePath  string `json:"filePath"`
	}]
	UnstageAll IPCBridgeProvider[struct{}, struct {
		Workspace string `json:"workspace"`
	}]
	DiscardFile IPCBridgeProvider[struct{}, struct {
		Workspace string              `json:"workspace"`
		FilePath  string              `json:"filePath"`
		Operation FileChangeOperation `json:"operation"`
	}]
	ResetFile IPCBridgeProvider[struct{}, struct {
		Workspace string              `json:"workspace"`
		FilePath  string              `json:"filePath"`
		Operation FileChangeOperation `json:"operation"`
	}]
	GetBranches IPCBridgeProvider[[]string, struct {
		Workspace string `json:"workspace"`
	}]
}

type GoogleAuthNamespace struct {
	Login IPCBridgeProvider[IBridgeResponse[iGoogleAuthStatusData], struct {
		Proxy *string `json:"proxy,omitempty"`
	}]
	Logout IPCBridgeProvider[struct{}, struct{}]
	Status IPCBridgeProvider[IBridgeResponse[iGoogleAuthStatusData], struct {
		Proxy *string `json:"proxy,omitempty"`
	}]
}

type GeminiNamespace struct {
	SubscriptionStatus IPCBridgeProvider[IBridgeResponse[iGeminiSubscriptionStatusData], struct {
		Proxy *string `json:"proxy,omitempty"`
	}]
}

type BedrockNamespace struct {
	TestConnection IPCBridgeProvider[IBridgeResponse[iBedrockTestConnectionData], iBedrockTestConnectionRequest]
}

type ModeNamespace struct {
	FetchModelList  IPCBridgeProvider[IBridgeResponse[iModeFetchModelListData], iModeFetchModelListRequest]
	SaveModelConfig IPCBridgeProvider[IBridgeResponse[struct{}], []IProvider]
	GetModelConfig  IPCBridgeProvider[[]IProvider, struct{}]
	DetectProtocol  IPCBridgeProvider[IBridgeResponse[ProtocolDetectionResponse], ProtocolDetectionRequest]
}

type AcpConversationNamespace struct {
	SendMessage    IPCBridgeProvider[IBridgeResponse[struct{}], iSendMessageParams]
	ResponseStream IPCBridgeEmitter[IResponseMessage]
	DetectCLIPath  IPCBridgeProvider[IBridgeResponse[struct {
		Path *string `json:"path,omitempty"`
	}], struct {
		Backend AcpBackend `json:"backend"`
	}]
	GetAvailableAgents  IPCBridgeProvider[IBridgeResponse[[]iAcpAvailableAgent], struct{}]
	CheckEnv            IPCBridgeProvider[iAcpCheckEnvResponse, struct{}]
	RefreshCustomAgents IPCBridgeProvider[IBridgeResponse[struct{}], struct{}]
	TestCustomAgent     IPCBridgeProvider[IBridgeResponse[iAcpTestCustomAgentData], iAcpTestCustomAgentRequest]
	CheckAgentHealth    IPCBridgeProvider[IBridgeResponse[iAcpCheckAgentHealthData], struct {
		Backend AcpBackend `json:"backend"`
	}]
	SetMode IPCBridgeProvider[IBridgeResponse[struct {
		Mode string `json:"mode"`
	}], iAcpSetModeRequest]
	GetMode IPCBridgeProvider[IBridgeResponse[iAcpGetModeData], struct {
		ConversationID string `json:"conversationId"`
	}]
	GetModelInfo IPCBridgeProvider[IBridgeResponse[iAcpModelInfoData], struct {
		ConversationID string `json:"conversationId"`
	}]
	ProbeModelInfo   IPCBridgeProvider[IBridgeResponse[iAcpModelInfoData], iAcpProbeModelInfoRequest]
	SetModel         IPCBridgeProvider[IBridgeResponse[iAcpModelInfoData], iAcpSetModelRequest]
	GetConfigOptions IPCBridgeProvider[IBridgeResponse[iAcpGetConfigOptionsData], struct {
		ConversationID string `json:"conversationId"`
	}]
	SetConfigOption IPCBridgeProvider[IBridgeResponse[iAcpGetConfigOptionsData], iAcpSetConfigOptionRequest]
}

type McpServiceNamespace struct {
	GetAgentMcpConfigs      IPCBridgeProvider[IBridgeResponse[[]iMcpAgentConfigGroup], []iAgentDescriptor]
	TestMcpConnection       IPCBridgeProvider[IBridgeResponse[iMcpTestConnectionResult], IMcpServer]
	SyncMcpToAgents         IPCBridgeProvider[IBridgeResponse[iMcpSyncResult], iMcpSyncToAgentsRequest]
	RemoveMcpFromAgents     IPCBridgeProvider[IBridgeResponse[iMcpSyncResult], iMcpRemoveFromAgentsRequest]
	CheckOAuthStatus        IPCBridgeProvider[IBridgeResponse[iMcpOAuthStatusResult], IMcpServer]
	LoginMcpOAuth           IPCBridgeProvider[IBridgeResponse[iMcpOAuthLoginResult], iMcpOAuthLoginRequest]
	LogoutMcpOAuth          IPCBridgeProvider[IBridgeResponse[struct{}], string]
	GetAuthenticatedServers IPCBridgeProvider[IBridgeResponse[[]string], struct{}]
}

type CodexConversationNamespace struct {
	SendMessage    IPCBridgeProvider[IBridgeResponse[struct{}], iSendMessageParams]
	ResponseStream IPCBridgeEmitter[IResponseMessage]
}

type OpenclawConversationNamespace struct {
	SendMessage    IPCBridgeProvider[IBridgeResponse[struct{}], iSendMessageParams]
	ResponseStream IPCBridgeEmitter[IResponseMessage]
	GetRuntime     IPCBridgeProvider[IBridgeResponse[iOpenclawRuntimeResponse], iOpenclawRuntimeRequest]
}

type RemoteAgentNamespace struct {
	List IPCBridgeProvider[[]RemoteAgentConfig, struct{}]
	Get  IPCBridgeProvider[*RemoteAgentConfig, struct {
		ID string `json:"id"`
	}]
	Create IPCBridgeProvider[RemoteAgentConfig, RemoteAgentInput]
	Update IPCBridgeProvider[bool, struct {
		ID      string         `json:"id"`
		Updates map[string]any `json:"updates"`
	}]
	Delete IPCBridgeProvider[bool, struct {
		ID string `json:"id"`
	}]
	TestConnection IPCBridgeProvider[iRemoteAgentTestConnectionResult, iRemoteAgentTestConnectionRequest]
	Handshake      IPCBridgeProvider[iRemoteAgentHandshakeResult, struct {
		ID string `json:"id"`
	}]
}

type DatabaseNamespace struct {
	GetConversationMessages IPCBridgeProvider[[]TMessage, struct {
		ConversationID string `json:"conversation_id"`
		Page           *int   `json:"page,omitempty"`
		PageSize       *int   `json:"pageSize,omitempty"`
	}]
	GetUserConversations IPCBridgeProvider[[]TChatConversation, struct {
		Page     *int `json:"page,omitempty"`
		PageSize *int `json:"pageSize,omitempty"`
	}]
	SearchConversationMessages IPCBridgeProvider[IMessageSearchResponse, struct {
		Keyword  string `json:"keyword"`
		Page     *int   `json:"page,omitempty"`
		PageSize *int   `json:"pageSize,omitempty"`
	}]
}

type PreviewHistoryNamespace struct {
	List IPCBridgeProvider[[]PreviewSnapshotInfo, struct {
		Target PreviewHistoryTarget `json:"target"`
	}]
	Save IPCBridgeProvider[PreviewSnapshotInfo, struct {
		Target  PreviewHistoryTarget `json:"target"`
		Content string               `json:"content"`
	}]
	GetContent IPCBridgeProvider[*iPreviewContentResult, struct {
		Target     PreviewHistoryTarget `json:"target"`
		SnapshotID string               `json:"snapshotId"`
	}]
}

type PreviewNamespace struct {
	Open IPCBridgeEmitter[iPreviewOpenPayload]
}

type DocumentNamespace struct {
	Convert IPCBridgeProvider[DocumentConversionResponse, DocumentConversionRequest]
}

type PptPreviewNamespace struct {
	Start IPCBridgeProvider[iPreviewStartResponse, struct {
		FilePath string `json:"filePath"`
	}]
	Stop IPCBridgeProvider[struct{}, struct {
		FilePath string `json:"filePath"`
	}]
	Status IPCBridgeEmitter[iPreviewStatusEvent]
}

type WordPreviewNamespace struct {
	Start IPCBridgeProvider[iPreviewStartResponse, struct {
		FilePath string `json:"filePath"`
	}]
	Stop IPCBridgeProvider[struct{}, struct {
		FilePath string `json:"filePath"`
	}]
	Status IPCBridgeEmitter[iPreviewStatusEvent]
}

type ExcelPreviewNamespace struct {
	Start IPCBridgeProvider[iPreviewStartResponse, struct {
		FilePath string `json:"filePath"`
	}]
	Stop IPCBridgeProvider[struct{}, struct {
		FilePath string `json:"filePath"`
	}]
	Status IPCBridgeEmitter[iPreviewStatusEvent]
}

type DeepLinkNamespace struct {
	Received IPCBridgeEmitter[iDeepLinkReceivedEvent]
}

type WindowControlsNamespace struct {
	Minimize         IPCBridgeProvider[struct{}, struct{}]
	Maximize         IPCBridgeProvider[struct{}, struct{}]
	Unmaximize       IPCBridgeProvider[struct{}, struct{}]
	Close            IPCBridgeProvider[struct{}, struct{}]
	IsMaximized      IPCBridgeProvider[bool, struct{}]
	MaximizedChanged IPCBridgeEmitter[iWindowControlsMaximizedChangedEvent]
}

type SystemSettingsNamespace struct {
	GetCloseToTray IPCBridgeProvider[bool, struct{}]
	SetCloseToTray IPCBridgeProvider[struct{}, struct {
		Enabled bool `json:"enabled"`
	}]
	GetNotificationEnabled IPCBridgeProvider[bool, struct{}]
	SetNotificationEnabled IPCBridgeProvider[struct{}, struct {
		Enabled bool `json:"enabled"`
	}]
	GetCronNotificationEnabled IPCBridgeProvider[bool, struct{}]
	SetCronNotificationEnabled IPCBridgeProvider[struct{}, struct {
		Enabled bool `json:"enabled"`
	}]
	GetKeepAwake IPCBridgeProvider[bool, struct{}]
	SetKeepAwake IPCBridgeProvider[struct{}, struct {
		Enabled bool `json:"enabled"`
	}]
	ChangeLanguage IPCBridgeProvider[struct{}, struct {
		Language string `json:"language"`
	}]
	LanguageChanged IPCBridgeEmitter[struct {
		Language string `json:"language"`
	}]
	GetSaveUploadToWorkspace IPCBridgeProvider[bool, struct{}]
	SetSaveUploadToWorkspace IPCBridgeProvider[struct{}, struct {
		Enabled bool `json:"enabled"`
	}]
}

type NotificationNamespace struct {
	Show    IPCBridgeProvider[struct{}, INotificationOptions]
	Clicked IPCBridgeEmitter[iNotificationClickedEvent]
}

type TaskNamespace struct {
	StopAll         IPCBridgeProvider[iTaskCountResponse, struct{}]
	GetRunningCount IPCBridgeProvider[iTaskCountResponse, struct{}]
}

type WebUINamespace struct {
	GetStatus      IPCBridgeProvider[IBridgeResponse[IWebUIStatus], struct{}]
	Start          IPCBridgeProvider[IBridgeResponse[iWebUIStartData], iWebUIStartRequest]
	Stop           IPCBridgeProvider[IBridgeResponse[struct{}], struct{}]
	ChangePassword IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		NewPassword string `json:"newPassword"`
	}]
	ChangeUsername IPCBridgeProvider[IBridgeResponse[iWebUIChangeUsernameData], struct {
		NewUsername string `json:"newUsername"`
	}]
	ResetPassword IPCBridgeProvider[IBridgeResponse[struct {
		NewPassword string `json:"newPassword"`
	}], struct{}]
	GenerateQRToken     IPCBridgeProvider[IBridgeResponse[iWebUIGenerateQRTokenData], struct{}]
	VerifyQRToken       IPCBridgeProvider[IBridgeResponse[iWebUIVerifyQRTokenData], iWebUIVerifyQRTokenRequest]
	StatusChanged       IPCBridgeEmitter[iWebUIStatusChangedEvent]
	ResetPasswordResult IPCBridgeEmitter[iWebUIResetPasswordResultEvent]
}

type CronNamespace struct {
	ListJobs               IPCBridgeProvider[[]ICronJob, struct{}]
	ListJobsByConversation IPCBridgeProvider[[]ICronJob, struct {
		ConversationID string `json:"conversationId"`
	}]
	GetJob IPCBridgeProvider[*ICronJob, struct {
		JobID string `json:"jobId"`
	}]
	AddJob    IPCBridgeProvider[ICronJob, ICreateCronJobParams]
	UpdateJob IPCBridgeProvider[ICronJob, iCronUpdateJobRequest]
	RemoveJob IPCBridgeProvider[struct{}, struct {
		JobID string `json:"jobId"`
	}]
	RunNow IPCBridgeProvider[iCronRunNowResponse, struct {
		JobID string `json:"jobId"`
	}]
	SaveSkill IPCBridgeProvider[struct{}, iCronSaveSkillRequest]
	HasSkill  IPCBridgeProvider[bool, struct {
		JobID string `json:"jobId"`
	}]
	OnJobCreated  IPCBridgeEmitter[ICronJob]
	OnJobUpdated  IPCBridgeEmitter[ICronJob]
	OnJobRemoved  IPCBridgeEmitter[iCronJobRemovedEvent]
	OnJobExecuted IPCBridgeEmitter[iCronJobExecutedEvent]
}

type ExtensionsNamespace struct {
	GetThemes                IPCBridgeProvider[[]ICssTheme, struct{}]
	GetLoadedExtensions      IPCBridgeProvider[[]IExtensionInfo, struct{}]
	GetAssistants            IPCBridgeProvider[[]map[string]any, struct{}]
	GetAgents                IPCBridgeProvider[[]map[string]any, struct{}]
	GetAcpAdapters           IPCBridgeProvider[[]map[string]any, struct{}]
	GetMcpServers            IPCBridgeProvider[[]map[string]any, struct{}]
	GetSkills                IPCBridgeProvider[[]iExtensionsSkillInfo, struct{}]
	GetSettingsTabs          IPCBridgeProvider[[]IExtensionSettingsTab, struct{}]
	GetWebuiContributions    IPCBridgeProvider[[]IExtensionWebuiContribution, struct{}]
	GetAgentActivitySnapshot IPCBridgeProvider[IExtensionAgentActivitySnapshot, struct{}]
	GetExtI18nForLocale      IPCBridgeProvider[map[string]any, struct {
		Locale string `json:"locale"`
	}]
	EnableExtension IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		Name string `json:"name"`
	}]
	DisableExtension IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		Name   string  `json:"name"`
		Reason *string `json:"reason,omitempty"`
	}]
	GetPermissions IPCBridgeProvider[[]IExtensionPermissionSummary, struct {
		Name string `json:"name"`
	}]
	GetRiskLevel IPCBridgeProvider[string, struct {
		Name string `json:"name"`
	}]
	StateChanged IPCBridgeEmitter[iExtensionsStateChangedEvent]
}

type ChannelNamespace struct {
	GetPluginStatus IPCBridgeProvider[IBridgeResponse[[]IChannelPluginStatus], struct{}]
	EnablePlugin    IPCBridgeProvider[IBridgeResponse[struct{}], iChannelEnablePluginRequest]
	DisablePlugin   IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		PluginID string `json:"pluginId"`
	}]
	TestPlugin         IPCBridgeProvider[IBridgeResponse[iChannelTestPluginData], iChannelTestPluginRequest]
	GetPendingPairings IPCBridgeProvider[IBridgeResponse[[]IChannelPairingRequest], struct{}]
	ApprovePairing     IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		Code string `json:"code"`
	}]
	RejectPairing IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		Code string `json:"code"`
	}]
	GetAuthorizedUsers IPCBridgeProvider[IBridgeResponse[[]IChannelUser], struct{}]
	RevokeUser         IPCBridgeProvider[IBridgeResponse[struct{}], struct {
		UserID string `json:"userId"`
	}]
	GetActiveSessions   IPCBridgeProvider[IBridgeResponse[[]IChannelSession], struct{}]
	SyncChannelSettings IPCBridgeProvider[IBridgeResponse[struct{}], iChannelSyncSettingsRequest]
	PairingRequested    IPCBridgeEmitter[IChannelPairingRequest]
	PluginStatusChanged IPCBridgeEmitter[iChannelPluginStatusChangedEvent]
	UserAuthorized      IPCBridgeEmitter[IChannelUser]
}

type TeamNamespace struct {
	Create IPCBridgeProvider[commonTypes.Team, ICreateTeamParams]
	List   IPCBridgeProvider[[]commonTypes.Team, struct {
		UserID string `json:"userId"`
	}]
	Get IPCBridgeProvider[*commonTypes.Team, struct {
		ID string `json:"id"`
	}]
	Remove IPCBridgeProvider[struct{}, struct {
		ID string `json:"id"`
	}]
	AddAgent    IPCBridgeProvider[commonTypes.TeamAgent, IAddTeamAgentParams]
	RemoveAgent IPCBridgeProvider[struct{}, struct {
		TeamID string `json:"teamId"`
		SlotID string `json:"slotId"`
	}]
	SendMessage IPCBridgeProvider[struct{}, struct {
		TeamID  string `json:"teamId"`
		Content string `json:"content"`
	}]
	SendMessageToAgent IPCBridgeProvider[struct{}, struct {
		TeamID  string `json:"teamId"`
		SlotID  string `json:"slotId"`
		Content string `json:"content"`
	}]
	Stop IPCBridgeProvider[struct{}, struct {
		TeamID string `json:"teamId"`
	}]
	RenameAgent IPCBridgeProvider[struct{}, struct {
		TeamID  string `json:"teamId"`
		SlotID  string `json:"slotId"`
		NewName string `json:"newName"`
	}]
	MessageStream      IPCBridgeEmitter[commonTypes.TeamMessageEvent]
	AgentStatusChanged IPCBridgeEmitter[commonTypes.TeamAgentStatusEvent]
	AgentSpawned       IPCBridgeEmitter[commonTypes.TeamAgentSpawnedEvent]
	AgentRemoved       IPCBridgeEmitter[commonTypes.TeamAgentRemovedEvent]
	AgentRenamed       IPCBridgeEmitter[commonTypes.TeamAgentRenamedEvent]
}

var Shell = ShellNamespace{
	OpenFile:         buildProvider[struct{}, string]("open-file"),
	ShowItemInFolder: buildProvider[struct{}, string]("show-item-in-folder"),
	OpenExternal:     buildProvider[struct{}, string]("open-external"),
	CheckToolInstalled: buildProvider[bool, struct {
		Tool string `json:"tool"`
	}]("shell.check-tool-installed"),
	OpenFolderWith: buildProvider[struct{}, struct {
		FolderPath string `json:"folderPath"`
		Tool       string `json:"tool"`
	}]("shell.open-folder-with"),
}

var Conversation = ConversationNamespace{
	Create: buildProvider[TChatConversation, ICreateConversationParams]("create-conversation"),
	CreateWithConversation: buildProvider[TChatConversation, iCreateWithConversationRequest](
		"create-conversation-with-conversation",
	),
	Get: buildProvider[TChatConversation, struct {
		ID string `json:"id"`
	}]("get-conversation"),
	GetAssociateConversation: buildProvider[[]TChatConversation, struct {
		ConversationID string `json:"conversation_id"`
	}]("get-associated-conversation"),
	ListByCronJob: buildProvider[[]TChatConversation, struct {
		CronJobID string `json:"cronJobId"`
	}]("conversation.list-by-cron-job"),
	Remove: buildProvider[bool, struct {
		ID string `json:"id"`
	}]("remove-conversation"),
	Update: buildProvider[bool, iUpdateConversationRequest]("update-conversation"),
	Reset:  buildProvider[struct{}, iResetConversationParams]("reset-conversation"),
	Warmup: buildProvider[struct{}, struct {
		ConversationID string `json:"conversation_id"`
	}]("conversation.warmup"),
	Stop: buildProvider[IBridgeResponse[struct{}], struct {
		ConversationID string `json:"conversation_id"`
	}]("chat.stop.stream"),
	SendMessage: buildProvider[IBridgeResponse[struct{}], iSendMessageParams]("chat.send.message"),
	GetSlashCommands: buildProvider[IBridgeResponse[struct {
		Commands []SlashCommandItem `json:"commands"`
	}], struct {
		ConversationID string `json:"conversation_id"`
	}]("conversation.get-slash-commands"),
	AskSideQuestion: buildProvider[IBridgeResponse[ConversationSideQuestionResult], struct {
		ConversationID string `json:"conversation_id"`
		Question       string `json:"question"`
	}]("conversation.ask-side-question"),
	ConfirmMessage: buildProvider[IBridgeResponse[struct{}], IConfirmMessageParams]("conversation.confirm.message"),
	ResponseStream: buildEmitter[IResponseMessage]("chat.response.stream"),
	TurnCompleted:  buildEmitter[IConversationTurnCompletedEvent]("conversation.turn.completed"),
	ListChanged:    buildEmitter[IConversationListChangedEvent]("conversation.list-changed"),
	GetWorkspace: buildProvider[[]IDirOrFile, struct {
		ConversationID string  `json:"conversation_id"`
		Workspace      string  `json:"workspace"`
		Path           string  `json:"path"`
		Search         *string `json:"search,omitempty"`
	}]("conversation.get-workspace"),
	ResponseSearchWorkSpace: buildProvider[struct{}, struct {
		File  int         `json:"file"`
		Dir   int         `json:"dir"`
		Match *IDirOrFile `json:"match,omitempty"`
	}]("conversation.response.search.workspace"),
	ReloadContext: buildProvider[IBridgeResponse[struct{}], struct {
		ConversationID string `json:"conversation_id"`
	}]("conversation.reload-context"),
	Confirmation: ConversationConfirmationNamespace{
		Add:     buildEmitter[iConversationConfirmationEvent]("confirmation.add"),
		Update:  buildEmitter[iConversationConfirmationEvent]("confirmation.update"),
		Confirm: buildProvider[IBridgeResponse[struct{}], iConversationConfirmationConfirmRequest]("confirmation.confirm"),
		List:    buildProvider[[]IConfirmation[any], iConversationConfirmationListRequest]("confirmation.list"),
		Remove:  buildEmitter[iConversationConfirmationRemoveEvent]("confirmation.remove"),
	},
	Approval: ConversationApprovalNamespace{
		Check: buildProvider[bool, iConversationApprovalCheckRequest]("approval.check"),
	},
}

var GeminiConversation = GeminiConversationNamespace{
	SendMessage:    Conversation.SendMessage,
	ConfirmMessage: buildProvider[IBridgeResponse[struct{}], IConfirmMessageParams]("input.confirm.message"),
	ResponseStream: Conversation.ResponseStream,
}

var Application = ApplicationNamespace{
	Restart:          buildProvider[struct{}, struct{}]("restart-app"),
	OpenDevTools:     buildProvider[bool, struct{}]("open-dev-tools"),
	IsDevToolsOpened: buildProvider[bool, struct{}]("is-dev-tools-opened"),
	SystemInfo:       buildProvider[iApplicationSystemInfo, struct{}]("system.info"),
	GetPath:          buildProvider[string, iApplicationGetPathRequest]("app.get-path"),
	UpdateSystemInfo: buildProvider[IBridgeResponse[struct{}], iApplicationUpdateSystemInfoRequest]("system.update-info"),
	GetZoomFactor:    buildProvider[float64, struct{}]("app.get-zoom-factor"),
	SetZoomFactor:    buildProvider[float64, iApplicationSetZoomFactorRequest]("app.set-zoom-factor"),
	GetCdpStatus:     buildProvider[IBridgeResponse[ICdpStatus], struct{}]("app.get-cdp-status"),
	UpdateCdpConfig:  buildProvider[IBridgeResponse[ICdpConfig], ICdpConfig]("app.update-cdp-config"),
	GetStartOnBootStatus: buildProvider[IBridgeResponse[IStartOnBootStatus], struct{}](
		"app.get-start-on-boot-status",
	),
	SetStartOnBoot: buildProvider[IBridgeResponse[IStartOnBootStatus], struct {
		Enabled bool `json:"enabled"`
	}]("app.set-start-on-boot"),
	LogStream: buildEmitter[iApplicationLogStreamEvent]("app.log-stream"),
	DevToolsStateChanged: buildEmitter[iApplicationDevToolsStateChangedEvent](
		"app.devtools-state-changed",
	),
}

var Update = UpdateNamespace{
	Open:             buildEmitter[iUpdateOpenEvent]("update.open"),
	Check:            buildProvider[IBridgeResponse[UpdateCheckResult], UpdateCheckRequest]("update.check"),
	Download:         buildProvider[IBridgeResponse[UpdateDownloadResult], UpdateDownloadRequest]("update.download"),
	DownloadProgress: buildEmitter[UpdateDownloadProgressEvent]("update.download.progress"),
}

var AutoUpdate = AutoUpdateNamespace{
	Check:          buildProvider[IBridgeResponse[iAutoUpdateCheckData], iAutoUpdateCheckRequest]("auto-update.check"),
	Download:       buildProvider[IBridgeResponse[struct{}], struct{}]("auto-update.download"),
	QuitAndInstall: buildProvider[struct{}, struct{}]("auto-update.quit-and-install"),
	Status:         buildEmitter[AutoUpdateStatus]("auto-update.status"),
}

var StarOffice = StarOfficeNamespace{
	DetectURL: buildProvider[IBridgeResponse[iStarOfficeDetectURLData], iStarOfficeDetectURLRequest](
		"star-office.detect-url",
	),
}

var Dialog = DialogNamespace{
	ShowOpen: buildProvider[[]string, iDialogShowOpenRequest]("show-open"),
}

var FS = FSNamespace{
	GetFilesByDir: buildProvider[[]IDirOrFile, struct {
		Dir  string `json:"dir"`
		Root string `json:"root"`
	}]("get-file-by-dir"),
	GetImageBase64: buildProvider[string, struct {
		Path string `json:"path"`
	}]("get-image-base64"),
	FetchRemoteImage: buildProvider[string, struct {
		URL string `json:"url"`
	}]("fetch-remote-image"),
	ReadFile: buildProvider[string, struct {
		Path string `json:"path"`
	}]("read-file"),
	ReadFileBuffer: buildProvider[[]byte, struct {
		Path string `json:"path"`
	}]("read-file-buffer"),
	CreateTempFile: buildProvider[string, struct {
		FileName string `json:"fileName"`
	}]("create-temp-file"),
	WriteFile: buildProvider[bool, struct {
		Path string `json:"path"`
		Data any    `json:"data"`
	}]("write-file"),
	CreateZip: buildProvider[bool, iFSCreateZipRequest]("create-zip-file"),
	CancelZip: buildProvider[bool, struct {
		RequestID string `json:"requestId"`
	}]("cancel-zip-file"),
	GetFileMetadata: buildProvider[IFileMetadata, struct {
		Path string `json:"path"`
	}]("get-file-metadata"),
	CopyFilesToWorkspace: buildProvider[IBridgeResponse[iFSCopyFilesToWorkspaceResult], iFSCopyFilesToWorkspaceRequest](
		"copy-files-to-workspace",
	),
	RemoveEntry: buildProvider[IBridgeResponse[struct{}], struct {
		Path string `json:"path"`
	}]("remove-entry"),
	RenameEntry: buildProvider[IBridgeResponse[iFSRenameEntryResult], struct {
		Path    string `json:"path"`
		NewName string `json:"newName"`
	}]("rename-entry"),
	ReadBuiltinRule: buildProvider[string, struct {
		FileName string `json:"fileName"`
	}]("read-builtin-rule"),
	ReadBuiltinSkill: buildProvider[string, struct {
		FileName string `json:"fileName"`
	}]("read-builtin-skill"),
	ReadAssistantRule: buildProvider[string, struct {
		AssistantID string  `json:"assistantId"`
		Locale      *string `json:"locale,omitempty"`
	}]("read-assistant-rule"),
	WriteAssistantRule: buildProvider[bool, struct {
		AssistantID string  `json:"assistantId"`
		Content     string  `json:"content"`
		Locale      *string `json:"locale,omitempty"`
	}]("write-assistant-rule"),
	DeleteAssistantRule: buildProvider[bool, struct {
		AssistantID string `json:"assistantId"`
	}]("delete-assistant-rule"),
	ReadAssistantSkill: buildProvider[string, struct {
		AssistantID string  `json:"assistantId"`
		Locale      *string `json:"locale,omitempty"`
	}]("read-assistant-skill"),
	WriteAssistantSkill: buildProvider[bool, struct {
		AssistantID string  `json:"assistantId"`
		Content     string  `json:"content"`
		Locale      *string `json:"locale,omitempty"`
	}]("write-assistant-skill"),
	DeleteAssistantSkill: buildProvider[bool, struct {
		AssistantID string `json:"assistantId"`
	}]("delete-assistant-skill"),
	ListAvailableSkills: buildProvider[[]iFSAvailableSkill, struct{}]("list-available-skills"),
	ReadSkillInfo: buildProvider[IBridgeResponse[iFSSkillInfo], struct {
		SkillPath string `json:"skillPath"`
	}]("read-skill-info"),
	ImportSkill: buildProvider[IBridgeResponse[iFSImportSkillResult], struct {
		SkillPath string `json:"skillPath"`
	}]("import-skill"),
	ScanForSkills: buildProvider[IBridgeResponse[[]iFSScannedSkill], struct {
		FolderPath string `json:"folderPath"`
	}]("scan-for-skills"),
	DetectCommonSkillPaths: buildProvider[IBridgeResponse[[]iFSNamedPath], struct{}](
		"detect-common-skill-paths",
	),
	DetectAndCountExternalSkills: buildProvider[IBridgeResponse[[]iFSExternalSkillSource], struct{}](
		"detect-and-count-external-skills",
	),
	ImportSkillWithSymlink: buildProvider[IBridgeResponse[iFSImportSkillResult], struct {
		SkillPath string `json:"skillPath"`
	}]("import-skill-with-symlink"),
	DeleteSkill: buildProvider[IBridgeResponse[struct{}], struct {
		SkillName string `json:"skillName"`
	}]("delete-skill"),
	GetSkillPaths: buildProvider[iFSSkillPaths, struct{}]("get-skill-paths"),
	ExportSkillWithSymlink: buildProvider[IBridgeResponse[struct{}], struct {
		SkillPath string `json:"skillPath"`
		TargetDir string `json:"targetDir"`
	}]("export-skill-with-symlink"),
	GetCustomExternalPaths: buildProvider[[]iFSNamedPath, struct{}]("get-custom-external-paths"),
	AddCustomExternalPath: buildProvider[IBridgeResponse[struct{}], struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}]("add-custom-external-path"),
	RemoveCustomExternalPath: buildProvider[IBridgeResponse[struct{}], struct {
		Path string `json:"path"`
	}]("remove-custom-external-path"),
	EnableSkillsMarket:  buildProvider[IBridgeResponse[struct{}], struct{}]("enable-skills-market"),
	DisableSkillsMarket: buildProvider[IBridgeResponse[struct{}], struct{}]("disable-skills-market"),
}

var SpeechToText = SpeechToTextNamespace{
	Transcribe: buildProvider[SpeechToTextResult, SpeechToTextRequest]("speech-to-text.transcribe"),
}

var FileWatch = FileWatchNamespace{
	StartWatch: buildProvider[IBridgeResponse[struct{}], struct {
		FilePath string `json:"filePath"`
	}]("file-watch-start"),
	StopWatch: buildProvider[IBridgeResponse[struct{}], struct {
		FilePath string `json:"filePath"`
	}]("file-watch-stop"),
	StopAllWatches: buildProvider[IBridgeResponse[struct{}], struct{}]("file-watch-stop-all"),
	FileChanged:    buildEmitter[iFileWatchChangedEvent]("file-changed"),
}

var WorkspaceOfficeWatch = WorkspaceOfficeWatchNamespace{
	Start: buildProvider[IBridgeResponse[struct{}], struct {
		Workspace string `json:"workspace"`
	}]("workspace-office-watch-start"),
	Stop: buildProvider[IBridgeResponse[struct{}], struct {
		Workspace string `json:"workspace"`
	}]("workspace-office-watch-stop"),
	FileAdded: buildEmitter[iWorkspaceOfficeFileAddedEvent]("workspace-office-file-added"),
}

var FileStream = FileStreamNamespace{
	ContentUpdate: buildEmitter[iFileStreamContentUpdateEvent]("file-stream-content-update"),
}

var FileSnapshot = FileSnapshotNamespace{
	Init: buildProvider[SnapshotInfo, struct {
		Workspace string `json:"workspace"`
	}]("file-snapshot-init"),
	Compare: buildProvider[CompareResult, struct {
		Workspace string `json:"workspace"`
	}]("file-snapshot-compare"),
	GetBaselineContent: buildProvider[*string, struct {
		Workspace string `json:"workspace"`
		FilePath  string `json:"filePath"`
	}]("file-snapshot-baseline"),
	GetInfo: buildProvider[SnapshotInfo, struct {
		Workspace string `json:"workspace"`
	}]("file-snapshot-info"),
	Dispose: buildProvider[struct{}, struct {
		Workspace string `json:"workspace"`
	}]("file-snapshot-dispose"),
	StageFile: buildProvider[struct{}, struct {
		Workspace string `json:"workspace"`
		FilePath  string `json:"filePath"`
	}]("file-snapshot-stage-file"),
	StageAll: buildProvider[struct{}, struct {
		Workspace string `json:"workspace"`
	}]("file-snapshot-stage-all"),
	UnstageFile: buildProvider[struct{}, struct {
		Workspace string `json:"workspace"`
		FilePath  string `json:"filePath"`
	}]("file-snapshot-unstage-file"),
	UnstageAll: buildProvider[struct{}, struct {
		Workspace string `json:"workspace"`
	}]("file-snapshot-unstage-all"),
	DiscardFile: buildProvider[struct{}, struct {
		Workspace string              `json:"workspace"`
		FilePath  string              `json:"filePath"`
		Operation FileChangeOperation `json:"operation"`
	}]("file-snapshot-discard-file"),
	ResetFile: buildProvider[struct{}, struct {
		Workspace string              `json:"workspace"`
		FilePath  string              `json:"filePath"`
		Operation FileChangeOperation `json:"operation"`
	}]("file-snapshot-reset-file"),
	GetBranches: buildProvider[[]string, struct {
		Workspace string `json:"workspace"`
	}]("file-snapshot-get-branches"),
}

var GoogleAuth = GoogleAuthNamespace{
	Login: buildProvider[IBridgeResponse[iGoogleAuthStatusData], struct {
		Proxy *string `json:"proxy,omitempty"`
	}]("google.auth.login"),
	Logout: buildProvider[struct{}, struct{}]("google.auth.logout"),
	Status: buildProvider[IBridgeResponse[iGoogleAuthStatusData], struct {
		Proxy *string `json:"proxy,omitempty"`
	}]("google.auth.status"),
}

var Gemini = GeminiNamespace{
	SubscriptionStatus: buildProvider[IBridgeResponse[iGeminiSubscriptionStatusData], struct {
		Proxy *string `json:"proxy,omitempty"`
	}]("gemini.subscription-status"),
}

var Bedrock = BedrockNamespace{
	TestConnection: buildProvider[IBridgeResponse[iBedrockTestConnectionData], iBedrockTestConnectionRequest](
		"bedrock.test-connection",
	),
}

var Mode = ModeNamespace{
	FetchModelList: buildProvider[IBridgeResponse[iModeFetchModelListData], iModeFetchModelListRequest](
		"mode.get-model-list",
	),
	SaveModelConfig: buildProvider[IBridgeResponse[struct{}], []IProvider]("mode.save-model-config"),
	GetModelConfig:  buildProvider[[]IProvider, struct{}]("mode.get-model-config"),
	DetectProtocol: buildProvider[IBridgeResponse[ProtocolDetectionResponse], ProtocolDetectionRequest](
		"mode.detect-protocol",
	),
}

var AcpConversation = AcpConversationNamespace{
	SendMessage:    Conversation.SendMessage,
	ResponseStream: Conversation.ResponseStream,
	DetectCLIPath: buildProvider[IBridgeResponse[struct {
		Path *string `json:"path,omitempty"`
	}], struct {
		Backend AcpBackend `json:"backend"`
	}]("acp.detect-cli-path"),
	GetAvailableAgents: buildProvider[IBridgeResponse[[]iAcpAvailableAgent], struct{}](
		"acp.get-available-agents",
	),
	CheckEnv: buildProvider[iAcpCheckEnvResponse, struct{}]("acp.check.env"),
	RefreshCustomAgents: buildProvider[IBridgeResponse[struct{}], struct{}](
		"acp.refresh-custom-agents",
	),
	TestCustomAgent: buildProvider[IBridgeResponse[iAcpTestCustomAgentData], iAcpTestCustomAgentRequest](
		"acp.test-custom-agent",
	),
	CheckAgentHealth: buildProvider[IBridgeResponse[iAcpCheckAgentHealthData], struct {
		Backend AcpBackend `json:"backend"`
	}]("acp.check-agent-health"),
	SetMode: buildProvider[IBridgeResponse[struct {
		Mode string `json:"mode"`
	}], iAcpSetModeRequest]("acp.set-mode"),
	GetMode: buildProvider[IBridgeResponse[iAcpGetModeData], struct {
		ConversationID string `json:"conversationId"`
	}]("acp.get-mode"),
	GetModelInfo: buildProvider[IBridgeResponse[iAcpModelInfoData], struct {
		ConversationID string `json:"conversationId"`
	}]("acp.get-model-info"),
	ProbeModelInfo: buildProvider[IBridgeResponse[iAcpModelInfoData], iAcpProbeModelInfoRequest](
		"acp.probe-model-info",
	),
	SetModel: buildProvider[IBridgeResponse[iAcpModelInfoData], iAcpSetModelRequest]("acp.set-model"),
	GetConfigOptions: buildProvider[IBridgeResponse[iAcpGetConfigOptionsData], struct {
		ConversationID string `json:"conversationId"`
	}]("acp.get-config-options"),
	SetConfigOption: buildProvider[IBridgeResponse[iAcpGetConfigOptionsData], iAcpSetConfigOptionRequest](
		"acp.set-config-option",
	),
}

var McpService = McpServiceNamespace{
	GetAgentMcpConfigs: buildProvider[IBridgeResponse[[]iMcpAgentConfigGroup], []iAgentDescriptor](
		"mcp.get-agent-configs",
	),
	TestMcpConnection: buildProvider[IBridgeResponse[iMcpTestConnectionResult], IMcpServer](
		"mcp.test-connection",
	),
	SyncMcpToAgents: buildProvider[IBridgeResponse[iMcpSyncResult], iMcpSyncToAgentsRequest](
		"mcp.sync-to-agents",
	),
	RemoveMcpFromAgents: buildProvider[IBridgeResponse[iMcpSyncResult], iMcpRemoveFromAgentsRequest](
		"mcp.remove-from-agents",
	),
	CheckOAuthStatus: buildProvider[IBridgeResponse[iMcpOAuthStatusResult], IMcpServer](
		"mcp.check-oauth-status",
	),
	LoginMcpOAuth: buildProvider[IBridgeResponse[iMcpOAuthLoginResult], iMcpOAuthLoginRequest](
		"mcp.login-oauth",
	),
	LogoutMcpOAuth: buildProvider[IBridgeResponse[struct{}], string]("mcp.logout-oauth"),
	GetAuthenticatedServers: buildProvider[IBridgeResponse[[]string], struct{}](
		"mcp.get-authenticated-servers",
	),
}

var CodexConversation = CodexConversationNamespace{
	SendMessage:    Conversation.SendMessage,
	ResponseStream: Conversation.ResponseStream,
}

var OpenclawConversation = OpenclawConversationNamespace{
	SendMessage:    Conversation.SendMessage,
	ResponseStream: buildEmitter[IResponseMessage]("openclaw.response.stream"),
	GetRuntime: buildProvider[IBridgeResponse[iOpenclawRuntimeResponse], iOpenclawRuntimeRequest](
		"openclaw.get-runtime",
	),
}

var RemoteAgent = RemoteAgentNamespace{
	List: buildProvider[[]RemoteAgentConfig, struct{}]("remote-agent.list"),
	Get: buildProvider[*RemoteAgentConfig, struct {
		ID string `json:"id"`
	}]("remote-agent.get"),
	Create: buildProvider[RemoteAgentConfig, RemoteAgentInput]("remote-agent.create"),
	Update: buildProvider[bool, struct {
		ID      string         `json:"id"`
		Updates map[string]any `json:"updates"`
	}]("remote-agent.update"),
	Delete: buildProvider[bool, struct {
		ID string `json:"id"`
	}]("remote-agent.delete"),
	TestConnection: buildProvider[iRemoteAgentTestConnectionResult, iRemoteAgentTestConnectionRequest](
		"remote-agent.test-connection",
	),
	Handshake: buildProvider[iRemoteAgentHandshakeResult, struct {
		ID string `json:"id"`
	}]("remote-agent.handshake"),
}

var Database = DatabaseNamespace{
	GetConversationMessages: buildProvider[[]TMessage, struct {
		ConversationID string `json:"conversation_id"`
		Page           *int   `json:"page,omitempty"`
		PageSize       *int   `json:"pageSize,omitempty"`
	}]("database.get-conversation-messages"),
	GetUserConversations: buildProvider[[]TChatConversation, struct {
		Page     *int `json:"page,omitempty"`
		PageSize *int `json:"pageSize,omitempty"`
	}]("database.get-user-conversations"),
	SearchConversationMessages: buildProvider[IMessageSearchResponse, struct {
		Keyword  string `json:"keyword"`
		Page     *int   `json:"page,omitempty"`
		PageSize *int   `json:"pageSize,omitempty"`
	}]("database.search-conversation-messages"),
}

var PreviewHistory = PreviewHistoryNamespace{
	List: buildProvider[[]PreviewSnapshotInfo, struct {
		Target PreviewHistoryTarget `json:"target"`
	}]("preview-history.list"),
	Save: buildProvider[PreviewSnapshotInfo, struct {
		Target  PreviewHistoryTarget `json:"target"`
		Content string               `json:"content"`
	}]("preview-history.save"),
	GetContent: buildProvider[*iPreviewContentResult, struct {
		Target     PreviewHistoryTarget `json:"target"`
		SnapshotID string               `json:"snapshotId"`
	}]("preview-history.get-content"),
}

var Preview = PreviewNamespace{
	Open: buildEmitter[iPreviewOpenPayload]("preview.open"),
}

var Document = DocumentNamespace{
	Convert: buildProvider[DocumentConversionResponse, DocumentConversionRequest]("document.convert"),
}

var PptPreview = PptPreviewNamespace{
	Start: buildProvider[iPreviewStartResponse, struct {
		FilePath string `json:"filePath"`
	}]("ppt-preview.start"),
	Stop: buildProvider[struct{}, struct {
		FilePath string `json:"filePath"`
	}]("ppt-preview.stop"),
	Status: buildEmitter[iPreviewStatusEvent]("ppt-preview.status"),
}

var WordPreview = WordPreviewNamespace{
	Start: buildProvider[iPreviewStartResponse, struct {
		FilePath string `json:"filePath"`
	}]("word-preview.start"),
	Stop: buildProvider[struct{}, struct {
		FilePath string `json:"filePath"`
	}]("word-preview.stop"),
	Status: buildEmitter[iPreviewStatusEvent]("word-preview.status"),
}

var ExcelPreview = ExcelPreviewNamespace{
	Start: buildProvider[iPreviewStartResponse, struct {
		FilePath string `json:"filePath"`
	}]("excel-preview.start"),
	Stop: buildProvider[struct{}, struct {
		FilePath string `json:"filePath"`
	}]("excel-preview.stop"),
	Status: buildEmitter[iPreviewStatusEvent]("excel-preview.status"),
}

var DeepLink = DeepLinkNamespace{
	Received: buildEmitter[iDeepLinkReceivedEvent]("deep-link.received"),
}

var WindowControls = WindowControlsNamespace{
	Minimize:         buildProvider[struct{}, struct{}]("window-controls:minimize"),
	Maximize:         buildProvider[struct{}, struct{}]("window-controls:maximize"),
	Unmaximize:       buildProvider[struct{}, struct{}]("window-controls:unmaximize"),
	Close:            buildProvider[struct{}, struct{}]("window-controls:close"),
	IsMaximized:      buildProvider[bool, struct{}]("window-controls:is-maximized"),
	MaximizedChanged: buildEmitter[iWindowControlsMaximizedChangedEvent]("window-controls:maximized-changed"),
}

var SystemSettings = SystemSettingsNamespace{
	GetCloseToTray: buildProvider[bool, struct{}]("system-settings:get-close-to-tray"),
	SetCloseToTray: buildProvider[struct{}, struct {
		Enabled bool `json:"enabled"`
	}]("system-settings:set-close-to-tray"),
	GetNotificationEnabled: buildProvider[bool, struct{}]("system-settings:get-notification-enabled"),
	SetNotificationEnabled: buildProvider[struct{}, struct {
		Enabled bool `json:"enabled"`
	}]("system-settings:set-notification-enabled"),
	GetCronNotificationEnabled: buildProvider[bool, struct{}](
		"system-settings:get-cron-notification-enabled",
	),
	SetCronNotificationEnabled: buildProvider[struct{}, struct {
		Enabled bool `json:"enabled"`
	}]("system-settings:set-cron-notification-enabled"),
	GetKeepAwake: buildProvider[bool, struct{}]("system-settings:get-keep-awake"),
	SetKeepAwake: buildProvider[struct{}, struct {
		Enabled bool `json:"enabled"`
	}]("system-settings:set-keep-awake"),
	ChangeLanguage: buildProvider[struct{}, struct {
		Language string `json:"language"`
	}]("system-settings:change-language"),
	LanguageChanged: buildEmitter[struct {
		Language string `json:"language"`
	}]("system-settings:language-changed"),
	GetSaveUploadToWorkspace: buildProvider[bool, struct{}]("system-settings:get-save-upload-to-workspace"),
	SetSaveUploadToWorkspace: buildProvider[struct{}, struct {
		Enabled bool `json:"enabled"`
	}]("system-settings:set-save-upload-to-workspace"),
}

var Notification = NotificationNamespace{
	Show:    buildProvider[struct{}, INotificationOptions]("notification.show"),
	Clicked: buildEmitter[iNotificationClickedEvent]("notification.clicked"),
}

var Task = TaskNamespace{
	StopAll:         buildProvider[iTaskCountResponse, struct{}]("task.stop-all"),
	GetRunningCount: buildProvider[iTaskCountResponse, struct{}]("task.get-running-count"),
}

var WebUI = WebUINamespace{
	GetStatus: buildProvider[IBridgeResponse[IWebUIStatus], struct{}]("webui.get-status"),
	Start:     buildProvider[IBridgeResponse[iWebUIStartData], iWebUIStartRequest]("webui.start"),
	Stop:      buildProvider[IBridgeResponse[struct{}], struct{}]("webui.stop"),
	ChangePassword: buildProvider[IBridgeResponse[struct{}], struct {
		NewPassword string `json:"newPassword"`
	}]("webui.change-password"),
	ChangeUsername: buildProvider[IBridgeResponse[iWebUIChangeUsernameData], struct {
		NewUsername string `json:"newUsername"`
	}]("webui.change-username"),
	ResetPassword: buildProvider[IBridgeResponse[struct {
		NewPassword string `json:"newPassword"`
	}], struct{}]("webui.reset-password"),
	GenerateQRToken: buildProvider[IBridgeResponse[iWebUIGenerateQRTokenData], struct{}](
		"webui.generate-qr-token",
	),
	VerifyQRToken: buildProvider[IBridgeResponse[iWebUIVerifyQRTokenData], iWebUIVerifyQRTokenRequest](
		"webui.verify-qr-token",
	),
	StatusChanged: buildEmitter[iWebUIStatusChangedEvent]("webui.status-changed"),
	ResetPasswordResult: buildEmitter[iWebUIResetPasswordResultEvent](
		"webui.reset-password-result",
	),
}

var Cron = CronNamespace{
	ListJobs: buildProvider[[]ICronJob, struct{}]("cron.list-jobs"),
	ListJobsByConversation: buildProvider[[]ICronJob, struct {
		ConversationID string `json:"conversationId"`
	}]("cron.list-jobs-by-conversation"),
	GetJob: buildProvider[*ICronJob, struct {
		JobID string `json:"jobId"`
	}]("cron.get-job"),
	AddJob:    buildProvider[ICronJob, ICreateCronJobParams]("cron.add-job"),
	UpdateJob: buildProvider[ICronJob, iCronUpdateJobRequest]("cron.update-job"),
	RemoveJob: buildProvider[struct{}, struct {
		JobID string `json:"jobId"`
	}]("cron.remove-job"),
	RunNow: buildProvider[iCronRunNowResponse, struct {
		JobID string `json:"jobId"`
	}]("cron.run-now"),
	SaveSkill: buildProvider[struct{}, iCronSaveSkillRequest]("cron.save-skill"),
	HasSkill: buildProvider[bool, struct {
		JobID string `json:"jobId"`
	}]("cron.has-skill"),
	OnJobCreated:  buildEmitter[ICronJob]("cron.job-created"),
	OnJobUpdated:  buildEmitter[ICronJob]("cron.job-updated"),
	OnJobRemoved:  buildEmitter[iCronJobRemovedEvent]("cron.job-removed"),
	OnJobExecuted: buildEmitter[iCronJobExecutedEvent]("cron.job-executed"),
}

var Extensions = ExtensionsNamespace{
	GetThemes: buildProvider[[]ICssTheme, struct{}]("extensions.get-themes"),
	GetLoadedExtensions: buildProvider[[]IExtensionInfo, struct{}](
		"extensions.get-loaded-extensions",
	),
	GetAssistants:   buildProvider[[]map[string]any, struct{}]("extensions.get-assistants"),
	GetAgents:       buildProvider[[]map[string]any, struct{}]("extensions.get-agents"),
	GetAcpAdapters:  buildProvider[[]map[string]any, struct{}]("extensions.get-acp-adapters"),
	GetMcpServers:   buildProvider[[]map[string]any, struct{}]("extensions.get-mcp-servers"),
	GetSkills:       buildProvider[[]iExtensionsSkillInfo, struct{}]("extensions.get-skills"),
	GetSettingsTabs: buildProvider[[]IExtensionSettingsTab, struct{}]("extensions.get-settings-tabs"),
	GetWebuiContributions: buildProvider[[]IExtensionWebuiContribution, struct{}](
		"extensions.get-webui-contributions",
	),
	GetAgentActivitySnapshot: buildProvider[IExtensionAgentActivitySnapshot, struct{}](
		"extensions.get-agent-activity-snapshot",
	),
	GetExtI18nForLocale: buildProvider[map[string]any, struct {
		Locale string `json:"locale"`
	}]("extensions.get-ext-i18n-for-locale"),
	EnableExtension: buildProvider[IBridgeResponse[struct{}], struct {
		Name string `json:"name"`
	}]("extensions.enable"),
	DisableExtension: buildProvider[IBridgeResponse[struct{}], struct {
		Name   string  `json:"name"`
		Reason *string `json:"reason,omitempty"`
	}]("extensions.disable"),
	GetPermissions: buildProvider[[]IExtensionPermissionSummary, struct {
		Name string `json:"name"`
	}]("extensions.get-permissions"),
	GetRiskLevel: buildProvider[string, struct {
		Name string `json:"name"`
	}]("extensions.get-risk-level"),
	StateChanged: buildEmitter[iExtensionsStateChangedEvent]("extensions.state-changed"),
}

var Channel = ChannelNamespace{
	GetPluginStatus: buildProvider[IBridgeResponse[[]IChannelPluginStatus], struct{}](
		"channel.get-plugin-status",
	),
	EnablePlugin: buildProvider[IBridgeResponse[struct{}], iChannelEnablePluginRequest]("channel.enable-plugin"),
	DisablePlugin: buildProvider[IBridgeResponse[struct{}], struct {
		PluginID string `json:"pluginId"`
	}]("channel.disable-plugin"),
	TestPlugin: buildProvider[IBridgeResponse[iChannelTestPluginData], iChannelTestPluginRequest](
		"channel.test-plugin",
	),
	GetPendingPairings: buildProvider[IBridgeResponse[[]IChannelPairingRequest], struct{}](
		"channel.get-pending-pairings",
	),
	ApprovePairing: buildProvider[IBridgeResponse[struct{}], struct {
		Code string `json:"code"`
	}]("channel.approve-pairing"),
	RejectPairing: buildProvider[IBridgeResponse[struct{}], struct {
		Code string `json:"code"`
	}]("channel.reject-pairing"),
	GetAuthorizedUsers: buildProvider[IBridgeResponse[[]IChannelUser], struct{}](
		"channel.get-authorized-users",
	),
	RevokeUser: buildProvider[IBridgeResponse[struct{}], struct {
		UserID string `json:"userId"`
	}]("channel.revoke-user"),
	GetActiveSessions: buildProvider[IBridgeResponse[[]IChannelSession], struct{}](
		"channel.get-active-sessions",
	),
	SyncChannelSettings: buildProvider[IBridgeResponse[struct{}], iChannelSyncSettingsRequest](
		"channel.sync-channel-settings",
	),
	PairingRequested:    buildEmitter[IChannelPairingRequest]("channel.pairing-requested"),
	PluginStatusChanged: buildEmitter[iChannelPluginStatusChangedEvent]("channel.plugin-status-changed"),
	UserAuthorized:      buildEmitter[IChannelUser]("channel.user-authorized"),
}

var Team = TeamNamespace{
	Create: buildProvider[commonTypes.Team, ICreateTeamParams]("team.create"),
	List: buildProvider[[]commonTypes.Team, struct {
		UserID string `json:"userId"`
	}]("team.list"),
	Get: buildProvider[*commonTypes.Team, struct {
		ID string `json:"id"`
	}]("team.get"),
	Remove: buildProvider[struct{}, struct {
		ID string `json:"id"`
	}]("team.remove"),
	AddAgent: buildProvider[commonTypes.TeamAgent, IAddTeamAgentParams]("team.add-agent"),
	RemoveAgent: buildProvider[struct{}, struct {
		TeamID string `json:"teamId"`
		SlotID string `json:"slotId"`
	}]("team.remove-agent"),
	SendMessage: buildProvider[struct{}, struct {
		TeamID  string `json:"teamId"`
		Content string `json:"content"`
	}]("team.send-message"),
	SendMessageToAgent: buildProvider[struct{}, struct {
		TeamID  string `json:"teamId"`
		SlotID  string `json:"slotId"`
		Content string `json:"content"`
	}]("team.send-message-to-agent"),
	Stop: buildProvider[struct{}, struct {
		TeamID string `json:"teamId"`
	}]("team.stop"),
	RenameAgent: buildProvider[struct{}, struct {
		TeamID  string `json:"teamId"`
		SlotID  string `json:"slotId"`
		NewName string `json:"newName"`
	}]("team.rename-agent"),
	MessageStream:      buildEmitter[commonTypes.TeamMessageEvent]("team.message.stream"),
	AgentStatusChanged: buildEmitter[commonTypes.TeamAgentStatusEvent]("team.agent.status"),
	AgentSpawned:       buildEmitter[commonTypes.TeamAgentSpawnedEvent]("team.agent.spawned"),
	AgentRemoved:       buildEmitter[commonTypes.TeamAgentRemovedEvent]("team.agent.removed"),
	AgentRenamed:       buildEmitter[commonTypes.TeamAgentRenamedEvent]("team.agent.renamed"),
}
