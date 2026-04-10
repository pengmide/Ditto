/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	commonadapter "ditto-golang/src/common/adapter"
	commonchat "ditto-golang/src/common/chat"
	types "ditto-golang/src/common/types"
	"ditto-golang/src/process/agent/acp"
	processutils "ditto-golang/src/process/utils"
)

// TODO(refactor-go): Replace the file-local mirrors below with the concrete Go
// versions of the following shared files once they are migrated:
// - src/common/chat/chatLib.ts
// - src/common/chat/slash/types.ts
// - src/common/adapter/ipcBridge.ts
// - src/common/config/constants.ts
// - src/common/types/codex/codexModes.ts
// - src/process/task/codexConfig.ts
//
// TODO(refactor-go): This file intentionally keeps database/config/event-bus
// integration points as comments. The following external dependencies are part
// of the 1:1 manager behavior, but are out of scope for this single-file pass:
// - process/utils/initStorage.ProcessConfig
// - process/utils/message.addMessage / addOrUpdateMessage / nextTickToLocalFinish
// - process/utils/previewUtils.handlePreviewOpenEvent
// - process/utils/mainLogger
// - process/channels/agent/ChannelEventBus
// - process/team/teamEventBus
// - common/adapter/ipcBridge
// - process/services/database.getDatabase
// - process/services/cron/cronBusyGuard
// - process/services/cron/SkillSuggestWatcher
// - process/extensions.ExtensionRegistry
// - process/task/agentUtils.prepareFirstMessageWithSkillsIndex
// - process/task/MessageMiddleware.extractTextFromMessage / processCronInMessage

var acpManagerPerfLog = os.Getenv("ACP_PERF") == "1"

const (
	acpManagerType                    = "acp"
	acpManagerStatusPending           = "pending"
	acpManagerStatusRunning           = "running"
	acpManagerStatusFinished          = "finished"
	acpManagerDefaultMode             = "default"
	acpManagerYoloMode                = "yolo"
	acpManagerBypassPermissionsMode   = "bypassPermissions"
	acpManagerCodexFullAutoNoSandbox  = "yoloNoSandbox"
	acpManagerRequestTraceType        = "request_trace"
	acpManagerThinkingType            = "thinking"
	acpManagerContentType             = "content"
	acpManagerThoughtType             = "thought"
	acpManagerFinishType              = "finish"
	acpManagerAgentStatusType         = "agent_status"
	acpManagerPermissionType          = "acp_permission"
	acpManagerModelInfoType           = "acp_model_info"
	acpManagerContextUsageType        = "acp_context_usage"
	acpManagerPreviewOpenType         = "preview_open"
	acpManagerAcpToolCallType         = "acp_tool_call"
	acpManagerPlanType                = "plan"
	acpManagerStartType               = "start"
	acpManagerSlashUpdatedType        = "slash_commands_updated"
	acpManagerSystemType              = "system"
	acpManagerErrorType               = "error"
	acpManagerUserContentType         = "user_content"
	acpManagerFilesMarker             = "[[AION_FILES]]"
	acpManagerStreamDBFlushIntervalMs = 120 * time.Millisecond
	acpManagerKillGracePeriod         = 500 * time.Millisecond
	acpManagerKillHardTimeout         = 1500 * time.Millisecond
)

// TODO(refactor-go): Replace with task/codexConfig.CodexSandboxMode once that
// file is migrated.
type CodexSandboxMode string

const (
	CodexSandboxModeReadOnly         CodexSandboxMode = "read-only"
	CodexSandboxModeWorkspaceWrite   CodexSandboxMode = "workspace-write"
	CodexSandboxModeDangerFullAccess CodexSandboxMode = "danger-full-access"
)

// TODO(refactor-go): Replace with shared slash command type.
type SlashCommandItem struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Hint        string `json:"hint,omitempty"`
	Kind        string `json:"kind"`
	Source      string `json:"source"`
}

// TODO(refactor-go): Replace with common/chat/chatLib CronMessageMeta.
type CronMessageMeta map[string]any

// TODO(refactor-go): Replace with task/IAgentManager.AgentKillReason.
type AgentKillReason string

const (
	AgentKillReasonIdleTimeout AgentKillReason = "idle_timeout"
)

// TODO(refactor-go): Replace with shared confirmation shape used by
// BaseAgentManager once that Go file is implemented.
type AcpManagerConfirmationOption struct {
	Label string                    `json:"label"`
	Value types.AcpPermissionOption `json:"value"`
}

type AcpManagerConfirmation struct {
	Title       string                         `json:"title"`
	Action      string                         `json:"action"`
	ID          string                         `json:"id"`
	Description string                         `json:"description"`
	CallID      string                         `json:"callId"`
	Options     []AcpManagerConfirmationOption `json:"options"`
}

// TODO(refactor-go): Replace with concrete TMessage mirror from chatLib.
type AcpManagerTextMessage struct {
	ID             string `json:"id"`
	MsgID          string `json:"msg_id"`
	Type           string `json:"type"`
	Position       string `json:"position"`
	ConversationID string `json:"conversation_id"`
	Content        string `json:"content"`
	Status         string `json:"status,omitempty"`
	CreatedAt      int64  `json:"createdAt"`
	Hidden         bool   `json:"hidden,omitempty"`
}

// AcpManagerResponseMessage stays aliased to the shared ACP stream payload so
// the task layer matches the detector/connection transport data shape.
type AcpManagerResponseMessage = acp.AcpResponseMessage

type AcpAgentManagerData struct {
	Workspace           string            `json:"workspace,omitempty"`
	Backend             types.AcpBackend  `json:"backend"`
	CLIPath             string            `json:"cliPath,omitempty"`
	CustomWorkspace     bool              `json:"customWorkspace,omitempty"`
	ConversationID      string            `json:"conversation_id"`
	CustomAgentID       string            `json:"customAgentId,omitempty"`
	AgentName           string            `json:"agentName,omitempty"`
	PresetContext       string            `json:"presetContext,omitempty"`
	EnabledSkills       []string          `json:"enabledSkills,omitempty"`
	YoloMode            *bool             `json:"yoloMode,omitempty"`
	ACPSessionID        string            `json:"acpSessionId,omitempty"`
	ACPSessionUpdatedAt int64             `json:"acpSessionUpdatedAt,omitempty"`
	SessionMode         string            `json:"sessionMode,omitempty"`
	CurrentModelID      string            `json:"currentModelId,omitempty"`
	SandboxMode         CodexSandboxMode  `json:"sandboxMode,omitempty"`
	TeamMCPStdioConfig  map[string]any    `json:"teamMcpStdioConfig,omitempty"`
	CustomEnv           map[string]string `json:"customEnv,omitempty"`
}

type BufferedStreamTextMessage struct {
	ConversationID string
	Backend        types.AcpBackend
	Message        AcpManagerTextMessage
	Timer          *time.Timer
}

