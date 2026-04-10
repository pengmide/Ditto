/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"reflect"
	"strings"
	"sync"
	"time"

	commonchat "ditto-golang/src/common/chat"
	commonconfig "ditto-golang/src/common/config"
	commonutils "ditto-golang/src/common/utils"
	database "ditto-golang/src/process/services/database"
	task "ditto-golang/src/process/task"
)

const toolContinuationWaitMs = 15 * time.Second

type StreamCallback func(chunk commonchat.TMessage, insert bool)

type channelMessageServiceStreamState struct {
	MsgID    string
	Callback StreamCallback
	Buffer   string

	Resolve chan string
	Reject  chan error

	TurnCount   int
	FinishCount int

	LastVisibleMessageType *commonchat.TMessageType
	FinishTimer            *time.Timer
}

type channelMessageServicePendingCallback struct {
	Message commonchat.TMessage
	Insert  bool
}

// ChannelMessageService mirrors src/process/channels/agent/ChannelMessageService.ts.
//
// TODO(refactor-go): Replace channelMessageServiceGetDatabase and
// channelMessageServiceGetWorkerTaskManager with direct imports from:
// - src/process/services/database/index.ts
// - src/process/task/workerTaskManagerSingleton.ts
// once those Go files expose stable package-level entry points.
// This file intentionally keeps the external capability boundaries as explicit
// direct call sites rather than adding local adapter packages.
type ChannelMessageService struct {
	mu sync.RWMutex

	activeStreams  map[string]*channelMessageServiceStreamState
	eventCleanup   func()
	initialized    bool
	messageListMap map[string][]commonchat.TMessage
}

var (
	channelMessageServiceInstance   *ChannelMessageService
	channelMessageServiceInstanceMu sync.Mutex

	channelMessageServiceGetDatabaseFunc = func() (any, error) {
		return database.GetDatabase()
	}
	channelMessageServiceGetWorkerTaskManagerFunc = func() (any, error) {
		if task.WorkerTaskManagerSingletonInitError != nil {
			return nil, task.WorkerTaskManagerSingletonInitError
		}

		return task.WorkerTaskManagerSingleton, nil
	}
)

func (service *ChannelMessageService) Initialize() {
	if service == nil {
		return
	}

	service.mu.Lock()
	service.ensureStateLocked()
	if service.initialized {
		service.mu.Unlock()
		return
	}

	service.eventCleanup = GetChannelEventBus().OnAgentMessage(func(event IAgentMessageEvent) {
		service.handleAgentMessage(event)
	})
	service.initialized = true
	service.mu.Unlock()
}

