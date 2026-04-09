/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package sandbox

import (
	"path/filepath"
	"strings"
)

// IsPathWithinDirectory checks whether targetPath is safely contained within
// baseDir while avoiding naive prefix-match directory traversal issues.
func IsPathWithinDirectory(targetPath string, baseDir string) bool {
	normalizedTarget, targetErr := filepath.Abs(targetPath)
	normalizedBase, baseErr := filepath.Abs(baseDir)
	if targetErr != nil || baseErr != nil {
		return false
	}

	normalizedTarget = filepath.Clean(normalizedTarget)
	normalizedBase = filepath.Clean(normalizedBase)

	if normalizedTarget == normalizedBase {
		return true
	}

	baseDirWithSep := normalizedBase
	if !strings.HasSuffix(baseDirWithSep, string(filepath.Separator)) {
		baseDirWithSep += string(filepath.Separator)
	}

	return strings.HasPrefix(normalizedTarget, baseDirWithSep)
}
