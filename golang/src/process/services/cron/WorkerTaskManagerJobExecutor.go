/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package cron

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	commonadapter "ditto-golang/src/common/adapter"
	commonchat "ditto-golang/src/common/chat"
	commonutils "ditto-golang/src/common/utils"
	processservices "ditto-golang/src/process/services"
	processtask "ditto-golang/src/process/task"
	processutils "ditto-golang/src/process/utils"
)

const (
	workerTaskManagerJobExecutorSkillDetectMaxRetries = 10
	workerTaskManagerJobExecutorSkillDetectInterval   = 3 * time.Second
)

var errWorkerTaskManagerJobExecutorEmptySkillSuggest = errors.New("empty SKILL_SUGGEST.md")

type workerTaskManagerJobExecutorTaskManager interface {
	GetTask(id string) processtask.IAgentManager
	GetOrBuildTask(
		id string,
		options *processtask.BuildConversationOptions,
	) (processtask.IAgentManager, error)
	Kill(id string, reason ...processtask.AgentKillReason)
}

// Lazy-import to break circular dependency: cronServiceSingleton ↔ conversationServiceSingleton.
func getConversationService() (processservices.IConversationService, error) {
	if processservices.ConversationServiceSingletonInitError != nil {
		return nil, fmt.Errorf(
			"TODO(refactor-go): initialize process/services/conversationServiceSingleton before WorkerTaskManagerJobExecutor: %w",
			processservices.ConversationServiceSingletonInitError,
		)
	}

	if processservices.ConversationServiceSingleton == nil {
		return nil, fmt.Errorf(
			"TODO(refactor-go): wire process/services.ConversationServiceSingleton before WorkerTaskManagerJobExecutor",
		)
	}

	return processservices.ConversationServiceSingleton, nil
}

// WorkerTaskManagerJobExecutor executes cron jobs by delegating to WorkerTaskManager
// and tracking busy state via CronBusyGuard.
type WorkerTaskManagerJobExecutor struct {
	taskManager workerTaskManagerJobExecutorTaskManager
	busyGuard   *CronBusyGuard
}

var _ ICronJobExecutor = (*WorkerTaskManagerJobExecutor)(nil)

func NewWorkerTaskManagerJobExecutor(
	taskManager workerTaskManagerJobExecutorTaskManager,
	busyGuard *CronBusyGuard,
) *WorkerTaskManagerJobExecutor {
	return &WorkerTaskManagerJobExecutor{
		taskManager: taskManager,
		busyGuard:   busyGuard,
	}
}

func (executor *WorkerTaskManagerJobExecutor) IsConversationBusy(conversationID string) bool {
	if executor == nil || executor.busyGuard == nil {
		return false
	}

	return executor.busyGuard.IsProcessing(conversationID)
}

