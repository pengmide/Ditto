/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package services

import (
	"errors"
	"fmt"
	"log"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	commonadapter "ditto-golang/src/common/adapter"
	commonchat "ditto-golang/src/common/chat"
	commonconfig "ditto-golang/src/common/config"
	commontypes "ditto-golang/src/common/types"
	processacp "ditto-golang/src/process/agent/acp"
	processutils "ditto-golang/src/process/utils"
)

const (
	conversationSideQuestionTimeoutMs            = 30_000
	conversationSideQuestionPromptTimeoutSeconds = 30
)

type resolvedAcpContext struct {
	AcpSessionID string
	Backend      commontypes.AcpBackend
	CLIPath      string
	CustomEnv    map[string]string
	CustomArgs   []string
	Workspace    string
}

type acpSideQuestionAskResult struct {
	Answer         string
	ToolsAttempted bool
}

type AcpSideQuestionUnsupportedError struct {
	Message string
}

func (err *AcpSideQuestionUnsupportedError) Error() string {
	if err == nil {
		return ""
	}

	return err.Message
}

type AcpSideQuestionFailedError struct {
	Message string
}

func (err *AcpSideQuestionFailedError) Error() string {
	if err == nil {
		return ""
	}

	return err.Message
}

type conversationSideQuestionCompletion struct {
	mu sync.Mutex

	settled            bool
	answer             string
	toolsWereAttempted bool
	waitCh             chan error

	connection                *processacp.AcpConnection
	previousSessionUpdate     func(data commontypes.AcpSessionUpdate)
	previousPermissionRequest func(data commontypes.AcpPermissionRequest) (processacp.PermissionSelection, error)
	previousEndTurn           func()
	previousDisconnect        func(err processacp.DisconnectError)
}

// ConversationSideQuestionService mirrors
// src/process/bridge/services/ConversationSideQuestionService.ts.
//
// TODO(refactor-go): Replace the `any`-typed conversationService dependency with
// the canonical Go mirror from golang/src/process/services/IConversationService.go
// once that file stops being a placeholder and exposes stable exported methods.
type ConversationSideQuestionService struct {
	conversationService any
}

func NewConversationSideQuestionService(conversationService any) *ConversationSideQuestionService {
	return &ConversationSideQuestionService{
		conversationService: conversationService,
	}
}

func (service *ConversationSideQuestionService) Ask(
	conversationID string,
	question string,
) (commonadapter.ConversationSideQuestionResult, error) {
	trimmedQuestion := strings.TrimSpace(question)
	if trimmedQuestion == "" {
		return commonadapter.ConversationSideQuestionResult{
			Status: "invalid",
			Reason: conversationSideQuestionStringPointer("emptyQuestion"),
		}, nil
	}

	if service == nil || conversationSideQuestionIsNil(service.conversationService) {
		return commonadapter.ConversationSideQuestionResult{}, conversationSideQuestionTodo(
			"wire process/services.IConversationService before calling ConversationSideQuestionService.Ask",
		)
	}

	conversation, err := conversationSideQuestionCallMethod(service.conversationService, "GetConversation", conversationID)
	if err != nil {
		return commonadapter.ConversationSideQuestionResult{}, err
	}
	if conversationSideQuestionIsNil(conversation) {
		return commonadapter.ConversationSideQuestionResult{Status: "unsupported"}, nil
	}

	conversationType := conversationSideQuestionConversationType(conversation)
	backend := conversationSideQuestionConversationBackend(conversation)
	if !commonchat.IsSideQuestionSupported(commonchat.SideQuestionEligibilityTarget{
		Type:    commonconfig.ChatConversationType(conversationType),
		Backend: backend,
	}) {
		return commonadapter.ConversationSideQuestionResult{Status: "unsupported"}, nil
	}

	resolvedAcpContext, err := service.resolveAcpSideQuestionContext(conversation)
	if err != nil {
		return commonadapter.ConversationSideQuestionResult{}, err
	}
	if resolvedAcpContext == nil {
		return commonadapter.ConversationSideQuestionResult{Status: "unsupported"}, nil
	}

	result, err := service.askWithAcpFork(conversationID, trimmedQuestion, *resolvedAcpContext)
	if err != nil {
		var unsupportedErr *AcpSideQuestionUnsupportedError
		if errors.As(err, &unsupportedErr) {
			return commonadapter.ConversationSideQuestionResult{Status: "unsupported"}, nil
		}

		return commonadapter.ConversationSideQuestionResult{}, err
	}

	if result.ToolsAttempted && result.Answer == "" {
		return commonadapter.ConversationSideQuestionResult{Status: "toolsRequired"}, nil
	}
	if result.Answer == "" {
		return commonadapter.ConversationSideQuestionResult{Status: "noAnswer"}, nil
	}

	return commonadapter.ConversationSideQuestionResult{
		Status: "ok",
		Answer: conversationSideQuestionStringPointer(result.Answer),
	}, nil
}

