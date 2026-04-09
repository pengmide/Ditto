/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package types

type FileChangeOperation string

const (
	FileChangeOperationCreate FileChangeOperation = "create"
	FileChangeOperationModify FileChangeOperation = "modify"
	FileChangeOperationDelete FileChangeOperation = "delete"
)

type FileChangeInfo struct {
	FilePath     string              `json:"filePath"`
	RelativePath string              `json:"relativePath"`
	Operation    FileChangeOperation `json:"operation"`
}

type CompareResult struct {
	Staged   []FileChangeInfo `json:"staged"`
	Unstaged []FileChangeInfo `json:"unstaged"`
}

type SnapshotMode string

const (
	SnapshotModeGitRepo  SnapshotMode = "git-repo"
	SnapshotModeSnapshot SnapshotMode = "snapshot"
)

type SnapshotInfo struct {
	Mode   SnapshotMode `json:"mode"`
	Branch *string      `json:"branch,omitempty"`
}