func (executor *WorkerTaskManagerJobExecutor) ExecuteJob(
	job CronJob,
	onAcquired func(),
	preparedConversationID *string,
) (string, error) {
	if executor == nil || executor.taskManager == nil {
		return "", fmt.Errorf(
			"TODO(refactor-go): wire process/task.WorkerTaskManager before calling WorkerTaskManagerJobExecutor.ExecuteJob",
		)
	}

	conversationID := job.Metadata.ConversationID
	if preparedConversationID != nil {
		conversationID = *preparedConversationID
	}

	// Create a conversation when needed (skip if already prepared):
	// - new_conversation mode: always create a fresh conversation per execution
	// - existing mode with empty conversationId: first execution creates the shared conversation
	// - existing mode with deleted conversation: recreate to avoid "not found" errors
	if preparedConversationID == nil && job.Metadata.AgentConfig != nil {
		needsCreate := job.Target.ExecutionMode == CronExecutionModeNewConversation || conversationID == ""

		// For existing mode, verify the conversation still exists (may have been deleted by user)
		if !needsCreate && conversationID != "" {
			convService, err := getConversationService()
			if err != nil {
				return "", err
			}

			existingConversation, err := convService.GetConversation(conversationID)
			if err != nil {
				return "", err
			}
			if existingConversation == nil {
				needsCreate = true
			}
		}

		if needsCreate {
			newConversation, err := executor.buildConversationForJob(job)
			if err != nil {
				return "", err
			}

			conversationID, err = workerTaskManagerJobExecutorConversationID(newConversation)
			if err != nil {
				return "", err
			}
		}
	}

	msgID := commonutils.UUID()

	// Reuse existing task if possible; ensure yoloMode is active for scheduled runs.
	existingTask := executor.taskManager.GetTask(conversationID)
	var task processtask.IAgentManager

	if existingTask != nil {
		if workerTaskManagerJobExecutorEnsureYoloMode(existingTask) {
			task = existingTask
		} else {
			// Cannot enable yoloMode dynamically — kill and recreate.
			executor.taskManager.Kill(conversationID)
			yoloMode := true
			var err error
			task, err = executor.taskManager.GetOrBuildTask(conversationID, &processtask.BuildConversationOptions{
				YoloMode: &yoloMode,
			})
			if err != nil {
				return "", fmt.Errorf("Failed to acquire task for conversation %s: %w", conversationID, err)
			}
		}
	} else {
		yoloMode := true
		builtTask, err := executor.taskManager.GetOrBuildTask(conversationID, &processtask.BuildConversationOptions{
			YoloMode: &yoloMode,
		})
		if err != nil {
			return "", fmt.Errorf("Failed to acquire task for conversation %s: %w", conversationID, err)
		}
		task = builtTask
	}

	// Mark busy only after task acquisition succeeds. This ensures that if
	// getOrBuildTask throws (conversation deleted), setProcessing(true) is never
	// called and no "busy" state leaks into subsequent runs.
	if executor.busyGuard != nil {
		executor.busyGuard.SetProcessing(conversationID, true)
	}

	// Notify caller so it can register onceIdle callbacks while the conversation
	// is already marked busy (prevents premature idle fires).
	if onAcquired != nil {
		onAcquired()
	}

	workspace := workerTaskManagerJobExecutorWorkspace(task)
	workspaceFiles := []string{}
	if workspace != "" {
		workspaceFiles = processutils.CopyFilesToDirectory(workspace, []string{}, false, nil)
	}

	hasSkill, err := HasCronSkillFile(job.ID)
	if err != nil {
		return "", err
	}

	needsSkillSuggest := job.Target.ExecutionMode == CronExecutionModeNewConversation &&
		workspace != "" &&
		!hasSkill
	isGemini := job.Metadata.AgentConfig != nil && job.Metadata.AgentConfig.Backend == "gemini"

	// Gemini: inline SKILL_SUGGEST instructions in the task prompt (single-turn).
	// Other agents: separate follow-up message via onFirstFinish (multi-turn).
	messageText := executor.buildMessageText(job, hasSkill, needsSkillSuggest && isGemini)

	triggeredAt := time.Now().UnixMilli()
	cronMeta := &commonchat.CronMessageMeta{
		Source:      "cron",
		CronJobID:   job.ID,
		CronJobName: job.Name,
		TriggeredAt: triggeredAt,
	}

	// Always hide cron prompt messages from UI — a cron_trigger card replaces them.
	hidden := true

	// Emit and persist a cron_trigger message so users see a clickable card
	// linking back to the scheduled task detail page.
	executor.emitCronTriggerMessage(conversationID, job.ID, job.Name, triggeredAt)

	// Pass both content and input — each agent type picks the field it uses.
	if err := workerTaskManagerJobExecutorSendMessage(task, map[string]any{
		"content":  messageText,
		"input":    messageText,
		"msg_id":   msgID,
		"files":    workspaceFiles,
		"cronMeta": cronMeta,
		"hidden":   hidden,
	}); err != nil {
		return "", err
	}

	if needsSkillSuggest {
		// Defensively unregister first in case a previous execution left a stale entry.
		SkillSuggestWatcher.Unregister(conversationID)

		if isGemini {
			// Gemini: SKILL_SUGGEST instructions are already in the prompt.
			// Just register the watcher (no onFirstFinish) and start polling.
			SkillSuggestWatcher.Register(conversationID, job.ID, workspace, nil)
			go executor.detectSkillSuggestWithRetry(job.ID, workspace, conversationID, 0)
		} else {
			// Other agents: send a follow-up message after the first finish event.
			SkillSuggestWatcher.Register(conversationID, job.ID, workspace, func() error {
				return executor.sendSkillSuggestRequest(task, job, conversationID, workspace)
			})
		}
	}

	// Return the conversationID used (may differ from job.metadata.conversationId in new_conversation mode)
	if conversationID != job.Metadata.ConversationID {
		return conversationID, nil
	}

	return "", nil
}

