/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package drivers

import (
	"fmt"
	"sync"
)

// TODO(refactor-go): Replace the local raw driver contracts in this file with
// direct references to ISqliteDriver.go once that file is migrated and package
// complete. They stay local here so this file can compile in isolation without
// adding shims to external placeholder files.

// BetterSqlite3RunResult mirrors better-sqlite3's statement.run() result.
type BetterSqlite3RunResult struct {
	Changes         int `json:"changes"`
	LastInsertRowid any `json:"lastInsertRowid"`
}

// BetterSqlite3PragmaOptions mirrors the optional pragma options object.
type BetterSqlite3PragmaOptions struct {
	Simple *bool `json:"simple,omitempty"`
}

// BetterSqlite3RawStatement mirrors the minimal raw statement surface used by
// BetterSqlite3Statement.
type BetterSqlite3RawStatement interface {
	Get(args ...any) (any, error)
	All(args ...any) ([]any, error)
	Run(args ...any) (BetterSqlite3RunResult, error)
}

// BetterSqlite3RawDatabase mirrors the minimal raw database surface used by
// BetterSqlite3Driver.
type BetterSqlite3RawDatabase interface {
	Prepare(sql string) BetterSqlite3RawStatement
	Exec(sql string) error
	Pragma(sql string, options *BetterSqlite3PragmaOptions) (any, error)
	Transaction(fn func(args ...any) (any, error)) func(args ...any) (any, error)
	Close() error
}

// BetterSqlite3DriverRuntime opens the concrete SQLite database implementation.
//
// TODO(refactor-go): Wire this to the real Go SQLite backend once the external
// driver package graph is migrated.
type BetterSqlite3DriverRuntime interface {
	OpenDatabase(dbPath string) (BetterSqlite3RawDatabase, error)
}

var (
	betterSqlite3DriverRuntimeMu  sync.RWMutex
	betterSqlite3DriverRuntimeRef BetterSqlite3DriverRuntime
)

// RegisterBetterSqlite3DriverRuntime wires the external runtime used by
// NewBetterSqlite3Driver.
func RegisterBetterSqlite3DriverRuntime(runtime BetterSqlite3DriverRuntime) {
	betterSqlite3DriverRuntimeMu.Lock()
	betterSqlite3DriverRuntimeRef = runtime
	betterSqlite3DriverRuntimeMu.Unlock()
}

func currentBetterSqlite3DriverRuntime() BetterSqlite3DriverRuntime {
	betterSqlite3DriverRuntimeMu.RLock()
	defer betterSqlite3DriverRuntimeMu.RUnlock()

	return betterSqlite3DriverRuntimeRef
}

// BetterSqlite3Statement mirrors the TS statement wrapper.
type BetterSqlite3Statement struct {
	stmt BetterSqlite3RawStatement
}

func newBetterSqlite3Statement(stmt BetterSqlite3RawStatement) *BetterSqlite3Statement {
	return &BetterSqlite3Statement{stmt: stmt}
}

// Get mirrors statement.get(...args).
func (statement *BetterSqlite3Statement) Get(args ...any) (any, error) {
	if statement == nil || statement.stmt == nil {
		return nil, fmt.Errorf("better-sqlite3 statement is not initialized")
	}

	return statement.stmt.Get(args...)
}

// All mirrors statement.all(...args).
func (statement *BetterSqlite3Statement) All(args ...any) ([]any, error) {
	if statement == nil || statement.stmt == nil {
		return nil, fmt.Errorf("better-sqlite3 statement is not initialized")
	}

	return statement.stmt.All(args...)
}

// Run mirrors statement.run(...args).
func (statement *BetterSqlite3Statement) Run(args ...any) (BetterSqlite3RunResult, error) {
	if statement == nil || statement.stmt == nil {
		return BetterSqlite3RunResult{}, fmt.Errorf("better-sqlite3 statement is not initialized")
	}

	return statement.stmt.Run(args...)
}

// BetterSqlite3Driver mirrors the TS driver wrapper.
type BetterSqlite3Driver struct {
	db BetterSqlite3RawDatabase
}

func newBetterSqlite3Driver(db BetterSqlite3RawDatabase) *BetterSqlite3Driver {
	return &BetterSqlite3Driver{db: db}
}

// NewBetterSqlite3Driver mirrors new BetterSqlite3Driver(dbPath) from
// TypeScript, with the concrete database construction delegated to runtime
// registration instead of being hard-coded in this file.
func NewBetterSqlite3Driver(dbPath string) (*BetterSqlite3Driver, error) {
	runtime := currentBetterSqlite3DriverRuntime()
	if runtime == nil {
		return nil, fmt.Errorf(
			"TODO(refactor-go): wire concrete SQLite runtime for drivers.NewBetterSqlite3Driver",
		)
	}

	db, err := runtime.OpenDatabase(dbPath)
	if err != nil {
		return nil, err
	}

	return newBetterSqlite3Driver(db), nil
}

// Prepare mirrors db.prepare(sql).
func (driver *BetterSqlite3Driver) Prepare(sql string) *BetterSqlite3Statement {
	if driver == nil || driver.db == nil {
		return newBetterSqlite3Statement(nil)
	}

	return newBetterSqlite3Statement(driver.db.Prepare(sql))
}

// Exec mirrors db.exec(sql).
func (driver *BetterSqlite3Driver) Exec(sql string) error {
	if driver == nil || driver.db == nil {
		return fmt.Errorf("better-sqlite3 database is not initialized")
	}

	return driver.db.Exec(sql)
}

// Pragma mirrors db.pragma(sql, options).
func (driver *BetterSqlite3Driver) Pragma(sql string, options *BetterSqlite3PragmaOptions) (any, error) {
	if driver == nil || driver.db == nil {
		return nil, fmt.Errorf("better-sqlite3 database is not initialized")
	}

	return driver.db.Pragma(sql, options)
}

// Transaction mirrors db.transaction(fn).
func (driver *BetterSqlite3Driver) Transaction(
	fn func(args ...any) (any, error),
) func(args ...any) (any, error) {
	if driver == nil || driver.db == nil {
		return func(args ...any) (any, error) {
			return nil, fmt.Errorf("better-sqlite3 database is not initialized")
		}
	}

	return driver.db.Transaction(fn)
}

// Close mirrors db.close().
func (driver *BetterSqlite3Driver) Close() error {
	if driver == nil || driver.db == nil {
		return fmt.Errorf("better-sqlite3 database is not initialized")
	}

	return driver.db.Close()
}
