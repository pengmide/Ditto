/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package repository

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"sync"

	team "ditto-golang/src/process/team"
)

// TODO(refactor-go): Replace the temporary database abstractions below with
// the concrete Go mirrors of:
// - src/process/services/database/index.ts
// - src/process/services/database/drivers/ISqliteDriver.ts
//
// This file intentionally preserves only the direct SqliteTeamRepository
// control flow and current dependency edges. The external database runtime must
// be wired from the dedicated Go database files instead of being implemented
// locally here.

// SqliteTeamRepositoryStatement mirrors the minimal sqlite statement surface
// consumed by this repository.
type SqliteTeamRepositoryStatement interface {
	Get(args ...any) any
	All(args ...any) any
	Run(args ...any) any
}

// SqliteTeamRepositoryDriver mirrors the minimal sqlite driver surface
// consumed by this repository.
type SqliteTeamRepositoryDriver interface {
	Prepare(sql string) SqliteTeamRepositoryStatement
}

// SqliteTeamRepositoryRuntime wires getDatabase() for this repository.
type SqliteTeamRepositoryRuntime interface {
	GetDatabase() (SqliteTeamRepositoryDriver, error)
}

type teamRow struct {
	ID            string `json:"id"`
	UserID        string `json:"user_id"`
	Name          string `json:"name"`
	Workspace     string `json:"workspace"`
	WorkspaceMode string `json:"workspace_mode"`
	LeadAgentID   string `json:"lead_agent_id"`
	Agents        string `json:"agents"`
	CreatedAt     int64  `json:"created_at"`
	UpdatedAt     int64  `json:"updated_at"`
}

type mailboxRow struct {
	ID          string  `json:"id"`
	TeamID      string  `json:"team_id"`
	ToAgentID   string  `json:"to_agent_id"`
	FromAgentID string  `json:"from_agent_id"`
	Type        string  `json:"type"`
	Content     string  `json:"content"`
	Summary     *string `json:"summary"`
	Read        any     `json:"read"`
	CreatedAt   int64   `json:"created_at"`
}

type taskRow struct {
	ID          string  `json:"id"`
	TeamID      string  `json:"team_id"`
	Subject     string  `json:"subject"`
	Description *string `json:"description"`
	Status      string  `json:"status"`
	Owner       *string `json:"owner"`
	BlockedBy   string  `json:"blocked_by"`
	Blocks      string  `json:"blocks"`
	Metadata    string  `json:"metadata"`
	CreatedAt   int64   `json:"created_at"`
	UpdatedAt   int64   `json:"updated_at"`
}

var (
	sqliteTeamRepositoryRuntimeMu sync.RWMutex
	sqliteTeamRepositoryRuntime   SqliteTeamRepositoryRuntime
)

// RegisterSqliteTeamRepositoryRuntime wires the external database runtime used
// by this repository without implementing it locally here.
func RegisterSqliteTeamRepositoryRuntime(runtime SqliteTeamRepositoryRuntime) {
	sqliteTeamRepositoryRuntimeMu.Lock()
	sqliteTeamRepositoryRuntime = runtime
	sqliteTeamRepositoryRuntimeMu.Unlock()
}

func currentSqliteTeamRepositoryRuntime() SqliteTeamRepositoryRuntime {
	sqliteTeamRepositoryRuntimeMu.RLock()
	defer sqliteTeamRepositoryRuntimeMu.RUnlock()

	return sqliteTeamRepositoryRuntime
}

func currentSqliteTeamRepositoryDatabase() (SqliteTeamRepositoryDriver, error) {
	runtime := currentSqliteTeamRepositoryRuntime()
	if runtime == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire process/services/database/export.getDatabase runtime for SqliteTeamRepository",
		)
	}

	return runtime.GetDatabase()
}

// SqliteTeamRepository mirrors src/process/team/repository/SqliteTeamRepository.ts.
type SqliteTeamRepository struct {
	driver SqliteTeamRepositoryDriver
}

// NewSqliteTeamRepository mirrors the TS constructor. When driver is omitted,
// the repository resolves the global database runtime via getDatabase().
func NewSqliteTeamRepository(driver ...SqliteTeamRepositoryDriver) *SqliteTeamRepository {
	var injected SqliteTeamRepositoryDriver
	if len(driver) > 0 {
		injected = driver[0]
	}

	return &SqliteTeamRepository{driver: injected}
}

