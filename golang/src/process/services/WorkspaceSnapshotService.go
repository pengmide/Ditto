/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package services

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"ditto-golang/src/common/adapter"
	commonTypes "ditto-golang/src/common/types"
)

const workspaceSnapshotDefaultGitignore = "node_modules/\n.git/\n*.lock\n"

type workspaceSnapshotState struct {
	mode             commonTypes.SnapshotMode
	workspacePath    string
	gitdir           string
	baselineRef      string
	branch           *string
	createdGitignore bool
}

type workspaceSnapshotExecResult struct {
	stdout string
	stderr string
}

// WorkspaceSnapshotService mirrors src/process/services/WorkspaceSnapshotService.ts.
type WorkspaceSnapshotService struct {
	snapshots map[string]*workspaceSnapshotState
}

// NewWorkspaceSnapshotService creates a new snapshot service instance.
func NewWorkspaceSnapshotService() *WorkspaceSnapshotService {
	return &WorkspaceSnapshotService{
		snapshots: make(map[string]*workspaceSnapshotState),
	}
}

// CleanupStaleSnapshots removes leftover snapshot gitdirs from previous runs.
func CleanupStaleSnapshots() error {
	tmpdir := os.TempDir()
	entries, err := os.ReadDir(tmpdir)
	if err != nil {
		return nil
	}

	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "aionui-snapshot-") {
			_ = os.RemoveAll(filepath.Join(tmpdir, entry.Name()))
		}
	}

	return nil
}

// Init initializes snapshot tracking for a workspace.
func (service *WorkspaceSnapshotService) Init(workspacePath string) (adapter.SnapshotInfo, error) {
	service.ensureSnapshotsMap()

	if _, exists := service.snapshots[workspacePath]; exists {
		if err := service.Dispose(workspacePath); err != nil {
			return adapter.SnapshotInfo{
				Mode:   commonTypes.SnapshotModeSnapshot,
				Branch: nil,
			}, err
		}
	}

	stat, err := os.Stat(workspacePath)
	if err != nil || !stat.IsDir() {
		return adapter.SnapshotInfo{
			Mode:   commonTypes.SnapshotModeSnapshot,
			Branch: nil,
		}, nil
	}

	mode := service.detectMode(workspacePath)
	if mode == commonTypes.SnapshotModeGitRepo {
		return service.initGitRepo(workspacePath)
	}

	return service.initSnapshot(workspacePath)
}

// Compare compares current workspace contents with the saved baseline.
func (service *WorkspaceSnapshotService) Compare(workspacePath string) (adapter.CompareResult, error) {
	service.ensureSnapshotsMap()

	state := service.snapshots[workspacePath]
	if state == nil {
		return adapter.CompareResult{
			Staged:   []commonTypes.FileChangeInfo{},
			Unstaged: []commonTypes.FileChangeInfo{},
		}, nil
	}

	if state.mode == commonTypes.SnapshotModeGitRepo {
		return service.compareGitRepo(workspacePath)
	}

	return service.compareSnapshot(state)
}

// GetBaselineContent returns the baseline file content when available.
func (service *WorkspaceSnapshotService) GetBaselineContent(workspacePath string, filePath string) (*string, error) {
	service.ensureSnapshotsMap()

	state := service.snapshots[workspacePath]
	if state == nil {
		return nil, nil
	}

	gitArgs := []string{}
	if state.mode == commonTypes.SnapshotModeSnapshot {
		gitArgs = service.gitArgs(state)
	}

	result, err := workspaceSnapshotExecFile(
		workspacePath,
		"git",
		append(gitArgs, "show", fmt.Sprintf("HEAD:%s", filePath))...,
	)
	if err != nil {
		return nil, nil
	}

	return workspaceSnapshotStringPointer(result.stdout), nil
}

// GetInfo returns current snapshot metadata for a workspace.
func (service *WorkspaceSnapshotService) GetInfo(workspacePath string) (adapter.SnapshotInfo, error) {
	service.ensureSnapshotsMap()

	state := service.snapshots[workspacePath]
	if state == nil {
		return adapter.SnapshotInfo{
			Mode:   commonTypes.SnapshotModeSnapshot,
			Branch: nil,
		}, nil
	}

	return adapter.SnapshotInfo{
		Mode:   state.mode,
		Branch: workspaceSnapshotCloneStringPtr(state.branch),
	}, nil
}

