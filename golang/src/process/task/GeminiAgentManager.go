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
	"sort"
	"strings"
	"sync"
	"time"

	commonadapter "ditto-golang/src/common/adapter"
	commonchat "ditto-golang/src/common/chat"
	commonconfig "ditto-golang/src/common/config"
	processutils "ditto-golang/src/process/utils"
)

// TODO(refactor-go): This file intentionally keeps the following cross-file
// integrations as direct call sites or TODO markers because their Go mirrors
// are currently empty or out of scope for this single-file pass:
// - process/services/database.GetDatabase
// - process/channels/agent/channelEventBus
// - process/team/teamEventBus
// - process/extensions.ExtensionRegistry
// - process/services/cron/cronBusyGuard
// - process/services/cron/skillSuggestWatcher
// - process/utils/previewUtils.handlePreviewOpenEvent
// - common/utils/platformAuthType.GetProviderAuthType
// - @office-ai/aioncli-core AuthType / Storage / getOauthInfoWithCache
// - process/agent/gemini/GeminiApprovalStore
// - process/agent/gemini/cli/tools.ToolConfirmationOutcome
// - process/task/MessageMiddleware.extractTextFromMessage / processCronInMessage
//
// The manager below mirrors the TypeScript file 1:1 at the behavior boundary,
// but does not locally shim those external capabilities.

const (
	geminiManagerDefaultMode                = "default"
	geminiManagerYoloMode                   = "yolo"
	geminiManagerAutoEditMode               = "autoEdit"
	geminiManagerType                       = "gemini"
	geminiManagerContentType                = "content"
	geminiManagerToolGroupType              = "tool_group"
	geminiManagerThoughtType                = "thought"
	geminiManagerThinkingType               = "thinking"
	geminiManagerStartType                  = "start"
	geminiManagerFinishType                 = "finish"
	geminiManagerFinishedType               = "finished"
	geminiManagerErrorType                  = "error"
	geminiManagerSystemType                 = "system"
	geminiManagerUserContentType            = "user_content"
	geminiManagerRequestTraceType           = "request_trace"
	geminiManagerConfirmationActionConfirm  = "confirm"
	geminiManagerThinkingDBFlushIntervalMs  = 120 * time.Millisecond
	geminiManagerHistoryInjectionMaxItems   = 20
	geminiManagerHistoryInjectionMaxRunes   = 4000
	geminiManagerMcpFingerprintEmptyPayload = "[]"
)

// UiMcpServerConfig mirrors the local TS helper type in GeminiAgentManager.ts.
type UiMcpServerConfig struct {
	Command     string            `json:"command,omitempty"`
	Args        []string          `json:"args,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	URL         string            `json:"url,omitempty"`
	Type        string            `json:"type,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Description string            `json:"description,omitempty"`
}

// GeminiToolConfirmationOutcome mirrors
// src/process/agent/gemini/cli/tools/tools.ts ToolConfirmationOutcome.
//
// TODO(refactor-go): Replace with the concrete Go mirror from
// golang/src/process/agent/gemini/cli/tools/tools.go once that file is
// migrated.
type GeminiToolConfirmationOutcome string

const (
	GeminiToolConfirmationOutcomeProceedOnce         GeminiToolConfirmationOutcome = "proceed_once"
	GeminiToolConfirmationOutcomeProceedAlways       GeminiToolConfirmationOutcome = "proceed_always"
	GeminiToolConfirmationOutcomeProceedAlwaysServer GeminiToolConfirmationOutcome = "proceed_always_server"
	GeminiToolConfirmationOutcomeProceedAlwaysTool   GeminiToolConfirmationOutcome = "proceed_always_tool"
	GeminiToolConfirmationOutcomeModifyWithEditor    GeminiToolConfirmationOutcome = "modify_with_editor"
	GeminiToolConfirmationOutcomeCancel              GeminiToolConfirmationOutcome = "cancel"
)

// GeminiAgentManagerData mirrors the worker bootstrap payload from the TS
// Gemini manager.
type GeminiAgentManagerData struct {
	Workspace          string                          `json:"workspace"`
	Model              commonconfig.TProviderWithModel `json:"model"`
	WebSearchEngine    string                          `json:"webSearchEngine,omitempty"`
	McpServers         map[string]UiMcpServerConfig    `json:"mcpServers,omitempty"`
	ContextFileName    string                          `json:"contextFileName,omitempty"`
	PresetRules        string                          `json:"presetRules,omitempty"`
	ContextContent     string                          `json:"contextContent,omitempty"`
	GoogleCloudProject string                          `json:"GOOGLE_CLOUD_PROJECT,omitempty"`
	SkillsDir          string                          `json:"skillsDir,omitempty"`
	EnabledSkills      []string                        `json:"enabledSkills,omitempty"`
	YoloMode           bool                            `json:"yoloMode,omitempty"`
}

// GeminiAgentManagerConstructorData mirrors the TS constructor input shape.
type GeminiAgentManagerConstructorData struct {
	Workspace            string   `json:"workspace"`
	ConversationID       string   `json:"conversation_id"`
	WebSearchEngine      string   `json:"webSearchEngine,omitempty"`
	ContextFileName      string   `json:"contextFileName,omitempty"`
	PresetRules          string   `json:"presetRules,omitempty"`
	ContextContent       string   `json:"contextContent,omitempty"`
	EnabledSkills        []string `json:"enabledSkills,omitempty"`
	YoloMode             *bool    `json:"yoloMode,omitempty"`
	SessionMode          string   `json:"sessionMode,omitempty"`
	ExcludeBuiltinSkills []string `json:"excludeBuiltinSkills,omitempty"`
}

// GeminiAgentManagerSendMessageInput mirrors GeminiAgentManager.sendMessage().
type GeminiAgentManagerSendMessageInput struct {
	Input    string                      `json:"input"`
	MsgID    string                      `json:"msg_id"`
	Files    []string                    `json:"files,omitempty"`
	CronMeta *commonchat.CronMessageMeta `json:"cronMeta,omitempty"`
	Hidden   bool                        `json:"hidden,omitempty"`
	Silent   bool                        `json:"silent,omitempty"`
}

// GeminiAgentManagerModeState mirrors GeminiAgentManager.getMode().
type GeminiAgentManagerModeState struct {
	Mode        string `json:"mode"`
	Initialized bool   `json:"initialized"`
}

type GeminiAgentManagerSetModeData struct {
	Mode string `json:"mode"`
}

// GeminiAgentManagerSetModeResult mirrors GeminiAgentManager.setMode().
type GeminiAgentManagerSetModeResult struct {
	Success bool                           `json:"success"`
	Msg     string                         `json:"msg,omitempty"`
	Data    *GeminiAgentManagerSetModeData `json:"data,omitempty"`
}

