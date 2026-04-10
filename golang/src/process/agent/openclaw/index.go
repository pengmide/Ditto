/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package openclaw

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	commonadapter "ditto-golang/src/common/adapter"
	navigation "ditto-golang/src/common/chat/navigation"
	commonconfig "ditto-golang/src/common/config"
	commonTypes "ditto-golang/src/common/types"
	commonutils "ditto-golang/src/common/utils"
	"ditto-golang/src/process/agent/acp"
)

const (
	openClawBackendName               = commonTypes.AcpBackendOpenClawGateway
	openClawConnectionTimeout         = 30 * time.Second
	openClawConnectionRetryInterval   = 100 * time.Millisecond
	openClawPortProbeTimeout          = 300 * time.Millisecond
	openClawPermissionTimeout         = 70 * time.Second
	openClawHistoryFallbackLimit      = 5
	openClawResponseTypeContent       = "content"
	openClawResponseTypeError         = "error"
	openClawResponseTypeFinish        = "finish"
	openClawResponseTypeThought       = "thought"
	openClawResponseTypeAgentStatus   = "agent_status"
	openClawResponseTypeAcpToolCall   = "acp_tool_call"
	openClawResponseTypeAcpPermission = "acp_permission"
	openClawResponseTypePlan          = "plan"
	openClawResponseTypeToolGroup     = "tool_group"
)

type OpenClawAgentExtra struct {
	Workspace  *string `json:"workspace,omitempty"`
	SessionKey *string `json:"sessionKey,omitempty"`
	YoloMode   *bool   `json:"yoloMode,omitempty"`
}

type OpenClawAgentConfig struct {
	ID                 string                              `json:"id"`
	WorkingDir         string                              `json:"workingDir"`
	Gateway            *commonconfig.OpenClawGatewayConfig `json:"gateway,omitempty"`
	Extra              *OpenClawAgentExtra                 `json:"extra,omitempty"`
	OnStreamEvent      func(commonadapter.IResponseMessage)
	OnSignalEvent      func(commonadapter.IResponseMessage)
	OnSessionKeyUpdate func(string)
}

type openClawPendingPermission struct {
	resolve func(openClawPermissionSelection)
	reject  func(error)
}

type openClawPermissionSelection struct {
	OptionID string `json:"optionId"`
}

type openClawGatewayManagerRuntime interface {
	Start() error
	Stop() error
}

type openClawGatewayConnectionRuntime interface {
	Start()
	Stop()
	IsConnected() bool
	SessionKey() *string
	SetSessionKey(string)
	ChatSend(ChatSendParams) error
	SessionsResolve(SessionsResolveParams) (any, error)
	SessionsReset(SessionsResetParams) (any, error)
	ChatHistory(sessionKey string, limit int) (any, error)
}

type openClawGatewayManagerFactoryConfig struct {
	CLIPath string
	Port    int
}

type openClawGatewayConnectionFactoryConfig struct {
	URL            string
	Token          *string
	Password       *string
	OnEvent        func(EventFrame)
	OnHelloOk      func(HelloOk)
	OnConnectError func(error)
	OnClose        func(code int, reason string)
}

// TODO(refactor-go): Replace these package-level factory hooks with direct
// construction of OpenClawGatewayManager/OpenClawGatewayConnection once their
// Go files are migrated from placeholders.
var (
	openClawGatewayManagerFactory    func(openClawGatewayManagerFactoryConfig) (openClawGatewayManagerRuntime, error)
	openClawGatewayConnectionFactory func(openClawGatewayConnectionFactoryConfig) (openClawGatewayConnectionRuntime, error)
)

type openClawAgentStatusContent struct {
	Backend commonTypes.AcpBackend `json:"backend"`
	Status  string                 `json:"status"`
}

type openClawThoughtData struct {
	Subject     string `json:"subject"`
	Description string `json:"description"`
}

type openClawApprovalToolCall struct {
	ToolCallID string                             `json:"toolCallId,omitempty"`
	Title      string                             `json:"title,omitempty"`
	Kind       string                             `json:"kind,omitempty"`
	RawInput   map[string]any                     `json:"rawInput,omitempty"`
	Content    []commonTypes.ToolCallContentItem  `json:"content,omitempty"`
	Locations  []commonTypes.ToolCallLocationItem `json:"locations,omitempty"`
}

type openClawApprovalOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

type openClawApprovalRequest struct {
	RequestID string                    `json:"requestId"`
	ToolCall  *openClawApprovalToolCall `json:"toolCall,omitempty"`
	Options   []openClawApprovalOption  `json:"options,omitempty"`
}

type openClawAgentEvent struct {
	Stream     string                     `json:"stream"`
	Data       map[string]json.RawMessage `json:"data"`
	RunID      string                     `json:"runId,omitempty"`
	SessionKey string                     `json:"sessionKey,omitempty"`
}

