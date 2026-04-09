/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package cron

import (
	"fmt"
	"log"
	"sync"
	"time"
)

const (
	cronRetryDelay              = 30 * time.Second
	cronDefaultMaxRetries int64 = 3
)

// TODO(refactor-go): Replace these external capability boundaries with the
// concrete implementations once the surrounding Go files are migrated.
var (
	cronDeleteCronSkillFile = func(_jobID string) error {
		return nil
	}
	cronUUIDCounter int64
	cronAddMessage  = func(_conversationID string, _message CronMessage) {}
	cronI18nReady   = func() error { return nil }
	cronI18nT       = func(key string, params map[string]any) string {
		switch key {
		case "cron:error.alreadyExists":
			return fmt.Sprintf("Cron job already exists: %v (%v)", params["name"], params["id"])
		case "cron:error.scheduledTimePassed":
			return "Scheduled time has already passed"
		case "cron:error.conversationBusy":
			return fmt.Sprintf("Conversation is busy after %v retries", params["count"])
		case "cron:notification.scheduledTaskComplete":
			return fmt.Sprintf("Scheduled task complete: %v", params["title"])
		case "cron:notification.taskDone":
			return "Task completed"
		case "cron:error.missedJob":
			return fmt.Sprintf("Missed scheduled job %v at %v", params["name"], params["time"])
		default:
			return key
		}
	}
	cronProcessConfigGetBool = func(_key string) (bool, error) {
		return false, nil
	}
	cronPowerPreventSleep = func() (int, error) {
		return 1, nil
	}
	cronPowerAllowSleep = func(_id int) error {
		return nil
	}
	cronEmitConversationListChanged = func(_conversationID string, _action string, _source string) {}
	cronEmitConversationResponse    = func(_message map[string]any) {}
)

// CreateCronJobParams mirrors the TypeScript create-job parameters.
type CreateCronJobParams struct {
	Name              string
	Description       *string
	Schedule          CronSchedule
	Prompt            *string
	Message           *string
	ConversationID    string
	ConversationTitle *string
	AgentType         string
	CreatedBy         CronCreatedBy
	ExecutionMode     *CronExecutionMode
	AgentConfig       *CronAgentConfig
}

// CronScheduleKind identifies the schedule variant.
type CronScheduleKind string

const (
	CronScheduleKindAt    CronScheduleKind = "at"
	CronScheduleKindEvery CronScheduleKind = "every"
	CronScheduleKindCron  CronScheduleKind = "cron"
)

// CronExecutionMode mirrors the cron execution mode values.
type CronExecutionMode string

const (
	CronExecutionModeExisting        CronExecutionMode = "existing"
	CronExecutionModeNewConversation CronExecutionMode = "new_conversation"
)

// CronCreatedBy mirrors the creator source values.
type CronCreatedBy string

const (
	CronCreatedByUser  CronCreatedBy = "user"
	CronCreatedByAgent CronCreatedBy = "agent"
)

// CronJobStatus mirrors the last execution status values.
type CronJobStatus string

const (
	CronJobStatusOK      CronJobStatus = "ok"
	CronJobStatusError   CronJobStatus = "error"
	CronJobStatusSkipped CronJobStatus = "skipped"
	CronJobStatusMissed  CronJobStatus = "missed"
)

// CronSchedule mirrors the TypeScript union schedule shape.
type CronSchedule struct {
	Kind        CronScheduleKind
	AtMs        int64
	EveryMs     int64
	Expr        string
	TZ          *string
	Description string
}

// CronTargetPayload mirrors the cron target payload.
type CronTargetPayload struct {
	Kind string
	Text string
}

// CronJobTarget mirrors the cron target metadata.
type CronJobTarget struct {
	Payload       CronTargetPayload
	ExecutionMode CronExecutionMode
}

// CronAgentConfig mirrors the agent config nested in cron metadata.
type CronAgentConfig struct {
	Backend         string
	Name            string
	CLIPath         *string
	IsPreset        *bool
	CustomAgentID   *string
	PresetAgentType *string
}

// CronJobMetadata mirrors cron job metadata.
type CronJobMetadata struct {
	ConversationID    string
	ConversationTitle *string
	AgentType         string
	CreatedBy         CronCreatedBy
	CreatedAt         int64
	UpdatedAt         int64
	AgentConfig       *CronAgentConfig
}

// CronJobState mirrors persisted cron execution state.
type CronJobState struct {
	NextRunAtMs *int64
	LastRunAtMs *int64
	LastStatus  *CronJobStatus
	LastError   *string
	RunCount    int64
	RetryCount  int64
	MaxRetries  int64
}

// CronJob mirrors the persisted cron job definition.
type CronJob struct {
	ID       string
	Name     string
	Enabled  bool
	Schedule CronSchedule
	Target   CronJobTarget
	Metadata CronJobMetadata
	State    CronJobState
}

// CronJobPatch mirrors Partial<CronJob> update semantics.
type CronJobPatch struct {
	Name     *string
	Enabled  *bool
	Schedule *CronSchedule
	Target   *CronJobTarget
	Metadata *CronJobMetadata
	State    *CronJobState
}

// CronNotificationParams mirrors the emitter notification params.
type CronNotificationParams struct {
	Title          string
	Body           string
	ConversationID string
}