type geminiManagerThinkingStatus string

const (
	geminiManagerThinkingStateThinking geminiManagerThinkingStatus = "thinking"
	geminiManagerThinkingStateDone     geminiManagerThinkingStatus = "done"
)

type geminiManagerThinkingPayload struct {
	Content  string                      `json:"content"`
	Duration *int64                      `json:"duration,omitempty"`
	Status   geminiManagerThinkingStatus `json:"status"`
}

type geminiManagerConfig struct {
	Proxy           string            `json:"proxy,omitempty"`
	AccountProjects map[string]string `json:"accountProjects,omitempty"`
	YoloMode        *bool             `json:"yoloMode,omitempty"`
}

type geminiManagerRawMcpServer struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Description  *string        `json:"description,omitempty"`
	Enabled      bool           `json:"enabled"`
	Transport    map[string]any `json:"transport"`
	Status       *string        `json:"status,omitempty"`
	CreatedAt    int64          `json:"createdAt,omitempty"`
	UpdatedAt    int64          `json:"updatedAt,omitempty"`
	OriginalJSON string         `json:"originalJson,omitempty"`
}

type geminiManagerMcpFingerprintEntry struct {
	Name         string `json:"n"`
	Enabled      bool   `json:"e"`
	Status       string `json:"st"`
	TransportKey string `json:"t"`
}

type geminiManagerConfirmationDetails struct {
	Type            string            `json:"type"`
	Title           string            `json:"title"`
	FileName        string            `json:"fileName"`
	FileDiff        string            `json:"fileDiff"`
	IsModifying     *bool             `json:"isModifying,omitempty"`
	Command         string            `json:"command"`
	RootCommand     string            `json:"rootCommand"`
	URLs            []string          `json:"urls,omitempty"`
	Prompt          string            `json:"prompt"`
	ToolName        string            `json:"toolName"`
	ToolDisplayName string            `json:"toolDisplayName"`
	ServerName      string            `json:"serverName"`
	Params          map[string]string `json:"params,omitempty"`
}

type geminiManagerRequestTrace struct {
	AgentType string `json:"agentType"`
	Provider  string `json:"provider"`
	ModelID   string `json:"modelId"`
	BaseURL   string `json:"baseUrl"`
	Platform  string `json:"platform"`
	Timestamp int64  `json:"timestamp"`
}

type geminiManagerConfirmationButtons struct {
	Question    string
	Description string
	Options     []commonchat.IConfirmationOption[GeminiToolConfirmationOutcome]
}

type geminiManagerTranslator func(key string, options map[string]any) string

// GeminiAgentManager mirrors src/process/task/GeminiAgentManager.ts.
type GeminiAgentManager struct {
	mu sync.Mutex

	base *BaseAgentManager[GeminiAgentManagerData, GeminiToolConfirmationOutcome]

	Workspace      string
	ConversationID string
	Model          commonconfig.TProviderWithModel

	ContextFileName      string
	PresetRules          string
	ContextContent       string
	EnabledSkills        []string
	ExcludeBuiltinSkills []string
	ForceYoloMode        *bool
	CurrentMode          string
	WebSearchEngine      string

	Status AgentStatus

	bootstrapDone chan struct{}
	bootstrapErr  error
	bootstrapping bool

	mcpFingerprint string

	confirmations []commonchat.IConfirmation[GeminiToolConfirmationOutcome]

	// TODO(refactor-go): Replace with gemini.GeminiApprovalStore once
	// golang/src/process/agent/gemini/GeminiApprovalStore.go is migrated.
	approvalStore any

	thinkingMsgID        string
	thinkingStartTime    int64
	thinkingContent      string
	thinkingDBFlushTimer *time.Timer
}

func NewGeminiAgentManager(
	data GeminiAgentManagerConstructorData,
	model commonconfig.TProviderWithModel,
) *GeminiAgentManager {
	currentMode := strings.TrimSpace(data.SessionMode)
	if currentMode == "" {
		currentMode = geminiManagerDefaultMode
	}

	contextContent := data.ContextContent
	if strings.TrimSpace(contextContent) == "" {
		contextContent = data.PresetRules
	}

	workerData := GeminiAgentManagerData{
		Workspace:       data.Workspace,
		Model:           model,
		WebSearchEngine: data.WebSearchEngine,
		ContextFileName: data.ContextFileName,
		PresetRules:     data.PresetRules,
		ContextContent:  contextContent,
		EnabledSkills:   append([]string(nil), data.EnabledSkills...),
	}

	base := NewBaseAgentManager[GeminiAgentManagerData, GeminiToolConfirmationOutcome](
		AgentTypeGemini,
		workerData,
		nil,
	)
	base.Workspace = data.Workspace
	base.ConversationID = data.ConversationID

	manager := &GeminiAgentManager{
		base:                 base,
		Workspace:            data.Workspace,
		ConversationID:       data.ConversationID,
		Model:                model,
		ContextFileName:      data.ContextFileName,
		PresetRules:          data.PresetRules,
		ContextContent:       contextContent,
		EnabledSkills:        append([]string(nil), data.EnabledSkills...),
		ExcludeBuiltinSkills: append([]string(nil), data.ExcludeBuiltinSkills...),
		ForceYoloMode:        data.YoloMode,
		CurrentMode:          currentMode,
		WebSearchEngine:      data.WebSearchEngine,
		Status:               AgentStatusPending,
		mcpFingerprint:       geminiManagerMcpFingerprintEmptyPayload,
		confirmations:        make([]commonchat.IConfirmation[GeminiToolConfirmationOutcome], 0),
	}

	manager.syncBaseStatus()
	manager.Init()
	manager.createBootstrap()

	return manager
}

func (m *GeminiAgentManager) Init() {
	// TODO(refactor-go): Wire BaseAgentManager/ForkTask worker events into
	// HandleWorkerMessage() once BaseAgentManager exposes On("gemini.message").
}