type OpenClawAgent struct {
	mu sync.Mutex

	id     string
	config OpenClawAgentConfig

	gatewayManager openClawGatewayManagerRuntime
	connection     openClawGatewayConnectionRuntime
	adapter        *acp.AcpAdapter
	approvalStore  acp.AcpApprovalStore

	pendingPermissions     map[string]openClawPendingPermission
	statusMessageID        string
	disconnectTipMessageID string
	pendingNavigationTools map[string]struct{}

	currentStreamMsgID         string
	accumulatedAssistantText   string
	agentAssistantFallbackText string
	turnActive                 bool

	onStreamEvent      func(commonadapter.IResponseMessage)
	onSignalEvent      func(commonadapter.IResponseMessage)
	onSessionKeyUpdate func(string)
}

func NewOpenClawAgent(config OpenClawAgentConfig) *OpenClawAgent {
	return &OpenClawAgent{
		id:                     config.ID,
		config:                 config,
		adapter:                acp.NewAcpAdapter(config.ID, openClawBackendName),
		pendingPermissions:     make(map[string]openClawPendingPermission),
		pendingNavigationTools: make(map[string]struct{}),
		onStreamEvent:          config.OnStreamEvent,
		onSignalEvent:          config.OnSignalEvent,
		onSessionKeyUpdate:     config.OnSessionKeyUpdate,
	}
}

func (a *OpenClawAgent) Start() error {
	a.emitStatusMessage("connecting")

	gatewayConfig := a.config.Gateway
	if gatewayConfig == nil {
		gatewayConfig = &commonconfig.OpenClawGatewayConfig{}
	}

	useExternal := gatewayConfig.UseExternalGateway != nil && *gatewayConfig.UseExternalGateway
	port := GetGatewayPort()
	if gatewayConfig.Port != nil && *gatewayConfig.Port > 0 {
		port = *gatewayConfig.Port
	}

	host := "localhost"
	if gatewayConfig.Host != nil && strings.TrimSpace(*gatewayConfig.Host) != "" {
		host = strings.TrimSpace(*gatewayConfig.Host)
	}

	token := gatewayConfig.Token
	if token == nil {
		token = GetGatewayAuthToken()
	}

	password := gatewayConfig.Password
	if password == nil {
		password = GetGatewayAuthPassword()
	}

	if !useExternal {
		probeHost := host
		if host == "localhost" {
			probeHost = "127.0.0.1"
		}

		if !isTcpPortOpen(probeHost, port, openClawPortProbeTimeout) {
			if openClawGatewayManagerFactory == nil {
				a.emitStatusMessage("error")
				return fmt.Errorf("failed to start OpenClaw Gateway: missing gateway manager dependency")
			}

			cliPath := "openclaw"
			if gatewayConfig.CliPath != nil && strings.TrimSpace(*gatewayConfig.CliPath) != "" {
				cliPath = strings.TrimSpace(*gatewayConfig.CliPath)
			}

			manager, err := openClawGatewayManagerFactory(openClawGatewayManagerFactoryConfig{
				CLIPath: cliPath,
				Port:    port,
			})
			if err != nil {
				a.emitStatusMessage("error")
				return fmt.Errorf("failed to start OpenClaw Gateway: %w", err)
			}

			if err := manager.Start(); err != nil {
				a.emitStatusMessage("error")
				return fmt.Errorf("failed to start OpenClaw Gateway: %w", err)
			}

			a.mu.Lock()
			a.gatewayManager = manager
			a.mu.Unlock()
		}
	}

	if openClawGatewayConnectionFactory == nil {
		a.emitStatusMessage("error")
		return errors.New("missing gateway connection dependency")
	}

	connection, err := openClawGatewayConnectionFactory(openClawGatewayConnectionFactoryConfig{
		URL:      fmt.Sprintf("ws://%s:%d", host, port),
		Token:    token,
		Password: password,
		OnEvent: func(evt EventFrame) {
			a.handleEvent(evt)
		},
		OnHelloOk: func(hello HelloOk) {
			a.handleHelloOk(hello)
		},
		OnConnectError: func(connectErr error) {
			a.handleConnectError(connectErr)
		},
		OnClose: func(code int, reason string) {
			a.handleClose(code, reason)
		},
	})
	if err != nil {
		a.emitStatusMessage("error")
		return err
	}

	a.mu.Lock()
	a.connection = connection
	a.mu.Unlock()

	connection.Start()

	if err := a.waitForConnection(openClawConnectionTimeout); err != nil {
		a.emitStatusMessage("error")
		return err
	}

	a.emitStatusMessage("connected")

	if err := a.resolveSession(); err != nil {
		a.emitStatusMessage("error")
		return err
	}

	a.emitStatusMessage("session_active")
	return nil
}

func (a *OpenClawAgent) Stop() error {
	var stopErr error

	a.mu.Lock()
	connection := a.connection
	a.connection = nil
	manager := a.gatewayManager
	a.gatewayManager = nil
	a.pendingPermissions = make(map[string]openClawPendingPermission)
	a.pendingNavigationTools = make(map[string]struct{})
	a.currentStreamMsgID = ""
	a.accumulatedAssistantText = ""
	a.agentAssistantFallbackText = ""
	a.turnActive = false
	a.mu.Unlock()

	if connection != nil {
		connection.Stop()
	}

	if manager != nil {
		if err := manager.Stop(); err != nil {
			stopErr = err
		}
	}

	a.approvalStore.Clear()
	a.emitStream(commonadapter.IResponseMessage{
		Type:           openClawResponseTypeFinish,
		ConversationID: a.id,
		MsgID:          commonutils.UUID(),
		Data:           nil,
	})

	return stopErr
}

