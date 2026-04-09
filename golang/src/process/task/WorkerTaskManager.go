/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import (
	"fmt"
	"log"
	"reflect"
	"sync"
	"time"

	commonconfig "ditto-golang/src/common/config"
)

// This file mirrors src/process/task/WorkerTaskManager.ts.
//
// TODO(refactor-go): Replace the file-local factory/repository interfaces below
// with direct imports from the canonical Go mirrors once these files are
// migrated beyond placeholders:
// - golang/src/process/task/IAgentFactory.go
// - golang/src/process/services/database/IConversationRepository.go
//
// This single-file pass keeps the external dependencies as direct call sites
// and does not introduce local shims for missing package-level contracts.

const (
	workerTaskManagerAgentIdleTimeoutMs       = int64(30 * 60 * 1000)
	workerTaskManagerAgentIdleCheckIntervalMs = 5 * time.Minute
)

type workerTaskManagerFactory interface {
	Create(conversation commonconfig.TChatConversation, options *BuildConversationOptions) (IAgentManager, error)
}

type workerTaskManagerConversationRepository interface {
	GetConversation(id string) (commonconfig.TChatConversation, error)
}

type workerTaskManagerTaskItem struct {
	ID        string
	Task      IAgentManager
	AgentType AgentType
}

// WorkerTaskManager mirrors src/process/task/WorkerTaskManager.ts
// WorkerTaskManager.
type WorkerTaskManager struct {
	mu sync.RWMutex

	factory workerTaskManagerFactory
	repo    workerTaskManagerConversationRepository

	taskList []workerTaskManagerTaskItem

	idleCheckTicker *time.Ticker
	idleCheckStop   chan struct{}
	idleCheckDone   chan struct{}
}

// NewWorkerTaskManager mirrors new WorkerTaskManager(...).
func NewWorkerTaskManager(
	factory workerTaskManagerFactory,
	repo workerTaskManagerConversationRepository,
) *WorkerTaskManager {
	manager := &WorkerTaskManager{
		factory:         factory,
		repo:            repo,
		taskList:        make([]workerTaskManagerTaskItem, 0),
		idleCheckTicker: time.NewTicker(workerTaskManagerAgentIdleCheckIntervalMs),
		idleCheckStop:   make(chan struct{}),
		idleCheckDone:   make(chan struct{}),
	}

	go manager.runIdleCheckLoop(
		manager.idleCheckTicker,
		manager.idleCheckStop,
		manager.idleCheckDone,
	)

	return manager
}

func (manager *WorkerTaskManager) runIdleCheckLoop(
	ticker *time.Ticker,
	stop <-chan struct{},
	done chan struct{},
) {
	if manager == nil {
		return
	}

	defer func() {
		if done != nil {
			close(done)
		}
	}()

	if ticker == nil {
		return
	}

	for {
		select {
		case <-ticker.C:
			manager.killIdleCliAgents()
		case <-stop:
			return
		}
	}
}

func (manager *WorkerTaskManager) killIdleCliAgents() {
	if manager == nil {
		return
	}

	now := time.Now().UnixMilli()
	idleTaskIDs := make([]string, 0)

	manager.mu.RLock()
	for _, item := range manager.taskList {
		agentType := item.AgentType
		if agentType == "" {
			agentType = workerTaskManagerTaskType(item.Task)
		}

		if agentType != AgentTypeAcp {
			continue
		}

		if taskCronBusyGuardIsProcessing(item.ID) {
			continue
		}

		lastActivityAt, ok := workerTaskManagerTaskLastActivityAt(item.Task)
		if !ok {
			continue
		}

		if now-lastActivityAt > workerTaskManagerAgentIdleTimeoutMs {
			idleTaskIDs = append(idleTaskIDs, item.ID)
		}
	}
	manager.mu.RUnlock()

	for _, id := range idleTaskIDs {
		manager.Kill(id, AgentKillReasonIdleTimeout)
	}
}