func (repository *SqliteTeamRepository) getDB() (SqliteTeamRepositoryDriver, error) {
	if repository.driver != nil {
		return repository.driver, nil
	}

	return currentSqliteTeamRepositoryDatabase()
}

func rowToTeam(row teamRow) (team.TTeam, error) {
	agents := make([]team.TeamAgent, 0)
	if err := json.Unmarshal([]byte(row.Agents), &agents); err != nil {
		return team.TTeam{}, err
	}

	return team.TTeam{
		ID:            row.ID,
		UserID:        row.UserID,
		Name:          row.Name,
		Workspace:     row.Workspace,
		WorkspaceMode: team.WorkspaceMode(row.WorkspaceMode),
		LeadAgentID:   row.LeadAgentID,
		Agents:        agents,
		CreatedAt:     row.CreatedAt,
		UpdatedAt:     row.UpdatedAt,
	}, nil
}

func rowToMailbox(row mailboxRow) (team.MailboxMessage, error) {
	read, err := sqliteBoolValue(row.Read)
	if err != nil {
		return team.MailboxMessage{}, err
	}

	return team.MailboxMessage{
		ID:          row.ID,
		TeamID:      row.TeamID,
		ToAgentID:   row.ToAgentID,
		FromAgentID: row.FromAgentID,
		Type:        team.MailboxMessageType(row.Type),
		Content:     row.Content,
		Summary:     row.Summary,
		Read:        read,
		CreatedAt:   row.CreatedAt,
	}, nil
}

func rowToTask(row taskRow) (team.TeamTask, error) {
	blockedBy := make([]string, 0)
	if err := json.Unmarshal([]byte(row.BlockedBy), &blockedBy); err != nil {
		return team.TeamTask{}, err
	}

	blocks := make([]string, 0)
	if err := json.Unmarshal([]byte(row.Blocks), &blocks); err != nil {
		return team.TeamTask{}, err
	}

	metadata := map[string]any{}
	if err := json.Unmarshal([]byte(row.Metadata), &metadata); err != nil {
		return team.TeamTask{}, err
	}

	return team.TeamTask{
		ID:          row.ID,
		TeamID:      row.TeamID,
		Subject:     row.Subject,
		Description: row.Description,
		Status:      team.TeamTaskStatus(row.Status),
		Owner:       row.Owner,
		BlockedBy:   blockedBy,
		Blocks:      blocks,
		Metadata:    metadata,
		CreatedAt:   row.CreatedAt,
		UpdatedAt:   row.UpdatedAt,
	}, nil
}

