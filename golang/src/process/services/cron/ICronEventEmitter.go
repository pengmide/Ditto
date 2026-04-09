/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package cron

// TODO(refactor-go): This file mirrors
// src/process/services/cron/ICronEventEmitter.ts.
//
// The Go migration currently keeps ICronEventEmitter and
// CronNotificationParams temporarily in CronService.go because this turn is
// restricted to editing only this file. Re-declaring them here would create
// duplicate type names in package cron and break compilation.
//
// When cross-file moves are allowed, migrate the existing definitions from
// CronService.go into this file and remove the temporary inline copies there.