func (m *GeminiAgentManager) HandleWorkerMessage(data commonadapter.IResponseMessage) {
	data.ConversationID = m.ConversationID

	if data.Type == geminiManagerContentType || data.Type == geminiManagerToolGroupType {
		m.setStatus(AgentStatusFinished)
	}

	if data.Type == geminiManagerFinishType {
		m.checkCronWithRetry(0)
		// TODO(refactor-go): Mirror skillSuggestWatcher.onFinish(conversationID).

		m.mu.Lock()
		hasThinking := m.thinkingMsgID != ""
		m.mu.Unlock()
		if hasThinking {
			m.emitThinkingMessage("", geminiManagerThinkingStateDone)
			m.clearThinkingState()
		}
	}

	if data.Type == geminiManagerStartType {
		m.setStatus(AgentStatusRunning)
		trace := geminiManagerRequestTrace{
			AgentType: geminiManagerType,
			Provider:  m.Model.Name,
			ModelID:   m.Model.UseModel,
			BaseURL:   m.Model.BaseURL,
			Platform:  m.Model.Platform,
			Timestamp: time.Now().UnixMilli(),
		}
		m.emitResponseMessage(commonadapter.IResponseMessage{
			Type:           geminiManagerRequestTraceType,
			ConversationID: m.ConversationID,
			MsgID:          newGeminiManagerUUID(),
			Data:           trace,
		})
	}

	// TODO(refactor-go): Mirror handlePreviewOpenEvent() once
	// process/utils/previewUtils is migrated.

	if data.Type == geminiManagerThoughtType {
		content := strings.TrimSpace(geminiManagerThoughtContent(data.Data))
		if content != "" {
			m.emitThinkingMessage(content, geminiManagerThinkingStateThinking)
		}
	} else {
		m.mu.Lock()
		hasThinking := m.thinkingMsgID != ""
		m.mu.Unlock()
		if hasThinking {
			m.emitThinkingMessage("", geminiManagerThinkingStateDone)
			m.clearThinkingState()
		}
	}

	if !geminiManagerShouldSkipTransform(data.Type) {
		tMessage := commonchat.TransformMessage(geminiManagerToChatResponseMessage(data))
		if tMessage != nil {
			backend := geminiManagerType
			processutils.AddOrUpdateMessage(m.ConversationID, tMessage, &backend)

			if toolGroup, ok := tMessage.(*commonchat.IMessageToolGroup); ok {
				m.handleConfirmationMessage(toolGroup)
			}
		}
	}

	if data.Type == geminiManagerContentType {
		if content, ok := data.Data.(string); ok {
			stripped := ExtractAndStripThinkTags(content)
			if stripped.Thinking != "" {
				m.emitThinkingMessage(stripped.Thinking, geminiManagerThinkingStateThinking)
			}
			if stripped.Content != content {
				data.Data = stripped.Content
			}
		}
	}

	filtered := m.filterThinkTagsFromMessage(data)
	m.emitResponseMessage(filtered)

	// TODO(refactor-go): Mirror teamEventBus.emit("responseStream", filtered).
	// TODO(refactor-go): Mirror channelEventBus.emitAgentMessage(conversationID, filtered).
}

func (m *GeminiAgentManager) Stop() (any, error) {
	if m.base == nil {
		return nil, nil
	}

	result, err := m.base.Stop()
	if err != nil {
		return result, err
	}

	if historyErr := m.injectHistoryFromDatabase(); historyErr != nil {
		return result, historyErr
	}

	return result, nil
}

func (m *GeminiAgentManager) SendMessage(data GeminiAgentManagerSendMessageInput) (any, error) {
	if data.Silent {
		if err := m.refreshWorkerIfMcpChanged(); err != nil {
			return nil, err
		}

		m.setStatus(AgentStatusPending)
		// TODO(refactor-go): Mirror cronBusyGuard.setProcessing(conversationID, true/false).

		if err := m.awaitBootstrap(); err != nil {
			m.emitErrorMessage(data.MsgID, err)
			return nil, err
		}

		if m.base == nil {
			return nil, nil
		}

		result, err := m.base.SendMessage(data)
		if err != nil {
			m.emitErrorMessage(data.MsgID, err)
			return result, err
		}

		return result, nil
	}

	message := m.buildOutgoingUserMessage(data)
	processutils.AddMessage(m.ConversationID, message)

	// TODO(refactor-go): Mirror database.updateConversation(conversationID, {})
	// so conversation modifyTime stays fresh after local inserts.

	if data.CronMeta != nil {
		userContentData := map[string]any{
			"content":  data.Input,
			"cronMeta": data.CronMeta,
		}
		userMessage := commonadapter.IResponseMessage{
			Type:           geminiManagerUserContentType,
			ConversationID: m.ConversationID,
			MsgID:          data.MsgID,
			Data:           userContentData,
			Hidden:         geminiManagerBoolPtr(data.Hidden),
		}
		m.emitResponseMessage(userMessage)
	}

	if err := m.refreshWorkerIfMcpChanged(); err != nil {
		return nil, err
	}

	m.setStatus(AgentStatusPending)
	// TODO(refactor-go): Mirror cronBusyGuard.setProcessing(conversationID, true/false).

	if err := m.awaitBootstrap(); err != nil {
		m.emitErrorMessage(data.MsgID, err)
		return nil, err
	}

	if m.base == nil {
		return nil, nil
	}

	result, err := m.base.SendMessage(data)
	if err != nil {
		m.emitErrorMessage(data.MsgID, err)
		return result, err
	}

	return result, nil
}

func (m *GeminiAgentManager) GetConfirmations() []commonchat.IConfirmation[GeminiToolConfirmationOutcome] {
	m.mu.Lock()
	defer m.mu.Unlock()

	return cloneGeminiManagerConfirmations(m.confirmations)
}

func (m *GeminiAgentManager) GetMode() GeminiAgentManagerModeState {
	m.mu.Lock()
	defer m.mu.Unlock()

	return GeminiAgentManagerModeState{
		Mode:        m.CurrentMode,
		Initialized: true,
	}
}

func (m *GeminiAgentManager) SetMode(mode string) GeminiAgentManagerSetModeResult {
	nextMode := strings.TrimSpace(mode)
	if nextMode == "" {
		nextMode = geminiManagerDefaultMode
	}

	m.mu.Lock()
	prevMode := m.CurrentMode
	m.CurrentMode = nextMode
	currentMode := m.CurrentMode
	m.mu.Unlock()

	m.saveSessionMode(nextMode)

	if prevMode == geminiManagerYoloMode && nextMode != geminiManagerYoloMode {
		if err := m.clearLegacyYoloConfig(); err != nil {
			log.Printf("[GeminiAgentManager] Failed to clear legacy yoloMode config: %v", err)
		}
	}

	return GeminiAgentManagerSetModeResult{
		Success: true,
		Data: &GeminiAgentManagerSetModeData{
			Mode: currentMode,
		},
	}
}

func (m *GeminiAgentManager) EnsureYoloMode() bool {
	return boolValue(m.ForceYoloMode)
}

