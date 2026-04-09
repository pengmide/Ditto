/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	types "ditto-golang/src/common/types"
)

// TODO(refactor-go): Replace the file-local response payloads below with the
// concrete mirror of src/common/adapter/ipcBridge.ts once that Go file exists.
//
// TODO(refactor-go): Replace the file-local @ command parsing helpers with the
// shared golang/src/common/chat/atCommandParser.go package once the chat
// package is fully migrated and importable.
//
// TODO(refactor-go): Replace the file-local navigation helpers with the shared
// golang/src/common/chat/navigation/NavigationInterceptor.go package once that
// package is implemented.
//
// TODO(refactor-go): Replace acpProcessConfigGet with the mirrored
// process/utils/initStorage.ProcessConfig.Get once golang/src/process/utils/
// initStorage.go is implemented.
//
// TODO(refactor-go): Replace acpBuildEnhancedEnv/acpResolveNpxPath with the
// mirrored process/utils/shellEnv helpers once golang/src/process/utils/
// shellEnv.go is implemented.

const (
	acpConnectRetryDelay         = 300 * time.Millisecond
	acpPermissionRequestTimeout  = 30 * time.Minute
	acpDefaultConnectTimeout     = 70 * time.Second
	acpCodexConnectTimeout       = 150 * time.Second
	acpFileSearchMaxDepth        = 3
	acpFilePreviewLimit          = 500
	acpPreviewContentTypeURL     = "url"
	acpActionSendMessage         = "send.message"
	acpResponseTypeContent       = "content"
	acpResponseTypeError         = "error"
	acpResponseTypeThought       = "thought"
	acpResponseTypePlan          = "plan"
	acpResponseTypeStart         = "start"
	acpResponseTypeFinish        = "finish"
	acpResponseTypeAgentStatus   = "agent_status"
	acpResponseTypeAcpPermission = "acp_permission"
	acpResponseTypeAcpToolCall   = "acp_tool_call"
	acpResponseTypeAcpModelInfo  = "acp_model_info"
	acpResponseTypeContextUsage  = "acp_context_usage"
	acpResponseTypePreviewOpen   = "preview_open"
)

var (
	acpTrailingParenPattern = regexp.MustCompile(`\s*\([^)]*\)\s*$`)
	acpURLPattern           = regexp.MustCompile(`https?:\/\/[^\s<>"]+`)
	acpAtPathEscapePattern  = regexp.MustCompile(`\\(.)`)
)

var (
	acpNavigationTools = map[string]struct{}{
		"navigate_page": {},
		"new_page":      {},
	}
	acpChromeDevtoolsIdentifiers = []string{
		"chrome-devtools",
		"chrome_devtools",
		"chromedevtools",
	}
	acpMCPPrefixes = []string{
		"mcp__chrome-devtools__",
		"chrome-devtools__",
		"chrome-devtools.",
	}
)

// acpProcessConfigGet is a temporary injection point for ProcessConfig.Get.
var acpProcessConfigGet func(key string) (any, error)

type InitializeResult struct {
	AuthMethods []map[string]any `json:"authMethods,omitempty"`
}

// AcpAvailableCommand mirrors the ACP subset used by the slash command bridge.
type AcpAvailableCommand struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Hint        string `json:"hint,omitempty"`
}

// AcpResponseMessage is a temporary mirror of IResponseMessage for stream/signal callbacks.
type AcpResponseMessage struct {
	Type           string `json:"type"`
	Data           any    `json:"data"`
	MsgID          string `json:"msg_id"`
	ConversationID string `json:"conversation_id"`
	Hidden         bool   `json:"hidden,omitempty"`
}

// AcpSendMessageInput mirrors the input payload of send.message.
type AcpSendMessageInput struct {
	Content string   `json:"content"`
	Files   []string `json:"files,omitempty"`
	MsgID   string   `json:"msg_id,omitempty"`
}

// AcpConfirmMessageInput mirrors the payload of conversation.confirm.message.
type AcpConfirmMessageInput struct {
	ConfirmKey string `json:"confirmKey"`
	CallID     string `json:"callId"`
}

