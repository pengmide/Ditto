/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

// ComputeOpenClawIdentityHash computes a SHA-1 hash over IDENTITY.md and
// SOUL.md in the given workspace. Returns nil when workspace is not provided
// or no identity files are found.
func ComputeOpenClawIdentityHash(workspace *string) *string {
	if workspace == nil || *workspace == "" {
		return nil
	}

	files := []string{"IDENTITY.md", "SOUL.md"}
	chunks := make([]string, 0, len(files))

	for _, name := range files {
		filePath := filepath.Join(*workspace, name)
		content, err := os.ReadFile(filePath)
		if err != nil {
			continue
		}

		chunks = append(chunks, name+"\n"+string(content))
	}

	if len(chunks) == 0 {
		return nil
	}

	sum := sha1.Sum([]byte(strings.Join(chunks, "\n---\n")))
	digest := hex.EncodeToString(sum[:])
	return &digest
}
