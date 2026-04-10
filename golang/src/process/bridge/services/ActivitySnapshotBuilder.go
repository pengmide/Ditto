/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package services

import (
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"

	commonadapter "ditto-golang/src/common/adapter"
)

var (
	activitySnapshotStatusToSyncing = map[string]struct{}{
		"connecting":    {},
		"connected":     {},
		"authenticated": {},
	}
	activitySnapshotErrorPattern    = regexp.MustCompile(`(?i)error|失败|异常`)
	activitySnapshotWritePattern    = regexp.MustCompile(`(?i)write|patch|edit|写入|修改|生成文件`)
	activitySnapshotResearchPattern = regexp.MustCompile(`(?i)search|web|fetch|crawl|调研|检索|搜索`)
	activitySnapshotRankedState     = map[commonadapter.AgentActivityState]int{
		commonadapter.AgentActivityStateError:       5,
		commonadapter.AgentActivityStateWriting:     4,
		commonadapter.AgentActivityStateResearching: 3,
		commonadapter.AgentActivityStateExecuting:   2,
		commonadapter.AgentActivityStateSyncing:     1,
		commonadapter.AgentActivityStateIdle:        0,
	}
)

type activitySnapshotEventText struct {
	Kind string
	Text string
	At   int64
}

// ActivitySnapshotBuilder mirrors src/process/bridge/services/ActivitySnapshotBuilder.ts.
//
// TODO(refactor-go): Replace repo/taskManager with the canonical Go mirrors of:
// - golang/src/process/services/database/IConversationRepository.go
// - golang/src/process/task/IWorkerTaskManager.go
// once those files stop being placeholders and expose stable method signatures.
type ActivitySnapshotBuilder struct {
	repo        any
	taskManager any
}

func NewActivitySnapshotBuilder(repo any, taskManager any) *ActivitySnapshotBuilder {
	return &ActivitySnapshotBuilder{
		repo:        repo,
		taskManager: taskManager,
	}
}

