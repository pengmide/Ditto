/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package agent

// This file mirrors src/process/channels/agent/index.ts.
//
// The TS source is a barrel file with a single re-export:
// - export * from "./ChannelMessageService"
//
// In Go, exported identifiers are package-scoped rather than file-scoped, so
// the corresponding public symbols are already exposed directly by
// ChannelMessageService.go, including:
// - ChannelMessageService
// - GetChannelMessageService
// - ChannelGeminiService
// - GetChannelGeminiService
// - StreamCallback
//
// ChannelEventBus is intentionally not listed here because the TS barrel does
// not re-export it.
//
// TODO(refactor-go): Keep this mapping aligned with src/process/channels/agent/index.ts
// if the TS barrel starts exporting additional agent package symbols.