func (a *OpenClawAgent) SendMessage(data struct {
	Content string   `json:"content"`
	Files   []string `json:"files,omitempty"`
	MsgID   string   `json:"msg_id,omitempty"`
}) commonTypes.AcpResult {
	connection := a.currentConnection()
	if connection == nil || !connection.IsConnected() || a.currentSessionKey() == nil {
		if err := a.Start(); err != nil {
			errorText := commonutils.ParseError(err)
			a.emitErrorMessage(errorText)
			return commonTypes.AcpResult{
				Success: false,
				Error:   ptrAcpError(commonTypes.CreateAcpError(commonTypes.AcpErrorTypeUnknown, errorText, false, nil)),
			}
		}
		connection = a.currentConnection()
	}

	if connection == nil {
		errorText := "connection not available"
		a.emitErrorMessage(errorText)
		return commonTypes.AcpResult{
			Success: false,
			Error:   ptrAcpError(commonTypes.CreateAcpError(commonTypes.AcpErrorTypeUnknown, errorText, false, nil)),
		}
	}

	a.mu.Lock()
	a.turnActive = true
	a.currentStreamMsgID = ""
	a.accumulatedAssistantText = ""
	a.agentAssistantFallbackText = ""
	a.mu.Unlock()

	a.adapter.ResetMessageTracking()

	processedContent := data.Content
	if len(data.Files) > 0 {
		fileRefs := make([]string, 0, len(data.Files))
		for _, file := range data.Files {
			if strings.Contains(file, " ") {
				fileRefs = append(fileRefs, `@"`+file+`"`)
				continue
			}
			fileRefs = append(fileRefs, "@"+file)
		}
		processedContent = strings.Join(fileRefs, " ") + " " + processedContent
	}

	sessionKey := a.currentSessionKey()
	if sessionKey == nil || *sessionKey == "" {
		errorText := "session key not available"
		a.emitErrorMessage(errorText)
		return commonTypes.AcpResult{
			Success: false,
			Error:   ptrAcpError(commonTypes.CreateAcpError(commonTypes.AcpErrorTypeUnknown, errorText, false, nil)),
		}
	}

	if err := connection.ChatSend(ChatSendParams{
		SessionKey:     *sessionKey,
		Message:        processedContent,
		IdempotencyKey: commonutils.UUID(36),
	}); err != nil {
		errorText := commonutils.ParseError(err)
		a.emitErrorMessage(errorText)
		return commonTypes.AcpResult{
			Success: false,
			Error:   ptrAcpError(commonTypes.CreateAcpError(commonTypes.AcpErrorTypeUnknown, errorText, false, nil)),
		}
	}

	return commonTypes.AcpResult{
		Success: true,
		Data:    nil,
	}
}

func (a *OpenClawAgent) ConfirmMessage(data struct {
	ConfirmKey string `json:"confirmKey"`
	CallID     string `json:"callId"`
}) commonTypes.AcpResult {
	a.mu.Lock()
	pending, ok := a.pendingPermissions[data.CallID]
	if ok {
		delete(a.pendingPermissions, data.CallID)
	}
	a.mu.Unlock()

	if !ok {
		return commonTypes.AcpResult{
			Success: false,
			Error: ptrAcpError(commonTypes.CreateAcpError(
				commonTypes.AcpErrorTypeUnknown,
				fmt.Sprintf("Permission request not found: %s", data.CallID),
				false,
				nil,
			)),
		}
	}

	if data.ConfirmKey == "allow_always" {
		// TODO(refactor-go): Cache "always allow" decisions in approvalStore once
		// the OpenClaw permission confirmation flow is fully wired.
	}

	if pending.resolve != nil {
		pending.resolve(openClawPermissionSelection{
			OptionID: data.ConfirmKey,
		})
	}

	return commonTypes.AcpResult{
		Success: true,
		Data:    nil,
	}
}

func (a *OpenClawAgent) Kill() {
	if err := a.Stop(); err != nil {
		log.Printf("[OpenClawAgent] kill stop failed: %v", err)
	}
}

func (a *OpenClawAgent) IsConnected() bool {
	connection := a.currentConnection()
	return connection != nil && connection.IsConnected()
}

func (a *OpenClawAgent) HasActiveSession() bool {
	sessionKey := a.currentSessionKey()
	return sessionKey != nil && *sessionKey != ""
}

func (a *OpenClawAgent) CurrentSessionKey() *string {
	return a.currentSessionKey()
}

func (a *OpenClawAgent) waitForConnection(timeout time.Duration) error {
	startTime := time.Now()
	for {
		connection := a.currentConnection()
		if connection != nil && connection.IsConnected() {
			return nil
		}

		if time.Since(startTime) > timeout {
			return errors.New("connection timeout")
		}

		time.Sleep(openClawConnectionRetryInterval)
	}
}