func (builder *ActivitySnapshotBuilder) Build() (commonadapter.IExtensionAgentActivitySnapshot, error) {
	if builder == nil || activitySnapshotIsNil(builder.repo) {
		return commonadapter.IExtensionAgentActivitySnapshot{}, activitySnapshotTodo(
			"wire process/services/database.IConversationRepository before calling ActivitySnapshotBuilder.Build",
		)
	}

	conversations, err := builder.getUserConversations()
	if err != nil {
		return commonadapter.IExtensionAgentActivitySnapshot{}, err
	}

	filteredConversations := make([]any, 0, len(conversations))
	for _, conversation := range conversations {
		if activitySnapshotConversationIsHealthCheck(conversation) {
			continue
		}

		filteredConversations = append(filteredConversations, conversation)
	}

	byAgent := make(map[string]*commonadapter.IExtensionAgentActivityItem)
	runningConversations := 0

	for _, conversation := range filteredConversations {
		conversationID := activitySnapshotConversationID(conversation)
		backend, agentName := activitySnapshotResolveAgentIdentity(conversation)

		taskValue := builder.getTask(conversationID)
		taskStatus := activitySnapshotTaskStatus(taskValue)
		conversationStatus := activitySnapshotConversationStatus(conversation)

		runtimeStatusSource := taskStatus
		if runtimeStatusSource == "" {
			runtimeStatusSource = conversationStatus
		}

		runtimeStatus := activitySnapshotNormalizeRuntimeStatus(runtimeStatusSource)
		if runtimeStatus == "running" || runtimeStatus == "pending" {
			runningConversations++
		}

		recentMessages, err := builder.getMessages(conversationID)
		if err != nil {
			return commonadapter.IExtensionAgentActivitySnapshot{}, err
		}

		sort.SliceStable(recentMessages, func(i int, j int) bool {
			return activitySnapshotMessageCreatedAt(recentMessages[i]) > activitySnapshotMessageCreatedAt(recentMessages[j])
		})

		events := activitySnapshotBuildEvents(conversationID, recentMessages)
		lastStatus := activitySnapshotFindLastStatus(recentMessages)
		state := activitySnapshotMapStatusToState(runtimeStatus, lastStatus, events)

		key := backend + "::" + agentName
		existing := byAgent[key]
		latestEventAt := activitySnapshotConversationModifyTime(conversation)
		if len(events) > 0 && events[0].At != 0 {
			latestEventAt = events[0].At
		}
		if latestEventAt == 0 {
			latestEventAt = time.Now().UnixMilli()
		}

		if existing == nil {
			currentTask := activitySnapshotDefaultCurrentTask(runtimeStatus, events)
			byAgent[key] = &commonadapter.IExtensionAgentActivityItem{
				ID:                  key,
				Backend:             backend,
				AgentName:           agentName,
				State:               state,
				RuntimeStatus:       runtimeStatus,
				Conversations:       1,
				ActiveConversations: activitySnapshotCountActiveConversation(runtimeStatus),
				LastActiveAt:        latestEventAt,
				LastStatus:          lastStatus,
				CurrentTask:         &currentTask,
				RecentEvents:        events,
			}
			continue
		}

		existing.Conversations++
		if runtimeStatus == "running" || runtimeStatus == "pending" {
			existing.ActiveConversations++
		}

		if latestEventAt > existing.LastActiveAt {
			existing.LastActiveAt = latestEventAt
			if len(events) > 0 && events[0].Text != "" {
				existing.CurrentTask = activitySnapshotStringPointer(events[0].Text)
			}
			if lastStatus != nil && *lastStatus != "" {
				existing.LastStatus = activitySnapshotStringPointer(*lastStatus)
			}
		}

		if runtimeStatus == "running" {
			existing.RuntimeStatus = "running"
		} else if runtimeStatus == "pending" && existing.RuntimeStatus != "running" {
			existing.RuntimeStatus = "pending"
		} else if runtimeStatus == "finished" && existing.RuntimeStatus == "unknown" {
			existing.RuntimeStatus = "finished"
		}

		if activitySnapshotRankedState[state] > activitySnapshotRankedState[existing.State] {
			existing.State = state
		}

		existing.RecentEvents = activitySnapshotMergeEvents(existing.RecentEvents, events)
	}

	agents := make([]commonadapter.IExtensionAgentActivityItem, 0, len(byAgent))
	for _, item := range byAgent {
		if item == nil {
			continue
		}

		agents = append(agents, *item)
	}

	sort.SliceStable(agents, func(i int, j int) bool {
		return agents[i].LastActiveAt > agents[j].LastActiveAt
	})

	return commonadapter.IExtensionAgentActivitySnapshot{
		GeneratedAt:          time.Now().UnixMilli(),
		TotalConversations:   len(filteredConversations),
		RunningConversations: runningConversations,
		Agents:               agents,
	}, nil
}

func (builder *ActivitySnapshotBuilder) getUserConversations() ([]any, error) {
	offset := 0
	limit := 10000

	result, err := activitySnapshotCallMethod(
		builder.repo,
		"GetUserConversations",
		nil,
		activitySnapshotIntPointer(offset),
		activitySnapshotIntPointer(limit),
	)
	if err != nil {
		// Fallback for repositories that still expose the database-layer
		// userID/page/pageSize signature.
		result, err = activitySnapshotCallMethod(builder.repo, "GetUserConversations", nil, 0, 10000)
		if err != nil {
			return nil, err
		}
	}

	return activitySnapshotResultItems(result), nil
}

func (builder *ActivitySnapshotBuilder) getMessages(conversationID string) ([]any, error) {
	result, err := activitySnapshotCallMethod(builder.repo, "GetMessages", conversationID, 0, 20, "DESC")
	if err != nil {
		// TODO(refactor-go): Remove this fallback once the canonical repository
		// mirror exposes the same descending-order signature as the TS source.
		result, err = activitySnapshotCallMethod(builder.repo, "GetMessages", conversationID, 0, 20)
		if err != nil {
			return nil, err
		}
	}

	return activitySnapshotResultItems(result), nil
}