// GetTask mirrors WorkerTaskManager.getTask().
func (manager *WorkerTaskManager) GetTask(id string) IAgentManager {
	if manager == nil {
		return nil
	}

	manager.mu.RLock()
	defer manager.mu.RUnlock()

	for _, item := range manager.taskList {
		if item.ID == id {
			return item.Task
		}
	}

	return nil
}

// GetOrBuildTask mirrors WorkerTaskManager.getOrBuildTask().
func (manager *WorkerTaskManager) GetOrBuildTask(
	id string,
	options *BuildConversationOptions,
) (IAgentManager, error) {
	if manager == nil {
		return nil, nil
	}

	if !workerTaskManagerBoolValue(optionsSkipCache(options)) {
		existing := manager.GetTask(id)
		if existing != nil && !workerTaskManagerIsNil(existing) {
			return existing, nil
		}
	}

	if manager.repo == nil {
		return nil, workerTaskManagerTodo(
			"wire process/services/database.IConversationRepository before calling GetOrBuildTask(%q)",
			id,
		)
	}

	conversation, err := manager.repo.GetConversation(id)
	if err != nil {
		return nil, err
	}

	if workerTaskManagerIsNil(conversation) {
		return nil, fmt.Errorf("Conversation not found: %s", id)
	}

	return manager.buildAndCache(id, conversation, options)
}

func (manager *WorkerTaskManager) buildAndCache(
	id string,
	conversation commonconfig.TChatConversation,
	options *BuildConversationOptions,
) (IAgentManager, error) {
	if manager == nil {
		return nil, nil
	}

	if manager.factory == nil {
		return nil, workerTaskManagerTodo(
			"wire process/task.IAgentFactory before building conversation %q",
			id,
		)
	}

	task, err := manager.factory.Create(conversation, options)
	if err != nil {
		return nil, err
	}

	if task == nil || workerTaskManagerIsNil(task) {
		return nil, workerTaskManagerTodo(
			"agent factory returned nil task for conversation %q",
			id,
		)
	}

	manager.addTaskWithType(id, task, agentFactoryConversationType(conversation))

	return task, nil
}

// AddTask mirrors WorkerTaskManager.addTask().
func (manager *WorkerTaskManager) AddTask(id string, task IAgentManager) {
	if manager == nil {
		return
	}

	manager.addTaskWithType(id, task, workerTaskManagerTaskType(task))
}

func (manager *WorkerTaskManager) addTaskWithType(id string, task IAgentManager, agentType AgentType) {
	manager.mu.Lock()
	defer manager.mu.Unlock()

	for index, item := range manager.taskList {
		if item.ID != id {
			continue
		}

		manager.taskList[index].Task = task
		if agentType != "" {
			manager.taskList[index].AgentType = agentType
		}
		return
	}

	manager.taskList = append(manager.taskList, workerTaskManagerTaskItem{
		ID:        id,
		Task:      task,
		AgentType: agentType,
	})
}

// Kill mirrors WorkerTaskManager.kill().
func (manager *WorkerTaskManager) Kill(id string, reason ...AgentKillReason) {
	if manager == nil {
		return
	}

	task, found := manager.findTask(id)
	if !found {
		return
	}

	if ok := workerTaskManagerKillTask(task, reason...); !ok {
		log.Printf("[WorkerTaskManager] TODO(refactor-go): unsupported task kill signature for conversation %q (%T)", id, task)
	}

	manager.removeTask(id)
}

// Clear mirrors WorkerTaskManager.clear().
func (manager *WorkerTaskManager) Clear() {
	if manager == nil {
		return
	}

	manager.stopIdleCheckLoop()

	tasks := manager.snapshotTasks()

	manager.mu.Lock()
	manager.taskList = nil
	manager.mu.Unlock()

	for _, item := range tasks {
		if ok := workerTaskManagerKillTask(item.Task); !ok {
			log.Printf("[WorkerTaskManager] TODO(refactor-go): unsupported task kill signature during clear for conversation %q (%T)", item.ID, item.Task)
		}
	}
}

