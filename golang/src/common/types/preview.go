/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package types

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

type RemoteImageFetchRequest struct {
	URL string `json:"url"`
}