// CronConversation mirrors the subset of conversation fields used here.
type CronConversation struct {
	ID         string
	Name       string
	Source     *string
	ModifyTime int64
	Extra      map[string]any
}

// CronConversationPatch mirrors the subset of updatable conversation fields.
type CronConversationPatch struct {
	ModifyTime *int64
	Extra      map[string]any
}

// CronMessage mirrors the subset of persisted message fields used here.
type CronMessage struct {
	ID             string
	MsgID          string
	Type           string
	Position       string
	ConversationID string
	Content        map[string]any
	CreatedAt      int64
	Status         string
}

// ICronEventEmitter mirrors the TypeScript emitter contract used by
// CronService.
type ICronEventEmitter interface {
	EmitJobCreated(job CronJob)
	EmitJobUpdated(job CronJob)
	EmitJobExecuted(jobID string, status CronJobStatus, errorText *string)
	EmitJobRemoved(jobID string)
	ShowNotification(params CronNotificationParams) error
}

// ICronJobExecutor mirrors the TypeScript executor contract used by
// CronService.
type ICronJobExecutor interface {
	IsConversationBusy(conversationID string) bool
	ExecuteJob(job CronJob, onAcquired func(), preparedConversationID *string) (string, error)
	PrepareConversation(job CronJob) (string, error)
	OnceIdle(conversationID string, callback func() error)
	SetProcessing(conversationID string, busy bool)
}

// IConversationRepository mirrors the subset of conversation repository methods
// used by CronService.
type IConversationRepository interface {
	GetConversation(id string) (*CronConversation, error)
	UpdateConversation(id string, updates CronConversationPatch) error
	DeleteConversation(id string) error
	GetConversationsByCronJob(cronJobID string) ([]CronConversation, error)
}

type cronManagedTimer interface {
	Stop()
}

type cronTimeoutTimer struct {
	timer *time.Timer
}

func (timer *cronTimeoutTimer) Stop() {
	if timer != nil && timer.timer != nil {
		timer.timer.Stop()
	}
}

type cronIntervalTimer struct {
	ticker *time.Ticker
	done   chan struct{}
	once   sync.Once
}

func (timer *cronIntervalTimer) Stop() {
	if timer == nil {
		return
	}

	timer.once.Do(func() {
		close(timer.done)
		if timer.ticker != nil {
			timer.ticker.Stop()
		}
	})
}

type cronNoopTimer struct{}

func (timer *cronNoopTimer) Stop() {}

// CronService mirrors the TypeScript scheduling service.
type CronService struct {
	repo             ICronRepository
	emitter          ICronEventEmitter
	executor         ICronJobExecutor
	conversationRepo IConversationRepository

	mu                 sync.Mutex
	timers             map[string]cronManagedTimer
	retryTimers        map[string]*time.Timer
	retryCounts        map[string]int
	initialized        bool
	powerSaveBlockerID *int
}

// NewCronService creates a new cron service instance.
func NewCronService(
	repo ICronRepository,
	emitter ICronEventEmitter,
	executor ICronJobExecutor,
	conversationRepo IConversationRepository,
) *CronService {
	return &CronService{
		repo:             repo,
		emitter:          emitter,
		executor:         executor,
		conversationRepo: conversationRepo,
		timers:           make(map[string]cronManagedTimer),
		retryTimers:      make(map[string]*time.Timer),
		retryCounts:      make(map[string]int),
	}
}

// Init initializes the cron service by loading enabled jobs and starting their
// timers.
func (service *CronService) Init() error {
	service.mu.Lock()
	if service.initialized {
		service.mu.Unlock()
		return nil
	}
	service.mu.Unlock()

	if err := service.cleanupOrphanJobs(); err != nil {
		log.Printf("[CronService] Failed to cleanup orphan jobs: %v", err)
	}
	if err := service.backfillCronJobIDOnConversations(); err != nil {
		log.Printf("[CronService] Failed to backfill cron job data: %v", err)
	}

	jobs, err := service.repo.ListEnabled()
	if err != nil {
		log.Printf("[CronService] Initialization failed: %v", err)
		return err
	}

	for _, job := range jobs {
		jobCopy := job
		if err := service.startTimer(&jobCopy); err != nil {
			log.Printf("[CronService] Failed to start timer for %s: %v", job.ID, err)
		}
	}

	service.mu.Lock()
	service.initialized = true
	service.mu.Unlock()

	if err := service.updatePowerBlocker(); err != nil {
		log.Printf("[CronService] Failed to update power blocker: %v", err)
	}

	return nil
}