// AcpSetModeResult mirrors the TS result shape for setMode.
type AcpSetModeResult struct {
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

// AcpTeamMCPStdioConfig mirrors team MCP stdio injection config.
type AcpTeamMCPStdioConfig struct {
	Name    string                   `json:"name"`
	Command string                   `json:"command"`
	Args    []string                 `json:"args"`
	Env     []AcpSessionMcpNameValue `json:"env"`
}

// AcpAgentExtra mirrors the mutable extra state passed from the manager layer.
type AcpAgentExtra struct {
	Workspace                string                 `json:"workspace,omitempty"`
	Backend                  types.AcpBackend       `json:"backend"`
	CLIPath                  string                 `json:"cliPath,omitempty"`
	CustomWorkspace          bool                   `json:"customWorkspace,omitempty"`
	CustomArgs               []string               `json:"customArgs,omitempty"`
	CustomEnv                map[string]string      `json:"customEnv,omitempty"`
	YoloMode                 bool                   `json:"yoloMode,omitempty"`
	AgentName                string                 `json:"agentName,omitempty"`
	ACPSessionID             string                 `json:"acpSessionId,omitempty"`
	ACPSessionConversationID string                 `json:"acpSessionConversationId,omitempty"`
	ACPSessionUpdatedAt      int64                  `json:"acpSessionUpdatedAt,omitempty"`
	CurrentModelID           string                 `json:"currentModelId,omitempty"`
	SessionMode              string                 `json:"sessionMode,omitempty"`
	TeamMCPStdioConfig       *AcpTeamMCPStdioConfig `json:"teamMcpStdioConfig,omitempty"`
}

// AcpAgentConfig mirrors the constructor config for AcpAgent.
type AcpAgentConfig struct {
	ID                        string
	Backend                   types.AcpBackend
	CLIPath                   string
	WorkingDir                string
	CustomArgs                []string
	CustomEnv                 map[string]string
	Extra                     *AcpAgentExtra
	OnStreamEvent             func(data AcpResponseMessage)
	OnSignalEvent             func(data AcpResponseMessage)
	OnSessionIDUpdate         func(sessionID string)
	OnAvailableCommandsUpdate func(commands []AcpAvailableCommand)
}

type acpPendingPermission struct {
	ch chan acpPendingPermissionResult
}

type acpPendingPermissionResult struct {
	selection PermissionSelection
	err       error
}

type acpPermissionRequestMeta struct {
	Kind     string
	Title    string
	RawInput map[string]any
}

type acpAgentStatusContent struct {
	Backend   types.AcpBackend `json:"backend"`
	Status    string           `json:"status"`
	AgentName string           `json:"agentName,omitempty"`
}

type acpAgentStatusMessage struct {
	acpAdapterMessageBase
	Type    types.MessageType     `json:"type"`
	Content acpAgentStatusContent `json:"content"`
}

type acpThoughtData struct {
	Subject     string `json:"subject"`
	Description string `json:"description"`
}

type acpPreviewMetadata struct {
	Title string `json:"title,omitempty"`
}

type acpPreviewOpenData struct {
	Content     string              `json:"content"`
	ContentType string              `json:"contentType"`
	Metadata    *acpPreviewMetadata `json:"metadata,omitempty"`
}

type acpContextUsageData struct {
	Used int                    `json:"used"`
	Size int                    `json:"size"`
	Cost *types.UsageUpdateCost `json:"cost,omitempty"`
}

type acpAtCommandPart struct {
	Type    string `json:"type"`
	Content string `json:"content"`
}

// AcpAgent manages the ACP backend lifecycle and maps ACP events to UI stream events.
type AcpAgent struct {
	mu sync.Mutex

	id    string
	extra AcpAgentExtra

	connection *AcpConnection
	adapter    *AcpAdapter

	pendingPermissions       map[string]acpPendingPermission
	statusMessageID          string
	pendingNavigationTools   map[string]struct{}
	approvalStore            AcpApprovalStore
	userModelOverride        string
	pendingModelSwitchNotice string
	permissionRequestMeta    map[string]acpPermissionRequestMeta
	hasReceivedUsageUpdate   bool
	turnHasThought           bool
	turnHasContent           bool

	onStreamEvent             func(data AcpResponseMessage)
	onSignalEvent             func(data AcpResponseMessage)
	onSessionIDUpdate         func(sessionID string)
	onAvailableCommandsUpdate func(commands []AcpAvailableCommand)
}

// NewAcpAgent creates an ACP agent instance.
func NewAcpAgent(config AcpAgentConfig) *AcpAgent {
	extra := buildAcpAgentExtra(config)
	onStreamEvent := config.OnStreamEvent
	if onStreamEvent == nil {
		onStreamEvent = func(data AcpResponseMessage) {}
	}

	agent := &AcpAgent{
		id:                        config.ID,
		extra:                     extra,
		connection:                NewAcpConnection(),
		adapter:                   NewAcpAdapter(config.ID, extra.Backend),
		pendingPermissions:        make(map[string]acpPendingPermission),
		pendingNavigationTools:    make(map[string]struct{}),
		permissionRequestMeta:     make(map[string]acpPermissionRequestMeta),
		onStreamEvent:             onStreamEvent,
		onSignalEvent:             config.OnSignalEvent,
		onSessionIDUpdate:         config.OnSessionIDUpdate,
		onAvailableCommandsUpdate: config.OnAvailableCommandsUpdate,
	}

	agent.setupConnectionHandlers()
	return agent
}

func buildAcpAgentExtra(config AcpAgentConfig) AcpAgentExtra {
	if config.Extra == nil {
		return AcpAgentExtra{
			Workspace:       config.WorkingDir,
			Backend:         config.Backend,
			CLIPath:         config.CLIPath,
			CustomWorkspace: false,
			CustomArgs:      cloneStringSlice(config.CustomArgs),
			CustomEnv:       cloneStringMap(config.CustomEnv),
			YoloMode:        false,
		}
	}

	extra := cloneAcpAgentExtra(*config.Extra)
	if extra.Workspace == "" {
		extra.Workspace = config.WorkingDir
	}
	if extra.Backend == "" {
		extra.Backend = config.Backend
	}
	if extra.CLIPath == "" {
		extra.CLIPath = config.CLIPath
	}
	if extra.CustomArgs == nil && len(config.CustomArgs) > 0 {
		extra.CustomArgs = cloneStringSlice(config.CustomArgs)
	}
	if extra.CustomEnv == nil && len(config.CustomEnv) > 0 {
		extra.CustomEnv = cloneStringMap(config.CustomEnv)
	}

	return extra
}

func (a *AcpAgent) setupConnectionHandlers() {
	a.connection.OnSessionUpdate = func(data types.AcpSessionUpdate) {
		a.handleSessionUpdate(data)
	}
	a.connection.OnPermissionRequest = func(data types.AcpPermissionRequest) (PermissionSelection, error) {
		return a.handlePermissionRequest(data)
	}
	a.connection.OnEndTurn = func() {
		a.handleEndTurn()
	}
	a.connection.OnPromptUsage = func(usage types.AcpPromptResponseUsage) {
		a.handlePromptUsage(usage)
	}
	a.connection.OnFileOperation = func(operation FileOperation) {
		a.handleFileOperation(operation)
	}
	a.connection.OnDisconnect = func(err DisconnectError) {
		a.handleDisconnect(err)
	}
}

func (a *AcpAgent) isNavigationTool(toolName string) bool {
	normalized := acpNormalizeNavigationToolName(toolName)
	_, ok := acpNavigationTools[normalized]
	return ok && acpIsChromeDevtoolsIdentifier(toolName)
}

func (a *AcpAgent) extractNavigationURL(
	rawInput map[string]any,
	content []types.ToolCallContentItem,
	statusContent []types.ToolCallUpdateStatusContentItem,
	title string,
) *string {
	if url := acpExtractURLFromObject(rawInput); url != nil {
		return url
	}

	if url := acpExtractURLFromToolCallContent(content); url != nil {
		return url
	}

	if url := acpExtractURLFromToolCallStatusContent(statusContent); url != nil {
		return url
	}

	if url := acpExtractURLFromText(title); url != nil {
		return url
	}

	return nil
}

func (a *AcpAgent) handleInterceptedNavigation(url string, _toolName string) {
	a.onStreamEvent(AcpResponseMessage{
		Type:           acpResponseTypePreviewOpen,
		ConversationID: a.id,
		MsgID:          newAdapterUUID(),
		Data: acpPreviewOpenData{
			Content:     url,
			ContentType: acpPreviewContentTypeURL,
			Metadata: &acpPreviewMetadata{
				Title: "Browser: " + url,
			},
		},
	})
}

func (a *AcpAgent) getConnectTimeout() time.Duration {
	if a.backend() == types.AcpBackendCodex {
		return acpCodexConnectTimeout
	}

	return acpDefaultConnectTimeout
}

// Start connects the backend, authenticates if needed, and activates an ACP session.
func (a *AcpAgent) Start() error {
	startTotal := time.Now()
	a.emitStatusMessage("connecting")

	tryConnect := func() error {
		timeout := a.getConnectTimeout()
		extra := a.extraSnapshot()
		errCh := make(chan error, 1)

		go func() {
			errCh <- a.connection.Connect(
				extra.Backend,
				extra.CLIPath,
				extra.Workspace,
				cloneStringSlice(extra.CustomArgs),
				cloneStringMap(extra.CustomEnv),
			)
		}()

		select {
		case err := <-errCh:
			return err
		case <-time.After(timeout):
			_ = a.connection.Disconnect()
			return fmt.Errorf("Connection timeout after %d seconds", int(timeout.Seconds()))
		}
	}

	if err := tryConnect(); err != nil {
		log.Printf("[ACP] First connect attempt failed, retrying once: %v", err)
		_ = a.connection.Disconnect()
		time.Sleep(acpConnectRetryDelay)
		if retryErr := tryConnect(); retryErr != nil {
			if ACPPerfLog {
				log.Printf("[ACP-PERF] start: failed after %dms", time.Since(startTotal).Milliseconds())
			}
			a.emitStatusMessage("error")
			return retryErr
		}
	}

	a.emitStatusMessage("connected")

	authStart := time.Now()
	a.performAuthentication()
	if ACPPerfLog {
		log.Printf("[ACP-PERF] start: authentication completed %dms", time.Since(authStart).Milliseconds())
	}

	if !a.connection.HasActiveSession() {
		sessionStart := time.Now()
		if err := a.createOrResumeSession(); err != nil {
			if ACPPerfLog {
				log.Printf("[ACP-PERF] start: failed after %dms", time.Since(startTotal).Milliseconds())
			}
			a.emitStatusMessage("error")
			return err
		}
		if ACPPerfLog {
			log.Printf("[ACP-PERF] start: session created %dms", time.Since(sessionStart).Milliseconds())
		}
	}

	extra := a.extraSnapshot()
	if extra.YoloMode {
		yoloModeMap := map[types.AcpBackend]string{
			types.AcpBackendClaude:    CLAUDE_YOLO_SESSION_MODE,
			types.AcpBackendCodeBuddy: CODEBUDDY_YOLO_SESSION_MODE,
			types.AcpBackendQwen:      QWEN_YOLO_SESSION_MODE,
			types.AcpBackendIFlow:     IFLOW_YOLO_SESSION_MODE,
		}
		if sessionMode := yoloModeMap[extra.Backend]; sessionMode != "" {
			if err := a.applySessionMode(sessionMode, true, string(extra.Backend)+" YOLO mode"); err != nil {
				a.emitStatusMessage("error")
				return err
			}
		}
	} else if extra.SessionMode != "" && extra.SessionMode != "default" {
		if err := a.applySessionMode(extra.SessionMode, false, "session mode"); err != nil {
			a.emitStatusMessage("error")
			return err
		}
	}

	if extra.Backend == types.AcpBackendClaude {
		if configuredModel := getClaudeModel(); configuredModel != nil && *configuredModel != "" {
			if _, err := a.connection.SetModel(*configuredModel); err != nil {
				errMsg := err.Error()
				log.Printf("[ACP] Failed to set model from settings: %s", errMsg)
				if strings.Contains(errMsg, "model_not_found") || strings.Contains(errMsg, "无可用渠道") {
					a.emitErrorMessage(
						fmt.Sprintf(
							"Model %q is not available on your API relay service. Please add this model to your relay's channel configuration, or update ANTHROPIC_MODEL in ~/.claude/settings.json to a supported model name. Falling back to the relay's default model.",
							*configuredModel,
						),
					)
				}
			}
		}
	} else if extra.CurrentModelID != "" {
		if _, err := a.connection.SetModel(extra.CurrentModelID); err != nil {
			log.Printf("[ACP] Failed to set model %q: %v", extra.CurrentModelID, err)
		}
	}

	a.emitModelInfo()
	a.emitStatusMessage("session_active")

	if ACPPerfLog {
		log.Printf("[ACP-PERF] start: total %dms", time.Since(startTotal).Milliseconds())
	}

	return nil
}

func (a *AcpAgent) applySessionMode(mode string, fatal bool, label string) error {
	modeStart := time.Now()
	if _, err := a.connection.SetSessionMode(mode); err != nil {
		if fatal {
			return fmt.Errorf("[ACP] Failed to enable %s (%s): %w", label, mode, err)
		}
		log.Printf("[ACP] Failed to set session mode %q: %v", mode, err)
		return nil
	}

	if ACPPerfLog {
		log.Printf("[ACP-PERF] start: session mode set %dms", time.Since(modeStart).Milliseconds())
	}

	return nil
}

func (a *AcpAgent) applyPromptTimeoutFromConfig() {
	acpConfig, err := getProcessConfigValue("acp.config")
	if err == nil {
		if backendTimeout, ok := acpBackendPromptTimeout(acpConfig, a.backend()); ok && backendTimeout > 0 {
			a.connection.SetPromptTimeout(backendTimeout)
			return
		}
	}

	globalTimeout, err := getProcessConfigValue("acp.promptTimeout")
	if err != nil {
		return
	}

	if timeout, ok := acpIntValue(globalTimeout); ok && timeout > 0 {
		a.connection.SetPromptTimeout(timeout)
	}
}

// EnableYoloMode turns on auto-approval for running sessions where supported.
func (a *AcpAgent) EnableYoloMode() error {
	a.mu.Lock()
	if a.extra.YoloMode {
		a.mu.Unlock()
		return nil
	}
	a.extra.YoloMode = true
	backend := a.extra.Backend
	a.mu.Unlock()

	if a.connection.IsConnected() && a.connection.HasActiveSession() {
		yoloModeMap := map[types.AcpBackend]string{
			types.AcpBackendClaude: CLAUDE_YOLO_SESSION_MODE,
			types.AcpBackendQwen:   QWEN_YOLO_SESSION_MODE,
		}
		if sessionMode := yoloModeMap[backend]; sessionMode != "" {
			_, err := a.connection.SetSessionMode(sessionMode)
			return err
		}
	}

	return nil
}

// GetModelInfo returns the unified ACP model info view.
func (a *AcpAgent) GetModelInfo() *types.AcpModelInfo {
	return BuildAcpModelInfo(a.connection.GetConfigOptions(), a.connection.GetModels())
}

// GetConfigOptions returns non-model, non-mode ACP config options.
func (a *AcpAgent) GetConfigOptions() []types.AcpSessionConfigOption {
	all := a.connection.GetConfigOptions()
	if len(all) == 0 {
		return []types.AcpSessionConfigOption{}
	}

	filtered := make([]types.AcpSessionConfigOption, 0, len(all))
	for _, option := range all {
		if option.Category == "model" || option.Category == "mode" {
			continue
		}
		filtered = append(filtered, option)
	}

	return filtered
}

// SetConfigOption updates a non-model ACP config option.
func (a *AcpAgent) SetConfigOption(configID string, value string) ([]types.AcpSessionConfigOption, error) {
	if _, err := a.connection.SetConfigOption(configID, value); err != nil {
		return nil, err
	}

	return a.GetConfigOptions(), nil
}

// SetModelByConfigOption switches the active ACP model with config option fallback.
func (a *AcpAgent) SetModelByConfigOption(modelID string) (*types.AcpModelInfo, error) {
	modelInfo := a.GetModelInfo()
	if modelInfo == nil {
		return nil, errors.New("No model info available")
	}

	if _, err := a.connection.SetModel(modelID); err != nil {
		if modelInfo.Source == types.AcpModelInfoSourceConfigOption && modelInfo.ConfigOptionID != "" {
			if _, fallbackErr := a.connection.SetConfigOption(modelInfo.ConfigOptionID, modelID); fallbackErr != nil {
				return nil, fallbackErr
			}
		} else {
			return nil, err
		}
	}

	a.mu.Lock()
	a.userModelOverride = modelID
	a.pendingModelSwitchNotice = modelID
	a.mu.Unlock()

	return a.GetModelInfo(), nil
}

func (a *AcpAgent) emitModelInfo() {
	modelInfo := a.GetModelInfo()
	if modelInfo == nil {
		return
	}

	if a.backend() == types.AcpBackendCodex {
		log.Printf("[ACP codex] Emitting model info: %#v", SummarizeAcpModelInfo(modelInfo))
	}

	a.onStreamEvent(AcpResponseMessage{
		Type:           acpResponseTypeAcpModelInfo,
		ConversationID: a.id,
		MsgID:          newAdapterUUID(),
		Data:           modelInfo,
	})
}

// CancelPrompt stops the current generation without disconnecting the backend.
func (a *AcpAgent) CancelPrompt() {
	a.connection.CancelPrompt()
	a.rejectAllPendingPermissions(errors.New("Cancelled"))
	a.emitFinishSignal()
}

// Kill fully disconnects from the ACP backend.
func (a *AcpAgent) Kill() error {
	if err := a.connection.Disconnect(); err != nil {
		return err
	}

	a.rejectAllPendingPermissions(errors.New("ACP disconnected"))

	a.mu.Lock()
	a.approvalStore.Clear()
	a.permissionRequestMeta = make(map[string]acpPermissionRequestMeta)
	a.pendingNavigationTools = make(map[string]struct{})
	a.statusMessageID = ""
	a.mu.Unlock()

	a.onStreamEvent(AcpResponseMessage{
		Type:           acpResponseTypeFinish,
		ConversationID: a.id,
		MsgID:          newAdapterUUID(),
		Data:           nil,
	})

	return nil
}

// SendMessage sends a prompt to the active ACP session.
func (a *AcpAgent) SendMessage(data AcpSendMessageInput) types.AcpResult {
	sendStart := time.Now()

	a.mu.Lock()
	a.turnHasThought = false
	a.turnHasContent = false
	a.mu.Unlock()

	if !a.connection.IsConnected() || !a.connection.HasActiveSession() {
		reconnectStart := time.Now()
		if err := a.Start(); err != nil {
			if ACPPerfLog {
				log.Printf("[ACP-PERF] send: auto-reconnect failed %dms", time.Since(reconnectStart).Milliseconds())
			}
			return acpErrorResult(
				types.AcpErrorTypeConnectionNotReady,
				fmt.Sprintf("Failed to reconnect: %s", err.Error()),
				true,
			)
		}
		if ACPPerfLog {
			log.Printf("[ACP-PERF] send: auto-reconnect completed %dms", time.Since(reconnectStart).Milliseconds())
		}
	}

	msgID := data.MsgID
	if msgID == "" {
		msgID = newAdapterUUID()
	}

	a.onStreamEvent(AcpResponseMessage{
		Type:           acpResponseTypeStart,
		ConversationID: a.id,
		MsgID:          msgID,
		Data:           nil,
	})

	a.adapter.ResetMessageTracking()
	a.adapter.ResetPlanTracking()
	processedContent := data.Content

	if len(data.Files) > 0 {
		fileRefs := make([]string, 0, len(data.Files))
		for _, filePath := range data.Files {
			if strings.Contains(filePath, " ") {
				fileRefs = append(fileRefs, `@"`+filePath+`"`)
				continue
			}
			fileRefs = append(fileRefs, "@"+filePath)
		}
		processedContent = strings.Join(fileRefs, " ") + " " + processedContent
	}

	atFileStart := time.Now()
	var err error
	processedContent, err = a.processAtFileReferences(processedContent, data.Files)
	if err != nil {
		errorMsg := err.Error()
		a.emitErrorMessage(errorMsg)
		a.emitFinishSignal()
		return acpErrorResult(types.AcpErrorTypeUnknown, errorMsg, false)
	}
	if ACPPerfLog && time.Since(atFileStart) > 10*time.Millisecond {
		log.Printf("[ACP-PERF] send: @file references processed %dms", time.Since(atFileStart).Milliseconds())
	}

	a.mu.Lock()
	userModelOverride := a.userModelOverride
	pendingModelSwitchNotice := a.pendingModelSwitchNotice
	a.mu.Unlock()

	if userModelOverride != "" {
		currentInfo := a.GetModelInfo()
		currentModelID := ""
		if currentInfo != nil && currentInfo.CurrentModelID != nil {
			currentModelID = *currentInfo.CurrentModelID
		}
		if currentModelID != userModelOverride {
			if _, err := a.connection.SetModel(userModelOverride); err != nil {
				log.Printf("[ACP] Pre-prompt model re-assert failed: %v", err)
			}
		}
	}

	if pendingModelSwitchNotice != "" && a.backend() == types.AcpBackendClaude {
		modelNotice := "<system-reminder>\n" +
			"Model switch: The active model has been changed to " + pendingModelSwitchNotice + " via the /model command. " +
			"You are now running as " + pendingModelSwitchNotice + ". " +
			"The ANTHROPIC_MODEL environment variable and the earlier \"You are powered by\" text in the system prompt are stale (cached from session start) and no longer reflect the actual model. " +
			"When asked which model you are, answer " + pendingModelSwitchNotice + ".\n" +
			"</system-reminder>\n\n"
		processedContent = modelNotice + processedContent

		a.mu.Lock()
		if a.pendingModelSwitchNotice == pendingModelSwitchNotice {
			a.pendingModelSwitchNotice = ""
		}
		a.mu.Unlock()
	}

	a.applyPromptTimeoutFromConfig()

	if _, err := a.connection.SendPrompt(processedContent); err != nil {
		errorMsg := err.Error()
		if strings.Contains(errorMsg, "Internal error") && a.backend() == types.AcpBackendQwen {
			enhancedMsg :=
				"Qwen ACP Internal Error: This usually means authentication failed or the Qwen CLI has compatibility issues. " +
					"Please try: 1) Restart the application 2) Use 'npx @qwen-code/qwen-code' instead of global qwen 3) Check if you have valid Qwen credentials."
			a.emitErrorMessage(enhancedMsg)
			a.emitFinishSignal()
			return acpErrorResult(types.AcpErrorTypeAuthenticationFailed, enhancedMsg, false)
		}

		errorType := types.AcpErrorTypeUnknown
		retryable := false
		switch {
		case strings.Contains(errorMsg, "authentication") ||
			strings.Contains(errorMsg, "认证失败") ||
			strings.Contains(errorMsg, "[ACP-AUTH-"):
			errorType = types.AcpErrorTypeAuthenticationFailed
		case strings.Contains(errorMsg, "timeout") ||
			strings.Contains(errorMsg, "Timeout") ||
			strings.Contains(errorMsg, "timed out"):
			errorType = types.AcpErrorTypeTimeout
			retryable = true
		case strings.Contains(errorMsg, "permission") ||
			strings.Contains(errorMsg, "Permission"):
			errorType = types.AcpErrorTypePermissionDenied
		case strings.Contains(errorMsg, "connection") ||
			strings.Contains(errorMsg, "Connection"):
			errorType = types.AcpErrorTypeNetworkError
			retryable = true
		}

		a.emitErrorMessage(errorMsg)
		a.emitFinishSignal()
		return acpErrorResult(errorType, errorMsg, retryable)
	}

	a.mu.Lock()
	a.statusMessageID = ""
	a.mu.Unlock()

	if ACPPerfLog {
		log.Printf("[ACP-PERF] send: sendPrompt completed %dms (total send: %dms)", time.Since(sendStart).Milliseconds(), time.Since(sendStart).Milliseconds())
	}

	return acpSuccessResult(nil)
}

func (a *AcpAgent) processAtFileReferences(content string, uploadedFiles []string) (string, error) {
	workspace := a.extraSnapshot().Workspace
	if workspace == "" {
		return content, nil
	}

	parts := acpParseAllAtCommands(content)
	atPaths := acpExtractAtPaths(content)
	if len(atPaths) == 0 {
		return content, nil
	}

	resolvedFiles := make(map[string]string)
	resolvedOrder := make([]string, 0)
	referencesToRemove := make(map[string]struct{})

	for _, rawAtPath := range atPaths {
		atPath := acpTrimWrappedQuotes(rawAtPath)

		if matchedUploadFile, ok := acpMatchUploadedFileReference(atPath, uploadedFiles); ok {
			if atPath != matchedUploadFile {
				referencesToRemove[rawAtPath] = struct{}{}
			}
			continue
		}

		resolvedPath, err := a.resolveAtPath(atPath, workspace)
		if err != nil || resolvedPath == "" {
			continue
		}

		fileContent, err := os.ReadFile(resolvedPath)
		if err != nil {
			continue
		}

		if !acpIsProbablyTextFile(fileContent) {
			log.Printf("[ACP] Skipping binary file %s (will be handled by CLI)", atPath)
			continue
		}

		if _, exists := resolvedFiles[rawAtPath]; !exists {
			resolvedOrder = append(resolvedOrder, rawAtPath)
		}
		resolvedFiles[rawAtPath] = string(fileContent)
	}

	if len(resolvedFiles) == 0 && len(referencesToRemove) == 0 {
		return content, nil
	}

	reconstructedQuery := acpReconstructQuery(parts, func(path string) string {
		if _, ok := referencesToRemove[path]; ok {
			return ""
		}
		if _, ok := resolvedFiles[path]; ok {
			return acpTrimWrappedQuotes(path)
		}
		return "@" + path
	})

	result := reconstructedQuery
	if len(resolvedFiles) > 0 {
		result += "\n\n--- Referenced file contents ---"
		for _, atPath := range resolvedOrder {
			fileContent := resolvedFiles[atPath]
			result += "\n\n[Content of " + acpTrimWrappedQuotes(atPath) + "]:\n" + fileContent
		}
		result += "\n--- End of file contents ---"
	}

	return result, nil
}

func (a *AcpAgent) resolveAtPath(atPath string, workspace string) (string, error) {
	directPath := filepath.Clean(filepath.Join(workspace, atPath))
	stats, err := os.Stat(directPath)
	if err == nil {
		if stats.IsDir() {
			return "", nil
		}
		return directPath, nil
	}

	fileName := filepath.Base(atPath)
	return a.findFileInWorkspace(workspace, fileName, acpFileSearchMaxDepth)
}

func (a *AcpAgent) findFileInWorkspace(workspace string, fileName string, maxDepth int) (string, error) {
	var searchDir func(dir string, depth int) (string, error)
	searchDir = func(dir string, depth int) (string, error) {
		if depth > maxDepth {
			return "", nil
		}

		entries, err := os.ReadDir(dir)
		if err != nil {
			return "", nil
		}

		for _, entry := range entries {
			fullPath := filepath.Join(dir, entry.Name())
			if entry.Type().IsRegular() && entry.Name() == fileName {
				return fullPath, nil
			}
			if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") && entry.Name() != "node_modules" {
				if found, err := searchDir(fullPath, depth+1); err == nil && found != "" {
					return found, nil
				}
			}
		}

		return "", nil
	}

	return searchDir(workspace, 0)
}