// Create mirrors create().
func (repository *SqliteTeamRepository) Create(teamValue team.TTeam) (team.TTeam, error) {
	db, err := repository.getDB()
	if err != nil {
		return team.TTeam{}, err
	}

	agentsJSON, err := marshalJSON(teamValue.Agents)
	if err != nil {
		return team.TTeam{}, err
	}

	db.Prepare(
		`INSERT INTO teams (id, user_id, name, workspace, workspace_mode, lead_agent_id, agents, created_at, updated_at)
       VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	).Run(
		teamValue.ID,
		teamValue.UserID,
		teamValue.Name,
		teamValue.Workspace,
		teamValue.WorkspaceMode,
		teamValue.LeadAgentID,
		agentsJSON,
		teamValue.CreatedAt,
		teamValue.UpdatedAt,
	)

	return teamValue, nil
}

// FindByID mirrors findById().
func (repository *SqliteTeamRepository) FindByID(id string) (*team.TTeam, error) {
	db, err := repository.getDB()
	if err != nil {
		return nil, err
	}

	row, err := decodeOptionalRow[teamRow](db.Prepare(`SELECT * FROM teams WHERE id = ?`).Get(id))
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, nil
	}

	mapped, err := rowToTeam(*row)
	if err != nil {
		return nil, err
	}

	return &mapped, nil
}

// FindAll mirrors findAll().
func (repository *SqliteTeamRepository) FindAll(userID string) ([]team.TTeam, error) {
	db, err := repository.getDB()
	if err != nil {
		return nil, err
	}

	rows, err := decodeRows[teamRow](db.Prepare(
		`SELECT * FROM teams WHERE user_id = ? ORDER BY updated_at DESC`,
	).All(userID))
	if err != nil {
		return nil, err
	}

	teams := make([]team.TTeam, 0, len(rows))
	for i := range rows {
		mapped, mapErr := rowToTeam(rows[i])
		if mapErr != nil {
			return nil, mapErr
		}
		teams = append(teams, mapped)
	}

	return teams, nil
}

// Update mirrors update().
func (repository *SqliteTeamRepository) Update(id string, updates TeamPatch) (team.TTeam, error) {
	current, err := repository.FindByID(id)
	if err != nil {
		return team.TTeam{}, err
	}
	if current == nil {
		return team.TTeam{}, fmt.Errorf("Team %q not found", id)
	}

	merged := mergeTeam(*current, updates)

	db, err := repository.getDB()
	if err != nil {
		return team.TTeam{}, err
	}

	agentsJSON, err := marshalJSON(merged.Agents)
	if err != nil {
		return team.TTeam{}, err
	}

	db.Prepare(
		`UPDATE teams
       SET name = ?, workspace = ?, workspace_mode = ?, lead_agent_id = ?, agents = ?, updated_at = ?
       WHERE id = ?`,
	).Run(
		merged.Name,
		merged.Workspace,
		merged.WorkspaceMode,
		merged.LeadAgentID,
		agentsJSON,
		merged.UpdatedAt,
		id,
	)

	return merged, nil
}

// Delete mirrors delete().
func (repository *SqliteTeamRepository) Delete(id string) error {
	db, err := repository.getDB()
	if err != nil {
		return err
	}

	db.Prepare(`DELETE FROM teams WHERE id = ?`).Run(id)
	return nil
}

// DeleteMailboxByTeam mirrors deleteMailboxByTeam().
func (repository *SqliteTeamRepository) DeleteMailboxByTeam(teamID string) error {
	db, err := repository.getDB()
	if err != nil {
		return err
	}

	db.Prepare(`DELETE FROM mailbox WHERE team_id = ?`).Run(teamID)
	return nil
}

// DeleteTasksByTeam mirrors deleteTasksByTeam().
func (repository *SqliteTeamRepository) DeleteTasksByTeam(teamID string) error {
	db, err := repository.getDB()
	if err != nil {
		return err
	}

	db.Prepare(`DELETE FROM team_tasks WHERE team_id = ?`).Run(teamID)
	return nil
}

// WriteMessage mirrors writeMessage().
func (repository *SqliteTeamRepository) WriteMessage(message team.MailboxMessage) (team.MailboxMessage, error) {
	db, err := repository.getDB()
	if err != nil {
		return team.MailboxMessage{}, err
	}

	db.Prepare(
		`INSERT INTO mailbox (id, team_id, to_agent_id, from_agent_id, type, content, summary, read, created_at)
       VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	).Run(
		message.ID,
		message.TeamID,
		message.ToAgentID,
		message.FromAgentID,
		message.Type,
		message.Content,
		message.Summary,
		boolToSQLiteInt(message.Read),
		message.CreatedAt,
	)

	return message, nil
}

// ReadUnread mirrors readUnread().
func (repository *SqliteTeamRepository) ReadUnread(teamID string, toAgentID string) ([]team.MailboxMessage, error) {
	db, err := repository.getDB()
	if err != nil {
		return nil, err
	}

	rows, err := decodeRows[mailboxRow](db.Prepare(
		`SELECT * FROM mailbox WHERE team_id = ? AND to_agent_id = ? AND read = 0
         ORDER BY created_at ASC`,
	).All(teamID, toAgentID))
	if err != nil {
		return nil, err
	}

	messages := make([]team.MailboxMessage, 0, len(rows))
	for i := range rows {
		mapped, mapErr := rowToMailbox(rows[i])
		if mapErr != nil {
			return nil, mapErr
		}
		messages = append(messages, mapped)
	}

	return messages, nil
}

// MarkRead mirrors markRead().
func (repository *SqliteTeamRepository) MarkRead(messageID string) error {
	db, err := repository.getDB()
	if err != nil {
		return err
	}

	db.Prepare(`UPDATE mailbox SET read = 1 WHERE id = ?`).Run(messageID)
	return nil
}

// GetMailboxHistory mirrors getMailboxHistory().
func (repository *SqliteTeamRepository) GetMailboxHistory(
	teamID string,
	toAgentID string,
	limit *int,
) ([]team.MailboxMessage, error) {
	resolvedLimit := 50
	if limit != nil {
		resolvedLimit = *limit
	}

	db, err := repository.getDB()
	if err != nil {
		return nil, err
	}

	rows, err := decodeRows[mailboxRow](db.Prepare(
		`SELECT * FROM mailbox WHERE team_id = ? AND to_agent_id = ?
         ORDER BY created_at DESC LIMIT ?`,
	).All(teamID, toAgentID, resolvedLimit))
	if err != nil {
		return nil, err
	}

	messages := make([]team.MailboxMessage, 0, len(rows))
	for i := range rows {
		mapped, mapErr := rowToMailbox(rows[i])
		if mapErr != nil {
			return nil, mapErr
		}
		messages = append(messages, mapped)
	}

	return messages, nil
}