func (a *OpenClawAgent) resolveSession() error {
	connection := a.currentConnection()
	if connection == nil {
		return errors.New("connection not available")
	}

	var resumeKey string
	if a.config.Extra != nil && a.config.Extra.SessionKey != nil {
		resumeKey = strings.TrimSpace(*a.config.Extra.SessionKey)
	}

	if resumeKey != "" {
		result, err := connection.SessionsResolve(SessionsResolveParams{
			Key: &resumeKey,
		})
		if err == nil {
			key := extractSessionKey(result)
			if key == "" {
				key = resumeKey
			}
			connection.SetSessionKey(key)
			return nil
		}

		log.Printf("[OpenClawAgent] Failed to resume session, using default: %v", err)
	}

	defaultKey := a.id
	reason := "new"
	resetResult, resetErr := connection.SessionsReset(SessionsResetParams{
		Key:    defaultKey,
		Reason: &reason,
	})
	if resetErr == nil {
		key := extractSessionKey(resetResult)
		if key == "" {
			key = defaultKey
		}
		connection.SetSessionKey(key)
		a.notifySessionKeyUpdate(resumeKey, key)
		return nil
	}

	log.Printf("[OpenClawAgent] Failed to reset session, trying plain resolve: %v", resetErr)

	resolveResult, resolveErr := connection.SessionsResolve(SessionsResolveParams{
		Key: &defaultKey,
	})
	if resolveErr == nil {
		key := extractSessionKey(resolveResult)
		if key == "" {
			key = defaultKey
		}
		connection.SetSessionKey(key)
		a.notifySessionKeyUpdate(resumeKey, key)
		return nil
	}

	log.Printf("[OpenClawAgent] Failed to resolve default session, falling back: %v", resolveErr)
	connection.SetSessionKey(defaultKey)
	a.notifySessionKeyUpdate(resumeKey, defaultKey)
	return nil
}

func (a *OpenClawAgent) notifySessionKeyUpdate(previousKey string, nextKey string) {
	if nextKey == "" || nextKey == previousKey || a.onSessionKeyUpdate == nil {
		return
	}

	a.onSessionKeyUpdate(nextKey)
}

func (a *OpenClawAgent) isFromOtherSession(sessionKey string) bool {
	if sessionKey == "" {
		return false
	}

	current := a.currentSessionKey()
	return current != nil && *current != "" && *current != sessionKey
}

func (a *OpenClawAgent) handleEvent(evt EventFrame) {
	switch evt.Event {
	case "chat", "chat.event":
		var event ChatEvent
		if err := json.Unmarshal(evt.Payload, &event); err != nil {
			log.Printf("[OpenClawAgent] failed to decode chat event: %v", err)
			return
		}
		a.handleChatEvent(event)
	case "agent", "agent.event":
		var event openClawAgentEvent
		if err := json.Unmarshal(evt.Payload, &event); err != nil {
			log.Printf("[OpenClawAgent] failed to decode agent event: %v", err)
			return
		}
		a.handleAgentEvent(event)
	case "exec.approval.request":
		var request openClawApprovalRequest
		if err := json.Unmarshal(evt.Payload, &request); err != nil {
			log.Printf("[OpenClawAgent] failed to decode approval request: %v", err)
			return
		}
		a.handleApprovalRequest(request)
	case "shutdown":
		a.handleDisconnect("Gateway shutdown")
	case "health", "tick":
	default:
	}
}

