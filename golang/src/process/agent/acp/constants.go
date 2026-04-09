/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package acp

const (
	// Session mode constants for different ACP backends.
	// These are used with session/set_mode to enable YOLO (auto-approve) mode.

	// Claude Code: bypass all permission checks.
	CLAUDE_YOLO_SESSION_MODE = "bypassPermissions"

	// Qwen Code: auto-approve all operations.
	QWEN_YOLO_SESSION_MODE = "yolo"

	// iFlow CLI: auto-approve all operations (verified via ACP test).
	IFLOW_YOLO_SESSION_MODE = "yolo"

	// CodeBuddy: bypass all permission checks (same as Claude's mode name).
	CODEBUDDY_YOLO_SESSION_MODE = "bypassPermissions"

	// Goose: environment variable for auto mode (set before process spawn).
	GOOSE_YOLO_ENV_VAR   = "GOOSE_MODE"
	GOOSE_YOLO_ENV_VALUE = "auto"
)

/*
OpenCode: AionUi integrates with the TypeScript version (anomalyco/opencode),
which has full ACP protocol support via `opencode acp` command.

Note: There are two OpenCode projects:
- TypeScript version: https://github.com/anomalyco/opencode (actively maintained, recommended)
- Go version: https://github.com/opencode-ai/opencode (archived, migrated to Crush by Charm team)

Both versions support `opencode acp` command, so the integration is compatible with either.
Currently, OpenCode does not support --yolo flag for auto-approve mode.

@see https://github.com/iOfficeAI/AionUi/issues/788
*/