func (service *ConversationSideQuestionService) askWithAcpFork(
	conversationID string,
	question string,
	context resolvedAcpContext,
) (acpSideQuestionAskResult, error) {
	connection := processacp.NewAcpConnection()
	connection.SetPromptTimeout(conversationSideQuestionPromptTimeoutSeconds)

	completion := service.createAcpCompletionPromise(connection, conversationID, context.Backend)

	defer func() {
		completion.dispose()
		if err := connection.Disconnect(); err != nil {
			log.Printf(
				"[ConversationSideQuestionService] Failed to disconnect ACP /btw runner: backend=%s conversationId=%s error=%v",
				context.Backend,
				conversationID,
				err,
			)
		}
	}()

	_, err := conversationSideQuestionRunWithTimeout(func() (struct{}, error) {
		if err := connection.Connect(
			context.Backend,
			context.CLIPath,
			context.Workspace,
			context.CustomArgs,
			context.CustomEnv,
		); err != nil {
			return struct{}{}, err
		}

		if _, err := connection.NewSession(context.Workspace, &processacp.NewSessionOptions{
			ResumeSessionID: context.AcpSessionID,
			ForkSession:     true,
			MCPServers:      []map[string]any{},
		}); err != nil {
			return struct{}{}, &AcpSideQuestionUnsupportedError{
				Message: "ACP forked side questions are not supported for this backend.",
			}
		}

		prompt := service.buildAcpSideQuestionPrompt(question)
		sendPromptCh := make(chan error, 1)

		go func() {
			_, sendErr := connection.SendPrompt(prompt)
			sendPromptCh <- sendErr
		}()

		var promptChannel <-chan error = sendPromptCh
		var doneChannel <-chan error = completion.waitCh
		for promptChannel != nil || doneChannel != nil {
			select {
			case completionErr := <-doneChannel:
				doneChannel = nil
				if completionErr != nil {
					return struct{}{}, completionErr
				}
			case sendErr := <-promptChannel:
				promptChannel = nil
				if sendErr != nil {
					completion.fail(sendErr)
					return struct{}{}, sendErr
				}
			}
		}

		return struct{}{}, nil
	}, time.Duration(conversationSideQuestionTimeoutMs)*time.Millisecond)
	if err != nil {
		return acpSideQuestionAskResult{}, err
	}

	return acpSideQuestionAskResult{
		Answer:         completion.getAnswer(),
		ToolsAttempted: completion.toolsAttempted(),
	}, nil
}

func (service *ConversationSideQuestionService) resolveAcpSideQuestionContext(
	conversation any,
) (*resolvedAcpContext, error) {
	if conversationSideQuestionConversationType(conversation) != "acp" {
		return nil, nil
	}

	backend := conversationSideQuestionConversationBackend(conversation)
	acpSessionID := conversationSideQuestionConversationAcpSessionID(conversation)
	workspace := conversationSideQuestionConversationWorkspace(conversation)
	if backend == nil || acpSessionID == "" || workspace == "" {
		return nil, nil
	}

	if *backend != commontypes.AcpBackendClaude {
		return nil, nil
	}

	acpConfig, err := processutils.ProcessConfig.Get("acp.config")
	if err != nil {
		return nil, err
	}

	backendConfig := commontypes.ACPBackendsAll[*backend]
	cliPath := conversationSideQuestionConversationCLIPath(conversation)
	if cliPath == "" {
		cliPath = conversationSideQuestionResolveCLIPathFromConfig(acpConfig, *backend)
	}
	if cliPath == "" {
		cliPath = strings.TrimSpace(backendConfig.CLICommand)
	}
	if strings.TrimSpace(cliPath) == "" {
		return nil, nil
	}

	customArgs := conversationSideQuestionStringSliceValue(backendConfig.ACPArgs)

	return &resolvedAcpContext{
		AcpSessionID: acpSessionID,
		Backend:      *backend,
		CLIPath:      strings.TrimSpace(cliPath),
		CustomArgs:   customArgs,
		Workspace:    workspace,
	}, nil
}