// Build a new conversation for new_conversation execution mode via ConversationServiceImpl.
// Delegates all workspace init, model setup and DB persistence to the service layer.
func (executor *WorkerTaskManagerJobExecutor) buildConversationForJob(
	job CronJob,
) (processservices.TChatConversation, error) {
	if job.Metadata.AgentConfig == nil {
		return nil, fmt.Errorf(
			"TODO(refactor-go): missing cron agentConfig while building conversation for job %s",
			job.ID,
		)
	}

	config := job.Metadata.AgentConfig
	model := executor.resolveModelForBackend(config.Backend)
	convName := fmt.Sprintf("%s - %s", job.Name, executor.formatExecutionTimestamp(job))
	agentType := executor.getAgentType(config.Backend)

	// Check if a per-task SKILL.md exists (user-saved via "Turn into skill").
	// If yes: inject it into the workspace and exclude both cron and cron-run builtin skills.
	// If no: cron-run builtin skill provides execution context and SKILL_SUGGEST guidance.
	hasSkill, err := HasCronSkillFile(job.ID)
	if err != nil {
		return nil, err
	}
	cronSkillDir := GetCronSkillDir(job.ID)

	extra := processservices.CreateConversationExtra{
		"backend":       config.Backend,
		"agentName":     config.Name,
		"cliPath":       config.CLIPath,
		"customAgentId": config.CustomAgentID,
		"cronJobId":     job.ID,
	}
	if config.IsPreset != nil && *config.IsPreset {
		extra["presetAssistantId"] = config.CustomAgentID
	}
	if hasSkill {
		extra["extraSkillPaths"] = []string{cronSkillDir}
		extra["excludeBuiltinSkills"] = []string{"cron"}
	} else {
		extra["excludeBuiltinSkills"] = []string{"cron"}
	}

	params := processservices.CreateConversationParams{
		Type:  agentType,
		Name:  convName,
		Model: model,
		Extra: extra,
	}

	service, err := getConversationService()
	if err != nil {
		return nil, err
	}

	conversation, err := service.CreateConversation(params)
	if err != nil {
		return nil, err
	}

	conversationID, err := workerTaskManagerJobExecutorConversationID(conversation)
	if err != nil {
		return nil, err
	}

	// Notify frontend so sider updates immediately.
	source := workerTaskManagerJobExecutorConversationField(conversation, "source")
	if source == "" {
		source = "aionui"
	}

	if err := commonadapter.Conversation.ListChanged.Emit(commonadapter.IConversationListChangedEvent{
		ConversationID: conversationID,
		Action:         "created",
		Source:         &source,
	}); err != nil {
		log.Printf("[CronExecutor] Failed to emit conversation.listChanged for %s: %v", conversationID, err)
	}

	return conversation, nil
}

// Map backend identifier to the AgentType used by createConversation.
func (executor *WorkerTaskManagerJobExecutor) getAgentType(
	backend string,
) processservices.AgentType {
	switch backend {
	case "gemini":
		return processservices.AgentType("gemini")
	case "openclaw-gateway", "openclaw":
		return processservices.AgentType("openclaw-gateway")
	case "nanobot":
		return processservices.AgentType("nanobot")
	case "remote":
		return processservices.AgentType("remote")
	default:
		return processservices.AgentType("acp")
	}
}

// Format execution timestamp based on the job's schedule frequency.
// - Manual / one-shot: full date+time (MM/DD HH:mm)
// - Minute-level (≤1h): time only (HH:mm:ss)
// - Hourly (≤24h): date + time (MM/DD HH:mm)
// - Daily / cron with day granularity: date (MM/DD)
// - Weekly+: weekday + date (ddd MM/DD)
func (executor *WorkerTaskManagerJobExecutor) formatExecutionTimestamp(job CronJob) string {
	now := time.Now()
	mm := fmt.Sprintf("%02d", int(now.Month()))
	dd := fmt.Sprintf("%02d", now.Day())
	hh := fmt.Sprintf("%02d", now.Hour())
	mi := fmt.Sprintf("%02d", now.Minute())
	ss := fmt.Sprintf("%02d", now.Second())
	dateStr := fmt.Sprintf("%s/%s", mm, dd)
	timeStr := fmt.Sprintf("%s:%s", hh, mi)

	schedule := job.Schedule

	if schedule.Kind == CronScheduleKindEvery {
		ms := schedule.EveryMs
		if ms <= 3600_000 {
			// Minute/hourly interval: show time with seconds.
			return fmt.Sprintf("%s:%s:%s", hh, mi, ss)
		}
		if ms <= 86400_000 {
			// Sub-daily: date + time.
			return fmt.Sprintf("%s %s", dateStr, timeStr)
		}
		// Daily+: just date.
		return dateStr
	}

	if schedule.Kind == CronScheduleKindCron && strings.TrimSpace(schedule.Expr) != "" {
		parts := strings.Fields(schedule.Expr)
		// Standard cron: min hour dom month dow
		// If dom is * and dow is not * → weekly
		if len(parts) >= 5 && parts[4] != "*" {
			days := []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
			return fmt.Sprintf("%s %s", days[int(now.Weekday())], dateStr)
		}
		// If hour is * → minute-level
		if len(parts) >= 2 && parts[1] == "*" {
			return fmt.Sprintf("%s:%s:%s", hh, mi, ss)
		}
		// If dom is * → daily, show date + time
		if len(parts) >= 3 && parts[2] == "*" {
			return fmt.Sprintf("%s %s", dateStr, timeStr)
		}
		// Monthly or more: just date
		return dateStr
	}

	// 'at' (one-shot) or manual trigger: date + time.
	return fmt.Sprintf("%s %s", dateStr, timeStr)
}

