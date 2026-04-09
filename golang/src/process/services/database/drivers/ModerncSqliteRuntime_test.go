/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package drivers

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func newModerncBetterSqlite3DriverForTest(t *testing.T) *BetterSqlite3Driver {
	t.Helper()

	previous := currentBetterSqlite3DriverRuntime()
	RegisterModerncSqliteRuntime()
	t.Cleanup(func() {
		RegisterBetterSqlite3DriverRuntime(previous)
	})

	dbPath := filepath.Join(t.TempDir(), "test.sqlite")
	driver, err := NewBetterSqlite3Driver(dbPath)
	if err != nil {
		t.Fatalf("NewBetterSqlite3Driver() error = %v", err)
	}

	t.Cleanup(func() {
		if closeErr := driver.Close(); closeErr != nil {
			t.Fatalf("driver.Close() error = %v", closeErr)
		}
	})

	return driver
}

func moderncPragmaSimpleOption() *BetterSqlite3PragmaOptions {
	simple := true
	return &BetterSqlite3PragmaOptions{Simple: &simple}
}

func requireInt64(t *testing.T, value any, want int64, name string) {
	t.Helper()

	got, ok := value.(int64)
	if !ok {
		t.Fatalf("%s type = %T, want int64", name, value)
	}

	if got != want {
		t.Fatalf("%s = %d, want %d", name, got, want)
	}
}

func TestModerncBetterSqlite3DriverRoundtrip(t *testing.T) {
	driver := newModerncBetterSqlite3DriverForTest(t)

	if err := driver.Exec("CREATE TABLE t (id INTEGER PRIMARY KEY, val TEXT NOT NULL)"); err != nil {
		t.Fatalf("Exec() error = %v", err)
	}

	runResult, err := driver.Prepare("INSERT INTO t (val) VALUES (?)").Run("hello")
	if err != nil {
		t.Fatalf("Prepare().Run() error = %v", err)
	}

	if runResult.Changes != 1 {
		t.Fatalf("Prepare().Run() changes = %d, want 1", runResult.Changes)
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

	rows, err := driver.Prepare("SELECT val FROM t ORDER BY id").All()
	if err != nil {
		t.Fatalf("Prepare().All() error = %v", err)
	}

	if len(rows) != 1 {
		t.Fatalf("Prepare().All() len = %d, want 1", len(rows))
	}
}

func TestModerncBetterSqlite3DriverPragmas(t *testing.T) {
	driver := newModerncBetterSqlite3DriverForTest(t)

	if _, err := driver.Pragma("foreign_keys = ON", nil); err != nil {
		t.Fatalf("Pragma(foreign_keys = ON) error = %v", err)
	}

	if _, err := driver.Pragma("busy_timeout = 5000", nil); err != nil {
		t.Fatalf("Pragma(busy_timeout = 5000) error = %v", err)
	}

	if _, err := driver.Pragma("journal_mode = WAL", nil); err != nil {
		t.Fatalf("Pragma(journal_mode = WAL) error = %v", err)
	}

	if _, err := driver.Pragma("user_version = 7", nil); err != nil {
		t.Fatalf("Pragma(user_version = 7) error = %v", err)
	}

	foreignKeys, err := driver.Pragma("foreign_keys", moderncPragmaSimpleOption())
	if err != nil {
		t.Fatalf("Pragma(foreign_keys) error = %v", err)
	}
	requireInt64(t, foreignKeys, 1, "foreign_keys")

	busyTimeout, err := driver.Pragma("busy_timeout", moderncPragmaSimpleOption())
	if err != nil {
		t.Fatalf("Pragma(busy_timeout) error = %v", err)
	}
	requireInt64(t, busyTimeout, 5000, "busy_timeout")

	journalMode, err := driver.Pragma("journal_mode", moderncPragmaSimpleOption())
	if err != nil {
		t.Fatalf("Pragma(journal_mode) error = %v", err)
	}

	journalModeText, ok := journalMode.(string)
	if !ok {
		t.Fatalf("journal_mode type = %T, want string", journalMode)
	}

	if !strings.EqualFold(journalModeText, "wal") {
		t.Fatalf("journal_mode = %q, want wal", journalModeText)
	}

	userVersion, err := driver.Pragma("user_version", moderncPragmaSimpleOption())
	if err != nil {
		t.Fatalf("Pragma(user_version) error = %v", err)
	}
	requireInt64(t, userVersion, 7, "user_version")
}

func TestModerncBetterSqlite3DriverTransactionRollback(t *testing.T) {
	driver := newModerncBetterSqlite3DriverForTest(t)

	if err := driver.Exec("CREATE TABLE t (id INTEGER PRIMARY KEY, val TEXT NOT NULL)"); err != nil {
		t.Fatalf("Exec() error = %v", err)
	}

	commitResult, err := driver.Transaction(func(args ...any) (any, error) {
		return driver.Prepare("INSERT INTO t (val) VALUES (?)").Run("committed")
	})()
	if err != nil {
		t.Fatalf("Transaction(commit) error = %v", err)
	}

	typedCommitResult, ok := commitResult.(BetterSqlite3RunResult)
	if !ok {
		t.Fatalf("Transaction(commit) result type = %T", commitResult)
	}

	if typedCommitResult.Changes != 1 {
		t.Fatalf("Transaction(commit) changes = %d, want 1", typedCommitResult.Changes)
	}

	rollbackErr := fmt.Errorf("force rollback")
	_, err = driver.Transaction(func(args ...any) (any, error) {
		if _, runErr := driver.Prepare("INSERT INTO t (val) VALUES (?)").Run("rolled-back"); runErr != nil {
			return nil, runErr
		}

		return nil, rollbackErr
	})()
	if err == nil {
		t.Fatalf("Transaction(rollback) error = nil, want %v", rollbackErr)
	}

	if err.Error() != rollbackErr.Error() {
		t.Fatalf("Transaction(rollback) error = %v, want %v", err, rollbackErr)
	}

	rows, err := driver.Prepare("SELECT val FROM t ORDER BY id").All()
	if err != nil {
		t.Fatalf("Prepare().All() error = %v", err)
	}

	if len(rows) != 1 {
		t.Fatalf("Prepare().All() len = %d, want 1", len(rows))
	}

	row, ok := rows[0].(map[string]any)
	if !ok {
		t.Fatalf("Prepare().All() row type = %T", rows[0])
	}

	if row["val"] != "committed" {
		t.Fatalf("remaining row val = %v, want committed", row["val"])
	}
}