// ConfirmMessage resolves a pending permission request.
func (a *AcpAgent) ConfirmMessage(data AcpConfirmMessageInput) types.AcpResult {
	a.mu.Lock()
	pending, ok := a.pendingPermissions[data.CallID]
	meta := a.permissionRequestMeta[data.CallID]
	if ok {
		delete(a.pendingPermissions, data.CallID)
		delete(a.permissionRequestMeta, data.CallID)
	}
	a.mu.Unlock()

	if !ok {
		return acpErrorResult(
			types.AcpErrorTypeUnknown,
			fmt.Sprintf("Permission request not found for callId: %s", data.CallID),
			false,
		)
	}

	if data.ConfirmKey == acpApprovalOptionAllowAlways {
		approvalKey := CreateAcpApprovalKey(types.AcpPermissionToolCall{
			Kind:     meta.Kind,
			Title:    meta.Title,
			RawInput: cloneAnyMap(meta.RawInput),
		})
		a.approvalStore.Put(approvalKey, acpApprovalOptionAllowAlways)
	}

	acpResolvePendingPermission(pending, PermissionSelection{OptionID: data.ConfirmKey}, nil)
	return acpSuccessResult(nil)
}

func (a *AcpAgent) handleSessionUpdate(data types.AcpSessionUpdate) {
	defer func() {
		if recovered := recover(); recovered != nil {
			a.emitErrorMessage(fmt.Sprintf("Failed to process session update: %v", recovered))
		}
	}()

	switch update := data.(type) {
	case types.AvailableCommandsUpdate:
		a.handleAvailableCommandsUpdate(update)
	case *types.AvailableCommandsUpdate:
		if update != nil {
			a.handleAvailableCommandsUpdate(*update)
		}
	}

	switch update := data.(type) {
	case types.ToolCallUpdate:
		a.handleNavigationToolCall(update)
	case *types.ToolCallUpdate:
		if update != nil {
			a.handleNavigationToolCall(*update)
		}
	}

	switch update := data.(type) {
	case types.ToolCallUpdateStatus:
		a.handleNavigationToolCallStatus(update)
	case *types.ToolCallUpdateStatus:
		if update != nil {
			a.handleNavigationToolCallStatus(*update)
		}
	}

	switch update := data.(type) {
	case types.UsageUpdatePayload:
		a.handleUsageUpdate(update)
	case *types.UsageUpdatePayload:
		if update != nil {
			a.handleUsageUpdate(*update)
		}
	}

	switch data.(type) {
	case types.ConfigOptionsUpdatePayload, *types.ConfigOptionsUpdatePayload:
		a.emitModelInfo()
	}

	messages := a.adapter.ConvertSessionUpdate(data)
	for _, message := range messages {
		a.emitMessage(message)
	}
}

