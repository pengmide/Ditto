/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	commonadapter "ditto-golang/src/common/adapter"
	processtask "ditto-golang/src/process/task"
	processutils "ditto-golang/src/process/utils"
)

const conversationBridgeSlashCommandsTimeout = 30 * time.Second

var conversationBridgeValidConversationTypes = map[string]struct{}{
	"gemini":           {},
	"acp":              {},
	"codex":            {},
	"openclaw-gateway": {},
	"nanobot":          {},
	"remote":           {},
	"aionrs":           {},
}

type ConversationBridgeConversation = map[string]any

type ConversationBridgeDirOrFile = map[string]any

type ConversationBridgeSideQuestionResult struct {
	Status string  `json:"status"`
	Answer *string `json:"answer,omitempty"`
	Reason *string `json:"reason,omitempty"`
}

type ConversationBridgeResponse[T any] struct {
	Success bool    `json:"success"`
	Data    *T      `json:"data,omitempty"`
	Msg     *string `json:"msg,omitempty"`
}

type ConversationBridgeCreateParams struct {
	Type  string         `json:"type"`
	ID    *string        `json:"id,omitempty"`
	Name  *string        `json:"name,omitempty"`
	Model map[string]any `json:"model"`
	Extra map[string]any `json:"extra"`
	Raw   map[string]any `json:"-"`
}

type ConversationBridgeCreateWithConversationRequest struct {
	Conversation         ConversationBridgeConversation `json:"conversation"`
	SourceConversationID *string                        `json:"sourceConversationId,omitempty"`
	MigrateCron          *bool                          `json:"migrateCron,omitempty"`
}

type ConversationBridgeUpdateRequest struct {
	ID         string                         `json:"id"`
	Updates    ConversationBridgeConversation `json:"updates"`
	MergeExtra *bool                          `json:"mergeExtra,omitempty"`
}

type ConversationBridgeResetRequest struct {
	ID *string `json:"id,omitempty"`
}

type ConversationBridgeGetRequest struct {
	ID string `json:"id"`
}

type ConversationBridgeConversationIDRequest struct {
	ConversationID string `json:"conversation_id"`
}

type ConversationBridgeCronJobRequest struct {
	CronJobID string `json:"cronJobId"`
}

type ConversationBridgeWorkspaceRequest struct {
	ConversationID string  `json:"conversation_id,omitempty"`
	Workspace      string  `json:"workspace"`
	Path           string  `json:"path"`
	Search         *string `json:"search,omitempty"`
}

type ConversationBridgeAskSideQuestionRequest struct {
	ConversationID string `json:"conversation_id"`
	Question       string `json:"question"`
}

type ConversationBridgeSendMessageRequest struct {
	Input          string   `json:"input"`
	MsgID          string   `json:"msg_id"`
	ConversationID string   `json:"conversation_id"`
	Files          []string `json:"files,omitempty"`
	LoadingID      *string  `json:"loading_id,omitempty"`
	InjectSkills   []string `json:"injectSkills,omitempty"`
}

type ConversationBridgeConfirmationConfirmRequest struct {
	ConversationID string `json:"conversation_id"`
	MsgID          string `json:"msg_id"`
	Data           any    `json:"data"`
	CallID         string `json:"callId"`
}

type ConversationBridgeConfirmationListRequest struct {
	ConversationID string `json:"conversation_id"`
}

type ConversationBridgeApprovalCheckRequest struct {
	ConversationID string  `json:"conversation_id"`
	Action         string  `json:"action"`
	CommandType    *string `json:"commandType,omitempty"`
}

type ConversationBridgeListChangedEvent struct {
	ConversationID string  `json:"conversationId"`
	Action         string  `json:"action"`
	Source         *string `json:"source,omitempty"`
}

type ConversationBridgeSlashCommandsData struct {
	Commands []any `json:"commands"`
}

type ConversationBridgeOpenclawRuntimeRequest struct {
	ConversationID string `json:"conversation_id"`
}

type ConversationBridgeOpenclawRuntimeResponse struct {
	ConversationID string                                     `json:"conversationId"`
	Runtime        ConversationBridgeOpenclawRuntimeState     `json:"runtime"`
	Expected       *ConversationBridgeOpenclawExpectedRuntime `json:"expected,omitempty"`
}

