/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package config

import (
	"os"
	"regexp"
)

// AIONUITimestampSeparator mirrors
// src/common/config/constants.ts AIONUI_TIMESTAMP_SEPARATOR.
const AIONUITimestampSeparator = "_aionui_"

// AIONUIFilesMarker mirrors src/common/config/constants.ts AIONUI_FILES_MARKER.
const AIONUIFilesMarker = "[[AION_FILES]]"

// DefaultImageExtension mirrors
// src/common/config/constants.ts DEFAULT_IMAGE_EXTENSION.
const DefaultImageExtension = ".png"

// GoogleAuthProviderID mirrors
// src/common/config/constants.ts GOOGLE_AUTH_PROVIDER_ID.
const GoogleAuthProviderID = "google-auth-gemini"

var (
	// AIONUITimestampRegex mirrors
	// src/common/config/constants.ts AIONUI_TIMESTAMP_REGEX.
	AIONUITimestampRegex = regexp.MustCompile(`_aionui_\d{13}(\.\w+)?$`)

	// ImageExtensions mirrors src/common/config/constants.ts IMAGE_EXTENSIONS.
	ImageExtensions = []string{
		".jpg",
		".jpeg",
		".png",
		".gif",
		".webp",
		".bmp",
		".tiff",
		".svg",
	}

	// MIMETypeMap mirrors src/common/config/constants.ts MIME_TYPE_MAP.
	MIMETypeMap = map[string]string{
		".jpg":  "image/jpeg",
		".jpeg": "image/jpeg",
		".png":  "image/png",
		".gif":  "image/gif",
		".webp": "image/webp",
		".bmp":  "image/bmp",
		".tiff": "image/tiff",
		".svg":  "image/svg+xml",
	}

	// MIMEToExtMap mirrors src/common/config/constants.ts MIME_TO_EXT_MAP.
	MIMEToExtMap = map[string]string{
		"jpeg":    ".jpg",
		"jpg":     ".jpg",
		"png":     ".png",
		"gif":     ".gif",
		"webp":    ".webp",
		"bmp":     ".bmp",
		"tiff":    ".tiff",
		"svg+xml": ".svg",
	}

	// WEBUIDefaultPort mirrors src/common/config/constants.ts
	// WEBUI_DEFAULT_PORT.
	WEBUIDefaultPort = func() int {
		if os.Getenv("NODE_ENV") == "production" {
			return 25808
		}

		if os.Getenv("AIONUI_MULTI_INSTANCE") == "1" {
			return 25810
		}

		return 25809
	}()
)