// GetBranches lists local branches for git-repo mode.
func (service *WorkspaceSnapshotService) GetBranches(workspacePath string) ([]string, error) {
	service.ensureSnapshotsMap()

	state := service.snapshots[workspacePath]
	if state == nil || state.mode != commonTypes.SnapshotModeGitRepo {
		return []string{}, nil
	}

	result, err := workspaceSnapshotExecFile(
		workspacePath,
		"git",
		"branch",
		"--format=%(refname:short)",
	)
	if err != nil {
		return nil, err
	}

	branches := make([]string, 0)
	for _, branch := range strings.Split(result.stdout, "\n") {
		trimmed := strings.TrimSpace(branch)
		if trimmed != "" {
			branches = append(branches, trimmed)
		}
	}

	return branches, nil
}

// StageFile stages a single file in git-repo mode.
func (service *WorkspaceSnapshotService) StageFile(workspacePath string, filePath string) error {
	if err := service.ensureGitRepo(workspacePath); err != nil {
		return err
	}

	_, err := workspaceSnapshotExecFile(workspacePath, "git", "add", "--", filePath)
	return err
}

// StageAll stages all workspace changes in git-repo mode.
func (service *WorkspaceSnapshotService) StageAll(workspacePath string) error {
	if err := service.ensureGitRepo(workspacePath); err != nil {
		return err
	}

	_, err := workspaceSnapshotExecFile(workspacePath, "git", "add", "-A")
	return err
}

// UnstageFile removes a single file from the index in git-repo mode.
func (service *WorkspaceSnapshotService) UnstageFile(workspacePath string, filePath string) error {
	if err := service.ensureGitRepo(workspacePath); err != nil {
		return err
	}

	_, err := workspaceSnapshotExecFile(workspacePath, "git", "restore", "--staged", "--", filePath)
	return err
}

// UnstageAll removes all staged changes from the index in git-repo mode.
func (service *WorkspaceSnapshotService) UnstageAll(workspacePath string) error {
	if err := service.ensureGitRepo(workspacePath); err != nil {
		return err
	}

	_, err := workspaceSnapshotExecFile(workspacePath, "git", "restore", "--staged", ".")
	return err
}

// DiscardFile discards a file change in git-repo mode.
func (service *WorkspaceSnapshotService) DiscardFile(
	workspacePath string,
	filePath string,
	operation adapter.FileChangeOperation,
) error {
	if err := service.ensureGitRepo(workspacePath); err != nil {
		return err
	}

	if operation == commonTypes.FileChangeOperationCreate {
		_ = os.Remove(filepath.Join(workspacePath, filePath))
		return nil
	}

	_, err := workspaceSnapshotExecFile(workspacePath, "git", "checkout", "HEAD", "--", filePath)
	return err
}

// ResetFile resets a file back to the snapshot baseline in snapshot mode.
func (service *WorkspaceSnapshotService) ResetFile(
	workspacePath string,
	filePath string,
	operation adapter.FileChangeOperation,
) error {
	service.ensureSnapshotsMap()

	state := service.snapshots[workspacePath]
	if state == nil || state.mode != commonTypes.SnapshotModeSnapshot {
		return nil
	}

	fullPath := filepath.Join(workspacePath, filePath)
	if operation == commonTypes.FileChangeOperationCreate {
		_ = os.Remove(fullPath)
		return nil
	}

	content, err := service.GetBaselineContent(workspacePath, filePath)
	if err != nil {
		return err
	}
	if content == nil {
		return nil
	}

	_ = os.MkdirAll(filepath.Dir(fullPath), 0o755)
	return os.WriteFile(fullPath, []byte(*content), 0o644)
}