func (service *CronService) cleanupOrphanJobs() error {
	allJobs, err := service.repo.ListAll()
	if err != nil {
		return err
	}

	for _, job := range allJobs {
		if cronExecutionMode(job.Target.ExecutionMode) == CronExecutionModeNewConversation || job.Metadata.ConversationID == "" {
			continue
		}

		conversation, getErr := service.conversationRepo.GetConversation(job.Metadata.ConversationID)
		if getErr != nil {
			log.Printf("[CronService] Failed to inspect conversation %s: %v", job.Metadata.ConversationID, getErr)
			continue
		}
		if conversation != nil {
			continue
		}

		childConversations, childErr := service.conversationRepo.GetConversationsByCronJob(job.ID)
		if childErr == nil && len(childConversations) > 0 {
			log.Printf(
				`[CronService] Skipping orphan cleanup for "%s" (%s): has %d child conversations`,
				job.Name,
				job.ID,
				len(childConversations),
			)
			continue
		}

		log.Printf(
			`[CronService] Removing orphan job "%s" (%s): conversation %s not found`,
			job.Name,
			job.ID,
			job.Metadata.ConversationID,
		)
		service.stopTimer(job.ID)
		if deleteErr := service.repo.Delete(job.ID); deleteErr != nil {
			log.Printf("[CronService] Failed to delete orphan job %s: %v", job.ID, deleteErr)
			continue
		}
		if err := cronDeleteCronSkillFile(job.ID); err != nil {
			log.Printf("[CronService] Failed to delete SKILL.md: %v", err)
		}
		service.emitter.EmitJobRemoved(job.ID)
	}

	return nil
}

func (service *CronService) backfillCronJobIDOnConversations() error {
	allJobs, err := service.repo.ListAll()
	if err != nil {
		return err
	}

	for _, job := range allJobs {
		if cronExecutionMode(job.Target.ExecutionMode) == CronExecutionModeNewConversation || job.Metadata.ConversationID == "" {
			continue
		}

		conv, convErr := service.conversationRepo.GetConversation(job.Metadata.ConversationID)
		if convErr != nil || conv == nil {
			continue
		}

		extra := cloneMap(conv.Extra)
		if extra["cronJobId"] != job.ID {
			extra["cronJobId"] = job.ID
			if err := service.conversationRepo.UpdateConversation(job.Metadata.ConversationID, CronConversationPatch{
				Extra: extra,
			}); err != nil {
				log.Printf("[CronService] Failed to backfill cronJobId on conversation: %v", err)
			}
		}

		needsAgentConfig := job.Metadata.AgentConfig == nil
		needsTitle := job.Metadata.ConversationTitle == nil && conv.Name != ""
		if !needsAgentConfig && !needsTitle {
			continue
		}

		newMetadata := cloneCronJobMetadata(job.Metadata)
		if needsAgentConfig {
			if agentConfig := service.buildAgentConfigFromConversation(*conv, job); agentConfig != nil {
				newMetadata.AgentConfig = agentConfig
			}
		}
		if needsTitle {
			title := conv.Name
			newMetadata.ConversationTitle = &title
		}

		if err := service.repo.Update(job.ID, CronJobPatch{Metadata: &newMetadata}); err != nil {
			log.Printf("[CronService] Failed to backfill job metadata: %v", err)
		}
	}

	return nil
}

func (service *CronService) buildAgentConfigFromConversation(conv CronConversation, job CronJob) *CronAgentConfig {
	extra := conv.Extra
	if extra == nil {
		extra = map[string]any{}
	}

	backend := stringFromAny(extra["backend"])
	if backend == "" {
		backend = job.Metadata.AgentType
	}
	if backend == "" {
		return nil
	}

	name := stringFromAny(extra["agentName"])
	if name == "" {
		name = job.Name
	}

	isPreset := boolPtrFromAny(extra["presetAssistantId"] != nil)
	customAgentID := firstNonEmptyPtr(
		stringPtrFromAny(extra["presetAssistantId"]),
		stringPtrFromAny(extra["customAgentId"]),
	)

	return &CronAgentConfig{
		Backend:       backend,
		Name:          name,
		CLIPath:       stringPtrFromAny(extra["cliPath"]),
		IsPreset:      isPreset,
		CustomAgentID: customAgentID,
	}
}

// AddJob adds a new cron job and starts its timer.
func (service *CronService) AddJob(params CreateCronJobParams) (*CronJob, error) {
	if cronExecutionMode(ptrValue(params.ExecutionMode, CronExecutionModeExisting)) != CronExecutionModeNewConversation &&
		params.ConversationID != "" {
		existingJobs, err := service.repo.ListByConversation(params.ConversationID)
		if err != nil {
			return nil, err
		}
		if len(existingJobs) > 0 {
			existingJob := existingJobs[0]
			return nil, fmt.Errorf(
				"%s",
				cronI18nT("cron:error.alreadyExists", map[string]any{
					"name": existingJob.Name,
					"id":   existingJob.ID,
				}),
			)
		}
	}

	now := time.Now().UnixMilli()
	jobID := "cron_" + cronUUID()
	messageText := firstNonEmptyString(ptrDeref(params.Prompt), ptrDeref(params.Message))
	conversationTitle := cloneStringPtr(params.ConversationTitle)

	job := &CronJob{
		ID:      jobID,
		Name:    params.Name,
		Enabled: true,
		Schedule: CronSchedule{
			Kind:        params.Schedule.Kind,
			AtMs:        params.Schedule.AtMs,
			EveryMs:     params.Schedule.EveryMs,
			Expr:        params.Schedule.Expr,
			TZ:          cloneStringPtr(params.Schedule.TZ),
			Description: params.Schedule.Description,
		},
		Target: CronJobTarget{
			Payload: CronTargetPayload{
				Kind: "message",
				Text: messageText,
			},
			ExecutionMode: cronExecutionMode(ptrValue(params.ExecutionMode, CronExecutionModeExisting)),
		},
		Metadata: CronJobMetadata{
			ConversationID:    params.ConversationID,
			ConversationTitle: conversationTitle,
			AgentType:         params.AgentType,
			CreatedBy:         params.CreatedBy,
			CreatedAt:         now,
			UpdatedAt:         now,
			AgentConfig:       cloneCronAgentConfig(params.AgentConfig),
		},
		State: CronJobState{
			RunCount:   0,
			RetryCount: 0,
			MaxRetries: cronDefaultMaxRetries,
		},
	}

	service.updateNextRunTime(job)

	if err := service.repo.Insert(*job); err != nil {
		return nil, err
	}

	if job.Target.ExecutionMode != CronExecutionModeNewConversation && params.ConversationID != "" {
		if conv, err := service.conversationRepo.GetConversation(params.ConversationID); err == nil && conv != nil {
			extra := cloneMap(conv.Extra)
			extra["cronJobId"] = jobID
			modifyTime := now
			if err := service.conversationRepo.UpdateConversation(params.ConversationID, CronConversationPatch{
				ModifyTime: &modifyTime,
				Extra:      extra,
			}); err != nil {
				log.Printf("[CronService] Failed to update conversation with cronJobId: %v", err)
			}
		}
	}

	if err := service.startTimer(job); err != nil {
		return nil, err
	}
	if err := service.updatePowerBlocker(); err != nil {
		log.Printf("[CronService] Failed to update power blocker: %v", err)
	}
	service.emitter.EmitJobCreated(*job)
	return job, nil
}