// Resolve a TProviderWithModel for the given backend from user's configured providers.
func (executor *WorkerTaskManagerJobExecutor) resolveModelForBackend(
	backend string,
) processservices.TProviderWithModel {
	rawProviders, err := processutils.ProcessConfig.Get("model.config")
	if err != nil {
		log.Printf("[CronExecutor] Failed to read model.config: %v", err)
	}

	providerList := workerTaskManagerJobExecutorProviderList(rawProviders)

	// For gemini, prefer google-auth provider.
	if backend == "gemini" {
		for _, provider := range providerList {
			platform := workerTaskManagerJobExecutorStringValue(provider["platform"])
			if platform == "gemini-with-google-auth" || platform == "gemini" {
				return workerTaskManagerJobExecutorEnsureProviderUseModel(provider)
			}
		}
	}

	// For other backends, find a matching provider.
	for _, provider := range providerList {
		if workerTaskManagerJobExecutorStringValue(provider["platform"]) == backend ||
			workerTaskManagerJobExecutorStringValue(provider["id"]) == backend {
			return workerTaskManagerJobExecutorEnsureProviderUseModel(provider)
		}
	}

	// Fallback: return first available provider.
	if len(providerList) > 0 {
		return workerTaskManagerJobExecutorEnsureProviderUseModel(providerList[0])
	}

	// Last resort placeholder.
	return processservices.TProviderWithModel{
		"id":       backend + "-fallback",
		"name":     backend,
		"useModel": "auto",
		"platform": backend,
		"baseUrl":  "",
		"apiKey":   "",
	}
}

// Build the message text for a cron job execution.
//
// - Has dedicated skill: remind the agent to follow its workspace skill instructions.
// - No dedicated skill: inject full execution context with SKILL_SUGGEST guidance.
// - existing mode: return raw payload (conversation history provides context).
func (executor *WorkerTaskManagerJobExecutor) buildMessageText(
	job CronJob,
	hasSkill bool,
	inlineSkillSuggest bool,
) string {
	rawText := job.Target.Payload.Text

	if job.Target.ExecutionMode != CronExecutionModeNewConversation {
		return buildExistingConvPrompt(job.Name, job.Schedule.Description, rawText)
	}

	if hasSkill {
		return buildNewConvWithSkillPrompt(job.Name, rawText)
	}

	if inlineSkillSuggest {
		return buildNewConvPromptWithSkillSuggest(job.Name, job.Schedule.Description, rawText)
	}

	return buildNewConvPrompt(job.Name, job.Schedule.Description, rawText)
}

func (executor *WorkerTaskManagerJobExecutor) PrepareConversation(job CronJob) (string, error) {
	// Create a new conversation when:
	// 1. new_conversation mode: always create per execution
	// 2. existing mode with empty conversationId: initial setup (e.g. created from UI without a conversation)
	needsNewConversation := (job.Target.ExecutionMode == CronExecutionModeNewConversation ||
		job.Metadata.ConversationID == "") &&
		job.Metadata.AgentConfig != nil
	if needsNewConversation {
		conversation, err := executor.buildConversationForJob(job)
		if err != nil {
			return "", err
		}

		return workerTaskManagerJobExecutorConversationID(conversation)
	}

	return job.Metadata.ConversationID, nil
}