func (service *ChannelMessageService) SendMessage(
	_sessionID string,
	conversationID string,
	message string,
	onStream StreamCallback,
) (string, error) {
	if service == nil {
		return "", channelMessageServiceTodo("ChannelMessageService receiver is nil")
	}

	service.Initialize()

	msgID := fmt.Sprintf("channel_msg_%d_%s", time.Now().UnixMilli(), commonutils.UUID(6))

	isFromChannel, err := channelMessageServiceIsConversationFromChannel(conversationID)
	if err != nil {
		errorMsg := channelMessageServiceErrorMessage(err, "Failed to get conversation task")
		log.Printf("[ChannelMessageService] Failed to get task: %s", errorMsg)
		channelMessageServiceEmitErrorTip(conversationID, errorMsg, onStream)
		return "", err
	}

	workerTaskManager, err := channelMessageServiceSafeGetWorkerTaskManager()
	if err != nil {
		errorMsg := channelMessageServiceErrorMessage(err, "Failed to get conversation task")
		log.Printf("[ChannelMessageService] Failed to get task: %s", errorMsg)
		channelMessageServiceEmitErrorTip(conversationID, errorMsg, onStream)
		return "", err
	}

	buildOptions := &task.BuildConversationOptions{
		YoloMode: channelMessageServiceBoolPtr(isFromChannel),
	}

	managerTask, err := channelMessageServiceCallMethod(
		workerTaskManager,
		"GetOrBuildTask",
		conversationID,
		buildOptions,
	)
	if err != nil {
		errorMsg := channelMessageServiceErrorMessage(err, "Failed to get conversation task")
		log.Printf("[ChannelMessageService] Failed to get task: %s", errorMsg)
		channelMessageServiceEmitErrorTip(conversationID, errorMsg, onStream)
		return "", err
	}

	resolveCh := make(chan string, 1)
	rejectCh := make(chan error, 1)

	var previousResolve chan string
	var previousMsgID string

	service.mu.Lock()
	service.ensureStateLocked()
	if existingStream := service.activeStreams[conversationID]; existingStream != nil {
		previousResolve, previousMsgID = service.resolveStreamLocked(conversationID, existingStream)
	}

	service.activeStreams[conversationID] = &channelMessageServiceStreamState{
		MsgID:                  msgID,
		Callback:               onStream,
		Buffer:                 "",
		Resolve:                resolveCh,
		Reject:                 rejectCh,
		TurnCount:              0,
		FinishCount:            0,
		LastVisibleMessageType: nil,
		FinishTimer:            nil,
	}
	service.mu.Unlock()

	channelMessageServiceSignalResolve(previousResolve, previousMsgID)

	payload := channelMessageServiceBuildSendPayload(managerTask, message, msgID)
	sendResult, err := channelMessageServiceCallMethod(managerTask, "SendMessage", payload)
	if err == nil {
		err = channelMessageServiceSendResultError(sendResult)
	}

	if err != nil {
		errorMessage := channelMessageServiceErrorMessage(err, "Failed to send message")
		log.Printf("[ChannelMessageService] Send error: %v", err)
		channelMessageServiceEmitErrorTip(conversationID, errorMessage, onStream)

		var reject chan error
		service.mu.Lock()
		if stream := service.activeStreams[conversationID]; stream != nil && stream.MsgID == msgID {
			reject = service.rejectStreamLocked(conversationID, stream, err)
		}
		service.mu.Unlock()
		channelMessageServiceSignalReject(reject, err)
		return "", err
	}

	select {
	case resolvedMsgID := <-resolveCh:
		return resolvedMsgID, nil
	case rejectedErr := <-rejectCh:
		if rejectedErr == nil {
			rejectedErr = channelMessageServiceTodo("stream rejected without error")
		}
		return "", rejectedErr
	}
}

func (service *ChannelMessageService) ClearContext(_sessionID string) error {
	// Agent cleanup is handled by WorkerManage.
	return nil
}

func (service *ChannelMessageService) ClearStreamByConversationID(conversationID string) {
	if service == nil {
		return
	}

	var resolve chan string
	var msgID string

	service.mu.Lock()
	if stream := service.activeStreams[conversationID]; stream != nil {
		resolve, msgID = service.resolveStreamLocked(conversationID, stream)
	}
	service.mu.Unlock()

	channelMessageServiceSignalResolve(resolve, msgID)
}

func (service *ChannelMessageService) StopStreaming(conversationID string) error {
	if service == nil {
		return nil
	}

	workerTaskManager, err := channelMessageServiceSafeGetWorkerTaskManager()
	if err != nil {
		log.Printf("[ChannelMessageService] Failed to stop streaming: %v", err)
		service.ClearStreamByConversationID(conversationID)
		return nil
	}

	managerTask, err := channelMessageServiceCallMethod(workerTaskManager, "GetTask", conversationID)
	if err != nil {
		log.Printf("[ChannelMessageService] Failed to stop streaming: %v", err)
		service.ClearStreamByConversationID(conversationID)
		return nil
	}

	if !channelMessageServiceIsNil(managerTask) {
		if _, stopErr := channelMessageServiceCallMethod(managerTask, "Stop"); stopErr != nil {
			log.Printf("[ChannelMessageService] Failed to stop streaming: %v", stopErr)
		}
	}

	service.ClearStreamByConversationID(conversationID)
	return nil
}

func (service *ChannelMessageService) Confirm(conversationID string, callID string, value string) error {
	if service == nil {
		return channelMessageServiceTodo("ChannelMessageService receiver is nil")
	}

	workerTaskManager, err := channelMessageServiceSafeGetWorkerTaskManager()
	if err != nil {
		log.Printf("[ChannelMessageService] Failed to confirm tool call: %v", err)
		return err
	}

	managerTask, err := channelMessageServiceCallMethod(workerTaskManager, "GetTask", conversationID)
	if err != nil {
		log.Printf("[ChannelMessageService] Failed to confirm tool call: %v", err)
		return err
	}

	if channelMessageServiceIsNil(managerTask) {
		err = fmt.Errorf("Task not found for conversation %s", conversationID)
		log.Printf("[ChannelMessageService] Failed to confirm tool call: %v", err)
		return err
	}

	if _, err := channelMessageServiceCallMethod(managerTask, "Confirm", conversationID, callID, value); err != nil {
		log.Printf("[ChannelMessageService] Failed to confirm tool call: %v", err)
		return err
	}

	return nil
}

