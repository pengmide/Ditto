/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package remote

import (
	"fmt"
	"log"
	"strings"
	"time"
)

type RemoteAgentCoreConfig struct {
	ConversationID     string
	RemoteConfig       RemoteAgentConfig
	SessionKey         *string
	OnStreamEvent      func(data remoteAgentCoreResponseMessage)
	OnSignalEvent      func(data remoteAgentCoreResponseMessage)
	OnSessionKeyUpdate func(sessionKey string)
}

type RemoteAgentCore struct {
	id           string
	remoteConfig RemoteAgentConfig
	connection   remoteAgentCoreConnection
	adapter      remoteAgentCoreAdapter

	approvalStore          remoteAgentCoreApprovalStore
	pendingPermissions     map[string]remoteAgentCorePendingPermission
	statusMessageID        *string
	disconnectTipMessageID *string
	pendingNavigationTools map[string]struct{}

	currentStreamMsgID         *string
	accumulatedAssistantText   string
	agentAssistantFallbackText string

	resumeKey          *string
	onStreamEvent      func(data remoteAgentCoreResponseMessage)
	onSignalEvent      func(data remoteAgentCoreResponseMessage)
	onSessionKeyUpdate func(sessionKey string)
}

type remoteAgentCorePendingPermission struct {
	resolve func(response remoteAgentCoreApprovalResponse)
	reject  func(error)
}

type remoteAgentCoreApprovalResponse struct {
	OptionID string `json:"optionId"`
}

type remoteAgentCoreResponseMessage struct {
	Type           string `json:"type"`
	Data           any    `json:"data"`
	ConversationID string `json:"conversation_id"`
	MsgID          string `json:"msg_id"`
}

type remoteAgentCoreAcpErrorType string

const remoteAgentCoreAcpErrorTypeUnknown remoteAgentCoreAcpErrorType = "unknown"

type remoteAgentCoreAcpError struct {
	Type      remoteAgentCoreAcpErrorType `json:"type"`
	Message   string                      `json:"message"`
	Retryable bool                        `json:"retryable"`
}

type remoteAgentCoreAcpResult struct {
	Success bool                     `json:"success"`
	Data    any                      `json:"data,omitempty"`
	Error   *remoteAgentCoreAcpError `json:"error,omitempty"`
}

type remoteAgentCoreToolCallUpdate struct {
	SessionID string `json:"sessionId"`
	Update    struct {
		SessionUpdate string                               `json:"sessionUpdate"`
		ToolCallID    string                               `json:"toolCallId"`
		Status        string                               `json:"status"`
		Title         string                               `json:"title"`
		Kind          string                               `json:"kind"`
		Content       []remoteAgentCoreToolCallContentItem `json:"content,omitempty"`
	} `json:"update"`
}

type remoteAgentCoreToolCallContentItem struct {
	Type    string `json:"type"`
	Content struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

type remoteAgentCoreMessage struct {
	ID             string  `json:"id"`
	MsgID          *string `json:"msg_id,omitempty"`
	ConversationID string  `json:"conversation_id"`
	Type           string  `json:"type"`
	Position       *string `json:"position,omitempty"`
	CreatedAt      *int64  `json:"createdAt,omitempty"`
	Content        any     `json:"content"`
}

type remoteAgentCoreSendMessageInput struct {
	Content string
	Files   []string
}

type remoteAgentCoreConfirmMessageInput struct {
	ConfirmKey string
	CallID     string
}

type remoteAgentCoreEventFrame struct {
	Event   string `json:"event"`
	Payload any    `json:"payload"`
}

type remoteAgentCoreChatEvent struct {
	State        string  `json:"state"`
	Message      any     `json:"message,omitempty"`
	ErrorMessage string  `json:"errorMessage,omitempty"`
	RunID        string  `json:"runId,omitempty"`
	SessionKey   *string `json:"sessionKey,omitempty"`
}

type remoteAgentCoreHelloOk struct{}

type remoteAgentCoreApprovalRequest struct {
	RequestID string `json:"requestId"`
	ToolCall  *struct {
		ToolCallID *string        `json:"toolCallId,omitempty"`
		Title      *string        `json:"title,omitempty"`
		Kind       *string        `json:"kind,omitempty"`
		RawInput   map[string]any `json:"rawInput,omitempty"`
	} `json:"toolCall,omitempty"`
	Options []struct {
		OptionID string `json:"optionId"`
		Name     string `json:"name"`
		Kind     string `json:"kind"`
	} `json:"options,omitempty"`
}

type remoteAgentCoreAdapter interface {
	ResetMessageTracking()
	ConvertSessionUpdate(update remoteAgentCoreToolCallUpdate) []remoteAgentCoreMessage
}

type remoteAgentCoreApprovalStore interface {
	Clear()
}

type remoteAgentCoreConnection interface {
	Start() error
	Stop() error
	IsConnected() bool
	SessionKey() *string
	SetSessionKey(key string)
	ChatSend(request remoteAgentCoreChatSendRequest) error
	SessionsResolve(request remoteAgentCoreSessionKeyRequest) (remoteAgentCoreSessionKeyResult, error)
	SessionsReset(request remoteAgentCoreSessionResetRequest) (remoteAgentCoreSessionKeyResult, error)
	ChatHistory(sessionKey string, limit int) (any, error)
}

type remoteAgentCoreDeviceIdentity struct {
	DeviceID      string
	PublicKeyPEM  string
	PrivateKeyPEM string
}

type remoteAgentCoreConnectionConfig struct {
	URL                 string
	RejectUnauthorized  bool
	Token               *string
	Password            *string
	DeviceIdentity      *remoteAgentCoreDeviceIdentity
	DeviceToken         *string
	OnDeviceTokenIssued func(token string)
	OnEvent             func(evt remoteAgentCoreEventFrame)
	OnHelloOk           func(hello remoteAgentCoreHelloOk)
	OnConnectError      func(err error)
	OnClose             func(code int, reason string)
}

type remoteAgentCoreChatSendRequest struct {
	SessionKey string `json:"sessionKey"`
	Message    string `json:"message"`
}

type remoteAgentCoreSessionKeyRequest struct {
	Key string `json:"key"`
}

type remoteAgentCoreSessionResetRequest struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
}

