/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package gateway

// This file mirrors src/process/channels/gateway/index.ts.
//
// The TS source is a barrel file that re-exports the public gateway entry
// points from sibling modules:
// - export { PluginManager, registerPlugin } from "./PluginManager"
// - export { ActionExecutor } from "./ActionExecutor"
//
// In Go, exported identifiers are package-scoped rather than file-scoped, so
// the corresponding public symbols are already exposed directly by sibling
// files in this package:
// - PluginManager
// - RegisterPlugin (TS: registerPlugin)
// - ActionExecutor
//
// This index file intentionally documents the aggregation role only. It does
// not redeclare wrappers, aliases, or shims for those symbols.
//
// TODO(refactor-go): Keep this mapping aligned with
// src/process/channels/gateway/index.ts if the TS barrel starts exporting
// additional gateway symbols.
