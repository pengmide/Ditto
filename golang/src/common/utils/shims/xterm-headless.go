/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package shims

// This file mirrors src/common/utils/shims/xterm-headless.ts.
// In TypeScript, that file loads
// @xterm/headless/lib-headless/xterm-headless.js and re-exports Terminal.
//
// TODO(refactor-go): Wire this shim to the concrete Go equivalent of the
// xterm-headless runtime once that external dependency is available. This file
// intentionally keeps no local placeholder API to avoid introducing a shim that
// does not exist in the source TypeScript file.