func (builder *ActivitySnapshotBuilder) getTask(conversationID string) any {
	if builder == nil || activitySnapshotIsNil(builder.taskManager) {
		return nil
	}

	taskValue, err := activitySnapshotCallMethod(builder.taskManager, "GetTask", conversationID)
	if err != nil {
		// TODO(refactor-go): Replace this silent fallback with the direct
		// IWorkerTaskManager call once the canonical Go mirror is wired everywhere.
		return nil
	}

	return taskValue
}

func activitySnapshotNormalizeRuntimeStatus(status string) string {
	switch status {
	case "pending", "running", "finished":
		return status
	default:
		return "unknown"
	}
}

func activitySnapshotMapStatusToState(
	runtimeStatus string,
	lastStatus *string,
	recentEvents []commonadapter.IExtensionAgentActivityEvent,
) commonadapter.AgentActivityState {
	if lastStatus != nil && *lastStatus == "error" {
		return commonadapter.AgentActivityStateError
	}

	for _, event := range recentEvents {
		if activitySnapshotErrorPattern.MatchString(event.Text) {
			return commonadapter.AgentActivityStateError
		}
	}

	hasWriteEvent := false
	hasResearchEvent := false
	hasToolEvent := false

	for _, event := range recentEvents {
		if !hasWriteEvent && activitySnapshotWritePattern.MatchString(event.Text) {
			hasWriteEvent = true
		}
		if !hasResearchEvent && activitySnapshotResearchPattern.MatchString(event.Text) {
			hasResearchEvent = true
		}
		if !hasToolEvent && event.Kind == "tool" {
			hasToolEvent = true
		}
	}

	if runtimeStatus == "pending" {
		return commonadapter.AgentActivityStateSyncing
	}
	if lastStatus != nil && *lastStatus != "" {
		if _, ok := activitySnapshotStatusToSyncing[*lastStatus]; ok {
			return commonadapter.AgentActivityStateSyncing
		}
	}
	if runtimeStatus == "running" && hasWriteEvent {
		return commonadapter.AgentActivityStateWriting
	}
	if runtimeStatus == "running" && hasResearchEvent {
		return commonadapter.AgentActivityStateResearching
	}
	if runtimeStatus == "running" && hasToolEvent {
		return commonadapter.AgentActivityStateExecuting
	}

	return commonadapter.AgentActivityStateIdle
}

func activitySnapshotResolveAgentIdentity(conversation any) (backend string, agentName string) {
	conversationType := activitySnapshotConversationType(conversation)
	extra := activitySnapshotLookupValue(conversation, "Extra", "extra")

	switch conversationType {
	case "acp":
		backend = activitySnapshotStringValue(activitySnapshotLookupValue(extra, "Backend", "backend"))
		if backend == "" {
			backend = "acp"
		}

		agentName = activitySnapshotStringValue(activitySnapshotLookupValue(extra, "AgentName", "agentName"))
		if agentName == "" {
			agentName = backend
		}

		return backend, agentName
	case "codex":
		return "codex", "Codex"
	case "gemini":
		return "gemini", "Gemini"
	case "openclaw-gateway":
		backend = activitySnapshotStringValue(activitySnapshotLookupValue(extra, "Backend", "backend"))
		if backend == "" {
			backend = "openclaw"
		}

		agentName = activitySnapshotStringValue(activitySnapshotLookupValue(extra, "AgentName", "agentName"))
		if agentName == "" {
			agentName = "OpenClaw"
		}

		return backend, agentName
	case "remote":
		return "remote", "Remote Agent"
	default:
		return "nanobot", "NanoBot"
	}
}

