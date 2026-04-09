/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package cron

import (
	"ditto-golang/src/common/adapter"
)

var _ ICronEventEmitter = (*IpcCronEventEmitter)(nil)

// IpcCronEventEmitter mirrors src/process/services/cron/IpcCronEventEmitter.ts.
type IpcCronEventEmitter struct{}

func (emitter *IpcCronEventEmitter) EmitJobCreated(job CronJob) {
	_ = adapter.Cron.OnJobCreated.Emit(ipcCronToAdapterJob(job))
}

func (emitter *IpcCronEventEmitter) EmitJobUpdated(job CronJob) {
	_ = adapter.Cron.OnJobUpdated.Emit(ipcCronToAdapterJob(job))
}

func (emitter *IpcCronEventEmitter) EmitJobExecuted(jobID string, status CronJobStatus, errorText *string) {
	// TODO(refactor-go): Call adapter.Cron.OnJobExecuted.Emit directly once
	// adapter exports the cron executed event payload type.
	_ = jobID
	_ = status
	_ = errorText
}

func (emitter *IpcCronEventEmitter) EmitJobRemoved(jobID string) {
	// TODO(refactor-go): Call adapter.Cron.OnJobRemoved.Emit directly once
	// adapter exports the cron removed event payload type.
	_ = jobID
}

func (emitter *IpcCronEventEmitter) ShowNotification(params CronNotificationParams) error {
	_, err := adapter.Notification.Show.Invoke(adapter.INotificationOptions{
		Title:          params.Title,
		Body:           params.Body,
		ConversationID: ipcCronStringPointer(params.ConversationID),
	})
	return err
}

func ipcCronToAdapterJob(job CronJob) adapter.ICronJob {
	return adapter.ICronJob{
		ID:       job.ID,
		Name:     job.Name,
		Enabled:  job.Enabled,
		Schedule: ipcCronToAdapterSchedule(job.Schedule),
		Target:   ipcCronToAdapterTarget(job.Target),
		Metadata: ipcCronToAdapterMetadata(job.Metadata),
		State:    ipcCronToAdapterState(job.State),
	}
}

func ipcCronToAdapterSchedule(schedule CronSchedule) adapter.ICronSchedule {
	converted := adapter.ICronSchedule{
		Kind:        adapter.ICronScheduleKind(schedule.Kind),
		Description: schedule.Description,
	}

	switch schedule.Kind {
	case CronScheduleKindAt:
		converted.AtMS = ipcCronInt64Pointer(schedule.AtMs)
	case CronScheduleKindEvery:
		converted.EveryMS = ipcCronInt64Pointer(schedule.EveryMs)
	case CronScheduleKindCron:
		if schedule.Expr != "" {
			converted.Expr = ipcCronStringPointer(schedule.Expr)
		}
		converted.TZ = ipcCronCloneStringPtr(schedule.TZ)
	}

	return converted
}

func ipcCronToAdapterTarget(target CronJobTarget) adapter.ICronJobTarget {
	return adapter.ICronJobTarget{
		Payload: adapter.ICronJobPayload{
			Kind: target.Payload.Kind,
			Text: target.Payload.Text,
		},
		ExecutionMode: ipcCronToAdapterExecutionMode(target.ExecutionMode),
	}
}

func ipcCronToAdapterExecutionMode(mode CronExecutionMode) *adapter.ICronJobExecutionMode {
	if mode == "" {
		return nil
	}

	converted := adapter.ICronJobExecutionMode(mode)
	return &converted
}

func ipcCronToAdapterMetadata(metadata CronJobMetadata) adapter.ICronJobMetadata {
	return adapter.ICronJobMetadata{
		ConversationID:    metadata.ConversationID,
		ConversationTitle: ipcCronCloneStringPtr(metadata.ConversationTitle),
		AgentType:         adapter.AcpBackendAll(metadata.AgentType),
		CreatedBy:         adapter.ICronCreatedBy(metadata.CreatedBy),
		CreatedAt:         metadata.CreatedAt,
		UpdatedAt:         metadata.UpdatedAt,
		AgentConfig:       ipcCronToAdapterAgentConfig(metadata.AgentConfig),
	}
}

func ipcCronToAdapterAgentConfig(config *CronAgentConfig) *adapter.ICronAgentConfig {
	if config == nil {
		return nil
	}

	return &adapter.ICronAgentConfig{
		Backend:         adapter.AcpBackendAll(config.Backend),
		Name:            config.Name,
		CLIPath:         ipcCronCloneStringPtr(config.CLIPath),
		IsPreset:        ipcCronCloneBoolPtr(config.IsPreset),
		CustomAgentID:   ipcCronCloneStringPtr(config.CustomAgentID),
		PresetAgentType: ipcCronCloneStringPtr(config.PresetAgentType),
	}
}

func ipcCronToAdapterState(state CronJobState) adapter.ICronJobState {
	return adapter.ICronJobState{
		NextRunAtMS: ipcCronCloneInt64Ptr(state.NextRunAtMs),
		LastRunAtMS: ipcCronCloneInt64Ptr(state.LastRunAtMs),
		LastStatus:  ipcCronToAdapterRunStatus(state.LastStatus),
		LastError:   ipcCronCloneStringPtr(state.LastError),
		RunCount:    int(state.RunCount),
		RetryCount:  int(state.RetryCount),
		MaxRetries:  int(state.MaxRetries),
	}
}

func ipcCronToAdapterRunStatus(status *CronJobStatus) *adapter.ICronJobRunStatus {
	if status == nil {
		return nil
	}

	converted := adapter.ICronJobRunStatus(*status)
	return &converted
}

func ipcCronStringPointer(value string) *string {
	copied := value
	return &copied
}

func ipcCronInt64Pointer(value int64) *int64 {
	copied := value
	return &copied
}

func ipcCronCloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	return ipcCronStringPointer(*value)
}

func ipcCronCloneBoolPtr(value *bool) *bool {
	if value == nil {
		return nil
	}

	copied := *value
	return &copied
}

func ipcCronCloneInt64Ptr(value *int64) *int64 {
	if value == nil {
		return nil
	}

	return ipcCronInt64Pointer(*value)
}
