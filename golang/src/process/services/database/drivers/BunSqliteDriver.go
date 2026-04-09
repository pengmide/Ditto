/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package drivers

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
)

// TODO(refactor-go): Replace the local raw driver contracts in this file with
// direct references to ISqliteDriver.go once that file is migrated and package
// complete. They stay local here so this file can compile in isolation without
// adding shims to external placeholder files.

// BunSqliteRunResult mirrors bun:sqlite Database.run() results.
type BunSqliteRunResult struct {
	Changes         int `json:"changes"`
	LastInsertRowid any `json:"lastInsertRowid"`
}

// BunSqlitePragmaOptions mirrors the optional pragma options object.
type BunSqlitePragmaOptions struct {
	Simple *bool `json:"simple,omitempty"`
}

// BunSqliteRawQuery mirrors the minimal query object returned by bun:sqlite.
type BunSqliteRawQuery interface {
	Get(args ...any) (any, error)
	All(args ...any) ([]any, error)
}

// BunSqliteRawDatabase mirrors the minimal database surface used by
// BunSqliteDriver.
type BunSqliteRawDatabase interface {
	Query(sql string) BunSqliteRawQuery
	Run(sql string, args ...any) (BunSqliteRunResult, error)
	Transaction(fn func(args ...any) (any, error)) func(args ...any) (any, error)
	Close() error
}

// BunSqliteDriverRuntime opens the concrete Bun/SQLite implementation.
//
// TODO(refactor-go): Wire this to the real Go SQLite backend once the external
// driver package graph is migrated.
type BunSqliteDriverRuntime interface {
	OpenDatabase(dbPath string) (BunSqliteRawDatabase, error)
}

var (
	bunSqliteDriverRuntimeMu  sync.RWMutex
	bunSqliteDriverRuntimeRef BunSqliteDriverRuntime
)

// RegisterBunSqliteDriverRuntime wires the external runtime used by
// NewBunSqliteDriver.
func RegisterBunSqliteDriverRuntime(runtime BunSqliteDriverRuntime) {
	bunSqliteDriverRuntimeMu.Lock()
	bunSqliteDriverRuntimeRef = runtime
	bunSqliteDriverRuntimeMu.Unlock()
}

func currentBunSqliteDriverRuntime() BunSqliteDriverRuntime {
	bunSqliteDriverRuntimeMu.RLock()
	defer bunSqliteDriverRuntimeMu.RUnlock()

	return bunSqliteDriverRuntimeRef
}

// BunStatement mirrors the TS wrapper that stores db + sql and creates the
// underlying query on demand for each get/all call.
type BunStatement struct {
	db  BunSqliteRawDatabase
	sql string
}

func newBunStatement(db BunSqliteRawDatabase, sql string) *BunStatement {
	return &BunStatement{
		db:  db,
		sql: sql,
	}
}

func (statement *BunStatement) query() (BunSqliteRawQuery, error) {
	if statement == nil || statement.db == nil {
		return nil, fmt.Errorf("bun sqlite statement is not initialized")
	}

	query := statement.db.Query(statement.sql)
	if query == nil {
		return nil, fmt.Errorf("bun sqlite query returned nil for %q", statement.sql)
	}

	return query, nil
}

// Get mirrors db.query(sql).get(...args).
func (statement *BunStatement) Get(args ...any) (any, error) {
	query, err := statement.query()
	if err != nil {
		return nil, err
	}

	return query.Get(args...)
}

// All mirrors db.query(sql).all(...args).
func (statement *BunStatement) All(args ...any) ([]any, error) {
	query, err := statement.query()
	if err != nil {
		return nil, err
	}

	return query.All(args...)
}

// Run mirrors db.run(sql, ...args).
func (statement *BunStatement) Run(args ...any) (BunSqliteRunResult, error) {
	if statement == nil || statement.db == nil {
		return BunSqliteRunResult{}, fmt.Errorf("bun sqlite statement is not initialized")
	}

	return statement.db.Run(statement.sql, args...)
}

// BunSqliteDriver mirrors the TS bun:sqlite driver wrapper.
type BunSqliteDriver struct {
	db BunSqliteRawDatabase
}

func newBunSqliteDriver(db BunSqliteRawDatabase) *BunSqliteDriver {
	return &BunSqliteDriver{db: db}
}

