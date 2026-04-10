/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"encoding/json"
	"fmt"
	"log"
	"reflect"
	"strings"
	"sync"
	"time"

	chat "ditto-golang/src/common/chat"
	"ditto-golang/src/process/services/database"
)

const (
	messageSaveDelay     = 2 * time.Second
	messageResolveDelay  = 10 * time.Millisecond
	messagePageSize      = 50
	messagePageStart     = 0
	messagePageSortOrder = "DESC"
)

type messageSyncAction string

const (
	messageSyncActionInsert     messageSyncAction = "insert"
	messageSyncActionAccumulate messageSyncAction = "accumulate"
)

type queuedMessageUpdate struct {
	action  messageSyncAction
	message chat.TMessage
}

type conversationManageWithDB struct {
	conversationID string

	mu                  sync.Mutex
	stack               []queuedMessageUpdate
	timer               *time.Timer
	saveRunning         bool
	db                  any
	dbLoaded            bool
	conversationEnsured bool
}

var (
	messageCache   = map[string]*conversationManageWithDB{}
	messageCacheMu sync.Mutex

	pendingCallbacks   []func()
	pendingCallbacksMu sync.Mutex
)

// TODO(refactor-go): Replace messageProcessChatGet with a direct call to
// process/utils/initStorage once that Go mirror is implemented. Database access
// is already wired through the standalone/shared runtime.

func AddMessage(conversationID string, message chat.TMessage) {
	getConversationManageWithDB(conversationID).Sync(messageSyncActionInsert, message)
}

func AddOrUpdateMessage(conversationID string, message chat.TMessage, backend *string) {
	_ = backend

	if message == nil {
		log.Printf("[Message] Cannot add or update undefined message")
		return
	}

	base := message.GetBase()
	if base == nil || base.ID == "" {
		log.Printf("[Message] Message missing required id field: %#v", message)
		return
	}

	getConversationManageWithDB(conversationID).Sync(messageSyncActionAccumulate, message)
}

func NextTickToLocalFinish(fn func()) {
	pendingCallbacksMu.Lock()
	pendingCallbacks = append(pendingCallbacks, fn)
	pendingCallbacksMu.Unlock()
}

func ExecutePendingCallbacks() {
	for {
		pendingCallbacksMu.Lock()
		if len(pendingCallbacks) == 0 {
			pendingCallbacksMu.Unlock()
			return
		}

		callback := pendingCallbacks[0]
		pendingCallbacks = pendingCallbacks[1:]
		pendingCallbacksMu.Unlock()

		if callback == nil {
			continue
		}

		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					log.Printf("[Message] Error in pending callback: %v", recovered)
				}
			}()

			callback()
		}()
	}
}

func NextTickToLocalRunning(_ func([]chat.TMessage) []chat.TMessage) {
	log.Printf("[Message] nextTickToLocalRunning is deprecated with database storage")
}

func (manage *conversationManageWithDB) Sync(action messageSyncAction, message chat.TMessage) {
	manage.mu.Lock()
	manage.stack = append(manage.stack, queuedMessageUpdate{
		action:  action,
		message: message,
	})

	if manage.timer != nil {
		manage.timer.Stop()
		manage.timer = nil
	}

	if action == messageSyncActionInsert {
		manage.mu.Unlock()
		manage.saveToDatabase()
		return
	}

	manage.timer = time.AfterFunc(messageSaveDelay, func() {
		manage.saveToDatabase()
	})
	manage.mu.Unlock()
}

func (manage *conversationManageWithDB) saveToDatabase() {
	manage.mu.Lock()
	if manage.saveRunning {
		manage.mu.Unlock()
		return
	}

	manage.saveRunning = true
	manage.mu.Unlock()

	go manage.runSaveLoop()
}

func (manage *conversationManageWithDB) runSaveLoop() {
	for {
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					log.Printf("[Message] Failed to persist conversation %s: %v", manage.conversationID, recovered)
				}
			}()

			manage.flushDatabaseBatch()
		}()

		time.Sleep(messageResolveDelay)

		manage.mu.Lock()
		if len(manage.stack) == 0 {
			manage.saveRunning = false
			manage.mu.Unlock()
			return
		}
		manage.mu.Unlock()
	}
}