func (service *ChannelMessageService) Shutdown() error {
	if service == nil {
		return nil
	}

	service.mu.RLock()
	conversationIDs := make([]string, 0, len(service.activeStreams))
	for conversationID := range service.activeStreams {
		conversationIDs = append(conversationIDs, conversationID)
	}
	service.mu.RUnlock()

	for _, conversationID := range conversationIDs {
		service.ClearStreamByConversationID(conversationID)
	}

	service.mu.Lock()
	service.ensureStateLocked()
	service.activeStreams = map[string]*channelMessageServiceStreamState{}
	if service.eventCleanup != nil {
		service.eventCleanup()
		service.eventCleanup = nil
	}
	service.initialized = false
	service.mu.Unlock()

	return nil
}

func (service *ChannelMessageService) handleAgentMessage(event IAgentMessageEvent) {
	if service == nil {
		return
	}

	conversationID := strings.TrimSpace(event.ConversationID)
	if conversationID == "" {
		return
	}

	service.mu.Lock()
	service.ensureStateLocked()

	stream := service.activeStreams[conversationID]
	if stream == nil {
		service.mu.Unlock()
		return
	}

	if event.Type == "start" {
		service.clearFinishTimerLocked(stream)
		stream.TurnCount++
		service.mu.Unlock()
		return
	}

	if event.Type == "finish" {
		stream.FinishCount++
		if stream.TurnCount == 0 || stream.FinishCount >= stream.TurnCount {
			shouldWaitForContinuation := stream.LastVisibleMessageType != nil &&
				*stream.LastVisibleMessageType == commonchat.TMessageTypeToolGroup
			if shouldWaitForContinuation {
				service.clearFinishTimerLocked(stream)
				stream.FinishTimer = time.AfterFunc(toolContinuationWaitMs, func() {
					service.resolveStreamIfCurrent(conversationID, stream)
				})
				service.mu.Unlock()
				return
			}

			resolve, msgID := service.resolveStreamLocked(conversationID, stream)
			service.mu.Unlock()
			channelMessageServiceSignalResolve(resolve, msgID)
			return
		}

		service.mu.Unlock()
		return
	}

	message := commonchat.TransformMessage(channelMessageServiceToChatResponseMessage(event))
	if message == nil {
		service.mu.Unlock()
		return
	}

	messageType := message.GetBase().Type
	stream.LastVisibleMessageType = &messageType

	callback := stream.Callback
	messageList := append([]commonchat.TMessage(nil), service.messageListMap[conversationID]...)
	pendingCallbacks := make([]channelMessageServicePendingCallback, 0, 1)

	messageList = commonchat.ComposeMessage(
		message,
		messageList,
		func(action commonchat.MessageHandlerAction, nextMessage commonchat.TMessage) {
			pendingCallbacks = append(pendingCallbacks, channelMessageServicePendingCallback{
				Message: nextMessage,
				Insert:  action == commonchat.MessageHandlerActionInsert,
			})
		},
	)

	if len(messageList) > 20 {
		messageList = append([]commonchat.TMessage(nil), messageList[len(messageList)-20:]...)
	} else {
		messageList = append([]commonchat.TMessage(nil), messageList...)
	}
	service.messageListMap[conversationID] = messageList
	service.mu.Unlock()

	if callback == nil {
		return
	}

	for _, pending := range pendingCallbacks {
		callback(pending.Message, pending.Insert)
	}
}

func (service *ChannelMessageService) ensureStateLocked() {
	if service.activeStreams == nil {
		service.activeStreams = make(map[string]*channelMessageServiceStreamState)
	}

	if service.messageListMap == nil {
		service.messageListMap = make(map[string][]commonchat.TMessage)
	}
}

func (service *ChannelMessageService) clearFinishTimerLocked(stream *channelMessageServiceStreamState) {
	if stream == nil || stream.FinishTimer == nil {
		return
	}

	stream.FinishTimer.Stop()
	stream.FinishTimer = nil
}