func activitySnapshotBuildEvents(
	conversationID string,
	recentMessages []any,
) []commonadapter.IExtensionAgentActivityEvent {
	events := make([]commonadapter.IExtensionAgentActivityEvent, 0, 6)

	for _, message := range recentMessages {
		eventText := activitySnapshotToEventText(message)
		if eventText == nil {
			continue
		}

		events = append(events, commonadapter.IExtensionAgentActivityEvent{
			ConversationID: conversationID,
			Kind:           eventText.Kind,
			Text:           eventText.Text,
			At:             eventText.At,
		})

		if len(events) >= 6 {
			break
		}
	}

	return events
}

func activitySnapshotToEventText(message any) *activitySnapshotEventText {
	at := activitySnapshotMessageCreatedAt(message)
	if at == 0 {
		at = time.Now().UnixMilli()
	}

	messageType := activitySnapshotMessageType(message)
	switch messageType {
	case "agent_status":
		status := activitySnapshotMessageStatus(message)
		statusText := "unknown"
		if status != nil && *status != "" {
			statusText = *status
		}

		return &activitySnapshotEventText{
			Kind: "status",
			Text: "状态: " + statusText,
			At:   at,
		}
	case "tool_call", "acp_tool_call", "codex_tool_call", "tool_group":
		return &activitySnapshotEventText{
			Kind: "tool",
			Text: "工具执行中",
			At:   at,
		}
	case "text":
		if activitySnapshotMessagePosition(message) != "left" {
			return nil
		}

		text := strings.TrimSpace(activitySnapshotMessageText(message))
		if text == "" {
			return nil
		}

		return &activitySnapshotEventText{
			Kind: "message",
			Text: activitySnapshotTruncateString(text, 80),
			At:   at,
		}
	default:
		return nil
	}
}

func activitySnapshotMergeEvents(
	current []commonadapter.IExtensionAgentActivityEvent,
	next []commonadapter.IExtensionAgentActivityEvent,
) []commonadapter.IExtensionAgentActivityEvent {
	merged := make([]commonadapter.IExtensionAgentActivityEvent, 0, len(current)+len(next))
	merged = append(merged, current...)
	merged = append(merged, next...)

	sort.SliceStable(merged, func(i int, j int) bool {
		return merged[i].At > merged[j].At
	})

	if len(merged) > 6 {
		merged = merged[:6]
	}

	return merged
}

func activitySnapshotFindLastStatus(recentMessages []any) *string {
	for _, message := range recentMessages {
		if activitySnapshotMessageType(message) != "agent_status" {
			continue
		}

		return activitySnapshotMessageStatus(message)
	}

	return nil
}

func activitySnapshotConversationIsHealthCheck(conversation any) bool {
	extra := activitySnapshotLookupValue(conversation, "Extra", "extra")
	return activitySnapshotBoolValue(activitySnapshotLookupValue(extra, "IsHealthCheck", "isHealthCheck"))
}

func activitySnapshotConversationID(conversation any) string {
	return activitySnapshotStringValue(activitySnapshotLookupValue(conversation, "ID", "id"))
}

func activitySnapshotConversationType(conversation any) string {
	return activitySnapshotStringValue(activitySnapshotLookupValue(conversation, "Type", "type"))
}

func activitySnapshotConversationStatus(conversation any) string {
	return activitySnapshotStringValue(activitySnapshotLookupValue(conversation, "Status", "status"))
}

func activitySnapshotConversationModifyTime(conversation any) int64 {
	value, ok := activitySnapshotInt64Value(activitySnapshotLookupValue(conversation, "ModifyTime", "modifyTime"))
	if !ok {
		return 0
	}

	return value
}

func activitySnapshotTaskStatus(taskValue any) string {
	if taskValue == nil {
		return ""
	}

	if methodValue, ok := activitySnapshotCallZeroArgMethod(taskValue, "Status"); ok {
		status := activitySnapshotStringValue(methodValue)
		if status != "" {
			return status
		}
	}

	return activitySnapshotStringValue(activitySnapshotLookupValue(taskValue, "Status", "status"))
}

func activitySnapshotMessageType(message any) string {
	return activitySnapshotStringValue(activitySnapshotLookupValue(message, "Type", "type"))
}