func (manage *conversationManageWithDB) flushDatabaseBatch() {
	stack := manage.drainStack()
	if len(stack) == 0 {
		return
	}

	db := manage.database()

	if !manage.isConversationEnsured() {
		if err := ensureConversationExists(db, manage.conversationID); err == nil {
			manage.markConversationEnsured()
		}
	}

	messages := messageCallMethod(db, "GetConversationMessages", manage.conversationID, messagePageStart, messagePageSize, messagePageSortOrder)
	messageList := reverseTMessages(messageAsTMessageSlice(messageResultData(messages)))

	for _, updateMessage := range stack {
		switch updateMessage.action {
		case messageSyncActionInsert:
			messageCallMethod(db, "InsertMessage", messageToDatabaseMessage(updateMessage.message))
			messageList = append(messageList, updateMessage.message)
		case messageSyncActionAccumulate:
			messageList = chat.ComposeMessage(updateMessage.message, messageList, func(action chat.MessageHandlerAction, message chat.TMessage) {
				switch action {
				case chat.MessageHandlerActionInsert:
					messageCallMethod(db, "InsertMessage", messageToDatabaseMessage(message))
				case chat.MessageHandlerActionUpdate:
					base := messageBase(message)
					if base != nil && base.ID != "" {
						messageCallMethod(db, "UpdateMessage", base.ID, messageToDatabaseMessage(message))
					}
				}
			})
		}
	}

	ExecutePendingCallbacks()
}

func getConversationManageWithDB(conversationID string) *conversationManageWithDB {
	messageCacheMu.Lock()
	defer messageCacheMu.Unlock()

	if manage, ok := messageCache[conversationID]; ok {
		return manage
	}

	manage := &conversationManageWithDB{
		conversationID: conversationID,
		stack:          []queuedMessageUpdate{},
	}
	messageCache[conversationID] = manage
	return manage
}

func ensureConversationExists(db any, conversationID string) error {
	existingConversation := messageCallMethod(db, "GetConversation", conversationID)
	if messageResultSuccess(existingConversation) && !messageIsNil(messageResultData(existingConversation)) {
		return nil
	}

	history, err := messageProcessChatGet("chat.history")
	if err != nil {
		return err
	}

	conversation := messageFindConversationByID(history, conversationID)
	if messageIsNil(conversation) {
		log.Printf("[Message] Conversation %s not found in file storage either", conversationID)
		return nil
	}

	result := messageCallMethod(db, "CreateConversation", conversation)
	if !messageResultSuccess(result) {
		log.Printf("[Message] Failed to create conversation in database: %s", messageResultError(result))
	}

	return nil
}

func (manage *conversationManageWithDB) drainStack() []queuedMessageUpdate {
	manage.mu.Lock()
	defer manage.mu.Unlock()

	stack := append([]queuedMessageUpdate(nil), manage.stack...)
	manage.stack = []queuedMessageUpdate{}
	return stack
}

func (manage *conversationManageWithDB) database() any {
	manage.mu.Lock()
	if manage.dbLoaded {
		db := manage.db
		manage.mu.Unlock()
		return db
	}
	manage.mu.Unlock()

	db := messageGetDatabase()

	manage.mu.Lock()
	if !manage.dbLoaded {
		manage.db = db
		manage.dbLoaded = true
	}
	db = manage.db
	manage.mu.Unlock()

	return db
}

func (manage *conversationManageWithDB) isConversationEnsured() bool {
	manage.mu.Lock()
	defer manage.mu.Unlock()
	return manage.conversationEnsured
}

func (manage *conversationManageWithDB) markConversationEnsured() {
	manage.mu.Lock()
	manage.conversationEnsured = true
	manage.mu.Unlock()
}

func messageGetDatabase() any {
	db, err := database.GetDatabase()
	if err != nil {
		panic(err)
	}

	return db
}

func messageProcessChatGet(key string) (any, error) {
	return ProcessChat.Get(key)
}

func messageTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}

func messageCallMethod(receiver any, methodName string, args ...any) any {
	receiverValue := reflect.ValueOf(receiver)
	if !receiverValue.IsValid() {
		panic(fmt.Errorf("[Message] Cannot call %s on <nil>", methodName))
	}

	method := receiverValue.MethodByName(methodName)
	if !method.IsValid() {
		panic(fmt.Errorf("[Message] Method %s is not available on %T", methodName, receiver))
	}

	methodType := method.Type()
	if len(args) != methodType.NumIn() {
		panic(fmt.Errorf("[Message] Method %s on %T expects %d args, got %d", methodName, receiver, methodType.NumIn(), len(args)))
	}

	methodArgs := make([]reflect.Value, len(args))
	for index, argument := range args {
		paramType := methodType.In(index)
		if argument == nil {
			methodArgs[index] = reflect.Zero(paramType)
			continue
		}

		argumentValue := reflect.ValueOf(argument)
		if argumentValue.IsValid() && argumentValue.Type().AssignableTo(paramType) {
			methodArgs[index] = argumentValue
			continue
		}

		if argumentValue.IsValid() && argumentValue.Type().ConvertibleTo(paramType) {
			methodArgs[index] = argumentValue.Convert(paramType)
			continue
		}

		panic(fmt.Errorf("[Message] Cannot convert arg %d (%T) to %s for %s", index, argument, paramType.String(), methodName))
	}

	results := method.Call(methodArgs)
	switch len(results) {
	case 0:
		return nil
	case 1:
		return results[0].Interface()
	default:
		values := make([]any, len(results))
		for index, result := range results {
			values[index] = result.Interface()
		}
		return values
	}
}