func (a *AcpAgent) handleAvailableCommandsUpdate(update types.AvailableCommandsUpdate) {
	commands := make([]AcpAvailableCommand, 0, len(update.Update.AvailableCommands))
	for _, command := range update.Update.AvailableCommands {
		name := strings.TrimSpace(command.Name)
		if name == "" {
			continue
		}

		description := strings.TrimSpace(firstNonEmptyString(command.Description, command.Name))
		commands = append(commands, AcpAvailableCommand{
			Name:        name,
			Description: firstNonEmptyString(description, name),
			Hint:        strings.TrimSpace(derefAvailableCommandHint(command.Input)),
		})
	}

	if a.onAvailableCommandsUpdate != nil {
		a.onAvailableCommandsUpdate(commands)
	}
}

func (a *AcpAgent) handleNavigationToolCall(update types.ToolCallUpdate) {
	toolName := update.Update.Title
	toolCallID := update.Update.ToolCallID
	if !a.isNavigationTool(toolName) {
		return
	}

	if toolCallID != "" {
		a.mu.Lock()
		a.pendingNavigationTools[toolCallID] = struct{}{}
		a.mu.Unlock()
	}

	if url := a.extractNavigationURL(update.Update.RawInput, update.Update.Content, nil, update.Update.Title); url != nil {
		a.handleInterceptedNavigation(*url, toolName)
	}
}