// Dispose disposes one workspace snapshot state and any temp gitdir.
func (service *WorkspaceSnapshotService) Dispose(workspacePath string) error {
	service.ensureSnapshotsMap()

	state := service.snapshots[workspacePath]
	if state == nil {
		return nil
	}

	if state.mode == commonTypes.SnapshotModeSnapshot {
		_ = os.RemoveAll(state.gitdir)
		if state.createdGitignore {
			_ = os.Remove(filepath.Join(state.workspacePath, ".gitignore"))
		}
	}

	delete(service.snapshots, workspacePath)
	return nil
}

// DisposeAll disposes all tracked workspace snapshots.
func (service *WorkspaceSnapshotService) DisposeAll() error {
	service.ensureSnapshotsMap()

	workspaces := make([]string, 0, len(service.snapshots))
	for workspacePath := range service.snapshots {
		workspaces = append(workspaces, workspacePath)
	}

	for _, workspacePath := range workspaces {
		if err := service.Dispose(workspacePath); err != nil {
			return err
		}
	}

	return nil
}

func (service *WorkspaceSnapshotService) gitArgs(state *workspaceSnapshotState) []string {
	return []string{
		fmt.Sprintf("--git-dir=%s", state.gitdir),
		fmt.Sprintf("--work-tree=%s", state.workspacePath),
	}
}

func (service *WorkspaceSnapshotService) ensureGitRepo(workspacePath string) error {
	service.ensureSnapshotsMap()

	state := service.snapshots[workspacePath]
	if state == nil || state.mode != commonTypes.SnapshotModeGitRepo {
		return fmt.Errorf("Git operations are only available in git-repo mode")
	}

	return nil
}

func (service *WorkspaceSnapshotService) detectMode(workspacePath string) commonTypes.SnapshotMode {
	_, err := workspaceSnapshotExecFile(workspacePath, "git", "rev-parse", "--git-dir")
	if err != nil {
		return commonTypes.SnapshotModeSnapshot
	}

	return commonTypes.SnapshotModeGitRepo
}

func (service *WorkspaceSnapshotService) initGitRepo(workspacePath string) (adapter.SnapshotInfo, error) {
	service.ensureSnapshotsMap()

	gitdir := filepath.Join(workspacePath, ".git")

	var branch *string
	branchResult, branchErr := workspaceSnapshotExecFile(
		workspacePath,
		"git",
		"rev-parse",
		"--abbrev-ref",
		"HEAD",
	)
	if branchErr == nil {
		trimmedBranch := strings.TrimSpace(branchResult.stdout)
		if trimmedBranch != "" {
			branch = workspaceSnapshotStringPointer(trimmedBranch)
		}
	}

	baselineRef := "HEAD"
	baselineResult, baselineErr := workspaceSnapshotExecFile(workspacePath, "git", "rev-parse", "HEAD")
	if baselineErr == nil {
		trimmedBaseline := strings.TrimSpace(baselineResult.stdout)
		if trimmedBaseline != "" {
			baselineRef = trimmedBaseline
		}
	}

	service.snapshots[workspacePath] = &workspaceSnapshotState{
		mode:             commonTypes.SnapshotModeGitRepo,
		workspacePath:    workspacePath,
		gitdir:           gitdir,
		baselineRef:      baselineRef,
		branch:           workspaceSnapshotCloneStringPtr(branch),
		createdGitignore: false,
	}

	return adapter.SnapshotInfo{
		Mode:   commonTypes.SnapshotModeGitRepo,
		Branch: workspaceSnapshotCloneStringPtr(branch),
	}, nil
}

