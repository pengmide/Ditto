/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package worker

// OpenClaw Gateway worker entry point.
// This file serves as the entry point for the openclaw-gateway worker process.
//
// Note: OpenClawAgentManager runs the agent in-process (not via fork), but
// BaseAgentManager requires a valid worker file path at construction time.
//
// TODO(refactor-go): The TS source only logs "OpenClaw Gateway worker started"
// when executed as the main Node.js module via `require.main === module`.
// This package-scoped Go file cannot express that behavior 1:1 without a
// separate `package main` entrypoint or an external worker bootstrap hook.
// Keep this file as a placeholder only; any direct-entry logging should be
// implemented by the Go worker launcher, not shimmed locally here.