type remoteAgentCoreSessionKeyResult struct {
	Key string `json:"key"`
}

type remoteAgentCoreDatabase interface {
	UpdateRemoteAgent(id string, updates map[string]any)
}

func NewRemoteAgentCore(config RemoteAgentCoreConfig) *RemoteAgentCore {
	return &RemoteAgentCore{
		id:                     config.ConversationID,
		remoteConfig:           config.RemoteConfig,
		adapter:                remoteAgentCoreNewACPAdapter(config.ConversationID, "remote"),
		approvalStore:          remoteAgentCoreNewApprovalStore(),
		pendingPermissions:     make(map[string]remoteAgentCorePendingPermission),
		pendingNavigationTools: make(map[string]struct{}),
		resumeKey:              cloneStringPtr(config.SessionKey),
		onStreamEvent:          config.OnStreamEvent,
		onSignalEvent:          config.OnSignalEvent,
		onSessionKeyUpdate:     config.OnSessionKeyUpdate,
	}
}

func (core *RemoteAgentCore) Start() error {
	core.emitStatusMessage("connecting")

	url := core.remoteConfig.URL
	authType := core.remoteConfig.AuthType
	authToken := cloneStringPtr(core.remoteConfig.AuthToken)

	var token *string
	var password *string
	if authType == RemoteAgentAuthTypeBearer {
		token = authToken
	}
	if authType == RemoteAgentAuthTypePassword {
		password = authToken
	}

	var deviceIdentity *remoteAgentCoreDeviceIdentity
	if core.remoteConfig.DeviceID != nil {
		deviceIdentity = &remoteAgentCoreDeviceIdentity{
			DeviceID:      *core.remoteConfig.DeviceID,
			PublicKeyPEM:  remoteAgentCoreStringValue(core.remoteConfig.DevicePublicKey),
			PrivateKeyPEM: remoteAgentCoreStringValue(core.remoteConfig.DevicePrivateKey),
		}
	}

	connection, err := remoteAgentCoreNewOpenClawGatewayConnection(remoteAgentCoreConnectionConfig{
		URL:                url,
		RejectUnauthorized: !remoteAgentCoreBoolValue(core.remoteConfig.AllowInsecure),
		Token:              token,
		Password:           password,
		DeviceIdentity:     deviceIdentity,
		DeviceToken:        cloneStringPtr(core.remoteConfig.DeviceToken),
		OnDeviceTokenIssued: func(token string) {
			core.persistDeviceToken(token)
		},
		OnEvent: func(evt remoteAgentCoreEventFrame) {
			core.handleEvent(evt)
		},
		OnHelloOk: func(hello remoteAgentCoreHelloOk) {
			core.handleHelloOk(hello)
		},
		OnConnectError: func(err error) {
			core.handleConnectError(err)
		},
		OnClose: func(code int, reason string) {
			core.handleClose(code, reason)
		},
	})
	if err != nil {
		core.emitStatusMessage("error")
		return err
	}

	core.connection = connection
	if err := core.connection.Start(); err != nil {
		core.emitStatusMessage("error")
		return err
	}

	if err := core.waitForConnection(30 * time.Second); err != nil {
		core.emitStatusMessage("error")
		return err
	}

	core.emitStatusMessage("connected")

	if err := core.resolveSession(); err != nil {
		core.emitStatusMessage("error")
		return err
	}

	core.emitStatusMessage("session_active")
	return nil
}

