/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package update

type GitHubReleaseAsset struct {
	Name        string  `json:"name"`
	URL         string  `json:"url"`
	Size        int64   `json:"size"`
	ContentType *string `json:"contentType,omitempty"`
}

type UpdateReleaseInfo struct {
	TagName          string               `json:"tagName"`
	Version          string               `json:"version"`
	Name             *string              `json:"name,omitempty"`
	Body             *string              `json:"body,omitempty"`
	HTMLURL          string               `json:"htmlUrl"`
	PublishedAt      *string              `json:"publishedAt,omitempty"`
	Prerelease       bool                 `json:"prerelease"`
	Draft            bool                 `json:"draft"`
	Assets           []GitHubReleaseAsset `json:"assets"`
	RecommendedAsset *GitHubReleaseAsset  `json:"recommendedAsset,omitempty"`
}

type UpdateCheckResult struct {
	CurrentVersion  string             `json:"currentVersion"`
	UpdateAvailable bool               `json:"updateAvailable"`
	Latest          *UpdateReleaseInfo `json:"latest,omitempty"`
}

type UpdateCheckRequest struct {
	IncludePrerelease *bool `json:"includePrerelease,omitempty"`
	// Defaults to iOfficeAI/AionUi when omitted.
	Repo *string `json:"repo,omitempty"`
}

type UpdateDownloadRequest struct {
	URL      string  `json:"url"`
	FileName *string `json:"fileName,omitempty"`
}

type UpdateDownloadResult struct {
	DownloadID string `json:"downloadId"`
	FilePath   string `json:"filePath"`
}

type UpdateDownloadStatus string

const (
	UpdateDownloadStatusStarting    UpdateDownloadStatus = "starting"
	UpdateDownloadStatusDownloading UpdateDownloadStatus = "downloading"
	UpdateDownloadStatusCompleted   UpdateDownloadStatus = "completed"
	UpdateDownloadStatusError       UpdateDownloadStatus = "error"
	UpdateDownloadStatusCancelled   UpdateDownloadStatus = "cancelled"
)

type UpdateDownloadProgressEvent struct {
	DownloadID     string               `json:"downloadId"`
	Status         UpdateDownloadStatus `json:"status"`
	ReceivedBytes  int64                `json:"receivedBytes"`
	TotalBytes     *int64               `json:"totalBytes,omitempty"`
	Percent        *float64             `json:"percent,omitempty"`
	BytesPerSecond *int64               `json:"bytesPerSecond,omitempty"`
	FilePath       *string              `json:"filePath,omitempty"`
	Error          *string              `json:"error,omitempty"`
}

// Auto-updater status types (electron-updater).
type AutoUpdateStatusType string

const (
	AutoUpdateStatusTypeChecking     AutoUpdateStatusType = "checking"
	AutoUpdateStatusTypeAvailable    AutoUpdateStatusType = "available"
	AutoUpdateStatusTypeNotAvailable AutoUpdateStatusType = "not-available"
	AutoUpdateStatusTypeDownloading  AutoUpdateStatusType = "downloading"
	AutoUpdateStatusTypeDownloaded   AutoUpdateStatusType = "downloaded"
	AutoUpdateStatusTypeError        AutoUpdateStatusType = "error"
	AutoUpdateStatusTypeCancelled    AutoUpdateStatusType = "cancelled"
)

type AutoUpdateProgress struct {
	BytesPerSecond int64   `json:"bytesPerSecond"`
	Percent        float64 `json:"percent"`
	Transferred    int64   `json:"transferred"`
	Total          int64   `json:"total"`
}

type AutoUpdateStatus struct {
	Status       AutoUpdateStatusType `json:"status"`
	Version      *string              `json:"version,omitempty"`
	ReleaseDate  *string              `json:"releaseDate,omitempty"`
	ReleaseNotes *string              `json:"releaseNotes,omitempty"`
	Progress     *AutoUpdateProgress  `json:"progress,omitempty"`
	Error        *string              `json:"error,omitempty"`
}