func (a *OpenClawAgent) handleChatEvent(event ChatEvent) {
	if a.isFromOtherSession(event.SessionKey) {
		return
	}

	a.mu.Lock()
	turnActive := a.turnActive
	a.mu.Unlock()
	if !turnActive {
		return
	}

	switch event.State {
	case "delta":
		cumulative := a.extractTextFromMessage(event.Message)
		if cumulative == "" {
			return
		}

		a.mu.Lock()
		a.agentAssistantFallbackText = ""
		if a.currentStreamMsgID == "" {
			a.currentStreamMsgID = commonutils.UUID()
			a.accumulatedAssistantText = ""
		}

		delta := cumulative
		if strings.HasPrefix(cumulative, a.accumulatedAssistantText) && len(cumulative) >= len(a.accumulatedAssistantText) {
			delta = cumulative[len(a.accumulatedAssistantText):]
			a.accumulatedAssistantText = cumulative
		} else {
			a.accumulatedAssistantText += cumulative
		}
		msgID := a.currentStreamMsgID
		a.mu.Unlock()

		if delta == "" {
			return
		}

		a.emitStream(commonadapter.IResponseMessage{
			Type:           openClawResponseTypeContent,
			ConversationID: a.id,
			MsgID:          msgID,
			Data:           delta,
		})
	case "final":
		finalText := a.extractTextFromMessage(event.Message)
		if finalText != "" {
			a.mu.Lock()
			if len(finalText) > len(a.accumulatedAssistantText) {
				if a.currentStreamMsgID == "" {
					a.currentStreamMsgID = commonutils.UUID()
					a.accumulatedAssistantText = ""
				}
				delta := finalText[len(a.accumulatedAssistantText):]
				a.accumulatedAssistantText = finalText
				msgID := a.currentStreamMsgID
				a.mu.Unlock()

				if delta != "" {
					a.emitStream(commonadapter.IResponseMessage{
						Type:           openClawResponseTypeContent,
						ConversationID: a.id,
						MsgID:          msgID,
						Data:           delta,
					})
				}
			} else {
				a.mu.Unlock()
			}
		}

		a.mu.Lock()
		currentMsgID := a.currentStreamMsgID
		fallback := a.agentAssistantFallbackText
		shouldEmitFallback := false
		if currentMsgID == "" && fallback != "" {
			fallbackMsgID := commonutils.UUID()
			a.currentStreamMsgID = fallbackMsgID
			a.accumulatedAssistantText = fallback
			currentMsgID = fallbackMsgID
			shouldEmitFallback = true
		}
		a.mu.Unlock()

		if shouldEmitFallback {
			a.emitStream(commonadapter.IResponseMessage{
				Type:           openClawResponseTypeContent,
				ConversationID: a.id,
				MsgID:          currentMsgID,
				Data:           fallback,
			})
		}

		if a.currentSessionKey() != nil {
			a.mu.Lock()
			hasMessage := a.currentStreamMsgID != ""
			a.mu.Unlock()
			if !hasMessage {
				go a.fetchAndEmitHistoryFallback(event.RunID)
				return
			}
		}

		a.handleEndTurn()
	case "aborted":
		a.handleEndTurn()
	case "error":
		errorMessage := "Unknown error"
		if event.ErrorMessage != nil && *event.ErrorMessage != "" {
			errorMessage = *event.ErrorMessage
		}
		a.emitErrorMessage(errorMessage)
		a.handleEndTurn()
	default:
		log.Printf("[OpenClawAgent] handleChatEvent: unknown state: %s", event.State)
	}
}

func (a *OpenClawAgent) extractTextFromMessage(message any) string {
	value := normalizeOpenClawValue(message)
	object, ok := value.(map[string]any)
	if !ok || object == nil {
		return ""
	}

	contentValue, hasContent := object["content"]
	if hasContent {
		switch typedContent := contentValue.(type) {
		case string:
			return typedContent
		case []any:
			parts := make([]string, 0, len(typedContent))
			for _, item := range typedContent {
				itemObject, ok := item.(map[string]any)
				if !ok {
					continue
				}
				if openClawStringValue(itemObject["type"]) != "text" {
					continue
				}
				text := openClawStringValue(itemObject["text"])
				if text != "" {
					parts = append(parts, text)
				}
			}
			return strings.Join(parts, "")
		}
	}

	return openClawStringValue(object["text"])
}

func (a *OpenClawAgent) handleAgentEvent(event openClawAgentEvent) {
	if a.isFromOtherSession(event.SessionKey) {
		return
	}

	switch event.Stream {
	case "thinking", "thought":
		delta := stringFromRaw(event.Data["delta"])
		if delta == "" {
			delta = stringFromRaw(event.Data["text"])
		}
		if delta == "" {
			return
		}

		a.emitSignal(commonadapter.IResponseMessage{
			Type:           openClawResponseTypeThought,
			ConversationID: a.id,
			MsgID:          commonutils.UUID(),
			Data: openClawThoughtData{
				Subject:     "Thinking",
				Description: delta,
			},
		})
	case "tool", "tool_call":
		status := mapToolPhaseToStatus(stringFromRaw(event.Data["phase"]), boolFromRaw(event.Data["isError"]), stringFromRaw(event.Data["status"]))
		toolName := firstNonEmpty(stringFromRaw(event.Data["name"]), stringFromRaw(event.Data["title"]))
		kind := a.inferToolKind(toolName)
		if kind == "" {
			kind = normalizeToolCallKind(stringFromRaw(event.Data["kind"]))
		}

		content := parseToolCallContent(event.Data["content"])
		if len(content) == 0 {
			if meta := stringFromRaw(event.Data["meta"]); meta != "" {
				content = []commonTypes.ToolCallContentItem{
					newToolCallTextContent(meta),
				}
			} else if args := objectFromRaw(event.Data["args"]); args != nil {
				argsJSON, _ := json.MarshalIndent(args, "", "  ")
				content = []commonTypes.ToolCallContentItem{
					newToolCallTextContent(string(argsJSON)),
				}
			}
		}

		update := commonTypes.ToolCallUpdate{
			BaseSessionUpdate: commonTypes.BaseSessionUpdate{
				SessionID: a.id,
			},
			Update: commonTypes.ToolCallUpdatePayload{
				SessionUpdate: commonTypes.SessionUpdateTypeToolCall,
				ToolCallID:    firstNonEmpty(stringFromRaw(event.Data["toolCallId"]), commonutils.UUID()),
				Status:        status,
				Title:         firstNonEmpty(toolName, "Tool Call"),
				Kind:          kind,
				RawInput:      objectFromRaw(event.Data["args"]),
				Content:       content,
			},
		}

		if navigation.NavigationInterceptor.IsNavigationTool(update.Update.Title) {
			navData := navigation.NavigationToolData{
				ToolName: update.Update.Title,
				RawInput: update.Update.RawInput,
				Content:  buildNavigationContent(content),
				Title:    update.Update.Title,
			}
			if url := navigation.NavigationInterceptor.ExtractURL(navData); url != nil {
				previewMessage := navigation.NavigationInterceptor.CreatePreviewMessage(*url, a.id, nil)
				a.emitStream(previewMessage)
			}
		}

		messages := a.adapter.ConvertSessionUpdate(update)
		for _, message := range messages {
			a.emitMessage(message)
		}
	case "lifecycle":
	case "assistant":
		text := stringFromRaw(event.Data["text"])
		if text == "" {
			return
		}

		a.mu.Lock()
		a.agentAssistantFallbackText = text
		a.mu.Unlock()
	default:
		log.Printf("[OpenClawAgent] Unhandled agent stream: %s", event.Stream)
	}
}

