/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package pairing

// This file mirrors src/process/channels/pairing/index.ts.
//
// The TS source is a barrel file with a single re-export group:
// - export { PairingService, getPairingService } from "./PairingService"
//
// In Go, exported identifiers are package-scoped rather than file-scoped, so
// the corresponding public symbols are already exposed directly by
// PairingService.go, including:
// - PairingService
// - GetPairingService (TS: getPairingService)
//
// NewPairingService is intentionally not listed here because the TS barrel
// does not re-export it.
//
// TODO(refactor-go): Keep this mapping aligned with
// src/process/channels/pairing/index.ts if the TS barrel starts exporting
// additional pairing package symbols.
