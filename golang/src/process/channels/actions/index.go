/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package actions

// This file mirrors src/process/channels/actions/index.ts.
//
// The TS source is a barrel file that re-exports symbols from sibling modules:
// - export * from "./types"
// - export { systemActions } from "./SystemActions"
// - export {
//     chatActions,
//     buildChatResponse,
//     buildChatErrorResponse,
//     buildStreamingIndicator,
//   } from "./ChatActions"
// - export { platformActions } from "./PlatformActions"
//
// In Go, exported identifiers are package-scoped rather than file-scoped, so
// this package already exposes the corresponding symbols directly from sibling
// files:
// - types.go
// - SystemActions.go
// - ChatActions.go
// - PlatformActions.go
//
// TODO(refactor-go): Keep the symbol mapping above aligned with the TS barrel
// file as sibling Go mirrors continue to converge on strict 1:1 exports.
