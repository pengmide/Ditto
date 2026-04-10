/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"fmt"
	"testing"

	"ditto-golang/src/common/adapter"
	commonchat "ditto-golang/src/common/chat"
	"ditto-golang/src/process/task"
)

type taskBridgeTestRuntime struct {
	providers map[string]func(request any) (any, error)
}

func newTaskBridgeTestRuntime() *taskBridgeTestRuntime {
	return &taskBridgeTestRuntime{
		providers: make(map[string]func(request any) (any, error)),
	}
}

func (runtime *taskBridgeTestRuntime) InvokeProvider(name string, request any) (any, error) {
	handler := runtime.providers[name]
	if handler == nil {
		return nil, fmt.Errorf("provider %s is not registered", name)
	}

	return handler(request)
}

func (runtime *taskBridgeTestRuntime) RegisterProvider(name string, handler func(request any) (any, error)) {
	runtime.providers[name] = handler
}

func (runtime *taskBridgeTestRuntime) Emit(name string, payload any) error {
	_, _ = name, payload
	return nil
}

func (runtime *taskBridgeTestRuntime) Subscribe(name string, handler func(payload any)) (adapter.EmitterUnsubscribe, error) {
	_, _ = name, handler
	return nil, nil
}

func (runtime *taskBridgeTestRuntime) Unsubscribe(name string, handler any) error {
	_, _ = name, handler
	return nil
}

type taskBridgeTestAgentManager struct {
	stopCalls int
}

func (manager *taskBridgeTestAgentManager) Type() task.AgentType      { return task.AgentTypeAcp }
func (manager *taskBridgeTestAgentManager) Status() *task.AgentStatus { return nil }
func (manager *taskBridgeTestAgentManager) Workspace() string         { return "" }
func (manager *taskBridgeTestAgentManager) ConversationID() string    { return "" }
func (manager *taskBridgeTestAgentManager) LastActivityAt() int64     { return 0 }
func (manager *taskBridgeTestAgentManager) SendMessage(any) error     { return nil }
func (manager *taskBridgeTestAgentManager) Stop() error {
	manager.stopCalls++
	return nil
}
func (manager *taskBridgeTestAgentManager) Confirm(string, string, any) {}
func (manager *taskBridgeTestAgentManager) GetConfirmations() []commonchat.IConfirmation[any] {
	return nil
}
func (manager *taskBridgeTestAgentManager) Kill(...task.AgentKillReason) {}

type taskBridgeTestWorkerTaskManager struct {
	tasks  []task.WorkerTaskListItem
	byID   map[string]*taskBridgeTestAgentManager
	getHit []string
}

func (manager *taskBridgeTestWorkerTaskManager) GetTask(id string) task.IAgentManagerContract {
	manager.getHit = append(manager.getHit, id)
	return manager.byID[id]
}

func (manager *taskBridgeTestWorkerTaskManager) GetOrBuildTask(
	id string,
	options *task.BuildConversationOptions,
) (task.IAgentManagerContract, error) {
	_, _ = id, options
	return nil, nil
}

func (manager *taskBridgeTestWorkerTaskManager) AddTask(id string, taskValue task.IAgentManagerContract) {
	_, _ = id, taskValue
}

func (manager *taskBridgeTestWorkerTaskManager) Kill(id string, reason ...task.AgentKillReason) {
	_, _ = id, reason
}

func (manager *taskBridgeTestWorkerTaskManager) Clear() {}

func (manager *taskBridgeTestWorkerTaskManager) ListTasks() []task.WorkerTaskListItem {
	return append([]task.WorkerTaskListItem(nil), manager.tasks...)
}

func TestInitTaskBridgeRegistersProviders(t *testing.T) {
	runtime := newTaskBridgeTestRuntime()
	adapter.RegisterIPCBridgeRuntime(runtime)
	t.Cleanup(func() {
		adapter.RegisterIPCBridgeRuntime(nil)
	})

	firstTask := &taskBridgeTestAgentManager{}
	secondTask := &taskBridgeTestAgentManager{}
	manager := &taskBridgeTestWorkerTaskManager{
		tasks: []task.WorkerTaskListItem{
			{ID: "task-1", Type: task.AgentTypeAcp},
			{ID: "task-2", Type: task.AgentTypeGemini},
		},
		byID: map[string]*taskBridgeTestAgentManager{
			"task-1": firstTask,
			"task-2": secondTask,
		},
	}

	InitTaskBridge(manager)

	stopResult, err := adapter.Task.StopAll.Invoke(struct{}{})
	if err != nil {
		t.Fatalf("StopAll.Invoke() error = %v", err)
	}

	if !stopResult.Success || stopResult.Count != 2 {
		t.Fatalf("StopAll.Invoke() = %+v, want success count 2", stopResult)
	}

	if firstTask.stopCalls != 1 || secondTask.stopCalls != 1 {
		t.Fatalf("expected both tasks to be stopped once, got %d and %d", firstTask.stopCalls, secondTask.stopCalls)
	}

	runningResult, err := adapter.Task.GetRunningCount.Invoke(struct{}{})
	if err != nil {
		t.Fatalf("GetRunningCount.Invoke() error = %v", err)
	}

	if !runningResult.Success || runningResult.Count != 2 {
		t.Fatalf("GetRunningCount.Invoke() = %+v, want success count 2", runningResult)
	}
}
