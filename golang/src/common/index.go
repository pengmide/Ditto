/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package common

// This file mirrors src/common/index.ts.
//
// TypeScript uses this file as a barrel module:
// - export * as ipcBridge from "./adapter/ipcBridge"
// - export { conversation } from "./adapter/ipcBridge"
//
// In Go, exported symbols are already grouped by package, so there is no direct
// equivalent to a TypeScript `export * as ...` re-export barrel at the file
// level. This file therefore only documents the aggregation role of the TS
// source.
//
// TODO(refactor-go): If a concrete cross-package facade is needed later, expose
// the required adapter/ipcBridge symbols here once doing so does not pull
// unresolved placeholder files into the single-file compile path.