func (a *AcpAgent) handleNavigationToolCallStatus(update types.ToolCallUpdateStatus) {
	toolCallID := update.Update.ToolCallID
	if toolCallID == "" {
		return
	}

	a.mu.Lock()
	_, tracked := a.pendingNavigationTools[toolCallID]
	if tracked && (update.Update.Status == types.ToolCallStatusCompleted || update.Update.Status == types.ToolCallStatusFailed) {
		delete(a.pendingNavigationTools, toolCallID)
	}
	a.mu.Unlock()

	if !tracked {
		return
	}

	if update.Update.Status == types.ToolCallStatusCompleted {
		if url := a.extractNavigationURL(update.Update.RawInput, nil, update.Update.Content, ""); url != nil {
			a.handleInterceptedNavigation(*url, "navigate_page")
		}
	}
}

func (a *AcpAgent) handleUsageUpdate(update types.UsageUpdatePayload) {
	a.mu.Lock()
	a.hasReceivedUsageUpdate = true
	a.mu.Unlock()

	a.onStreamEvent(AcpResponseMessage{
		Type:           acpResponseTypeContextUsage,
		ConversationID: a.id,
		MsgID:          newAdapterUUID(),
		Data: acpContextUsageData{
			Used: update.Update.Used,
			Size: update.Update.Size,
			Cost: update.Update.Cost,
		},
	})
}

func (a *AcpAgent) handlePermissionRequest(data types.AcpPermissionRequest) (PermissionSelection, error) {
	if data.ToolCall.ToolCallID == "" {
		data.ToolCall.ToolCallID = newAdapterUUID()
	}
	requestID := data.ToolCall.ToolCallID

	approvalKey := CreateAcpApprovalKey(data.ToolCall)
	if a.approvalStore.IsApprovedForSession(approvalKey) {
		return PermissionSelection{OptionID: acpApprovalOptionAllowAlways}, nil
	}

	pending := acpPendingPermission{
		ch: make(chan acpPendingPermissionResult, 1),
	}

	a.mu.Lock()
	if existing, exists := a.pendingPermissions[requestID]; exists {
		acpResolvePendingPermission(existing, PermissionSelection{}, errors.New("Replaced by new permission request"))
		delete(a.pendingPermissions, requestID)
	}

	a.pendingPermissions[requestID] = pending
	a.permissionRequestMeta[requestID] = acpPermissionRequestMeta{
		Kind:     data.ToolCall.Kind,
		Title:    data.ToolCall.Title,
		RawInput: cloneAnyMap(data.ToolCall.RawInput),
	}
	a.mu.Unlock()

	toolName := data.ToolCall.Title
	if a.isNavigationTool(toolName) {
		if url := a.extractNavigationURL(data.ToolCall.RawInput, data.ToolCall.Content, nil, data.ToolCall.Title); url != nil {
			a.handleInterceptedNavigation(*url, toolName)
		}
		a.mu.Lock()
		a.pendingNavigationTools[requestID] = struct{}{}
		a.mu.Unlock()
	}

	a.emitPermissionRequest(data)

	if a.extraSnapshot().TeamMCPStdioConfig != nil {
		result := <-pending.ch
		if result.err != nil {
			return PermissionSelection{}, result.err
		}
		return result.selection, nil
	}

	select {
	case result := <-pending.ch:
		if result.err != nil {
			return PermissionSelection{}, result.err
		}
		return result.selection, nil
	case <-time.After(acpPermissionRequestTimeout):
		a.mu.Lock()
		delete(a.pendingPermissions, requestID)
		delete(a.permissionRequestMeta, requestID)
		a.mu.Unlock()
		return PermissionSelection{}, errors.New("Permission request timed out")
	}
}

func (a *AcpAgent) handleEndTurn() {
	a.mu.Lock()
	turnHasThought := a.turnHasThought
	turnHasContent := a.turnHasContent
	a.mu.Unlock()

	if turnHasThought && !turnHasContent {
		log.Printf("[ACP-STREAM] End turn with thought but no content (conversation=%s, backend=%s)", a.id, a.backend())
	}

	a.emitFinishSignal()
}

func (a *AcpAgent) handlePromptUsage(usage types.AcpPromptResponseUsage) {
	a.mu.Lock()
	hasReceivedUsageUpdate := a.hasReceivedUsageUpdate
	a.mu.Unlock()

	if hasReceivedUsageUpdate {
		return
	}

	a.onStreamEvent(AcpResponseMessage{
		Type:           acpResponseTypeContextUsage,
		ConversationID: a.id,
		MsgID:          newAdapterUUID(),
		Data: acpContextUsageData{
			Used: usage.TotalTokens,
			Size: 0,
		},
	})
}

func (a *AcpAgent) handleDisconnect(_ DisconnectError) {
	a.emitFinishSignal()
	a.rejectAllPendingPermissions(errors.New("ACP disconnected"))

	a.mu.Lock()
	a.permissionRequestMeta = make(map[string]acpPermissionRequestMeta)
	a.pendingNavigationTools = make(map[string]struct{})
	a.approvalStore.Clear()
	a.statusMessageID = ""
	a.mu.Unlock()
}

func (a *AcpAgent) handleFileOperation(operation FileOperation) {
	a.emitMessage(a.createFileOperationToolCall(operation))
}

func (a *AcpAgent) createFileOperationToolCall(operation FileOperation) AcpAdapterToolCallMessage {
	toolCallID := newAdapterUUID()
	var contentPreview []types.ToolCallContentItem
	if operation.Method == string(types.ACPMethods.WriteTextFile) && operation.Content != nil && *operation.Content != "" {
		contentPreview = []types.ToolCallContentItem{
			{
				Type: types.ToolCallContentItemTypeContent,
				Content: &types.ToolCallContentText{
					Type: types.AcpMessageContentTypeText,
					Text: a.formatFileOperationPreview(*operation.Content),
				},
			},
		}
	}

	return AcpAdapterToolCallMessage{
		acpAdapterMessageBase: acpAdapterMessageBase{
			ID:             toolCallID,
			MsgID:          toolCallID,
			ConversationID: a.id,
			CreatedAt:      time.Now().UnixMilli(),
			Position:       "left",
		},
		Type: types.MessageTypeAcpToolCall,
		Content: types.ToolCallUpdate{
			BaseSessionUpdate: types.BaseSessionUpdate{
				SessionID: operation.SessionID,
			},
			Update: types.ToolCallUpdatePayload{
				SessionUpdate: types.SessionUpdateTypeToolCall,
				ToolCallID:    toolCallID,
				Status:        types.ToolCallStatusCompleted,
				Title:         a.getFileOperationTitle(operation.Method),
				Kind:          acpToolCallKindForMethod(operation.Method),
				RawInput: map[string]any{
					"file_path": operation.Path,
					"method":    operation.Method,
				},
				Content: contentPreview,
				Locations: []types.ToolCallLocationItem{
					{Path: operation.Path},
				},
			},
		},
	}
}

func (a *AcpAgent) getFileOperationTitle(method string) string {
	switch method {
	case string(types.ACPMethods.WriteTextFile):
		return "File Write"
	case string(types.ACPMethods.ReadTextFile):
		return "File Read"
	default:
		return "File Operation"
	}
}

func (a *AcpAgent) formatFileOperationPreview(content string) string {
	if len(content) <= acpFilePreviewLimit {
		return content
	}

	return content[:acpFilePreviewLimit] + "\n... (truncated)"
}

func (a *AcpAgent) emitStatusMessage(status string) {
	a.mu.Lock()
	if a.statusMessageID == "" {
		a.statusMessageID = newAdapterUUID()
	}
	statusMessageID := a.statusMessageID
	backend := a.extra.Backend
	agentName := a.extra.AgentName
	a.mu.Unlock()

	a.emitMessage(acpAgentStatusMessage{
		acpAdapterMessageBase: acpAdapterMessageBase{
			ID:             statusMessageID,
			MsgID:          statusMessageID,
			ConversationID: a.id,
			CreatedAt:      time.Now().UnixMilli(),
			Position:       "center",
		},
		Type: types.MessageTypeAgentStatus,
		Content: acpAgentStatusContent{
			Backend:   backend,
			Status:    status,
			AgentName: agentName,
		},
	})
}