func (a *OpenClawAgent) handleApprovalRequest(request openClawApprovalRequest) {
	requestID := firstNonEmpty(request.RequestID, commonutils.UUID())

	a.mu.Lock()
	a.pendingPermissions[requestID] = openClawPendingPermission{
		resolve: func(_ openClawPermissionSelection) {},
		reject: func(err error) {
			log.Printf("[OpenClawAgent] Permission error: %v", err)
		},
	}
	a.mu.Unlock()

	options := make([]commonTypes.AcpPermissionOption, 0, len(request.Options))
	for _, option := range request.Options {
		options = append(options, commonTypes.AcpPermissionOption{
			OptionID: option.OptionID,
			Name:     option.Name,
			Kind:     commonTypes.AcpPermissionOptionKind(option.Kind),
		})
	}
	if len(options) == 0 {
		options = []commonTypes.AcpPermissionOption{
			{OptionID: "allow_once", Name: "Allow", Kind: commonTypes.AcpPermissionOptionKindAllowOnce},
			{OptionID: "allow_always", Name: "Always Allow", Kind: commonTypes.AcpPermissionOptionKindAllowAlways},
			{OptionID: "reject_once", Name: "Reject", Kind: commonTypes.AcpPermissionOptionKindRejectOnce},
		}
	}

	toolCall := commonTypes.AcpPermissionToolCall{
		ToolCallID: requestID,
	}
	if request.ToolCall != nil {
		toolCall.ToolCallID = firstNonEmpty(request.ToolCall.ToolCallID, requestID)
		toolCall.Title = request.ToolCall.Title
		toolCall.Kind = request.ToolCall.Kind
		toolCall.RawInput = request.ToolCall.RawInput
		toolCall.Content = request.ToolCall.Content
		toolCall.Locations = request.ToolCall.Locations
	}

	a.emitSignal(commonadapter.IResponseMessage{
		Type:           openClawResponseTypeAcpPermission,
		ConversationID: a.id,
		MsgID:          commonutils.UUID(),
		Data: commonTypes.AcpPermissionRequest{
			SessionID: a.id,
			ToolCall:  toolCall,
			Options:   options,
		},
	})

	time.AfterFunc(openClawPermissionTimeout, func() {
		a.mu.Lock()
		pending, ok := a.pendingPermissions[requestID]
		if ok {
			delete(a.pendingPermissions, requestID)
		}
		a.mu.Unlock()

		if ok && pending.reject != nil {
			pending.reject(errors.New("permission request timed out"))
		}
	})
}

func (a *OpenClawAgent) handleHelloOk(_ HelloOk) {}

func (a *OpenClawAgent) handleConnectError(err error) {
	log.Printf("[OpenClawAgent] Connection error: %v", err)
	a.emitErrorMessage(fmt.Sprintf("Connection error: %s", commonutils.ParseError(err)))
}

func (a *OpenClawAgent) handleClose(_ int, reason string) {
	a.handleDisconnect(reason)
}

func (a *OpenClawAgent) fetchAndEmitHistoryFallback(runID string) {
	sessionKey := a.currentSessionKey()
	if sessionKey == nil || *sessionKey == "" {
		a.handleEndTurn()
		return
	}

	connection := a.currentConnection()
	if connection == nil {
		a.handleEndTurn()
		return
	}

	defer a.handleEndTurn()

	result, err := connection.ChatHistory(*sessionKey, openClawHistoryFallbackLimit)
	if err != nil {
		log.Printf("[OpenClawAgent] chat.history fallback failed: %v", err)
		return
	}

	messages := extractHistoryMessages(result)
	var lastAssistant map[string]any
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		if openClawStringValue(message["role"]) != "assistant" {
			continue
		}
		messageRunID := openClawStringValue(message["runId"])
		if runID == "" || messageRunID == "" || messageRunID == runID {
			lastAssistant = message
			break
		}
	}

	text := a.extractTextFromMessage(lastAssistant)
	if text == "" {
		return
	}

	msgID := commonutils.UUID()
	a.mu.Lock()
	a.currentStreamMsgID = msgID
	a.accumulatedAssistantText = text
	a.mu.Unlock()

	a.emitStream(commonadapter.IResponseMessage{
		Type:           openClawResponseTypeContent,
		ConversationID: a.id,
		MsgID:          msgID,
		Data:           text,
	})
}

