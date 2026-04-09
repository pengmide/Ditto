/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import (
	"errors"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"

	commonchat "ditto-golang/src/common/chat"
)

var errBaseAgentForkTaskUnavailable = errors.New(
	"TODO(refactor-go): wire process/worker/fork.ForkTask into BaseAgentManager",
)

// TODO(refactor-go): Replace baseAgentEventEmitter with the direct Go mirror of
// src/process/task/IAgentEventEmitter.ts once golang/src/process/task/
// IAgentEventEmitter.go is implemented.
type baseAgentEventEmitter[ConfirmationOption any] interface {
	EmitConfirmationAdd(conversationID string, data commonchat.IConfirmation[ConfirmationOption])
	EmitConfirmationUpdate(conversationID string, data commonchat.IConfirmation[ConfirmationOption])
	EmitConfirmationRemove(conversationID string, confirmationID string)
}

type baseAgentForkPayload[Data any] struct {
	Type AgentType `json:"type"`
	Data Data      `json:"data"`
}

// BaseAgentManager mirrors src/process/task/BaseAgentManager.ts.
type BaseAgentManager[Data any, ConfirmationOption any] struct {
	Type           AgentType
	Workspace      string
	ConversationID string

	confirmations []commonchat.IConfirmation[ConfirmationOption]
	Status        *AgentStatus
	lastActivity  int64
	yoloMode      bool
	emitter       baseAgentEventEmitter[ConfirmationOption]

	data           baseAgentForkPayload[Data]
	enableFork     bool
	workerFilePath string
}

// NewBaseAgentManager mirrors the BaseAgentManager constructor.
func NewBaseAgentManager[Data any, ConfirmationOption any](
	agentType AgentType,
	data Data,
	emitter baseAgentEventEmitter[ConfirmationOption],
	enableFork ...bool,
) *BaseAgentManager[Data, ConfirmationOption] {
	useFork := true
	if len(enableFork) > 0 {
		useFork = enableFork[0]
	}

	manager := &BaseAgentManager[Data, ConfirmationOption]{
		Type:           agentType,
		Workspace:      "",
		ConversationID: "",
		confirmations:  make([]commonchat.IConfirmation[ConfirmationOption], 0),
		Status:         nil,
		lastActivity:   time.Now().UnixMilli(),
		yoloMode:       baseAgentExtractYoloMode(data),
		emitter:        emitter,
		data: baseAgentForkPayload[Data]{
			Type: agentType,
			Data: data,
		},
		enableFork:     useFork,
		workerFilePath: baseAgentResolveWorkerPath(agentType),
	}

	if manager.enableFork {
		manager.init()
	}

	return manager
}

func (manager *BaseAgentManager[Data, ConfirmationOption]) init() {
	if manager == nil || !manager.enableFork {
		return
	}

	// TODO(refactor-go): Delegate to process/worker/fork.ForkTask.init() with:
	// - worker path: manager.workerFilePath
	// - payload: manager.data
	// The Go mirror of ForkTask is still empty, so this base class currently
	// keeps only the shared state and confirmation behavior.
}

func (manager *BaseAgentManager[Data, ConfirmationOption]) addConfirmation(
	data commonchat.IConfirmation[ConfirmationOption],
) {
	if manager == nil {
		return
	}

	if manager.yoloMode && len(data.Options) > 0 {
		autoOption := data.Options[0]

		// TODO(refactor-go): The TS source delays confirm() by 50ms via setTimeout
		// before auto-approving. Keep the direct confirm path here until the Go
		// task scheduler/runtime is migrated.
		manager.Confirm(data.ID, data.CallID, autoOption.Value)
		return
	}

	originIndex := -1
	for index, confirmation := range manager.confirmations {
		if confirmation.ID == data.ID {
			originIndex = index
			break
		}
	}

	if originIndex != -1 {
		merged := baseAgentMergeConfirmation(manager.confirmations[originIndex], data)
		manager.confirmations[originIndex] = merged
		if manager.emitter != nil {
			manager.emitter.EmitConfirmationUpdate(manager.ConversationID, data)
		}
		return
	}

	manager.confirmations = append(manager.confirmations, data)
	if manager.emitter != nil {
		manager.emitter.EmitConfirmationAdd(manager.ConversationID, data)
	}
}

// Confirm mirrors BaseAgentManager.confirm().
func (manager *BaseAgentManager[Data, ConfirmationOption]) Confirm(
	msgID string,
	callID string,
	data ConfirmationOption,
) {
	_ = msgID
	_ = data

	if manager == nil {
		return
	}

	var confirmationToRemove *commonchat.IConfirmation[ConfirmationOption]
	filtered := make([]commonchat.IConfirmation[ConfirmationOption], 0, len(manager.confirmations))

	for _, confirmation := range manager.confirmations {
		if confirmation.CallID == callID {
			if confirmationToRemove == nil {
				copied := confirmation
				confirmationToRemove = &copied
			}
			continue
		}

		filtered = append(filtered, confirmation)
	}

	manager.confirmations = filtered

	if confirmationToRemove != nil && manager.emitter != nil {
		manager.emitter.EmitConfirmationRemove(manager.ConversationID, confirmationToRemove.ID)
	}
}

