/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package cron

import (
	"fmt"

	processTask "ditto-golang/src/process/task"
)

/**
 * Singleton CronService wired with the same dependency graph as
 * src/process/services/cron/cronServiceSingleton.ts.
 *
 * TODO(refactor-go): Wire the remaining direct dependencies once their Go
 * mirrors are implemented:
 * - process/services/database/SqliteConversationRepository
 * - process/services/cron/SqliteCronRepository
 * - process/services/cron/WorkerTaskManagerJobExecutor
 *
 * This file keeps those dependencies as explicit TODO call sites and does not
 * locally shim their missing runtime behavior.
 */
var (
	// CronServiceSingleton mirrors the exported TS singleton `cronService`.
	CronServiceSingleton *CronService

	// CronServiceSingletonInitError preserves singleton init failure when a
	// direct dependency is still unmigrated.
	CronServiceSingletonInitError error
)

func init() {
	CronServiceSingleton, CronServiceSingletonInitError = newCronServiceSingleton()
}

func newCronServiceSingleton() (*CronService, error) {
	conversationRepo, err := newCronServiceSingletonConversationRepository()
	if err != nil {
		return nil, err
	}

	cronRepo, err := newCronServiceSingletonCronRepository()
	if err != nil {
		return nil, err
	}

	jobExecutor, err := newCronServiceSingletonJobExecutor()
	if err != nil {
		return nil, err
	}

	return NewCronService(
		cronRepo,
		&IpcCronEventEmitter{},
		jobExecutor,
		conversationRepo,
	), nil
}

func newCronServiceSingletonConversationRepository() (IConversationRepository, error) {
	// TODO(refactor-go): Replace the placeholder below with the direct call:
	// repo := database.NewSqliteConversationRepository()
	// return repo, nil
	return nil, cronServiceSingletonTodo(
		"wire process/services/database.NewSqliteConversationRepository() in cronServiceSingleton",
	)
}

func newCronServiceSingletonCronRepository() (ICronRepository, error) {
	// TODO(refactor-go): Replace the placeholder below with the direct call:
	// repo := NewSqliteCronRepository()
	// return repo, nil
	return nil, cronServiceSingletonTodo(
		"wire process/services/cron.NewSqliteCronRepository() in cronServiceSingleton",
	)
}

func newCronServiceSingletonJobExecutor() (ICronJobExecutor, error) {
	if processTask.WorkerTaskManagerSingletonInitError != nil {
		return nil, fmt.Errorf(
			"TODO(refactor-go): initialize process/task/workerTaskManagerSingleton before cronServiceSingleton: %w",
			processTask.WorkerTaskManagerSingletonInitError,
		)
	}

	if processTask.WorkerTaskManagerSingleton == nil {
		return nil, cronServiceSingletonTodo(
			"process/task/workerTaskManagerSingleton returned <nil> in cronServiceSingleton",
		)
	}

	if CronBusyGuardInstance == nil {
		return nil, cronServiceSingletonTodo(
			"process/services/cron.CronBusyGuardInstance returned <nil> in cronServiceSingleton",
		)
	}

	// TODO(refactor-go): Replace the placeholder below with the direct call:
	// executor := NewWorkerTaskManagerJobExecutor(
	//   processTask.WorkerTaskManagerSingleton,
	//   CronBusyGuardInstance,
	// )
	// return executor, nil
	return nil, cronServiceSingletonTodo(
		"wire process/services/cron.NewWorkerTaskManagerJobExecutor(processTask.WorkerTaskManagerSingleton, CronBusyGuardInstance) in cronServiceSingleton",
	)
}

func cronServiceSingletonTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