func activitySnapshotMessagePosition(message any) string {
	return activitySnapshotStringValue(activitySnapshotLookupValue(message, "Position", "position"))
}

func activitySnapshotMessageCreatedAt(message any) int64 {
	value, ok := activitySnapshotInt64Value(activitySnapshotLookupValue(message, "CreatedAt", "createdAt"))
	if !ok {
		return 0
	}

	return value
}

func activitySnapshotMessageStatus(message any) *string {
	content := activitySnapshotLookupValue(message, "Content", "content")
	statusValue := activitySnapshotLookupValue(content, "Status", "status")
	if !activitySnapshotValueExists(statusValue) {
		return nil
	}

	status := activitySnapshotStringValue(statusValue)
	return activitySnapshotStringPointer(status)
}

func activitySnapshotMessageText(message any) string {
	content := activitySnapshotLookupValue(message, "Content", "content")
	return activitySnapshotStringValue(activitySnapshotLookupValue(content, "Content", "content"))
}

func activitySnapshotDefaultCurrentTask(
	runtimeStatus string,
	events []commonadapter.IExtensionAgentActivityEvent,
) string {
	if len(events) > 0 && events[0].Text != "" {
		return events[0].Text
	}
	if runtimeStatus == "running" {
		return "执行中"
	}

	return "空闲"
}

func activitySnapshotCountActiveConversation(runtimeStatus string) int {
	if runtimeStatus == "running" || runtimeStatus == "pending" {
		return 1
	}

	return 0
}

func activitySnapshotCallMethod(target any, methodName string, args ...any) (any, error) {
	if activitySnapshotIsNil(target) {
		return nil, activitySnapshotTodo("cannot call %s on <nil>", methodName)
	}

	targetValue := reflect.ValueOf(target)
	method := targetValue.MethodByName(methodName)
	if !method.IsValid() {
		if targetValue.Kind() != reflect.Pointer && targetValue.CanAddr() {
			method = targetValue.Addr().MethodByName(methodName)
		}
	}

	if !method.IsValid() {
		return nil, activitySnapshotTodo("method %s is not available on %T", methodName, target)
	}

	callArgs, err := activitySnapshotBuildCallArgs(method.Type(), args)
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

func activitySnapshotBuildCallArgs(methodType reflect.Type, args []any) ([]reflect.Value, error) {
	fixedArgCount := methodType.NumIn()
	isVariadic := methodType.IsVariadic()
	if isVariadic {
		fixedArgCount--
		if len(args) < fixedArgCount {
			return nil, activitySnapshotTodo("expected at least %d args, got %d", fixedArgCount, len(args))
		}
	} else if len(args) != fixedArgCount {
		return nil, activitySnapshotTodo("expected %d args, got %d", fixedArgCount, len(args))
	}

	callArgs := make([]reflect.Value, 0, len(args))
	for index, argument := range args {
		var paramType reflect.Type
		if isVariadic && index >= fixedArgCount {
			paramType = methodType.In(methodType.NumIn() - 1).Elem()
		} else {
			paramType = methodType.In(index)
		}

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

		return nil, activitySnapshotTodo(
			"cannot convert argument %d (%T) to %s",
			index,
			argument,
			paramType.String(),
		)
	}

	return callArgs, nil
}

func activitySnapshotCallZeroArgMethod(target any, methodName string) (any, bool) {
	if activitySnapshotIsNil(target) {
		return nil, false
	}

	targetValue := reflect.ValueOf(target)
	method := targetValue.MethodByName(methodName)
	if !method.IsValid() {
		if targetValue.Kind() != reflect.Pointer && targetValue.CanAddr() {
			method = targetValue.Addr().MethodByName(methodName)
		}
	}

	if !method.IsValid() || method.Type().NumIn() != 0 {
		return nil, false
	}

	results := method.Call(nil)
	if len(results) == 0 {
		return nil, true
	}

	return results[0].Interface(), true
}

func activitySnapshotResultItems(result any) []any {
	data := activitySnapshotLookupValue(result, "Data", "data")
	if !activitySnapshotValueExists(data) {
		data = result
	}

	return activitySnapshotSliceValues(data)
}

func activitySnapshotLookupValue(value any, keys ...string) any {
	lookup := activitySnapshotLookupReflectValue(reflect.ValueOf(value), keys...)
	if !lookup.IsValid() {
		return nil
	}

	return lookup.Interface()
}

func activitySnapshotLookupReflectValue(value reflect.Value, keys ...string) reflect.Value {
	value = activitySnapshotIndirect(value)
	if !value.IsValid() {
		return reflect.Value{}
	}

	for _, key := range keys {
		switch value.Kind() {
		case reflect.Map:
			iter := value.MapRange()
			for iter.Next() {
				if iter.Key().Kind() != reflect.String {
					continue
				}
				if strings.EqualFold(iter.Key().String(), key) {
					return iter.Value()
				}
			}
		case reflect.Struct:
			if field := activitySnapshotStructField(value, key); field.IsValid() {
				return field
			}
		}
	}

	return reflect.Value{}
}

func activitySnapshotStructField(value reflect.Value, key string) reflect.Value {
	value = activitySnapshotIndirect(value)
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
			if nested := activitySnapshotStructField(fieldValue, key); nested.IsValid() {
				return nested
			}
		}
	}

	return reflect.Value{}
}