// UpdateJob updates an existing cron job and refreshes its timer.
func (service *CronService) UpdateJob(jobID string, updates CronJobPatch) (*CronJob, error) {
	existing, err := service.repo.GetByID(jobID)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, fmt.Errorf("Job not found: %s", jobID)
	}

	service.stopTimer(jobID)

	if err := service.repo.Update(jobID, updates); err != nil {
		return nil, err
	}

	updated, err := service.repo.GetByID(jobID)
	if err != nil {
		return nil, err
	}
	if updated == nil {
		return nil, fmt.Errorf("Job not found: %s", jobID)
	}

	if updates.Schedule != nil || (updates.Enabled != nil && *updates.Enabled && !existing.Enabled) {
		service.updateNextRunTime(updated)
		if err := service.repo.Update(jobID, CronJobPatch{State: &updated.State}); err != nil {
			return nil, err
		}
	}

	if updated.Enabled {
		if err := service.startTimer(updated); err != nil {
			return nil, err
		}
	}

	if err := service.updatePowerBlocker(); err != nil {
		log.Printf("[CronService] Failed to update power blocker: %v", err)
	}
	service.emitter.EmitJobUpdated(*updated)
	return updated, nil
}

// RemoveJob removes a cron job and cleans up associated state.
func (service *CronService) RemoveJob(jobID string) error {
	job, err := service.repo.GetByID(jobID)
	if err != nil {
		return err
	}

	service.stopTimer(jobID)

	if err := service.repo.Delete(jobID); err != nil {
		return err
	}

	if err := cronDeleteCronSkillFile(jobID); err != nil {
		log.Printf("[CronService] Failed to delete SKILL.md: %v", err)
	}

	if job != nil {
		if cronExecutionMode(job.Target.ExecutionMode) == CronExecutionModeNewConversation {
			childConversations, childErr := service.conversationRepo.GetConversationsByCronJob(jobID)
			if childErr != nil {
				log.Printf("[CronService] Failed to clean up conversations for job: %v", childErr)
			} else {
				for _, conv := range childConversations {
					if err := service.conversationRepo.DeleteConversation(conv.ID); err != nil {
						log.Printf("[CronService] Failed to delete conversation %s: %v", conv.ID, err)
						continue
					}
					cronEmitConversationListChanged(conv.ID, "deleted", ptrValue(conv.Source, "aionui"))
				}
				if len(childConversations) > 0 {
					log.Printf("[CronService] Deleted %d child conversations for job %s", len(childConversations), jobID)
				}
			}
		} else if job.Metadata.ConversationID != "" {
			conv, convErr := service.conversationRepo.GetConversation(job.Metadata.ConversationID)
			if convErr != nil {
				log.Printf("[CronService] Failed to clean up conversations for job: %v", convErr)
			} else if conv != nil {
				extra := cloneMap(conv.Extra)
				delete(extra, "cronJobId")
				if err := service.conversationRepo.UpdateConversation(job.Metadata.ConversationID, CronConversationPatch{
					Extra: extra,
				}); err != nil {
					log.Printf("[CronService] Failed to clean up conversations for job: %v", err)
				}
			}
		}
	}

	if err := service.updatePowerBlocker(); err != nil {
		log.Printf("[CronService] Failed to update power blocker: %v", err)
	}
	service.emitter.EmitJobRemoved(jobID)
	return nil
}

// TriggerJob executes a job immediately and waits for completion.
func (service *CronService) TriggerJob(jobID string) error {
	job, err := service.repo.GetByID(jobID)
	if err != nil {
		return err
	}
	if job == nil {
		return fmt.Errorf("Job not found: %s", jobID)
	}

	return service.executeJob(*job, nil)
}

