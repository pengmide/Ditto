/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package cron

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"sync"
	"time"
)

// TODO(refactor-go): Replace the temporary database abstractions below with
// the concrete Go mirrors of:
// - src/process/services/database/index.ts
// - src/process/services/database/drivers/ISqliteDriver.ts
//
// This file intentionally preserves only the direct CronStore control flow and
// current dependency edges. The external database runtime must be wired from
// the dedicated Go database files instead of being implemented locally here.

// CronStoreStatement mirrors the minimal sqlite statement surface consumed by
// CronStore.
type CronStoreStatement interface {
	Get(args ...any) any
	All(args ...any) any
	Run(args ...any) any
}

// CronStoreDriver mirrors the minimal sqlite driver surface consumed by
// CronStore.
type CronStoreDriver interface {
	Prepare(sql string) CronStoreStatement
}

// CronStoreRuntime wires getDatabase() for CronStore.
type CronStoreRuntime interface {
	GetDatabase() (CronStoreDriver, error)
}

type cronJobRow struct {
	ID                  string  `json:"id"`
	Name                string  `json:"name"`
	Enabled             any     `json:"enabled"`
	ScheduleKind        string  `json:"schedule_kind"`
	ScheduleValue       string  `json:"schedule_value"`
	ScheduleTZ          *string `json:"schedule_tz"`
	ScheduleDescription string  `json:"schedule_description"`
	PayloadMessage      string  `json:"payload_message"`
	ExecutionMode       *string `json:"execution_mode"`
	AgentConfig         *string `json:"agent_config"`
	ConversationID      string  `json:"conversation_id"`
	ConversationTitle   *string `json:"conversation_title"`
	AgentType           string  `json:"agent_type"`
	CreatedBy           string  `json:"created_by"`
	CreatedAt           int64   `json:"created_at"`
	UpdatedAt           int64   `json:"updated_at"`
	NextRunAt           *int64  `json:"next_run_at"`
	LastRunAt           *int64  `json:"last_run_at"`
	LastStatus          *string `json:"last_status"`
	LastError           *string `json:"last_error"`
	RunCount            int64   `json:"run_count"`
	RetryCount          int64   `json:"retry_count"`
	MaxRetries          int64   `json:"max_retries"`
}

var (
	cronStoreRuntimeMu sync.RWMutex
	cronStoreRuntime   CronStoreRuntime
)

// RegisterCronStoreRuntime wires the external database runtime used by
// CronStore without implementing it locally here.
func RegisterCronStoreRuntime(runtime CronStoreRuntime) {
	cronStoreRuntimeMu.Lock()
	cronStoreRuntime = runtime
	cronStoreRuntimeMu.Unlock()
}

func currentCronStoreRuntime() CronStoreRuntime {
	cronStoreRuntimeMu.RLock()
	defer cronStoreRuntimeMu.RUnlock()

	return cronStoreRuntime
}

func currentCronStoreDatabase() (CronStoreDriver, error) {
	runtime := currentCronStoreRuntime()
	if runtime == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire process/services/database/export.getDatabase runtime for CronStore",
		)
	}

	return runtime.GetDatabase()
}