func (service *ChannelMessageService) resolveStreamIfCurrent(
	conversationID string,
	stream *channelMessageServiceStreamState,
) {
	var resolve chan string
	var msgID string

	service.mu.Lock()
	if service.activeStreams[conversationID] == stream {
		resolve, msgID = service.resolveStreamLocked(conversationID, stream)
	}
	service.mu.Unlock()

	channelMessageServiceSignalResolve(resolve, msgID)
}

func (service *ChannelMessageService) resolveStreamLocked(
	conversationID string,
	stream *channelMessageServiceStreamState,
) (chan string, string) {
	if stream == nil {
		return nil, ""
	}

	service.clearFinishTimerLocked(stream)
	delete(service.activeStreams, conversationID)
	return stream.Resolve, stream.MsgID
}

func (service *ChannelMessageService) rejectStreamLocked(
	conversationID string,
	stream *channelMessageServiceStreamState,
	_ error,
) chan error {
	if stream == nil {
		return nil
	}

	service.clearFinishTimerLocked(stream)
	delete(service.activeStreams, conversationID)
	return stream.Reject
}

func GetChannelMessageService() *ChannelMessageService {
	channelMessageServiceInstanceMu.Lock()
	defer channelMessageServiceInstanceMu.Unlock()

	if channelMessageServiceInstance == nil {
		channelMessageServiceInstance = &ChannelMessageService{
			activeStreams:  make(map[string]*channelMessageServiceStreamState),
			messageListMap: make(map[string][]commonchat.TMessage),
		}
	}

	return channelMessageServiceInstance
}

type ChannelGeminiService = ChannelMessageService

func GetChannelGeminiService() *ChannelMessageService {
	return GetChannelMessageService()
}

func channelMessageServiceBuildSendPayload(managerTask any, message string, msgID string) any {
	type geminiSendPayload struct {
		Input string `json:"input"`
		MsgID string `json:"msg_id"`
	}

	type genericSendPayload struct {
		Content string `json:"content"`
		MsgID   string `json:"msg_id"`
	}

	if channelMessageServiceIsGeminiTask(managerTask) {
		return geminiSendPayload{
			Input: message,
			MsgID: msgID,
		}
	}

	return genericSendPayload{
		Content: message,
		MsgID:   msgID,
	}
}

func channelMessageServiceEmitErrorTip(
	conversationID string,
	errorMessage string,
	onStream StreamCallback,
) {
	if onStream == nil {
		return
	}

	onStream(&commonchat.IMessageTips{
		IMessage: commonchat.IMessage[commonchat.IMessageTipsContent]{
			IMessageBase: commonchat.IMessageBase{
				ID:             commonutils.UUID(),
				ConversationID: conversationID,
				Type:           commonchat.TMessageTypeTips,
			},
			Content: commonchat.IMessageTipsContent{
				Type:    commonchat.TipsTypeError,
				Content: "Error: " + errorMessage,
			},
		},
	}, true)
}

func channelMessageServiceToChatResponseMessage(event IAgentMessageEvent) commonchat.IResponseMessage {
	return commonchat.IResponseMessage{
		Type:           event.Type,
		Data:           event.Data,
		MsgID:          event.MsgID,
		ConversationID: event.ConversationID,
		Hidden:         event.Hidden,
	}
}

func channelMessageServiceIsConversationFromChannel(conversationID string) (bool, error) {
	database, err := channelMessageServiceSafeGetDatabase()
	if err != nil {
		return false, err
	}

	result, err := channelMessageServiceCallMethod(database, "GetConversation", conversationID)
	if err != nil {
		return false, err
	}

	if channelMessageServiceResultSuccess(result) {
		result = channelMessageServiceLookupValue(result, "data", "Data")
	}

	source := channelMessageServiceLookupString(result, "source", "Source")
	switch commonconfig.ConversationSource(source) {
	case commonconfig.ConversationSourceTelegram,
		commonconfig.ConversationSourceLark,
		commonconfig.ConversationSourceDingTalk,
		commonconfig.ConversationSourceWeixin:
		return true, nil
	default:
		return false, nil
	}
}

func channelMessageServiceSafeGetDatabase() (_ any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = channelMessageServiceRecoveredError(recovered)
		}
	}()

	database := channelMessageServiceGetDatabase()
	if channelMessageServiceIsNil(database) {
		return nil, channelMessageServiceTodo("process/services/database/export.GetDatabase() returned <nil>")
	}

	return database, nil
}