// RunNow prepares the target conversation and executes the job in background.
func (service *CronService) RunNow(jobID string) (string, error) {
	job, err := service.repo.GetByID(jobID)
	if err != nil {
		return "", err
	}
	if job == nil {
		return "", fmt.Errorf("Job not found: %s", jobID)
	}

	conversationID, err := service.executor.PrepareConversation(*job)
	if err != nil {
		return "", err
	}

	go func(job CronJob, prepared string) {
		if err := service.executeJob(job, &prepared); err != nil {
			log.Printf("[CronService] RunNow execution failed for %s: %v", job.ID, err)
		}
	}(*job, conversationID)

	return conversationID, nil
}

// ListJobs lists all cron jobs.
func (service *CronService) ListJobs() ([]CronJob, error) {
	return service.repo.ListAll()
}

// ListJobsByConversation lists cron jobs by conversation.
func (service *CronService) ListJobsByConversation(conversationID string) ([]CronJob, error) {
	return service.repo.ListByConversation(conversationID)
}

// GetJob returns a single cron job by ID.
func (service *CronService) GetJob(jobID string) (*CronJob, error) {
	return service.repo.GetByID(jobID)
}

func (service *CronService) startTimer(job *CronJob) error {
	service.stopTimer(job.ID)

	switch job.Schedule.Kind {
	case CronScheduleKindCron:
		if job.Schedule.Expr == "" {
			job.State.NextRunAtMs = nil
			return nil
		}

		timer, nextRunAt, err := newCronExpressionTimer(job.Schedule, func() {
			jobCopy := cloneCronJob(*job)
			go func() {
				if err := service.executeJob(jobCopy, nil); err != nil {
					log.Printf("[CronService] Cron job %s failed: %v", jobCopy.ID, err)
				}
			}()
		})
		if err != nil {
			return err
		}
		service.setTimer(job.ID, timer)
		job.State.NextRunAtMs = timePtrToUnixMilli(nextRunAt)
		if err := service.repo.Update(job.ID, CronJobPatch{State: &job.State}); err != nil {
			return err
		}
		service.emitter.EmitJobUpdated(*job)
		return nil

	case CronScheduleKindEvery:
		interval := job.Schedule.EveryMs
		if interval <= 0 {
			job.State.NextRunAtMs = nil
			return nil
		}

		timer := newIntervalTimer(time.Duration(interval)*time.Millisecond, func() {
			jobCopy := cloneCronJob(*job)
			go func() {
				if err := service.executeJob(jobCopy, nil); err != nil {
					log.Printf("[CronService] Interval job %s failed: %v", jobCopy.ID, err)
				}
			}()
		})
		service.setTimer(job.ID, timer)

		nextRunAt := time.Now().Add(time.Duration(interval) * time.Millisecond).UnixMilli()
		job.State.NextRunAtMs = &nextRunAt
		if err := service.repo.Update(job.ID, CronJobPatch{State: &job.State}); err != nil {
			return err
		}
		service.emitter.EmitJobUpdated(*job)
		return nil

	case CronScheduleKindAt:
		delay := job.Schedule.AtMs - time.Now().UnixMilli()
		if delay > 0 {
			timer := time.AfterFunc(time.Duration(delay)*time.Millisecond, func() {
				jobCopy := cloneCronJob(*job)
				if err := service.executeJob(jobCopy, nil); err != nil {
					log.Printf("[CronService] One-time job %s failed: %v", jobCopy.ID, err)
				}
				disabled := false
				if _, err := service.UpdateJob(jobCopy.ID, CronJobPatch{Enabled: &disabled}); err != nil {
					log.Printf("[CronService] Failed to disable one-time job %s: %v", jobCopy.ID, err)
				}
			})
			service.setTimer(job.ID, &cronTimeoutTimer{timer: timer})
			nextRunAt := job.Schedule.AtMs
			job.State.NextRunAtMs = &nextRunAt
			if err := service.repo.Update(job.ID, CronJobPatch{State: &job.State}); err != nil {
				return err
			}
			service.emitter.EmitJobUpdated(*job)
			return nil
		}

		job.State.NextRunAtMs = nil
		status := CronJobStatusSkipped
		lastError := cronI18nT("cron:error.scheduledTimePassed", nil)
		job.State.LastStatus = &status
		job.State.LastError = &lastError
		job.Enabled = false
		enabled := false
		if err := service.repo.Update(job.ID, CronJobPatch{
			Enabled: &enabled,
			State:   &job.State,
		}); err != nil {
			return err
		}
		service.emitter.EmitJobUpdated(*job)
		return nil
	}

	return nil
}

func (service *CronService) stopTimer(jobID string) {
	service.mu.Lock()
	timer := service.timers[jobID]
	delete(service.timers, jobID)
	retryTimer := service.retryTimers[jobID]
	delete(service.retryTimers, jobID)
	delete(service.retryCounts, jobID)
	service.mu.Unlock()

	if timer != nil {
		timer.Stop()
	}
	if retryTimer != nil {
		retryTimer.Stop()
	}
}