func (a *OpenClawAgent) handleEndTurn() {
	a.mu.Lock()
	a.turnActive = false
	a.currentStreamMsgID = ""
	a.accumulatedAssistantText = ""
	a.agentAssistantFallbackText = ""
	a.mu.Unlock()

	a.emitSignal(commonadapter.IResponseMessage{
		Type:           openClawResponseTypeFinish,
		ConversationID: a.id,
		MsgID:          commonutils.UUID(),
		Data:           nil,
	})
}

func (a *OpenClawAgent) inferToolKind(name string) commonTypes.ToolCallKind {
	lower := strings.ToLower(name)

	switch {
	case containsAny(lower, []string{"read", "view", "list", "search", "grep", "glob", "find", "get", "fetch"}):
		return commonTypes.ToolCallKindRead
	case containsAny(lower, []string{"write", "edit", "create", "delete", "patch", "update", "insert", "remove"}):
		return commonTypes.ToolCallKindEdit
	case containsAny(lower, []string{"exec", "run", "bash", "shell", "terminal"}):
		return commonTypes.ToolCallKindExecute
	default:
		return ""
	}
}

func (a *OpenClawAgent) handleDisconnect(_ string) {
	a.emitSignal(commonadapter.IResponseMessage{
		Type:           openClawResponseTypeFinish,
		ConversationID: a.id,
		MsgID:          commonutils.UUID(),
		Data:           nil,
	})

	a.mu.Lock()
	a.pendingPermissions = make(map[string]openClawPendingPermission)
	a.pendingNavigationTools = make(map[string]struct{})
	a.mu.Unlock()

	a.approvalStore.Clear()
}

func (a *OpenClawAgent) emitStatusMessage(status string) {
	a.mu.Lock()
	if a.statusMessageID == "" {
		a.statusMessageID = commonutils.UUID()
	}
	msgID := a.statusMessageID
	a.mu.Unlock()

	a.emitStream(commonadapter.IResponseMessage{
		Type:           openClawResponseTypeAgentStatus,
		ConversationID: a.id,
		MsgID:          msgID,
		Data: openClawAgentStatusContent{
			Backend: openClawBackendName,
			Status:  status,
		},
	})
}

func (a *OpenClawAgent) emitErrorMessage(errorText string) {
	a.emitErrorMessageWithKind(errorText, "generic")
}

func (a *OpenClawAgent) emitErrorMessageWithKind(errorText string, kind string) {
	messageID := commonutils.UUID()
	if kind == "disconnect" {
		a.mu.Lock()
		if a.disconnectTipMessageID == "" {
			a.disconnectTipMessageID = commonutils.UUID()
		}
		messageID = a.disconnectTipMessageID
		a.mu.Unlock()
	}

	a.emitStream(commonadapter.IResponseMessage{
		Type:           openClawResponseTypeError,
		ConversationID: a.id,
		MsgID:          messageID,
		Data:           errorText,
	})
}

func (a *OpenClawAgent) emitMessage(message any) {
	switch typed := message.(type) {
	case acp.AcpAdapterTextMessage:
		a.emitStream(commonadapter.IResponseMessage{
			Type:           openClawResponseTypeContent,
			ConversationID: a.id,
			MsgID:          firstNonEmpty(typed.MsgID, typed.ID),
			Data:           typed.Content.Content,
		})
	case *acp.AcpAdapterTextMessage:
		if typed != nil {
			a.emitMessage(*typed)
		}
	case acp.AcpAdapterTipsMessage:
		a.emitStream(commonadapter.IResponseMessage{
			Type:           openClawResponseTypeError,
			ConversationID: a.id,
			MsgID:          firstNonEmpty(typed.MsgID, typed.ID),
			Data:           typed.Content.Content,
		})
	case *acp.AcpAdapterTipsMessage:
		if typed != nil {
			a.emitMessage(*typed)
		}
	case acp.AcpAdapterToolCallMessage:
		a.emitStream(commonadapter.IResponseMessage{
			Type:           openClawResponseTypeAcpToolCall,
			ConversationID: a.id,
			MsgID:          firstNonEmpty(typed.MsgID, typed.ID),
			Data:           typed.Content,
		})
	case *acp.AcpAdapterToolCallMessage:
		if typed != nil {
			a.emitMessage(*typed)
		}
	case acp.AcpAdapterPlanMessage:
		a.emitStream(commonadapter.IResponseMessage{
			Type:           openClawResponseTypePlan,
			ConversationID: a.id,
			MsgID:          firstNonEmpty(typed.MsgID, typed.ID),
			Data:           typed.Content,
		})
	case *acp.AcpAdapterPlanMessage:
		if typed != nil {
			a.emitMessage(*typed)
		}
	}
}

func (a *OpenClawAgent) emitStream(message commonadapter.IResponseMessage) {
	if a.onStreamEvent == nil {
		return
	}

	a.onStreamEvent(message)
}

func (a *OpenClawAgent) emitSignal(message commonadapter.IResponseMessage) {
	if a.onSignalEvent == nil {
		return
	}

	a.onSignalEvent(message)
}

