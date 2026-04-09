/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package codex

// This file mirrors src/common/types/codex/codexModes.ts.

const CODEX_MODE_AUTO_EDIT = "autoEdit"
const CODEX_MODE_FULL_AUTO = "yolo"
const CODEX_MODE_FULL_AUTO_NO_SANDBOX = "yoloNoSandbox"

func IsCodexNoSandboxMode(mode *string) bool {
	return mode != nil && *mode == CODEX_MODE_FULL_AUTO_NO_SANDBOX
}

func IsCodexAutoApproveMode(mode *string) bool {
	return mode != nil && (*mode == CODEX_MODE_FULL_AUTO || *mode == CODEX_MODE_FULL_AUTO_NO_SANDBOX)
}