func (m *GeminiAgentManager) Confirm(
	id string,
	callID string,
	data GeminiToolConfirmationOutcome,
) (any, error) {
	if data == GeminiToolConfirmationOutcomeProceedAlways {
		// TODO(refactor-go): Mirror GeminiApprovalStore.createKeysFromConfirmation()
		// + approvalStore.approveAll(keys) once
		// golang/src/process/agent/gemini/GeminiApprovalStore.go is migrated.
	}

	m.removeConfirmationByCallID(callID)

	result, err := m.postMessagePromise(callID, data)
	if err != nil {
		log.Printf("[GeminiAgentManager] Failed to confirm %q (%s): %v", id, callID, err)
		return result, err
	}

	return result, nil
}

func (m *GeminiAgentManager) ReloadContext() error {
	return m.injectHistoryFromDatabase()
}

func (m *GeminiAgentManager) LastActivityAt() int64 {
	if m.base == nil {
		return 0
	}

	return m.base.LastActivityAt()
}

func (m *GeminiAgentManager) createBootstrap() {
	done := make(chan struct{})

	m.mu.Lock()
	m.bootstrapDone = done
	m.bootstrapErr = nil
	m.bootstrapping = true
	m.mu.Unlock()

	go func() {
		err := m.createBootstrapNow()

		m.mu.Lock()
		m.bootstrapErr = err
		m.bootstrapping = false
		close(done)
		m.mu.Unlock()
	}()
}

func (m *GeminiAgentManager) createBootstrapNow() error {
	configValue, _ := processutils.ProcessConfig.Get("gemini.config")
	config, _ := decodeJSONCompatible[geminiManagerConfig](configValue)

	mcpServers, err := m.getMcpServers()
	if err != nil {
		return err
	}

	// TODO(refactor-go): Mirror getProviderAuthType(model) +
	// Storage.GetOAuthCredsPath() + getOauthInfoWithCache(proxy) to resolve
	// GOOGLE_CLOUD_PROJECT once those Go mirrors are available.
	projectID := ""

	skillManager := GetAcpSkillManagerInstance(m.EnabledSkills)
	skillManager.DiscoverSkills(m.EnabledSkills)

	excludeSet := make(map[string]struct{}, len(m.ExcludeBuiltinSkills))
	for _, name := range m.ExcludeBuiltinSkills {
		excludeSet[name] = struct{}{}
	}

	builtinSkillNames := make([]string, 0)
	for _, skill := range skillManager.GetBuiltinSkillsIndex() {
		if _, excluded := excludeSet[skill.Name]; excluded {
			continue
		}
		builtinSkillNames = append(builtinSkillNames, skill.Name)
	}

	allEnabledSkills := geminiManagerUniqueStrings(append(
		append([]string(nil), builtinSkillNames...),
		m.EnabledSkills...,
	))

	legacyYoloMode := boolValue(m.ForceYoloMode)
	if m.ForceYoloMode == nil {
		legacyYoloMode = boolValue(config.YoloMode)
	}

	m.mu.Lock()
	if legacyYoloMode && m.CurrentMode == geminiManagerDefaultMode {
		m.CurrentMode = geminiManagerYoloMode
	}
	shouldClearLegacyYolo := legacyYoloMode && m.CurrentMode != geminiManagerYoloMode
	currentMode := m.CurrentMode
	m.mu.Unlock()

	if shouldClearLegacyYolo {
		if err := m.clearLegacyYoloConfig(); err != nil {
			log.Printf("[GeminiAgentManager] Failed to clear legacy yoloMode config: %v", err)
		}
	}

	effectiveYoloMode := currentMode == geminiManagerYoloMode
	if m.ForceYoloMode != nil {
		effectiveYoloMode = *m.ForceYoloMode
	}

	workerData := GeminiAgentManagerData{
		Workspace:          m.Workspace,
		Model:              m.Model,
		WebSearchEngine:    m.WebSearchEngine,
		McpServers:         mcpServers,
		ContextFileName:    m.ContextFileName,
		PresetRules:        m.PresetRules,
		ContextContent:     m.ContextContent,
		GoogleCloudProject: projectID,
		SkillsDir:          processutils.GetSkillsDir(),
		EnabledSkills:      allEnabledSkills,
		YoloMode:           effectiveYoloMode,
	}

	if m.base != nil {
		_, err := m.base.Start(&workerData)
		if err != nil {
			return err
		}
	}

	if err := m.injectHistoryFromDatabase(); err != nil {
		return err
	}

	return nil
}

