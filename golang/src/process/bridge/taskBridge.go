/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"log"

	"ditto-golang/src/common/adapter"
	"ditto-golang/src/process/task"
	processutils "ditto-golang/src/process/utils"
)

var _ = adapter.Task

type taskBridgeCountResponse struct {
	Success bool `json:"success"`
	Count   int  `json:"count"`
}

func init() {
	processutils.RegisterInitBridgeStandaloneTaskBridge(func(workerTaskManager any) {
		typed, ok := workerTaskManager.(task.IWorkerTaskManagerContract)
		if !ok || typed == nil {
			return
		}

		InitTaskBridge(typed)
	})
}

// InitTaskBridge mirrors src/process/bridge/taskBridge.ts.
func InitTaskBridge(workerTaskManager task.IWorkerTaskManagerContract) {
	if workerTaskManager == nil {
		return
	}

	adapter.Task.StopAll.Provider(func(_ struct{}) (adapter.TaskCountResponse, error) {
		response := taskBridgeStopAll(workerTaskManager)
		return adapter.TaskCountResponse(response), nil
	})

	adapter.Task.GetRunningCount.Provider(func(_ struct{}) (adapter.TaskCountResponse, error) {
		response := taskBridgeGetRunningCount(workerTaskManager)
		return adapter.TaskCountResponse(response), nil
	})
}

func taskBridgeStopAll(workerTaskManager task.IWorkerTaskManagerContract) (response taskBridgeCountResponse) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("Failed to stop all tasks: %v", recovered)
			response = taskBridgeCountResponse{
				Success: false,
				Count:   0,
			}
		}
	}()

	tasks := workerTaskManager.ListTasks()
	for _, taskInfo := range tasks {
		taskValue := workerTaskManager.GetTask(taskInfo.ID)
		if taskValue == nil {
			continue
		}

		_ = taskValue.Stop()
	}

	return taskBridgeCountResponse{
		Success: true,
		Count:   len(tasks),
	}
}

func taskBridgeGetRunningCount(workerTaskManager task.IWorkerTaskManagerContract) (response taskBridgeCountResponse) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("Failed to get running task count: %v", recovered)
			response = taskBridgeCountResponse{
				Success: false,
				Count:   0,
			}
		}
	}()

	tasks := workerTaskManager.ListTasks()
	return taskBridgeCountResponse{
		Success: true,
		Count:   len(tasks),
	}
}