// ListTasks mirrors WorkerTaskManager.listTasks().
func (manager *WorkerTaskManager) ListTasks() []WorkerTaskListItem {
	if manager == nil {
		return nil
	}

	items := manager.snapshotTasks()
	result := make([]WorkerTaskListItem, 0, len(items))

	for _, item := range items {
		agentType := item.AgentType
		if agentType == "" {
			agentType = workerTaskManagerTaskType(item.Task)
		}

		result = append(result, WorkerTaskListItem{
			ID:   item.ID,
			Type: agentType,
		})
	}

	return result
}

func (manager *WorkerTaskManager) findTask(id string) (IAgentManager, bool) {
	manager.mu.RLock()
	defer manager.mu.RUnlock()

	for _, item := range manager.taskList {
		if item.ID == id {
			return item.Task, true
		}
	}

	return nil, false
}

func (manager *WorkerTaskManager) removeTask(id string) {
	manager.mu.Lock()
	defer manager.mu.Unlock()

	for index, item := range manager.taskList {
		if item.ID != id {
			continue
		}

		manager.taskList = append(manager.taskList[:index], manager.taskList[index+1:]...)
		return
	}
}

func (manager *WorkerTaskManager) snapshotTasks() []workerTaskManagerTaskItem {
	manager.mu.RLock()
	defer manager.mu.RUnlock()

	items := make([]workerTaskManagerTaskItem, len(manager.taskList))
	copy(items, manager.taskList)
	return items
}

func (manager *WorkerTaskManager) stopIdleCheckLoop() {
	manager.mu.Lock()
	stop := manager.idleCheckStop
	done := manager.idleCheckDone
	ticker := manager.idleCheckTicker
	manager.idleCheckStop = nil
	manager.idleCheckDone = nil
	manager.idleCheckTicker = nil
	manager.mu.Unlock()

	if ticker != nil {
		ticker.Stop()
	}

	if stop != nil {
		close(stop)
	}

	if done != nil {
		<-done
	}
}

func optionsSkipCache(options *BuildConversationOptions) *bool {
	if options == nil {
		return nil
	}

	return options.SkipCache
}

func workerTaskManagerTaskType(task any) AgentType {
	if task == nil || workerTaskManagerIsNil(task) {
		return ""
	}

	switch typed := task.(type) {
	case interface{ Type() AgentType }:
		return typed.Type()
	case interface{ GetType() AgentType }:
		return typed.GetType()
	}

	value := reflect.ValueOf(task)
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}

	if !value.IsValid() || value.Kind() != reflect.Struct {
		return ""
	}

	field := value.FieldByName("Type")
	if !field.IsValid() {
		return ""
	}

	if agentType, ok := workerTaskManagerConvertAgentType(field); ok {
		return agentType
	}

	return ""
}

func workerTaskManagerTaskLastActivityAt(task any) (int64, bool) {
	if task == nil || workerTaskManagerIsNil(task) {
		return 0, false
	}

	switch typed := task.(type) {
	case interface{ LastActivityAt() int64 }:
		return typed.LastActivityAt(), true
	}

	value := reflect.ValueOf(task)
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return 0, false
		}
		value = value.Elem()
	}

	if !value.IsValid() || value.Kind() != reflect.Struct {
		return 0, false
	}

	field := value.FieldByName("LastActivityAt")
	if !field.IsValid() {
		return 0, false
	}

	switch field.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return field.Int(), true
	}

	return 0, false
}