// Send a follow-up hidden message asking the agent to write SKILL_SUGGEST.md,
// then start polling for the file.
func (executor *WorkerTaskManagerJobExecutor) sendSkillSuggestRequest(
	task processtask.IAgentManager,
	job CronJob,
	conversationID string,
	workspace string,
) error {
	msgID := commonutils.UUID()
	prompt := buildSkillSuggestPrompt(job.Name)

	// Pass both content and input — each agent type picks the field it uses.
	if err := workerTaskManagerJobExecutorSendMessage(task, map[string]any{
		"content": prompt,
		"input":   prompt,
		"msg_id":  msgID,
		"hidden":  true,
	}); err != nil {
		log.Printf("[CronExecutor] Failed to send SKILL_SUGGEST request for job %s: %v", job.ID, err)
		return nil
	}

	go executor.detectSkillSuggestWithRetry(job.ID, workspace, conversationID, 0)
	return nil
}

// Poll for SKILL_SUGGEST.md with retries, then register the conversation
// with the singleton SkillSuggestWatcher for ongoing monitoring.
// Subsequent detection happens via AgentManager finish handlers calling
// `skillSuggestWatcher.onFinish()`.
func (executor *WorkerTaskManagerJobExecutor) detectSkillSuggestWithRetry(
	jobID string,
	workspace string,
	conversationID string,
	attempt int,
) {
	filePath := filepath.Join(workspace, skillSuggestFilename)
	contentBytes, err := os.ReadFile(filePath)
	if err == nil {
		content := string(contentBytes)
		if strings.TrimSpace(content) == "" {
			err = errWorkerTaskManagerJobExecutorEmptySkillSuggest
		} else {
			log.Printf(
				"[CronExecutor] Found %s (%d chars) for job %s on attempt %d",
				skillSuggestFilename,
				len(content),
				jobID,
				attempt+1,
			)

			// Register for ongoing monitoring and set the initial hash.
			SkillSuggestWatcher.Register(conversationID, jobID, workspace, nil)
			hash := contentHash(content)

			// Skip if SkillSuggestWatcher.checkAndEmit already processed this content.
			lastHash := SkillSuggestWatcher.GetLastHash(conversationID)
			if lastHash != nil && *lastHash == hash {
				return
			}
			SkillSuggestWatcher.SetLastHash(conversationID, hash)

			// Emit the initial detection.
			if emitErr := executor.emitSkillSuggestInitial(jobID, conversationID, content); emitErr != nil {
				log.Printf(
					"[CronExecutor] Failed to emit initial %s for job %s: %v",
					skillSuggestFilename,
					jobID,
					emitErr,
				)
			}
			return
		}
	}

	// File not found or empty — retry if attempts remain.
	if attempt < workerTaskManagerJobExecutorSkillDetectMaxRetries {
		time.AfterFunc(workerTaskManagerJobExecutorSkillDetectInterval, func() {
			executor.detectSkillSuggestWithRetry(jobID, workspace, conversationID, attempt+1)
		})
	} else {
		// Exhausted retries — register anyway in case the user asks AI to write it later.
		SkillSuggestWatcher.Register(conversationID, jobID, workspace, nil)
		log.Printf(
			"[CronExecutor] Registered watcher for job %s (file not found after %d retries)",
			jobID,
			attempt+1,
		)
	}

	// Only log unexpected errors (not ENOENT/empty which are expected during retries).
	if err != nil &&
		!errors.Is(err, os.ErrNotExist) &&
		!errors.Is(err, errWorkerTaskManagerJobExecutorEmptySkillSuggest) {
		log.Printf("[CronExecutor] Error detecting %s for job %s: %v", skillSuggestFilename, jobID, err)
	}
}

// Emit the initial skill_suggest message when SKILL_SUGGEST.md is first found.
func (executor *WorkerTaskManagerJobExecutor) emitSkillSuggestInitial(
	jobID string,
	conversationID string,
	content string,
) error {
	hasSkill, err := HasCronSkillFile(jobID)
	if err != nil {
		return err
	}
	if hasSkill {
		SkillSuggestWatcher.Unregister(conversationID)
		return nil
	}

	validated := ValidateSkillContent(content)
	if validated == nil {
		log.Printf("[CronExecutor] %s validation failed for job %s", skillSuggestFilename, jobID)
		return nil
	}

	message := commonadapter.IResponseMessage{
		Type:           "skill_suggest",
		ConversationID: conversationID,
		MsgID:          commonutils.UUID(),
		Data: map[string]any{
			"cronJobId":    jobID,
			"name":         validated.Name,
			"description":  validated.Description,
			"skillContent": content,
		},
	}

	executor.emitResponseMessage(message)
	log.Printf("[CronExecutor] Emitted initial skill_suggest for job %s, conversation %s", jobID, conversationID)
	return nil
}

