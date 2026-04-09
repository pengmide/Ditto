/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package cron

// TODO(refactor-go): This file mirrors
// src/process/services/cron/ICronJobExecutor.ts.
//
// The Go migration currently keeps ICronJobExecutor temporarily in
// CronService.go because this turn is restricted to editing only this file.
// Re-declaring the interface here would create duplicate type names in package
// cron and break compilation.
//
// When cross-file moves are allowed, migrate the existing ICronJobExecutor
// definition from CronService.go into this file and remove the temporary
// inline copy there.