func (m *GeminiAgentManager) awaitBootstrap() error {
	m.mu.Lock()
	done := m.bootstrapDone
	m.mu.Unlock()

	if done != nil {
		<-done
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	return m.bootstrapErr
}

func (m *GeminiAgentManager) injectHistoryFromDatabase() error {
	// TODO(refactor-go): Mirror:
	// 1. getDatabase().getConversationMessages(conversationID, 0, 10000)
	// 2. keep the latest 20 text messages
	// 3. join as "User: ..." / "Assistant: ..."
	// 4. truncate to the last 4000 chars
	// 5. postMessagePromise("init.history", { text })
	//
	// The database export is not migrated yet, so this file keeps only the
	// direct dependency boundary.
	_ = geminiManagerHistoryInjectionMaxItems
	_ = geminiManagerHistoryInjectionMaxRunes
	return nil
}

func (m *GeminiAgentManager) getMcpServers() (map[string]UiMcpServerConfig, error) {
	value, err := processutils.ProcessConfig.Get("mcp.config")
	if err != nil {
		m.mu.Lock()
		m.mcpFingerprint = geminiManagerMcpFingerprintEmptyPayload
		m.mu.Unlock()
		return map[string]UiMcpServerConfig{}, nil
	}

	servers, ok := decodeJSONCompatible[[]geminiManagerRawMcpServer](value)
	if !ok {
		m.mu.Lock()
		m.mcpFingerprint = geminiManagerMcpFingerprintEmptyPayload
		m.mu.Unlock()
		return map[string]UiMcpServerConfig{}, nil
	}

	// TODO(refactor-go): Mirror ExtensionRegistry.getInstance().getMcpServers()
	// contribution merging once the extensions registry is migrated.

	if len(servers) == 0 {
		m.mu.Lock()
		m.mcpFingerprint = geminiManagerMcpFingerprintEmptyPayload
		m.mu.Unlock()
		return map[string]UiMcpServerConfig{}, nil
	}

	fingerprint := computeGeminiManagerMcpFingerprint(servers)

	m.mu.Lock()
	m.mcpFingerprint = fingerprint
	m.mu.Unlock()

	mcpConfig := make(map[string]UiMcpServerConfig)
	for _, server := range servers {
		status := strings.TrimSpace(geminiManagerDerefString(server.Status))
		if !server.Enabled || status != string(commonconfig.McpServerStatusConnected) {
			continue
		}

		transportType := geminiManagerLookupString(server.Transport, "type")
		switch transportType {
		case string(commonconfig.McpTransportTypeStdio):
			mcpConfig[server.Name] = UiMcpServerConfig{
				Command:     geminiManagerLookupString(server.Transport, "command"),
				Args:        geminiManagerLookupStringSlice(server.Transport, "args"),
				Env:         geminiManagerLookupStringMap(server.Transport, "env"),
				Description: geminiManagerDerefString(server.Description),
			}
		case string(commonconfig.McpTransportTypeSSE),
			string(commonconfig.McpTransportTypeHTTP),
			string(commonconfig.McpTransportTypeStreamableHTTP):
			targetType := transportType
			if targetType == string(commonconfig.McpTransportTypeStreamableHTTP) {
				targetType = string(commonconfig.McpTransportTypeHTTP)
			}
			mcpConfig[server.Name] = UiMcpServerConfig{
				URL:         geminiManagerLookupString(server.Transport, "url"),
				Type:        targetType,
				Headers:     geminiManagerLookupStringMap(server.Transport, "headers"),
				Description: geminiManagerDerefString(server.Description),
			}
		}
	}

	return mcpConfig, nil
}

func (m *GeminiAgentManager) refreshWorkerIfMcpChanged() error {
	value, err := processutils.ProcessConfig.Get("mcp.config")
	if err != nil {
		log.Printf("[GeminiAgentManager] Failed to check MCP config changes: %v", err)
		return nil
	}

	servers, ok := decodeJSONCompatible[[]geminiManagerRawMcpServer](value)
	if !ok {
		servers = []geminiManagerRawMcpServer{}
	}

	currentFingerprint := computeGeminiManagerMcpFingerprint(servers)

	m.mu.Lock()
	previousFingerprint := m.mcpFingerprint
	m.mu.Unlock()

	if currentFingerprint == previousFingerprint {
		return nil
	}

	log.Printf(
		"[GeminiAgentManager] MCP config changed (%s -> %s), re-bootstrapping worker...",
		previousFingerprint,
		currentFingerprint,
	)

	m.killWorker()
	m.createBootstrap()

	if err := m.awaitBootstrap(); err != nil {
		return err
	}

	log.Printf("[GeminiAgentManager] Worker re-bootstrapped with updated MCP config")
	return nil
}

func (m *GeminiAgentManager) killWorker() {
	// TODO(refactor-go): Mirror BaseAgentManager.kill()/ForkTask.Kill() once the
	// Go worker runtime exposes explicit worker termination.
}

func (m *GeminiAgentManager) getConfirmationButtons(
	confirmationDetails any,
	t geminiManagerTranslator,
) geminiManagerConfirmationButtons {
	if confirmationDetails == nil {
		return geminiManagerConfirmationButtons{}
	}

	details, _ := decodeJSONCompatible[geminiManagerConfirmationDetails](confirmationDetails)
	if details.Type == "" {
		return geminiManagerConfirmationButtons{}
	}

	buttons := geminiManagerConfirmationButtons{
		Options: make([]commonchat.IConfirmationOption[GeminiToolConfirmationOutcome], 0),
	}

	switch details.Type {
	case "edit":
		buttons.Question = t("messages.confirmation.applyChange", nil)
		buttons.Description = details.FileName
		buttons.Options = append(buttons.Options,
			commonchat.IConfirmationOption[GeminiToolConfirmationOutcome]{
				Label: t("messages.confirmation.yesAllowOnce", nil),
				Value: GeminiToolConfirmationOutcomeProceedOnce,
			},
			commonchat.IConfirmationOption[GeminiToolConfirmationOutcome]{
				Label: t("messages.confirmation.yesAllowAlways", nil),
				Value: GeminiToolConfirmationOutcomeProceedAlways,
			},
			commonchat.IConfirmationOption[GeminiToolConfirmationOutcome]{
				Label: t("messages.confirmation.no", nil),
				Value: GeminiToolConfirmationOutcomeCancel,
			},
		)
	case "exec":
		buttons.Question = t("messages.confirmation.allowExecution", nil)
		buttons.Description = details.Command
		buttons.Options = append(buttons.Options,
			commonchat.IConfirmationOption[GeminiToolConfirmationOutcome]{
				Label: t("messages.confirmation.yesAllowOnce", nil),
				Value: GeminiToolConfirmationOutcomeProceedOnce,
			},
			commonchat.IConfirmationOption[GeminiToolConfirmationOutcome]{
				Label: t("messages.confirmation.yesAllowAlways", nil),
				Value: GeminiToolConfirmationOutcomeProceedAlways,
			},
			commonchat.IConfirmationOption[GeminiToolConfirmationOutcome]{
				Label: t("messages.confirmation.no", nil),
				Value: GeminiToolConfirmationOutcomeCancel,
			},
		)
	case "info":
		buttons.Question = t("messages.confirmation.proceed", nil)
		if len(details.URLs) > 0 {
			buttons.Description = strings.Join(details.URLs, ";")
		} else {
			buttons.Description = details.Prompt
		}
		buttons.Options = append(buttons.Options,
			commonchat.IConfirmationOption[GeminiToolConfirmationOutcome]{
				Label: t("messages.confirmation.yesAllowOnce", nil),
				Value: GeminiToolConfirmationOutcomeProceedOnce,
			},
			commonchat.IConfirmationOption[GeminiToolConfirmationOutcome]{
				Label: t("messages.confirmation.yesAllowAlways", nil),
				Value: GeminiToolConfirmationOutcomeProceedAlways,
			},
			commonchat.IConfirmationOption[GeminiToolConfirmationOutcome]{
				Label: t("messages.confirmation.no", nil),
				Value: GeminiToolConfirmationOutcomeCancel,
			},
		)
	default:
		buttons.Question = t("messages.confirmation.allowMCPTool", map[string]any{
			"toolName":   details.ToolName,
			"serverName": details.ServerName,
		})
		buttons.Description = details.ServerName + ":" + details.ToolName
		buttons.Options = append(buttons.Options,
			commonchat.IConfirmationOption[GeminiToolConfirmationOutcome]{
				Label: t("messages.confirmation.yesAllowOnce", nil),
				Value: GeminiToolConfirmationOutcomeProceedOnce,
			},
			commonchat.IConfirmationOption[GeminiToolConfirmationOutcome]{
				Label: t("messages.confirmation.yesAlwaysAllowTool", map[string]any{
					"toolName":   details.ToolName,
					"serverName": details.ServerName,
				}),
				Value: GeminiToolConfirmationOutcomeProceedAlwaysTool,
				Params: map[string]string{
					"toolName":   details.ToolName,
					"serverName": details.ServerName,
				},
			},
			commonchat.IConfirmationOption[GeminiToolConfirmationOutcome]{
				Label: t("messages.confirmation.yesAlwaysAllowServer", map[string]any{
					"serverName": details.ServerName,
				}),
				Value: GeminiToolConfirmationOutcomeProceedAlwaysServer,
				Params: map[string]string{
					"serverName": details.ServerName,
				},
			},
			commonchat.IConfirmationOption[GeminiToolConfirmationOutcome]{
				Label: t("messages.confirmation.no", nil),
				Value: GeminiToolConfirmationOutcomeCancel,
			},
		)
	}

	return buttons
}

func (m *GeminiAgentManager) tryAutoApprove(content commonchat.IMessageToolGroupItem) bool {
	details, _ := decodeJSONCompatible[geminiManagerConfirmationDetails](content.ConfirmationDetails)
	confirmationType := details.Type

	log.Printf(
		"[GeminiAgentManager] tryAutoApprove: currentMode=%s, confirmationType=%s, callId=%s",
		m.GetMode().Mode,
		confirmationType,
		content.CallID,
	)

	m.mu.Lock()
	currentMode := m.CurrentMode
	m.mu.Unlock()

	if currentMode == geminiManagerYoloMode {
		log.Printf("[GeminiAgentManager] YOLO auto-approving %s: callId=%s", confirmationType, content.CallID)
		if _, err := m.postMessagePromise(content.CallID, GeminiToolConfirmationOutcomeProceedOnce); err != nil {
			log.Printf("[GeminiAgentManager] Failed to auto-approve %s: %v", content.CallID, err)
		}
		return true
	}

	if currentMode == geminiManagerAutoEditMode {
		if confirmationType == "edit" || confirmationType == "info" {
			log.Printf("[GeminiAgentManager] Auto-approving %s: callId=%s", confirmationType, content.CallID)
			if _, err := m.postMessagePromise(content.CallID, GeminiToolConfirmationOutcomeProceedOnce); err != nil {
				log.Printf("[GeminiAgentManager] Failed to auto-approve %s: %v", content.CallID, err)
			}
			return true
		}
	}

	return false
}

func (m *GeminiAgentManager) handleConfirmationMessage(message *commonchat.IMessageToolGroup) {
	if message == nil {
		return
	}

	for _, content := range message.Content {
		if content.Status != commonchat.ToolGroupStatusConfirming {
			continue
		}

		if m.tryAutoApprove(content) {
			continue
		}

		details, _ := decodeJSONCompatible[geminiManagerConfirmationDetails](content.ConfirmationDetails)
		buttons := m.getConfirmationButtons(content.ConfirmationDetails, geminiManagerIdentityTranslator)
		hasDetails := content.ConfirmationDetails != nil
		hasOptions := len(buttons.Options) > 0

		if buttons.Question == "" && !hasDetails {
			description := strings.TrimSpace(firstNonEmpty(content.Description, content.Name, "Tool requires confirmation"))
			m.addConfirmation(commonchat.IConfirmation[GeminiToolConfirmationOutcome]{
				Title:       geminiManagerStringPtr("Awaiting Confirmation"),
				ID:          content.CallID,
				Action:      geminiManagerStringPtr(geminiManagerConfirmationActionConfirm),
				Description: description,
				CallID:      content.CallID,
				Options: []commonchat.IConfirmationOption[GeminiToolConfirmationOutcome]{
					{
						Label: "messages.confirmation.yesAllowOnce",
						Value: GeminiToolConfirmationOutcomeProceedOnce,
					},
					{
						Label: "messages.confirmation.no",
						Value: GeminiToolConfirmationOutcomeCancel,
					},
				},
			})
			continue
		}

		if buttons.Question == "" || !hasOptions {
			continue
		}

		var commandType *string
		if details.Type == "exec" && strings.TrimSpace(details.RootCommand) != "" {
			commandType = geminiManagerStringPtr(details.RootCommand)
		}

		var title *string
		if strings.TrimSpace(details.Title) != "" {
			title = geminiManagerStringPtr(details.Title)
		}

		var action *string
		if strings.TrimSpace(details.Type) != "" {
			action = geminiManagerStringPtr(details.Type)
		}

		description := firstNonEmpty(buttons.Description, content.Description)
		m.addConfirmation(commonchat.IConfirmation[GeminiToolConfirmationOutcome]{
			Title:       title,
			ID:          content.CallID,
			Action:      action,
			Description: description,
			CallID:      content.CallID,
			Options:     buttons.Options,
			CommandType: commandType,
		})
	}
}

func (m *GeminiAgentManager) addConfirmation(data commonchat.IConfirmation[GeminiToolConfirmationOutcome]) {
	m.mu.Lock()
	defer m.mu.Unlock()

	index := -1
	for i, confirmation := range m.confirmations {
		if confirmation.ID == data.ID {
			index = i
			break
		}
	}

	if index >= 0 {
		m.confirmations[index] = baseAgentMergeConfirmation(m.confirmations[index], data)
		// TODO(refactor-go): Mirror confirmation.update IPC emit.
		return
	}

	m.confirmations = append(m.confirmations, data)
	// TODO(refactor-go): Mirror confirmation.add IPC emit.
}

func (m *GeminiAgentManager) removeConfirmationByCallID(callID string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	next := make([]commonchat.IConfirmation[GeminiToolConfirmationOutcome], 0, len(m.confirmations))
	var removedID string

	for _, confirmation := range m.confirmations {
		if confirmation.CallID == callID {
			if removedID == "" {
				removedID = confirmation.ID
			}
			continue
		}
		next = append(next, confirmation)
	}

	m.confirmations = next
	if removedID != "" {
		// TODO(refactor-go): Mirror confirmation.remove IPC emit.
	}
}

func (m *GeminiAgentManager) checkCronWithRetry(attempt int, checkAfterTimestamp ...int64) {
	delays := []time.Duration{time.Second, 2 * time.Second, 3 * time.Second}
	if attempt >= len(delays) {
		return
	}

	timestamp := time.Now().UnixMilli()
	if len(checkAfterTimestamp) > 0 {
		timestamp = checkAfterTimestamp[0]
	}

	delay := delays[attempt]
	time.AfterFunc(delay, func() {
		found := m.checkCronCommandsOnFinish(timestamp)
		if !found && attempt < len(delays)-1 {
			m.checkCronWithRetry(attempt+1, timestamp)
		}
	})
}

func (m *GeminiAgentManager) checkCronCommandsOnFinish(afterTimestamp int64) bool {
	// TODO(refactor-go): Mirror:
	// - getDatabase().getConversationMessages(conversationID, 0, 20, "DESC")
	// - detectSkillLoadRequest(textContent)
	// - buildSkillContentText(skills)
	// - extractTextFromMessage(latestMsg)
	// - processCronInMessage(...)
	// - sendMessage("[System Response]...")
	//
	// The database export and MessageMiddleware Go mirrors are not ready yet, so
	// this file keeps only the control-flow placeholder.
	_ = afterTimestamp
	return false
}

func (m *GeminiAgentManager) saveSessionMode(mode string) {
	// TODO(refactor-go): Mirror database conversation.extra.sessionMode
	// persistence via process/services/database.GetDatabase().
	_ = mode
}

func (m *GeminiAgentManager) clearLegacyYoloConfig() error {
	value, err := processutils.ProcessConfig.Get("gemini.config")
	if err != nil {
		return err
	}

	config, ok := decodeJSONCompatible[map[string]any](value)
	if !ok {
		config = map[string]any{}
	}

	yoloMode, isBool := config["yoloMode"].(bool)
	if isBool && yoloMode {
		config["yoloMode"] = false
		_, err = processutils.ProcessConfig.Set("gemini.config", config)
		return err
	}

	return nil
}

func (m *GeminiAgentManager) emitThinkingMessage(
	content string,
	status geminiManagerThinkingStatus,
) {
	m.mu.Lock()
	if m.thinkingMsgID == "" {
		m.thinkingMsgID = newGeminiManagerUUID()
		m.thinkingStartTime = time.Now().UnixMilli()
		m.thinkingContent = ""
	}

	if status == geminiManagerThinkingStateThinking {
		m.thinkingContent += content
	}

	msgID := m.thinkingMsgID
	startTime := m.thinkingStartTime

	var duration *int64
	if status == geminiManagerThinkingStateDone && startTime > 0 {
		value := time.Now().UnixMilli() - startTime
		duration = &value
	}

	if status == geminiManagerThinkingStateDone {
		if m.thinkingDBFlushTimer != nil {
			m.thinkingDBFlushTimer.Stop()
			m.thinkingDBFlushTimer = nil
		}
	} else if m.thinkingDBFlushTimer == nil {
		m.thinkingDBFlushTimer = time.AfterFunc(geminiManagerThinkingDBFlushIntervalMs, func() {
			m.flushThinkingToDB(nil, geminiManagerThinkingStateThinking)
		})
	}
	m.mu.Unlock()

	thinkingMessage := commonadapter.IResponseMessage{
		Type:           geminiManagerThinkingType,
		ConversationID: m.ConversationID,
		MsgID:          msgID,
		Data: geminiManagerThinkingPayload{
			Content:  content,
			Duration: duration,
			Status:   status,
		},
	}

	m.emitResponseMessage(thinkingMessage)

	// TODO(refactor-go): Mirror channelEventBus.emitAgentMessage(conversationID, thinkingMessage).

	if status == geminiManagerThinkingStateDone {
		m.flushThinkingToDB(duration, geminiManagerThinkingStateDone)
	}
}

func (m *GeminiAgentManager) flushThinkingToDB(
	duration *int64,
	status geminiManagerThinkingStatus,
) {
	m.mu.Lock()
	if m.thinkingDBFlushTimer != nil {
		m.thinkingDBFlushTimer.Stop()
		m.thinkingDBFlushTimer = nil
	}

	if m.thinkingMsgID == "" {
		m.mu.Unlock()
		return
	}

	msgID := m.thinkingMsgID
	content := m.thinkingContent
	startTime := m.thinkingStartTime
	m.mu.Unlock()

	message := &commonchat.IMessageThinking{
		IMessage: commonchat.IMessage[commonchat.IMessageThinkingContent]{
			IMessageBase: commonchat.IMessageBase{
				ID:             msgID,
				MsgID:          geminiManagerStringPtr(msgID),
				ConversationID: m.ConversationID,
				Type:           commonchat.TMessageTypeThinking,
				CreatedAt:      geminiManagerInt64Ptr(startTime),
				Position:       geminiManagerMessagePositionPtr(commonchat.MessagePositionLeft),
			},
			Content: commonchat.IMessageThinkingContent{
				Content:  content,
				Duration: duration,
				Status:   commonchat.ThinkingStatus(status),
			},
		},
	}

	backend := geminiManagerType
	processutils.AddOrUpdateMessage(m.ConversationID, message, &backend)
}

func (m *GeminiAgentManager) filterThinkTagsFromMessage(
	message commonadapter.IResponseMessage,
) commonadapter.IResponseMessage {
	if message.Type == geminiManagerContentType {
		if content, ok := message.Data.(string); ok {
			hasCompleteBlock := completeThinkBlockPattern.MatchString(content) ||
				completeThinkingBlockPattern.MatchString(content)
			if hasCompleteBlock {
				stripped := completeThinkBlockPattern.ReplaceAllString(content, "")
				stripped = completeThinkingBlockPattern.ReplaceAllString(stripped, "")
				stripped = collapseNewlinesPattern.ReplaceAllString(stripped, "\n\n")
				message.Data = strings.TrimSpace(stripped)
			}
		}
	}

	if message.Type == geminiManagerThoughtType {
		if content, ok := message.Data.(string); ok {
			if HasThinkTags(content) {
				message.Data = StripThinkTags(content)
			}
		}
	}

	return message
}

func (m *GeminiAgentManager) postMessagePromise(messageType string, data any) (any, error) {
	// TODO(refactor-go): Delegate to the worker pipe runtime once
	// BaseAgentManager/ForkTask exposes postMessagePromise() in Go.
	_ = messageType
	_ = data
	return nil, geminiManagerTodo("wire worker postMessagePromise(%q)", messageType)
}

func (m *GeminiAgentManager) buildOutgoingUserMessage(
	data GeminiAgentManagerSendMessageInput,
) *commonchat.IMessageText {
	now := time.Now().UnixMilli()

	message := &commonchat.IMessageText{
		IMessage: commonchat.IMessage[commonchat.IMessageTextContent]{
			IMessageBase: commonchat.IMessageBase{
				ID:             data.MsgID,
				MsgID:          geminiManagerStringPtr(data.MsgID),
				ConversationID: m.ConversationID,
				Type:           commonchat.TMessageTypeText,
				CreatedAt:      geminiManagerInt64Ptr(now),
				Position:       geminiManagerMessagePositionPtr(commonchat.MessagePositionRight),
				Hidden:         geminiManagerBoolPtr(data.Hidden),
			},
			Content: commonchat.IMessageTextContent{
				Content:  data.Input,
				CronMeta: data.CronMeta,
			},
		},
	}

	return message
}

func (m *GeminiAgentManager) emitErrorMessage(msgID string, err error) {
	m.HandleWorkerMessage(commonadapter.IResponseMessage{
		Type:           geminiManagerErrorType,
		ConversationID: m.ConversationID,
		MsgID:          msgID,
		Data:           geminiManagerErrorText(err),
	})
}

func (m *GeminiAgentManager) emitResponseMessage(message commonadapter.IResponseMessage) {
	if err := commonadapter.GeminiConversation.ResponseStream.Emit(message); err != nil {
		log.Printf("[GeminiAgentManager] Failed to emit response stream message %q: %v", message.Type, err)
	}
}

func (m *GeminiAgentManager) clearThinkingState() {
	m.mu.Lock()
	m.thinkingMsgID = ""
	m.thinkingStartTime = 0
	m.thinkingContent = ""
	m.mu.Unlock()
}

func (m *GeminiAgentManager) setStatus(status AgentStatus) {
	m.mu.Lock()
	m.Status = status
	m.mu.Unlock()
	m.syncBaseStatus()
}

func (m *GeminiAgentManager) syncBaseStatus() {
	if m.base == nil {
		return
	}

	m.mu.Lock()
	status := m.Status
	m.mu.Unlock()

	copied := status
	m.base.Status = &copied
}

func computeGeminiManagerMcpFingerprint(mcpServers []geminiManagerRawMcpServer) string {
	if len(mcpServers) == 0 {
		return geminiManagerMcpFingerprintEmptyPayload
	}

	entries := make([]geminiManagerMcpFingerprintEntry, 0, len(mcpServers))
	for _, server := range mcpServers {
		entries = append(entries, geminiManagerMcpFingerprintEntry{
			Name:         server.Name,
			Enabled:      server.Enabled,
			Status:       strings.TrimSpace(geminiManagerDerefString(server.Status)),
			TransportKey: geminiManagerTransportKey(server.Transport),
		})
	}

	sort.Slice(entries, func(i int, j int) bool {
		return entries[i].Name < entries[j].Name
	})

	encoded, err := json.Marshal(entries)
	if err != nil {
		return geminiManagerMcpFingerprintEmptyPayload
	}

	return string(encoded)
}

func geminiManagerTransportKey(transport map[string]any) string {
	transportType := geminiManagerLookupString(transport, "type")

	switch transportType {
	case string(commonconfig.McpTransportTypeStdio):
		command := geminiManagerLookupString(transport, "command")
		args := geminiManagerLookupStringSlice(transport, "args")
		return command + "|" + strings.Join(args, ",")
	default:
		return geminiManagerLookupString(transport, "url")
	}
}

func geminiManagerThoughtContent(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case map[string]any:
		return firstNonEmpty(
			geminiManagerLookupString(typed, "description"),
			geminiManagerLookupString(typed, "subject"),
		)
	default:
		if decoded, ok := decodeJSONCompatible[map[string]any](value); ok {
			return firstNonEmpty(
				geminiManagerLookupString(decoded, "description"),
				geminiManagerLookupString(decoded, "subject"),
			)
		}
	}

	return ""
}