func messageResultSuccess(result any) bool {
	value, ok := messageValue(result, "success").(bool)
	return ok && value
}

func messageResultData(result any) any {
	return messageValue(result, "data")
}

func messageResultError(result any) string {
	errorMessage := messageValueString(result, "error")
	if errorMessage == "" {
		return "<unknown>"
	}
	return errorMessage
}

func messageFindConversationByID(history any, conversationID string) any {
	for _, conversation := range messageAsSlice(history) {
		if messageValueString(conversation, "id") == conversationID {
			return conversation
		}
	}

	return nil
}

func reverseTMessages(messages []chat.TMessage) []chat.TMessage {
	if len(messages) == 0 {
		return []chat.TMessage{}
	}

	reversed := append([]chat.TMessage(nil), messages...)
	for left, right := 0, len(reversed)-1; left < right; left, right = left+1, right-1 {
		reversed[left], reversed[right] = reversed[right], reversed[left]
	}

	return reversed
}

func messageAsTMessageSlice(value any) []chat.TMessage {
	if value == nil {
		return []chat.TMessage{}
	}

	if messages, ok := value.([]chat.TMessage); ok {
		return append([]chat.TMessage(nil), messages...)
	}

	if messages, ok := value.([]database.TMessage); ok {
		converted := make([]chat.TMessage, 0, len(messages))
		for _, message := range messages {
			if next := databaseMessageToChatMessage(message); next != nil {
				converted = append(converted, next)
			}
		}
		return converted
	}

	items := messageAsSlice(value)
	messages := make([]chat.TMessage, 0, len(items))
	for _, item := range items {
		if message, ok := item.(chat.TMessage); ok && message != nil {
			messages = append(messages, message)
			continue
		}

		if databaseMessage, ok := item.(database.TMessage); ok {
			if message := databaseMessageToChatMessage(databaseMessage); message != nil {
				messages = append(messages, message)
			}
		}
	}

	return messages
}

func messageAsSlice(value any) []any {
	if value == nil {
		return []any{}
	}

	inspected := reflect.ValueOf(value)
	for inspected.IsValid() && (inspected.Kind() == reflect.Pointer || inspected.Kind() == reflect.Interface) {
		if inspected.IsNil() {
			return []any{}
		}
		inspected = inspected.Elem()
	}

	if !inspected.IsValid() || (inspected.Kind() != reflect.Array && inspected.Kind() != reflect.Slice) {
		return []any{}
	}

	items := make([]any, inspected.Len())
	for index := 0; index < inspected.Len(); index++ {
		items[index] = inspected.Index(index).Interface()
	}

	return items
}

func messageValueString(value any, key string) string {
	resolved := messageValue(value, key)
	if resolved == nil {
		return ""
	}

	switch typed := resolved.(type) {
	case string:
		return typed
	case fmt.Stringer:
		return typed.String()
	default:
		return fmt.Sprint(typed)
	}
}

func messageValue(value any, key string) any {
	if value == nil {
		return nil
	}

	inspected := reflect.ValueOf(value)
	for inspected.IsValid() && (inspected.Kind() == reflect.Pointer || inspected.Kind() == reflect.Interface) {
		if inspected.IsNil() {
			return nil
		}
		inspected = inspected.Elem()
	}

	if !inspected.IsValid() {
		return nil
	}

	switch inspected.Kind() {
	case reflect.Map:
		for _, mapKey := range inspected.MapKeys() {
			if mapKey.Kind() != reflect.String {
				continue
			}

			if strings.EqualFold(mapKey.String(), key) {
				mapValue := inspected.MapIndex(mapKey)
				if mapValue.IsValid() {
					return mapValue.Interface()
				}
			}
		}
	case reflect.Struct:
		inspectedType := inspected.Type()
		for index := 0; index < inspectedType.NumField(); index++ {
			field := inspectedType.Field(index)
			if strings.EqualFold(field.Name, key) {
				fieldValue := inspected.Field(index)
				if fieldValue.IsValid() && fieldValue.CanInterface() {
					return fieldValue.Interface()
				}
			}

			tagName := strings.Split(field.Tag.Get("json"), ",")[0]
			if tagName != "" && strings.EqualFold(tagName, key) {
				fieldValue := inspected.Field(index)
				if fieldValue.IsValid() && fieldValue.CanInterface() {
					return fieldValue.Interface()
				}
			}
		}
	}

	return nil
}

