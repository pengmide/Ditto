/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package drivers

import (
	"fmt"
	"strings"
	"testing"
)

type bunSqliteDriverTestQuery struct {
	getFunc func(args ...any) (any, error)
	allFunc func(args ...any) ([]any, error)
}

func (query *bunSqliteDriverTestQuery) Get(args ...any) (any, error) {
	if query.getFunc == nil {
		return nil, nil
	}

	return query.getFunc(args...)
}

func (query *bunSqliteDriverTestQuery) All(args ...any) ([]any, error) {
	if query.allFunc == nil {
		return nil, nil
	}

	return query.allFunc(args...)
}

type bunSqliteDriverTestDatabase struct {
	values []string
	closed bool
}

func (database *bunSqliteDriverTestDatabase) Query(sql string) BunSqliteRawQuery {
	switch sql {
	case "SELECT val FROM t WHERE id = 1":
		return &bunSqliteDriverTestQuery{
			getFunc: func(args ...any) (any, error) {
				if len(database.values) == 0 {
					return nil, nil
				}

				return map[string]any{"val": database.values[0]}, nil
			},
		}
	case "SELECT val FROM t ORDER BY id":
		return &bunSqliteDriverTestQuery{
			allFunc: func(args ...any) ([]any, error) {
				rows := make([]any, 0, len(database.values))
				for _, value := range database.values {
					rows = append(rows, map[string]any{"val": value})
				}

				return rows, nil
			},
		}
	case "SELECT val FROM t":
		return &bunSqliteDriverTestQuery{
			getFunc: func(args ...any) (any, error) {
				if len(database.values) == 0 {
					return nil, nil
				}

				return map[string]any{"val": database.values[0]}, nil
			},
		}
	case "PRAGMA journal_mode":
		return &bunSqliteDriverTestQuery{
			getFunc: func(args ...any) (any, error) {
				return struct {
					JournalMode string
				}{
					JournalMode: "memory",
				}, nil
			},
		}
	case "PRAGMA foreign_key_check":
		return &bunSqliteDriverTestQuery{
			allFunc: func(args ...any) ([]any, error) {
				return []any{}, nil
			},
		}
	default:
		return &bunSqliteDriverTestQuery{}
	}
}

func (database *bunSqliteDriverTestDatabase) Run(sql string, args ...any) (BunSqliteRunResult, error) {
	switch {
	case strings.HasPrefix(sql, "CREATE TABLE "):
		return BunSqliteRunResult{}, nil
	case sql == "INSERT INTO t (val) VALUES (?)":
		if len(args) != 1 {
			return BunSqliteRunResult{}, fmt.Errorf("expected one insert arg, got %d", len(args))
		}

		value, ok := args[0].(string)
		if !ok {
			return BunSqliteRunResult{}, fmt.Errorf("expected string insert arg, got %T", args[0])
		}

		database.values = append(database.values, value)
		return BunSqliteRunResult{
			Changes:         1,
			LastInsertRowid: len(database.values),
		}, nil
	case strings.HasPrefix(sql, "PRAGMA "):
		return BunSqliteRunResult{}, nil
	default:
		return BunSqliteRunResult{}, nil
	}
}

func (database *bunSqliteDriverTestDatabase) Transaction(
	fn func(args ...any) (any, error),
) func(args ...any) (any, error) {
	return func(args ...any) (any, error) {
		return fn(args...)
	}
}

func (database *bunSqliteDriverTestDatabase) Close() error {
	database.closed = true
	return nil
}

type bunSqliteDriverTestRuntime struct {
	database BunSqliteRawDatabase
}

func (runtime *bunSqliteDriverTestRuntime) OpenDatabase(dbPath string) (BunSqliteRawDatabase, error) {
	if dbPath == "" {
		return nil, fmt.Errorf("dbPath is required")
	}

	return runtime.database, nil
}

func newBunSqliteDriverForTest(t *testing.T) (*BunSqliteDriver, *bunSqliteDriverTestDatabase) {
	t.Helper()

	database := &bunSqliteDriverTestDatabase{}
	previous := currentBunSqliteDriverRuntime()
	RegisterBunSqliteDriverRuntime(&bunSqliteDriverTestRuntime{database: database})
	t.Cleanup(func() {
		RegisterBunSqliteDriverRuntime(previous)
	})

	driver, err := NewBunSqliteDriver(":memory:")
	if err != nil {
		t.Fatalf("NewBunSqliteDriver() error = %v", err)
	}

	t.Cleanup(func() {
		if closeErr := driver.Close(); closeErr != nil {
			t.Fatalf("driver.Close() error = %v", closeErr)
		}
		if !database.closed {
			t.Fatalf("expected database to be closed")
		}
	})

	return driver, database
}

func TestBunSqliteDriverExecAndPrepareGetRoundtrip(t *testing.T) {
	driver, _ := newBunSqliteDriverForTest(t)

	if err := driver.Exec("CREATE TABLE t (id INTEGER PRIMARY KEY, val TEXT)"); err != nil {
		t.Fatalf("Exec() error = %v", err)
	}

	if _, err := driver.Prepare("INSERT INTO t (val) VALUES (?)").Run("hello"); err != nil {
		t.Fatalf("Prepare().Run() error = %v", err)
	}

	row, err := driver.Prepare("SELECT val FROM t WHERE id = 1").Get()
	if err != nil {
		t.Fatalf("Prepare().Get() error = %v", err)
	}

	typedRow, ok := row.(map[string]any)
	if !ok {
		t.Fatalf("Prepare().Get() row type = %T", row)
	}

	if typedRow["val"] != "hello" {
		t.Fatalf("Prepare().Get() val = %v, want hello", typedRow["val"])
	}
}