func jobToRow(job CronJob) (cronJobRow, error) {
	var scheduleValue string

	switch job.Schedule.Kind {
	case CronScheduleKindAt:
		scheduleValue = strconv.FormatInt(job.Schedule.AtMs, 10)
	case CronScheduleKindEvery:
		scheduleValue = strconv.FormatInt(job.Schedule.EveryMs, 10)
	case CronScheduleKindCron:
		scheduleValue = job.Schedule.Expr
	default:
		scheduleValue = job.Schedule.Expr
	}

	executionMode := string(cronExecutionMode(job.Target.ExecutionMode))

	var agentConfig *string
	if job.Metadata.AgentConfig != nil {
		raw, err := cronStoreMarshalJSON(job.Metadata.AgentConfig)
		if err != nil {
			return cronJobRow{}, err
		}
		agentConfig = &raw
	}

	var scheduleTZ *string
	if job.Schedule.Kind == CronScheduleKindCron {
		scheduleTZ = cloneStringPtr(job.Schedule.TZ)
	}

	var lastStatus *string
	if job.State.LastStatus != nil {
		value := string(*job.State.LastStatus)
		lastStatus = &value
	}

	return cronJobRow{
		ID:                  job.ID,
		Name:                job.Name,
		Enabled:             cronStoreBoolToSQLiteInt(job.Enabled),
		ScheduleKind:        string(job.Schedule.Kind),
		ScheduleValue:       scheduleValue,
		ScheduleTZ:          scheduleTZ,
		ScheduleDescription: job.Schedule.Description,
		PayloadMessage:      job.Target.Payload.Text,
		ExecutionMode:       &executionMode,
		AgentConfig:         agentConfig,
		ConversationID:      job.Metadata.ConversationID,
		ConversationTitle:   cloneStringPtr(job.Metadata.ConversationTitle),
		AgentType:           job.Metadata.AgentType,
		CreatedBy:           string(job.Metadata.CreatedBy),
		CreatedAt:           job.Metadata.CreatedAt,
		UpdatedAt:           job.Metadata.UpdatedAt,
		NextRunAt:           cloneInt64Ptr(job.State.NextRunAtMs),
		LastRunAt:           cloneInt64Ptr(job.State.LastRunAtMs),
		LastStatus:          lastStatus,
		LastError:           cloneStringPtr(job.State.LastError),
		RunCount:            job.State.RunCount,
		RetryCount:          job.State.RetryCount,
		MaxRetries:          job.State.MaxRetries,
	}, nil
}

func rowToJob(row cronJobRow) (CronJob, error) {
	schedule, err := cronStoreScheduleFromRow(row)
	if err != nil {
		return CronJob{}, err
	}

	enabled, err := cronStoreSQLiteBoolValue(row.Enabled)
	if err != nil {
		return CronJob{}, err
	}

	var agentConfig *CronAgentConfig
	if row.AgentConfig != nil && *row.AgentConfig != "" {
		var decoded CronAgentConfig
		if err := json.Unmarshal([]byte(*row.AgentConfig), &decoded); err != nil {
			return CronJob{}, err
		}
		agentConfig = &decoded
	}

	var lastStatus *CronJobStatus
	if row.LastStatus != nil && *row.LastStatus != "" {
		status := CronJobStatus(*row.LastStatus)
		lastStatus = &status
	}

	executionMode := CronExecutionModeExisting
	if row.ExecutionMode != nil && *row.ExecutionMode != "" {
		executionMode = cronExecutionMode(CronExecutionMode(*row.ExecutionMode))
	}

	return CronJob{
		ID:       row.ID,
		Name:     row.Name,
		Enabled:  enabled,
		Schedule: schedule,
		Target: CronJobTarget{
			Payload: CronTargetPayload{
				Kind: "message",
				Text: row.PayloadMessage,
			},
			ExecutionMode: executionMode,
		},
		Metadata: CronJobMetadata{
			ConversationID:    row.ConversationID,
			ConversationTitle: cloneStringPtr(row.ConversationTitle),
			AgentType:         row.AgentType,
			CreatedBy:         CronCreatedBy(row.CreatedBy),
			CreatedAt:         row.CreatedAt,
			UpdatedAt:         row.UpdatedAt,
			AgentConfig:       agentConfig,
		},
		State: CronJobState{
			NextRunAtMs: cloneInt64Ptr(row.NextRunAt),
			LastRunAtMs: cloneInt64Ptr(row.LastRunAt),
			LastStatus:  lastStatus,
			LastError:   cloneStringPtr(row.LastError),
			RunCount:    row.RunCount,
			RetryCount:  row.RetryCount,
			MaxRetries:  row.MaxRetries,
		},
	}, nil
}

func cronStoreScheduleFromRow(row cronJobRow) (CronSchedule, error) {
	switch row.ScheduleKind {
	case string(CronScheduleKindAt):
		atMs, err := strconv.ParseInt(row.ScheduleValue, 10, 64)
		if err != nil {
			return CronSchedule{}, err
		}
		return CronSchedule{
			Kind:        CronScheduleKindAt,
			AtMs:        atMs,
			Description: row.ScheduleDescription,
		}, nil
	case string(CronScheduleKindEvery):
		everyMs, err := strconv.ParseInt(row.ScheduleValue, 10, 64)
		if err != nil {
			return CronSchedule{}, err
		}
		return CronSchedule{
			Kind:        CronScheduleKindEvery,
			EveryMs:     everyMs,
			Description: row.ScheduleDescription,
		}, nil
	case string(CronScheduleKindCron), "":
		return CronSchedule{
			Kind:        CronScheduleKindCron,
			Expr:        row.ScheduleValue,
			TZ:          cloneStringPtr(row.ScheduleTZ),
			Description: row.ScheduleDescription,
		}, nil
	default:
		return CronSchedule{
			Kind:        CronScheduleKindCron,
			Expr:        row.ScheduleValue,
			TZ:          cloneStringPtr(row.ScheduleTZ),
			Description: row.ScheduleDescription,
		}, nil
	}
}