func (service *ConversationSideQuestionService) buildAcpSideQuestionPrompt(question string) string {
	return strings.Join([]string{
		"Answer this brief side question using the current session context.",
		"Do not use tools.",
		"Do not ask follow-up questions.",
		"Return one concise answer only.",
		"",
		"Side question: " + question,
	}, "\n")
}

func (service *ConversationSideQuestionService) createAcpCompletionPromise(
	connection *processacp.AcpConnection,
	conversationID string,
	backend commontypes.AcpBackend,
) *conversationSideQuestionCompletion {
	completion := &conversationSideQuestionCompletion{
		connection:                connection,
		previousSessionUpdate:     connection.OnSessionUpdate,
		previousPermissionRequest: connection.OnPermissionRequest,
		previousEndTurn:           connection.OnEndTurn,
		previousDisconnect:        connection.OnDisconnect,
		waitCh:                    make(chan error, 1),
	}

	connection.OnSessionUpdate = func(data commontypes.AcpSessionUpdate) {
		if completion.previousSessionUpdate != nil {
			completion.previousSessionUpdate(data)
		}

		if text, ok := conversationSideQuestionAgentMessageChunkText(data); ok {
			completion.appendAnswer(text)
			return
		}

		if updateType, ok := conversationSideQuestionToolActivityUpdate(data); ok {
			log.Printf(
				"[ConversationSideQuestionService] ACP /btw cancelled due to tool activity: backend=%s conversationId=%s update=%s",
				backend,
				conversationID,
				updateType,
			)
			completion.markToolsAttempted()
			connection.CancelPrompt()
			completion.succeed()
		}
	}

	connection.OnPermissionRequest = func(
		data commontypes.AcpPermissionRequest,
	) (processacp.PermissionSelection, error) {
		log.Printf(
			"[ConversationSideQuestionService] ACP /btw rejected permission request: backend=%s conversationId=%s tool=%s",
			backend,
			conversationID,
			data.ToolCall.Title,
		)
		completion.markToolsAttempted()
		connection.CancelPrompt()
		completion.succeed()

		return processacp.PermissionSelection{
			OptionID: conversationSideQuestionRejectPermissionOptionID(data),
		}, nil
	}

	connection.OnEndTurn = func() {
		if completion.previousEndTurn != nil {
			completion.previousEndTurn()
		}
		completion.succeed()
	}

	connection.OnDisconnect = func(err processacp.DisconnectError) {
		if completion.previousDisconnect != nil {
			completion.previousDisconnect(err)
		}

		completion.fail(&AcpSideQuestionFailedError{
			Message: fmt.Sprintf(
				"ACP /btw runner disconnected unexpectedly (%s:%s).",
				conversationSideQuestionFormatDisconnectCode(err.Code),
				conversationSideQuestionFormatDisconnectSignal(err.Signal),
			),
		})
	}

	return completion
}

func conversationSideQuestionRunWithTimeout[T any](
	action func() (T, error),
	timeout time.Duration,
) (T, error) {
	type timedResult struct {
		value T
		err   error
	}

	resultCh := make(chan timedResult, 1)
	go func() {
		value, err := action()
		resultCh <- timedResult{value: value, err: err}
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case result := <-resultCh:
		return result.value, result.err
	case <-timer.C:
		var zero T
		return zero, &AcpSideQuestionFailedError{Message: "ACP /btw timed out."}
	}
}