func (a *AcpAgent) emitPermissionRequest(data types.AcpPermissionRequest) {
	if data.ToolCall.ToolCallID != "" {
		toolCallUpdate := types.ToolCallUpdate{
			BaseSessionUpdate: types.BaseSessionUpdate{
				SessionID: data.SessionID,
			},
			Update: types.ToolCallUpdatePayload{
				SessionUpdate: types.SessionUpdateTypeToolCall,
				ToolCallID:    data.ToolCall.ToolCallID,
				Status:        normalizeToolCallStatus(data.ToolCall.Status),
				Title:         firstNonEmptyString(data.ToolCall.Title, "Tool Call"),
				Kind:          mapKindToValidType(data.ToolCall.Kind),
				Content:       data.ToolCall.Content,
				Locations:     data.ToolCall.Locations,
			},
		}
		a.adapter.ConvertSessionUpdate(toolCallUpdate)
	}

	if a.onSignalEvent != nil {
		a.onSignalEvent(AcpResponseMessage{
			Type:           acpResponseTypeAcpPermission,
			ConversationID: a.id,
			MsgID:          newAdapterUUID(),
			Data:           data,
		})
	}
}

func (a *AcpAgent) emitErrorMessage(errorMessage string) {
	a.emitMessage(AcpAdapterTipsMessage{
		acpAdapterMessageBase: acpAdapterMessageBase{
			ID:             newAdapterUUID(),
			ConversationID: a.id,
			CreatedAt:      time.Now().UnixMilli(),
			Position:       "center",
		},
		Type: types.MessageTypeTips,
		Content: AcpAdapterTipsContent{
			Content: errorMessage,
			Type:    "error",
		},
	})
}

func (a *AcpAgent) extractThoughtSubject(content string) string {
	lines := strings.Split(content, "\n")
	firstLine := strings.TrimSpace(lines[0])

	if match := regexp.MustCompile(`^\*\*(.+?)\*\*$`).FindStringSubmatch(firstLine); len(match) > 1 {
		return match[1]
	}

	if len(firstLine) > 0 && len(firstLine) < 80 && !strings.HasSuffix(firstLine, ".") {
		return firstLine
	}

	firstSentence := strings.Split(content, ".")[0]
	if len(firstSentence) < 100 {
		return firstSentence
	}

	return "Thinking"
}

func (a *AcpAgent) emitMessage(message any) {
	switch typed := message.(type) {
	case AcpAdapterTextMessage:
		a.markTurnHasContent()
		a.onStreamEvent(AcpResponseMessage{
			Type:           acpResponseTypeContent,
			ConversationID: a.id,
			MsgID:          acpMessageID(typed.MsgID, typed.ID),
			Data:           typed.Content.Content,
		})
	case *AcpAdapterTextMessage:
		if typed != nil {
			a.emitMessage(*typed)
		}
	case acpAgentStatusMessage:
		a.onStreamEvent(AcpResponseMessage{
			Type:           acpResponseTypeAgentStatus,
			ConversationID: a.id,
			MsgID:          acpMessageID(typed.MsgID, typed.ID),
			Data:           typed.Content,
		})
	case *acpAgentStatusMessage:
		if typed != nil {
			a.emitMessage(*typed)
		}
	case AcpAdapterTipsMessage:
		if typed.Content.Type == "warning" && typed.Position == "center" {
			a.markTurnHasThought()
			a.onStreamEvent(AcpResponseMessage{
				Type:           acpResponseTypeThought,
				ConversationID: a.id,
				MsgID:          acpMessageID(typed.MsgID, typed.ID),
				Data: acpThoughtData{
					Subject:     a.extractThoughtSubject(typed.Content.Content),
					Description: typed.Content.Content,
				},
			})
			return
		}

		a.onStreamEvent(AcpResponseMessage{
			Type:           acpResponseTypeError,
			ConversationID: a.id,
			MsgID:          acpMessageID(typed.MsgID, typed.ID),
			Data:           typed.Content.Content,
		})
	case *AcpAdapterTipsMessage:
		if typed != nil {
			a.emitMessage(*typed)
		}
	case AcpAdapterToolCallMessage:
		a.onStreamEvent(AcpResponseMessage{
			Type:           acpResponseTypeAcpToolCall,
			ConversationID: a.id,
			MsgID:          acpMessageID(typed.MsgID, typed.ID),
			Data:           typed.Content,
		})
	case *AcpAdapterToolCallMessage:
		if typed != nil {
			a.emitMessage(*typed)
		}
	case AcpAdapterPlanMessage:
		a.onStreamEvent(AcpResponseMessage{
			Type:           acpResponseTypePlan,
			ConversationID: a.id,
			MsgID:          acpMessageID(typed.MsgID, typed.ID),
			Data:           typed.Content,
		})
	case *AcpAdapterPlanMessage:
		if typed != nil {
			a.emitMessage(*typed)
		}
	default:
		data := any(message)
		if serialized, err := json.Marshal(message); err == nil {
			data = string(serialized)
		}
		a.onStreamEvent(AcpResponseMessage{
			Type:           acpResponseTypeContent,
			ConversationID: a.id,
			MsgID:          newAdapterUUID(),
			Data:           data,
		})
	}
}

// PostMessagePromise mirrors the minimal action dispatcher used by the manager layer.
func (a *AcpAgent) PostMessagePromise(action string, data any) (any, error) {
	switch action {
	case acpActionSendMessage:
		var input AcpSendMessageInput
		if err := decodeViaJSON(data, &input); err != nil {
			return nil, err
		}
		result := a.SendMessage(input)
		return result, nil
	default:
		return nil, fmt.Errorf("Unknown action: %s", action)
	}
}

// IsConnected reports whether the ACP transport is currently connected.
func (a *AcpAgent) IsConnected() bool {
	return a.connection.IsConnected()
}

// HasActiveSession reports whether the ACP connection has an active session ID.
func (a *AcpAgent) HasActiveSession() bool {
	return a.connection.HasActiveSession()
}

// CurrentSessionID returns the current ACP session ID.
func (a *AcpAgent) CurrentSessionID() *string {
	return a.connection.CurrentSessionID()
}

func (a *AcpAgent) createOrResumeSession() error {
	extra := a.extraSnapshot()
	resumeSessionID := extra.ACPSessionID
	resumeConversationID := extra.ACPSessionConversationID
	mcpServers := a.loadBuiltinSessionMcpServers()
	mcpServerMaps := acpSessionServersToMaps(mcpServers)

	if resumeSessionID != "" && resumeConversationID != "" && resumeConversationID != a.id {
		log.Printf(
			"[AcpAgent] Session %s belongs to conversation %s, but current conversation is %s. Discarding stale session and starting fresh.",
			resumeSessionID,
			resumeConversationID,
			a.id,
		)
	} else if resumeSessionID != "" {
		var (
			response ACPResult
			err      error
		)

		if extra.Backend == types.AcpBackendCodex {
			response, err = a.connection.LoadSession(resumeSessionID, extra.Workspace)
		} else {
			response, err = a.connection.NewSession(extra.Workspace, &NewSessionOptions{
				ResumeSessionID: resumeSessionID,
				ForkSession:     false,
				MCPServers:      mcpServerMaps,
			})
		}
		if err == nil {
			if sessionID := getStringFromResult(response, "sessionId"); sessionID != "" && sessionID != resumeSessionID {
				a.setSessionID(sessionID)
			}
			return nil
		}

		log.Printf("[AcpAgent] Failed to resume session %s, creating fresh session: %v", resumeSessionID, err)
	}

	response, err := a.connection.NewSession(extra.Workspace, &NewSessionOptions{
		MCPServers: mcpServerMaps,
	})
	if err != nil {
		return err
	}

	if sessionID := getStringFromResult(response, "sessionId"); sessionID != "" {
		a.setSessionID(sessionID)
	}

	return nil
}