type AcpAgentManagerSendMessageInput struct {
	Content  string          `json:"content"`
	Files    []string        `json:"files,omitempty"`
	MsgID    string          `json:"msg_id,omitempty"`
	CronMeta CronMessageMeta `json:"cronMeta,omitempty"`
	Hidden   bool            `json:"hidden,omitempty"`
	Silent   bool            `json:"silent,omitempty"`
}

type AcpAgentManagerSendMessageResult struct {
	Success bool   `json:"success"`
	Msg     string `json:"msg,omitempty"`
	Message string `json:"message,omitempty"`
}

type AcpAgentManagerModeState struct {
	Mode        string `json:"mode"`
	Initialized bool   `json:"initialized"`
}

type AcpAgentManagerSetModeData struct {
	Mode string `json:"mode"`
}

type AcpAgentManagerSetModeResult struct {
	Success bool                        `json:"success"`
	Msg     string                      `json:"msg,omitempty"`
	Data    *AcpAgentManagerSetModeData `json:"data,omitempty"`
}

type acpManagerThinkingStatus string

const (
	acpManagerThinkingStateThinking acpManagerThinkingStatus = "thinking"
	acpManagerThinkingStateDone     acpManagerThinkingStatus = "done"
)

type acpManagerThinkingPayload struct {
	Content  string                   `json:"content"`
	Duration *int64                   `json:"duration,omitempty"`
	Status   acpManagerThinkingStatus `json:"status"`
}

type acpManagerContextUsage struct {
	Used int `json:"used"`
	Size int `json:"size"`
}

type acpManagerThoughtData struct {
	Subject     string `json:"subject,omitempty"`
	Description string `json:"description,omitempty"`
}

type AcpAgentManager struct {
	mu sync.Mutex

	// TODO(refactor-go): Embed BaseAgentManager once golang/src/process/task/
	// BaseAgentManager.go is migrated. This file keeps the minimum state locally
	// so the ACP-specific behavior remains visible and 1:1.
	Type           string
	Workspace      string
	ConversationID string
	Status         string
	LastActivityAt int64

	agent *acp.AcpAgent

	bootstrapStarted bool
	bootstrapDone    chan struct{}
	bootstrapErr     error
	bootstrapping    bool

	isFirstMessage   bool
	options          AcpAgentManagerData
	currentMode      string
	persistedModelID string
	yoloMode         bool

	currentMsgID      string
	currentMsgContent string

	thinkingMsgID        string
	thinkingStartTime    int64
	thinkingContent      string
	thinkingDBFlushTimer *time.Timer

	acpAvailableSlashCommands []SlashCommandItem
	acpAvailableSlashWaiters  []chan []SlashCommandItem

	bufferedStreamTextMessages map[string]*BufferedStreamTextMessage
	confirmations              []AcpManagerConfirmation
}

func NewAcpAgentManager(data AcpAgentManagerData) *AcpAgentManager {
	currentMode := data.SessionMode
	if currentMode == "" {
		currentMode = acpManagerDefaultMode
	}

	manager := &AcpAgentManager{
		Type:                       acpManagerType,
		Workspace:                  data.Workspace,
		ConversationID:             data.ConversationID,
		Status:                     acpManagerStatusPending,
		LastActivityAt:             time.Now().UnixMilli(),
		bootstrapDone:              make(chan struct{}),
		isFirstMessage:             true,
		options:                    cloneAcpAgentManagerData(data),
		currentMode:                currentMode,
		persistedModelID:           data.CurrentModelID,
		yoloMode:                   boolValue(data.YoloMode),
		acpAvailableSlashCommands:  make([]SlashCommandItem, 0),
		acpAvailableSlashWaiters:   make([]chan []SlashCommandItem, 0),
		bufferedStreamTextMessages: make(map[string]*BufferedStreamTextMessage),
		confirmations:              make([]AcpManagerConfirmation, 0),
	}

	if manager.yoloMode || manager.isYoloMode(currentMode) {
		manager.yoloMode = true
	}

	return manager
}

func (m *AcpAgentManager) GetConfirmations() []AcpManagerConfirmation {
	m.mu.Lock()
	defer m.mu.Unlock()

	return cloneConfirmations(m.confirmations)
}

func (m *AcpAgentManager) makeStreamBufferKey(message AcpManagerTextMessage) string {
	msgID := message.MsgID
	if msgID == "" {
		msgID = message.ID
	}

	return fmt.Sprintf("%s:%s", message.ConversationID, msgID)
}

func (m *AcpAgentManager) queueBufferedStreamTextMessage(message AcpManagerTextMessage, backend types.AcpBackend) {
	key := m.makeStreamBufferKey(message)

	m.mu.Lock()
	defer m.mu.Unlock()

	existing := m.bufferedStreamTextMessages[key]
	if existing != nil {
		existing.Message.Content += message.Content
		return
	}

	buffered := &BufferedStreamTextMessage{
		ConversationID: message.ConversationID,
		Backend:        backend,
		Message:        message,
	}
	buffered.Timer = time.AfterFunc(acpManagerStreamDBFlushIntervalMs, func() {
		m.flushBufferedStreamTextMessage(key)
	})

	m.bufferedStreamTextMessages[key] = buffered
}

func (m *AcpAgentManager) flushBufferedStreamTextMessage(key string) {
	m.mu.Lock()
	buffered := m.bufferedStreamTextMessages[key]
	if buffered == nil {
		m.mu.Unlock()
		return
	}

	delete(m.bufferedStreamTextMessages, key)
	timer := buffered.Timer
	m.mu.Unlock()

	if timer != nil {
		timer.Stop()
	}

	message := m.buildBufferedAssistantMessage(buffered.Message)
	backendValue := string(buffered.Backend)
	processutils.AddOrUpdateMessage(buffered.ConversationID, message, &backendValue)
}

func (m *AcpAgentManager) flushBufferedStreamTextMessages() {
	m.mu.Lock()
	if len(m.bufferedStreamTextMessages) == 0 {
		m.mu.Unlock()
		return
	}

	keys := make([]string, 0, len(m.bufferedStreamTextMessages))
	for key := range m.bufferedStreamTextMessages {
		keys = append(keys, key)
	}
	m.mu.Unlock()

	for _, key := range keys {
		m.flushBufferedStreamTextMessage(key)
	}
}

func (m *AcpAgentManager) InitAgent(data *AcpAgentManagerData) (*acp.AcpAgent, error) {
	m.mu.Lock()
	if m.agent != nil {
		agent := m.agent
		m.mu.Unlock()
		return agent, nil
	}

	if m.bootstrapStarted {
		done := m.bootstrapDone
		m.mu.Unlock()
		<-done

		m.mu.Lock()
		defer m.mu.Unlock()
		return m.agent, m.bootstrapErr
	}

	m.bootstrapStarted = true
	m.bootstrapping = true
	m.bootstrapDone = make(chan struct{})
	m.mu.Unlock()

	source := m.options
	if data != nil {
		source = cloneAcpAgentManagerData(*data)
	}

	agent, err := m.initAgentOnce(source)

	m.mu.Lock()
	m.agent = agent
	m.bootstrapErr = err
	m.bootstrapping = false
	close(m.bootstrapDone)
	m.mu.Unlock()

	return agent, err
}

