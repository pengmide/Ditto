/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

// This file mirrors src/process/task/IWorkerTaskManager.ts.
//
// TODO(refactor-go): Do not redeclare the package-level name IWorkerTaskManager
// here yet if a future implementation file introduces a temporary placeholder.
// This file currently defines the canonical contract only.
//
// TODO(refactor-go): BuildConversationOptions is still sourced from the
// temporary definition in golang/src/process/task/AgentFactory.go until that
// placeholder is migrated to its canonical file.

// WorkerTaskListItem mirrors the objects returned by
// src/process/task/IWorkerTaskManager.ts listTasks():
// Array<{ id: string; type: AgentType }>.
type WorkerTaskListItem struct {
	ID   string    `json:"id"`
	Type AgentType `json:"type"`
}

// IWorkerTaskManagerContract is the canonical Go mirror of
// src/process/task/IWorkerTaskManager.ts IWorkerTaskManager.
//
// TypeScript methods that may fail asynchronously are represented using Go
// error returns. Optional return values are represented by nil interface values.
type IWorkerTaskManagerContract interface {
	GetTask(id string) IAgentManagerContract
	GetOrBuildTask(id string, options *BuildConversationOptions) (IAgentManagerContract, error)
	AddTask(id string, task IAgentManagerContract)
	Kill(id string, reason ...AgentKillReason)
	Clear()
	ListTasks() []WorkerTaskListItem
}
