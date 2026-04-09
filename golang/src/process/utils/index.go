/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

// index.go mirrors src/process/utils/index.ts.
//
// TypeScript uses this file as a pure re-export surface for a subset of
// ./utils. In Go, the package namespace is already shared across files, so
// there is no separate re-export syntax to preserve. The blank-identifier
// references below keep the same aggregation intent explicit without adding
// wrappers or changing the public API surface of package utils.
var (
	_ = GetTempPath
	_ = GetDataPath
	_ = GetConfigPath
	_ = GenerateHashWithFullName
	_ = ReadDirectoryRecursive
	_ = CopyDirectoryRecursively
	_ = VerifyDirectoryFiles
	_ = CopyFilesToDirectory
	_ = EnsureDirectory
)
