/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package services

import (
	cryptorand "crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// TODO(refactor-go): Replace the local preview type mirrors in this file with
// direct imports from golang/src/common/types/preview.go once that package can
// be imported without pulling in unrelated placeholder files.
type PreviewContentType string

const (
	PreviewContentTypeMarkdown PreviewContentType = "markdown"
	PreviewContentTypeDiff     PreviewContentType = "diff"
	PreviewContentTypeCode     PreviewContentType = "code"
	PreviewContentTypeHTML     PreviewContentType = "html"
	PreviewContentTypePDF      PreviewContentType = "pdf"
	PreviewContentTypePPT      PreviewContentType = "ppt"
	PreviewContentTypeWord     PreviewContentType = "word"
	PreviewContentTypeExcel    PreviewContentType = "excel"
	PreviewContentTypeImage    PreviewContentType = "image"
	PreviewContentTypeURL      PreviewContentType = "url"
)

type PreviewHistoryTarget struct {
	ContentType    PreviewContentType `json:"contentType"`
	FilePath       *string            `json:"filePath,omitempty"`
	Workspace      *string            `json:"workspace,omitempty"`
	FileName       *string            `json:"fileName,omitempty"`
	Title          *string            `json:"title,omitempty"`
	Language       *string            `json:"language,omitempty"`
	ConversationID *string            `json:"conversationId,omitempty"`
}

type PreviewSnapshotInfo struct {
	ID          string             `json:"id"`
	Label       string             `json:"label"`
	CreatedAt   int64              `json:"createdAt"`
	Size        int                `json:"size"`
	ContentType PreviewContentType `json:"contentType"`
	FileName    *string            `json:"fileName,omitempty"`
	FilePath    *string            `json:"filePath,omitempty"`
}

type PreviewHistoryContentResult struct {
	Snapshot PreviewSnapshotInfo `json:"snapshot"`
	Content  string              `json:"content"`
}

type previewHistorySystemDir struct {
	CacheDir string `json:"cacheDir"`
}

type storedSnapshot struct {
	ID          string             `json:"id"`
	Label       string             `json:"label"`
	CreatedAt   int64              `json:"createdAt"`
	Size        int                `json:"size"`
	ContentType PreviewContentType `json:"contentType"`
	FileName    *string            `json:"fileName,omitempty"`
	FilePath    *string            `json:"filePath,omitempty"`
	StoragePath string             `json:"storagePath"`
}

type previewHistoryIndex struct {
	Identity string               `json:"identity"`
	Target   PreviewHistoryTarget `json:"target"`
	Versions []storedSnapshot     `json:"versions"`
}

const (
	previewHistoryFolderName           = "preview-history"
	previewHistoryIndexFileName        = "index.json"
	previewHistoryMaxVersionsPerTarget = 50
)

// previewHistoryServiceGetSystemDir is the direct dependency edge to the Go
// mirror of process/utils.GetSystemDir(). This file does not implement a local
// shim for that runtime and keeps the unresolved dependency explicit.
var previewHistoryServiceGetSystemDir func() previewHistorySystemDir

// PreviewHistoryService mirrors src/process/services/previewHistoryService.ts.
type PreviewHistoryService struct{}

// PreviewHistoryServiceSingleton mirrors the exported TS singleton
// `previewHistoryService`.
var PreviewHistoryServiceSingleton = NewPreviewHistoryService()

func NewPreviewHistoryService() *PreviewHistoryService {
	return &PreviewHistoryService{}
}

func (service *PreviewHistoryService) getBaseDir() (string, error) {
	if previewHistoryServiceGetSystemDir == nil {
		return "", previewHistoryServiceTodo(
			"wire process/utils.GetSystemDir().CacheDir before using PreviewHistoryService",
		)
	}

	systemDir := previewHistoryServiceGetSystemDir()
	if strings.TrimSpace(systemDir.CacheDir) == "" {
		return "", previewHistoryServiceTodo(
			"process/utils.GetSystemDir().CacheDir returned an empty value in PreviewHistoryService",
		)
	}

	return filepath.Join(systemDir.CacheDir, previewHistoryFolderName), nil
}

func (service *PreviewHistoryService) ensureDir(targetDir string) error {
	return os.MkdirAll(targetDir, 0o755)
}

func (service *PreviewHistoryService) buildIdentity(target PreviewHistoryTarget) (string, string) {
	keyParts := make([]string, 0, 7)
	keyParts = previewHistoryAppendKeyPart(keyParts, "path", target.FilePath)
	keyParts = previewHistoryAppendKeyPart(keyParts, "workspace", target.Workspace)
	keyParts = previewHistoryAppendKeyPart(keyParts, "file", target.FileName)
	keyParts = previewHistoryAppendKeyPart(keyParts, "title", target.Title)
	keyParts = previewHistoryAppendKeyPart(keyParts, "lang", target.Language)
	keyParts = previewHistoryAppendKeyPart(keyParts, "conversation", target.ConversationID)
	keyParts = append(keyParts, "type:"+string(target.ContentType))

	identity := strings.Join(keyParts, "|")
	if identity == "" {
		identity = "anonymous|" + string(target.ContentType)
	}

	digestBytes := sha1.Sum([]byte(identity))
	digest := hex.EncodeToString(digestBytes[:])
	return identity, digest
}

func (service *PreviewHistoryService) readIndex(
	targetDir string,
	identity string,
	target PreviewHistoryTarget,
) (previewHistoryIndex, error) {
	if err := service.ensureDir(targetDir); err != nil {
		return previewHistoryIndex{}, err
	}

	indexPath := filepath.Join(targetDir, previewHistoryIndexFileName)
	content, err := os.ReadFile(indexPath)
	if err != nil {
		return previewHistoryIndex{
			Identity: identity,
			Target:   target,
			Versions: []storedSnapshot{},
		}, nil
	}

	var parsed previewHistoryIndex
	if err := json.Unmarshal(content, &parsed); err != nil {
		return previewHistoryIndex{
			Identity: identity,
			Target:   target,
			Versions: []storedSnapshot{},
		}, nil
	}

	if parsed.Versions == nil {
		parsed.Versions = []storedSnapshot{}
	}

	return parsed, nil
}

func (service *PreviewHistoryService) writeIndex(targetDir string, index previewHistoryIndex) error {
	if err := service.ensureDir(targetDir); err != nil {
		return err
	}

	indexPath := filepath.Join(targetDir, previewHistoryIndexFileName)
	encoded, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(indexPath, encoded, 0o644)
}

func (service *PreviewHistoryService) getSnapshotFileName(snapshotID string) string {
	return snapshotID + ".md"
}

func (service *PreviewHistoryService) createSnapshotInfo(params struct {
	SnapshotID   string
	Content      string
	CreatedAt    int64
	Target       PreviewHistoryTarget
	RelativePath string
}) storedSnapshot {
	return storedSnapshot{
		ID:          params.SnapshotID,
		Label:       time.UnixMilli(params.CreatedAt).UTC().Format("2006-01-02T15:04:05.000Z"),
		CreatedAt:   params.CreatedAt,
		Size:        len([]byte(params.Content)),
		ContentType: params.Target.ContentType,
		FileName:    params.Target.FileName,
		FilePath:    params.Target.FilePath,
		StoragePath: params.RelativePath,
	}
}

func (service *PreviewHistoryService) normalizeSnapshot(snapshot storedSnapshot) PreviewSnapshotInfo {
	return PreviewSnapshotInfo{
		ID:          snapshot.ID,
		Label:       snapshot.Label,
		CreatedAt:   snapshot.CreatedAt,
		Size:        snapshot.Size,
		ContentType: snapshot.ContentType,
		FileName:    snapshot.FileName,
		FilePath:    snapshot.FilePath,
	}
}

// List mirrors previewHistoryService.list().
func (service *PreviewHistoryService) List(target PreviewHistoryTarget) ([]PreviewSnapshotInfo, error) {
	baseDir, err := service.getBaseDir()
	if err != nil {
		return nil, err
	}

	identity, digest := service.buildIdentity(target)
	targetDir := filepath.Join(baseDir, digest)
	index, err := service.readIndex(targetDir, identity, target)
	if err != nil {
		return nil, err
	}

	result := make([]PreviewSnapshotInfo, 0, len(index.Versions))
	for _, snapshot := range index.Versions {
		result = append(result, service.normalizeSnapshot(snapshot))
	}

	return result, nil
}

// Save mirrors previewHistoryService.save().
func (service *PreviewHistoryService) Save(target PreviewHistoryTarget, content string) (PreviewSnapshotInfo, error) {
	baseDir, err := service.getBaseDir()
	if err != nil {
		return PreviewSnapshotInfo{}, err
	}

	if err := service.ensureDir(baseDir); err != nil {
		return PreviewSnapshotInfo{}, err
	}

	identity, digest := service.buildIdentity(target)
	targetDir := filepath.Join(baseDir, digest)
	index, err := service.readIndex(targetDir, identity, target)
	if err != nil {
		return PreviewSnapshotInfo{}, err
	}

	createdAt := time.Now().UnixMilli()
	snapshotID := fmt.Sprintf("%d-%s", createdAt, previewHistoryRandomBase36(6))
	fileName := service.getSnapshotFileName(snapshotID)
	snapshotPath := filepath.Join(targetDir, fileName)

	if err := os.WriteFile(snapshotPath, []byte(content), 0o644); err != nil {
		return PreviewSnapshotInfo{}, err
	}

	relativePath, err := filepath.Rel(baseDir, snapshotPath)
	if err != nil {
		return PreviewSnapshotInfo{}, err
	}

	stored := service.createSnapshotInfo(struct {
		SnapshotID   string
		Content      string
		CreatedAt    int64
		Target       PreviewHistoryTarget
		RelativePath string
	}{
		SnapshotID:   snapshotID,
		Content:      content,
		CreatedAt:    createdAt,
		Target:       target,
		RelativePath: relativePath,
	})

	index.Versions = append([]storedSnapshot{stored}, index.Versions...)

	for len(index.Versions) > previewHistoryMaxVersionsPerTarget {
		removed := index.Versions[len(index.Versions)-1]
		index.Versions = index.Versions[:len(index.Versions)-1]

		obsoletePath := filepath.Join(baseDir, removed.StoragePath)
		_ = os.Remove(obsoletePath)
	}

	if err := service.writeIndex(targetDir, index); err != nil {
		return PreviewSnapshotInfo{}, err
	}

	return service.normalizeSnapshot(stored), nil
}

// GetContent mirrors previewHistoryService.getContent().
func (service *PreviewHistoryService) GetContent(
	target PreviewHistoryTarget,
	snapshotID string,
) (*PreviewHistoryContentResult, error) {
	baseDir, err := service.getBaseDir()
	if err != nil {
		return nil, err
	}

	identity, digest := service.buildIdentity(target)
	targetDir := filepath.Join(baseDir, digest)
	index, err := service.readIndex(targetDir, identity, target)
	if err != nil {
		return nil, err
	}

	for _, snapshot := range index.Versions {
		if snapshot.ID != snapshotID {
			continue
		}

		absolutePath := filepath.Join(baseDir, snapshot.StoragePath)
		content, err := os.ReadFile(absolutePath)
		if err != nil {
			return nil, err
		}

		return &PreviewHistoryContentResult{
			Snapshot: service.normalizeSnapshot(snapshot),
			Content:  string(content),
		}, nil
	}

	return nil, nil
}

func previewHistoryAppendKeyPart(parts []string, prefix string, value *string) []string {
	if value == nil || *value == "" {
		return parts
	}

	return append(parts, prefix+":"+*value)
}

func previewHistoryRandomBase36(length int) string {
	if length <= 0 {
		return ""
	}

	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"

	randomBytes := make([]byte, length)
	if _, err := cryptorand.Read(randomBytes); err != nil {
		return strings.Repeat("0", length)
	}

	result := make([]byte, length)
	for index, value := range randomBytes {
		result[index] = alphabet[int(value)%len(alphabet)]
	}

	return string(result)
}

func previewHistoryServiceTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