// NewBunSqliteDriver mirrors new BunSqliteDriver(dbPath) from TypeScript, with
// concrete database construction delegated to runtime registration instead of
// being hard-coded in this file.
func NewBunSqliteDriver(dbPath string) (*BunSqliteDriver, error) {
	runtime := currentBunSqliteDriverRuntime()
	if runtime == nil {
		return nil, fmt.Errorf(
			"TODO(refactor-go): wire concrete SQLite runtime for drivers.NewBunSqliteDriver",
		)
	}

	db, err := runtime.OpenDatabase(dbPath)
	if err != nil {
		return nil, err
	}

	return newBunSqliteDriver(db), nil
}

// Prepare mirrors new BunStatement(this.db, sql).
func (driver *BunSqliteDriver) Prepare(sql string) *BunStatement {
	if driver == nil || driver.db == nil {
		return newBunStatement(nil, sql)
	}

	return newBunStatement(driver.db, sql)
}

// Exec mirrors db.run(sql) and keeps the TS constraint that callers must pass
// a single statement string.
func (driver *BunSqliteDriver) Exec(sql string) error {
	if driver == nil || driver.db == nil {
		return fmt.Errorf("bun sqlite database is not initialized")
	}

	_, err := driver.db.Run(sql)
	return err
}

// Pragma mirrors BunSqliteDriver.pragma() from TypeScript.
func (driver *BunSqliteDriver) Pragma(sql string, options *BunSqlitePragmaOptions) (any, error) {
	if driver == nil || driver.db == nil {
		return nil, fmt.Errorf("bun sqlite database is not initialized")
	}

	pragmaSQL := "PRAGMA " + sql

	if strings.Contains(sql, "=") {
		_, err := driver.db.Run(pragmaSQL)
		if err != nil {
			return nil, err
		}

		return nil, nil
	}

	query := driver.db.Query(pragmaSQL)
	if query == nil {
		return nil, fmt.Errorf("bun sqlite query returned nil for %q", pragmaSQL)
	}

	if options != nil && options.Simple != nil && *options.Simple {
		row, err := query.Get()
		if err != nil {
			return nil, err
		}

		return bunPragmaSimpleValue(row)
	}

	return query.All()
}

// Transaction mirrors db.transaction(fn).
func (driver *BunSqliteDriver) Transaction(
	fn func(args ...any) (any, error),
) func(args ...any) (any, error) {
	if driver == nil || driver.db == nil {
		return func(args ...any) (any, error) {
			return nil, fmt.Errorf("bun sqlite database is not initialized")
		}
	}

	return driver.db.Transaction(fn)
}

// Close mirrors db.close().
func (driver *BunSqliteDriver) Close() error {
	if driver == nil || driver.db == nil {
		return fmt.Errorf("bun sqlite database is not initialized")
	}

	return driver.db.Close()
}

func bunPragmaSimpleValue(row any) (any, error) {
	if row == nil {
		return nil, nil
	}

	value := reflect.ValueOf(row)
	for value.IsValid() && (value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer) {
		if value.IsNil() {
			return nil, nil
		}
		value = value.Elem()
	}

	if !value.IsValid() {
		return nil, nil
	}

	switch value.Kind() {
	case reflect.Map:
		if value.Len() == 0 {
			return nil, nil
		}

		keys := value.MapKeys()
		sort.Slice(keys, func(i int, j int) bool {
			return fmt.Sprint(keys[i].Interface()) < fmt.Sprint(keys[j].Interface())
		})

		selected := value.MapIndex(keys[0])
		if !selected.IsValid() {
			return nil, nil
		}

		return selected.Interface(), nil
	case reflect.Struct:
		if value.NumField() == 0 {
			return nil, nil
		}

		for index := 0; index < value.NumField(); index++ {
			field := value.Field(index)
			if field.IsValid() && field.CanInterface() {
				return field.Interface(), nil
			}
		}

		return nil, nil
	case reflect.Slice, reflect.Array:
		if value.Len() == 0 {
			return nil, nil
		}

		first := value.Index(0)
		if !first.IsValid() || !first.CanInterface() {
			return nil, nil
		}

		return first.Interface(), nil
	default:
		if value.CanInterface() {
			return value.Interface(), nil
		}
	}

	return nil, fmt.Errorf("unsupported pragma simple row type %T", row)
}
