/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package drivers

// RunResult mirrors the result object returned by statement.run() in
// src/process/services/database/drivers/ISqliteDriver.ts.
type RunResult struct {
	Changes         int `json:"changes"`
	LastInsertRowid any `json:"lastInsertRowid"`
}

// PragmaOptions mirrors the optional pragma options object accepted by
// pragma(sql, options?).
type PragmaOptions struct {
	Simple *bool `json:"simple,omitempty"`
}

// IStatement mirrors the prepared statement contract from
// src/process/services/database/drivers/ISqliteDriver.ts.
type IStatement interface {
	Get(args ...any) (any, error)
	All(args ...any) ([]any, error)
	Run(args ...any) (RunResult, error)
}

// ISqliteDriver mirrors the shared SQLite driver contract from
// src/process/services/database/drivers/ISqliteDriver.ts.
//
// Concrete implementations are provided by driver-specific wrappers such as
// BetterSqlite3Driver and BunSqliteDriver.
type ISqliteDriver interface {
	Prepare(sql string) IStatement
	Exec(sql string) error
	Pragma(sql string, options *PragmaOptions) (any, error)
	Transaction(fn func(args ...any) (any, error)) func(args ...any) (any, error)
	Close() error
}
