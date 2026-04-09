/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"fmt"

	"ditto-golang/src/common/adapter"
)

var _ = adapter.PreviewHistory

// previewHistoryBridgeService mirrors ../services/previewHistoryService.ts.
//
// TODO(refactor-go): Wire the Go mirror of process/services/previewHistoryService
// into this variable once golang/src/process/services/previewHistoryService.go
// exposes stable exported entry points. This file intentionally keeps only the
// direct provider registration and external call edge, without adding a local
// shim for the missing service implementation.
var previewHistoryBridgeService struct {
	List func(target adapter.PreviewHistoryTarget) ([]adapter.PreviewSnapshotInfo, error)
	Save func(
		target adapter.PreviewHistoryTarget,
		content string,
	) (adapter.PreviewSnapshotInfo, error)
}

// InitPreviewHistoryBridge mirrors src/process/bridge/previewHistoryBridge.ts.
//
// TODO(refactor-go): Register adapter.PreviewHistory.GetContent.Provider once
// common/adapter/ipcBridge.go exports iPreviewContentResult, or an equivalent
// public response type. The TS bridge returns null when no snapshot content is
// found, but this file cannot safely mirror that handler while the Go adapter
// response type remains unexported.
func InitPreviewHistoryBridge() {
	adapter.PreviewHistory.List.Provider(func(request struct {
		Target adapter.PreviewHistoryTarget `json:"target"`
	}) ([]adapter.PreviewSnapshotInfo, error) {
		if previewHistoryBridgeService.List == nil {
			return nil, fmt.Errorf(
				"TODO(refactor-go): wire process/services/previewHistoryService.list before using preview-history.list",
			)
		}

		return previewHistoryBridgeService.List(request.Target)
	})

	adapter.PreviewHistory.Save.Provider(func(request struct {
		Target  adapter.PreviewHistoryTarget `json:"target"`
		Content string                       `json:"content"`
	}) (adapter.PreviewSnapshotInfo, error) {
		if previewHistoryBridgeService.Save == nil {
			return adapter.PreviewSnapshotInfo{}, fmt.Errorf(
				"TODO(refactor-go): wire process/services/previewHistoryService.save before using preview-history.save",
			)
		}

		return previewHistoryBridgeService.Save(request.Target, request.Content)
	})
}