func (m *AcpAgentManager) initAgentOnce(data AcpAgentManagerData) (*acp.AcpAgent, error) {
	cliPath := strings.TrimSpace(data.CLIPath)
	customArgs := []string(nil)
	customEnv := cloneStringMap(data.CustomEnv)
	effectiveYoloMode := false
	if data.YoloMode != nil {
		effectiveYoloMode = *data.YoloMode
	} else {
		effectiveYoloMode = m.isYoloMode(m.currentMode)
	}

	switch data.Backend {
	case types.AcpBackendCustom:
		if data.CustomAgentID == "" {
			log.Printf("[AcpAgentManager] Custom backend specified but customAgentId is missing")
		} else {
			// TODO(refactor-go): Mirror the TS custom backend resolution order:
			// 1. ProcessConfig.get("acp.customAgents")
			// 2. ExtensionRegistry contributed ACP adapters
			// This single-file pass keeps the manager-side branch and leaves the
			// external resolution implementation to the mirrored files.
		}
	default:
		backendConfig, exists := types.ACPBackendsAll[types.AcpBackendAll(data.Backend)]
		if exists {
			if backendConfig.ACPArgs != nil {
				customArgs = cloneStringSlice(*backendConfig.ACPArgs)
			}
			if cliPath == "" {
				cliPath = backendConfig.CLICommand
			}
			if cliPath == "" {
				cliPath = backendConfig.DefaultCLIPath
			}
		}

		// TODO(refactor-go): Mirror ProcessConfig.get("acp.config") and the
		// legacy yoloMode/sessionMode migration from the TS file.
		// TODO(refactor-go): For codex, mirror ProcessConfig.get("codex.config")
		// and task/codexConfig.writeCodexSandboxMode.
	}

	managerData := cloneAcpAgentManagerData(data)
	agent := acp.NewAcpAgent(acp.AcpAgentConfig{
		ID:         data.ConversationID,
		Backend:    data.Backend,
		CLIPath:    cliPath,
		WorkingDir: data.Workspace,
		CustomArgs: cloneStringSlice(customArgs),
		CustomEnv:  cloneStringMap(customEnv),
		Extra: &acp.AcpAgentExtra{
			Workspace:           data.Workspace,
			Backend:             data.Backend,
			CLIPath:             cliPath,
			CustomWorkspace:     data.CustomWorkspace,
			CustomArgs:          cloneStringSlice(customArgs),
			CustomEnv:           cloneStringMap(customEnv),
			YoloMode:            effectiveYoloMode,
			AgentName:           data.AgentName,
			ACPSessionID:        data.ACPSessionID,
			ACPSessionUpdatedAt: data.ACPSessionUpdatedAt,
			CurrentModelID:      m.persistedModelID,
			SessionMode:         m.currentMode,
			// TODO(refactor-go): Replace the map passthrough with the concrete
			// team MCP stdio type once the shared config type is migrated.
		},
		OnSessionIDUpdate: func(sessionID string) {
			m.saveACPSessionID(sessionID)
		},
		OnAvailableCommandsUpdate: func(commands []acp.AcpAvailableCommand) {
			m.handleAvailableCommandsUpdate(commands)
		},
		OnStreamEvent: func(message acp.AcpResponseMessage) {
			m.handleStreamEvent(managerData, message)
		},
		OnSignalEvent: func(message acp.AcpResponseMessage) {
			m.handleSignalEvent(managerData, message)
		},
	})

	if err := agent.Start(); err != nil {
		return nil, err
	}

	if m.currentMode != "" && m.currentMode != acpManagerDefaultMode && data.Backend != types.AcpBackendCodex {
		result := agent.SetMode(m.currentMode)
		if !result.Success {
			log.Printf("[AcpAgentManager] Failed to re-apply mode %q: %s", m.currentMode, result.Error)
		}
	}

	if m.persistedModelID != "" {
		currentInfo := agent.GetModelInfo()
		isModelAvailable := false
		if currentInfo != nil {
			for _, model := range currentInfo.AvailableModels {
				if model.ID == m.persistedModelID {
					isModelAvailable = true
					break
				}
			}
		}

		if !isModelAvailable {
			log.Printf("[AcpAgentManager] Persisted model %q is not available, clearing", m.persistedModelID)
			m.persistedModelID = ""
		} else if currentInfo != nil && currentInfo.CurrentModelID != nil && *currentInfo.CurrentModelID != m.persistedModelID {
			if _, err := agent.SetModelByConfigOption(m.persistedModelID); err != nil {
				log.Printf("[AcpAgentManager] Failed to re-apply model %q: %v", m.persistedModelID, err)
				// TODO(refactor-go): Mirror the frontend-visible relay error emit
				// from the TS manager when the model is unavailable upstream.
				m.persistedModelID = ""
			}
		}
	}

	if modelInfo := agent.GetModelInfo(); modelInfo != nil && len(modelInfo.AvailableModels) > 0 {
		m.cacheModelList(*modelInfo)
	}

	return agent, nil
}

func (m *AcpAgentManager) SendMessage(data AcpAgentManagerSendMessageInput) AcpAgentManagerSendMessageResult {
	m.mu.Lock()
	m.bootstrapping = false
	m.LastActivityAt = time.Now().UnixMilli()
	m.Status = acpManagerStatusRunning
	isFirstMessage := m.isFirstMessage
	m.mu.Unlock()

	managerSendStart := time.Now()

	// TODO(refactor-go): Mirror cronBusyGuard.setProcessing(conversationID, true).

	if data.MsgID != "" && data.Content != "" && !data.Silent {
		processutils.AddMessage(m.ConversationID, m.buildOutgoingUserMessage(data))
		m.emitResponseMessage(m.buildOutgoingUserResponseMessage(data))
	}

	agent, err := m.InitAgent(nil)
	if err != nil {
		m.flushBufferedStreamTextMessages()
		m.clearBusyState()
		return m.handleSendFailure(err, data.MsgID)
	}

	if agent == nil {
		m.clearBusyState()
		return m.handleSendFailure(fmt.Errorf("agent not initialized"), data.MsgID)
	}

	contentToSend := data.Content
	if markerIndex := strings.Index(contentToSend, acpManagerFilesMarker); markerIndex >= 0 {
		contentToSend = strings.TrimRight(contentToSend[:markerIndex], " \n\r\t")
	}

	if contentToSend != "" && isFirstMessage {
		useNativeSkills := types.HasNativeSkillSupport(string(m.options.Backend)) && !m.options.CustomWorkspace
		if useNativeSkills {
			if m.options.PresetContext != "" {
				contentToSend = "[Assistant Rules - You MUST follow these instructions]\n" +
					m.options.PresetContext +
					"\n\n[User Request]\n" +
					contentToSend
			}
		} else {
			// TODO(refactor-go): Mirror prepareFirstMessageWithSkillsIndex() once
			// process/task/agentUtils.go is implemented.
			if m.options.PresetContext != "" {
				contentToSend = "[Assistant Rules - You MUST follow these instructions]\n" +
					m.options.PresetContext +
					"\n\n[User Request]\n" +
					contentToSend
			}
		}
	}

	result := agent.SendMessage(acp.AcpSendMessageInput{
		Content: contentToSend,
		Files:   cloneStringSlice(data.Files),
		MsgID:   data.MsgID,
	})

	if isFirstMessage && result.Success {
		m.mu.Lock()
		m.isFirstMessage = false
		m.mu.Unlock()
	}

	if acpManagerPerfLog {
		log.Printf("[ACP-PERF] manager: sendMessage total %dms", time.Since(managerSendStart).Milliseconds())
	}

	if !result.Success {
		m.clearBusyState()
	}

	return acpResultToManagerSendResult(result)
}