func (completion *conversationSideQuestionCompletion) dispose() {
	if completion == nil || completion.connection == nil {
		return
	}

	completion.connection.OnSessionUpdate = completion.previousSessionUpdate
	completion.connection.OnPermissionRequest = completion.previousPermissionRequest
	completion.connection.OnEndTurn = completion.previousEndTurn
	completion.connection.OnDisconnect = completion.previousDisconnect
}

func (completion *conversationSideQuestionCompletion) getAnswer() string {
	if completion == nil {
		return ""
	}

	completion.mu.Lock()
	defer completion.mu.Unlock()

	return strings.TrimSpace(completion.answer)
}

func (completion *conversationSideQuestionCompletion) toolsAttempted() bool {
	if completion == nil {
		return false
	}

	completion.mu.Lock()
	defer completion.mu.Unlock()

	return completion.toolsWereAttempted
}

func (completion *conversationSideQuestionCompletion) appendAnswer(text string) {
	if completion == nil || text == "" {
		return
	}

	completion.mu.Lock()
	defer completion.mu.Unlock()

	completion.answer += text
}

func (completion *conversationSideQuestionCompletion) markToolsAttempted() {
	if completion == nil {
		return
	}

	completion.mu.Lock()
	defer completion.mu.Unlock()

	completion.toolsWereAttempted = true
}

func (completion *conversationSideQuestionCompletion) succeed() {
	if completion == nil {
		return
	}

	completion.resolve(nil)
}

func (completion *conversationSideQuestionCompletion) fail(err error) {
	if completion == nil {
		return
	}

	completion.resolve(err)
}

func (completion *conversationSideQuestionCompletion) resolve(err error) {
	completion.mu.Lock()
	if completion.settled {
		completion.mu.Unlock()
		return
	}
	completion.settled = true
	waitCh := completion.waitCh
	completion.mu.Unlock()

	waitCh <- err
}

func conversationSideQuestionAgentMessageChunkText(data commontypes.AcpSessionUpdate) (string, bool) {
	switch typed := data.(type) {
	case commontypes.AgentMessageChunkUpdate:
		if typed.Update.SessionUpdate == commontypes.SessionUpdateTypeAgentMessageChunk &&
			typed.Update.Content.Type == commontypes.AcpMessageContentTypeText {
			return typed.Update.Content.Text, true
		}
	case *commontypes.AgentMessageChunkUpdate:
		if typed != nil &&
			typed.Update.SessionUpdate == commontypes.SessionUpdateTypeAgentMessageChunk &&
			typed.Update.Content.Type == commontypes.AcpMessageContentTypeText {
			return typed.Update.Content.Text, true
		}
	}

	return "", false
}

func conversationSideQuestionToolActivityUpdate(data commontypes.AcpSessionUpdate) (string, bool) {
	switch typed := data.(type) {
	case commontypes.ToolCallUpdate:
		return string(typed.Update.SessionUpdate), true
	case *commontypes.ToolCallUpdate:
		if typed != nil {
			return string(typed.Update.SessionUpdate), true
		}
	case commontypes.ToolCallUpdateStatus:
		return string(typed.Update.SessionUpdate), true
	case *commontypes.ToolCallUpdateStatus:
		if typed != nil {
			return string(typed.Update.SessionUpdate), true
		}
	}

	return "", false
}

func conversationSideQuestionRejectPermissionOptionID(data commontypes.AcpPermissionRequest) string {
	for _, option := range data.Options {
		if strings.HasPrefix(string(option.Kind), "reject") {
			return option.OptionID
		}
	}

	return "reject_once"
}

func conversationSideQuestionConversationType(conversation any) string {
	return conversationSideQuestionStringValue(
		conversationSideQuestionLookupValue(conversation, "Type", "type"),
	)
}

func conversationSideQuestionConversationBackend(conversation any) *commontypes.AcpBackend {
	if conversationSideQuestionConversationType(conversation) != "acp" {
		return nil
	}

	backend := conversationSideQuestionStringValue(
		conversationSideQuestionLookupValue(
			conversationSideQuestionLookupValue(conversation, "Extra", "extra"),
			"Backend",
			"backend",
		),
	)
	if backend == "" {
		return nil
	}

	value := commontypes.AcpBackend(backend)
	return &value
}