func activitySnapshotSliceValues(value any) []any {
	reflectValue := activitySnapshotIndirect(reflect.ValueOf(value))
	if !reflectValue.IsValid() {
		return nil
	}
	if reflectValue.Kind() != reflect.Slice && reflectValue.Kind() != reflect.Array {
		return nil
	}

	items := make([]any, 0, reflectValue.Len())
	for index := 0; index < reflectValue.Len(); index++ {
		items = append(items, reflectValue.Index(index).Interface())
	}

	return items
}

func activitySnapshotStringValue(value any) string {
	reflectValue := activitySnapshotIndirect(reflect.ValueOf(value))
	if !reflectValue.IsValid() {
		return ""
	}

	if reflectValue.Kind() == reflect.String {
		return reflectValue.String()
	}

	return fmt.Sprint(reflectValue.Interface())
}

func activitySnapshotInt64Value(value any) (int64, bool) {
	reflectValue := activitySnapshotIndirect(reflect.ValueOf(value))
	if !reflectValue.IsValid() {
		return 0, false
	}

	switch reflectValue.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return reflectValue.Int(), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return int64(reflectValue.Uint()), true
	case reflect.Float32, reflect.Float64:
		return int64(reflectValue.Float()), true
	default:
		return 0, false
	}
}

func activitySnapshotBoolValue(value any) bool {
	reflectValue := activitySnapshotIndirect(reflect.ValueOf(value))
	if !reflectValue.IsValid() {
		return false
	}

	switch reflectValue.Kind() {
	case reflect.Bool:
		return reflectValue.Bool()
	case reflect.String:
		return strings.EqualFold(reflectValue.String(), "true")
	default:
		return false
	}
}

func activitySnapshotTruncateString(value string, limit int) string {
	if limit <= 0 {
		return ""
	}

	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}

	return string(runes[:limit])
}

func activitySnapshotStringPointer(value string) *string {
	copied := value
	return &copied
}

func activitySnapshotIntPointer(value int) *int {
	copied := value
	return &copied
}

func activitySnapshotValueExists(value any) bool {
	if value == nil {
		return false
	}

	reflectValue := reflect.ValueOf(value)
	return activitySnapshotIndirect(reflectValue).IsValid()
}

func activitySnapshotIsNil(value any) bool {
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

func activitySnapshotIndirect(value reflect.Value) reflect.Value {
	for value.IsValid() && (value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer) {
		if value.IsNil() {
			return reflect.Value{}
		}
		value = value.Elem()
	}

	return value
}

func activitySnapshotTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
