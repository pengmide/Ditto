/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package cron

// SqliteCronRepository mirrors src/process/services/cron/SqliteCronRepository.ts.
//
// It intentionally stays as a thin delegation wrapper around the package-level
// cronStore singleton and does not implement any storage behavior locally.
type SqliteCronRepository struct{}

var _ ICronRepository = (*SqliteCronRepository)(nil)

// Insert mirrors insert().
func (repository *SqliteCronRepository) Insert(job CronJob) error {
	return cronStore.Insert(job)
}

// Update mirrors update().
func (repository *SqliteCronRepository) Update(jobID string, updates CronJobPatch) error {
	return cronStore.Update(jobID, updates)
}

// Delete mirrors delete().
func (repository *SqliteCronRepository) Delete(jobID string) error {
	return cronStore.Delete(jobID)
}

// GetByID mirrors getById().
func (repository *SqliteCronRepository) GetByID(jobID string) (*CronJob, error) {
	return cronStore.GetByID(jobID)
}

// ListAll mirrors listAll().
func (repository *SqliteCronRepository) ListAll() ([]CronJob, error) {
	return cronStore.ListAll()
}

// ListEnabled mirrors listEnabled().
func (repository *SqliteCronRepository) ListEnabled() ([]CronJob, error) {
	return cronStore.ListEnabled()
}

// ListByConversation mirrors listByConversation().
func (repository *SqliteCronRepository) ListByConversation(conversationID string) ([]CronJob, error) {
	return cronStore.ListByConversation(conversationID)
}

// DeleteByConversation mirrors deleteByConversation().
func (repository *SqliteCronRepository) DeleteByConversation(conversationID string) (int64, error) {
	return cronStore.DeleteByConversation(conversationID)
}
