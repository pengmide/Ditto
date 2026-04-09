/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"ditto-golang/src/common/adapter"
	processServices "ditto-golang/src/process/services"
)

// TODO(refactor-go): Export NewWorkspaceSnapshotService() and
// CleanupStaleSnapshots() from golang/src/process/services/WorkspaceSnapshotService.go.
// This bridge intentionally keeps only the direct IPC registration and service
// calls from src/process/bridge/workspaceSnapshotBridge.ts.
var workspaceSnapshotBridgeSnapshotService = processServices.NewWorkspaceSnapshotService()

// InitWorkspaceSnapshotBridge mirrors
// src/process/bridge/workspaceSnapshotBridge.ts.
func InitWorkspaceSnapshotBridge() {
	// Fire-and-forget: clean up leftover snapshot dirs from previous sessions.
	go func() {
		// TODO(refactor-go): Wire process/services.CleanupStaleSnapshots().
		_ = processServices.CleanupStaleSnapshots()
	}()

	adapter.FileSnapshot.Init.Provider(func(request struct {
		Workspace string `json:"workspace"`
	}) (adapter.SnapshotInfo, error) {
		return workspaceSnapshotBridgeSnapshotService.Init(request.Workspace)
	})

	adapter.FileSnapshot.Compare.Provider(func(request struct {
		Workspace string `json:"workspace"`
	}) (adapter.CompareResult, error) {
		return workspaceSnapshotBridgeSnapshotService.Compare(request.Workspace)
	})

	adapter.FileSnapshot.GetBaselineContent.Provider(func(request struct {
		Workspace string `json:"workspace"`
		FilePath  string `json:"filePath"`
	}) (*string, error) {
		return workspaceSnapshotBridgeSnapshotService.GetBaselineContent(
			request.Workspace,
			request.FilePath,
		)
	})

	adapter.FileSnapshot.GetInfo.Provider(func(request struct {
		Workspace string `json:"workspace"`
	}) (adapter.SnapshotInfo, error) {
		return workspaceSnapshotBridgeSnapshotService.GetInfo(request.Workspace)
	})

	adapter.FileSnapshot.Dispose.Provider(func(request struct {
		Workspace string `json:"workspace"`
	}) (struct{}, error) {
		return struct{}{}, workspaceSnapshotBridgeSnapshotService.Dispose(request.Workspace)
	})

	adapter.FileSnapshot.StageFile.Provider(func(request struct {
		Workspace string `json:"workspace"`
		FilePath  string `json:"filePath"`
	}) (struct{}, error) {
		return struct{}{}, workspaceSnapshotBridgeSnapshotService.StageFile(
			request.Workspace,
			request.FilePath,
		)
	})

	adapter.FileSnapshot.StageAll.Provider(func(request struct {
		Workspace string `json:"workspace"`
	}) (struct{}, error) {
		return struct{}{}, workspaceSnapshotBridgeSnapshotService.StageAll(request.Workspace)
	})

	adapter.FileSnapshot.UnstageFile.Provider(func(request struct {
		Workspace string `json:"workspace"`
		FilePath  string `json:"filePath"`
	}) (struct{}, error) {
		return struct{}{}, workspaceSnapshotBridgeSnapshotService.UnstageFile(
			request.Workspace,
			request.FilePath,
		)
	})

	adapter.FileSnapshot.UnstageAll.Provider(func(request struct {
		Workspace string `json:"workspace"`
	}) (struct{}, error) {
		return struct{}{}, workspaceSnapshotBridgeSnapshotService.UnstageAll(request.Workspace)
	})

	adapter.FileSnapshot.DiscardFile.Provider(func(request struct {
		Workspace string                      `json:"workspace"`
		FilePath  string                      `json:"filePath"`
		Operation adapter.FileChangeOperation `json:"operation"`
	}) (struct{}, error) {
		return struct{}{}, workspaceSnapshotBridgeSnapshotService.DiscardFile(
			request.Workspace,
			request.FilePath,
			request.Operation,
		)
	})

	adapter.FileSnapshot.ResetFile.Provider(func(request struct {
		Workspace string                      `json:"workspace"`
		FilePath  string                      `json:"filePath"`
		Operation adapter.FileChangeOperation `json:"operation"`
	}) (struct{}, error) {
		return struct{}{}, workspaceSnapshotBridgeSnapshotService.ResetFile(
			request.Workspace,
			request.FilePath,
			request.Operation,
		)
	})

	adapter.FileSnapshot.GetBranches.Provider(func(request struct {
		Workspace string `json:"workspace"`
	}) ([]string, error) {
		return workspaceSnapshotBridgeSnapshotService.GetBranches(request.Workspace)
	})
}

// DisposeAllSnapshots cleans up all snapshots on app exit.
func DisposeAllSnapshots() error {
	return workspaceSnapshotBridgeSnapshotService.DisposeAll()
}