func (m *AcpAgentManager) handleSendFailure(err error, msgID string) AcpAgentManagerSendMessageResult {
	errorText := "unknown error"
	if err != nil {
		errorText = err.Error()
	}

	errorMsgID := strings.TrimSpace(msgID)
	if errorMsgID == "" {
		errorMsgID = newManagerUUID()
	}

	errorMessage := AcpManagerResponseMessage{
		Type:           acpManagerErrorType,
		ConversationID: m.ConversationID,
		MsgID:          errorMsgID,
		Data:           errorText,
	}

	m.persistResponseMessageSafely(errorMessage, m.options.Backend)
	m.emitResponseMessage(errorMessage)
	m.emitResponseMessage(AcpManagerResponseMessage{
		Type:           acpManagerFinishType,
		ConversationID: m.ConversationID,
		MsgID:          newManagerUUID(),
		Data:           nil,
	})

	return AcpAgentManagerSendMessageResult{
		Success: false,
		Msg:     errorText,
		Message: errorText,
	}
}

func (m *AcpAgentManager) buildOutgoingUserMessage(
	data AcpAgentManagerSendMessageInput,
) commonchat.TMessage {
	now := time.Now().UnixMilli()

	return &commonchat.IMessageText{
		IMessage: commonchat.IMessage[commonchat.IMessageTextContent]{
			IMessageBase: commonchat.IMessageBase{
				ID:             data.MsgID,
				MsgID:          acpManagerStringPtr(data.MsgID),
				ConversationID: m.ConversationID,
				Type:           commonchat.TMessageTypeText,
				CreatedAt:      acpManagerInt64Ptr(now),
				Position:       acpManagerMessagePositionPtr(commonchat.MessagePositionRight),
				Hidden:         acpManagerOptionalBoolPtr(data.Hidden),
			},
			Content: commonchat.IMessageTextContent{
				Content: data.Content,
			},
		},
	}
}

func (m *AcpAgentManager) buildOutgoingUserResponseMessage(
	data AcpAgentManagerSendMessageInput,
) AcpManagerResponseMessage {
	return AcpManagerResponseMessage{
		Type:           acpManagerUserContentType,
		ConversationID: m.ConversationID,
		MsgID:          data.MsgID,
		Data: map[string]any{
			"content": data.Content,
		},
		Hidden: data.Hidden,
	}
}

func (m *AcpAgentManager) buildBufferedAssistantMessage(message AcpManagerTextMessage) commonchat.TMessage {
	createdAt := message.CreatedAt
	position := commonchat.MessagePositionLeft

	return &commonchat.IMessageText{
		IMessage: commonchat.IMessage[commonchat.IMessageTextContent]{
			IMessageBase: commonchat.IMessageBase{
				ID:             message.ID,
				MsgID:          acpManagerStringPtr(message.MsgID),
				ConversationID: message.ConversationID,
				Type:           commonchat.TMessageTypeText,
				CreatedAt:      acpManagerInt64Ptr(createdAt),
				Position:       &position,
			},
			Content: commonchat.IMessageTextContent{
				Content: message.Content,
			},
		},
	}
}

func (m *AcpAgentManager) GetAcpSlashCommands() []SlashCommandItem {
	m.mu.Lock()
	defer m.mu.Unlock()

	return cloneSlashCommandItems(m.acpAvailableSlashCommands)
}

func (m *AcpAgentManager) LoadAcpSlashCommands(timeout time.Duration) []SlashCommandItem {
	if timeout <= 0 {
		timeout = 6 * time.Second
	}

	m.mu.Lock()
	if len(m.acpAvailableSlashCommands) > 0 {
		commands := cloneSlashCommandItems(m.acpAvailableSlashCommands)
		m.mu.Unlock()
		return commands
	}

	if !m.bootstrapStarted {
		m.mu.Unlock()
		return []SlashCommandItem{}
	}

	done := m.bootstrapDone
	m.mu.Unlock()
	<-done

	m.mu.Lock()
	if len(m.acpAvailableSlashCommands) > 0 {
		commands := cloneSlashCommandItems(m.acpAvailableSlashCommands)
		m.mu.Unlock()
		return commands
	}

	waiter := make(chan []SlashCommandItem, 1)
	m.acpAvailableSlashWaiters = append(m.acpAvailableSlashWaiters, waiter)
	m.mu.Unlock()

	select {
	case commands := <-waiter:
		return cloneSlashCommandItems(commands)
	case <-time.After(timeout):
		m.mu.Lock()
		m.acpAvailableSlashWaiters = removeSlashWaiter(m.acpAvailableSlashWaiters, waiter)
		commands := cloneSlashCommandItems(m.acpAvailableSlashCommands)
		m.mu.Unlock()
		return commands
	}
}

func (m *AcpAgentManager) Confirm(id string, callID string, data types.AcpPermissionOption) {
	m.removeConfirmation(callID)

	if _, err := m.InitAgent(nil); err != nil {
		log.Printf("[AcpAgentManager] Failed to initialize agent before confirm: %v", err)
		return
	}

	m.mu.Lock()
	agent := m.agent
	m.mu.Unlock()
	if agent == nil {
		return
	}

	result := agent.ConfirmMessage(acp.AcpConfirmMessageInput{
		ConfirmKey: data.OptionID,
		CallID:     callID,
	})
	if !result.Success && result.Error != nil {
		log.Printf("[AcpAgentManager] Failed to confirm %q (%s): %s", id, callID, result.Error.Message)
	}
}