// CronStore mirrors the TypeScript cron persistence layer.
type CronStore struct {
	driver CronStoreDriver
}

// NewCronStore mirrors the TypeScript singleton constructor. When driver is
// omitted, the store resolves the global database runtime via getDatabase().
func NewCronStore(driver ...CronStoreDriver) *CronStore {
	var injected CronStoreDriver
	if len(driver) > 0 {
		injected = driver[0]
	}

	return &CronStore{driver: injected}
}

func (store *CronStore) getDB() (CronStoreDriver, error) {
	if store.driver != nil {
		return store.driver, nil
	}

	return currentCronStoreDatabase()
}

// Insert mirrors insert().
func (store *CronStore) Insert(job CronJob) error {
	db, err := store.getDB()
	if err != nil {
		return err
	}

	row, err := jobToRow(job)
	if err != nil {
		return err
	}

	db.Prepare(
		`INSERT INTO cron_jobs (
        id, name, enabled,
        schedule_kind, schedule_value, schedule_tz, schedule_description,
        payload_message, execution_mode, agent_config,
        conversation_id, conversation_title, agent_type, created_by,
        created_at, updated_at,
        next_run_at, last_run_at, last_status, last_error,
        run_count, retry_count, max_retries
      ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	).Run(
		row.ID,
		row.Name,
		row.Enabled,
		row.ScheduleKind,
		row.ScheduleValue,
		row.ScheduleTZ,
		row.ScheduleDescription,
		row.PayloadMessage,
		row.ExecutionMode,
		row.AgentConfig,
		row.ConversationID,
		row.ConversationTitle,
		row.AgentType,
		row.CreatedBy,
		row.CreatedAt,
		row.UpdatedAt,
		row.NextRunAt,
		row.LastRunAt,
		row.LastStatus,
		row.LastError,
		row.RunCount,
		row.RetryCount,
		row.MaxRetries,
	)

	return nil
}

// Update mirrors update().
func (store *CronStore) Update(jobID string, updates CronJobPatch) error {
	existing, err := store.GetByID(jobID)
	if err != nil {
		return err
	}
	if existing == nil {
		return fmt.Errorf("Cron job not found: %s", jobID)
	}

	updated := cronStoreMergeJob(*existing, updates)
	updated.Metadata.UpdatedAt = time.Now().UnixMilli()

	row, err := jobToRow(updated)
	if err != nil {
		return err
	}

	db, err := store.getDB()
	if err != nil {
		return err
	}

	db.Prepare(
		`UPDATE cron_jobs SET
        name = ?, enabled = ?,
        schedule_kind = ?, schedule_value = ?, schedule_tz = ?, schedule_description = ?,
        payload_message = ?, execution_mode = ?, agent_config = ?,
        conversation_id = ?, conversation_title = ?, agent_type = ?,
        updated_at = ?,
        next_run_at = ?, last_run_at = ?, last_status = ?, last_error = ?,
        run_count = ?, retry_count = ?, max_retries = ?
      WHERE id = ?`,
	).Run(
		row.Name,
		row.Enabled,
		row.ScheduleKind,
		row.ScheduleValue,
		row.ScheduleTZ,
		row.ScheduleDescription,
		row.PayloadMessage,
		row.ExecutionMode,
		row.AgentConfig,
		row.ConversationID,
		row.ConversationTitle,
		row.AgentType,
		row.UpdatedAt,
		row.NextRunAt,
		row.LastRunAt,
		row.LastStatus,
		row.LastError,
		row.RunCount,
		row.RetryCount,
		row.MaxRetries,
		jobID,
	)

	return nil
}

// Delete mirrors delete().
func (store *CronStore) Delete(jobID string) error {
	db, err := store.getDB()
	if err != nil {
		return err
	}

	db.Prepare(`DELETE FROM cron_jobs WHERE id = ?`).Run(jobID)
	return nil
}

// GetByID mirrors getById().
func (store *CronStore) GetByID(jobID string) (*CronJob, error) {
	db, err := store.getDB()
	if err != nil {
		return nil, err
	}

	row, err := cronStoreDecodeOptionalRow[cronJobRow](
		db.Prepare(`SELECT * FROM cron_jobs WHERE id = ?`).Get(jobID),
	)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, nil
	}

	job, err := rowToJob(*row)
	if err != nil {
		return nil, err
	}

	return &job, nil
}

// ListAll mirrors listAll().
func (store *CronStore) ListAll() ([]CronJob, error) {
	return store.list(`SELECT * FROM cron_jobs ORDER BY created_at DESC`)
}

// ListByConversation mirrors listByConversation().
func (store *CronStore) ListByConversation(conversationID string) ([]CronJob, error) {
	return store.list(
		`SELECT * FROM cron_jobs WHERE conversation_id = ? ORDER BY created_at DESC`,
		conversationID,
	)
}

// ListEnabled mirrors listEnabled().
func (store *CronStore) ListEnabled() ([]CronJob, error) {
	return store.list(`SELECT * FROM cron_jobs WHERE enabled = 1 ORDER BY next_run_at ASC`)
}

// DeleteByConversation mirrors deleteByConversation().
func (store *CronStore) DeleteByConversation(conversationID string) (int64, error) {
	db, err := store.getDB()
	if err != nil {
		return 0, err
	}

	result := db.Prepare(`DELETE FROM cron_jobs WHERE conversation_id = ?`).Run(conversationID)
	return cronStoreChangesValue(result)
}

func (store *CronStore) list(sql string, args ...any) ([]CronJob, error) {
	db, err := store.getDB()
	if err != nil {
		return nil, err
	}

	rows, err := cronStoreDecodeRows[cronJobRow](db.Prepare(sql).All(args...))
	if err != nil {
		return nil, err
	}

	jobs := make([]CronJob, 0, len(rows))
	for i := range rows {
		job, mapErr := rowToJob(rows[i])
		if mapErr != nil {
			return nil, mapErr
		}
		jobs = append(jobs, job)
	}

	return jobs, nil
}

func cronStoreMergeJob(current CronJob, updates CronJobPatch) CronJob {
	merged := cloneCronJob(current)

	if updates.Name != nil {
		merged.Name = *updates.Name
	}
	if updates.Enabled != nil {
		merged.Enabled = *updates.Enabled
	}
	if updates.Schedule != nil {
		merged.Schedule = *updates.Schedule
		merged.Schedule.TZ = cloneStringPtr(updates.Schedule.TZ)
	}
	if updates.Target != nil {
		merged.Target = *updates.Target
	}
	if updates.Metadata != nil {
		merged.Metadata = cloneCronJobMetadata(*updates.Metadata)
	}
	if updates.State != nil {
		merged.State = cronStoreCloneState(*updates.State)
	}

	return merged
}

func cronStoreCloneState(value CronJobState) CronJobState {
	cloned := value
	cloned.NextRunAtMs = cloneInt64Ptr(value.NextRunAtMs)
	cloned.LastRunAtMs = cloneInt64Ptr(value.LastRunAtMs)
	cloned.LastStatus = cloneCronJobStatusPtr(value.LastStatus)
	cloned.LastError = cloneStringPtr(value.LastError)
	return cloned
}

func cronStoreDecodeOptionalRow[T any](value any) (*T, error) {
	if cronStoreIsNil(value) {
		return nil, nil
	}

	if typed, ok := value.(T); ok {
		decoded := typed
		return &decoded, nil
	}

	if typed, ok := value.(*T); ok {
		if typed == nil {
			return nil, nil
		}

		decoded := *typed
		return &decoded, nil
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}

	var decoded T
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, err
	}

	return &decoded, nil
}

func cronStoreDecodeRows[T any](value any) ([]T, error) {
	if cronStoreIsNil(value) {
		return []T{}, nil
	}

	if typed, ok := value.([]T); ok {
		cloned := make([]T, len(typed))
		copy(cloned, typed)
		return cloned, nil
	}

	rowsValue := reflect.ValueOf(value)
	if rowsValue.Kind() != reflect.Slice && rowsValue.Kind() != reflect.Array {
		return nil, fmt.Errorf("TODO(refactor-go): unsupported SQLite rows payload type %T", value)
	}

	rows := make([]T, 0, rowsValue.Len())
	for index := 0; index < rowsValue.Len(); index++ {
		row, err := cronStoreDecodeOptionalRow[T](rowsValue.Index(index).Interface())
		if err != nil {
			return nil, err
		}
		if row != nil {
			rows = append(rows, *row)
		}
	}

	return rows, nil
}

func cronStoreSQLiteBoolValue(value any) (bool, error) {
	switch typed := value.(type) {
	case nil:
		return false, nil
	case bool:
		return typed, nil
	case int:
		return typed != 0, nil
	case int8:
		return typed != 0, nil
	case int16:
		return typed != 0, nil
	case int32:
		return typed != 0, nil
	case int64:
		return typed != 0, nil
	case uint:
		return typed != 0, nil
	case uint8:
		return typed != 0, nil
	case uint16:
		return typed != 0, nil
	case uint32:
		return typed != 0, nil
	case uint64:
		return typed != 0, nil
	case float32:
		return typed != 0, nil
	case float64:
		return typed != 0, nil
	case json.Number:
		number, err := typed.Int64()
		if err != nil {
			return false, err
		}
		return number != 0, nil
	case string:
		switch typed {
		case "", "0", "false", "FALSE", "False":
			return false, nil
		case "1", "true", "TRUE", "True":
			return true, nil
		default:
			number, err := strconv.ParseInt(typed, 10, 64)
			if err == nil {
				return number != 0, nil
			}
			return false, fmt.Errorf("TODO(refactor-go): unsupported SQLite boolean string %q", typed)
		}
	default:
		return false, fmt.Errorf("TODO(refactor-go): unsupported SQLite boolean value %T", value)
	}
}

func cronStoreBoolToSQLiteInt(value bool) int {
	if value {
		return 1
	}

	return 0
}

func cronStoreMarshalJSON(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}

	return string(raw), nil
}

func cronStoreChangesValue(value any) (int64, error) {
	if cronStoreIsNil(value) {
		return 0, nil
	}

	switch typed := value.(type) {
	case int:
		return int64(typed), nil
	case int8:
		return int64(typed), nil
	case int16:
		return int64(typed), nil
	case int32:
		return int64(typed), nil
	case int64:
		return typed, nil
	case uint:
		return int64(typed), nil
	case uint8:
		return int64(typed), nil
	case uint16:
		return int64(typed), nil
	case uint32:
		return int64(typed), nil
	case uint64:
		if typed > uint64(^uint64(0)>>1) {
			return 0, fmt.Errorf("TODO(refactor-go): SQLite changes value overflows int64: %d", typed)
		}
		return int64(typed), nil
	case float32:
		return int64(typed), nil
	case float64:
		return int64(typed), nil
	case json.Number:
		return typed.Int64()
	case map[string]any:
		return cronStoreChangesFromMap(typed)
	case *map[string]any:
		if typed == nil {
			return 0, nil
		}
		return cronStoreChangesFromMap(*typed)
	}

	reflected := reflect.ValueOf(value)
	if reflected.Kind() == reflect.Pointer {
		if reflected.IsNil() {
			return 0, nil
		}
		return cronStoreChangesValue(reflected.Elem().Interface())
	}

	if reflected.Kind() == reflect.Struct {
		field := reflected.FieldByName("Changes")
		if field.IsValid() && field.CanInterface() {
			return cronStoreChangesValue(field.Interface())
		}

		field = reflected.FieldByName("changes")
		if field.IsValid() && field.CanInterface() {
			return cronStoreChangesValue(field.Interface())
		}
	}

	return 0, fmt.Errorf("TODO(refactor-go): unsupported SQLite run result type %T", value)
}

func cronStoreChangesFromMap(value map[string]any) (int64, error) {
	if value == nil {
		return 0, nil
	}

	if changes, ok := value["changes"]; ok {
		return cronStoreChangesValue(changes)
	}
	if changes, ok := value["Changes"]; ok {
		return cronStoreChangesValue(changes)
	}

	return 0, fmt.Errorf("TODO(refactor-go): SQLite run result missing changes field")
}

func cronStoreIsNil(value any) bool {
	if value == nil {
		return true
	}

	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}

var (
	// CronStoreSingleton mirrors the TS singleton instance.
	CronStoreSingleton = NewCronStore()

	// cronStore keeps the TS-local naming for same-package callers.
	cronStore = CronStoreSingleton
)
