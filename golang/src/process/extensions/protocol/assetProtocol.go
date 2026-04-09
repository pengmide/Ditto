/*
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package protocol

import "strings"

// AION_ASSET_PROTOCOL is the custom protocol for serving local extension
// assets in Electron.
//
// In dev mode, the renderer loads from http://localhost:5173/ (Vite dev
// server), which blocks file:// URLs due to browser security policy. The
// aion-asset:// protocol serves local files through Electron's net module,
// bypassing this restriction.
//
// URL format: aion-asset://asset/C:/path/to/file.svg
//   - Uses `standard: true` so the URL parser correctly separates host and
//     pathname.
//   - Fixed hostname "asset" prevents Windows drive letters (e.g. C:) from
//     being misinterpreted as host:port by the URL parser.
//   - The handler uses Node's `pathToFileURL` for correct file:// URL
//     construction.
const AION_ASSET_PROTOCOL = "aion-asset"

// AION_ASSET_HOST is the fixed hostname used in aion-asset:// URLs.
const AION_ASSET_HOST = "asset"

// ToAssetURL converts an absolute file path to an aion-asset:// URL.
// It normalizes backslashes to forward slashes for cross-platform compatibility.
func ToAssetURL(absPath string) string {
	normalized := strings.ReplaceAll(absPath, `\`, "/")
	return AION_ASSET_PROTOCOL + "://" + AION_ASSET_HOST + "/" + normalized
}