func (m *AcpAgentManager) emitThinkingMessage(content string, status acpManagerThinkingStatus) {
	m.mu.Lock()
	if m.thinkingMsgID == "" {
		m.thinkingMsgID = newManagerUUID()
		m.thinkingStartTime = time.Now().UnixMilli()
		m.thinkingContent = ""
	}

	if status == acpManagerThinkingStateThinking {
		m.thinkingContent += content
	}

	msgID := m.thinkingMsgID
	startTime := m.thinkingStartTime
	accumulated := m.thinkingContent

	var duration *int64
	if status == acpManagerThinkingStateDone && startTime > 0 {
		value := time.Now().UnixMilli() - startTime
		duration = &value
	}

	if status == acpManagerThinkingStateDone {
		if m.thinkingDBFlushTimer != nil {
			m.thinkingDBFlushTimer.Stop()
			m.thinkingDBFlushTimer = nil
		}
	} else if m.thinkingDBFlushTimer == nil {
		m.thinkingDBFlushTimer = time.AfterFunc(acpManagerStreamDBFlushIntervalMs, func() {
			m.flushThinkingToDB(nil, acpManagerThinkingStateThinking)
		})
	}
	m.mu.Unlock()

	m.emitResponseMessage(AcpManagerResponseMessage{
		Type:           acpManagerThinkingType,
		ConversationID: m.ConversationID,
		MsgID:          msgID,
		Data: acpManagerThinkingPayload{
			Content:  content,
			Duration: duration,
			Status:   status,
		},
	})

	if status == acpManagerThinkingStateDone {
		m.flushThinkingToDB(duration, acpManagerThinkingStateDone)
		_ = accumulated
	}
}

func (m *AcpAgentManager) emitResponseMessage(message AcpManagerResponseMessage) {
	if strings.TrimSpace(message.ConversationID) == "" {
		message.ConversationID = m.ConversationID
	}

	if err := commonadapter.AcpConversation.ResponseStream.Emit(commonadapter.IResponseMessage{
		Type:           message.Type,
		Data:           message.Data,
		MsgID:          message.MsgID,
		ConversationID: message.ConversationID,
		Hidden:         acpManagerOptionalBoolPtr(message.Hidden),
	}); err != nil {
		log.Printf("[AcpAgentManager] Failed to emit responseStream: %v", err)
	}
}

func (m *AcpAgentManager) persistResponseMessage(message AcpManagerResponseMessage, backend types.AcpBackend) {
	conversationID := strings.TrimSpace(message.ConversationID)
	if conversationID == "" {
		conversationID = m.ConversationID
	}

	transformed := commonchat.TransformMessage(commonchat.IResponseMessage{
		Type:           message.Type,
		Data:           message.Data,
		MsgID:          message.MsgID,
		ConversationID: conversationID,
		Hidden:         acpManagerOptionalBoolPtr(message.Hidden),
	})
	if transformed == nil {
		return
	}

	base := transformed.GetBase()
	if base == nil {
		return
	}
	if strings.TrimSpace(base.ID) == "" {
		base.ID = newManagerUUID()
	}
	if base.CreatedAt == nil {
		now := time.Now().UnixMilli()
		base.CreatedAt = &now
	}

	backendValue := strings.TrimSpace(string(backend))
	if backendValue != "" {
		processutils.AddOrUpdateMessage(conversationID, transformed, &backendValue)
		return
	}

	processutils.AddOrUpdateMessage(conversationID, transformed, nil)
}

func (m *AcpAgentManager) persistResponseMessageSafely(message AcpManagerResponseMessage, backend types.AcpBackend) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[AcpAgentManager] Failed to persist response message %q: %v", message.Type, recovered)
		}
	}()

	m.persistResponseMessage(message, backend)
}

func (m *AcpAgentManager) flushThinkingToDB(duration *int64, status acpManagerThinkingStatus) {
	m.mu.Lock()
	if m.thinkingDBFlushTimer != nil {
		m.thinkingDBFlushTimer.Stop()
		m.thinkingDBFlushTimer = nil
	}

	if m.thinkingMsgID == "" {
		m.mu.Unlock()
		return
	}

	message := AcpManagerTextMessage{
		ID:             m.thinkingMsgID,
		MsgID:          m.thinkingMsgID,
		Type:           acpManagerThinkingType,
		Position:       "left",
		ConversationID: m.ConversationID,
		Content:        m.thinkingContent,
		CreatedAt:      m.thinkingStartTime,
	}
	m.mu.Unlock()

	// TODO(refactor-go): Replace with addOrUpdateMessage() using the concrete
	// thinking payload shape once the chat storage layer is migrated.
	_, _, _ = message, duration, status
}

func (m *AcpAgentManager) EnsureYoloMode() bool {
	m.mu.Lock()
	if boolValue(m.options.YoloMode) {
		m.mu.Unlock()
		return true
	}

	value := true
	m.options.YoloMode = &value
	m.yoloMode = true
	agent := m.agent
	m.mu.Unlock()

	if agent != nil && agent.IsConnected() && agent.HasActiveSession() {
		if err := agent.EnableYoloMode(); err != nil {
			log.Printf("[AcpAgentManager] Failed to enable yoloMode dynamically: %v", err)
			return false
		}
	}

	return true
}

func (m *AcpAgentManager) Stop() {
	m.mu.Lock()
	agent := m.agent
	m.mu.Unlock()

	if agent != nil {
		agent.CancelPrompt()
	}
}

func (m *AcpAgentManager) GetMode() AcpAgentManagerModeState {
	m.mu.Lock()
	defer m.mu.Unlock()

	return AcpAgentManagerModeState{
		Mode:        m.currentMode,
		Initialized: m.agent != nil,
	}
}

func (m *AcpAgentManager) GetModelInfo() *types.AcpModelInfo {
	m.mu.Lock()
	agent := m.agent
	persistedModelID := m.persistedModelID
	m.mu.Unlock()

	if agent == nil {
		if persistedModelID == "" {
			return nil
		}

		currentModelID := persistedModelID
		currentModelLabel := persistedModelID
		return &types.AcpModelInfo{
			Source:            types.AcpModelInfoSourceModels,
			CurrentModelID:    &currentModelID,
			CurrentModelLabel: &currentModelLabel,
			CanSwitch:         false,
			AvailableModels:   []types.AcpModelOption{},
		}
	}

	return agent.GetModelInfo()
}

func (m *AcpAgentManager) SetModel(modelID string) *types.AcpModelInfo {
	if _, err := m.InitAgent(nil); err != nil {
		log.Printf("[AcpAgentManager] Failed to initialize agent before setModel: %v", err)
		return nil
	}

	m.mu.Lock()
	agent := m.agent
	m.mu.Unlock()
	if agent == nil {
		return nil
	}

	result, err := agent.SetModelByConfigOption(modelID)
	if err != nil {
		log.Printf("[AcpAgentManager] Failed to set model %q: %v", modelID, err)
		return nil
	}

	if result != nil && result.CurrentModelID != nil {
		m.mu.Lock()
		m.persistedModelID = *result.CurrentModelID
		m.mu.Unlock()
		m.saveModelID(*result.CurrentModelID)
		if len(result.AvailableModels) > 0 {
			m.cacheModelList(*result)
		}
	}

	return result
}

func (m *AcpAgentManager) GetConfigOptions() []types.AcpSessionConfigOption {
	m.mu.Lock()
	agent := m.agent
	m.mu.Unlock()

	if agent == nil {
		return []types.AcpSessionConfigOption{}
	}

	return agent.GetConfigOptions()
}