func geminiManagerShouldSkipTransform(messageType string) bool {
	switch messageType {
	case geminiManagerThoughtType,
		geminiManagerThinkingType,
		geminiManagerFinishedType,
		geminiManagerStartType,
		geminiManagerFinishType:
		return true
	default:
		return false
	}
}

func geminiManagerToChatResponseMessage(
	message commonadapter.IResponseMessage,
) commonchat.IResponseMessage {
	return commonchat.IResponseMessage{
		Type:           message.Type,
		Data:           message.Data,
		MsgID:          message.MsgID,
		ConversationID: message.ConversationID,
		Hidden:         message.Hidden,
	}
}

func geminiManagerIdentityTranslator(key string, _ map[string]any) string {
	return key
}

func geminiManagerBoolPtr(value bool) *bool {
	if !value {
		return nil
	}
	copied := value
	return &copied
}

func geminiManagerInt64Ptr(value int64) *int64 {
	if value == 0 {
		return nil
	}
	copied := value
	return &copied
}

func geminiManagerStringPtr(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	copied := value
	return &copied
}

func geminiManagerMessagePositionPtr(
	value commonchat.MessagePosition,
) *commonchat.MessagePosition {
	copied := value
	return &copied
}

func geminiManagerDerefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func geminiManagerLookupString(object map[string]any, key string) string {
	if object == nil {
		return ""
	}

	raw, exists := object[key]
	if !exists || raw == nil {
		return ""
	}

	text, ok := raw.(string)
	if ok {
		return text
	}

	return fmt.Sprint(raw)
}