func channelMessageServiceSafeGetWorkerTaskManager() (_ any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = channelMessageServiceRecoveredError(recovered)
		}
	}()

	workerTaskManager := channelMessageServiceGetWorkerTaskManager()
	if channelMessageServiceIsNil(workerTaskManager) {
		return nil, channelMessageServiceTodo("process/task/workerTaskManagerSingleton returned <nil>")
	}

	return workerTaskManager, nil
}

func channelMessageServiceGetDatabase() any {
	databaseValue, err := channelMessageServiceGetDatabaseFunc()
	if err != nil {
		panic(err)
	}

	return databaseValue
}

func channelMessageServiceGetWorkerTaskManager() any {
	workerTaskManager, err := channelMessageServiceGetWorkerTaskManagerFunc()
	if err != nil {
		panic(err)
	}

	return workerTaskManager
}

func channelMessageServiceSignalResolve(resolve chan string, msgID string) {
	if resolve == nil {
		return
	}

	select {
	case resolve <- msgID:
	default:
	}
}

func channelMessageServiceSignalReject(reject chan error, err error) {
	if reject == nil {
		return
	}

	select {
	case reject <- err:
	default:
	}
}

func channelMessageServiceCallMethod(target any, methodName string, args ...any) (any, error) {
	if channelMessageServiceIsNil(target) {
		return nil, channelMessageServiceTodo("cannot call %s on <nil>", methodName)
	}

	targetValue := reflect.ValueOf(target)
	method := targetValue.MethodByName(methodName)
	if !method.IsValid() && targetValue.Kind() != reflect.Pointer && targetValue.CanAddr() {
		method = targetValue.Addr().MethodByName(methodName)
	}

	if !method.IsValid() {
		return nil, channelMessageServiceTodo("method %s is not available on %T", methodName, target)
	}

	callArgs, err := channelMessageServiceBuildCallArgs(method.Type(), args)
	if err != nil {
		return nil, err
	}

	results := method.Call(callArgs)
	if len(results) == 0 {
		return nil, nil
	}

	errorType := reflect.TypeOf((*error)(nil)).Elem()
	last := results[len(results)-1]
	if last.IsValid() && last.Type().Implements(errorType) {
		if !last.IsNil() {
			return nil, last.Interface().(error)
		}

		if len(results) == 1 {
			return nil, nil
		}

		return results[0].Interface(), nil
	}

	return results[0].Interface(), nil
}

func channelMessageServiceBuildCallArgs(methodType reflect.Type, args []any) ([]reflect.Value, error) {
	if methodType.IsVariadic() {
		return nil, channelMessageServiceTodo("variadic external methods are not supported")
	}

	if len(args) != methodType.NumIn() {
		return nil, channelMessageServiceTodo("expected %d args, got %d", methodType.NumIn(), len(args))
	}

	callArgs := make([]reflect.Value, 0, len(args))
	for index, argument := range args {
		paramType := methodType.In(index)
		if argument == nil {
			callArgs = append(callArgs, reflect.Zero(paramType))
			continue
		}

		argumentValue := reflect.ValueOf(argument)
		if argumentValue.IsValid() && argumentValue.Type().AssignableTo(paramType) {
			callArgs = append(callArgs, argumentValue)
			continue
		}

		if argumentValue.IsValid() && argumentValue.Type().ConvertibleTo(paramType) {
			callArgs = append(callArgs, argumentValue.Convert(paramType))
			continue
		}

		converted, ok := channelMessageServiceJSONConvert(argument, paramType)
		if !ok {
			return nil, channelMessageServiceTodo(
				"cannot convert argument %d (%T) to %s",
				index,
				argument,
				paramType.String(),
			)
		}

		callArgs = append(callArgs, converted)
	}

	return callArgs, nil
}

func channelMessageServiceJSONConvert(value any, targetType reflect.Type) (reflect.Value, bool) {
	if targetType.Kind() == reflect.Interface {
		return reflect.ValueOf(value), true
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return reflect.Value{}, false
	}

	target := reflect.New(targetType)
	if err := json.Unmarshal(raw, target.Interface()); err != nil {
		return reflect.Value{}, false
	}

	if targetType.Kind() == reflect.Pointer {
		return target, true
	}

	return target.Elem(), true
}