func TestBunSqliteDriverPrepareAllReturnsArray(t *testing.T) {
	driver, _ := newBunSqliteDriverForTest(t)

	if err := driver.Exec("CREATE TABLE t (id INTEGER PRIMARY KEY, val TEXT)"); err != nil {
		t.Fatalf("Exec() error = %v", err)
	}

	if _, err := driver.Prepare("INSERT INTO t (val) VALUES (?)").Run("a"); err != nil {
		t.Fatalf("first Run() error = %v", err)
	}

	if _, err := driver.Prepare("INSERT INTO t (val) VALUES (?)").Run("b"); err != nil {
		t.Fatalf("second Run() error = %v", err)
	}

	rows, err := driver.Prepare("SELECT val FROM t ORDER BY id").All()
	if err != nil {
		t.Fatalf("Prepare().All() error = %v", err)
	}

	if len(rows) != 2 {
		t.Fatalf("Prepare().All() len = %d, want 2", len(rows))
	}

	firstRow, ok := rows[0].(map[string]any)
	if !ok {
		t.Fatalf("first row type = %T", rows[0])
	}

	secondRow, ok := rows[1].(map[string]any)
	if !ok {
		t.Fatalf("second row type = %T", rows[1])
	}

	if firstRow["val"] != "a" {
		t.Fatalf("first row val = %v, want a", firstRow["val"])
	}

	if secondRow["val"] != "b" {
		t.Fatalf("second row val = %v, want b", secondRow["val"])
	}
}

func TestBunSqliteDriverPrepareRunReturnsChangesAndLastInsertRowid(t *testing.T) {
	driver, _ := newBunSqliteDriverForTest(t)

	if err := driver.Exec("CREATE TABLE t (id INTEGER PRIMARY KEY, val TEXT)"); err != nil {
		t.Fatalf("Exec() error = %v", err)
	}

	result, err := driver.Prepare("INSERT INTO t (val) VALUES (?)").Run("x")
	if err != nil {
		t.Fatalf("Prepare().Run() error = %v", err)
	}

	if result.Changes != 1 {
		t.Fatalf("Run().Changes = %d, want 1", result.Changes)
	}

	if result.LastInsertRowid != 1 {
		t.Fatalf("Run().LastInsertRowid = %v, want 1", result.LastInsertRowid)
	}
}

func TestBunSqliteDriverPragmaGetterWithSimpleReturnsScalar(t *testing.T) {
	driver, _ := newBunSqliteDriverForTest(t)

	simple := true
	mode, err := driver.Pragma("journal_mode", &BunSqlitePragmaOptions{Simple: &simple})
	if err != nil {
		t.Fatalf("Pragma() error = %v", err)
	}

	stringMode, ok := mode.(string)
	if !ok {
		t.Fatalf("Pragma() type = %T", mode)
	}

	if stringMode == "" {
		t.Fatalf("Pragma() returned empty string")
	}
}

func TestBunSqliteDriverPragmaSetterDoesNotThrow(t *testing.T) {
	driver, _ := newBunSqliteDriverForTest(t)

	if _, err := driver.Pragma("foreign_keys = ON", nil); err != nil {
		t.Fatalf("Pragma() setter error = %v", err)
	}
}

func TestBunSqliteDriverPragmaGetterWithoutOptionsReturnsArray(t *testing.T) {
	driver, _ := newBunSqliteDriverForTest(t)

	result, err := driver.Pragma("foreign_key_check", nil)
	if err != nil {
		t.Fatalf("Pragma() error = %v", err)
	}

	rows, ok := result.([]any)
	if !ok {
		t.Fatalf("Pragma() type = %T", result)
	}

	if rows == nil {
		t.Fatalf("Pragma() returned nil slice")
	}
}

func TestBunSqliteDriverTransactionWrapsFunction(t *testing.T) {
	driver, _ := newBunSqliteDriverForTest(t)

	if err := driver.Exec("CREATE TABLE t (id INTEGER PRIMARY KEY, val TEXT)"); err != nil {
		t.Fatalf("Exec() error = %v", err)
	}

	insert := driver.Transaction(func(args ...any) (any, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("expected one arg, got %d", len(args))
		}

		_, err := driver.Prepare("INSERT INTO t (val) VALUES (?)").Run(args[0])
		return nil, err
	})

	if _, err := insert("wrapped"); err != nil {
		t.Fatalf("transaction wrapped function error = %v", err)
	}

	row, err := driver.Prepare("SELECT val FROM t").Get()
	if err != nil {
		t.Fatalf("Prepare().Get() error = %v", err)
	}

	typedRow, ok := row.(map[string]any)
	if !ok {
		t.Fatalf("Prepare().Get() row type = %T", row)
	}

	if typedRow["val"] != "wrapped" {
		t.Fatalf("Prepare().Get() val = %v, want wrapped", typedRow["val"])
	}
}
