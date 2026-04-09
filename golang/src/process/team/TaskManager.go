/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package team

import (
	"time"

	commonUtils "ditto-golang/src/common/utils"
)

// TODO(refactor-go): Replace this file-local repository interface and patch
// type with the Go mirror of src/process/team/repository/ITeamRepository.ts
// once that file is ported. This file intentionally keeps only the direct task
// persistence methods used by TaskManager and does not implement repository
// behavior locally.

// taskRepository mirrors the minimal repository surface consumed by
// src/process/team/TaskManager.ts.
type taskRepository interface {
	CreateTask(task TeamTask) (TeamTask, error)
	FindTaskByID(id string) (*TeamTask, error)
	UpdateTask(id string, updates TeamTaskPatch) (TeamTask, error)
	FindTasksByTeam(teamID string) ([]TeamTask, error)
	FindTasksByOwner(teamID string, owner string) ([]TeamTask, error)
}

// CreateTaskParams mirrors the create(params) input object from
// src/process/team/TaskManager.ts.
type CreateTaskParams struct {
	TeamID      string
	Subject     string
	Description *string
	Owner       *string
	BlockedBy   []string
}

// UpdateTaskParams mirrors the update(taskId, updates) input object from
// src/process/team/TaskManager.ts.
type UpdateTaskParams struct {
	Status      *TeamTaskStatus
	Owner       *string
	Description *string
}

// TeamTaskPatch mirrors the Partial<TeamTask> updates forwarded to the
// repository from src/process/team/TaskManager.ts.
type TeamTaskPatch struct {
	Subject     *string
	Description *string
	Status      *TeamTaskStatus
	Owner       *string
	BlockedBy   *[]string
	Blocks      *[]string
	Metadata    *map[string]any
	UpdatedAt   *int64
}

// TaskManager mirrors src/process/team/TaskManager.ts TaskManager.
type TaskManager struct {
	repo taskRepository
}

// NewTaskManager mirrors the TypeScript constructor.
func NewTaskManager(repo taskRepository) *TaskManager {
	return &TaskManager{repo: repo}
}

// Create creates a new task and maintains upstream blocks links when blockedBy
// is present.
func (manager *TaskManager) Create(params CreateTaskParams) (TeamTask, error) {
	now := time.Now().UnixMilli()
	blockedBy := cloneTaskIDSlice(params.BlockedBy)

	task := TeamTask{
		ID:          commonUtils.UUID(36),
		TeamID:      params.TeamID,
		Subject:     params.Subject,
		Description: params.Description,
		Status:      TeamTaskStatusPending,
		Owner:       params.Owner,
		BlockedBy:   blockedBy,
		Blocks:      []string{},
		Metadata:    map[string]any{},
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	created, err := manager.repo.CreateTask(task)
	if err != nil {
		return TeamTask{}, err
	}

	if len(created.BlockedBy) > 0 {
		for _, upstreamID := range created.BlockedBy {
			upstream, err := manager.repo.FindTaskByID(upstreamID)
			if err != nil {
				return TeamTask{}, err
			}
			if upstream == nil {
				continue
			}

			blocks := append(cloneTaskIDSlice(upstream.Blocks), created.ID)
			updatedAt := now
			if _, err := manager.repo.UpdateTask(upstreamID, TeamTaskPatch{
				Blocks:    &blocks,
				UpdatedAt: &updatedAt,
			}); err != nil {
				return TeamTask{}, err
			}
		}
	}

	return created, nil
}

// Update updates a task and automatically refreshes updatedAt.
func (manager *TaskManager) Update(taskID string, updates UpdateTaskParams) (TeamTask, error) {
	updatedAt := time.Now().UnixMilli()

	return manager.repo.UpdateTask(taskID, TeamTaskPatch{
		Status:      updates.Status,
		Owner:       updates.Owner,
		Description: updates.Description,
		UpdatedAt:   &updatedAt,
	})
}

// List returns all tasks for a team.
func (manager *TaskManager) List(teamID string) ([]TeamTask, error) {
	return manager.repo.FindTasksByTeam(teamID)
}

// GetByOwner returns all tasks assigned to a specific agent.
func (manager *TaskManager) GetByOwner(teamID string, ownerID string) ([]TeamTask, error) {
	return manager.repo.FindTasksByOwner(teamID, ownerID)
}

// CheckUnblocks removes taskID from dependent blockedBy arrays and returns only
// tasks that became fully unblocked.
func (manager *TaskManager) CheckUnblocks(taskID string) ([]TeamTask, error) {
	completedTask, err := manager.repo.FindTaskByID(taskID)
	if err != nil {
		return nil, err
	}
	if completedTask == nil {
		return []TeamTask{}, nil
	}

	allTasks, err := manager.repo.FindTasksByTeam(completedTask.TeamID)
	if err != nil {
		return nil, err
	}

	dependents := make([]TeamTask, 0)
	for _, task := range allTasks {
		if taskIDsContain(task.BlockedBy, taskID) {
			dependents = append(dependents, task)
		}
	}
	if len(dependents) == 0 {
		return []TeamTask{}, nil
	}

	now := time.Now().UnixMilli()
	updated := make([]TeamTask, 0, len(dependents))
	for _, dependent := range dependents {
		blockedBy := removeTaskID(dependent.BlockedBy, taskID)
		updatedAt := now

		task, err := manager.repo.UpdateTask(dependent.ID, TeamTaskPatch{
			BlockedBy: &blockedBy,
			UpdatedAt: &updatedAt,
		})
		if err != nil {
			return nil, err
		}

		updated = append(updated, task)
	}

	unblocked := make([]TeamTask, 0, len(updated))
	for _, task := range updated {
		if len(task.BlockedBy) == 0 {
			unblocked = append(unblocked, task)
		}
	}

	return unblocked, nil
}

func cloneTaskIDSlice(input []string) []string {
	if len(input) == 0 {
		return []string{}
	}

	cloned := make([]string, len(input))
	copy(cloned, input)
	return cloned
}

func taskIDsContain(taskIDs []string, target string) bool {
	for _, taskID := range taskIDs {
		if taskID == target {
			return true
		}
	}

	return false
}

func removeTaskID(taskIDs []string, target string) []string {
	filtered := make([]string, 0, len(taskIDs))
	for _, taskID := range taskIDs {
		if taskID != target {
			filtered = append(filtered, taskID)
		}
	}

	return filtered
}