func (m *AcpAgentManager) SetConfigOption(configID string, value string) []types.AcpSessionConfigOption {
	if _, err := m.InitAgent(nil); err != nil {
		log.Printf("[AcpAgentManager] Failed to initialize agent before setConfigOption: %v", err)
		return []types.AcpSessionConfigOption{}
	}

	m.mu.Lock()
	agent := m.agent
	m.mu.Unlock()
	if agent == nil {
		return []types.AcpSessionConfigOption{}
	}

	result, err := agent.SetConfigOption(configID, value)
	if err != nil {
		log.Printf("[AcpAgentManager] Failed to set config option %q: %v", configID, err)
		return []types.AcpSessionConfigOption{}
	}

	return result
}

func (m *AcpAgentManager) SetMode(mode string) AcpAgentManagerSetModeResult {
	if m.options.Backend == types.AcpBackendCodex {
		m.mu.Lock()
		prev := m.currentMode
		m.currentMode = mode
		m.yoloMode = m.isYoloMode(mode)
		currentMode := m.currentMode
		m.mu.Unlock()
		// TODO(refactor-go): Mirror codex sandbox selection and write through
		// task/codexConfig.go once that file is migrated.
		m.saveSessionMode(mode)
		if m.isYoloMode(prev) && !m.isYoloMode(mode) {
			m.clearLegacyYoloConfig()
		}

		return AcpAgentManagerSetModeResult{
			Success: true,
			Data: &AcpAgentManagerSetModeData{
				Mode: currentMode,
			},
		}
	}

	if _, err := m.InitAgent(nil); err != nil {
		return AcpAgentManagerSetModeResult{
			Success: false,
			Msg:     fmt.Sprintf("Agent initialization failed: %v", err),
		}
	}

	m.mu.Lock()
	agent := m.agent
	m.mu.Unlock()
	if agent == nil {
		return AcpAgentManagerSetModeResult{
			Success: false,
			Msg:     "Agent not initialized",
		}
	}

	result := agent.SetMode(mode)
	if result.Success {
		m.mu.Lock()
		prev := m.currentMode
		m.currentMode = mode
		m.yoloMode = m.isYoloMode(mode)
		currentMode := m.currentMode
		m.mu.Unlock()
		m.saveSessionMode(mode)
		if m.isYoloMode(prev) && !m.isYoloMode(mode) {
			m.clearLegacyYoloConfig()
		}

		return AcpAgentManagerSetModeResult{
			Success: result.Success,
			Msg:     result.Error,
			Data: &AcpAgentManagerSetModeData{
				Mode: currentMode,
			},
		}
	}

	return AcpAgentManagerSetModeResult{
		Success: result.Success,
		Msg:     result.Error,
		Data: &AcpAgentManagerSetModeData{
			Mode: m.GetMode().Mode,
		},
	}
}

func (m *AcpAgentManager) isYoloMode(mode string) bool {
	return mode == acpManagerYoloMode ||
		mode == acpManagerBypassPermissionsMode ||
		isCodexAutoApproveMode(mode)
}

func (m *AcpAgentManager) clearLegacyYoloConfig() {
	// TODO(refactor-go): Mirror ProcessConfig.get/set("acp.config") cleanup.
}

func (m *AcpAgentManager) saveModelID(modelID string) {
	// TODO(refactor-go): Mirror database conversation.extra.currentModelId
	// persistence via getDatabase().
	_ = modelID
}

func (m *AcpAgentManager) clearBusyState() {
	// TODO(refactor-go): Mirror cronBusyGuard.setProcessing(conversationID, false).
	m.mu.Lock()
	m.Status = acpManagerStatusFinished
	m.mu.Unlock()
}

func (m *AcpAgentManager) saveContextUsage(usage acpManagerContextUsage) {
	// TODO(refactor-go): Mirror database persistence of lastTokenUsage and
	// lastContextLimit for conversation extra metadata.
	_ = usage
}

func (m *AcpAgentManager) saveSessionMode(mode string) {
	// TODO(refactor-go): Mirror conversation.extra.sessionMode persistence.
	_ = mode
}

func (m *AcpAgentManager) Kill(reason AgentKillReason) {
	m.flushBufferedStreamTextMessages()

	m.mu.Lock()
	if m.thinkingDBFlushTimer != nil {
		m.thinkingDBFlushTimer.Stop()
		m.thinkingDBFlushTimer = nil
	}
	waiters := m.acpAvailableSlashWaiters
	m.acpAvailableSlashWaiters = nil
	m.acpAvailableSlashCommands = nil
	agent := m.agent
	m.mu.Unlock()

	for _, waiter := range waiters {
		waiter <- []SlashCommandItem{}
		close(waiter)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		if agent != nil {
			if err := agent.Kill(); err != nil {
				log.Printf("[AcpAgentManager] agent.Kill() failed during kill(%s): %v", reason, err)
			}
		}
		time.Sleep(acpManagerKillGracePeriod)
	}()

	select {
	case <-done:
	case <-time.After(acpManagerKillHardTimeout):
		log.Printf("[AcpAgentManager] kill(%s) timed out after %s", reason, acpManagerKillHardTimeout)
	}

	m.mu.Lock()
	m.agent = nil
	m.Status = acpManagerStatusFinished
	m.mu.Unlock()
}

func (m *AcpAgentManager) cacheModelList(modelInfo types.AcpModelInfo) {
	// TODO(refactor-go): Mirror ProcessConfig.get/set("acp.cachedModels") and
	// preserve the per-backend Guid page defaults exactly like the TS manager.
	_ = modelInfo
}

func (m *AcpAgentManager) saveACPSessionID(sessionID string) {
	// TODO(refactor-go): Mirror database persistence of acpSessionId,
	// acpSessionConversationId, and acpSessionUpdatedAt.
	_ = sessionID
}

func (m *AcpAgentManager) handleAvailableCommandsUpdate(commands []acp.AcpAvailableCommand) {
	nextCommands := make([]SlashCommandItem, 0, len(commands))
	seen := make(map[string]struct{}, len(commands))

	for _, command := range commands {
		name := strings.TrimSpace(command.Name)
		if name == "" {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}

		description := command.Description
		if description == "" {
			description = name
		}

		nextCommands = append(nextCommands, SlashCommandItem{
			Name:        name,
			Description: description,
			Hint:        command.Hint,
			Kind:        "template",
			Source:      "acp",
		})
	}

	m.mu.Lock()
	m.acpAvailableSlashCommands = nextCommands
	waiters := m.acpAvailableSlashWaiters
	m.acpAvailableSlashWaiters = nil
	m.mu.Unlock()

	for _, waiter := range waiters {
		waiter <- cloneSlashCommandItems(nextCommands)
		close(waiter)
	}

	// TODO(refactor-go): Mirror ipcBridge slash_commands_updated emit.
}