func (service *WorkspaceSnapshotService) initSnapshot(workspacePath string) (adapter.SnapshotInfo, error) {
	service.ensureSnapshotsMap()

	gitignorePath := filepath.Join(workspacePath, ".gitignore")
	createdGitignore := false

	if _, err := os.Stat(gitignorePath); err != nil {
		if writeErr := os.WriteFile(gitignorePath, []byte(workspaceSnapshotDefaultGitignore), 0o644); writeErr != nil {
			return adapter.SnapshotInfo{
				Mode:   commonTypes.SnapshotModeSnapshot,
				Branch: nil,
			}, writeErr
		}
		createdGitignore = true
	}

	gitdir, err := service.createWorkingTreeSnapshot(workspacePath)
	if err != nil {
		if createdGitignore {
			_ = os.Remove(gitignorePath)
		}

		return adapter.SnapshotInfo{
			Mode:   commonTypes.SnapshotModeSnapshot,
			Branch: nil,
		}, nil
	}

	gitArgs := service.gitArgs(&workspaceSnapshotState{
		gitdir:        gitdir,
		workspacePath: workspacePath,
	})

	oidResult, oidErr := workspaceSnapshotExecFile(
		workspacePath,
		"git",
		append(gitArgs, "rev-parse", "HEAD")...,
	)
	if oidErr != nil {
		return adapter.SnapshotInfo{
			Mode:   commonTypes.SnapshotModeSnapshot,
			Branch: nil,
		}, oidErr
	}

	service.snapshots[workspacePath] = &workspaceSnapshotState{
		mode:             commonTypes.SnapshotModeSnapshot,
		workspacePath:    workspacePath,
		gitdir:           gitdir,
		baselineRef:      strings.TrimSpace(oidResult.stdout),
		branch:           nil,
		createdGitignore: createdGitignore,
	}

	return adapter.SnapshotInfo{
		Mode:   commonTypes.SnapshotModeSnapshot,
		Branch: nil,
	}, nil
}

func (service *WorkspaceSnapshotService) compareGitRepo(workspacePath string) (adapter.CompareResult, error) {
	result, err := workspaceSnapshotExecFile(workspacePath, "git", "status", "--porcelain")
	if err != nil {
		return adapter.CompareResult{}, err
	}

	staged := make([]commonTypes.FileChangeInfo, 0)
	unstaged := make([]commonTypes.FileChangeInfo, 0)

	for _, line := range strings.Split(result.stdout, "\n") {
		if line == "" || len(line) < 3 {
			continue
		}

		x := line[0]
		y := line[1]
		filePath := line[3:]

		makeInfo := func(operation commonTypes.FileChangeOperation) commonTypes.FileChangeInfo {
			return commonTypes.FileChangeInfo{
				RelativePath: filePath,
				FilePath:     filepath.Join(workspacePath, filePath),
				Operation:    operation,
			}
		}

		if x == 'M' {
			staged = append(staged, makeInfo(commonTypes.FileChangeOperationModify))
		} else if x == 'A' {
			staged = append(staged, makeInfo(commonTypes.FileChangeOperationCreate))
		} else if x == 'D' {
			staged = append(staged, makeInfo(commonTypes.FileChangeOperationDelete))
		} else if x == 'R' {
			staged = append(staged, makeInfo(commonTypes.FileChangeOperationModify))
		}

		if y == 'M' {
			unstaged = append(unstaged, makeInfo(commonTypes.FileChangeOperationModify))
		} else if y == 'D' {
			unstaged = append(unstaged, makeInfo(commonTypes.FileChangeOperationDelete))
		}

		if x == '?' && y == '?' {
			unstaged = append(unstaged, makeInfo(commonTypes.FileChangeOperationCreate))
		}
	}

	return adapter.CompareResult{
		Staged:   staged,
		Unstaged: unstaged,
	}, nil
}

