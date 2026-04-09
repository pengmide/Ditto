/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package team

import adapter "ditto-golang/src/common/adapter"

/**
 * Main-process-local event bus for team agent communication.
 *
 * Problem: ipcBridge.emit() routes through webContents.send(), which only
 * delivers events to the renderer BrowserWindow. Same-process .on() listeners
 * (for example, TeammateManager) never receive events emitted by
 * AcpAgentManager.
 *
 * Solution: AcpAgentManager emits here in addition to ipcBridge, and
 * TeammateManager listens here instead of ipcBridge for responseStream events.
 *
 * TODO(refactor-go): Replace teamEventBusPlaceholder with the concrete Go
 * mirror of the same-process EventEmitter used by src/process/team/
 * teamEventBus.ts. This file intentionally preserves only the direct export
 * surface for the current single-file migration and does not implement local
 * Emit/On/RemoveListener shims.
 *
 * TODO(refactor-go): Preserve the original setMaxListeners(50) behavior once
 * the concrete event bus abstraction is ported.
 */

const teamEventBusMaxListeners = 50

type teamEventBusPlaceholder struct{}

// TeamEventBus mirrors the exported singleton from src/process/team/
// teamEventBus.ts. It is currently a placeholder until the shared same-process
// event bus implementation is migrated.
var TeamEventBus = &teamEventBusPlaceholder{}

// TeamResponseStreamEvent mirrors the TypeScript alias:
// export type TeamResponseStreamEvent = IResponseMessage;
type TeamResponseStreamEvent = adapter.IResponseMessage