func (core *RemoteAgentCore) Stop() error {
	if core.connection != nil {
		if err := core.connection.Stop(); err != nil {
			return err
		}
		core.connection = nil
	}

	if core.approvalStore != nil {
		core.approvalStore.Clear()
	}

	core.pendingPermissions = make(map[string]remoteAgentCorePendingPermission)
	core.pendingNavigationTools = make(map[string]struct{})

	core.emitStream(remoteAgentCoreResponseMessage{
		Type:           "finish",
		ConversationID: core.id,
		MsgID:          remoteAgentCoreUUID(),
		Data:           nil,
	})

	return nil
}

func (core *RemoteAgentCore) SendMessage(data remoteAgentCoreSendMessageInput) remoteAgentCoreAcpResult {
	if core.connection == nil || !core.connection.IsConnected() || core.connection.SessionKey() == nil {
		if err := core.Start(); err != nil {
			errorMsg := remoteAgentCoreErrorText(err)
			core.emitErrorMessage(errorMsg, "generic")
			return remoteAgentCoreAcpResult{
				Success: false,
				Error:   remoteAgentCoreCreateAcpError(remoteAgentCoreAcpErrorTypeUnknown, errorMsg, false),
			}
		}
	}

	core.currentStreamMsgID = nil
	core.accumulatedAssistantText = ""
	core.agentAssistantFallbackText = ""
	if core.adapter != nil {
		core.adapter.ResetMessageTracking()
	}

	processedContent := data.Content
	if len(data.Files) > 0 {
		fileRefs := make([]string, 0, len(data.Files))
		for _, file := range data.Files {
			if strings.Contains(file, " ") {
				fileRefs = append(fileRefs, `@"`+file+`"`)
			} else {
				fileRefs = append(fileRefs, "@"+file)
			}
		}
		processedContent = strings.Join(fileRefs, " ") + " " + processedContent
	}

	sessionKey := core.currentSessionKey()
	if sessionKey == nil {
		err := fmt.Errorf("remote agent session not available")
		errorMsg := remoteAgentCoreErrorText(err)
		core.emitErrorMessage(errorMsg, "generic")
		return remoteAgentCoreAcpResult{
			Success: false,
			Error:   remoteAgentCoreCreateAcpError(remoteAgentCoreAcpErrorTypeUnknown, errorMsg, false),
		}
	}

	if err := core.connection.ChatSend(remoteAgentCoreChatSendRequest{
		SessionKey: *sessionKey,
		Message:    processedContent,
	}); err != nil {
		errorMsg := remoteAgentCoreErrorText(err)
		core.emitErrorMessage(errorMsg, "generic")
		return remoteAgentCoreAcpResult{
			Success: false,
			Error:   remoteAgentCoreCreateAcpError(remoteAgentCoreAcpErrorTypeUnknown, errorMsg, false),
		}
	}

	return remoteAgentCoreAcpResult{
		Success: true,
		Data:    nil,
	}
}

func (core *RemoteAgentCore) ConfirmMessage(data remoteAgentCoreConfirmMessageInput) remoteAgentCoreAcpResult {
	pending, ok := core.pendingPermissions[data.CallID]
	if !ok {
		return remoteAgentCoreAcpResult{
			Success: false,
			Error: remoteAgentCoreCreateAcpError(
				remoteAgentCoreAcpErrorTypeUnknown,
				fmt.Sprintf("Permission request not found: %s", data.CallID),
				false,
			),
		}
	}

	delete(core.pendingPermissions, data.CallID)
	if pending.resolve != nil {
		pending.resolve(remoteAgentCoreApprovalResponse{OptionID: data.ConfirmKey})
	}

	return remoteAgentCoreAcpResult{Success: true, Data: nil}
}

func (core *RemoteAgentCore) Kill() {
	if err := core.Stop(); err != nil {
		log.Printf("[RemoteAgentCore] stop during kill failed: %v", err)
	}
}