func conversationSideQuestionConversationAcpSessionID(conversation any) string {
	return conversationSideQuestionStringValue(
		conversationSideQuestionLookupValue(
			conversationSideQuestionLookupValue(conversation, "Extra", "extra"),
			"AcpSessionID",
			"acpSessionId",
		),
	)
}

func conversationSideQuestionConversationWorkspace(conversation any) string {
	return conversationSideQuestionStringValue(
		conversationSideQuestionLookupValue(
			conversationSideQuestionLookupValue(conversation, "Extra", "extra"),
			"Workspace",
			"workspace",
		),
	)
}

func conversationSideQuestionConversationCLIPath(conversation any) string {
	return strings.TrimSpace(
		conversationSideQuestionStringValue(
			conversationSideQuestionLookupValue(
				conversationSideQuestionLookupValue(conversation, "Extra", "extra"),
				"CliPath",
				"cliPath",
			),
		),
	)
}

func conversationSideQuestionResolveCLIPathFromConfig(
	acpConfig any,
	backend commontypes.AcpBackend,
) string {
	backendValue := conversationSideQuestionLookupMapValueByStringKey(acpConfig, string(backend))
	if !conversationSideQuestionValueExists(backendValue) {
		backendValue = conversationSideQuestionLookupMapValueByStringKey(acpConfig, fmt.Sprint(backend))
	}

	return strings.TrimSpace(
		conversationSideQuestionStringValue(
			conversationSideQuestionLookupValue(backendValue, "CliPath", "cliPath"),
		),
	)
}

func conversationSideQuestionStringSliceValue(value any) []string {
	indirect := conversationSideQuestionIndirect(reflect.ValueOf(value))
	if !indirect.IsValid() {
		return nil
	}
	if indirect.Kind() != reflect.Slice && indirect.Kind() != reflect.Array {
		return nil
	}

	items := make([]string, 0, indirect.Len())
	for index := 0; index < indirect.Len(); index++ {
		item := strings.TrimSpace(conversationSideQuestionStringValue(indirect.Index(index).Interface()))
		if item == "" {
			continue
		}
		items = append(items, item)
	}

	return items
}

func conversationSideQuestionFormatDisconnectCode(code *int) string {
	if code == nil {
		return "unknown"
	}

	return strconv.Itoa(*code)
}

func conversationSideQuestionFormatDisconnectSignal(signal *string) string {
	if signal == nil || *signal == "" {
		return "none"
	}

	return *signal
}