// CreateTask mirrors createTask().
func (repository *SqliteTeamRepository) CreateTask(task team.TeamTask) (team.TeamTask, error) {
	db, err := repository.getDB()
	if err != nil {
		return team.TeamTask{}, err
	}

	blockedByJSON, err := marshalJSON(task.BlockedBy)
	if err != nil {
		return team.TeamTask{}, err
	}

	blocksJSON, err := marshalJSON(task.Blocks)
	if err != nil {
		return team.TeamTask{}, err
	}

	metadataJSON, err := marshalJSON(task.Metadata)
	if err != nil {
		return team.TeamTask{}, err
	}

	db.Prepare(
		`INSERT INTO team_tasks (id, team_id, subject, description, status, owner, blocked_by, blocks, metadata, created_at, updated_at)
       VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	).Run(
		task.ID,
		task.TeamID,
		task.Subject,
		task.Description,
		task.Status,
		task.Owner,
		blockedByJSON,
		blocksJSON,
		metadataJSON,
		task.CreatedAt,
		task.UpdatedAt,
	)

	return task, nil
}

// FindTaskByID mirrors findTaskById().
func (repository *SqliteTeamRepository) FindTaskByID(id string) (*team.TeamTask, error) {
	db, err := repository.getDB()
	if err != nil {
		return nil, err
	}

	row, err := decodeOptionalRow[taskRow](db.Prepare(`SELECT * FROM team_tasks WHERE id = ?`).Get(id))
	if err != nil {
		return nil, err
	}
	if row == nil && len(id) < 36 {
		row, err = decodeOptionalRow[taskRow](
			db.Prepare(`SELECT * FROM team_tasks WHERE id LIKE ? LIMIT 1`).Get(id + `%`),
		)
		if err != nil {
			return nil, err
		}
	}
	if row == nil {
		return nil, nil
	}

	mapped, err := rowToTask(*row)
	if err != nil {
		return nil, err
	}

	return &mapped, nil
}

// UpdateTask mirrors updateTask().
func (repository *SqliteTeamRepository) UpdateTask(id string, updates TeamTaskPatch) (team.TeamTask, error) {
	current, err := repository.FindTaskByID(id)
	if err != nil {
		return team.TeamTask{}, err
	}
	if current == nil {
		return team.TeamTask{}, fmt.Errorf("Task %q not found", id)
	}

	merged := mergeTask(*current, updates)

	db, err := repository.getDB()
	if err != nil {
		return team.TeamTask{}, err
	}

	blockedByJSON, err := marshalJSON(merged.BlockedBy)
	if err != nil {
		return team.TeamTask{}, err
	}

	blocksJSON, err := marshalJSON(merged.Blocks)
	if err != nil {
		return team.TeamTask{}, err
	}

	metadataJSON, err := marshalJSON(merged.Metadata)
	if err != nil {
		return team.TeamTask{}, err
	}

	db.Prepare(
		`UPDATE team_tasks
       SET subject = ?, description = ?, status = ?, owner = ?,
           blocked_by = ?, blocks = ?, metadata = ?, updated_at = ?
       WHERE id = ?`,
	).Run(
		merged.Subject,
		merged.Description,
		merged.Status,
		merged.Owner,
		blockedByJSON,
		blocksJSON,
		metadataJSON,
		merged.UpdatedAt,
		id,
	)

	return merged, nil
}

// FindTasksByTeam mirrors findTasksByTeam().
func (repository *SqliteTeamRepository) FindTasksByTeam(teamID string) ([]team.TeamTask, error) {
	db, err := repository.getDB()
	if err != nil {
		return nil, err
	}

	rows, err := decodeRows[taskRow](db.Prepare(
		`SELECT * FROM team_tasks WHERE team_id = ? ORDER BY created_at ASC`,
	).All(teamID))
	if err != nil {
		return nil, err
	}

	tasks := make([]team.TeamTask, 0, len(rows))
	for i := range rows {
		mapped, mapErr := rowToTask(rows[i])
		if mapErr != nil {
			return nil, mapErr
		}
		tasks = append(tasks, mapped)
	}

	return tasks, nil
}

// FindTasksByOwner mirrors findTasksByOwner().
func (repository *SqliteTeamRepository) FindTasksByOwner(teamID string, owner string) ([]team.TeamTask, error) {
	db, err := repository.getDB()
	if err != nil {
		return nil, err
	}

	rows, err := decodeRows[taskRow](db.Prepare(
		`SELECT * FROM team_tasks WHERE team_id = ? AND owner = ? ORDER BY created_at ASC`,
	).All(teamID, owner))
	if err != nil {
		return nil, err
	}

	tasks := make([]team.TeamTask, 0, len(rows))
	for i := range rows {
		mapped, mapErr := rowToTask(rows[i])
		if mapErr != nil {
			return nil, mapErr
		}
		tasks = append(tasks, mapped)
	}

	return tasks, nil
}

// DeleteTask mirrors deleteTask().
func (repository *SqliteTeamRepository) DeleteTask(id string) error {
	db, err := repository.getDB()
	if err != nil {
		return err
	}

	db.Prepare(`DELETE FROM team_tasks WHERE id = ?`).Run(id)
	return nil
}

func mergeTeam(current team.TTeam, updates TeamPatch) team.TTeam {
	merged := current

	if updates.UserID != nil {
		merged.UserID = *updates.UserID
	}
	if updates.Name != nil {
		merged.Name = *updates.Name
	}
	if updates.Workspace != nil {
		merged.Workspace = *updates.Workspace
	}
	if updates.WorkspaceMode != nil {
		merged.WorkspaceMode = *updates.WorkspaceMode
	}
	if updates.LeadAgentID != nil {
		merged.LeadAgentID = *updates.LeadAgentID
	}
	if updates.Agents != nil {
		merged.Agents = cloneTeamAgents(*updates.Agents)
	}
	if updates.CreatedAt != nil {
		merged.CreatedAt = *updates.CreatedAt
	}
	if updates.UpdatedAt != nil {
		merged.UpdatedAt = *updates.UpdatedAt
	}

	return merged
}

func mergeTask(current team.TeamTask, updates TeamTaskPatch) team.TeamTask {
	merged := current

	if updates.TeamID != nil {
		merged.TeamID = *updates.TeamID
	}
	if updates.Subject != nil {
		merged.Subject = *updates.Subject
	}
	if updates.Description != nil {
		merged.Description = updates.Description
	}
	if updates.Status != nil {
		merged.Status = *updates.Status
	}
	if updates.Owner != nil {
		merged.Owner = updates.Owner
	}
	if updates.BlockedBy != nil {
		merged.BlockedBy = cloneStringSlice(*updates.BlockedBy)
	}
	if updates.Blocks != nil {
		merged.Blocks = cloneStringSlice(*updates.Blocks)
	}
	if updates.Metadata != nil {
		merged.Metadata = cloneStringAnyMap(*updates.Metadata)
	}
	if updates.CreatedAt != nil {
		merged.CreatedAt = *updates.CreatedAt
	}
	if updates.UpdatedAt != nil {
		merged.UpdatedAt = *updates.UpdatedAt
	}

	return merged
}

func decodeOptionalRow[T any](value any) (*T, error) {
	if sqliteRepositoryIsNil(value) {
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

func decodeRows[T any](value any) ([]T, error) {
	if sqliteRepositoryIsNil(value) {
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
		row, err := decodeOptionalRow[T](rowsValue.Index(index).Interface())
		if err != nil {
			return nil, err
		}
		if row != nil {
			rows = append(rows, *row)
		}
	}

	return rows, nil
}

func sqliteBoolValue(value any) (bool, error) {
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

func boolToSQLiteInt(value bool) int {
	if value {
		return 1
	}

	return 0
}

func marshalJSON(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}

	return string(raw), nil
}

func cloneTeamAgents(input []team.TeamAgent) []team.TeamAgent {
	if len(input) == 0 {
		return []team.TeamAgent{}
	}

	cloned := make([]team.TeamAgent, len(input))
	copy(cloned, input)
	return cloned
}

func cloneStringSlice(input []string) []string {
	if len(input) == 0 {
		return []string{}
	}

	cloned := make([]string, len(input))
	copy(cloned, input)
	return cloned
}

func cloneStringAnyMap(input map[string]any) map[string]any {
	if len(input) == 0 {
		return map[string]any{}
	}

	cloned := make(map[string]any, len(input))
	for key, value := range input {
		cloned[key] = value
	}

	return cloned
}

func sqliteRepositoryIsNil(value any) bool {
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