func (service *CronService) executeJob(job CronJob, preparedConversationID *string) error {
	conversationID := job.Metadata.ConversationID
	if preparedConversationID != nil && *preparedConversationID != "" {
		conversationID = *preparedConversationID
	}

	if service.executor.IsConversationBusy(conversationID) {
		currentRetry := service.incrementRetry(job.ID)
		if int64(currentRetry) > cronRetryMax(job.State.MaxRetries) {
			service.clearRetry(job.ID)
			service.updateNextRunTime(&job)

			lastStatus := CronJobStatusSkipped
			lastError := cronI18nT("cron:error.conversationBusy", map[string]any{
				"count": cronRetryMax(job.State.MaxRetries),
			})
			job.State.LastStatus = &lastStatus
			job.State.LastError = &lastError

			if err := service.repo.Update(job.ID, CronJobPatch{State: &job.State}); err != nil {
				return err
			}
			updatedJob, _ := service.repo.GetByID(job.ID)
			if updatedJob != nil {
				service.emitter.EmitJobUpdated(*updatedJob)
			}
			return nil
		}

		retryTimer := time.AfterFunc(cronRetryDelay, func() {
			service.removeRetryTimer(job.ID)
			jobCopy := cloneCronJob(job)
			if err := service.executeJob(jobCopy, nil); err != nil {
				log.Printf("[CronService] Retry execution failed for %s: %v", jobCopy.ID, err)
			}
		})
		service.setRetryTimer(job.ID, retryTimer)
		return nil
	}

	lastRunAtMs := time.Now().UnixMilli()
	currentRunCount := job.State.RunCount + 1

	var (
		lastStatus CronJobStatus
		lastError  *string
	)

	newConversationID, err := service.executor.ExecuteJob(job, func() {
		service.registerCompletionNotification(job)
	}, preparedConversationID)
	if err != nil {
		lastStatus = CronJobStatusError
		errorText := err.Error()
		lastError = &errorText
		log.Printf("[CronService] Job %s failed: %v", job.ID, err)
	} else {
		service.clearRetry(job.ID)
		lastStatus = CronJobStatusOK
		lastError = nil

		activeConversationID := firstNonEmptyString(newConversationID, conversationID)
		if newConversationID != "" && cronExecutionMode(job.Target.ExecutionMode) == CronExecutionModeExisting {
			job.Metadata.ConversationID = newConversationID
			if err := service.repo.Update(job.ID, CronJobPatch{
				Metadata: &job.Metadata,
			}); err != nil {
				log.Printf("[CronService] Failed to persist updated conversationId: %v", err)
			}
		}

		if activeConversationID != "" {
			modifyTime := time.Now().UnixMilli()
			if err := service.conversationRepo.UpdateConversation(activeConversationID, CronConversationPatch{
				ModifyTime: &modifyTime,
			}); err != nil {
				log.Printf("[CronService] Failed to update conversation modifyTime after execution: %v", err)
			}
		}
	}

	service.updateNextRunTime(&job)
	job.State.LastRunAtMs = &lastRunAtMs
	job.State.RunCount = currentRunCount
	job.State.LastStatus = &lastStatus
	job.State.LastError = lastError

	if err := service.repo.Update(job.ID, CronJobPatch{State: &job.State}); err != nil {
		return err
	}

	updatedJob, _ := service.repo.GetByID(job.ID)
	if updatedJob != nil {
		service.emitter.EmitJobUpdated(*updatedJob)
	}
	service.emitter.EmitJobExecuted(job.ID, lastStatus, lastError)
	return nil
}

func (service *CronService) registerCompletionNotification(job CronJob) {
	conversationID := job.Metadata.ConversationID
	if conversationID == "" {
		return
	}

	service.executor.OnceIdle(conversationID, func() error {
		enabled, err := cronProcessConfigGetBool("system.cronNotificationEnabled")
		if err != nil || !enabled {
			return nil
		}

		_ = cronI18nReady()
		title := cronI18nT("cron:notification.scheduledTaskComplete", map[string]any{
			"title": firstNonEmptyString(ptrDeref(job.Metadata.ConversationTitle), job.Name),
		})
		body := cronI18nT("cron:notification.taskDone", nil)

		if err := service.emitter.ShowNotification(CronNotificationParams{
			Title:          title,
			Body:           body,
			ConversationID: conversationID,
		}); err != nil {
			log.Printf("[CronService] Failed to show notification: %v", err)
		}
		return nil
	})
}

func (service *CronService) updateNextRunTime(job *CronJob) {
	now := time.Now()

	switch job.Schedule.Kind {
	case CronScheduleKindCron:
		nextRun, err := cronScheduleNextRun(job.Schedule, now)
		if err != nil {
			job.State.NextRunAtMs = nil
			return
		}
		job.State.NextRunAtMs = timePtrToUnixMilli(nextRun)

	case CronScheduleKindEvery:
		nextRunAt := now.Add(time.Duration(job.Schedule.EveryMs) * time.Millisecond).UnixMilli()
		job.State.NextRunAtMs = &nextRunAt

	case CronScheduleKindAt:
		if job.Schedule.AtMs > now.UnixMilli() {
			nextRunAt := job.Schedule.AtMs
			job.State.NextRunAtMs = &nextRunAt
		} else {
			job.State.NextRunAtMs = nil
		}
	}
}