func (core *RemoteAgentCore) waitForConnection(timeout time.Duration) error {
	startTime := time.Now()
	for core.connection == nil || !core.connection.IsConnected() {
		if time.Since(startTime) > timeout {
			return fmt.Errorf("Remote agent connection timeout")
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

func (core *RemoteAgentCore) resolveSession() error {
	if core.connection == nil {
		return fmt.Errorf("Connection not available")
	}

	if core.resumeKey != nil && *core.resumeKey != "" {
		result, err := core.connection.SessionsResolve(remoteAgentCoreSessionKeyRequest{Key: *core.resumeKey})
		if err == nil {
			core.connection.SetSessionKey(result.Key)
			return nil
		}
		log.Printf("[RemoteAgentCore] Failed to resume session, using default: %v", err)
	}

	defaultKey := core.id
	resetResult, err := core.connection.SessionsReset(remoteAgentCoreSessionResetRequest{
		Key:    defaultKey,
		Reason: "new",
	})
	if err == nil {
		core.connection.SetSessionKey(resetResult.Key)
	} else {
		log.Printf("[RemoteAgentCore] Failed to reset session, trying plain resolve: %v", err)
		resolveResult, resolveErr := core.connection.SessionsResolve(remoteAgentCoreSessionKeyRequest{Key: defaultKey})
		if resolveErr == nil {
			core.connection.SetSessionKey(resolveResult.Key)
		} else {
			log.Printf("[RemoteAgentCore] Failed to resolve default session, falling back: %v", resolveErr)
			core.connection.SetSessionKey(defaultKey)
		}
	}

	sessionKey := core.currentSessionKey()
	if sessionKey != nil {
		if core.resumeKey == nil || *sessionKey != *core.resumeKey {
			if core.onSessionKeyUpdate != nil {
				core.onSessionKeyUpdate(*sessionKey)
			}
		}
	}

	return nil
}

func (core *RemoteAgentCore) isFromOtherSession(sessionKey *string) bool {
	current := core.currentSessionKey()
	return sessionKey != nil && current != nil && *sessionKey != *current
}

func (core *RemoteAgentCore) handleEvent(evt remoteAgentCoreEventFrame) {
	switch evt.Event {
	case "chat", "chat.event":
		core.handleChatEvent(remoteAgentCoreDecodeChatEvent(evt.Payload))
	case "agent", "agent.event":
		core.handleAgentEvent(evt.Payload)
	case "exec.approval.request":
		core.handleApprovalRequest(evt.Payload)
	case "shutdown":
		core.handleDisconnect("Remote gateway shutdown")
	case "health", "tick":
	default:
	}
}

func (core *RemoteAgentCore) handleChatEvent(event remoteAgentCoreChatEvent) {
	if core.isFromOtherSession(event.SessionKey) {
		return
	}

	switch event.State {
	case "delta":
		cumulative := core.extractTextFromMessage(event.Message)
		if cumulative == "" {
			return
		}

		if core.currentStreamMsgID == nil {
			id := remoteAgentCoreUUID()
			core.currentStreamMsgID = &id
			core.accumulatedAssistantText = ""
		}

		delta := ""
		if len(cumulative) >= len(core.accumulatedAssistantText) &&
			strings.HasPrefix(cumulative, core.accumulatedAssistantText) {
			delta = cumulative[len(core.accumulatedAssistantText):]
			core.accumulatedAssistantText = cumulative
		} else {
			delta = cumulative
			core.accumulatedAssistantText += cumulative
		}

		if delta == "" {
			return
		}

		core.emitStream(remoteAgentCoreResponseMessage{
			Type:           "content",
			ConversationID: core.id,
			MsgID:          *core.currentStreamMsgID,
			Data:           delta,
		})

	case "final":
		if event.Message != nil {
			finalText := core.extractTextFromMessage(event.Message)
			if finalText != "" && len(finalText) > len(core.accumulatedAssistantText) {
				if core.currentStreamMsgID == nil {
					id := remoteAgentCoreUUID()
					core.currentStreamMsgID = &id
					core.accumulatedAssistantText = ""
				}
				delta := finalText[len(core.accumulatedAssistantText):]
				core.accumulatedAssistantText = finalText
				core.emitStream(remoteAgentCoreResponseMessage{
					Type:           "content",
					ConversationID: core.id,
					MsgID:          *core.currentStreamMsgID,
					Data:           delta,
				})
			}
		}

		if core.currentStreamMsgID == nil && core.agentAssistantFallbackText != "" {
			fallback := core.agentAssistantFallbackText
			fallbackMsgID := remoteAgentCoreUUID()
			core.currentStreamMsgID = &fallbackMsgID
			core.accumulatedAssistantText = fallback
			core.emitStream(remoteAgentCoreResponseMessage{
				Type:           "content",
				ConversationID: core.id,
				MsgID:          fallbackMsgID,
				Data:           fallback,
			})
		}

		if core.currentStreamMsgID == nil && core.currentSessionKey() != nil {
			core.fetchAndEmitHistoryFallback(event.RunID)
			return
		}

		core.handleEndTurn()

	case "aborted":
		core.handleEndTurn()

	case "error":
		errorMessage := event.ErrorMessage
		if errorMessage == "" {
			errorMessage = "Unknown error"
		}
		core.emitErrorMessage(errorMessage, "generic")
		core.handleEndTurn()

	default:
		log.Printf("[RemoteAgentCore] handleChatEvent: unknown state: %s", event.State)
	}
}

func (core *RemoteAgentCore) extractTextFromMessage(message any) string {
	if message == nil {
		return ""
	}

	record, ok := message.(map[string]any)
	if !ok {
		return ""
	}

	if content, ok := record["content"].(string); ok {
		return content
	}

	if contentArray, ok := record["content"].([]any); ok {
		builder := strings.Builder{}
		for _, item := range contentArray {
			itemMap, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if itemMap["type"] != "text" {
				continue
			}
			if text, ok := itemMap["text"].(string); ok {
				builder.WriteString(text)
			}
		}
		return builder.String()
	}

	if text, ok := record["text"].(string); ok {
		return text
	}

	return ""
}

func (core *RemoteAgentCore) handleAgentEvent(payload any) {
	event := remoteAgentCoreDecodeAgentEvent(payload)
	if core.isFromOtherSession(event.SessionKey) {
		return
	}

	switch event.Stream {
	case "thinking", "thought":
		delta, _ := event.Data["delta"].(string)
		if delta == "" {
			delta, _ = event.Data["text"].(string)
		}
		if delta == "" {
			return
		}

		if core.onSignalEvent != nil {
			core.onSignalEvent(remoteAgentCoreResponseMessage{
				Type:           "thought",
				ConversationID: core.id,
				MsgID:          remoteAgentCoreUUID(),
				Data: map[string]any{
					"subject":     "Thinking",
					"description": delta,
				},
			})
		}

	case "tool", "tool_call":
		phase, _ := event.Data["phase"].(string)
		status := "pending"
		if phase == "result" {
			if isError, _ := event.Data["isError"].(bool); isError {
				status = "failed"
			} else {
				status = "completed"
			}
		} else if phase == "start" || phase == "update" || phase == "partialResult" {
			status = "in_progress"
		} else if typedStatus, ok := event.Data["status"].(string); ok && typedStatus != "" {
			status = typedStatus
		}

		toolName, _ := event.Data["name"].(string)
		if toolName == "" {
			toolName, _ = event.Data["title"].(string)
		}
		if toolName == "" {
			toolName = "Tool Call"
		}

		kind := core.inferToolKind(toolName)
		if kind == "" {
			if typedKind, ok := event.Data["kind"].(string); ok && typedKind != "" {
				kind = typedKind
			} else {
				kind = "execute"
			}
		}

		var content []remoteAgentCoreToolCallContentItem
		if meta, ok := event.Data["meta"].(string); ok && meta != "" {
			content = append(content, remoteAgentCoreTextContentItem(meta))
		} else if args, ok := event.Data["args"].(map[string]any); ok {
			content = append(content, remoteAgentCoreTextContentItem(remoteAgentCoreJSONString(args)))
		}

		update := remoteAgentCoreToolCallUpdate{
			SessionID: core.id,
		}
		update.Update.SessionUpdate = "tool_call"
		if toolCallID, ok := event.Data["toolCallId"].(string); ok && toolCallID != "" {
			update.Update.ToolCallID = toolCallID
		} else {
			update.Update.ToolCallID = remoteAgentCoreUUID()
		}
		update.Update.Status = status
		update.Update.Title = toolName
		update.Update.Kind = kind
		update.Update.Content = content

		// TODO(refactor-go): wire NavigationInterceptor.isNavigationTool /
		// extractUrl / createPreviewMessage for remote tool-call previews.

		if core.adapter != nil {
			messages := core.adapter.ConvertSessionUpdate(update)
			for _, message := range messages {
				core.emitMessage(message)
			}
		}

	case "lifecycle":
		return

	case "assistant":
		if text, ok := event.Data["text"].(string); ok && text != "" {
			core.agentAssistantFallbackText = text
		}

	default:
		log.Printf("[RemoteAgentCore] Unhandled agent stream: %s", event.Stream)
	}
}

func (core *RemoteAgentCore) handleApprovalRequest(payload any) {
	request := remoteAgentCoreDecodeApprovalRequest(payload)
	requestID := request.RequestID
	if requestID == "" {
		requestID = remoteAgentCoreUUID()
	}

	core.pendingPermissions[requestID] = remoteAgentCorePendingPermission{
		resolve: func(_ remoteAgentCoreApprovalResponse) {},
		reject: func(err error) {
			log.Printf("[RemoteAgentCore] Permission error: %v", err)
		},
	}

	if core.onSignalEvent != nil {
		toolCall := map[string]any{
			"toolCallId": requestID,
		}
		if request.ToolCall != nil {
			if request.ToolCall.ToolCallID != nil {
				toolCall["toolCallId"] = *request.ToolCall.ToolCallID
			}
			if request.ToolCall.Title != nil {
				toolCall["title"] = *request.ToolCall.Title
			}
			if request.ToolCall.Kind != nil {
				toolCall["kind"] = *request.ToolCall.Kind
			}
			if request.ToolCall.RawInput != nil {
				toolCall["rawInput"] = request.ToolCall.RawInput
			}
		}

		options := make([]map[string]any, 0)
		if len(request.Options) > 0 {
			for _, option := range request.Options {
				options = append(options, map[string]any{
					"optionId": option.OptionID,
					"name":     option.Name,
					"kind":     option.Kind,
				})
			}
		} else {
			options = []map[string]any{
				{"optionId": "allow_once", "name": "Allow", "kind": "allow_once"},
				{"optionId": "allow_always", "name": "Always Allow", "kind": "allow_always"},
				{"optionId": "reject_once", "name": "Reject", "kind": "reject_once"},
			}
		}

		core.onSignalEvent(remoteAgentCoreResponseMessage{
			Type:           "acp_permission",
			ConversationID: core.id,
			MsgID:          remoteAgentCoreUUID(),
			Data: map[string]any{
				"sessionId": core.id,
				"toolCall":  toolCall,
				"options":   options,
			},
		})
	}

	time.AfterFunc(70*time.Second, func() {
		pending, ok := core.pendingPermissions[requestID]
		if !ok {
			return
		}
		delete(core.pendingPermissions, requestID)
		if pending.reject != nil {
			pending.reject(fmt.Errorf("Permission request timed out"))
		}
	})
}

func (core *RemoteAgentCore) handleHelloOk(_ remoteAgentCoreHelloOk) {}

func (core *RemoteAgentCore) handleConnectError(err error) {
	log.Printf("[RemoteAgentCore] Connection error: %v", err)
	core.emitErrorMessage("Connection error: "+remoteAgentCoreErrorText(err), "generic")
}

func (core *RemoteAgentCore) handleClose(_ int, reason string) {
	core.handleDisconnect(reason)
}

func (core *RemoteAgentCore) persistDeviceToken(token string) {
	go func() {
		db, err := remoteAgentCoreGetDatabase()
		if err != nil {
			log.Printf("[RemoteAgentCore] Failed to persist device token: %v", err)
			return
		}
		db.UpdateRemoteAgent(core.remoteConfig.ID, map[string]any{"device_token": token})
	}()
}

func (core *RemoteAgentCore) fetchAndEmitHistoryFallback(runID string) {
	sessionKey := core.currentSessionKey()
	if sessionKey == nil {
		core.handleEndTurn()
		return
	}

	result, err := core.connection.ChatHistory(*sessionKey, 5)
	if err != nil {
		log.Printf("[RemoteAgentCore] chat.history fallback failed: %v", err)
		core.handleEndTurn()
		return
	}

	var messages []any
	if list, ok := result.([]any); ok {
		messages = list
	} else if record, ok := result.(map[string]any); ok {
		if typed, ok := record["messages"].([]any); ok {
			messages = typed
		}
	}

	for index := len(messages) - 1; index >= 0; index-- {
		record, ok := messages[index].(map[string]any)
		if !ok {
			continue
		}
		role, _ := record["role"].(string)
		eventRunID, _ := record["runId"].(string)
		if role != "assistant" {
			continue
		}
		if runID != "" && eventRunID != "" && eventRunID != runID {
			continue
		}

		text := core.extractTextFromMessage(record)
		if text != "" {
			msgID := remoteAgentCoreUUID()
			core.currentStreamMsgID = &msgID
			core.accumulatedAssistantText = text
			core.emitStream(remoteAgentCoreResponseMessage{
				Type:           "content",
				ConversationID: core.id,
				MsgID:          msgID,
				Data:           text,
			})
		}
		break
	}

	core.handleEndTurn()
}

func (core *RemoteAgentCore) handleEndTurn() {
	core.currentStreamMsgID = nil
	core.accumulatedAssistantText = ""
	core.agentAssistantFallbackText = ""

	if core.onSignalEvent != nil {
		core.onSignalEvent(remoteAgentCoreResponseMessage{
			Type:           "finish",
			ConversationID: core.id,
			MsgID:          remoteAgentCoreUUID(),
			Data:           nil,
		})
	}
}

func (core *RemoteAgentCore) inferToolKind(name string) string {
	n := strings.ToLower(name)
	if remoteAgentCoreContainsAny(n, "read", "view", "list", "search", "grep", "glob", "find", "get", "fetch") {
		return "read"
	}
	if remoteAgentCoreContainsAny(n, "write", "edit", "create", "delete", "patch", "update", "insert", "remove") {
		return "edit"
	}
	if remoteAgentCoreContainsAny(n, "exec", "run", "bash", "shell", "terminal") {
		return "execute"
	}
	return ""
}

func (core *RemoteAgentCore) handleDisconnect(reason string) {
	_ = reason

	if core.onSignalEvent != nil {
		core.onSignalEvent(remoteAgentCoreResponseMessage{
			Type:           "finish",
			ConversationID: core.id,
			MsgID:          remoteAgentCoreUUID(),
			Data:           nil,
		})
	}

	core.pendingPermissions = make(map[string]remoteAgentCorePendingPermission)
	if core.approvalStore != nil {
		core.approvalStore.Clear()
	}
	core.pendingNavigationTools = make(map[string]struct{})
}

func (core *RemoteAgentCore) emitStatusMessage(status string) {
	if core.statusMessageID == nil {
		id := remoteAgentCoreUUID()
		core.statusMessageID = &id
	}

	now := time.Now().UnixMilli()
	position := "center"
	message := remoteAgentCoreMessage{
		ID:             *core.statusMessageID,
		MsgID:          cloneStringPtr(core.statusMessageID),
		ConversationID: core.id,
		Type:           "agent_status",
		Position:       &position,
		CreatedAt:      &now,
		Content: map[string]any{
			"backend":   "remote",
			"status":    status,
			"agentName": core.remoteConfig.Name,
		},
	}

	core.emitMessage(message)
}

func (core *RemoteAgentCore) emitErrorMessage(errorText string, kind string) {
	var messageID string
	if kind == "disconnect" {
		if core.disconnectTipMessageID == nil {
			id := remoteAgentCoreUUID()
			core.disconnectTipMessageID = &id
		}
		messageID = *core.disconnectTipMessageID
	} else {
		messageID = remoteAgentCoreUUID()
	}

	now := time.Now().UnixMilli()
	position := "center"
	message := remoteAgentCoreMessage{
		ID:             messageID,
		MsgID:          &messageID,
		ConversationID: core.id,
		Type:           "tips",
		Position:       &position,
		CreatedAt:      &now,
		Content: map[string]any{
			"content": errorText,
			"type":    "error",
		},
	}

	core.emitMessage(message)
}

func (core *RemoteAgentCore) emitMessage(message remoteAgentCoreMessage) {
	finalMsgID := message.ID
	if message.MsgID != nil && *message.MsgID != "" {
		finalMsgID = *message.MsgID
	}

	responseMessage := remoteAgentCoreResponseMessage{
		Type:           "",
		Data:           nil,
		ConversationID: core.id,
		MsgID:          finalMsgID,
	}

	switch message.Type {
	case "text":
		responseMessage.Type = "content"
		if content, ok := message.Content.(map[string]any); ok {
			responseMessage.Data = content["content"]
		}
	case "agent_status":
		responseMessage.Type = "agent_status"
		responseMessage.Data = message.Content
	case "tips":
		responseMessage.Type = "error"
		if content, ok := message.Content.(map[string]any); ok {
			responseMessage.Data = content["content"]
		}
	case "acp_tool_call":
		responseMessage.Type = "acp_tool_call"
		responseMessage.Data = message.Content
	case "plan":
		responseMessage.Type = "plan"
		responseMessage.Data = message.Content
	case "tool_group":
		responseMessage.Type = "tool_group"
		responseMessage.Data = message.Content
	default:
		return
	}

	core.emitStream(responseMessage)
}

func (core *RemoteAgentCore) IsConnected() bool {
	return core.connection != nil && core.connection.IsConnected()
}

func (core *RemoteAgentCore) HasActiveSession() bool {
	return core.currentSessionKey() != nil
}

func (core *RemoteAgentCore) CurrentSessionKey() *string {
	return cloneStringPtr(core.currentSessionKey())
}

func (core *RemoteAgentCore) currentSessionKey() *string {
	if core.connection == nil {
		return nil
	}
	return core.connection.SessionKey()
}

func (core *RemoteAgentCore) emitStream(message remoteAgentCoreResponseMessage) {
	if core.onStreamEvent != nil {
		core.onStreamEvent(message)
	}
}

func remoteAgentCoreCreateAcpError(errorType remoteAgentCoreAcpErrorType, message string, retryable bool) *remoteAgentCoreAcpError {
	return &remoteAgentCoreAcpError{
		Type:      errorType,
		Message:   message,
		Retryable: retryable,
	}
}

func remoteAgentCoreDecodeChatEvent(value any) remoteAgentCoreChatEvent {
	event, ok := value.(remoteAgentCoreChatEvent)
	if ok {
		return event
	}

	record, ok := value.(map[string]any)
	if !ok {
		return remoteAgentCoreChatEvent{}
	}

	event = remoteAgentCoreChatEvent{}
	if state, ok := record["state"].(string); ok {
		event.State = state
	}
	event.Message = record["message"]
	if message, ok := record["errorMessage"].(string); ok {
		event.ErrorMessage = message
	}
	if runID, ok := record["runId"].(string); ok {
		event.RunID = runID
	}
	if sessionKey, ok := record["sessionKey"].(string); ok {
		event.SessionKey = &sessionKey
	}

	return event
}

type remoteAgentCoreAgentEvent struct {
	Stream     string
	Data       map[string]any
	RunID      string
	SessionKey *string
}

func remoteAgentCoreDecodeAgentEvent(value any) remoteAgentCoreAgentEvent {
	record, ok := value.(map[string]any)
	if !ok {
		return remoteAgentCoreAgentEvent{}
	}

	event := remoteAgentCoreAgentEvent{
		Data: map[string]any{},
	}
	if stream, ok := record["stream"].(string); ok {
		event.Stream = stream
	}
	if data, ok := record["data"].(map[string]any); ok && data != nil {
		event.Data = data
	}
	if runID, ok := record["runId"].(string); ok {
		event.RunID = runID
	}
	if sessionKey, ok := record["sessionKey"].(string); ok {
		event.SessionKey = &sessionKey
	}
	return event
}

func remoteAgentCoreDecodeApprovalRequest(value any) remoteAgentCoreApprovalRequest {
	request, ok := value.(remoteAgentCoreApprovalRequest)
	if ok {
		return request
	}

	record, ok := value.(map[string]any)
	if !ok {
		return remoteAgentCoreApprovalRequest{}
	}

	request = remoteAgentCoreApprovalRequest{}
	if requestID, ok := record["requestId"].(string); ok {
		request.RequestID = requestID
	}

	if toolCallValue, ok := record["toolCall"].(map[string]any); ok {
		request.ToolCall = &struct {
			ToolCallID *string        `json:"toolCallId,omitempty"`
			Title      *string        `json:"title,omitempty"`
			Kind       *string        `json:"kind,omitempty"`
			RawInput   map[string]any `json:"rawInput,omitempty"`
		}{}
		if value, ok := toolCallValue["toolCallId"].(string); ok {
			request.ToolCall.ToolCallID = &value
		}
		if value, ok := toolCallValue["title"].(string); ok {
			request.ToolCall.Title = &value
		}
		if value, ok := toolCallValue["kind"].(string); ok {
			request.ToolCall.Kind = &value
		}
		if value, ok := toolCallValue["rawInput"].(map[string]any); ok {
			request.ToolCall.RawInput = value
		}
	}

	if options, ok := record["options"].([]any); ok {
		request.Options = make([]struct {
			OptionID string `json:"optionId"`
			Name     string `json:"name"`
			Kind     string `json:"kind"`
		}, 0, len(options))
		for _, optionValue := range options {
			optionMap, ok := optionValue.(map[string]any)
			if !ok {
				continue
			}
			option := struct {
				OptionID string `json:"optionId"`
				Name     string `json:"name"`
				Kind     string `json:"kind"`
			}{}
			option.OptionID, _ = optionMap["optionId"].(string)
			option.Name, _ = optionMap["name"].(string)
			option.Kind, _ = optionMap["kind"].(string)
			request.Options = append(request.Options, option)
		}
	}

	return request
}

func remoteAgentCoreTextContentItem(text string) remoteAgentCoreToolCallContentItem {
	item := remoteAgentCoreToolCallContentItem{Type: "content"}
	item.Content.Type = "text"
	item.Content.Text = text
	return item
}

func remoteAgentCoreJSONString(value any) string {
	return fmt.Sprintf("%v", value)
}

func remoteAgentCoreContainsAny(value string, patterns ...string) bool {
	for _, pattern := range patterns {
		if strings.Contains(value, pattern) {
			return true
		}
	}
	return false
}

func remoteAgentCoreUUID() string {
	return fmt.Sprintf("TODO-refactor-go-uuid-%d", time.Now().UnixNano())
}

func remoteAgentCoreStringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func remoteAgentCoreBoolValue(value *bool) bool {
	return value != nil && *value
}

func remoteAgentCoreErrorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func remoteAgentCoreNewACPAdapter(_ string, _ string) remoteAgentCoreAdapter {
	// TODO(refactor-go): wire process/agent/acp/AcpAdapter for RemoteAgentCore.
	return nil
}

func remoteAgentCoreNewApprovalStore() remoteAgentCoreApprovalStore {
	// TODO(refactor-go): wire process/agent/acp/ApprovalStore for RemoteAgentCore.
	return nil
}

func remoteAgentCoreNewOpenClawGatewayConnection(_ remoteAgentCoreConnectionConfig) (remoteAgentCoreConnection, error) {
	return nil, fmt.Errorf("TODO(refactor-go): wire process/agent/openclaw/OpenClawGatewayConnection for RemoteAgentCore")
}

func remoteAgentCoreGetDatabase() (remoteAgentCoreDatabase, error) {
	return nil, fmt.Errorf("TODO(refactor-go): wire process/services/database.GetDatabase() for RemoteAgentCore")
}

func cloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}
