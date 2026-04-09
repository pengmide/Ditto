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
)

var _ = adapter.Task

type taskBridgeCountResponse struct {
	Success bool `json:"success"`
	Count   int  `json:"count"`
}

// InitTaskBridge mirrors src/process/bridge/taskBridge.ts.
//
// TODO(refactor-go): Register adapter.Task.StopAll.Provider and
// adapter.Task.GetRunningCount.Provider once common/adapter/ipcBridge.go
// exports iTaskCountResponse, or an equivalent public response type. This file
// intentionally keeps only the direct dependency edges and handler bodies,
// without adding local shims for the missing adapter type.
func InitTaskBridge(workerTaskManager task.IWorkerTaskManagerContract) {
	_ = workerTaskManager

	// TODO(refactor-go): Register adapter.Task.StopAll.Provider with
	// taskBridgeStopAll once common/adapter/ipcBridge.go exports
	// iTaskCountResponse, or an equivalent public response type.

	// TODO(refactor-go): Register adapter.Task.GetRunningCount.Provider with
	// taskBridgeGetRunningCount once common/adapter/ipcBridge.go exports
	// iTaskCountResponse, or an equivalent public response type.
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