// Emit and persist a cron_trigger message so the frontend renders a clickable
// card linking to the scheduled task detail page.
func (executor *WorkerTaskManagerJobExecutor) emitCronTriggerMessage(
	conversationID string,
	cronJobID string,
	cronJobName string,
	triggeredAt int64,
) {
	msgID := commonutils.UUID()
	position := commonchat.MessagePositionCenter
	status := commonchat.MessageStatusFinish
	triggerMessage := &commonchat.IMessageCronTrigger{
		IMessage: commonchat.IMessage[commonchat.IMessageCronTriggerContent]{
			IMessageBase: commonchat.IMessageBase{
				ID:             msgID,
				MsgID:          &msgID,
				ConversationID: conversationID,
				Type:           commonchat.TMessageTypeCronTrigger,
				CreatedAt:      &triggeredAt,
				Position:       &position,
				Status:         &status,
			},
			Content: commonchat.IMessageCronTriggerContent{
				CronJobID:   cronJobID,
				CronJobName: cronJobName,
				TriggeredAt: triggeredAt,
			},
		},
	}

	// Persist to database.
	processutils.AddMessage(conversationID, triggerMessage)

	// Emit to frontend for immediate display.
	ipcMessage := commonadapter.IResponseMessage{
		Type:           "cron_trigger",
		ConversationID: conversationID,
		MsgID:          msgID,
		Data: map[string]any{
			"cronJobId":   cronJobID,
			"cronJobName": cronJobName,
			"triggeredAt": triggeredAt,
		},
	}
	executor.emitResponseMessage(ipcMessage)
}

func (executor *WorkerTaskManagerJobExecutor) OnceIdle(
	conversationID string,
	callback func() error,
) {
	if callback == nil {
		return
	}

	if executor == nil || executor.busyGuard == nil {
		if err := callback(); err != nil {
			log.Printf("[CronExecutor] onceIdle callback failed for %s: %v", conversationID, err)
		}
		return
	}

	executor.busyGuard.OnceIdle(conversationID, func() {
		if err := callback(); err != nil {
			log.Printf("[CronExecutor] onceIdle callback failed for %s: %v", conversationID, err)
		}
	})
}

func (executor *WorkerTaskManagerJobExecutor) SetProcessing(conversationID string, busy bool) {
	if executor == nil || executor.busyGuard == nil {
		return
	}

	executor.busyGuard.SetProcessing(conversationID, busy)
}

func (executor *WorkerTaskManagerJobExecutor) emitResponseMessage(message commonadapter.IResponseMessage) {
	if err := commonadapter.Conversation.ResponseStream.Emit(message); err != nil {
		log.Printf("[CronExecutor] Failed to emit chat response stream: %v", err)
	}
	if err := commonadapter.GeminiConversation.ResponseStream.Emit(message); err != nil {
		log.Printf("[CronExecutor] Failed to emit gemini response stream: %v", err)
	}
	if err := commonadapter.AcpConversation.ResponseStream.Emit(message); err != nil {
		log.Printf("[CronExecutor] Failed to emit acp response stream: %v", err)
	}
	if err := commonadapter.OpenclawConversation.ResponseStream.Emit(message); err != nil {
		log.Printf("[CronExecutor] Failed to emit openclaw response stream: %v", err)
	}
}

func workerTaskManagerJobExecutorEnsureYoloMode(task any) bool {
	type yoloEnsurer interface {
		EnsureYoloMode() bool
	}

	typedTask, ok := task.(yoloEnsurer)
	if !ok {
		return false
	}

	return typedTask.EnsureYoloMode()
}

func workerTaskManagerJobExecutorWorkspace(task any) string {
	if task == nil {
		return ""
	}

	taskValue := reflect.ValueOf(task)
	for taskValue.IsValid() && (taskValue.Kind() == reflect.Pointer || taskValue.Kind() == reflect.Interface) {
		if taskValue.IsNil() {
			return ""
		}
		taskValue = taskValue.Elem()
	}

	if !taskValue.IsValid() || taskValue.Kind() != reflect.Struct {
		return ""
	}

	workspaceField := taskValue.FieldByName("Workspace")
	if !workspaceField.IsValid() || workspaceField.Kind() != reflect.String {
		return ""
	}

	return workspaceField.String()
}