type ConversationBridgeOpenclawRuntimeState struct {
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

type ConversationBridgeOpenclawExpectedRuntime struct {
	ExpectedWorkspace    *string `json:"expectedWorkspace,omitempty"`
	ExpectedBackend      *string `json:"expectedBackend,omitempty"`
	ExpectedAgentName    *string `json:"expectedAgentName,omitempty"`
	ExpectedCLIPath      *string `json:"expectedCliPath,omitempty"`
	ExpectedModel        *string `json:"expectedModel,omitempty"`
	ExpectedIdentityHash *string `json:"expectedIdentityHash,omitempty"`
	SwitchedAt           *int64  `json:"switchedAt,omitempty"`
}

type ConversationBridgeSearchResult struct {
	File  int                         `json:"file"`
	Dir   int                         `json:"dir"`
	Match ConversationBridgeDirOrFile `json:"match,omitempty"`
}

type ConversationBridgeSearchOptions struct {
	Text      string
	OnProcess func(result ConversationBridgeSearchResult)
}

type ConversationBridgeAbortControllerContract interface {
	IsAborted() bool
}

type ConversationBridgeReadDirectoryOptions struct {
	Root            *string
	FileService     any
	AbortController ConversationBridgeAbortControllerContract
	MaxDepth        *int
	Search          *ConversationBridgeSearchOptions
}

type ConversationBridgeFirstMessageConfig struct {
	EnabledSkills []string `json:"enabledSkills,omitempty"`
}

type conversationBridgeProviderRegistration[Request any, Response any] func(
	handler func(Request) (Response, error),
) error

type ConversationBridgeRuntime struct {
	RegisterOpenclawGetRuntimeProvider conversationBridgeProviderRegistration[
		ConversationBridgeOpenclawRuntimeRequest,
		ConversationBridgeResponse[ConversationBridgeOpenclawRuntimeResponse],
	]
	RegisterConversationCreateProvider conversationBridgeProviderRegistration[
		ConversationBridgeCreateParams,
		ConversationBridgeConversation,
	]
	RegisterConversationReloadContextProvider conversationBridgeProviderRegistration[
		ConversationBridgeConversationIDRequest,
		ConversationBridgeResponse[struct{}],
	]
	RegisterConversationGetAssociateProvider conversationBridgeProviderRegistration[
		ConversationBridgeConversationIDRequest,
		[]ConversationBridgeConversation,
	]
	RegisterConversationListByCronJobProvider conversationBridgeProviderRegistration[
		ConversationBridgeCronJobRequest,
		[]ConversationBridgeConversation,
	]
	RegisterConversationCreateWithConversationProvider conversationBridgeProviderRegistration[
		ConversationBridgeCreateWithConversationRequest,
		ConversationBridgeConversation,
	]
	RegisterConversationRemoveProvider conversationBridgeProviderRegistration[
		ConversationBridgeGetRequest,
		bool,
	]
	RegisterConversationUpdateProvider conversationBridgeProviderRegistration[
		ConversationBridgeUpdateRequest,
		bool,
	]
	RegisterConversationWarmupProvider conversationBridgeProviderRegistration[
		ConversationBridgeConversationIDRequest,
		struct{},
	]
	RegisterConversationResetProvider conversationBridgeProviderRegistration[
		ConversationBridgeResetRequest,
		struct{},
	]
	RegisterConversationGetProvider conversationBridgeProviderRegistration[
		ConversationBridgeGetRequest,
		ConversationBridgeConversation,
	]
	RegisterConversationGetWorkspaceProvider conversationBridgeProviderRegistration[
		ConversationBridgeWorkspaceRequest,
		[]ConversationBridgeDirOrFile,
	]
	RegisterConversationStopProvider conversationBridgeProviderRegistration[
		ConversationBridgeConversationIDRequest,
		ConversationBridgeResponse[struct{}],
	]
	RegisterConversationGetSlashCommandsProvider conversationBridgeProviderRegistration[
		ConversationBridgeConversationIDRequest,
		ConversationBridgeResponse[ConversationBridgeSlashCommandsData],
	]
	RegisterConversationAskSideQuestionProvider conversationBridgeProviderRegistration[
		ConversationBridgeAskSideQuestionRequest,
		ConversationBridgeResponse[ConversationBridgeSideQuestionResult],
	]
	RegisterConversationSendMessageProvider conversationBridgeProviderRegistration[
		ConversationBridgeSendMessageRequest,
		ConversationBridgeResponse[struct{}],
	]
	RegisterConversationConfirmationConfirmProvider conversationBridgeProviderRegistration[
		ConversationBridgeConfirmationConfirmRequest,
		ConversationBridgeResponse[struct{}],
	]
	RegisterConversationConfirmationListProvider conversationBridgeProviderRegistration[
		ConversationBridgeConfirmationListRequest,
		[]any,
	]
	RegisterConversationApprovalCheckProvider conversationBridgeProviderRegistration[
		ConversationBridgeApprovalCheckRequest,
		bool,
	]

	EmitConversationListChanged   func(payload ConversationBridgeListChangedEvent) error
	InvokeResponseSearchWorkspace func(payload ConversationBridgeSearchResult) error
	RefreshTrayMenu               func() error
	GetProcessChatHistory         func() ([]ConversationBridgeConversation, error)
	MigrateConversationToDatabase func(conversation ConversationBridgeConversation) error
	BuildGeminiFileService        func(workspace string) any
	ReadDirectoryRecursive        func(path string, options ConversationBridgeReadDirectoryOptions) (ConversationBridgeDirOrFile, error)
	CopyFilesToDirectory          func(dir string, files []string, skipCleanup bool, cacheDir *string) ([]string, error)
	PrepareFirstMessage           func(content string, config ConversationBridgeFirstMessageConfig) (string, error)
	GetSkillsDir                  func() string
	GetBuiltinSkillsCopyDir       func() string
	GetSystemCacheDir             func() string
	GetProcessConfigBool          func(key string) (bool, error)
	ComputeOpenClawIdentityHash   func(workspace *string) (*string, error)
	AwaitOpenclawBootstrap        func(task any) error
	AskSideQuestion               func(conversationService any, conversationID string, question string) (ConversationBridgeSideQuestionResult, error)
	CleanupChannelConversation    func(conversationID string) error
	GeminiApprovalAllApproved     func(task any, action string, commandType *string) (bool, error)
	AionrsApprovalAllApproved     func(task any, action string, commandType *string) (bool, error)
	SubscribeGeminiMessage        func(task any, handler func(messageType string)) (func(), error)
}

type conversationBridgeAbortController struct {
	mu      sync.RWMutex
	aborted bool
}

func (controller *conversationBridgeAbortController) Abort() {
	if controller == nil {
		return
	}

	controller.mu.Lock()
	controller.aborted = true
	controller.mu.Unlock()
}

func (controller *conversationBridgeAbortController) IsAborted() bool {
	if controller == nil {
		return false
	}

	controller.mu.RLock()
	defer controller.mu.RUnlock()

	return controller.aborted
}

type conversationBridgeDependencies struct {
	conversationService      any
	workerTaskManager        any
	buildLastAbortController func() *conversationBridgeAbortController
}

var (
	conversationBridgeRuntimeMu sync.RWMutex
	conversationBridgeRuntime   ConversationBridgeRuntime
)

func init() {
	RegisterConversationBridgeRuntime(conversationBridgeBuildDefaultRuntime())
	processutils.RegisterInitBridgeStandaloneConversationBridge(func(conversationService any, workerTaskManager any) {
		InitConversationBridge(conversationService, workerTaskManager)
	})
}

// RegisterConversationBridgeRuntime wires the runtime dependencies used by this file.
func RegisterConversationBridgeRuntime(runtime ConversationBridgeRuntime) {
	conversationBridgeRuntimeMu.Lock()
	conversationBridgeRuntime = runtime
	conversationBridgeRuntimeMu.Unlock()
}

func currentConversationBridgeRuntime() ConversationBridgeRuntime {
	conversationBridgeRuntimeMu.RLock()
	defer conversationBridgeRuntimeMu.RUnlock()

	return conversationBridgeRuntime
}

func conversationBridgeBuildDefaultRuntime() ConversationBridgeRuntime {
	return ConversationBridgeRuntime{
		RegisterOpenclawGetRuntimeProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeOpenclawRuntimeRequest,
			ConversationBridgeResponse[ConversationBridgeOpenclawRuntimeResponse],
		](
			commonadapter.OpenclawConversation.GetRuntime,
		),
		RegisterConversationCreateProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeCreateParams,
			ConversationBridgeConversation,
		](
			commonadapter.Conversation.Create,
		),
		RegisterConversationReloadContextProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeConversationIDRequest,
			ConversationBridgeResponse[struct{}],
		](
			commonadapter.Conversation.ReloadContext,
		),
		RegisterConversationGetAssociateProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeConversationIDRequest,
			[]ConversationBridgeConversation,
		](
			commonadapter.Conversation.GetAssociateConversation,
		),
		RegisterConversationListByCronJobProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeCronJobRequest,
			[]ConversationBridgeConversation,
		](
			commonadapter.Conversation.ListByCronJob,
		),
		RegisterConversationCreateWithConversationProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeCreateWithConversationRequest,
			ConversationBridgeConversation,
		](
			commonadapter.Conversation.CreateWithConversation,
		),
		RegisterConversationRemoveProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeGetRequest,
			bool,
		](
			commonadapter.Conversation.Remove,
		),
		RegisterConversationUpdateProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeUpdateRequest,
			bool,
		](
			commonadapter.Conversation.Update,
		),
		RegisterConversationWarmupProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeConversationIDRequest,
			struct{},
		](
			commonadapter.Conversation.Warmup,
		),
		RegisterConversationResetProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeResetRequest,
			struct{},
		](
			commonadapter.Conversation.Reset,
		),
		RegisterConversationGetProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeGetRequest,
			ConversationBridgeConversation,
		](
			commonadapter.Conversation.Get,
		),
		RegisterConversationGetWorkspaceProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeWorkspaceRequest,
			[]ConversationBridgeDirOrFile,
		](
			commonadapter.Conversation.GetWorkspace,
		),
		RegisterConversationStopProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeConversationIDRequest,
			ConversationBridgeResponse[struct{}],
		](
			commonadapter.Conversation.Stop,
		),
		RegisterConversationGetSlashCommandsProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeConversationIDRequest,
			ConversationBridgeResponse[ConversationBridgeSlashCommandsData],
		](
			commonadapter.Conversation.GetSlashCommands,
		),
		RegisterConversationAskSideQuestionProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeAskSideQuestionRequest,
			ConversationBridgeResponse[ConversationBridgeSideQuestionResult],
		](
			commonadapter.Conversation.AskSideQuestion,
		),
		RegisterConversationSendMessageProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeSendMessageRequest,
			ConversationBridgeResponse[struct{}],
		](
			commonadapter.Conversation.SendMessage,
		),
		RegisterConversationConfirmationConfirmProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeConfirmationConfirmRequest,
			ConversationBridgeResponse[struct{}],
		](
			commonadapter.Conversation.Confirmation.Confirm,
		),
		RegisterConversationConfirmationListProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeConfirmationListRequest,
			[]any,
		](
			commonadapter.Conversation.Confirmation.List,
		),
		RegisterConversationApprovalCheckProvider: conversationBridgeWrapAdapterProvider[
			ConversationBridgeApprovalCheckRequest,
			bool,
		](
			commonadapter.Conversation.Approval.Check,
		),
		EmitConversationListChanged: func(payload ConversationBridgeListChangedEvent) error {
			event, err := conversationBridgeConvertValue[commonadapter.IConversationListChangedEvent](payload)
			if err != nil {
				return err
			}

			return commonadapter.Conversation.ListChanged.Emit(event)
		},
		InvokeResponseSearchWorkspace: func(payload ConversationBridgeSearchResult) error {
			request, err := conversationBridgeConvertValue[struct {
				File  int                       `json:"file"`
				Dir   int                       `json:"dir"`
				Match *commonadapter.IDirOrFile `json:"match,omitempty"`
			}](payload)
			if err != nil {
				return err
			}

			_, err = commonadapter.Conversation.ResponseSearchWorkSpace.Invoke(request)
			return err
		},
		GetProcessChatHistory: func() ([]ConversationBridgeConversation, error) {
			history, err := processutils.ProcessChat.Get("chat.history")
			if err != nil {
				return nil, err
			}

			return conversationBridgeToConversationSlice(history), nil
		},
		ReadDirectoryRecursive: func(path string, options ConversationBridgeReadDirectoryOptions) (ConversationBridgeDirOrFile, error) {
			resolved, err := processutils.ReadDirectoryRecursive(path, &processutils.ReadDirectoryRecursiveOptions{
				Root:            options.Root,
				AbortController: options.AbortController,
				FileService:     conversationBridgeFileService(options.FileService),
				MaxDepth:        options.MaxDepth,
				Search:          conversationBridgeSearchOptions(options.Search),
			})
			if err != nil {
				return nil, err
			}

			return conversationBridgeConvertValue[ConversationBridgeDirOrFile](resolved)
		},
		CopyFilesToDirectory: func(dir string, files []string, skipCleanup bool, cacheDir *string) ([]string, error) {
			return processutils.CopyFilesToDirectory(dir, files, skipCleanup, cacheDir), nil
		},
		PrepareFirstMessage: func(content string, config ConversationBridgeFirstMessageConfig) (string, error) {
			return processtask.PrepareFirstMessage(content, processtask.FirstMessageConfig{
				EnabledSkills: append([]string(nil), config.EnabledSkills...),
			}), nil
		},
		GetSkillsDir:            processutils.GetSkillsDir,
		GetBuiltinSkillsCopyDir: processutils.GetBuiltinSkillsCopyDir,
		GetSystemCacheDir: func() string {
			return processutils.GetSystemDir().CacheDir
		},
		GetProcessConfigBool: func(key string) (bool, error) {
			value, err := processutils.ProcessConfig.Get(key)
			if err != nil {
				return false, err
			}

			return conversationBridgeConvertValue[bool](value)
		},
		ComputeOpenClawIdentityHash: func(workspace *string) (*string, error) {
			return processutils.ComputeOpenClawIdentityHash(workspace), nil
		},
	}
}

func conversationBridgeWrapAdapterProvider[BridgeRequest any, BridgeResponse any, AdapterRequest any, AdapterResponse any](
	provider commonadapter.IPCBridgeProvider[AdapterResponse, AdapterRequest],
) conversationBridgeProviderRegistration[BridgeRequest, BridgeResponse] {
	return func(handler func(BridgeRequest) (BridgeResponse, error)) error {
		provider.Provider(func(request AdapterRequest) (AdapterResponse, error) {
			var zero AdapterResponse

			bridgeRequest, err := conversationBridgeConvertValue[BridgeRequest](request)
			if err != nil {
				return zero, err
			}

			bridgeResponse, err := handler(bridgeRequest)
			if err != nil {
				return zero, err
			}

			return conversationBridgeConvertValue[AdapterResponse](bridgeResponse)
		})

		return nil
	}
}