func workerTaskManagerKillTask(task any, reason ...AgentKillReason) bool {
	if task == nil || workerTaskManagerIsNil(task) {
		return false
	}

	switch typed := task.(type) {
	case interface{ Kill(...AgentKillReason) }:
		typed.Kill(reason...)
		return true
	case interface{ Kill(AgentKillReason) }:
		if len(reason) > 0 {
			typed.Kill(reason[0])
		} else {
			typed.Kill("")
		}
		return true
	case interface{ Kill() }:
		typed.Kill()
		return true
	}

	value := reflect.ValueOf(task)
	method := value.MethodByName("Kill")
	if !method.IsValid() {
		return false
	}

	methodType := method.Type()

	switch {
	case methodType.IsVariadic() && methodType.NumIn() == 1:
		if len(reason) == 0 {
			method.Call(nil)
			return true
		}

		sliceType := methodType.In(0)
		if sliceType.Kind() != reflect.Slice {
			return false
		}

		elementType := sliceType.Elem()
		argument, ok := workerTaskManagerPrepareValue(reflect.ValueOf(reason[0]), elementType)
		if !ok {
			return false
		}

		variadicArgument := reflect.MakeSlice(sliceType, 1, 1)
		variadicArgument.Index(0).Set(argument)

		method.Call([]reflect.Value{variadicArgument})
		return true
	case methodType.NumIn() == 1:
		if len(reason) == 0 {
			method.Call([]reflect.Value{reflect.Zero(methodType.In(0))})
			return true
		}

		argument, ok := workerTaskManagerPrepareValue(reflect.ValueOf(reason[0]), methodType.In(0))
		if !ok {
			return false
		}

		method.Call([]reflect.Value{argument})
		return true
	case methodType.NumIn() == 0:
		method.Call(nil)
		return true
	default:
		return false
	}
}

func workerTaskManagerConvertAgentType(value reflect.Value) (AgentType, bool) {
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return "", false
		}
		value = value.Elem()
	}

	if !value.IsValid() {
		return "", false
	}

	switch value.Kind() {
	case reflect.String:
		return AgentType(value.String()), true
	}

	if value.Type().AssignableTo(reflect.TypeOf(AgentType(""))) {
		return value.Interface().(AgentType), true
	}

	if value.Type().ConvertibleTo(reflect.TypeOf(AgentType(""))) {
		return value.Convert(reflect.TypeOf(AgentType(""))).Interface().(AgentType), true
	}

	return "", false
}

func workerTaskManagerPrepareValue(value reflect.Value, targetType reflect.Type) (reflect.Value, bool) {
	if !value.IsValid() {
		return reflect.Zero(targetType), true
	}

	if value.Type().AssignableTo(targetType) {
		return value, true
	}

	if value.Type().ConvertibleTo(targetType) {
		return value.Convert(targetType), true
	}

	return reflect.Value{}, false
}

func workerTaskManagerBoolValue(value *bool) bool {
	return value != nil && *value
}

func workerTaskManagerIsNil(value any) bool {
	if value == nil {
		return true
	}

	reflectValue := reflect.ValueOf(value)
	switch reflectValue.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func:
		return reflectValue.IsNil()
	default:
		return false
	}
}

func workerTaskManagerTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}

type taskCronBusyGuard interface {
	IsProcessing(conversationID string) bool
	SetProcessing(conversationID string, busy bool)
}

type noopTaskCronBusyGuard struct{}

func (noopTaskCronBusyGuard) IsProcessing(string) bool {
	return false
}

func (noopTaskCronBusyGuard) SetProcessing(string, bool) {}

var (
	taskCronBusyGuardMu  sync.RWMutex
	taskCronBusyGuardRef taskCronBusyGuard = noopTaskCronBusyGuard{}
)

func RegisterTaskCronBusyGuard(guard taskCronBusyGuard) {
	taskCronBusyGuardMu.Lock()
	if guard == nil {
		taskCronBusyGuardRef = noopTaskCronBusyGuard{}
	} else {
		taskCronBusyGuardRef = guard
	}
	taskCronBusyGuardMu.Unlock()
}

func taskCronBusyGuardIsProcessing(conversationID string) bool {
	taskCronBusyGuardMu.RLock()
	guard := taskCronBusyGuardRef
	taskCronBusyGuardMu.RUnlock()

	if guard == nil {
		return false
	}

	return guard.IsProcessing(conversationID)
}

func taskCronBusyGuardSetProcessing(conversationID string, busy bool) {
	taskCronBusyGuardMu.RLock()
	guard := taskCronBusyGuardRef
	taskCronBusyGuardMu.RUnlock()

	if guard == nil {
		return
	}

	guard.SetProcessing(conversationID, busy)
}

func taskEmitChannelAgentMessage(_ string, _ any) {
	// Channel event bus wiring stays outside the minimal standalone runtime.
}