func channelMessageServiceLookupValue(value any, keys ...string) any {
	if value == nil {
		return nil
	}

	if direct, ok := value.(map[string]any); ok {
		for _, key := range keys {
			if resolved, exists := direct[key]; exists {
				return resolved
			}
		}
	}

	current := reflect.ValueOf(value)
	for current.IsValid() && (current.Kind() == reflect.Pointer || current.Kind() == reflect.Interface) {
		if current.IsNil() {
			return nil
		}
		current = current.Elem()
	}

	if !current.IsValid() {
		return nil
	}

	if current.Kind() == reflect.Map {
		for _, key := range keys {
			entry := current.MapIndex(reflect.ValueOf(key))
			if entry.IsValid() && entry.CanInterface() {
				return entry.Interface()
			}
		}
		return nil
	}

	if current.Kind() != reflect.Struct {
		return nil
	}

	currentType := current.Type()
	for index := 0; index < current.NumField(); index++ {
		fieldType := currentType.Field(index)
		fieldValue := current.Field(index)

		if !fieldValue.IsValid() || !fieldValue.CanInterface() {
			continue
		}

		for _, key := range keys {
			if fieldType.Name == key ||
				strings.EqualFold(fieldType.Name, key) ||
				channelMessageServiceJSONFieldName(fieldType.Tag.Get("json")) == key {
				return fieldValue.Interface()
			}
		}
	}

	return nil
}

func channelMessageServiceLookupString(value any, keys ...string) string {
	return channelMessageServiceValueToString(channelMessageServiceLookupValue(value, keys...))
}

func channelMessageServiceValueToString(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case *string:
		if typed == nil {
			return ""
		}
		return strings.TrimSpace(*typed)
	case error:
		return strings.TrimSpace(typed.Error())
	default:
		return ""
	}
}

func channelMessageServiceJSONFieldName(tag string) string {
	if tag == "" {
		return ""
	}

	if index := strings.Index(tag, ","); index >= 0 {
		return tag[:index]
	}

	return tag
}

func channelMessageServiceResultSuccess(result any) bool {
	value := channelMessageServiceLookupValue(result, "success", "Success")
	success, ok := value.(bool)
	return ok && success
}

func channelMessageServiceSendResultError(result any) error {
	if result == nil {
		return nil
	}

	successValue := channelMessageServiceLookupValue(result, "success", "Success")
	success, ok := successValue.(bool)
	if !ok || success {
		return nil
	}

	errorText := channelMessageServiceLookupString(result, "message", "Message", "msg", "Msg", "error", "Error")
	if errorText == "" {
		if nested := channelMessageServiceLookupValue(result, "error", "Error"); nested != nil {
			errorText = channelMessageServiceLookupString(nested, "message", "Message")
			if errorText == "" {
				errorText = channelMessageServiceValueToString(nested)
			}
		}
	}
	if errorText == "" {
		errorText = "Failed to send message"
	}

	return errors.New(errorText)
}

func channelMessageServiceIsGeminiTask(managerTask any) bool {
	taskType := strings.ToLower(channelMessageServiceLookupString(managerTask, "type", "Type"))
	if taskType == string(commonconfig.ChatConversationTypeGemini) {
		return true
	}

	typeName := channelMessageServiceConcreteTypeName(managerTask)
	return strings.Contains(strings.ToLower(typeName), "gemini")
}

func channelMessageServiceConcreteTypeName(value any) string {
	if value == nil {
		return ""
	}

	currentType := reflect.TypeOf(value)
	for currentType != nil && currentType.Kind() == reflect.Pointer {
		currentType = currentType.Elem()
	}
	if currentType == nil {
		return ""
	}

	return currentType.Name()
}

func channelMessageServiceIsNil(value any) bool {
	if value == nil {
		return true
	}

	inspected := reflect.ValueOf(value)
	switch inspected.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func:
		return inspected.IsNil()
	default:
		return false
	}
}

func channelMessageServiceRecoveredError(recovered any) error {
	if err, ok := recovered.(error); ok {
		return err
	}

	return fmt.Errorf("%v", recovered)
}

func channelMessageServiceErrorMessage(err error, fallback string) string {
	if err == nil {
		return fallback
	}

	message := strings.TrimSpace(err.Error())
	if message == "" {
		return fallback
	}

	return message
}

func channelMessageServiceTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}

func channelMessageServiceBoolPtr(value bool) *bool {
	return &value
}