func geminiManagerLookupStringSlice(object map[string]any, key string) []string {
	if object == nil {
		return []string{}
	}

	raw, exists := object[key]
	if !exists || raw == nil {
		return []string{}
	}

	switch typed := raw.(type) {
	case []string:
		return append([]string(nil), typed...)
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			items = append(items, fmt.Sprint(item))
		}
		return items
	default:
		decoded, ok := decodeJSONCompatible[[]string](typed)
		if ok {
			return decoded
		}
	}

	return []string{}
}

func geminiManagerLookupStringMap(object map[string]any, key string) map[string]string {
	if object == nil {
		return map[string]string{}
	}

	raw, exists := object[key]
	if !exists || raw == nil {
		return map[string]string{}
	}

	switch typed := raw.(type) {
	case map[string]string:
		cloned := make(map[string]string, len(typed))
		for mapKey, value := range typed {
			cloned[mapKey] = value
		}
		return cloned
	case map[string]any:
		cloned := make(map[string]string, len(typed))
		for mapKey, value := range typed {
			cloned[mapKey] = fmt.Sprint(value)
		}
		return cloned
	default:
		decoded, ok := decodeJSONCompatible[map[string]string](typed)
		if ok {
			return decoded
		}
	}

	return map[string]string{}
}

func geminiManagerUniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))

	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		result = append(result, trimmed)
	}

	return result
}

func cloneGeminiManagerConfirmations(
	value []commonchat.IConfirmation[GeminiToolConfirmationOutcome],
) []commonchat.IConfirmation[GeminiToolConfirmationOutcome] {
	if len(value) == 0 {
		return []commonchat.IConfirmation[GeminiToolConfirmationOutcome]{}
	}

	cloned := make([]commonchat.IConfirmation[GeminiToolConfirmationOutcome], len(value))
	copy(cloned, value)
	return cloned
}

func newGeminiManagerUUID() string {
	return fmt.Sprintf("gemini-%d", time.Now().UnixNano())
}

func geminiManagerErrorText(err any) string {
	if err == nil {
		return ""
	}

	if typed, ok := err.(error); ok && typed != nil {
		return typed.Error()
	}

	encoded, marshalErr := json.Marshal(err)
	if marshalErr == nil {
		return string(encoded)
	}

	return fmt.Sprint(err)
}

func geminiManagerTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