func (service *WorkspaceSnapshotService) compareSnapshot(state *workspaceSnapshotState) (adapter.CompareResult, error) {
	gitArgs := service.gitArgs(state)
	changes := make([]commonTypes.FileChangeInfo, 0)

	diffResult, err := workspaceSnapshotExecFile(
		state.workspacePath,
		"git",
		append(gitArgs, "diff", "--name-status", state.baselineRef)...,
	)
	if err != nil {
		return adapter.CompareResult{}, err
	}

	for _, line := range strings.Split(diffResult.stdout, "\n") {
		if line == "" || len(line) < 2 {
			continue
		}

		status := line[0]
		filePath := line[2:]

		if status == 'M' {
			changes = append(changes, commonTypes.FileChangeInfo{
				RelativePath: filePath,
				FilePath:     filepath.Join(state.workspacePath, filePath),
				Operation:    commonTypes.FileChangeOperationModify,
			})
		} else if status == 'D' {
			changes = append(changes, commonTypes.FileChangeInfo{
				RelativePath: filePath,
				FilePath:     filepath.Join(state.workspacePath, filePath),
				Operation:    commonTypes.FileChangeOperationDelete,
			})
		} else if status == 'A' {
			changes = append(changes, commonTypes.FileChangeInfo{
				RelativePath: filePath,
				FilePath:     filepath.Join(state.workspacePath, filePath),
				Operation:    commonTypes.FileChangeOperationCreate,
			})
		}
	}

	untrackedResult, err := workspaceSnapshotExecFile(
		state.workspacePath,
		"git",
		append(gitArgs, "ls-files", "--others", "--exclude-standard")...,
	)
	if err != nil {
		return adapter.CompareResult{}, err
	}

	for _, filePath := range strings.Split(untrackedResult.stdout, "\n") {
		if filePath == "" {
			continue
		}

		changes = append(changes, commonTypes.FileChangeInfo{
			RelativePath: filePath,
			FilePath:     filepath.Join(state.workspacePath, filePath),
			Operation:    commonTypes.FileChangeOperationCreate,
		})
	}

	return adapter.CompareResult{
		Staged:   []commonTypes.FileChangeInfo{},
		Unstaged: changes,
	}, nil
}

func (service *WorkspaceSnapshotService) createWorkingTreeSnapshot(workspacePath string) (string, error) {
	gitdir := filepath.Join(
		os.TempDir(),
		fmt.Sprintf(
			"aionui-snapshot-%d-%s",
			time.Now().UnixMilli(),
			workspaceSnapshotRandomSuffix(6),
		),
	)

	gitArgs := []string{
		fmt.Sprintf("--git-dir=%s", gitdir),
		fmt.Sprintf("--work-tree=%s", workspacePath),
	}

	if _, err := workspaceSnapshotExecFile("", "git", "init", "--bare", gitdir); err != nil {
		return "", err
	}

	addResult, addErr := workspaceSnapshotExecFile(
		workspacePath,
		"git",
		append(gitArgs, "add", "--ignore-errors", ".")...,
	)
	if addErr != nil {
		if !strings.Contains(addResult.stderr, "Permission denied") &&
			!strings.Contains(addResult.stderr, "unable to index file") {
			return "", addErr
		}
	}

	_, commitErr := workspaceSnapshotExecFile(
		workspacePath,
		"git",
		append(
			gitArgs,
			"-c",
			"user.name=AionUI",
			"-c",
			"user.email=snapshot@aionui.local",
			"commit",
			"--allow-empty",
			"-m",
			"baseline",
		)...,
	)
	if commitErr != nil {
		return "", commitErr
	}

	return gitdir, nil
}

func (service *WorkspaceSnapshotService) ensureSnapshotsMap() {
	if service.snapshots == nil {
		service.snapshots = make(map[string]*workspaceSnapshotState)
	}
}

func workspaceSnapshotExecFile(cwd string, file string, args ...string) (workspaceSnapshotExecResult, error) {
	command := exec.Command(file, args...)
	if cwd != "" {
		command.Dir = cwd
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer

	command.Stdout = &stdout
	command.Stderr = &stderr

	err := command.Run()
	result := workspaceSnapshotExecResult{
		stdout: stdout.String(),
		stderr: stderr.String(),
	}

	if err != nil {
		trimmedStderr := strings.TrimSpace(result.stderr)
		if trimmedStderr != "" {
			return result, fmt.Errorf("%w: %s", err, trimmedStderr)
		}
		return result, err
	}

	return result, nil
}

func workspaceSnapshotStringPointer(value string) *string {
	copied := value
	return &copied
}

func workspaceSnapshotCloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	return workspaceSnapshotStringPointer(*value)
}

func workspaceSnapshotRandomSuffix(length int) string {
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"

	random := rand.New(rand.NewSource(time.Now().UnixNano()))
	builder := strings.Builder{}
	builder.Grow(length)

	for index := 0; index < length; index++ {
		builder.WriteByte(alphabet[random.Intn(len(alphabet))])
	}

	return builder.String()
}