func conversationBridgeConvertValue[Target any](value any) (Target, error) {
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

func conversationBridgeFileService(value any) processutils.ReadDirectoryRecursiveFileService {
	if value == nil {
		return nil
	}

	service, ok := value.(processutils.ReadDirectoryRecursiveFileService)
	if !ok {
		return nil
	}

	return service
}

func conversationBridgeSearchOptions(
	options *ConversationBridgeSearchOptions,
) *processutils.ReadDirectoryRecursiveSearchOptions {
	if options == nil {
		return nil
	}

	return &processutils.ReadDirectoryRecursiveSearchOptions{
		Text: options.Text,
		OnProcess: func(result processutils.ReadDirectoryRecursiveSearchResult) {
			if options.OnProcess == nil {
				return
			}

			payload := ConversationBridgeSearchResult{
				File: result.File,
				Dir:  result.Dir,
			}
			if converted, err := conversationBridgeConvertValue[ConversationBridgeDirOrFile](result.Match); err == nil {
				payload.Match = converted
			}
			options.OnProcess(payload)
		},
	}
}

// InitConversationBridge mirrors src/process/bridge/conversationBridge.ts
// initConversationBridge().
func InitConversationBridge(conversationService any, workerTaskManager any) {
	lastAbortController := &conversationBridgeAbortController{}
	buildLastAbortController := func() *conversationBridgeAbortController {
		lastAbortController.Abort()
		lastAbortController = &conversationBridgeAbortController{}
		return lastAbortController
	}

	deps := conversationBridgeDependencies{
		conversationService:      conversationService,
		workerTaskManager:        workerTaskManager,
		buildLastAbortController: buildLastAbortController,
	}

	if err := conversationBridgeRegisterProvider(
		"openclawConversation.getRuntime",
		currentConversationBridgeRuntime().RegisterOpenclawGetRuntimeProvider,
		func(request ConversationBridgeOpenclawRuntimeRequest) (ConversationBridgeResponse[ConversationBridgeOpenclawRuntimeResponse], error) {
			return conversationBridgeHandleOpenclawGetRuntime(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.create",
		currentConversationBridgeRuntime().RegisterConversationCreateProvider,
		func(request ConversationBridgeCreateParams) (ConversationBridgeConversation, error) {
			return conversationBridgeHandleCreate(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.reloadContext",
		currentConversationBridgeRuntime().RegisterConversationReloadContextProvider,
		func(request ConversationBridgeConversationIDRequest) (ConversationBridgeResponse[struct{}], error) {
			return conversationBridgeHandleReloadContext(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.getAssociateConversation",
		currentConversationBridgeRuntime().RegisterConversationGetAssociateProvider,
		func(request ConversationBridgeConversationIDRequest) ([]ConversationBridgeConversation, error) {
			return conversationBridgeHandleGetAssociateConversation(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.listByCronJob",
		currentConversationBridgeRuntime().RegisterConversationListByCronJobProvider,
		func(request ConversationBridgeCronJobRequest) ([]ConversationBridgeConversation, error) {
			return conversationBridgeHandleListByCronJob(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.createWithConversation",
		currentConversationBridgeRuntime().RegisterConversationCreateWithConversationProvider,
		func(request ConversationBridgeCreateWithConversationRequest) (ConversationBridgeConversation, error) {
			return conversationBridgeHandleCreateWithConversation(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.remove",
		currentConversationBridgeRuntime().RegisterConversationRemoveProvider,
		func(request ConversationBridgeGetRequest) (bool, error) {
			return conversationBridgeHandleRemove(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.update",
		currentConversationBridgeRuntime().RegisterConversationUpdateProvider,
		func(request ConversationBridgeUpdateRequest) (bool, error) {
			return conversationBridgeHandleUpdate(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.warmup",
		currentConversationBridgeRuntime().RegisterConversationWarmupProvider,
		func(request ConversationBridgeConversationIDRequest) (struct{}, error) {
			return conversationBridgeHandleWarmup(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.reset",
		currentConversationBridgeRuntime().RegisterConversationResetProvider,
		func(request ConversationBridgeResetRequest) (struct{}, error) {
			return conversationBridgeHandleReset(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.get",
		currentConversationBridgeRuntime().RegisterConversationGetProvider,
		func(request ConversationBridgeGetRequest) (ConversationBridgeConversation, error) {
			return conversationBridgeHandleGet(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.getWorkspace",
		currentConversationBridgeRuntime().RegisterConversationGetWorkspaceProvider,
		func(request ConversationBridgeWorkspaceRequest) ([]ConversationBridgeDirOrFile, error) {
			return conversationBridgeHandleGetWorkspace(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.stop",
		currentConversationBridgeRuntime().RegisterConversationStopProvider,
		func(request ConversationBridgeConversationIDRequest) (ConversationBridgeResponse[struct{}], error) {
			return conversationBridgeHandleStop(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.getSlashCommands",
		currentConversationBridgeRuntime().RegisterConversationGetSlashCommandsProvider,
		func(request ConversationBridgeConversationIDRequest) (ConversationBridgeResponse[ConversationBridgeSlashCommandsData], error) {
			return conversationBridgeHandleGetSlashCommands(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.askSideQuestion",
		currentConversationBridgeRuntime().RegisterConversationAskSideQuestionProvider,
		func(request ConversationBridgeAskSideQuestionRequest) (ConversationBridgeResponse[ConversationBridgeSideQuestionResult], error) {
			return conversationBridgeHandleAskSideQuestion(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.sendMessage",
		currentConversationBridgeRuntime().RegisterConversationSendMessageProvider,
		func(request ConversationBridgeSendMessageRequest) (ConversationBridgeResponse[struct{}], error) {
			return conversationBridgeHandleSendMessage(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.confirmation.confirm",
		currentConversationBridgeRuntime().RegisterConversationConfirmationConfirmProvider,
		func(request ConversationBridgeConfirmationConfirmRequest) (ConversationBridgeResponse[struct{}], error) {
			return conversationBridgeHandleConfirmationConfirm(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.confirmation.list",
		currentConversationBridgeRuntime().RegisterConversationConfirmationListProvider,
		func(request ConversationBridgeConfirmationListRequest) ([]any, error) {
			return conversationBridgeHandleConfirmationList(deps, request)
		},
	); err != nil {
		panic(err)
	}

	if err := conversationBridgeRegisterProvider(
		"conversation.approval.check",
		currentConversationBridgeRuntime().RegisterConversationApprovalCheckProvider,
		func(request ConversationBridgeApprovalCheckRequest) (bool, error) {
			return conversationBridgeHandleApprovalCheck(deps, request)
		},
	); err != nil {
		panic(err)
	}
}

func conversationBridgeHandleOpenclawGetRuntime(
	deps conversationBridgeDependencies,
	request ConversationBridgeOpenclawRuntimeRequest,
) (ConversationBridgeResponse[ConversationBridgeOpenclawRuntimeResponse], error) {
	conversation, err := conversationBridgeGetConversation(deps.conversationService, request.ConversationID)
	if err != nil {
		return conversationBridgeFailureResponse[ConversationBridgeOpenclawRuntimeResponse](conversationBridgeErrorText(err)), nil
	}

	if conversation == nil || conversationBridgeConversationType(conversation) != "openclaw-gateway" {
		return conversationBridgeFailureResponse[ConversationBridgeOpenclawRuntimeResponse]("OpenClaw conversation not found"), nil
	}

	taskValue, err := conversationBridgeGetOrBuildTask(deps.workerTaskManager, request.ConversationID)
	if err != nil {
		return conversationBridgeFailureResponse[ConversationBridgeOpenclawRuntimeResponse](conversationBridgeErrorText(err)), nil
	}

	if taskValue == nil || conversationBridgeTaskType(taskValue) != "openclaw-gateway" {
		return conversationBridgeFailureResponse[ConversationBridgeOpenclawRuntimeResponse]("OpenClaw runtime not available"), nil
	}

	if err := conversationBridgeAwaitOpenclawBootstrap(taskValue); err != nil {
		log.Printf("[conversationBridge] Failed to await OpenClaw bootstrap: %v", err)
	}

	diagnostics, err := conversationBridgeTaskDiagnostics(taskValue)
	if err != nil {
		return conversationBridgeFailureResponse[ConversationBridgeOpenclawRuntimeResponse](conversationBridgeErrorText(err)), nil
	}

	workspace := conversationBridgeStringPointerValue(
		conversationBridgeLookupStringPointer(diagnostics, "workspace"),
		conversationBridgeLookupStringPointer(conversation, "extra", "workspace"),
	)
	identityHash, err := conversationBridgeComputeOpenClawIdentityHash(workspace)
	if err != nil {
		return conversationBridgeFailureResponse[ConversationBridgeOpenclawRuntimeResponse](conversationBridgeErrorText(err)), nil
	}

	var backend = conversationBridgeStringPointerValue(
		conversationBridgeLookupStringPointer(diagnostics, "backend"),
		conversationBridgeLookupStringPointer(conversation, "extra", "backend"),
	)
	var agentName = conversationBridgeStringPointerValue(
		conversationBridgeLookupStringPointer(diagnostics, "agentName"),
		conversationBridgeLookupStringPointer(conversation, "extra", "agentName"),
	)
	var cliPath = conversationBridgeStringPointerValue(
		conversationBridgeLookupStringPointer(diagnostics, "cliPath"),
		conversationBridgeLookupStringPointer(conversation, "extra", "cliPath"),
		conversationBridgeLookupStringPointer(conversation, "extra", "gateway", "cliPath"),
	)

	model := conversationBridgeLookupStringPointer(conversation, "model", "useModel")
	isConnected := conversationBridgeLookupBoolPointer(diagnostics, "isConnected")
	hasActiveSession := conversationBridgeLookupBoolPointer(diagnostics, "hasActiveSession")
	sessionKey := conversationBridgeLookupStringPointer(diagnostics, "sessionKey")

	expected := conversationBridgeExpectedRuntime(
		conversationBridgeLookupMap(conversation, "extra", "runtimeValidation"),
	)

	return conversationBridgeSuccessResponse(
		ConversationBridgeOpenclawRuntimeResponse{
			ConversationID: request.ConversationID,
			Runtime: ConversationBridgeOpenclawRuntimeState{
				Workspace:        workspace,
				Backend:          backend,
				AgentName:        agentName,
				CLIPath:          cliPath,
				Model:            model,
				SessionKey:       sessionKey,
				IsConnected:      isConnected,
				HasActiveSession: hasActiveSession,
				IdentityHash:     identityHash,
			},
			Expected: expected,
		},
	), nil
}

func conversationBridgeHandleCreate(
	deps conversationBridgeDependencies,
	request ConversationBridgeCreateParams,
) (ConversationBridgeConversation, error) {
	if _, ok := conversationBridgeValidConversationTypes[request.Type]; !ok {
		log.Printf("[conversationBridge] Rejecting create request with invalid conversation type: %v", request.Type)
		return nil, nil
	}

	createParams := conversationBridgeCreateParamsPayload(request)

	if request.Type == "codex" {
		createParams["type"] = "acp"

		extra := conversationBridgeCloneMap(request.Extra)
		if extra == nil {
			extra = ConversationBridgeConversation{}
		}
		extra["backend"] = "codex"
		createParams["extra"] = extra
	}

	createParams["source"] = "aionui"

	conversation, err := conversationBridgeCreateConversation(deps.conversationService, createParams)
	if err != nil {
		log.Printf("[conversationBridge] Failed to create conversation: %v", err)
		return nil, err
	}

	conversationBridgeEmitConversationListChanged(
		conversationBridgeLookupString(conversation, "id"),
		"created",
		conversationBridgeConversationSource(conversation),
	)
	conversationBridgeRefreshTrayMenuSafely()

	return conversation, nil
}

func conversationBridgeCreateParamsPayload(request ConversationBridgeCreateParams) ConversationBridgeConversation {
	createParams := conversationBridgeCloneMap(request.Raw)
	if createParams == nil {
		createParams = ConversationBridgeConversation{}
	}

	if _, exists := createParams["type"]; !exists && request.Type != "" {
		createParams["type"] = request.Type
	}
	if _, exists := createParams["id"]; !exists && request.ID != nil && *request.ID != "" {
		createParams["id"] = *request.ID
	}
	if _, exists := createParams["name"]; !exists && request.Name != nil && *request.Name != "" {
		createParams["name"] = *request.Name
	}
	if _, exists := createParams["model"]; !exists && request.Model != nil {
		createParams["model"] = conversationBridgeCloneMap(request.Model)
	}
	if _, exists := createParams["extra"]; !exists && request.Extra != nil {
		createParams["extra"] = conversationBridgeCloneMap(request.Extra)
	}

	return createParams
}

func conversationBridgeHandleReloadContext(
	deps conversationBridgeDependencies,
	request ConversationBridgeConversationIDRequest,
) (ConversationBridgeResponse[struct{}], error) {
	taskValue, err := conversationBridgeGetOrBuildTask(deps.workerTaskManager, request.ConversationID)
	if err != nil {
		return conversationBridgeFailureResponse[struct{}](conversationBridgeErrorText(err)), nil
	}
	if taskValue == nil {
		return conversationBridgeFailureResponse[struct{}]("conversation not found"), nil
	}
	if conversationBridgeTaskType(taskValue) != "gemini" {
		return conversationBridgeFailureResponse[struct{}]("only supported for gemini"), nil
	}

	if err := conversationBridgeTaskReloadContext(taskValue); err != nil {
		return conversationBridgeFailureResponse[struct{}](conversationBridgeErrorText(err)), nil
	}

	return conversationBridgeSuccessResponse(struct{}{}), nil
}

func conversationBridgeHandleGetAssociateConversation(
	deps conversationBridgeDependencies,
	request ConversationBridgeConversationIDRequest,
) ([]ConversationBridgeConversation, error) {
	currentConversation, err := conversationBridgeGetConversation(deps.conversationService, request.ConversationID)
	if err != nil {
		log.Printf("[conversationBridge] Failed to get associate conversations: %v", err)
		return []ConversationBridgeConversation{}, nil
	}

	if currentConversation == nil {
		history, historyErr := conversationBridgeGetProcessChatHistory()
		if historyErr != nil {
			log.Printf("[conversationBridge] Failed to get associate conversations: %v", historyErr)
			return []ConversationBridgeConversation{}, nil
		}

		for _, item := range history {
			if conversationBridgeLookupString(item, "id") == request.ConversationID {
				currentConversation = item
				conversationBridgeLazyMigrateConversation(item)
				break
			}
		}
	}

	currentWorkspace := conversationBridgeLookupStringPointer(currentConversation, "extra", "workspace")
	if currentConversation == nil || currentWorkspace == nil || *currentWorkspace == "" {
		return []ConversationBridgeConversation{}, nil
	}

	allConversations, err := conversationBridgeListAllConversations(deps.conversationService)
	if err != nil {
		log.Printf("[conversationBridge] Failed to get associate conversations: %v", err)
		return []ConversationBridgeConversation{}, nil
	}

	history, historyErr := conversationBridgeGetProcessChatHistory()
	if historyErr == nil && len(allConversations) < len(history) {
		allConversations = history
		for _, conversation := range allConversations {
			conversationBridgeLazyMigrateConversation(conversation)
		}
	}

	filtered := make([]ConversationBridgeConversation, 0)
	for _, item := range allConversations {
		if workspace := conversationBridgeLookupStringPointer(item, "extra", "workspace"); workspace != nil && *workspace == *currentWorkspace {
			filtered = append(filtered, item)
		}
	}

	return filtered, nil
}

func conversationBridgeHandleListByCronJob(
	deps conversationBridgeDependencies,
	request ConversationBridgeCronJobRequest,
) ([]ConversationBridgeConversation, error) {
	return conversationBridgeGetConversationsByCronJob(deps.conversationService, request.CronJobID)
}

func conversationBridgeHandleCreateWithConversation(
	deps conversationBridgeDependencies,
	request ConversationBridgeCreateWithConversationRequest,
) (ConversationBridgeConversation, error) {
	result, err := conversationBridgeCreateWithMigration(deps.conversationService, request)
	if err != nil {
		log.Printf("[conversationBridge] Failed to create conversation with conversation: %v", err)
		return request.Conversation, nil
	}

	go func() {
		if _, warmErr := conversationBridgeGetOrBuildTask(deps.workerTaskManager, conversationBridgeLookupString(result, "id")); warmErr != nil {
			log.Printf("[conversationBridge] Failed to pre-warm task after migration: %v", warmErr)
		}
	}()

	conversationBridgeEmitConversationListChanged(
		conversationBridgeLookupString(result, "id"),
		"created",
		conversationBridgeConversationSource(result),
	)
	if request.SourceConversationID != nil && *request.SourceConversationID != "" {
		conversationBridgeEmitConversationListChanged(
			*request.SourceConversationID,
			"deleted",
			conversationBridgeConversationSource(request.Conversation),
		)
	}
	conversationBridgeRefreshTrayMenuSafely()

	return result, nil
}

func conversationBridgeHandleRemove(
	deps conversationBridgeDependencies,
	request ConversationBridgeGetRequest,
) (bool, error) {
	conversation, err := conversationBridgeGetConversation(deps.conversationService, request.ID)
	if err != nil {
		log.Printf("[conversationBridge] Failed to remove conversation: %v", err)
		return false, nil
	}

	source := conversationBridgeConversationSource(conversation)
	conversationBridgeKillTask(deps.workerTaskManager, request.ID)

	if source != nil && *source != "" && *source != "aionui" {
		if err := conversationBridgeCleanupChannelConversation(request.ID); err != nil {
			log.Printf("[conversationBridge] Failed to cleanup channel resources: %v", err)
		}
	}

	if err := conversationBridgeDeleteConversation(deps.conversationService, request.ID); err != nil {
		log.Printf("[conversationBridge] Failed to remove conversation: %v", err)
		return false, nil
	}

	if conversation != nil {
		conversationBridgeEmitConversationListChanged(request.ID, "deleted", source)
	}
	conversationBridgeRefreshTrayMenuSafely()

	return true, nil
}

func conversationBridgeHandleUpdate(
	deps conversationBridgeDependencies,
	request ConversationBridgeUpdateRequest,
) (bool, error) {
	existing, err := conversationBridgeGetConversation(deps.conversationService, request.ID)
	if err != nil {
		log.Printf("[conversationBridge] Failed to update conversation: %v", err)
		return false, nil
	}

	prevModel := conversationBridgeLookupValue(existing, "model")
	nextModel := conversationBridgeLookupValue(request.Updates, "model")
	modelChanged := nextModel != nil && !conversationBridgeJSONEqual(prevModel, nextModel)

	if err := conversationBridgeUpdateConversation(
		deps.conversationService,
		request.ID,
		request.Updates,
		conversationBridgeBoolValue(request.MergeExtra),
	); err != nil {
		log.Printf("[conversationBridge] Failed to update conversation: %v", err)
		return false, nil
	}

	if existing != nil {
		conversationBridgeEmitConversationListChanged(
			request.ID,
			"updated",
			conversationBridgeConversationSource(existing),
		)
	}

	if modelChanged {
		conversationBridgeKillTask(deps.workerTaskManager, request.ID)
	}

	if _, ok := request.Updates["name"]; ok {
		conversationBridgeRefreshTrayMenuSafely()
	}

	return true, nil
}

func conversationBridgeHandleWarmup(
	deps conversationBridgeDependencies,
	request ConversationBridgeConversationIDRequest,
) (struct{}, error) {
	taskValue, err := conversationBridgeGetOrBuildTask(deps.workerTaskManager, request.ConversationID)
	if err == nil && taskValue != nil && conversationBridgeTaskType(taskValue) == "acp" {
		_ = conversationBridgeTaskInitAgent(taskValue)
	}

	return struct{}{}, nil
}

func conversationBridgeHandleReset(
	deps conversationBridgeDependencies,
	request ConversationBridgeResetRequest,
) (struct{}, error) {
	if request.ID != nil && *request.ID != "" {
		conversationBridgeKillTask(deps.workerTaskManager, *request.ID)
	} else {
		conversationBridgeClearTasks(deps.workerTaskManager)
	}

	return struct{}{}, nil
}

func conversationBridgeHandleGet(
	deps conversationBridgeDependencies,
	request ConversationBridgeGetRequest,
) (ConversationBridgeConversation, error) {
	conversation, err := conversationBridgeGetConversation(deps.conversationService, request.ID)
	if err != nil {
		log.Printf("[conversationBridge] Failed to get conversation: %v", err)
		return nil, nil
	}

	if conversation != nil {
		return conversationBridgeConversationWithStatus(
			conversation,
			conversationBridgeTaskStatus(conversationBridgeGetTask(deps.workerTaskManager, request.ID)),
		), nil
	}

	history, err := conversationBridgeGetProcessChatHistory()
	if err != nil {
		log.Printf("[conversationBridge] Failed to get conversation: %v", err)
		return nil, nil
	}

	for _, item := range history {
		if conversationBridgeLookupString(item, "id") != request.ID {
			continue
		}

		conversationBridgeLazyMigrateConversation(item)
		return conversationBridgeConversationWithStatus(
			item,
			conversationBridgeTaskStatus(conversationBridgeGetTask(deps.workerTaskManager, request.ID)),
		), nil
	}

	return nil, nil
}

func conversationBridgeHandleGetWorkspace(
	deps conversationBridgeDependencies,
	request ConversationBridgeWorkspaceRequest,
) ([]ConversationBridgeDirOrFile, error) {
	runtime := currentConversationBridgeRuntime()
	if runtime.ReadDirectoryRecursive == nil {
		return []ConversationBridgeDirOrFile{}, conversationBridgeTodo(
			"wire readDirectoryRecursive(...) before using conversation.getWorkspace",
		)
	}

	fileService := any(nil)
	if runtime.BuildGeminiFileService != nil {
		fileService = runtime.BuildGeminiFileService(request.Workspace)
	}

	maxDepth := 10
	result, err := runtime.ReadDirectoryRecursive(
		request.Path,
		ConversationBridgeReadDirectoryOptions{
			Root:            &request.Workspace,
			FileService:     fileService,
			AbortController: deps.buildLastAbortController(),
			MaxDepth:        &maxDepth,
			Search: &ConversationBridgeSearchOptions{
				Text: conversationBridgeStringValue(request.Search),
				OnProcess: func(searchResult ConversationBridgeSearchResult) {
					_ = conversationBridgeInvokeResponseSearchWorkspace(searchResult)
				},
			},
		},
	)
	if err != nil {
		message := conversationBridgeErrorText(err)
		if strings.Contains(message, "aborted") || strings.Contains(message, "ENOENT") {
			return []ConversationBridgeDirOrFile{}, nil
		}
		log.Printf("[conversationBridge] getWorkspace error: %v", err)
		return []ConversationBridgeDirOrFile{}, nil
	}

	if result == nil {
		return []ConversationBridgeDirOrFile{}, nil
	}

	return []ConversationBridgeDirOrFile{result}, nil
}

func conversationBridgeHandleStop(
	deps conversationBridgeDependencies,
	request ConversationBridgeConversationIDRequest,
) (ConversationBridgeResponse[struct{}], error) {
	taskValue := conversationBridgeGetTask(deps.workerTaskManager, request.ConversationID)
	if taskValue == nil {
		return ConversationBridgeResponse[struct{}]{
			Success: true,
			Msg:     conversationBridgeStringPointer("conversation not found"),
		}, nil
	}

	if err := conversationBridgeTaskStop(taskValue); err != nil {
		return conversationBridgeFailureResponse[struct{}](conversationBridgeErrorText(err)), nil
	}

	return conversationBridgeSuccessResponse(struct{}{}), nil
}

func conversationBridgeHandleGetSlashCommands(
	deps conversationBridgeDependencies,
	request ConversationBridgeConversationIDRequest,
) (ConversationBridgeResponse[ConversationBridgeSlashCommandsData], error) {
	conversation, err := conversationBridgeGetConversation(deps.conversationService, request.ConversationID)
	if err != nil {
		return conversationBridgeFailureResponse[ConversationBridgeSlashCommandsData](conversationBridgeErrorText(err)), nil
	}

	if conversation == nil || conversationBridgeConversationType(conversation) != "acp" {
		return conversationBridgeSuccessResponse(ConversationBridgeSlashCommandsData{
			Commands: []any{},
		}), nil
	}

	taskValue := conversationBridgeGetTask(deps.workerTaskManager, request.ConversationID)
	if taskValue == nil || conversationBridgeTaskType(taskValue) != "acp" {
		return conversationBridgeSuccessResponse(ConversationBridgeSlashCommandsData{
			Commands: []any{},
		}), nil
	}

	commands, err := conversationBridgeTaskLoadAcpSlashCommands(taskValue)
	if err != nil {
		return conversationBridgeFailureResponse[ConversationBridgeSlashCommandsData](conversationBridgeErrorText(err)), nil
	}

	return conversationBridgeSuccessResponse(ConversationBridgeSlashCommandsData{
		Commands: commands,
	}), nil
}

func conversationBridgeHandleAskSideQuestion(
	deps conversationBridgeDependencies,
	request ConversationBridgeAskSideQuestionRequest,
) (ConversationBridgeResponse[ConversationBridgeSideQuestionResult], error) {
	result, err := conversationBridgeAskSideQuestion(deps.conversationService, request.ConversationID, request.Question)
	if err != nil {
		log.Printf(
			"[conversationBridge] /btw request failed conversationId=%s error=%s",
			request.ConversationID,
			conversationBridgeErrorText(err),
		)
		return conversationBridgeFailureResponse[ConversationBridgeSideQuestionResult](conversationBridgeErrorText(err)), nil
	}

	return conversationBridgeSuccessResponse(result), nil
}

func conversationBridgeHandleSendMessage(
	deps conversationBridgeDependencies,
	request ConversationBridgeSendMessageRequest,
) (ConversationBridgeResponse[struct{}], error) {
	if conversationBridgeMissingSendMessageParams(request) {
		return conversationBridgeFailureResponse[struct{}]("Missing request parameters"), nil
	}

	taskValue, err := conversationBridgeGetOrBuildTask(deps.workerTaskManager, request.ConversationID)
	if err != nil {
		log.Printf("[conversationBridge] sendMessage: failed to get/build task: %s %v", request.ConversationID, err)
		return conversationBridgeFailureResponse[struct{}](conversationBridgeErrorText(err)), nil
	}
	if taskValue == nil {
		return conversationBridgeFailureResponse[struct{}]("conversation not found"), nil
	}

	taskType := conversationBridgeTaskType(taskValue)
	workspaceFiles := make([]string, 0)

	if taskType == "gemini" {
		workspace := conversationBridgeTaskWorkspace(taskValue)
		cacheDir, cacheErr := conversationBridgeGetSystemCacheDir()
		if cacheErr != nil {
			log.Printf("[conversationBridge] sendMessage: failed to resolve cache dir: %v", cacheErr)
		}

		copiedFiles, copyErr := conversationBridgeCopyFilesToDirectory(workspace, request.Files, false, cacheDir)
		if copyErr != nil {
			log.Printf("[conversationBridge] sendMessage: failed to copy files to workspace: %v", copyErr)
		} else {
			workspaceFiles = copiedFiles
		}
	} else {
		for _, filePath := range request.Files {
			if filepath.IsAbs(filePath) {
				workspaceFiles = append(workspaceFiles, filePath)
			}
		}
	}

	agentContent := request.Input
	if len(request.InjectSkills) > 0 {
		prepared, prepareErr := conversationBridgePrepareFirstMessage(request.Input, request.InjectSkills)
		if prepareErr != nil {
			return conversationBridgeFailureResponse[struct{}](conversationBridgeErrorText(prepareErr)), nil
		}

		skillsDir, builtinSkillsCopyDir, pathErr := conversationBridgeGetSkillPaths()
		if pathErr != nil {
			return conversationBridgeFailureResponse[struct{}](conversationBridgeErrorText(pathErr)), nil
		}

		agentContent = strings.Replace(
			prepared,
			"[User Request]",
			fmt.Sprintf(
				"[Skills Directory]\nBuiltin skills: %s\nUser skills: %s\nWhen skill instructions reference relative paths like \"skills/{name}/scripts/...\", resolve them under the appropriate directory.\n\n[User Request]",
				builtinSkillsCopyDir,
				skillsDir,
			),
			1,
		)
	}

	if err := conversationBridgeTaskSendMessage(taskValue, ConversationBridgeConversation{
		"input":           request.Input,
		"content":         request.Input,
		"files":           workspaceFiles,
		"agentContent":    agentContent,
		"msg_id":          request.MsgID,
		"conversation_id": request.ConversationID,
		"loading_id":      request.LoadingID,
	}); err != nil {
		return conversationBridgeFailureResponse[struct{}](conversationBridgeErrorText(err)), nil
	}

	if taskType == "gemini" && len(workspaceFiles) > 0 {
		saveToWorkspace, configErr := conversationBridgeGetProcessConfigBool("upload.saveToWorkspace")
		if configErr != nil {
			saveToWorkspace = false
		}

		if !saveToWorkspace {
			if err := conversationBridgeSubscribeGeminiCleanup(taskValue, workspaceFiles, conversationBridgeTaskWorkspace(taskValue)); err != nil {
				log.Printf("[conversationBridge] Failed to register Gemini cleanup: %v", err)
			}
		}
	}

	return conversationBridgeSuccessResponse(struct{}{}), nil
}

func conversationBridgeHandleConfirmationConfirm(
	deps conversationBridgeDependencies,
	request ConversationBridgeConfirmationConfirmRequest,
) (ConversationBridgeResponse[struct{}], error) {
	taskValue := conversationBridgeGetTask(deps.workerTaskManager, request.ConversationID)
	if taskValue == nil {
		return conversationBridgeFailureResponse[struct{}]("conversation not found"), nil
	}

	if err := conversationBridgeTaskConfirm(taskValue, request.MsgID, request.CallID, request.Data); err != nil {
		return conversationBridgeFailureResponse[struct{}](conversationBridgeErrorText(err)), nil
	}

	return conversationBridgeSuccessResponse(struct{}{}), nil
}

func conversationBridgeHandleConfirmationList(
	deps conversationBridgeDependencies,
	request ConversationBridgeConfirmationListRequest,
) ([]any, error) {
	taskValue := conversationBridgeGetTask(deps.workerTaskManager, request.ConversationID)
	if taskValue == nil {
		return []any{}, nil
	}

	confirmations, err := conversationBridgeTaskGetConfirmations(taskValue)
	if err != nil {
		return []any{}, nil
	}

	return confirmations, nil
}

func conversationBridgeHandleApprovalCheck(
	deps conversationBridgeDependencies,
	request ConversationBridgeApprovalCheckRequest,
) (bool, error) {
	taskValue := conversationBridgeGetTask(deps.workerTaskManager, request.ConversationID)
	if taskValue == nil {
		return false, nil
	}

	switch conversationBridgeTaskType(taskValue) {
	case "gemini":
		return conversationBridgeGeminiApprovalAllApproved(taskValue, request.Action, request.CommandType), nil
	case "aionrs":
		return conversationBridgeAionrsApprovalAllApproved(taskValue, request.Action, request.CommandType), nil
	default:
		return false, nil
	}
}

func conversationBridgeGetConversation(service any, id string) (ConversationBridgeConversation, error) {
	result, err := conversationBridgeCallMethodResult(service, "GetConversation", id)
	if err != nil {
		return nil, err
	}

	return conversationBridgeToConversation(result), nil
}

func conversationBridgeCreateConversation(
	service any,
	params ConversationBridgeConversation,
) (ConversationBridgeConversation, error) {
	result, err := conversationBridgeCallMethodResult(service, "CreateConversation", params)
	if err != nil {
		return nil, err
	}

	return conversationBridgeToConversation(result), nil
}

func conversationBridgeListAllConversations(service any) ([]ConversationBridgeConversation, error) {
	result, err := conversationBridgeCallMethodResult(service, "ListAllConversations")
	if err != nil {
		return nil, err
	}

	return conversationBridgeToConversationSlice(result), nil
}

func conversationBridgeGetConversationsByCronJob(service any, cronJobID string) ([]ConversationBridgeConversation, error) {
	result, err := conversationBridgeCallMethodResult(service, "GetConversationsByCronJob", cronJobID)
	if err != nil {
		return nil, err
	}

	return conversationBridgeToConversationSlice(result), nil
}

func conversationBridgeCreateWithMigration(
	service any,
	request ConversationBridgeCreateWithConversationRequest,
) (ConversationBridgeConversation, error) {
	result, err := conversationBridgeCallMethodResult(service, "CreateWithMigration", ConversationBridgeConversation{
		"conversation":         request.Conversation,
		"sourceConversationId": conversationBridgeStringValue(request.SourceConversationID),
		"migrateCron":          conversationBridgeBoolValue(request.MigrateCron),
	})
	if err != nil {
		return nil, err
	}

	return conversationBridgeToConversation(result), nil
}

func conversationBridgeDeleteConversation(service any, id string) error {
	_, err := conversationBridgeCallMethodResult(service, "DeleteConversation", id)
	return err
}

func conversationBridgeUpdateConversation(
	service any,
	id string,
	updates ConversationBridgeConversation,
	mergeExtra bool,
) error {
	_, err := conversationBridgeCallMethodResult(service, "UpdateConversation", id, updates, mergeExtra)
	return err
}

func conversationBridgeGetTask(workerTaskManager any, conversationID string) any {
	result, _ := conversationBridgeCallMethodResult(workerTaskManager, "GetTask", conversationID)
	return result
}

func conversationBridgeGetOrBuildTask(workerTaskManager any, conversationID string) (any, error) {
	method, err := conversationBridgeMethod(workerTaskManager, "GetOrBuildTask")
	if err != nil {
		return nil, err
	}

	if method.Type().NumIn() == 1 {
		return conversationBridgeCallMethodResult(workerTaskManager, "GetOrBuildTask", conversationID)
	}

	return conversationBridgeCallMethodResult(workerTaskManager, "GetOrBuildTask", conversationID, nil)
}

func conversationBridgeKillTask(workerTaskManager any, conversationID string) {
	_, _ = conversationBridgeCallMethodResult(workerTaskManager, "Kill", conversationID)
}

func conversationBridgeClearTasks(workerTaskManager any) {
	_, _ = conversationBridgeCallMethodResult(workerTaskManager, "Clear")
}

func conversationBridgeTaskType(taskValue any) string {
	if taskValue == nil {
		return ""
	}

	typeName := strings.TrimPrefix(reflect.TypeOf(taskValue).String(), "*")
	switch {
	case strings.Contains(typeName, "GeminiAgentManager"):
		return "gemini"
	case strings.Contains(typeName, "AcpAgentManager"):
		return "acp"
	case strings.Contains(typeName, "OpenClawAgentManager"):
		return "openclaw-gateway"
	case strings.Contains(typeName, "NanoBotAgentManager"):
		return "nanobot"
	case strings.Contains(typeName, "RemoteAgentManager"):
		return "remote"
	case strings.Contains(typeName, "AionrsManager"):
		return "aionrs"
	}

	if result, err := conversationBridgeLookupFieldValue(taskValue, "Type"); err == nil {
		switch typed := result.(type) {
		case string:
			return typed
		case fmt.Stringer:
			return typed.String()
		}
	}

	return ""
}

func conversationBridgeTaskStatus(taskValue any) string {
	if taskValue == nil {
		return "finished"
	}

	if result, err := conversationBridgeLookupFieldValue(taskValue, "Status"); err == nil {
		switch typed := result.(type) {
		case string:
			if typed != "" {
				return typed
			}
		case fmt.Stringer:
			text := typed.String()
			if text != "" {
				return text
			}
		}
	}

	return "finished"
}

func conversationBridgeTaskWorkspace(taskValue any) string {
	if taskValue == nil {
		return ""
	}

	if result, err := conversationBridgeLookupFieldValue(taskValue, "Workspace"); err == nil {
		if typed, ok := result.(string); ok {
			return typed
		}
	}

	return ""
}

func conversationBridgeTaskReloadContext(taskValue any) error {
	_, err := conversationBridgeCallMethodResult(taskValue, "ReloadContext")
	return err
}

func conversationBridgeTaskInitAgent(taskValue any) error {
	_, err := conversationBridgeCallMethodResult(taskValue, "InitAgent", nil)
	return err
}

func conversationBridgeTaskStop(taskValue any) error {
	_, err := conversationBridgeCallMethodResult(taskValue, "Stop")
	return err
}

func conversationBridgeTaskSendMessage(taskValue any, payload ConversationBridgeConversation) error {
	result, err := conversationBridgeCallMethodResult(taskValue, "SendMessage", payload)
	if err != nil {
		return err
	}

	resultMap := conversationBridgeToConversation(result)
	if resultMap == nil {
		return nil
	}

	success, exists := conversationBridgeLookupBool(resultMap, "success")
	if exists && !success {
		if msg := conversationBridgeLookupString(resultMap, "msg"); msg != "" {
			return fmt.Errorf("%s", msg)
		}
		if message := conversationBridgeLookupString(resultMap, "message"); message != "" {
			return fmt.Errorf("%s", message)
		}
		return fmt.Errorf("sendMessage failed")
	}

	return nil
}

func conversationBridgeTaskLoadAcpSlashCommands(taskValue any) ([]any, error) {
	result, err := conversationBridgeCallMethodResult(taskValue, "LoadAcpSlashCommands", conversationBridgeSlashCommandsTimeout)
	if err != nil {
		return nil, err
	}

	return conversationBridgeToAnySlice(result), nil
}

func conversationBridgeTaskConfirm(taskValue any, msgID string, callID string, data any) error {
	_, err := conversationBridgeCallMethodResult(taskValue, "Confirm", msgID, callID, data)
	return err
}

func conversationBridgeTaskGetConfirmations(taskValue any) ([]any, error) {
	result, err := conversationBridgeCallMethodResult(taskValue, "GetConfirmations")
	if err != nil {
		return nil, err
	}

	return conversationBridgeToAnySlice(result), nil
}

func conversationBridgeTaskDiagnostics(taskValue any) (ConversationBridgeConversation, error) {
	result, err := conversationBridgeCallMethodResult(taskValue, "GetDiagnostics")
	if err != nil {
		return nil, err
	}

	return conversationBridgeToConversation(result), nil
}

func conversationBridgeAwaitOpenclawBootstrap(taskValue any) error {
	runtime := currentConversationBridgeRuntime()
	if runtime.AwaitOpenclawBootstrap == nil {
		return conversationBridgeTodo(
			"wire OpenClaw bootstrap await before using openclawConversation.getRuntime",
		)
	}

	return runtime.AwaitOpenclawBootstrap(taskValue)
}

func conversationBridgeGetProcessChatHistory() ([]ConversationBridgeConversation, error) {
	runtime := currentConversationBridgeRuntime()
	if runtime.GetProcessChatHistory == nil {
		return nil, conversationBridgeTodo(
			"wire ProcessChat.get('chat.history') before using conversationBridge history fallback",
		)
	}

	return runtime.GetProcessChatHistory()
}

func conversationBridgeRefreshTrayMenuSafely() {
	runtime := currentConversationBridgeRuntime()
	if runtime.RefreshTrayMenu == nil {
		// TODO(refactor-go): Wire refreshTrayMenu once the tray runtime is migrated.
		return
	}

	if err := runtime.RefreshTrayMenu(); err != nil {
		log.Printf("[conversationBridge] Failed to refresh tray menu: %v", err)
	}
}

func conversationBridgeLazyMigrateConversation(conversation ConversationBridgeConversation) {
	runtime := currentConversationBridgeRuntime()
	if runtime.MigrateConversationToDatabase == nil || conversation == nil {
		// TODO(refactor-go): Wire migrateConversationToDatabase once migrationUtils.go is fully migrated.
		return
	}

	conversationCopy := conversationBridgeCloneMap(conversation)
	go func() {
		if err := runtime.MigrateConversationToDatabase(conversationCopy); err != nil {
			log.Printf("[conversationBridge] Failed to migrate conversation lazily: %v", err)
		}
	}()
}

func conversationBridgeComputeOpenClawIdentityHash(workspace *string) (*string, error) {
	runtime := currentConversationBridgeRuntime()
	if runtime.ComputeOpenClawIdentityHash == nil {
		return nil, conversationBridgeTodo(
			"wire computeOpenClawIdentityHash(...) before using openclawConversation.getRuntime",
		)
	}

	return runtime.ComputeOpenClawIdentityHash(workspace)
}

func conversationBridgeCopyFilesToDirectory(
	dir string,
	files []string,
	skipCleanup bool,
	cacheDir *string,
) ([]string, error) {
	runtime := currentConversationBridgeRuntime()
	if runtime.CopyFilesToDirectory == nil {
		return nil, conversationBridgeTodo(
			"wire copyFilesToDirectory(...) before using conversation.sendMessage",
		)
	}

	return runtime.CopyFilesToDirectory(dir, files, skipCleanup, cacheDir)
}

func conversationBridgePrepareFirstMessage(content string, enabledSkills []string) (string, error) {
	runtime := currentConversationBridgeRuntime()
	if runtime.PrepareFirstMessage == nil {
		return "", conversationBridgeTodo(
			"wire prepareFirstMessage(...) before using conversation.sendMessage skill injection",
		)
	}

	return runtime.PrepareFirstMessage(content, ConversationBridgeFirstMessageConfig{
		EnabledSkills: enabledSkills,
	})
}

func conversationBridgeGetSkillPaths() (string, string, error) {
	runtime := currentConversationBridgeRuntime()
	if runtime.GetSkillsDir == nil {
		return "", "", conversationBridgeTodo(
			"wire getSkillsDir() before using conversation.sendMessage skill injection",
		)
	}
	if runtime.GetBuiltinSkillsCopyDir == nil {
		return "", "", conversationBridgeTodo(
			"wire getBuiltinSkillsCopyDir() before using conversation.sendMessage skill injection",
		)
	}

	return runtime.GetSkillsDir(), runtime.GetBuiltinSkillsCopyDir(), nil
}

func conversationBridgeGetSystemCacheDir() (*string, error) {
	runtime := currentConversationBridgeRuntime()
	if runtime.GetSystemCacheDir == nil {
		return nil, conversationBridgeTodo(
			"wire getSystemDir().cacheDir before using conversation.sendMessage",
		)
	}

	value := runtime.GetSystemCacheDir()
	if strings.TrimSpace(value) == "" {
		return nil, conversationBridgeTodo(
			"getSystemDir().cacheDir returned an empty value while using conversation.sendMessage",
		)
	}

	return &value, nil
}

func conversationBridgeGetProcessConfigBool(key string) (bool, error) {
	runtime := currentConversationBridgeRuntime()
	if runtime.GetProcessConfigBool == nil {
		return false, conversationBridgeTodo(
			"wire ProcessConfig.get(%q) before using conversationBridge",
			key,
		)
	}

	return runtime.GetProcessConfigBool(key)
}

func conversationBridgeAskSideQuestion(
	conversationService any,
	conversationID string,
	question string,
) (ConversationBridgeSideQuestionResult, error) {
	runtime := currentConversationBridgeRuntime()
	if runtime.AskSideQuestion == nil {
		return ConversationBridgeSideQuestionResult{}, conversationBridgeTodo(
			"wire ConversationSideQuestionService.ask(...) before using conversation.askSideQuestion",
		)
	}

	return runtime.AskSideQuestion(conversationService, conversationID, question)
}

func conversationBridgeCleanupChannelConversation(conversationID string) error {
	runtime := currentConversationBridgeRuntime()
	if runtime.CleanupChannelConversation == nil {
		// TODO(refactor-go): Wire ChannelManager cleanup once channel runtime is migrated.
		return nil
	}

	return runtime.CleanupChannelConversation(conversationID)
}

func conversationBridgeGeminiApprovalAllApproved(taskValue any, action string, commandType *string) bool {
	runtime := currentConversationBridgeRuntime()
	if runtime.GeminiApprovalAllApproved == nil {
		return false
	}

	ok, err := runtime.GeminiApprovalAllApproved(taskValue, action, commandType)
	if err != nil {
		return false
	}

	return ok
}

func conversationBridgeAionrsApprovalAllApproved(taskValue any, action string, commandType *string) bool {
	runtime := currentConversationBridgeRuntime()
	if runtime.AionrsApprovalAllApproved == nil {
		return false
	}

	ok, err := runtime.AionrsApprovalAllApproved(taskValue, action, commandType)
	if err != nil {
		return false
	}

	return ok
}

func conversationBridgeSubscribeGeminiCleanup(taskValue any, files []string, workspace string) error {
	runtime := currentConversationBridgeRuntime()
	if runtime.SubscribeGeminiMessage == nil {
		// TODO(refactor-go): Wire Gemini event subscription once Gemini manager event APIs are migrated.
		return nil
	}

	resolvedWorkspace := filepath.Clean(workspace)
	filesToCleanup := append([]string(nil), files...)

	var unsubscribe func()
	cleanupOnce := sync.Once{}
	handler := func(messageType string) {
		if messageType != "finish" {
			return
		}

		cleanupOnce.Do(func() {
			if unsubscribe != nil {
				unsubscribe()
			}

			for _, filePath := range filesToCleanup {
				resolvedFile := filepath.Clean(filePath)
				if strings.HasPrefix(resolvedFile, resolvedWorkspace+string(os.PathSeparator)) {
					if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
						log.Printf("[conversationBridge] Failed to cleanup file: %s %v", filePath, err)
					}
				}
			}
		})
	}

	var err error
	unsubscribe, err = runtime.SubscribeGeminiMessage(taskValue, handler)
	return err
}

func conversationBridgeEmitConversationListChanged(
	conversationID string,
	action string,
	source *string,
) {
	runtime := currentConversationBridgeRuntime()
	if runtime.EmitConversationListChanged == nil {
		// TODO(refactor-go): Wire ipcBridge.conversation.listChanged.emit(...) once adapter runtime is migrated.
		return
	}

	resolvedSource := source
	if resolvedSource == nil || *resolvedSource == "" {
		resolvedSource = conversationBridgeStringPointer("aionui")
	}

	if err := runtime.EmitConversationListChanged(ConversationBridgeListChangedEvent{
		ConversationID: conversationID,
		Action:         action,
		Source:         resolvedSource,
	}); err != nil {
		log.Printf("[conversationBridge] Failed to emit conversation list change: %v", err)
	}
}

func conversationBridgeInvokeResponseSearchWorkspace(payload ConversationBridgeSearchResult) error {
	runtime := currentConversationBridgeRuntime()
	if runtime.InvokeResponseSearchWorkspace == nil {
		// TODO(refactor-go): Wire ipcBridge.conversation.responseSearchWorkSpace.invoke(...)
		// once adapter runtime is migrated.
		return nil
	}

	return runtime.InvokeResponseSearchWorkspace(payload)
}

func conversationBridgeConversationWithStatus(
	conversation ConversationBridgeConversation,
	status string,
) ConversationBridgeConversation {
	if conversation == nil {
		return nil
	}

	cloned := conversationBridgeCloneMap(conversation)
	cloned["status"] = status
	return cloned
}

func conversationBridgeExpectedRuntime(
	raw ConversationBridgeConversation,
) *ConversationBridgeOpenclawExpectedRuntime {
	if raw == nil {
		return nil
	}

	return &ConversationBridgeOpenclawExpectedRuntime{
		ExpectedWorkspace:    conversationBridgeLookupStringPointer(raw, "expectedWorkspace"),
		ExpectedBackend:      conversationBridgeLookupStringPointer(raw, "expectedBackend"),
		ExpectedAgentName:    conversationBridgeLookupStringPointer(raw, "expectedAgentName"),
		ExpectedCLIPath:      conversationBridgeLookupStringPointer(raw, "expectedCliPath"),
		ExpectedModel:        conversationBridgeLookupStringPointer(raw, "expectedModel"),
		ExpectedIdentityHash: conversationBridgeLookupStringPointer(raw, "expectedIdentityHash"),
		SwitchedAt:           conversationBridgeLookupInt64Pointer(raw, "switchedAt"),
	}
}

func conversationBridgeConversationType(conversation ConversationBridgeConversation) string {
	return conversationBridgeLookupString(conversation, "type")
}

func conversationBridgeConversationSource(conversation ConversationBridgeConversation) *string {
	return conversationBridgeLookupStringPointer(conversation, "source")
}

func conversationBridgeMissingSendMessageParams(request ConversationBridgeSendMessageRequest) bool {
	return request.Input == "" &&
		request.MsgID == "" &&
		request.ConversationID == "" &&
		len(request.Files) == 0 &&
		len(request.InjectSkills) == 0 &&
		request.LoadingID == nil
}

func conversationBridgeRegisterProvider[Request any, Response any](
	name string,
	register conversationBridgeProviderRegistration[Request, Response],
	handler func(Request) (Response, error),
) error {
	if register == nil {
		return conversationBridgeTodo("wire %s.provider(...) before using conversationBridge", name)
	}

	return register(handler)
}

func conversationBridgeMethod(target any, name string) (reflect.Value, error) {
	if conversationBridgeIsNil(target) {
		return reflect.Value{}, conversationBridgeTodo("wire conversationBridge dependency before calling %s", name)
	}

	value := reflect.ValueOf(target)
	method := value.MethodByName(name)
	if !method.IsValid() {
		return reflect.Value{}, conversationBridgeTodo("missing %T.%s for conversationBridge", target, name)
	}

	return method, nil
}

func conversationBridgeCallMethodResult(target any, name string, args ...any) (result any, err error) {
	method, err := conversationBridgeMethod(target, name)
	if err != nil {
		return nil, err
	}

	inputs, err := conversationBridgeBuildCallInputs(method.Type(), args...)
	if err != nil {
		return nil, err
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			err = conversationBridgeRecoveredError(recovered)
		}
	}()

	outputs := method.Call(inputs)
	return conversationBridgeExtractCallResult(outputs)
}

func conversationBridgeBuildCallInputs(methodType reflect.Type, args ...any) ([]reflect.Value, error) {
	inputs := make([]reflect.Value, 0)

	if methodType.IsVariadic() {
		required := methodType.NumIn() - 1
		for index := 0; index < required; index++ {
			value, err := conversationBridgeConvertCallValue(args[index], methodType.In(index))
			if err != nil {
				return nil, err
			}
			inputs = append(inputs, value)
		}

		for index := required; index < len(args); index++ {
			value, err := conversationBridgeConvertCallValue(args[index], methodType.In(required).Elem())
			if err != nil {
				return nil, err
			}
			inputs = append(inputs, value)
		}

		return inputs, nil
	}

	for index := 0; index < methodType.NumIn(); index++ {
		var arg any
		if index < len(args) {
			arg = args[index]
		}

		value, err := conversationBridgeConvertCallValue(arg, methodType.In(index))
		if err != nil {
			return nil, err
		}

		inputs = append(inputs, value)
	}

	return inputs, nil
}

func conversationBridgeConvertCallValue(value any, targetType reflect.Type) (reflect.Value, error) {
	if value == nil {
		return reflect.Zero(targetType), nil
	}

	reflected := reflect.ValueOf(value)
	if reflected.IsValid() && reflected.Type().AssignableTo(targetType) {
		return reflected, nil
	}
	if reflected.IsValid() && targetType.Kind() != reflect.Interface && reflected.Type().ConvertibleTo(targetType) {
		return reflected.Convert(targetType), nil
	}
	if targetType.Kind() == reflect.Interface && targetType.NumMethod() == 0 {
		return reflected, nil
	}

	encoded, err := json.Marshal(value)
	if err != nil {
		return reflect.Zero(targetType), err
	}

	if targetType.Kind() == reflect.Pointer {
		holder := reflect.New(targetType.Elem())
		if err := json.Unmarshal(encoded, holder.Interface()); err != nil {
			return reflect.Zero(targetType), err
		}
		return holder, nil
	}

	holder := reflect.New(targetType)
	if err := json.Unmarshal(encoded, holder.Interface()); err != nil {
		return reflect.Zero(targetType), err
	}

	return holder.Elem(), nil
}

func conversationBridgeExtractCallResult(outputs []reflect.Value) (any, error) {
	if len(outputs) == 0 {
		return nil, nil
	}

	if conversationBridgeIsErrorType(outputs[len(outputs)-1].Type()) {
		if !outputs[len(outputs)-1].IsNil() {
			err, _ := outputs[len(outputs)-1].Interface().(error)
			return nil, err
		}
		outputs = outputs[:len(outputs)-1]
	}

	if len(outputs) == 0 {
		return nil, nil
	}

	return outputs[0].Interface(), nil
}

func conversationBridgeIsErrorType(typeValue reflect.Type) bool {
	errorType := reflect.TypeOf((*error)(nil)).Elem()
	return typeValue.Implements(errorType)
}

func conversationBridgeToConversation(value any) ConversationBridgeConversation {
	if conversationBridgeIsNil(value) {
		return nil
	}

	if typed, ok := value.(ConversationBridgeConversation); ok {
		return conversationBridgeCloneMap(typed)
	}
	if typed, ok := value.(map[string]any); ok {
		return conversationBridgeCloneMap(typed)
	}

	encoded, err := json.Marshal(value)
	if err != nil {
		return nil
	}

	var result ConversationBridgeConversation
	if err := json.Unmarshal(encoded, &result); err != nil {
		return nil
	}

	return result
}

func conversationBridgeToConversationSlice(value any) []ConversationBridgeConversation {
	if conversationBridgeIsNil(value) {
		return []ConversationBridgeConversation{}
	}

	reflected := reflect.ValueOf(value)
	if reflected.Kind() != reflect.Slice && reflected.Kind() != reflect.Array {
		return []ConversationBridgeConversation{}
	}

	result := make([]ConversationBridgeConversation, 0, reflected.Len())
	for index := 0; index < reflected.Len(); index++ {
		item := conversationBridgeToConversation(reflected.Index(index).Interface())
		if item != nil {
			result = append(result, item)
		}
	}

	return result
}

func conversationBridgeToAnySlice(value any) []any {
	if conversationBridgeIsNil(value) {
		return []any{}
	}

	reflected := reflect.ValueOf(value)
	if reflected.Kind() != reflect.Slice && reflected.Kind() != reflect.Array {
		return []any{}
	}

	result := make([]any, 0, reflected.Len())
	for index := 0; index < reflected.Len(); index++ {
		item := reflected.Index(index).Interface()
		if mapped := conversationBridgeToConversation(item); mapped != nil {
			result = append(result, mapped)
			continue
		}

		result = append(result, item)
	}

	return result
}

func conversationBridgeLookupValue(value any, keys ...string) any {
	current := value
	for _, key := range keys {
		currentMap := conversationBridgeToConversation(current)
		if currentMap == nil {
			return nil
		}

		current = currentMap[key]
	}

	return current
}

func conversationBridgeLookupMap(value any, keys ...string) ConversationBridgeConversation {
	return conversationBridgeToConversation(conversationBridgeLookupValue(value, keys...))
}

func conversationBridgeLookupString(value any, keys ...string) string {
	current := conversationBridgeLookupValue(value, keys...)
	if current == nil {
		return ""
	}

	switch typed := current.(type) {
	case string:
		return typed
	case fmt.Stringer:
		return typed.String()
	}

	return ""
}

func conversationBridgeLookupStringPointer(value any, keys ...string) *string {
	text := conversationBridgeLookupString(value, keys...)
	if text == "" {
		return nil
	}

	return conversationBridgeStringPointer(text)
}

func conversationBridgeLookupBool(value any, keys ...string) (bool, bool) {
	current := conversationBridgeLookupValue(value, keys...)
	if current == nil {
		return false, false
	}

	typed, ok := current.(bool)
	return typed, ok
}

func conversationBridgeLookupBoolPointer(value any, keys ...string) *bool {
	typed, ok := conversationBridgeLookupBool(value, keys...)
	if !ok {
		return nil
	}

	return &typed
}

func conversationBridgeLookupInt64Pointer(value any, keys ...string) *int64 {
	current := conversationBridgeLookupValue(value, keys...)
	switch typed := current.(type) {
	case int64:
		return &typed
	case int:
		result := int64(typed)
		return &result
	case float64:
		result := int64(typed)
		return &result
	}

	return nil
}

func conversationBridgeLookupFieldValue(target any, name string) (any, error) {
	if conversationBridgeIsNil(target) {
		return nil, conversationBridgeTodo("wire conversationBridge target before reading field %s", name)
	}

	reflected := reflect.ValueOf(target)
	for reflected.IsValid() && reflected.Kind() == reflect.Pointer {
		if reflected.IsNil() {
			return nil, nil
		}
		reflected = reflected.Elem()
	}

	if !reflected.IsValid() || reflected.Kind() != reflect.Struct {
		return nil, conversationBridgeTodo("cannot read field %s from %T", name, target)
	}

	field := reflected.FieldByName(name)
	if !field.IsValid() {
		return nil, conversationBridgeTodo("missing field %s on %T", name, target)
	}
	if !field.CanInterface() {
		return nil, conversationBridgeTodo("field %s on %T is not accessible from conversationBridge", name, target)
	}

	return field.Interface(), nil
}

func conversationBridgeCloneMap(input ConversationBridgeConversation) ConversationBridgeConversation {
	if input == nil {
		return nil
	}

	result := make(ConversationBridgeConversation, len(input))
	for key, value := range input {
		result[key] = conversationBridgeCloneAny(value)
	}

	return result
}

func conversationBridgeCloneAny(value any) any {
	switch typed := value.(type) {
	case ConversationBridgeConversation:
		return conversationBridgeCloneMap(typed)
	case []any:
		copied := make([]any, len(typed))
		for index := range typed {
			copied[index] = conversationBridgeCloneAny(typed[index])
		}
		return copied
	default:
		return value
	}
}

func conversationBridgeJSONEqual(left any, right any) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	if leftErr != nil || rightErr != nil {
		return reflect.DeepEqual(left, right)
	}

	return string(leftJSON) == string(rightJSON)
}

func conversationBridgeRecoveredError(recovered any) error {
	if err, ok := recovered.(error); ok && err != nil {
		return err
	}

	if text, ok := recovered.(string); ok && text != "" {
		return fmt.Errorf("%s", text)
	}

	return fmt.Errorf("unknown error")
}

func conversationBridgeIsNil(value any) bool {
	if value == nil {
		return true
	}

	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func:
		return reflected.IsNil()
	default:
		return false
	}
}

func conversationBridgeSuccessResponse[T any](data T) ConversationBridgeResponse[T] {
	return ConversationBridgeResponse[T]{
		Success: true,
		Data:    &data,
	}
}

func conversationBridgeFailureResponse[T any](message string) ConversationBridgeResponse[T] {
	return ConversationBridgeResponse[T]{
		Success: false,
		Msg:     conversationBridgeStringPointer(message),
	}
}

func conversationBridgeStringPointer(value string) *string {
	return &value
}

func conversationBridgeStringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func conversationBridgeBoolValue(value *bool) bool {
	return value != nil && *value
}

func conversationBridgeStringPointerValue(values ...*string) *string {
	for _, value := range values {
		if value != nil && *value != "" {
			return value
		}
	}

	return nil
}

func conversationBridgeErrorText(err error) string {
	if err == nil {
		return ""
	}

	return err.Error()
}

func conversationBridgeTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