func workerTaskManagerJobExecutorSendMessage(task any, data map[string]any) error {
	if task == nil {
		return fmt.Errorf("TODO(refactor-go): cannot send cron message to <nil> task")
	}

	taskValue := reflect.ValueOf(task)
	method := taskValue.MethodByName("SendMessage")
	if !method.IsValid() {
		return fmt.Errorf(
			"TODO(refactor-go): unsupported task sendMessage signature in WorkerTaskManagerJobExecutor (%T)",
			task,
		)
	}

	methodType := method.Type()
	if methodType.NumIn() != 1 {
		return fmt.Errorf(
			"TODO(refactor-go): unsupported SendMessage arity in WorkerTaskManagerJobExecutor (%T)",
			task,
		)
	}

	inputValue, err := workerTaskManagerJobExecutorConvertValue(data, methodType.In(0))
	if err != nil {
		return fmt.Errorf("TODO(refactor-go): failed to adapt sendMessage input for %T: %w", task, err)
	}

	results := method.Call([]reflect.Value{inputValue})
	if len(results) == 0 {
		return nil
	}

	lastResult := results[len(results)-1]
	errorType := reflect.TypeOf((*error)(nil)).Elem()
	if lastResult.IsValid() && lastResult.Type().Implements(errorType) && !lastResult.IsNil() {
		errValue, _ := lastResult.Interface().(error)
		return errValue
	}

	return nil
}

func workerTaskManagerJobExecutorConvertValue(input any, target reflect.Type) (reflect.Value, error) {
	if target.Kind() == reflect.Interface {
		value := reflect.ValueOf(input)
		if !value.IsValid() {
			return reflect.Zero(target), nil
		}
		if value.Type().AssignableTo(target) {
			return value, nil
		}
		if value.Type().Implements(target) {
			return value, nil
		}
	}

	if target.Kind() == reflect.Map {
		value := reflect.ValueOf(input)
		if value.IsValid() && value.Type().AssignableTo(target) {
			return value, nil
		}
	}

	raw, err := json.Marshal(input)
	if err != nil {
		return reflect.Value{}, err
	}

	if target.Kind() == reflect.Pointer {
		targetValue := reflect.New(target.Elem())
		if err := json.Unmarshal(raw, targetValue.Interface()); err != nil {
			return reflect.Value{}, err
		}
		return targetValue, nil
	}

	targetValue := reflect.New(target)
	if err := json.Unmarshal(raw, targetValue.Interface()); err != nil {
		return reflect.Value{}, err
	}
	return targetValue.Elem(), nil
}

func workerTaskManagerJobExecutorProviderList(raw any) []processservices.TProviderWithModel {
	if raw == nil {
		return []processservices.TProviderWithModel{}
	}

	bytes, err := json.Marshal(raw)
	if err != nil {
		return []processservices.TProviderWithModel{}
	}

	var providers []processservices.TProviderWithModel
	if err := json.Unmarshal(bytes, &providers); err != nil {
		return []processservices.TProviderWithModel{}
	}

	return providers
}

func workerTaskManagerJobExecutorEnsureProviderUseModel(
	provider processservices.TProviderWithModel,
) processservices.TProviderWithModel {
	cloned := processservices.TProviderWithModel{}
	for key, value := range provider {
		cloned[key] = value
	}

	if workerTaskManagerJobExecutorStringValue(cloned["useModel"]) == "" {
		cloned["useModel"] = "auto"
	}

	return cloned
}

func workerTaskManagerJobExecutorStringValue(value any) string {
	if value == nil {
		return ""
	}

	switch typedValue := value.(type) {
	case string:
		return typedValue
	case *string:
		if typedValue == nil {
			return ""
		}
		return *typedValue
	default:
		return fmt.Sprint(value)
	}
}

func workerTaskManagerJobExecutorConversationID(
	conversation processservices.TChatConversation,
) (string, error) {
	id := workerTaskManagerJobExecutorConversationField(conversation, "id")
	if id == "" {
		return "", fmt.Errorf("TODO(refactor-go): created conversation missing id field")
	}

	return id, nil
}

func workerTaskManagerJobExecutorConversationField(
	conversation processservices.TChatConversation,
	key string,
) string {
	if conversation == nil {
		return ""
	}

	return workerTaskManagerJobExecutorStringValue(conversation[key])
}

// Content hash for deduplication.
func contentHash(str string) string {
	sum := sha256.Sum256([]byte(str))
	return hex.EncodeToString(sum[:])
}