func messageIsNil(value any) bool {
	if value == nil {
		return true
	}

	inspected := reflect.ValueOf(value)
	switch inspected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return inspected.IsNil()
	default:
		return false
	}
}

func messageBase(message chat.TMessage) *chat.IMessageBase {
	if message == nil {
		return nil
	}

	return message.GetBase()
}

func messageToDatabaseMessage(message chat.TMessage) database.TMessage {
	if message == nil {
		return nil
	}

	base := message.GetBase()
	if base == nil {
		return nil
	}

	return &database.IMessage[any]{
		IMessageBase: database.IMessageBase{
			ID:             base.ID,
			MsgID:          messageCloneStringPtr(base.MsgID),
			ConversationID: base.ConversationID,
			Type:           database.TMessageType(base.Type),
			CreatedAt:      messageCloneInt64Ptr(base.CreatedAt),
			Position:       messageToDatabasePositionPtr(base.Position),
			Status:         messageToDatabaseStatusPtr(base.Status),
			Hidden:         messageCloneBoolPtr(base.Hidden),
		},
		Content: message.GetContentAny(),
	}
}

func databaseMessageToChatMessage(message database.TMessage) chat.TMessage {
	if message == nil {
		return nil
	}

	base := message.GetBase()
	if base == nil {
		return nil
	}

	content := message.GetContentAny()
	chatBase := messageToChatBase(base)

	switch base.Type {
	case database.TMessageType(chat.TMessageTypeText):
		return &chat.IMessageText{
			IMessage: chat.IMessage[chat.IMessageTextContent]{
				IMessageBase: chatBase,
				Content:      messageTextContent(content),
			},
		}
	case database.TMessageType(chat.TMessageTypeTips):
		next, _ := messageContentAs[chat.IMessageTipsContent](content)
		return &chat.IMessageTips{
			IMessage: chat.IMessage[chat.IMessageTipsContent]{
				IMessageBase: chatBase,
				Content:      next,
			},
		}
	case database.TMessageType(chat.TMessageTypeToolCall):
		next, _ := messageContentAs[chat.IMessageToolCallContent](content)
		return &chat.IMessageToolCall{
			IMessage: chat.IMessage[chat.IMessageToolCallContent]{
				IMessageBase: chatBase,
				Content:      next,
			},
		}
	case database.TMessageType(chat.TMessageTypeToolGroup):
		next, _ := messageContentAs[[]chat.IMessageToolGroupItem](content)
		return &chat.IMessageToolGroup{
			IMessage: chat.IMessage[[]chat.IMessageToolGroupItem]{
				IMessageBase: chatBase,
				Content:      next,
			},
		}
	case database.TMessageType(chat.TMessageTypeAgentStatus):
		next, _ := messageContentAs[chat.IMessageAgentStatusContent](content)
		return &chat.IMessageAgentStatus{
			IMessage: chat.IMessage[chat.IMessageAgentStatusContent]{
				IMessageBase: chatBase,
				Content:      next,
			},
		}
	case database.TMessageType(chat.TMessageTypeAcpPermission):
		return &chat.IMessageAcpPermission{
			IMessage: chat.IMessage[chat.AcpPermissionRequest]{
				IMessageBase: chatBase,
				Content:      content,
			},
		}
	case database.TMessageType(chat.TMessageTypeAcpToolCall):
		next, _ := messageContentAs[chat.ToolCallUpdate](content)
		return &chat.IMessageAcpToolCall{
			IMessage: chat.IMessage[chat.ToolCallUpdate]{
				IMessageBase: chatBase,
				Content:      next,
			},
		}
	case database.TMessageType(chat.TMessageTypeCodexPermission):
		return &chat.IMessageCodexPermission{
			IMessage: chat.IMessage[any]{
				IMessageBase: chatBase,
				Content:      content,
			},
		}
	case database.TMessageType(chat.TMessageTypeCodexToolCall):
		next, _ := messageContentAs[chat.CodexToolCallUpdate](content)
		return &chat.IMessageCodexToolCall{
			IMessage: chat.IMessage[chat.CodexToolCallUpdate]{
				IMessageBase: chatBase,
				Content:      next,
			},
		}
	case database.TMessageType(chat.TMessageTypePlan):
		next, _ := messageContentAs[chat.IMessagePlanContent](content)
		return &chat.IMessagePlan{
			IMessage: chat.IMessage[chat.IMessagePlanContent]{
				IMessageBase: chatBase,
				Content:      next,
			},
		}
	case database.TMessageType(chat.TMessageTypeThinking):
		next, _ := messageContentAs[chat.IMessageThinkingContent](content)
		return &chat.IMessageThinking{
			IMessage: chat.IMessage[chat.IMessageThinkingContent]{
				IMessageBase: chatBase,
				Content:      next,
			},
		}
	case database.TMessageType(chat.TMessageTypeAvailableCommands):
		next, _ := messageContentAs[chat.IMessageAvailableCommandsContent](content)
		return &chat.IMessageAvailableCommands{
			IMessage: chat.IMessage[chat.IMessageAvailableCommandsContent]{
				IMessageBase: chatBase,
				Content:      next,
			},
		}
	case database.TMessageType(chat.TMessageTypeSkillSuggest):
		next, _ := messageContentAs[chat.IMessageSkillSuggestContent](content)
		return &chat.IMessageSkillSuggest{
			IMessage: chat.IMessage[chat.IMessageSkillSuggestContent]{
				IMessageBase: chatBase,
				Content:      next,
			},
		}
	case database.TMessageType(chat.TMessageTypeCronTrigger):
		next, _ := messageContentAs[chat.IMessageCronTriggerContent](content)
		return &chat.IMessageCronTrigger{
			IMessage: chat.IMessage[chat.IMessageCronTriggerContent]{
				IMessageBase: chatBase,
				Content:      next,
			},
		}
	default:
		return &chat.IMessage[any]{
			IMessageBase: chatBase,
			Content:      content,
		}
	}
}

