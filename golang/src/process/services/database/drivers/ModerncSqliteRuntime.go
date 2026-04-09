/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package drivers

import (
	"database/sql"
	"fmt"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
)

const moderncSqliteDriverName = "sqlite"

type moderncSqliteRuntime struct{}

type moderncSqliteQueryExecutor interface {
	Query(query string, args ...any) (*sql.Rows, error)
	Exec(query string, args ...any) (sql.Result, error)
}

type moderncSqliteDatabase struct {
	db *sql.DB

	transactionMu sync.Mutex

	currentTxMu sync.RWMutex
	currentTx   *sql.Tx
}

type moderncSqliteStatement struct {
	query    string
	executor moderncSqliteQueryExecutor
}

// RegisterModerncSqliteRuntime wires the pure-Go SQLite backend used by the
// BetterSqlite3Driver abstraction in standalone mode.
func RegisterModerncSqliteRuntime() {
	RegisterBetterSqlite3DriverRuntime(moderncSqliteRuntime{})
}

func (moderncSqliteRuntime) OpenDatabase(dbPath string) (BetterSqlite3RawDatabase, error) {
	if strings.TrimSpace(dbPath) == "" {
		return nil, fmt.Errorf("dbPath is required")
	}

	db, err := sql.Open(moderncSqliteDriverName, dbPath)
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}

	return &moderncSqliteDatabase{db: db}, nil
}

func (database *moderncSqliteDatabase) Prepare(sqlText string) BetterSqlite3RawStatement {
	return &moderncSqliteStatement{
		query:    sqlText,
		executor: database.currentExecutor(),
	}
}

func (database *moderncSqliteDatabase) Exec(sqlText string) error {
	executor := database.currentExecutor()
	if executor == nil {
		return fmt.Errorf("modernc sqlite database is not initialized")
	}

	_, err := executor.Exec(sqlText)
	return err
}

func (database *moderncSqliteDatabase) Pragma(sqlText string, options *BetterSqlite3PragmaOptions) (any, error) {
	executor := database.currentExecutor()
	if executor == nil {
		return nil, fmt.Errorf("modernc sqlite database is not initialized")
	}

	pragmaSQL := "PRAGMA " + strings.TrimSpace(sqlText)

	if strings.Contains(sqlText, "=") {
		_, err := executor.Exec(pragmaSQL)
		return nil, err
	}

	if options != nil && options.Simple != nil && *options.Simple {
		row, columns, err := moderncSqliteQueryOne(executor, pragmaSQL)
		if err != nil {
			return nil, err
		}
		if row == nil || len(columns) == 0 {
			return nil, nil
		}

		return row[columns[0]], nil
	}

	rows, err := moderncSqliteQueryAll(executor, pragmaSQL)
	if err != nil {
		return nil, err
	}

	result := make([]any, 0, len(rows))
	for _, row := range rows {
		result = append(result, row)
	}

	return result, nil
}

func (database *moderncSqliteDatabase) Transaction(
	fn func(args ...any) (any, error),
) func(args ...any) (any, error) {
	return func(args ...any) (any, error) {
		if database == nil || database.db == nil {
			return nil, fmt.Errorf("modernc sqlite database is not initialized")
		}

		database.transactionMu.Lock()
		defer database.transactionMu.Unlock()

		tx, err := database.db.Begin()
		if err != nil {
			return nil, err
		}

		database.currentTxMu.Lock()
		database.currentTx = tx
		database.currentTxMu.Unlock()

		committed := false
		defer func() {
			database.currentTxMu.Lock()
			database.currentTx = nil
			database.currentTxMu.Unlock()

			if !committed {
				_ = tx.Rollback()
			}
		}()

		result, err := fn(args...)
		if err != nil {
			return nil, err
		}

		if err := tx.Commit(); err != nil {
			return nil, err
		}

		committed = true
		return result, nil
	}
}

func (database *moderncSqliteDatabase) Close() error {
	if database == nil || database.db == nil {
		return fmt.Errorf("modernc sqlite database is not initialized")
	}

	return database.db.Close()
}

func (database *moderncSqliteDatabase) currentExecutor() moderncSqliteQueryExecutor {
	if database == nil {
		return nil
	}

	database.currentTxMu.RLock()
	tx := database.currentTx
	database.currentTxMu.RUnlock()

	if tx != nil {
		return tx
	}

	return database.db
}

func (statement *moderncSqliteStatement) Get(args ...any) (any, error) {
	if statement == nil || statement.executor == nil {
		return nil, fmt.Errorf("modernc sqlite statement is not initialized")
	}

	row, _, err := moderncSqliteQueryOne(statement.executor, statement.query, args...)
	return row, err
}

func (statement *moderncSqliteStatement) All(args ...any) ([]any, error) {
	if statement == nil || statement.executor == nil {
		return nil, fmt.Errorf("modernc sqlite statement is not initialized")
	}

	rows, err := moderncSqliteQueryAll(statement.executor, statement.query, args...)
	if err != nil {
		return nil, err
	}

	result := make([]any, 0, len(rows))
	for _, row := range rows {
		result = append(result, row)
	}

	return result, nil
}

func (statement *moderncSqliteStatement) Run(args ...any) (BetterSqlite3RunResult, error) {
	if statement == nil || statement.executor == nil {
		return BetterSqlite3RunResult{}, fmt.Errorf("modernc sqlite statement is not initialized")
	}

	result, err := statement.executor.Exec(statement.query, args...)
	if err != nil {
		return BetterSqlite3RunResult{}, err
	}

	changes, err := result.RowsAffected()
	if err != nil {
		return BetterSqlite3RunResult{}, err
	}

	lastInsertRowid, err := result.LastInsertId()
	if err != nil {
		lastInsertRowid = 0
	}

	return BetterSqlite3RunResult{
		Changes:         int(changes),
		LastInsertRowid: lastInsertRowid,
	}, nil
}

func moderncSqliteQueryOne(
	executor moderncSqliteQueryExecutor,
	query string,
	args ...any,
) (map[string]any, []string, error) {
	rows, err := executor.Query(query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return nil, nil, err
	}

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
		return nil, columns, nil
	}

	row, err := moderncSqliteScanRow(rows, columns)
	if err != nil {
		return nil, nil, err
	}

	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	return row, columns, nil
}

func moderncSqliteQueryAll(
	executor moderncSqliteQueryExecutor,
	query string,
	args ...any,
) ([]map[string]any, error) {
	rows, err := executor.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	result := make([]map[string]any, 0)
	for rows.Next() {
		row, err := moderncSqliteScanRow(rows, columns)
		if err != nil {
			return nil, err
		}
		result = append(result, row)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return result, nil
}

func moderncSqliteScanRow(rows *sql.Rows, columns []string) (map[string]any, error) {
	values := make([]any, len(columns))
	destinations := make([]any, len(columns))
	for index := range values {
		destinations[index] = &values[index]
	}

	if err := rows.Scan(destinations...); err != nil {
		return nil, err
	}

	row := make(map[string]any, len(columns))
	for index, column := range columns {
		row[column] = moderncSqliteNormalizeValue(values[index])
	}

	return row, nil
}

func moderncSqliteNormalizeValue(value any) any {
	switch typed := value.(type) {
	case []byte:
		return string(typed)
	default:
		return typed
	}
}