// HandleSystemResume checks for missed jobs and recreates timers after resume.
func (service *CronService) HandleSystemResume() error {
	service.mu.Lock()
	initialized := service.initialized
	service.mu.Unlock()
	if !initialized {
		return nil
	}

	log.Printf("[CronService] System resumed, checking for missed jobs...")
	now := time.Now().UnixMilli()
	jobs, err := service.repo.ListEnabled()
	if err != nil {
		return err
	}

	for _, job := range jobs {
		jobCopy := job
		service.stopTimer(jobCopy.ID)

		if jobCopy.State.NextRunAtMs != nil && *jobCopy.State.NextRunAtMs <= now {
			missedAtMs := *jobCopy.State.NextRunAtMs
			log.Printf(
				`[CronService] Missed job "%s" (was due at %s)`,
				jobCopy.Name,
				time.UnixMilli(missedAtMs).UTC().Format(time.RFC3339),
			)

			lastStatus := CronJobStatusMissed
			lastError := cronI18nT("cron:error.missedJob", map[string]any{
				"name": jobCopy.Name,
				"time": time.UnixMilli(missedAtMs).Local().Format(time.DateTime),
			})
			jobCopy.State.LastStatus = &lastStatus
			jobCopy.State.LastError = &lastError
			service.updateNextRunTime(&jobCopy)

			if err := service.repo.Update(jobCopy.ID, CronJobPatch{State: &jobCopy.State}); err != nil {
				log.Printf("[CronService] Failed to persist missed-job state: %v", err)
			} else {
				service.emitter.EmitJobUpdated(jobCopy)
				service.insertMissedJobMessage(jobCopy, missedAtMs)
			}
		}

		latestJob, err := service.repo.GetByID(jobCopy.ID)
		if err != nil {
			log.Printf("[CronService] Failed to reload job %s: %v", jobCopy.ID, err)
			continue
		}
		if latestJob != nil && latestJob.Enabled {
			if err := service.startTimer(latestJob); err != nil {
				log.Printf("[CronService] Failed to restart timer for %s: %v", latestJob.ID, err)
			}
		}
	}

	return nil
}

func (service *CronService) insertMissedJobMessage(job CronJob, scheduledAtMs int64) {
	conversationID := job.Metadata.ConversationID
	if conversationID == "" {
		return
	}

	scheduledTime := time.UnixMilli(scheduledAtMs).Local().Format(time.DateTime)
	msgID := cronUUID()
	content := cronI18nT("cron:error.missedJob", map[string]any{
		"name": job.Name,
		"time": scheduledTime,
	})

	message := CronMessage{
		ID:             msgID,
		MsgID:          msgID,
		Type:           "tips",
		Position:       "center",
		ConversationID: conversationID,
		Content: map[string]any{
			"content": content,
			"type":    "warning",
		},
		CreatedAt: time.Now().UnixMilli(),
		Status:    "finish",
	}

	cronAddMessage(conversationID, message)
	cronEmitConversationResponse(map[string]any{
		"type":            "tips",
		"conversation_id": conversationID,
		"msg_id":          msgID,
		"data": map[string]any{
			"content": content,
			"type":    "warning",
		},
	})
}

func (service *CronService) updatePowerBlocker() error {
	enabledJobs, err := service.repo.ListEnabled()
	if err != nil {
		return err
	}

	hasEnabledJobs := len(enabledJobs) > 0

	service.mu.Lock()
	currentBlockerID := service.powerSaveBlockerID
	service.mu.Unlock()

	if hasEnabledJobs && currentBlockerID == nil {
		id, err := cronPowerPreventSleep()
		if err != nil {
			log.Printf("[CronService] Failed to start powerSaveBlocker: %v", err)
			return nil
		}

		service.mu.Lock()
		service.powerSaveBlockerID = &id
		service.mu.Unlock()
		log.Printf("[CronService] PowerSaveBlocker started (prevent-app-suspension)")
		return nil
	}

	if !hasEnabledJobs && currentBlockerID != nil {
		if err := cronPowerAllowSleep(*currentBlockerID); err != nil {
			log.Printf("[CronService] Failed to stop powerSaveBlocker: %v", err)
		} else {
			log.Printf("[CronService] PowerSaveBlocker stopped (no active jobs)")
		}

		service.mu.Lock()
		service.powerSaveBlockerID = nil
		service.mu.Unlock()
	}

	return nil
}

func (service *CronService) cleanup() {
	service.mu.Lock()
	timerIDs := make([]string, 0, len(service.timers))
	for jobID := range service.timers {
		timerIDs = append(timerIDs, jobID)
	}
	service.mu.Unlock()

	for _, jobID := range timerIDs {
		service.stopTimer(jobID)
	}

	service.mu.Lock()
	service.timers = make(map[string]cronManagedTimer)
	service.retryTimers = make(map[string]*time.Timer)
	service.retryCounts = make(map[string]int)
	service.initialized = false
	powerSaveBlockerID := service.powerSaveBlockerID
	service.powerSaveBlockerID = nil
	service.mu.Unlock()

	if powerSaveBlockerID != nil {
		_ = cronPowerAllowSleep(*powerSaveBlockerID)
	}
}

func (service *CronService) setTimer(jobID string, timer cronManagedTimer) {
	service.mu.Lock()
	service.timers[jobID] = timer
	service.mu.Unlock()
}

func (service *CronService) setRetryTimer(jobID string, timer *time.Timer) {
	service.mu.Lock()
	if existing := service.retryTimers[jobID]; existing != nil {
		existing.Stop()
	}
	service.retryTimers[jobID] = timer
	service.mu.Unlock()
}