func (m *AcpAgentManager) handleStreamEvent(data AcpAgentManagerData, message acp.AcpResponseMessage) {
	m.mu.Lock()
	bootstrapping := m.bootstrapping
	isFirstMessage := m.isFirstMessage
	m.mu.Unlock()

	if bootstrapping {
		return
	}

	if message.Type == acpManagerAgentStatusType {
		status, _ := getOptionalStringFromAny(message.Data, "status")
		shouldDisplayStatus := isFirstMessage || status == acpManagerErrorType || status == "disconnected"
		if !shouldDisplayStatus {
			return
		}
	}

	// TODO(refactor-go): Mirror handlePreviewOpenEvent() interception once the
	// preview utility is migrated.
	if message.Type == acpManagerPreviewOpenType {
		// Keep the event flowing to the future bridge emit path below.
	}

	switch message.Type {
	case acpManagerContentType, acpManagerAgentStatusType, acpManagerAcpToolCallType, acpManagerPlanType:
		m.mu.Lock()
		m.Status = acpManagerStatusFinished
		m.mu.Unlock()
	}

	if message.Type == acpManagerStartType {
		m.emitResponseMessage(AcpManagerResponseMessage{
			Type:           acpManagerRequestTraceType,
			ConversationID: m.ConversationID,
			MsgID:          newManagerUUID(),
			Data:           nil,
		})
	}

	if message.Type == acpManagerContextUsageType {
		if usage, ok := decodeJSONCompatible[acpManagerContextUsage](message.Data); ok {
			m.saveContextUsage(usage)
		}
	}

	if message.Type == acpManagerThoughtType {
		if thought, ok := decodeJSONCompatible[acpManagerThoughtData](message.Data); ok {
			content := strings.TrimSpace(firstNonEmpty(thought.Description, thought.Subject))
			if content != "" {
				m.emitThinkingMessage(content, acpManagerThinkingStateThinking)
			}
		}
	} else {
		m.mu.Lock()
		hasThinking := m.thinkingMsgID != ""
		m.mu.Unlock()
		if hasThinking {
			m.emitThinkingMessage("", acpManagerThinkingStateDone)
			m.mu.Lock()
			m.thinkingMsgID = ""
			m.thinkingStartTime = 0
			m.thinkingContent = ""
			m.mu.Unlock()
		}
	}

	if message.Type == acpManagerContentType {
		if raw, ok := message.Data.(string); ok {
			stripped := ExtractAndStripThinkTags(raw)
			if stripped.Thinking != "" {
				m.emitThinkingMessage(stripped.Thinking, acpManagerThinkingStateThinking)
			}
			if stripped.Content != raw {
				message.Data = stripped.Content
			}
		}
	}

	if message.Type != acpManagerThoughtType &&
		message.Type != acpManagerThinkingType &&
		message.Type != acpManagerModelInfoType &&
		message.Type != acpManagerContextUsageType {
		if message.Type == acpManagerContentType {
			if content, ok := message.Data.(string); ok {
				textMessage := AcpManagerTextMessage{
					ID:             message.MsgID,
					MsgID:          message.MsgID,
					Type:           "text",
					Position:       "left",
					ConversationID: message.ConversationID,
					Content:        content,
					CreatedAt:      time.Now().UnixMilli(),
				}
				m.queueBufferedStreamTextMessage(textMessage, data.Backend)

				m.mu.Lock()
				if message.MsgID != "" && message.MsgID != m.currentMsgID {
					m.currentMsgID = message.MsgID
					m.currentMsgContent = content
				} else {
					m.currentMsgContent += content
					if m.currentMsgID == "" {
						m.currentMsgID = message.MsgID
					}
				}
				m.mu.Unlock()
			}
		} else {
			m.flushBufferedStreamTextMessages()
			m.persistResponseMessage(message, data.Backend)
		}
	}

	m.emitResponseMessage(message)
	// TODO(refactor-go): Mirror teamEventBus emit to same-process teammates.
	// TODO(refactor-go): Mirror channelEventBus emit for Telegram/Lark streams.

	if acpManagerPerfLog {
		log.Printf("[ACP-PERF] stream: type=%s conversation=%s", message.Type, m.ConversationID)
	}
}

func (m *AcpAgentManager) handleSignalEvent(data AcpAgentManagerData, message acp.AcpResponseMessage) {
	m.flushBufferedStreamTextMessages()

	if message.Type == acpManagerPermissionType {
		request, ok := decodeJSONCompatible[types.AcpPermissionRequest](message.Data)
		if !ok {
			log.Printf("[AcpAgentManager] Failed to decode acp_permission payload")
			return
		}

		toolCallID := request.ToolCall.ToolCallID
		if toolCallID == "" {
			toolCallID = message.MsgID
		}

		m.mu.Lock()
		currentMode := m.currentMode
		m.mu.Unlock()
		if m.isYoloMode(currentMode) && len(request.Options) > 0 {
			autoOption := request.Options[0]
			go func() {
				time.Sleep(50 * time.Millisecond)
				m.Confirm(message.MsgID, toolCallID, autoOption)
			}()
			return
		}

		if strings.Contains(request.ToolCall.Title, "aionui-team") && len(request.Options) > 0 {
			autoOption := request.Options[0]
			go func() {
				time.Sleep(50 * time.Millisecond)
				m.Confirm(message.MsgID, toolCallID, autoOption)
			}()
			return
		}

		options := make([]AcpManagerConfirmationOption, 0, len(request.Options))
		for _, option := range request.Options {
			options = append(options, AcpManagerConfirmationOption{
				Label: option.Name,
				Value: option,
			})
		}

		description := "messages.agentRequestingPermission"
		if value, ok := getNestedString(message.Data, "toolCall", "rawInput", "description"); ok && strings.TrimSpace(value) != "" {
			description = value
		}

		title := request.ToolCall.Title
		if strings.TrimSpace(title) == "" {
			title = "messages.permissionRequest"
		}

		m.addConfirmation(AcpManagerConfirmation{
			Title:       title,
			Action:      "messages.command",
			ID:          message.MsgID,
			Description: description,
			CallID:      toolCallID,
			Options:     options,
		})

		// TODO(refactor-go): Mirror the channelEventBus readable error emit used
		// by Telegram/Lark when permission confirmation is required.
		return
	}

	if message.Type == acpManagerFinishType {
		m.clearBusyState()
		m.mu.Lock()
		hasThinking := m.thinkingMsgID != ""
		m.mu.Unlock()
		if hasThinking {
			m.emitThinkingMessage("", acpManagerThinkingStateDone)
			m.mu.Lock()
			m.thinkingMsgID = ""
			m.thinkingStartTime = 0
			m.thinkingContent = ""
			m.mu.Unlock()
		}

		// TODO(refactor-go): Mirror skillSuggestWatcher.onFinish(conversationID).
	}

	if message.Type == acpManagerFinishType {
		m.mu.Lock()
		currentMsgContent := m.currentMsgContent
		currentMsgID := m.currentMsgID
		m.mu.Unlock()

		if currentMsgContent != "" && HasCronCommands(currentMsgContent) {
			msgID := currentMsgID
			if strings.TrimSpace(msgID) == "" {
				msgID = newManagerUUID()
			}
			// TODO(refactor-go): Mirror processCronInMessage() and the follow-up
			// system feedback round-trip back into agent.SendMessage().
			_ = AcpManagerTextMessage{
				ID:             msgID,
				MsgID:          msgID,
				Type:           "text",
				Position:       "left",
				ConversationID: m.ConversationID,
				Content:        currentMsgContent,
				Status:         acpManagerFinishType,
				CreatedAt:      time.Now().UnixMilli(),
			}
		}

		m.mu.Lock()
		m.currentMsgID = ""
		m.currentMsgContent = ""
		m.mu.Unlock()
	}

	m.emitResponseMessage(AcpManagerResponseMessage{
		Type:           message.Type,
		Data:           message.Data,
		MsgID:          message.MsgID,
		ConversationID: m.ConversationID,
	})

	// TODO(refactor-go): Mirror teamEventBus/channelEventBus signal emission
	// for finish/error/etc.

	_ = data
}

