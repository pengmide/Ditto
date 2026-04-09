/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package worker

// Stub worker file for NanoBotAgentManager.
// BaseAgentManager resolves the worker path from the agent type name, but
// NanoBotAgentManager runs in-process (no forked worker needed).
//
// TODO(refactor-go): The TS source only logs "Nanobot worker started" when
// executed as the main Node.js module via `require.main === module`. This
// package-scoped Go file cannot express that behavior 1:1 without a separate
// `package main` entrypoint or an external worker bootstrap hook. Keep this
// file as a placeholder only; any direct-entry logging should be implemented
// by the Go worker launcher, not shimmed locally here.