// GetConfirmations mirrors BaseAgentManager.getConfirmations().
func (manager *BaseAgentManager[Data, ConfirmationOption]) GetConfirmations() []commonchat.IConfirmation[ConfirmationOption] {
	if manager == nil {
		return nil
	}

	return manager.confirmations
}

// Start mirrors BaseAgentManager.start().
func (manager *BaseAgentManager[Data, ConfirmationOption]) Start(data *Data) (any, error) {
	if manager == nil {
		return nil, nil
	}

	if data != nil {
		manager.data = baseAgentForkPayload[Data]{
			Type: manager.Type,
			Data: *data,
		}
	}

	if !manager.enableFork {
		return nil, nil
	}

	// TODO(refactor-go): Delegate to ForkTask.start() once
	// golang/src/process/worker/fork/ForkTask.go is implemented.
	return nil, errBaseAgentForkTaskUnavailable
}

// Stop mirrors BaseAgentManager.stop().
func (manager *BaseAgentManager[Data, ConfirmationOption]) Stop() (any, error) {
	if manager == nil || !manager.enableFork {
		return nil, nil
	}

	// TODO(refactor-go): Delegate to postMessagePromise('stop.stream', {}) once
	// ForkTask.go exposes the Go mirror of the worker messaging runtime.
	return nil, errBaseAgentForkTaskUnavailable
}

// SendMessage mirrors BaseAgentManager.sendMessage().
func (manager *BaseAgentManager[Data, ConfirmationOption]) SendMessage(data any) (any, error) {
	_ = data

	if manager == nil {
		return nil, nil
	}

	manager.lastActivity = time.Now().UnixMilli()

	if !manager.enableFork {
		return nil, nil
	}

	// TODO(refactor-go): Delegate to postMessagePromise('send.message', data)
	// once ForkTask.go is implemented.
	return nil, errBaseAgentForkTaskUnavailable
}

// EnsureYoloMode mirrors BaseAgentManager.ensureYoloMode().
func (manager *BaseAgentManager[Data, ConfirmationOption]) EnsureYoloMode() bool {
	_ = manager
	return false
}

// LastActivityAt mirrors the readonly getter lastActivityAt in the TS base class.
func (manager *BaseAgentManager[Data, ConfirmationOption]) LastActivityAt() int64 {
	if manager == nil {
		return 0
	}

	return manager.lastActivity
}

func baseAgentMergeConfirmation[Option any](
	current commonchat.IConfirmation[Option],
	next commonchat.IConfirmation[Option],
) commonchat.IConfirmation[Option] {
	merged := current

	if next.Title != nil {
		merged.Title = next.Title
	}
	if next.ID != "" {
		merged.ID = next.ID
	}
	if next.Action != nil {
		merged.Action = next.Action
	}
	if next.Description != "" {
		merged.Description = next.Description
	}
	if next.CallID != "" {
		merged.CallID = next.CallID
	}
	if next.Options != nil {
		merged.Options = next.Options
	}
	if next.CommandType != nil {
		merged.CommandType = next.CommandType
	}

	return merged
}

func baseAgentExtractYoloMode(data any) bool {
	if data == nil {
		return false
	}

	value := reflect.ValueOf(data)
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return false
		}
		value = value.Elem()
	}

	if !value.IsValid() {
		return false
	}

	switch value.Kind() {
	case reflect.Map:
		iter := value.MapRange()
		for iter.Next() {
			key := iter.Key()
			if key.Kind() != reflect.String {
				continue
			}

			if strings.EqualFold(key.String(), "yoloMode") {
				return baseAgentBoolValue(iter.Value())
			}
		}
	case reflect.Struct:
		valueType := value.Type()
		for index := 0; index < valueType.NumField(); index++ {
			field := valueType.Field(index)
			if strings.EqualFold(field.Name, "YoloMode") {
				return baseAgentBoolValue(value.Field(index))
			}

			tagName := strings.Split(field.Tag.Get("json"), ",")[0]
			if strings.EqualFold(tagName, "yoloMode") {
				return baseAgentBoolValue(value.Field(index))
			}
		}
	}

	return false
}

func baseAgentBoolValue(value reflect.Value) bool {
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return false
		}
		value = value.Elem()
	}

	if !value.IsValid() || value.Kind() != reflect.Bool {
		return false
	}

	return value.Bool()
}

func baseAgentResolveWorkerPath(agentType AgentType) string {
	filePath := string(agentType) + ".js"

	_, sourceFile, _, ok := runtime.Caller(0)
	if ok && sourceFile != "" {
		filePath = filepath.Join(filepath.Dir(sourceFile), filePath)
	}

	absolutePath, err := filepath.Abs(filePath)
	if err == nil {
		return absolutePath
	}

	return filepath.Clean(filePath)
}