// New-conversation mode, first run (no saved skill yet).
// Pure task context — SKILL_SUGGEST.md is triggered separately after completion.
func buildNewConvPrompt(taskName string, scheduleDesc string, userPrompt string) string {
	return `[Scheduled Task Context]
Task: ` + taskName + `
Schedule: ` + scheduleDesc + `

Rules:
1. Execute the task directly — do NOT ask clarifying questions.
2. Focus on producing useful, actionable output.
3. If the task requires external data (news, weather, etc.), search for the latest information.
[/Scheduled Task Context]

` + userPrompt
}

// New-conversation mode WITHOUT a saved skill — Gemini variant.
// Includes SKILL_SUGGEST.md instructions inline so everything happens in a single turn.
// Gemini's fire-and-forget sendMessage makes multi-turn skill-suggest unreliable.
func buildNewConvPromptWithSkillSuggest(taskName string, scheduleDesc string, userPrompt string) string {
	return strings.Join([]string{
		"[Scheduled Task Context]",
		"Task: " + taskName,
		"Schedule: " + scheduleDesc,
		"",
		"Rules:",
		"1. Execute the task directly — do NOT ask clarifying questions.",
		"2. Focus on producing useful, actionable output.",
		"3. If the task requires external data (news, weather, etc.), search for the latest information.",
		"4. After completing the task above, create a file named \"" + skillSuggestFilename + "\" in the current working directory (see instructions at the end).",
		"[/Scheduled Task Context]",
		"",
		userPrompt,
		"",
		"---",
		"",
		"[Post-Task] After you have fully completed the task above, create a file named \"" + skillSuggestFilename + "\" in the current working directory to help future runs stay consistent. The file should follow this format:",
		"",
		"```markdown",
		"---",
		"name: <short kebab-case name, e.g. daily-greeting>",
		"description: <one-line description of what this task does>",
		"---",
		"",
		"<Instructions capturing the pattern you used: output format, tone, sources checked, steps taken, quality criteria. Use concrete details from this execution, not placeholders.>",
		"```",
		"",
		"If you think the task is too simple or one-off to benefit from a skill file, you can skip this step.",
	}, "\n")
}

// New-conversation mode with a saved skill.
// Reminds the agent to follow the skill instructions loaded into its workspace.
func buildNewConvWithSkillPrompt(taskName string, userPrompt string) string {
	return `[Scheduled Task Context]
Task: ` + taskName + `

This is a scheduled task execution. A skill file with detailed instructions has been loaded
into your workspace. You MUST read and follow the skill instructions precisely.

Rules:
1. Execute the task directly — do NOT ask clarifying questions.
2. Follow the output format, tone, sources, and steps defined in the skill.
3. If the task requires external data (news, weather, etc.), search for the latest information.
[/Scheduled Task Context]

` + userPrompt
}

// Existing-conversation (same conversation) mode.
// Wraps the raw user prompt with explicit context so the AI treats it as a
// task instruction, not a casual chat message.
func buildExistingConvPrompt(taskName string, scheduleDesc string, userPrompt string) string {
	return `[Scheduled Task Execution]
Task: ` + taskName + `
Schedule: ` + scheduleDesc + `

This message is NOT a conversation from the user — it is a scheduled task triggered automatically.
The text below is a TASK INSTRUCTION that you must execute, not something the user is saying to you.

Rules:
1. Treat the instruction as a command to perform, not as a chat message to respond to.
2. Execute it directly — do NOT ask clarifying questions.
3. If the task requires external data (news, weather, etc.), search for the latest information.

Task instruction:
` + userPrompt
}

// Follow-up prompt sent after task completion to ask the agent to write SKILL_SUGGEST.md.
// Separated from the task prompt so the agent focuses on execution first.
func buildSkillSuggestPrompt(taskName string) string {
	return strings.Join([]string{
		"The task \"" + taskName + "\" is a recurring scheduled task. Based on what you just did, please create a file named \"" + skillSuggestFilename + "\" in the current working directory to help future runs stay consistent.",
		"",
		"The file should follow this format:",
		"",
		"```markdown",
		"---",
		"name: <short kebab-case name, e.g. daily-greeting>",
		"description: <one-line description of what this task does>",
		"---",
		"",
		"<Instructions capturing the pattern you used: output format, tone, sources checked, steps taken, quality criteria. Use concrete details from this execution, not placeholders.>",
		"```",
		"",
		"If you think the task is too simple or one-off to benefit from a skill file, you can skip this.",
	}, "\n")
}