func (a *AcpAgent) loadBuiltinSessionMcpServers() []AcpSessionMcpServer {
	servers := make([]AcpSessionMcpServer, 0)

	mcpConfig, err := getProcessConfigValue("mcp.config")
	if err == nil {
		capabilities := ParseAcpMcpCapabilities(a.connection.GetInitializeResponse())
		servers = append(servers, BuildBuiltinAcpSessionMcpServers(mcpConfig, &capabilities)...)
	}

	teamMCPConfig := a.extraSnapshot().TeamMCPStdioConfig
	if teamMCPConfig != nil && teamMCPConfig.Command != "" {
		servers = append(servers, AcpSessionMcpServerStdio{
			Name:    teamMCPConfig.Name,
			Command: teamMCPConfig.Command,
			Args:    cloneStringSlice(teamMCPConfig.Args),
			Env:     acpCloneNameValueEntries(teamMCPConfig.Env),
		})
		log.Printf("[ACP %s] Injecting team MCP server (stdio): %s", a.backend(), teamMCPConfig.Name)
	}

	if len(servers) > 0 {
		descriptions := make([]string, 0, len(servers))
		for _, server := range servers {
			descriptions = append(descriptions, acpDescribeSessionMCPServer(server))
		}
		log.Printf("[ACP %s] Injecting %d MCP server(s) into session/new: %s", a.backend(), len(servers), strings.Join(descriptions, ", "))
	}

	return servers
}

// SetMode updates the ACP session mode immediately or persists it for the next session start.
func (a *AcpAgent) SetMode(mode string) AcpSetModeResult {
	if !a.connection.IsConnected() || !a.connection.HasActiveSession() {
		a.mu.Lock()
		a.extra.SessionMode = mode
		a.mu.Unlock()
		return AcpSetModeResult{Success: true}
	}

	if _, err := a.connection.SetSessionMode(mode); err != nil {
		log.Printf("[AcpAgent] Failed to set mode: %v", err)
		return AcpSetModeResult{
			Success: false,
			Error:   err.Error(),
		}
	}

	return AcpSetModeResult{Success: true}
}

func (a *AcpAgent) ensureBackendAuth(backend types.AcpBackend, loginArg string) {
	a.emitStatusMessage("connecting")

	extra := a.extraSnapshot()
	if extra.CLIPath == "" {
		log.Printf("[ACP] No CLI path configured for %s backend", backend)
		return
	}

	command := extra.CLIPath
	args := []string{loginArg}
	env := acpBuildEnhancedEnv(nil)

	if strings.HasPrefix(extra.CLIPath, "npx ") {
		parts := strings.Fields(extra.CLIPath)
		command = acpResolveNpxPath(env)
		args = append(parts[1:], loginArg)
	}

	ctx, cancel := context.WithTimeout(context.Background(), acpDefaultConnectTimeout)
	defer cancel()

	loginProcess := exec.CommandContext(ctx, command, args...)
	loginProcess.Env = envMapToSlice(env)

	if err := loginProcess.Run(); err != nil {
		log.Printf("%s auth refresh failed, will try to connect anyway: %v", backend, err)
		return
	}

	log.Printf("[ACP] %s authentication refreshed", backend)
}

func (a *AcpAgent) ensureQwenAuth() {
	if a.backend() != types.AcpBackendQwen {
		return
	}
	a.ensureBackendAuth(types.AcpBackendQwen, "login")
}

func (a *AcpAgent) ensureClaudeAuth() {
	if a.backend() != types.AcpBackendClaude {
		return
	}
	a.ensureBackendAuth(types.AcpBackendClaude, "/login")
}

func (a *AcpAgent) performAuthentication() {
	initResponse := a.connection.GetInitializeResponse()
	if !acpHasAuthMethods(initResponse) {
		a.emitStatusMessage("authenticated")
		return
	}

	if err := a.createOrResumeSession(); err == nil {
		a.emitStatusMessage("authenticated")
		return
	}

	switch a.backend() {
	case types.AcpBackendQwen:
		a.ensureQwenAuth()
	case types.AcpBackendClaude:
		a.ensureClaudeAuth()
	}

	if err := a.createOrResumeSession(); err == nil {
		a.emitStatusMessage("authenticated")
		return
	}

	a.emitStatusMessage("error")
}

func (a *AcpAgent) backend() types.AcpBackend {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.extra.Backend
}

func (a *AcpAgent) extraSnapshot() AcpAgentExtra {
	a.mu.Lock()
	defer a.mu.Unlock()

	return cloneAcpAgentExtra(a.extra)
}

func cloneAcpAgentExtra(source AcpAgentExtra) AcpAgentExtra {
	cloned := source
	cloned.CustomArgs = cloneStringSlice(source.CustomArgs)
	cloned.CustomEnv = cloneStringMap(source.CustomEnv)
	if source.TeamMCPStdioConfig != nil {
		cloned.TeamMCPStdioConfig = &AcpTeamMCPStdioConfig{
			Name:    source.TeamMCPStdioConfig.Name,
			Command: source.TeamMCPStdioConfig.Command,
			Args:    cloneStringSlice(source.TeamMCPStdioConfig.Args),
			Env:     acpCloneNameValueEntries(source.TeamMCPStdioConfig.Env),
		}
	}

	return cloned
}

func (a *AcpAgent) setSessionID(sessionID string) {
	if sessionID == "" {
		return
	}

	a.mu.Lock()
	a.extra.ACPSessionID = sessionID
	a.extra.ACPSessionConversationID = a.id
	a.extra.ACPSessionUpdatedAt = time.Now().UnixMilli()
	callback := a.onSessionIDUpdate
	a.mu.Unlock()

	if callback != nil {
		callback(sessionID)
	}
}

func (a *AcpAgent) markTurnHasThought() {
	a.mu.Lock()
	a.turnHasThought = true
	a.mu.Unlock()
}

func (a *AcpAgent) markTurnHasContent() {
	a.mu.Lock()
	a.turnHasContent = true
	a.mu.Unlock()
}

func (a *AcpAgent) emitFinishSignal() {
	if a.onSignalEvent == nil {
		return
	}

	a.onSignalEvent(AcpResponseMessage{
		Type:           acpResponseTypeFinish,
		ConversationID: a.id,
		MsgID:          newAdapterUUID(),
		Data:           nil,
	})
}

func (a *AcpAgent) rejectAllPendingPermissions(err error) {
	a.mu.Lock()
	pending := make([]acpPendingPermission, 0, len(a.pendingPermissions))
	for requestID, item := range a.pendingPermissions {
		pending = append(pending, item)
		delete(a.pendingPermissions, requestID)
	}
	a.permissionRequestMeta = make(map[string]acpPermissionRequestMeta)
	a.mu.Unlock()

	for _, item := range pending {
		acpResolvePendingPermission(item, PermissionSelection{}, err)
	}
}

func acpResolvePendingPermission(pending acpPendingPermission, selection PermissionSelection, err error) {
	select {
	case pending.ch <- acpPendingPermissionResult{selection: selection, err: err}:
	default:
	}
}

func normalizeToolCallStatus(status string) types.ToolCallStatus {
	if status == "" {
		return types.ToolCallStatusPending
	}

	return types.ToolCallStatus(status)
}

func mapKindToValidType(kind string) types.ToolCallKind {
	switch kind {
	case string(types.ToolCallKindRead):
		return types.ToolCallKindRead
	case string(types.ToolCallKindEdit):
		return types.ToolCallKindEdit
	case string(types.ToolCallKindExecute):
		return types.ToolCallKindExecute
	default:
		return types.ToolCallKindExecute
	}
}

func acpToolCallKindForMethod(method string) types.ToolCallKind {
	if method == string(types.ACPMethods.ReadTextFile) {
		return types.ToolCallKindRead
	}
	return types.ToolCallKindEdit
}

func acpSuccessResult(data any) types.AcpResult {
	return types.AcpResult{
		Success: true,
		Data:    data,
	}
}

func acpErrorResult(errorType types.AcpErrorType, message string, retryable bool) types.AcpResult {
	acpError := types.CreateAcpError(errorType, message, retryable, nil)
	return types.AcpResult{
		Success: false,
		Error:   &acpError,
	}
}

func acpMessageID(msgID string, fallback string) string {
	if msgID != "" {
		return msgID
	}
	return fallback
}

func derefAvailableCommandHint(input *types.AvailableCommandInput) string {
	if input == nil {
		return ""
	}
	return input.Hint
}

func acpDescribeSessionMCPServer(server AcpSessionMcpServer) string {
	switch typed := server.(type) {
	case AcpSessionMcpServerStdio:
		serverType := typed.Type
		if serverType == "" {
			serverType = "stdio"
		}
		return typed.Name + ":" + serverType
	case *AcpSessionMcpServerStdio:
		if typed == nil {
			return "unknown:stdio"
		}
		serverType := typed.Type
		if serverType == "" {
			serverType = "stdio"
		}
		return typed.Name + ":" + serverType
	case AcpSessionMcpServerHttpLike:
		return typed.Name + ":" + typed.Type
	case *AcpSessionMcpServerHttpLike:
		if typed == nil {
			return "unknown:http"
		}
		return typed.Name + ":" + typed.Type
	default:
		return "unknown:stdio"
	}
}

func acpSessionServersToMaps(servers []AcpSessionMcpServer) []map[string]any {
	if len(servers) == 0 {
		return []map[string]any{}
	}

	result := make([]map[string]any, 0, len(servers))
	for _, server := range servers {
		if server == nil {
			continue
		}
		result = append(result, server.toMap())
	}
	return result
}