func conversationSideQuestionCallMethod(target any, methodName string, args ...any) (any, error) {
	if conversationSideQuestionIsNil(target) {
		return nil, conversationSideQuestionTodo("cannot call %s on <nil>", methodName)
	}

	targetValue := reflect.ValueOf(target)
	method := targetValue.MethodByName(methodName)
	if !method.IsValid() && targetValue.Kind() != reflect.Pointer && targetValue.CanAddr() {
		method = targetValue.Addr().MethodByName(methodName)
	}

	if !method.IsValid() {
		return nil, conversationSideQuestionTodo("method %s is not available on %T", methodName, target)
	}

	callArgs, err := conversationSideQuestionBuildCallArgs(method.Type(), args)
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

func conversationSideQuestionBuildCallArgs(methodType reflect.Type, args []any) ([]reflect.Value, error) {
	if methodType.IsVariadic() {
		return nil, conversationSideQuestionTodo("variadic external methods are not supported")
	}
	if len(args) != methodType.NumIn() {
		return nil, conversationSideQuestionTodo("expected %d args, got %d", methodType.NumIn(), len(args))
	}

	callArgs := make([]reflect.Value, 0, len(args))
	for index, argument := range args {
		paramType := methodType.In(index)
		if argument == nil {
			callArgs = append(callArgs, reflect.Zero(paramType))
			continue
		}

		argumentValue := reflect.ValueOf(argument)
		if argumentValue.Type().AssignableTo(paramType) {
			callArgs = append(callArgs, argumentValue)
			continue
		}
		if argumentValue.Type().ConvertibleTo(paramType) {
			callArgs = append(callArgs, argumentValue.Convert(paramType))
			continue
		}

		return nil, conversationSideQuestionTodo(
			"cannot convert argument %d (%T) to %s",
			index,
			argument,
			paramType.String(),
		)
	}

	return callArgs, nil
}

func conversationSideQuestionLookupValue(value any, keys ...string) any {
	lookup := conversationSideQuestionLookupReflectValue(reflect.ValueOf(value), keys...)
	if !lookup.IsValid() {
		return nil
	}

	return lookup.Interface()
}

func conversationSideQuestionLookupReflectValue(value reflect.Value, keys ...string) reflect.Value {
	value = conversationSideQuestionIndirect(value)
	if !value.IsValid() {
		return reflect.Value{}
	}

	for _, key := range keys {
		switch value.Kind() {
		case reflect.Map:
			iter := value.MapRange()
			for iter.Next() {
				if conversationSideQuestionMapKeyMatches(iter.Key(), key) {
					return iter.Value()
				}
			}
		case reflect.Struct:
			if field := conversationSideQuestionStructField(value, key); field.IsValid() {
				return field
			}
		}
	}

	return reflect.Value{}
}

func conversationSideQuestionLookupMapValueByStringKey(value any, key string) any {
	indirect := conversationSideQuestionIndirect(reflect.ValueOf(value))
	if !indirect.IsValid() || indirect.Kind() != reflect.Map {
		return nil
	}

	iter := indirect.MapRange()
	for iter.Next() {
		if conversationSideQuestionMapKeyMatches(iter.Key(), key) {
			return iter.Value().Interface()
		}
	}

	return nil
}

func conversationSideQuestionStructField(value reflect.Value, key string) reflect.Value {
	value = conversationSideQuestionIndirect(value)
	if !value.IsValid() || value.Kind() != reflect.Struct {
		return reflect.Value{}
	}

	if field := value.FieldByName(key); field.IsValid() {
		return field
	}

	valueType := value.Type()
	for index := 0; index < valueType.NumField(); index++ {
		fieldType := valueType.Field(index)
		fieldValue := value.Field(index)

		if strings.EqualFold(fieldType.Name, key) {
			return fieldValue
		}

		jsonTag := strings.Split(fieldType.Tag.Get("json"), ",")[0]
		if jsonTag != "" && strings.EqualFold(jsonTag, key) {
			return fieldValue
		}

		if fieldType.Anonymous {
			if nested := conversationSideQuestionStructField(fieldValue, key); nested.IsValid() {
				return nested
			}
		}
	}

	return reflect.Value{}
}

func conversationSideQuestionMapKeyMatches(key reflect.Value, expected string) bool {
	key = conversationSideQuestionIndirect(key)
	if !key.IsValid() {
		return false
	}

	return strings.EqualFold(fmt.Sprint(key.Interface()), expected)
}

func conversationSideQuestionStringValue(value any) string {
	indirect := conversationSideQuestionIndirect(reflect.ValueOf(value))
	if !indirect.IsValid() {
		return ""
	}

	if indirect.Kind() == reflect.String {
		return indirect.String()
	}

	return fmt.Sprint(indirect.Interface())
}

func conversationSideQuestionValueExists(value any) bool {
	if value == nil {
		return false
	}

	return conversationSideQuestionIndirect(reflect.ValueOf(value)).IsValid()
}

func conversationSideQuestionStringPointer(value string) *string {
	copied := value
	return &copied
}

func conversationSideQuestionIsNil(value any) bool {
	if value == nil {
		return true
	}

	reflectValue := reflect.ValueOf(value)
	switch reflectValue.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflectValue.IsNil()
	default:
		return false
	}
}

func conversationSideQuestionIndirect(value reflect.Value) reflect.Value {
	for value.IsValid() && (value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer) {
		if value.IsNil() {
			return reflect.Value{}
		}
		value = value.Elem()
	}

	return value
}

func conversationSideQuestionTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