func (service *CronService) removeRetryTimer(jobID string) {
	service.mu.Lock()
	delete(service.retryTimers, jobID)
	service.mu.Unlock()
}

func (service *CronService) incrementRetry(jobID string) int {
	service.mu.Lock()
	service.retryCounts[jobID]++
	current := service.retryCounts[jobID]
	service.mu.Unlock()
	return current
}

func (service *CronService) clearRetry(jobID string) {
	service.mu.Lock()
	delete(service.retryCounts, jobID)
	if timer := service.retryTimers[jobID]; timer != nil {
		timer.Stop()
		delete(service.retryTimers, jobID)
	}
	service.mu.Unlock()
}

func newIntervalTimer(interval time.Duration, callback func()) cronManagedTimer {
	timer := &cronIntervalTimer{
		ticker: time.NewTicker(interval),
		done:   make(chan struct{}),
	}

	go func() {
		for {
			select {
			case <-timer.ticker.C:
				callback()
			case <-timer.done:
				return
			}
		}
	}()

	return timer
}

func newCronExpressionTimer(_schedule CronSchedule, _callback func()) (cronManagedTimer, *time.Time, error) {
	// TODO(refactor-go): Replace with a real cron expression scheduler once the
	// external Cron library boundary is wired in Go.
	return &cronNoopTimer{}, nil, nil
}

func cronScheduleNextRun(schedule CronSchedule, now time.Time) (*time.Time, error) {
	switch schedule.Kind {
	case CronScheduleKindCron:
		// TODO(refactor-go): Replace with real cron expression next-run
		// calculation once the scheduler dependency is wired in Go.
		return nil, nil
	case CronScheduleKindEvery:
		next := now.Add(time.Duration(schedule.EveryMs) * time.Millisecond)
		return &next, nil
	case CronScheduleKindAt:
		if schedule.AtMs <= now.UnixMilli() {
			return nil, nil
		}
		next := time.UnixMilli(schedule.AtMs)
		return &next, nil
	default:
		return nil, nil
	}
}

func cronExecutionMode(mode CronExecutionMode) CronExecutionMode {
	if mode == "" {
		return CronExecutionModeExisting
	}
	return mode
}

func cronRetryMax(maxRetries int64) int64 {
	if maxRetries <= 0 {
		return cronDefaultMaxRetries
	}
	return maxRetries
}

func cronUUID() string {
	cronUUIDCounter++
	return fmt.Sprintf("%d_%d", time.Now().UnixNano(), cronUUIDCounter)
}

func cloneMap(value map[string]any) map[string]any {
	if value == nil {
		return map[string]any{}
	}

	cloned := make(map[string]any, len(value))
	for key, item := range value {
		cloned[key] = item
	}
	return cloned
}

func cloneCronAgentConfig(value *CronAgentConfig) *CronAgentConfig {
	if value == nil {
		return nil
	}

	cloned := *value
	cloned.CLIPath = cloneStringPtr(value.CLIPath)
	cloned.IsPreset = cloneBoolPtr(value.IsPreset)
	cloned.CustomAgentID = cloneStringPtr(value.CustomAgentID)
	cloned.PresetAgentType = cloneStringPtr(value.PresetAgentType)
	return &cloned
}

func cloneCronJobMetadata(value CronJobMetadata) CronJobMetadata {
	cloned := value
	cloned.ConversationTitle = cloneStringPtr(value.ConversationTitle)
	cloned.AgentConfig = cloneCronAgentConfig(value.AgentConfig)
	return cloned
}

func cloneCronJob(job CronJob) CronJob {
	cloned := job
	cloned.Schedule.TZ = cloneStringPtr(job.Schedule.TZ)
	cloned.Target = job.Target
	cloned.Metadata = cloneCronJobMetadata(job.Metadata)
	cloned.State.NextRunAtMs = cloneInt64Ptr(job.State.NextRunAtMs)
	cloned.State.LastRunAtMs = cloneInt64Ptr(job.State.LastRunAtMs)
	cloned.State.LastStatus = cloneCronJobStatusPtr(job.State.LastStatus)
	cloned.State.LastError = cloneStringPtr(job.State.LastError)
	return cloned
}

func timePtrToUnixMilli(value *time.Time) *int64 {
	if value == nil {
		return nil
	}
	ms := value.UnixMilli()
	return &ms
}

func cloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneBoolPtr(value *bool) *bool {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneInt64Ptr(value *int64) *int64 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneCronJobStatusPtr(value *CronJobStatus) *CronJobStatus {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func ptrDeref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func ptrValue[T any](value *T, fallback T) T {
	if value == nil {
		return fallback
	}
	return *value
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func stringFromAny(value any) string {
	stringValue, ok := value.(string)
	if !ok {
		return ""
	}
	return stringValue
}

func stringPtrFromAny(value any) *string {
	stringValue := stringFromAny(value)
	if stringValue == "" {
		return nil
	}
	return &stringValue
}

func boolPtrFromAny(value any) *bool {
	boolValue, ok := value.(bool)
	if !ok {
		return nil
	}
	return &boolValue
}

func firstNonEmptyPtr(values ...*string) *string {
	for _, value := range values {
		if value != nil && *value != "" {
			cloned := *value
			return &cloned
		}
	}
	return nil
}