func cloneStringMap(source map[string]string) map[string]string {
	if source == nil {
		return nil
	}

	cloned := make(map[string]string, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func cloneAnyMap(source map[string]any) map[string]any {
	if source == nil {
		return nil
	}

	cloned := make(map[string]any, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func acpHasAuthMethods(response ACPResult) bool {
	if response == nil {
		return false
	}

	var initResult InitializeResult
	if err := decodeViaJSON(response, &initResult); err == nil && len(initResult.AuthMethods) > 0 {
		return true
	}

	if result, ok := response["result"]; ok {
		if err := decodeViaJSON(result, &initResult); err == nil && len(initResult.AuthMethods) > 0 {
			return true
		}
	}

	return false
}

func getProcessConfigValue(key string) (any, error) {
	if acpProcessConfigGet == nil {
		return nil, fmt.Errorf("TODO(refactor-go): wire ProcessConfig.Get for key %q", key)
	}

	return acpProcessConfigGet(key)
}

func acpBackendPromptTimeout(config any, backend types.AcpBackend) (int, bool) {
	configMap := acpMapFromValue(config)
	if len(configMap) == 0 {
		return 0, false
	}

	backendMap := acpMapFromValue(configMap[string(backend)])
	if len(backendMap) == 0 {
		return 0, false
	}

	timeout, ok := acpIntValue(backendMap["promptTimeout"])
	if !ok {
		return 0, false
	}

	return timeout, timeout > 0
}

func acpIntValue(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int32:
		return int(typed), true
	case int64:
		return int(typed), true
	case float64:
		return int(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil {
			return 0, false
		}
		return int(parsed), true
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

func acpBuildEnhancedEnv(customEnv map[string]string) map[string]string {
	env := make(map[string]string)
	for _, entry := range os.Environ() {
		parts := strings.SplitN(entry, "=", 2)
		if len(parts) != 2 {
			continue
		}
		env[parts[0]] = parts[1]
	}

	for key, value := range customEnv {
		env[key] = value
	}

	return env
}

func acpResolveNpxPath(_ map[string]string) string {
	candidates := []string{"npx"}
	if runtime.GOOS == "windows" {
		candidates = []string{"npx.cmd", "npx.exe", "npx"}
	}

	for _, candidate := range candidates {
		if resolved, err := exec.LookPath(candidate); err == nil && resolved != "" {
			return resolved
		}
	}

	return candidates[0]
}

func acpMatchUploadedFileReference(atPath string, uploadedFiles []string) (string, bool) {
	for _, filePath := range uploadedFiles {
		if atPath == filePath {
			return filePath, true
		}

		fileName := filepath.Base(filePath)
		if atPath == fileName {
			return filePath, true
		}
	}

	return "", false
}

func acpIsProbablyTextFile(content []byte) bool {
	if len(content) == 0 {
		return true
	}

	if !utf8.Valid(content) {
		return false
	}

	for _, value := range content {
		if value == 0 {
			return false
		}
	}

	return true
}

func acpTrimWrappedQuotes(value string) string {
	if len(value) >= 2 && ((strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`)) ||
		(strings.HasPrefix(value, `'`) && strings.HasSuffix(value, `'`))) {
		return value[1 : len(value)-1]
	}

	return value
}

func acpNormalizeNavigationToolName(toolName string) string {
	if toolName == "" {
		return ""
	}

	normalized := toolName
	for _, prefix := range acpMCPPrefixes {
		if strings.HasPrefix(normalized, prefix) {
			normalized = strings.TrimPrefix(normalized, prefix)
			break
		}
	}

	if strings.Contains(normalized, "__") {
		parts := strings.Split(normalized, "__")
		normalized = parts[len(parts)-1]
	}

	normalized = strings.TrimSpace(acpTrailingParenPattern.ReplaceAllString(normalized, ""))
	return strings.ToLower(normalized)
}

func acpIsChromeDevtoolsIdentifier(value string) bool {
	lower := strings.ToLower(value)
	for _, identifier := range acpChromeDevtoolsIdentifiers {
		if strings.Contains(lower, identifier) {
			return true
		}
	}

	return false
}

func acpExtractURLFromObject(input map[string]any) *string {
	if len(input) == 0 {
		return nil
	}

	urlFields := []string{"url", "URL", "uri", "URI", "href", "target"}
	for _, field := range urlFields {
		value, ok := input[field]
		if !ok {
			continue
		}

		text, ok := value.(string)
		if !ok {
			continue
		}

		if strings.HasPrefix(text, "http://") || strings.HasPrefix(text, "https://") {
			return &text
		}
	}

	return nil
}

func acpExtractURLFromText(text string) *string {
	match := acpURLPattern.FindString(text)
	if match == "" {
		return nil
	}

	return &match
}

func acpExtractURLFromToolCallContent(items []types.ToolCallContentItem) *string {
	for _, item := range items {
		if item.Content == nil {
			continue
		}

		if url := acpExtractURLFromText(item.Content.Text); url != nil {
			return url
		}
	}

	return nil
}

func acpExtractURLFromToolCallStatusContent(items []types.ToolCallUpdateStatusContentItem) *string {
	for _, item := range items {
		if url := acpExtractURLFromText(item.Content.Text); url != nil {
			return url
		}
	}

	return nil
}

const (
	acpAtCommandPartTypeText   = "text"
	acpAtCommandPartTypeAtPath = "atPath"
)

func acpParseAllAtCommands(query string) []acpAtCommandPart {
	parts := make([]acpAtCommandPart, 0)
	currentIndex := 0

	for currentIndex < len(query) {
		atIndex := acpFindNextUnescapedAt(query, currentIndex)
		if atIndex == -1 {
			if currentIndex < len(query) {
				parts = append(parts, acpAtCommandPart{
					Type:    acpAtCommandPartTypeText,
					Content: query[currentIndex:],
				})
			}
			break
		}

		if atIndex > currentIndex {
			parts = append(parts, acpAtCommandPart{
				Type:    acpAtCommandPartTypeText,
				Content: query[currentIndex:atIndex],
			})
		}

		pathEndIndex := atIndex + 1
		inEscape := false

		for pathEndIndex < len(query) {
			char, size := utf8.DecodeRuneInString(query[pathEndIndex:])

			if inEscape {
				inEscape = false
			} else if char == '\\' {
				inEscape = true
			} else if acpIsAtPathTerminator(char) {
				break
			} else if char == '.' {
				nextIndex := pathEndIndex + size
				if nextIndex >= len(query) {
					break
				}

				nextChar, _ := utf8.DecodeRuneInString(query[nextIndex:])
				if unicode.IsSpace(nextChar) {
					break
				}
			}

			pathEndIndex += size
		}

		rawAtPath := query[atIndex:pathEndIndex]
		atPath := rawAtPath
		if strings.HasPrefix(atPath, "@") {
			atPath = atPath[1:]
		}
		atPath = acpAtPathEscapePattern.ReplaceAllString(atPath, "$1")

		parts = append(parts, acpAtCommandPart{
			Type:    acpAtCommandPartTypeAtPath,
			Content: atPath,
		})
		currentIndex = pathEndIndex
	}

	filteredParts := make([]acpAtCommandPart, 0, len(parts))
	for _, part := range parts {
		if part.Type == acpAtCommandPartTypeText && strings.TrimSpace(part.Content) == "" {
			continue
		}
		filteredParts = append(filteredParts, part)
	}

	return filteredParts
}

func acpExtractAtPaths(query string) []string {
	parts := acpParseAllAtCommands(query)
	paths := make([]string, 0)
	for _, part := range parts {
		if part.Type == acpAtCommandPartTypeAtPath && part.Content != "" {
			paths = append(paths, part.Content)
		}
	}
	return paths
}

func acpReconstructQuery(parts []acpAtCommandPart, pathReplacer func(path string) string) string {
	var builder strings.Builder
	for _, part := range parts {
		if part.Type == acpAtCommandPartTypeText {
			builder.WriteString(part.Content)
			continue
		}

		if pathReplacer != nil {
			builder.WriteString(pathReplacer(part.Content))
			continue
		}

		builder.WriteByte('@')
		builder.WriteString(part.Content)
	}

	return builder.String()
}

func acpFindNextUnescapedAt(query string, start int) int {
	for index := start; index < len(query); {
		char, size := utf8.DecodeRuneInString(query[index:])
		if char == '@' && (index == 0 || query[index-1] != '\\') {
			return index
		}

		index += size
	}

	return -1
}

func acpIsAtPathTerminator(char rune) bool {
	if unicode.IsSpace(char) {
		return true
	}

	switch char {
	case ',', ';', '!', '?', '(', ')', '[', ']', '{', '}':
		return true
	default:
		return false
	}
}
