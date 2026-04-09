/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package cron

// ICronRepository mirrors src/process/services/cron/ICronRepository.ts.
//
// Partial<CronJob> is represented by CronJobPatch in the Go migration, and
// Promise<T | null> is represented by (*T, error) with nil meaning null.
type ICronRepository interface {
	Insert(job CronJob) error
	Update(jobID string, updates CronJobPatch) error
	Delete(jobID string) error
	GetByID(jobID string) (*CronJob, error)
	ListAll() ([]CronJob, error)
	ListEnabled() ([]CronJob, error)
	ListByConversation(conversationID string) ([]CronJob, error)
	DeleteByConversation(conversationID string) (int64, error)
}