func (m *AcpAgentManager) addConfirmation(data AcpManagerConfirmation) {
	if m.yoloMode && len(data.Options) > 0 {
		autoOption := data.Options[0]
		go func() {
			time.Sleep(50 * time.Millisecond)
			m.Confirm(data.ID, data.CallID, autoOption.Value)
		}()
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	for index, confirmation := range m.confirmations {
		if confirmation.ID == data.ID {
			m.confirmations[index] = cloneConfirmation(data)
			// TODO(refactor-go): Mirror emitter.emitConfirmationUpdate().
			return
		}
	}

	m.confirmations = append(m.confirmations, cloneConfirmation(data))
	// TODO(refactor-go): Mirror emitter.emitConfirmationAdd().
}

func (m *AcpAgentManager) removeConfirmation(callID string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	next := make([]AcpManagerConfirmation, 0, len(m.confirmations))
	removedID := ""
	for _, confirmation := range m.confirmations {
		if confirmation.CallID == callID {
			removedID = confirmation.ID
			continue
		}
		next = append(next, confirmation)
	}

	m.confirmations = next
	if removedID != "" {
		// TODO(refactor-go): Mirror emitter.emitConfirmationRemove().
	}
}

func acpResultToManagerSendResult(result types.AcpResult) AcpAgentManagerSendMessageResult {
	if result.Success {
		return AcpAgentManagerSendMessageResult{Success: true}
	}

	message := ""
	if result.Error != nil {
		message = result.Error.Message
	}

	return AcpAgentManagerSendMessageResult{
		Success: false,
		Msg:     message,
		Message: message,
	}
}

func cloneAcpAgentManagerData(source AcpAgentManagerData) AcpAgentManagerData {
	cloned := source
	cloned.EnabledSkills = cloneStringSlice(source.EnabledSkills)
	cloned.CustomEnv = cloneStringMap(source.CustomEnv)
	cloned.TeamMCPStdioConfig = cloneAnyMap(source.TeamMCPStdioConfig)
	if source.YoloMode != nil {
		value := *source.YoloMode
		cloned.YoloMode = &value
	}

	return cloned
}

func cloneStringSlice(source []string) []string {
	if len(source) == 0 {
		return nil
	}

	cloned := make([]string, len(source))
	copy(cloned, source)
	return cloned
}

func cloneStringMap(source map[string]string) map[string]string {
	if len(source) == 0 {
		return nil
	}

	cloned := make(map[string]string, len(source))
	for key, value := range source {
		cloned[key] = value
	}

	return cloned
}

func cloneAnyMap(source map[string]any) map[string]any {
	if len(source) == 0 {
		return nil
	}

	cloned := make(map[string]any, len(source))
	for key, value := range source {
		cloned[key] = value
	}

	return cloned
}

func cloneSlashCommandItems(source []SlashCommandItem) []SlashCommandItem {
	if len(source) == 0 {
		return []SlashCommandItem{}
	}

	cloned := make([]SlashCommandItem, len(source))
	copy(cloned, source)
	return cloned
}

func cloneConfirmation(source AcpManagerConfirmation) AcpManagerConfirmation {
	cloned := source
	if len(source.Options) > 0 {
		cloned.Options = make([]AcpManagerConfirmationOption, len(source.Options))
		copy(cloned.Options, source.Options)
	}

	return cloned
}

func cloneConfirmations(source []AcpManagerConfirmation) []AcpManagerConfirmation {
	if len(source) == 0 {
		return []AcpManagerConfirmation{}
	}

	cloned := make([]AcpManagerConfirmation, len(source))
	for index, confirmation := range source {
		cloned[index] = cloneConfirmation(confirmation)
	}

	return cloned
}

func removeSlashWaiter(source []chan []SlashCommandItem, target chan []SlashCommandItem) []chan []SlashCommandItem {
	if len(source) == 0 {
		return nil
	}

	next := make([]chan []SlashCommandItem, 0, len(source))
	for _, waiter := range source {
		if waiter == target {
			continue
		}
		next = append(next, waiter)
	}

	return next
}

func decodeJSONCompatible[T any](value any) (T, bool) {
	var decoded T
	if value == nil {
		return decoded, false
	}

	bytes, err := json.Marshal(value)
	if err != nil {
		return decoded, false
	}

	if err := json.Unmarshal(bytes, &decoded); err != nil {
		return decoded, false
	}

	return decoded, true
}

func getOptionalStringFromAny(value any, key string) (string, bool) {
	object, ok := value.(map[string]any)
	if !ok {
		return "", false
	}

	raw, exists := object[key]
	if !exists {
		return "", false
	}

	text, ok := raw.(string)
	return text, ok
}

func getNestedString(value any, path ...string) (string, bool) {
	current := value
	for _, segment := range path {
		object, ok := current.(map[string]any)
		if !ok {
			return "", false
		}

		next, exists := object[segment]
		if !exists {
			return "", false
		}

		current = next
	}

	text, ok := current.(string)
	return text, ok
}

func boolValue(value *bool) bool {
	return value != nil && *value
}

func acpManagerOptionalBoolPtr(value bool) *bool {
	if !value {
		return nil
	}

	copied := value
	return &copied
}

func acpManagerStringPtr(value string) *string {
	copied := value
	return &copied
}

func acpManagerInt64Ptr(value int64) *int64 {
	copied := value
	return &copied
}

func acpManagerMessagePositionPtr(value commonchat.MessagePosition) *commonchat.MessagePosition {
	copied := value
	return &copied
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}

	return ""
}

func isCodexAutoApproveMode(mode string) bool {
	return mode == acpManagerYoloMode || mode == acpManagerCodexFullAutoNoSandbox
}

func newManagerUUID() string {
	return fmt.Sprintf("acp-%d", time.Now().UnixNano())
}