func (a *OpenClawAgent) currentConnection() openClawGatewayConnectionRuntime {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.connection
}

func (a *OpenClawAgent) currentSessionKey() *string {
	a.mu.Lock()
	connection := a.connection
	a.mu.Unlock()
	if connection == nil {
		return nil
	}

	return connection.SessionKey()
}

func isTcpPortOpen(host string, port int, timeout time.Duration) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), timeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func mapToolPhaseToStatus(phase string, isError bool, fallback string) commonTypes.ToolCallStatus {
	switch phase {
	case "result":
		if isError {
			return commonTypes.ToolCallStatusFailed
		}
		return commonTypes.ToolCallStatusCompleted
	case "start", "update", "partialResult":
		return commonTypes.ToolCallStatusInProgress
	}

	switch fallback {
	case string(commonTypes.ToolCallStatusPending):
		return commonTypes.ToolCallStatusPending
	case string(commonTypes.ToolCallStatusInProgress):
		return commonTypes.ToolCallStatusInProgress
	case string(commonTypes.ToolCallStatusCompleted):
		return commonTypes.ToolCallStatusCompleted
	case string(commonTypes.ToolCallStatusFailed):
		return commonTypes.ToolCallStatusFailed
	default:
		return commonTypes.ToolCallStatusPending
	}
}

func normalizeToolCallKind(value string) commonTypes.ToolCallKind {
	switch value {
	case string(commonTypes.ToolCallKindRead):
		return commonTypes.ToolCallKindRead
	case string(commonTypes.ToolCallKindEdit):
		return commonTypes.ToolCallKindEdit
	case string(commonTypes.ToolCallKindExecute):
		return commonTypes.ToolCallKindExecute
	default:
		return commonTypes.ToolCallKindExecute
	}
}

func newToolCallTextContent(text string) commonTypes.ToolCallContentItem {
	return commonTypes.ToolCallContentItem{
		Type: commonTypes.ToolCallContentItemTypeContent,
		Content: &commonTypes.ToolCallContentText{
			Type: commonTypes.AcpMessageContentTypeText,
			Text: text,
		},
	}
}

func parseToolCallContent(raw json.RawMessage) []commonTypes.ToolCallContentItem {
	if len(raw) == 0 {
		return nil
	}

	var content []commonTypes.ToolCallContentItem
	if err := json.Unmarshal(raw, &content); err == nil {
		return content
	}

	return nil
}

func buildNavigationContent(items []commonTypes.ToolCallContentItem) []navigation.NavigationToolContentItem {
	result := make([]navigation.NavigationToolContentItem, 0, len(items))
	for _, item := range items {
		text := ""
		if item.Content != nil {
			text = item.Content.Text
		}
		result = append(result, navigation.NavigationToolContentItem{
			Type: string(item.Type),
			Content: &navigation.NavigationToolContentText{
				Type: string(commonTypes.AcpMessageContentTypeText),
				Text: text,
			},
			Text: text,
		})
	}

	return result
}

func extractSessionKey(value any) string {
	object, ok := normalizeOpenClawValue(value).(map[string]any)
	if !ok {
		return ""
	}

	return openClawStringValue(object["key"])
}

func extractHistoryMessages(value any) []map[string]any {
	normalized := normalizeOpenClawValue(value)
	switch typed := normalized.(type) {
	case []any:
		return objectsFromArray(typed)
	case map[string]any:
		if messages, ok := typed["messages"].([]any); ok {
			return objectsFromArray(messages)
		}
	}

	return nil
}

func objectsFromArray(values []any) []map[string]any {
	result := make([]map[string]any, 0, len(values))
	for _, value := range values {
		object, ok := value.(map[string]any)
		if ok {
			result = append(result, object)
		}
	}
	return result
}

func normalizeOpenClawValue(value any) any {
	switch typed := value.(type) {
	case nil:
		return nil
	case json.RawMessage:
		if len(typed) == 0 {
			return nil
		}
		var decoded any
		if err := json.Unmarshal(typed, &decoded); err != nil {
			return nil
		}
		return decoded
	case []byte:
		if len(typed) == 0 {
			return nil
		}
		var decoded any
		if err := json.Unmarshal(typed, &decoded); err != nil {
			return nil
		}
		return decoded
	case map[string]any, []any, string, bool, float64, int:
		return typed
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return nil
		}
		var decoded any
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			return nil
		}
		return decoded
	}
}

func stringFromRaw(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}

	var value string
	if err := json.Unmarshal(raw, &value); err == nil {
		return value
	}

	return openClawStringValue(normalizeOpenClawValue(raw))
}

func boolFromRaw(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}

	var value bool
	if err := json.Unmarshal(raw, &value); err == nil {
		return value
	}

	return false
}

func objectFromRaw(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return nil
	}

	var value map[string]any
	if err := json.Unmarshal(raw, &value); err == nil {
		return value
	}

	return nil
}

func openClawStringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	default:
		return ""
	}
}

func containsAny(value string, needles []string) bool {
	for _, needle := range needles {
		if strings.Contains(value, needle) {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func ptrAcpError(err commonTypes.AcpError) *commonTypes.AcpError {
	value := err
	return &value
}
