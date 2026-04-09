/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import "ditto-golang/src/common/adapter"

var _ = adapter.Cron

// InitCronBridge mirrors src/process/bridge/cronBridge.ts.
//
// TODO(refactor-go): Register the cron IPC providers once:
//   - process/services/cron/cronServiceSingleton.go exports CronServiceSingleton
//     with ListJobs, ListJobsByConversation, GetJob, AddJob, UpdateJob,
//     RemoveJob, and RunNow.
//   - process/services/cron/cronSkillFile.go exports WriteRawCronSkillFile and
//     HasCronSkillFile.
//   - common/adapter/ipcBridge.go exports the file-local cron payload types used
//     by adapter.Cron.UpdateJob, adapter.Cron.RunNow, and adapter.Cron.SaveSkill.
//
// This file intentionally keeps only the direct bridge dependency mapping from
// src/process/bridge/cronBridge.ts, without adding local shims.
func InitCronBridge() {
	// Query handlers

	// TODO(refactor-go): Register adapter.Cron.ListJobs.Provider with:
	// func(_ struct{}) ([]adapter.ICronJob, error) {
	//   return cron.CronServiceSingleton.ListJobs()
	// }

	// TODO(refactor-go): Register adapter.Cron.ListJobsByConversation.Provider
	// with:
	// func(request struct {
	//   ConversationID string `json:"conversationId"`
	// }) ([]adapter.ICronJob, error) {
	//   return cron.CronServiceSingleton.ListJobsByConversation(
	//     request.ConversationID,
	//   )
	// }

	// TODO(refactor-go): Register adapter.Cron.GetJob.Provider with:
	// func(request struct {
	//   JobID string `json:"jobId"`
	// }) (*adapter.ICronJob, error) {
	//   return cron.CronServiceSingleton.GetJob(request.JobID)
	// }

	// CRUD handlers

	// TODO(refactor-go): Register adapter.Cron.AddJob.Provider with:
	// func(params adapter.ICreateCronJobParams) (adapter.ICronJob, error) {
	//   return cron.CronServiceSingleton.AddJob(params)
	// }

	// TODO(refactor-go): Register adapter.Cron.UpdateJob.Provider once
	// common/adapter/ipcBridge.go exports the request payload type currently
	// modeled as iCronUpdateJobRequest. The intended handler is:
	// func(request <exported-update-job-request-type>) (adapter.ICronJob, error) {
	//   return cron.CronServiceSingleton.UpdateJob(request.JobID, request.Updates)
	// }

	// TODO(refactor-go): Register adapter.Cron.RemoveJob.Provider with:
	// func(request struct {
	//   JobID string `json:"jobId"`
	// }) (struct{}, error) {
	//   return struct{}{}, cron.CronServiceSingleton.RemoveJob(request.JobID)
	// }

	// TODO(refactor-go): Register adapter.Cron.RunNow.Provider once
	// common/adapter/ipcBridge.go exports the response payload type currently
	// modeled as iCronRunNowResponse. The intended handler is:
	// func(request struct {
	//   JobID string `json:"jobId"`
	// }) (<exported-run-now-response-type>, error) {
	//   conversationID, err := cron.CronServiceSingleton.RunNow(request.JobID)
	//   if err != nil {
	//     return <zero-response>, err
	//   }
	//   return <response>{ConversationID: conversationID}, nil
	// }
	//
	// This mirrors the TS behavior exactly: create the conversation if needed,
	// return immediately, and let message sending continue in the background.

	// Skill management

	// TODO(refactor-go): Register adapter.Cron.SaveSkill.Provider once
	// common/adapter/ipcBridge.go exports the request payload type currently
	// modeled as iCronSaveSkillRequest. The intended handler is:
	// func(request <exported-save-skill-request-type>) (struct{}, error) {
	//   return struct{}{}, cron.WriteRawCronSkillFile(
	//     request.JobID,
	//     request.Content,
	//   )
	// }

	// TODO(refactor-go): Register adapter.Cron.HasSkill.Provider with:
	// func(request struct {
	//   JobID string `json:"jobId"`
	// }) (bool, error) {
	//   return cron.HasCronSkillFile(request.JobID)
	// }
}