func messageToChatBase(base *database.IMessageBase) chat.IMessageBase {
	if base == nil {
		return chat.IMessageBase{}
	}

	return chat.IMessageBase{
		ID:             base.ID,
		MsgID:          messageCloneStringPtr(base.MsgID),
		ConversationID: base.ConversationID,
		Type:           chat.TMessageType(base.Type),
		CreatedAt:      messageCloneInt64Ptr(base.CreatedAt),
		Position:       messageToChatPositionPtr(base.Position),
		Status:         messageToChatStatusPtr(base.Status),
		Hidden:         messageCloneBoolPtr(base.Hidden),
	}
}

func messageTextContent(value any) chat.IMessageTextContent {
	content, ok := messageContentAs[chat.IMessageTextContent](value)
	if ok {
		return content
	}

	if text, ok := value.(string); ok {
		return chat.IMessageTextContent{Content: text}
	}

	return chat.IMessageTextContent{Content: messageValueString(value, "content")}
}

func messageContentAs[T any](value any) (T, bool) {
	var zero T
	if typed, ok := value.(T); ok {
		return typed, true
	}

	encoded, err := json.Marshal(value)
	if err != nil {
		return zero, false
	}

	var decoded T
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return zero, false
	}

	return decoded, true
}

func messageToDatabasePositionPtr(value *chat.MessagePosition) *database.MessagePosition {
	if value == nil {
		return nil
	}

	converted := database.MessagePosition(*value)
	return &converted
}

func messageToDatabaseStatusPtr(value *chat.MessageStatus) *database.MessageStatus {
	if value == nil {
		return nil
	}

	converted := database.MessageStatus(*value)
	return &converted
}

func messageToChatPositionPtr(value *database.MessagePosition) *chat.MessagePosition {
	if value == nil {
		return nil
	}

	converted := chat.MessagePosition(*value)
	return &converted
}

func messageToChatStatusPtr(value *database.MessageStatus) *chat.MessageStatus {
	if value == nil {
		return nil
	}

	converted := chat.MessageStatus(*value)
	return &converted
}

func messageCloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	clone := *value
	return &clone
}

func messageCloneInt64Ptr(value *int64) *int64 {
	if value == nil {
		return nil
	}

	clone := *value
	return &clone
}

func messageCloneBoolPtr(value *bool) *bool {
	if value == nil {
		return nil
	}

	clone := *value
	return &clone
}
