/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package database

import (
	"fmt"
	"log"
	"reflect"
	"sort"
	"time"
)

// TODO(refactor-go): Replace these local migration-only driver contracts with
// direct imports from process/services/database/drivers once those Go files are
// migrated and package-complete. They remain local so this file can compile in
// isolation without adding shims in external placeholder files.
type migrationPragmaOptions struct {
	Simple *bool `json:"simple,omitempty"`
}

type migrationStatement interface {
	All(args ...any) (any, error)
}

type migrationSqliteDriver interface {
	Prepare(sql string) migrationStatement
	Exec(sql string) error
	Pragma(sql string, options *migrationPragmaOptions) (any, error)
	Transaction(fn func() error) func() error
}

// IMigration mirrors src/process/services/database/migrations.ts.
type IMigration struct {
	Version int
	Name    string
	Up      func(db migrationSqliteDriver) error
	Down    func(db migrationSqliteDriver) error
}

// MigrationHistoryEntry mirrors getMigrationHistory() items.
type MigrationHistoryEntry struct {
	Version   int    `json:"version"`
	Name      string `json:"name"`
	Timestamp int64  `json:"timestamp"`
}

func migrationExecSequence(db migrationSqliteDriver, sqls ...string) error {
	for _, sql := range sqls {
		if err := db.Exec(sql); err != nil {
			return err
		}
	}

	return nil
}

func migrationColumnNamesFromStatement(db migrationSqliteDriver, sql string) (map[string]struct{}, error) {
	statement := db.Prepare(sql)
	if statement == nil {
		return nil, fmt.Errorf("prepare returned nil for %q", sql)
	}

	rows, err := statement.All()
	if err != nil {
		return nil, err
	}

	return migrationColumnNames(rows)
}

func migrationColumnNamesFromPragma(
	db migrationSqliteDriver,
	sql string,
	options *migrationPragmaOptions,
) (map[string]struct{}, error) {
	rows, err := db.Pragma(sql, options)
	if err != nil {
		return nil, err
	}

	return migrationColumnNames(rows)
}

func migrationColumnNames(rows any) (map[string]struct{}, error) {
	result := map[string]struct{}{}
	if rows == nil {
		return result, nil
	}

	value := reflect.ValueOf(rows)
	for value.IsValid() && (value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer) {
		if value.IsNil() {
			return result, nil
		}
		value = value.Elem()
	}

	if !value.IsValid() {
		return result, nil
	}

	if value.Kind() != reflect.Slice && value.Kind() != reflect.Array {
		return nil, fmt.Errorf("expected slice for table info, got %T", rows)
	}

	for i := 0; i < value.Len(); i++ {
		name, ok := migrationNameField(value.Index(i))
		if ok && name != "" {
			result[name] = struct{}{}
		}
	}

	return result, nil
}

func migrationNameField(value reflect.Value) (string, bool) {
	for value.IsValid() && (value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer) {
		if value.IsNil() {
			return "", false
		}
		value = value.Elem()
	}

	if !value.IsValid() {
		return "", false
	}

	switch value.Kind() {
	case reflect.Map:
		for _, key := range []string{"name", "Name"} {
			field := value.MapIndex(reflect.ValueOf(key))
			if !field.IsValid() {
				continue
			}
			name, ok := migrationStringValue(field)
			if ok {
				return name, true
			}
		}
	case reflect.Struct:
		field := value.FieldByName("Name")
		if field.IsValid() {
			name, ok := migrationStringValue(field)
			if ok {
				return name, true
			}
		}
	case reflect.String:
		return value.String(), true
	}

	return "", false
}

func migrationStringValue(value reflect.Value) (string, bool) {
	for value.IsValid() && (value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer) {
		if value.IsNil() {
			return "", false
		}
		value = value.Elem()
	}

	if value.IsValid() && value.Kind() == reflect.String {
		return value.String(), true
	}

	return "", false
}

func migrationRowCount(value any) (int, error) {
	if value == nil {
		return 0, nil
	}

	typedValue := reflect.ValueOf(value)
	for typedValue.IsValid() && (typedValue.Kind() == reflect.Interface || typedValue.Kind() == reflect.Pointer) {
		if typedValue.IsNil() {
			return 0, nil
		}
		typedValue = typedValue.Elem()
	}

	if !typedValue.IsValid() {
		return 0, nil
	}

	if typedValue.Kind() != reflect.Slice && typedValue.Kind() != reflect.Array {
		return 0, fmt.Errorf("expected slice for row count, got %T", value)
	}

	return typedValue.Len(), nil
}

func migrationInt(value any) (int, error) {
	switch typedValue := value.(type) {
	case int:
		return typedValue, nil
	case int8:
		return int(typedValue), nil
	case int16:
		return int(typedValue), nil
	case int32:
		return int(typedValue), nil
	case int64:
		return int(typedValue), nil
	case uint:
		return int(typedValue), nil
	case uint8:
		return int(typedValue), nil
	case uint16:
		return int(typedValue), nil
	case uint32:
		return int(typedValue), nil
	case uint64:
		return int(typedValue), nil
	case float32:
		return int(typedValue), nil
	case float64:
		return int(typedValue), nil
	}

	reflected := reflect.ValueOf(value)
	for reflected.IsValid() && (reflected.Kind() == reflect.Interface || reflected.Kind() == reflect.Pointer) {
		if reflected.IsNil() {
			return 0, fmt.Errorf("nil numeric value")
		}
		reflected = reflected.Elem()
	}

	if !reflected.IsValid() {
		return 0, fmt.Errorf("invalid numeric value")
	}

	switch reflected.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return int(reflected.Int()), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return int(reflected.Uint()), nil
	case reflect.Float32, reflect.Float64:
		return int(reflected.Float()), nil
	}

	return 0, fmt.Errorf("unsupported numeric type %T", value)
}

func migrationReadUserVersion(db migrationSqliteDriver) (int, error) {
	simple := true
	value, err := db.Pragma("user_version", &migrationPragmaOptions{Simple: &simple})
	if err != nil {
		return 0, err
	}

	return migrationInt(value)
}

var migrationV1 = IMigration{
	Version: 1,
	Name:    "Initial schema",
	Up: func(_ migrationSqliteDriver) error {
		log.Printf("[Migration v1] Initial schema created by initSchema()")
		return nil
	},
	Down: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			"DROP TABLE IF EXISTS messages",
			"DROP TABLE IF EXISTS conversations",
			"DROP TABLE IF EXISTS users",
		); err != nil {
			return err
		}

		log.Printf("[Migration v1] Rolled back: All tables dropped")
		return nil
	},
}

var migrationV2 = IMigration{
	Version: 2,
	Name:    "Add performance indexes",
	Up: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			"CREATE INDEX IF NOT EXISTS idx_messages_conv_created_desc ON messages(conversation_id, created_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_messages_type_created ON messages(type, created_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_type ON conversations(user_id, type)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v2] Added performance indexes")
		return nil
	},
	Down: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			"DROP INDEX IF EXISTS idx_messages_conv_created_desc",
			"DROP INDEX IF EXISTS idx_messages_type_created",
			"DROP INDEX IF EXISTS idx_conversations_user_type",
		); err != nil {
			return err
		}

		log.Printf("[Migration v2] Rolled back: Removed performance indexes")
		return nil
	},
}

var migrationV3 = IMigration{
	Version: 3,
	Name:    "Add full-text search (skipped)",
	Up: func(_ migrationSqliteDriver) error {
		log.Printf("[Migration v3] FTS support skipped (removed, will be added back later)")
		return nil
	},
	Down: func(db migrationSqliteDriver) error {
		if err := db.Exec("DROP TABLE IF EXISTS messages_fts"); err != nil {
			return err
		}

		log.Printf("[Migration v3] Rolled back: Removed full-text search")
		return nil
	},
}

var migrationV4 = IMigration{
	Version: 4,
	Name:    "Removed user_preferences table",
	Up: func(_ migrationSqliteDriver) error {
		log.Printf("[Migration v4] Skipped (user_preferences table removed)")
		return nil
	},
	Down: func(_ migrationSqliteDriver) error {
		log.Printf("[Migration v4] Rolled back: No-op (user_preferences table removed)")
		return nil
	},
}

var migrationV5 = IMigration{
	Version: 5,
	Name:    "Remove FTS table",
	Up: func(db migrationSqliteDriver) error {
		if err := db.Exec("DROP TABLE IF EXISTS messages_fts"); err != nil {
			return err
		}

		log.Printf("[Migration v5] Removed FTS table (cleanup for FTS removal)")
		return nil
	},
	Down: func(_ migrationSqliteDriver) error {
		log.Printf("[Migration v5] Rolled back: FTS table remains removed (deprecated feature)")
		return nil
	},
}

var migrationV6 = IMigration{
	Version: 6,
	Name:    "Add jwt_secret to users table",
	Up: func(db migrationSqliteDriver) error {
		tableInfo, err := migrationColumnNamesFromStatement(db, "PRAGMA table_info(users)")
		if err != nil {
			return err
		}

		if _, hasJWTSecret := tableInfo["jwt_secret"]; !hasJWTSecret {
			if err := db.Exec("ALTER TABLE users ADD COLUMN jwt_secret TEXT"); err != nil {
				return err
			}

			log.Printf("[Migration v6] Added jwt_secret column to users table")
			return nil
		}

		log.Printf("[Migration v6] jwt_secret column already exists, skipping")
		return nil
	},
	Down: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			"CREATE TABLE users_backup AS SELECT id, username, email, password_hash, avatar_path, created_at, updated_at, last_login FROM users",
			"DROP TABLE users",
			"ALTER TABLE users_backup RENAME TO users",
			"CREATE INDEX IF NOT EXISTS idx_users_username ON users(username)",
			"CREATE INDEX IF NOT EXISTS idx_users_email ON users(email)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v6] Rolled back: Removed jwt_secret column from users table")
		return nil
	},
}

var migrationV7 = IMigration{
	Version: 7,
	Name:    "Add Personal Assistant tables",
	Up: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`CREATE TABLE IF NOT EXISTS assistant_plugins (
        id TEXT PRIMARY KEY,
        type TEXT NOT NULL CHECK(type IN ('telegram', 'slack', 'discord')),
        name TEXT NOT NULL,
        enabled INTEGER NOT NULL DEFAULT 0,
        config TEXT NOT NULL,
        status TEXT CHECK(status IN ('created', 'initializing', 'ready', 'starting', 'running', 'stopping', 'stopped', 'error')),
        last_connected INTEGER,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL
      )`,
			"CREATE INDEX IF NOT EXISTS idx_assistant_plugins_type ON assistant_plugins(type)",
			"CREATE INDEX IF NOT EXISTS idx_assistant_plugins_enabled ON assistant_plugins(enabled)",
			`CREATE TABLE IF NOT EXISTS assistant_users (
        id TEXT PRIMARY KEY,
        platform_user_id TEXT NOT NULL,
        platform_type TEXT NOT NULL,
        display_name TEXT,
        authorized_at INTEGER NOT NULL,
        last_active INTEGER,
        session_id TEXT,
        UNIQUE(platform_user_id, platform_type)
      )`,
			"CREATE INDEX IF NOT EXISTS idx_assistant_users_platform ON assistant_users(platform_type, platform_user_id)",
			`CREATE TABLE IF NOT EXISTS assistant_sessions (
        id TEXT PRIMARY KEY,
        user_id TEXT NOT NULL,
        agent_type TEXT NOT NULL CHECK(agent_type IN ('gemini', 'acp', 'codex')),
        conversation_id TEXT,
        workspace TEXT,
        created_at INTEGER NOT NULL,
        last_activity INTEGER NOT NULL,
        FOREIGN KEY (user_id) REFERENCES assistant_users(id) ON DELETE CASCADE,
        FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE SET NULL
      )`,
			"CREATE INDEX IF NOT EXISTS idx_assistant_sessions_user ON assistant_sessions(user_id)",
			"CREATE INDEX IF NOT EXISTS idx_assistant_sessions_conversation ON assistant_sessions(conversation_id)",
			`CREATE TABLE IF NOT EXISTS assistant_pairing_codes (
        code TEXT PRIMARY KEY,
        platform_user_id TEXT NOT NULL,
        platform_type TEXT NOT NULL,
        display_name TEXT,
        requested_at INTEGER NOT NULL,
        expires_at INTEGER NOT NULL,
        status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending', 'approved', 'rejected', 'expired'))
      )`,
			"CREATE INDEX IF NOT EXISTS idx_assistant_pairing_expires ON assistant_pairing_codes(expires_at)",
			"CREATE INDEX IF NOT EXISTS idx_assistant_pairing_status ON assistant_pairing_codes(status)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v7] Added Personal Assistant tables")
		return nil
	},
	Down: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			"DROP TABLE IF EXISTS assistant_pairing_codes",
			"DROP TABLE IF EXISTS assistant_sessions",
			"DROP TABLE IF EXISTS assistant_users",
			"DROP TABLE IF EXISTS assistant_plugins",
		); err != nil {
			return err
		}

		log.Printf("[Migration v7] Rolled back: Removed Personal Assistant tables")
		return nil
	},
}

var migrationV8 = IMigration{
	Version: 8,
	Name:    "Add source column to conversations",
	Up: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`ALTER TABLE conversations ADD COLUMN source TEXT CHECK(source IN ('aionui', 'telegram'))`,
			"CREATE INDEX IF NOT EXISTS idx_conversations_source ON conversations(source)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_updated ON conversations(source, updated_at DESC)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v8] Added source column to conversations table")
		return nil
	},
	Down: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			"DROP INDEX IF EXISTS idx_conversations_source",
			"DROP INDEX IF EXISTS idx_conversations_source_updated",
		); err != nil {
			return err
		}

		log.Printf("[Migration v8] Rolled back: Removed source indexes")
		return nil
	},
}

var migrationV9 = IMigration{
	Version: 9,
	Name:    "Add cron_jobs table",
	Up: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`CREATE TABLE IF NOT EXISTS cron_jobs (
        id TEXT PRIMARY KEY,
        name TEXT NOT NULL,
        enabled INTEGER DEFAULT 1,
        schedule_kind TEXT NOT NULL,
        schedule_value TEXT NOT NULL,
        schedule_tz TEXT,
        schedule_description TEXT NOT NULL,
        payload_message TEXT NOT NULL,
        conversation_id TEXT NOT NULL,
        conversation_title TEXT,
        agent_type TEXT NOT NULL,
        created_by TEXT NOT NULL,
        created_at INTEGER DEFAULT (strftime('%s', 'now') * 1000),
        updated_at INTEGER DEFAULT (strftime('%s', 'now') * 1000),
        next_run_at INTEGER,
        last_run_at INTEGER,
        last_status TEXT,
        last_error TEXT,
        run_count INTEGER DEFAULT 0,
        retry_count INTEGER DEFAULT 0,
        max_retries INTEGER DEFAULT 3
      )`,
			"CREATE INDEX IF NOT EXISTS idx_cron_jobs_conversation ON cron_jobs(conversation_id)",
			"CREATE INDEX IF NOT EXISTS idx_cron_jobs_next_run ON cron_jobs(next_run_at) WHERE enabled = 1",
			"CREATE INDEX IF NOT EXISTS idx_cron_jobs_agent_type ON cron_jobs(agent_type)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v9] Added cron_jobs table")
		return nil
	},
	Down: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			"DROP INDEX IF EXISTS idx_cron_jobs_agent_type",
			"DROP INDEX IF EXISTS idx_cron_jobs_next_run",
			"DROP INDEX IF EXISTS idx_cron_jobs_conversation",
			"DROP TABLE IF EXISTS cron_jobs",
		); err != nil {
			return err
		}

		log.Printf("[Migration v9] Rolled back: Removed cron_jobs table")
		return nil
	},
}

var migrationV10 = IMigration{
	Version: 10,
	Name:    "Add lark to assistant_plugins type constraint",
	Up: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`CREATE TABLE IF NOT EXISTS assistant_plugins_new (
        id TEXT PRIMARY KEY,
        type TEXT NOT NULL CHECK(type IN ('telegram', 'slack', 'discord', 'lark')),
        name TEXT NOT NULL,
        enabled INTEGER NOT NULL DEFAULT 0,
        config TEXT NOT NULL,
        status TEXT CHECK(status IN ('created', 'initializing', 'ready', 'starting', 'running', 'stopping', 'stopped', 'error')),
        last_connected INTEGER,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL
      )`,
			"INSERT OR IGNORE INTO assistant_plugins_new SELECT * FROM assistant_plugins",
			"DROP TABLE IF EXISTS assistant_plugins",
			"ALTER TABLE assistant_plugins_new RENAME TO assistant_plugins",
			"CREATE INDEX IF NOT EXISTS idx_assistant_plugins_type ON assistant_plugins(type)",
			"CREATE INDEX IF NOT EXISTS idx_assistant_plugins_enabled ON assistant_plugins(enabled)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v10] Added lark to assistant_plugins type constraint")
		return nil
	},
	Down: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`CREATE TABLE IF NOT EXISTS assistant_plugins_old (
        id TEXT PRIMARY KEY,
        type TEXT NOT NULL CHECK(type IN ('telegram', 'slack', 'discord')),
        name TEXT NOT NULL,
        enabled INTEGER NOT NULL DEFAULT 0,
        config TEXT NOT NULL,
        status TEXT CHECK(status IN ('created', 'initializing', 'ready', 'starting', 'running', 'stopping', 'stopped', 'error')),
        last_connected INTEGER,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL
      )`,
			`INSERT OR IGNORE INTO assistant_plugins_old SELECT * FROM assistant_plugins WHERE type != 'lark'`,
			"DROP TABLE IF EXISTS assistant_plugins",
			"ALTER TABLE assistant_plugins_old RENAME TO assistant_plugins",
			"CREATE INDEX IF NOT EXISTS idx_assistant_plugins_type ON assistant_plugins(type)",
			"CREATE INDEX IF NOT EXISTS idx_assistant_plugins_enabled ON assistant_plugins(enabled)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v10] Rolled back: Removed lark from assistant_plugins type constraint")
		return nil
	},
}

var migrationV11 = IMigration{
	Version: 11,
	Name:    "Add openclaw-gateway to conversations type constraint",
	Up: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`UPDATE conversations SET source = NULL WHERE source IS NOT NULL AND source NOT IN ('aionui', 'telegram')`,
			`CREATE TABLE IF NOT EXISTS conversations_new (
        id TEXT PRIMARY KEY,
        user_id TEXT NOT NULL,
        name TEXT NOT NULL,
        type TEXT NOT NULL CHECK(type IN ('gemini', 'acp', 'codex', 'openclaw-gateway')),
        extra TEXT NOT NULL,
        model TEXT,
        status TEXT CHECK(status IN ('pending', 'running', 'finished')),
        source TEXT CHECK(source IS NULL OR source IN ('aionui', 'telegram')),
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL,
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
      )`,
			`INSERT INTO conversations_new (id, user_id, name, type, extra, model, status, source, created_at, updated_at)
      SELECT id, user_id, name, type, extra, model, status, source, created_at, updated_at FROM conversations`,
			"DROP TABLE conversations",
			"ALTER TABLE conversations_new RENAME TO conversations",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_id ON conversations(user_id)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_updated_at ON conversations(updated_at)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_type ON conversations(type)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_updated ON conversations(user_id, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source ON conversations(source)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_updated ON conversations(source, updated_at DESC)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v11] Added openclaw-gateway to conversations type constraint")
		return nil
	},
	Down: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`CREATE TABLE IF NOT EXISTS conversations_rollback (
        id TEXT PRIMARY KEY,
        user_id TEXT NOT NULL,
        name TEXT NOT NULL,
        type TEXT NOT NULL CHECK(type IN ('gemini', 'acp', 'codex')),
        extra TEXT NOT NULL,
        model TEXT,
        status TEXT CHECK(status IN ('pending', 'running', 'finished')),
        source TEXT CHECK(source IS NULL OR source IN ('aionui', 'telegram')),
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL,
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
      )`,
			`INSERT INTO conversations_rollback (id, user_id, name, type, extra, model, status, source, created_at, updated_at)
      SELECT id, user_id, name, type, extra, model, status, source, created_at, updated_at FROM conversations WHERE type != 'openclaw-gateway'`,
			"DROP TABLE conversations",
			"ALTER TABLE conversations_rollback RENAME TO conversations",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_id ON conversations(user_id)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_updated_at ON conversations(updated_at)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_type ON conversations(type)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_updated ON conversations(user_id, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source ON conversations(source)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_updated ON conversations(source, updated_at DESC)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v11] Rolled back: Removed openclaw-gateway from conversations type constraint")
		return nil
	},
}

var migrationV12 = IMigration{
	Version: 12,
	Name:    "Add lark to conversations source constraint",
	Up: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`UPDATE conversations SET source = NULL WHERE source IS NOT NULL AND source NOT IN ('aionui', 'telegram', 'lark')`,
			`CREATE TABLE IF NOT EXISTS conversations_new (
        id TEXT PRIMARY KEY,
        user_id TEXT NOT NULL,
        name TEXT NOT NULL,
        type TEXT NOT NULL CHECK(type IN ('gemini', 'acp', 'codex', 'openclaw-gateway')),
        extra TEXT NOT NULL,
        model TEXT,
        status TEXT CHECK(status IN ('pending', 'running', 'finished')),
        source TEXT CHECK(source IS NULL OR source IN ('aionui', 'telegram', 'lark')),
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL,
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
      )`,
			`INSERT INTO conversations_new (id, user_id, name, type, extra, model, status, source, created_at, updated_at)
      SELECT id, user_id, name, type, extra, model, status, source, created_at, updated_at FROM conversations`,
			"DROP TABLE conversations",
			"ALTER TABLE conversations_new RENAME TO conversations",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_id ON conversations(user_id)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_updated_at ON conversations(updated_at)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_type ON conversations(type)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_updated ON conversations(user_id, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source ON conversations(source)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_updated ON conversations(source, updated_at DESC)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v12] Added lark to conversations source constraint")
		return nil
	},
	Down: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`UPDATE conversations SET source = NULL WHERE source = 'lark'`,
			`CREATE TABLE IF NOT EXISTS conversations_rollback (
        id TEXT PRIMARY KEY,
        user_id TEXT NOT NULL,
        name TEXT NOT NULL,
        type TEXT NOT NULL CHECK(type IN ('gemini', 'acp', 'codex', 'openclaw-gateway')),
        extra TEXT NOT NULL,
        model TEXT,
        status TEXT CHECK(status IN ('pending', 'running', 'finished')),
        source TEXT CHECK(source IS NULL OR source IN ('aionui', 'telegram')),
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL,
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
      )`,
			`INSERT INTO conversations_rollback (id, user_id, name, type, extra, model, status, source, created_at, updated_at)
      SELECT id, user_id, name, type, extra, model, status, source, created_at, updated_at FROM conversations`,
			"DROP TABLE conversations",
			"ALTER TABLE conversations_rollback RENAME TO conversations",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_id ON conversations(user_id)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_updated_at ON conversations(updated_at)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_type ON conversations(type)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_updated ON conversations(user_id, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source ON conversations(source)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_updated ON conversations(source, updated_at DESC)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v12] Rolled back: Removed lark from conversations source constraint")
		return nil
	},
}

var migrationV13 = IMigration{
	Version: 13,
	Name:    "Add nanobot to conversations type constraint",
	Up: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`CREATE TABLE IF NOT EXISTS conversations_new (
        id TEXT PRIMARY KEY,
        user_id TEXT NOT NULL,
        name TEXT NOT NULL,
        type TEXT NOT NULL CHECK(type IN ('gemini', 'acp', 'codex', 'openclaw-gateway', 'nanobot')),
        extra TEXT NOT NULL,
        model TEXT,
        status TEXT CHECK(status IN ('pending', 'running', 'finished')),
        source TEXT CHECK(source IS NULL OR source IN ('aionui', 'telegram', 'lark')),
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL,
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
      )`,
			`INSERT INTO conversations_new (id, user_id, name, type, extra, model, status, source, created_at, updated_at)
      SELECT id, user_id, name, type, extra, model, status, source, created_at, updated_at FROM conversations`,
			"DROP TABLE conversations",
			"ALTER TABLE conversations_new RENAME TO conversations",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_id ON conversations(user_id)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_updated_at ON conversations(updated_at)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_type ON conversations(type)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_updated ON conversations(user_id, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source ON conversations(source)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_updated ON conversations(source, updated_at DESC)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v13] Added nanobot to conversations type constraint")
		return nil
	},
	Down: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`DELETE FROM conversations WHERE type = 'nanobot'`,
			`CREATE TABLE IF NOT EXISTS conversations_rollback (
        id TEXT PRIMARY KEY,
        user_id TEXT NOT NULL,
        name TEXT NOT NULL,
        type TEXT NOT NULL CHECK(type IN ('gemini', 'acp', 'codex', 'openclaw-gateway')),
        extra TEXT NOT NULL,
        model TEXT,
        status TEXT CHECK(status IN ('pending', 'running', 'finished')),
        source TEXT CHECK(source IS NULL OR source IN ('aionui', 'telegram', 'lark')),
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL,
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
      )`,
			`INSERT INTO conversations_rollback (id, user_id, name, type, extra, model, status, source, created_at, updated_at)
      SELECT id, user_id, name, type, extra, model, status, source, created_at, updated_at FROM conversations`,
			"DROP TABLE conversations",
			"ALTER TABLE conversations_rollback RENAME TO conversations",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_id ON conversations(user_id)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_updated_at ON conversations(updated_at)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_type ON conversations(type)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_updated ON conversations(user_id, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source ON conversations(source)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_updated ON conversations(source, updated_at DESC)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v13] Rolled back: Removed nanobot from conversations type constraint")
		return nil
	},
}

var migrationV14 = IMigration{
	Version: 14,
	Name:    "Add dingtalk to assistant_plugins type and conversations source constraints",
	Up: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`CREATE TABLE IF NOT EXISTS assistant_plugins_new (
        id TEXT PRIMARY KEY,
        type TEXT NOT NULL CHECK(type IN ('telegram', 'slack', 'discord', 'lark', 'dingtalk')),
        name TEXT NOT NULL,
        enabled INTEGER NOT NULL DEFAULT 0,
        config TEXT NOT NULL,
        status TEXT CHECK(status IN ('created', 'initializing', 'ready', 'starting', 'running', 'stopping', 'stopped', 'error')),
        last_connected INTEGER,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL
      )`,
			"INSERT OR IGNORE INTO assistant_plugins_new SELECT * FROM assistant_plugins",
			"DROP TABLE IF EXISTS assistant_plugins",
			"ALTER TABLE assistant_plugins_new RENAME TO assistant_plugins",
			"CREATE INDEX IF NOT EXISTS idx_assistant_plugins_type ON assistant_plugins(type)",
			"CREATE INDEX IF NOT EXISTS idx_assistant_plugins_enabled ON assistant_plugins(enabled)",
			`UPDATE conversations SET source = NULL WHERE source IS NOT NULL AND source NOT IN ('aionui', 'telegram', 'lark', 'dingtalk')`,
			`CREATE TABLE IF NOT EXISTS conversations_new (
        id TEXT PRIMARY KEY,
        user_id TEXT NOT NULL,
        name TEXT NOT NULL,
        type TEXT NOT NULL CHECK(type IN ('gemini', 'acp', 'codex', 'openclaw-gateway', 'nanobot')),
        extra TEXT NOT NULL,
        model TEXT,
        status TEXT CHECK(status IN ('pending', 'running', 'finished')),
        source TEXT CHECK(source IS NULL OR source IN ('aionui', 'telegram', 'lark', 'dingtalk')),
        channel_chat_id TEXT,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL,
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
      )`,
			`INSERT INTO conversations_new (id, user_id, name, type, extra, model, status, source, channel_chat_id, created_at, updated_at)
      SELECT id, user_id, name, type, extra, model, status, source, NULL, created_at, updated_at FROM conversations`,
			"DROP TABLE conversations",
			"ALTER TABLE conversations_new RENAME TO conversations",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_id ON conversations(user_id)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_updated_at ON conversations(updated_at)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_type ON conversations(type)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_updated ON conversations(user_id, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source ON conversations(source)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_updated ON conversations(source, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_chat ON conversations(source, channel_chat_id, updated_at DESC)",
		); err != nil {
			return err
		}

		sessTableInfo, err := migrationColumnNamesFromStatement(db, "PRAGMA table_info(assistant_sessions)")
		if err != nil {
			return err
		}

		if _, hasChatID := sessTableInfo["chat_id"]; !hasChatID {
			if err := db.Exec("ALTER TABLE assistant_sessions ADD COLUMN chat_id TEXT"); err != nil {
				return err
			}
		}

		log.Printf("[Migration v14] Added dingtalk support and channel_chat_id for per-chat isolation")
		return nil
	},
	Down: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`DELETE FROM assistant_plugins WHERE type = 'dingtalk'`,
			`CREATE TABLE IF NOT EXISTS assistant_plugins_old (
        id TEXT PRIMARY KEY,
        type TEXT NOT NULL CHECK(type IN ('telegram', 'slack', 'discord', 'lark')),
        name TEXT NOT NULL,
        enabled INTEGER NOT NULL DEFAULT 0,
        config TEXT NOT NULL,
        status TEXT CHECK(status IN ('created', 'initializing', 'ready', 'starting', 'running', 'stopping', 'stopped', 'error')),
        last_connected INTEGER,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL
      )`,
			`INSERT OR IGNORE INTO assistant_plugins_old SELECT * FROM assistant_plugins WHERE type != 'dingtalk'`,
			"DROP TABLE IF EXISTS assistant_plugins",
			"ALTER TABLE assistant_plugins_old RENAME TO assistant_plugins",
			"CREATE INDEX IF NOT EXISTS idx_assistant_plugins_type ON assistant_plugins(type)",
			"CREATE INDEX IF NOT EXISTS idx_assistant_plugins_enabled ON assistant_plugins(enabled)",
			`UPDATE conversations SET source = NULL WHERE source = 'dingtalk'`,
			`CREATE TABLE IF NOT EXISTS conversations_rollback (
        id TEXT PRIMARY KEY,
        user_id TEXT NOT NULL,
        name TEXT NOT NULL,
        type TEXT NOT NULL CHECK(type IN ('gemini', 'acp', 'codex', 'openclaw-gateway', 'nanobot')),
        extra TEXT NOT NULL,
        model TEXT,
        status TEXT CHECK(status IN ('pending', 'running', 'finished')),
        source TEXT CHECK(source IS NULL OR source IN ('aionui', 'telegram', 'lark')),
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL,
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
      )`,
			`INSERT INTO conversations_rollback (id, user_id, name, type, extra, model, status, source, created_at, updated_at)
      SELECT id, user_id, name, type, extra, model, status, source, created_at, updated_at FROM conversations`,
			"DROP TABLE conversations",
			"ALTER TABLE conversations_rollback RENAME TO conversations",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_id ON conversations(user_id)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_updated_at ON conversations(updated_at)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_type ON conversations(type)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_updated ON conversations(user_id, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source ON conversations(source)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_updated ON conversations(source, updated_at DESC)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v14] Rolled back: Removed dingtalk and channel_chat_id")
		return nil
	},
}

var migrationV15 = IMigration{
	Version: 15,
	Name:    "Remove strict constraints for extension channels",
	Up: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`CREATE TABLE IF NOT EXISTS assistant_plugins_new (
        id TEXT PRIMARY KEY,
        type TEXT NOT NULL,
        name TEXT NOT NULL,
        enabled INTEGER NOT NULL DEFAULT 0,
        config TEXT NOT NULL,
        status TEXT CHECK(status IN ('created', 'initializing', 'ready', 'starting', 'running', 'stopping', 'stopped', 'error')),
        last_connected INTEGER,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL
      )`,
			"INSERT OR IGNORE INTO assistant_plugins_new SELECT * FROM assistant_plugins",
			"DROP TABLE IF EXISTS assistant_plugins",
			"ALTER TABLE assistant_plugins_new RENAME TO assistant_plugins",
			"CREATE INDEX IF NOT EXISTS idx_assistant_plugins_type ON assistant_plugins(type)",
			"CREATE INDEX IF NOT EXISTS idx_assistant_plugins_enabled ON assistant_plugins(enabled)",
			`CREATE TABLE IF NOT EXISTS conversations_new (
        id TEXT PRIMARY KEY,
        user_id TEXT NOT NULL,
        name TEXT NOT NULL,
        type TEXT NOT NULL CHECK(type IN ('gemini', 'acp', 'codex', 'openclaw-gateway', 'nanobot')),
        extra TEXT NOT NULL,
        model TEXT,
        status TEXT CHECK(status IN ('pending', 'running', 'finished')),
        source TEXT,
        channel_chat_id TEXT,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL,
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
      )`,
			`INSERT INTO conversations_new (id, user_id, name, type, extra, model, status, source, channel_chat_id, created_at, updated_at)
      SELECT id, user_id, name, type, extra, model, status, source, channel_chat_id, created_at, updated_at FROM conversations`,
			"DROP TABLE conversations",
			"ALTER TABLE conversations_new RENAME TO conversations",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_id ON conversations(user_id)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_updated_at ON conversations(updated_at)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_type ON conversations(type)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_updated ON conversations(user_id, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source ON conversations(source)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_updated ON conversations(source, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_chat ON conversations(source, channel_chat_id, updated_at DESC)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v15] Removed strict constraints for extension channels")
		return nil
	},
	Down: func(_ migrationSqliteDriver) error {
		log.Printf("[Migration v15] Rollback skipped to prevent data loss of extension channels.")
		return nil
	},
}

var migrationV16 = IMigration{
	Version: 16,
	Name:    "Add remote_agents table and remote conversation type",
	Up: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`CREATE TABLE IF NOT EXISTS remote_agents (
        id TEXT PRIMARY KEY,
        name TEXT NOT NULL,
        protocol TEXT NOT NULL DEFAULT 'openclaw',
        url TEXT NOT NULL,
        auth_type TEXT NOT NULL DEFAULT 'bearer',
        auth_token TEXT,
        avatar TEXT,
        description TEXT,
        status TEXT DEFAULT 'unknown',
        last_connected_at INTEGER,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL
      )`,
			"CREATE INDEX IF NOT EXISTS idx_remote_agents_protocol ON remote_agents(protocol)",
			`CREATE TABLE IF NOT EXISTS conversations_new (
        id TEXT PRIMARY KEY,
        user_id TEXT NOT NULL,
        name TEXT NOT NULL,
        type TEXT NOT NULL CHECK(type IN ('gemini', 'acp', 'codex', 'openclaw-gateway', 'nanobot', 'remote')),
        extra TEXT NOT NULL,
        model TEXT,
        status TEXT CHECK(status IN ('pending', 'running', 'finished')),
        source TEXT,
        channel_chat_id TEXT,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL,
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
      )`,
			`INSERT INTO conversations_new (id, user_id, name, type, extra, model, status, source, channel_chat_id, created_at, updated_at)
      SELECT id, user_id, name, type, extra, model, status, source, channel_chat_id, created_at, updated_at FROM conversations`,
			"DROP TABLE conversations",
			"ALTER TABLE conversations_new RENAME TO conversations",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_id ON conversations(user_id)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_updated_at ON conversations(updated_at)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_type ON conversations(type)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_updated ON conversations(user_id, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source ON conversations(source)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_updated ON conversations(source, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_chat ON conversations(source, channel_chat_id, updated_at DESC)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v16] Added remote_agents table and remote conversation type")
		return nil
	},
	Down: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			"DROP INDEX IF EXISTS idx_remote_agents_protocol",
			"DROP TABLE IF EXISTS remote_agents",
		); err != nil {
			return err
		}

		log.Printf("[Migration v16] Rolled back: Removed remote_agents table")
		return nil
	},
}

var migrationV17 = IMigration{
	Version: 17,
	Name:    "Add device identity columns to remote_agents",
	Up: func(db migrationSqliteDriver) error {
		columns, err := migrationColumnNamesFromPragma(db, "table_info(remote_agents)", nil)
		if err != nil {
			return err
		}

		if _, exists := columns["device_id"]; !exists {
			if err := db.Exec("ALTER TABLE remote_agents ADD COLUMN device_id TEXT"); err != nil {
				return err
			}
		}
		if _, exists := columns["device_public_key"]; !exists {
			if err := db.Exec("ALTER TABLE remote_agents ADD COLUMN device_public_key TEXT"); err != nil {
				return err
			}
		}
		if _, exists := columns["device_private_key"]; !exists {
			if err := db.Exec("ALTER TABLE remote_agents ADD COLUMN device_private_key TEXT"); err != nil {
				return err
			}
		}
		if _, exists := columns["device_token"]; !exists {
			if err := db.Exec("ALTER TABLE remote_agents ADD COLUMN device_token TEXT"); err != nil {
				return err
			}
		}

		log.Printf("[Migration v17] Added device identity columns to remote_agents")
		return nil
	},
	Down: func(_ migrationSqliteDriver) error {
		log.Printf("[Migration v17] Rollback skipped: cannot drop columns safely.")
		return nil
	},
}

var migrationV18 = IMigration{
	Version: 18,
	Name:    "Add allow_insecure column to remote_agents",
	Up: func(db migrationSqliteDriver) error {
		columns, err := migrationColumnNamesFromPragma(db, "table_info(remote_agents)", nil)
		if err != nil {
			return err
		}

		if _, exists := columns["allow_insecure"]; !exists {
			if err := db.Exec("ALTER TABLE remote_agents ADD COLUMN allow_insecure INTEGER DEFAULT 0"); err != nil {
				return err
			}
		}

		log.Printf("[Migration v18] Added allow_insecure column to remote_agents")
		return nil
	},
	Down: func(_ migrationSqliteDriver) error {
		log.Printf("[Migration v18] Rollback skipped: cannot drop columns safely.")
		return nil
	},
}

var migrationV19 = IMigration{
	Version: 19,
	Name:    "Add teams table",
	Up: func(db migrationSqliteDriver) error {
		return migrationExecSequence(
			db,
			`CREATE TABLE IF NOT EXISTS teams (
      id TEXT PRIMARY KEY,
      user_id TEXT NOT NULL,
      name TEXT NOT NULL,
      workspace TEXT NOT NULL,
      workspace_mode TEXT NOT NULL DEFAULT 'shared',
      agents TEXT NOT NULL DEFAULT '[]',
      created_at INTEGER NOT NULL,
      updated_at INTEGER NOT NULL,
      FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
    )`,
			"CREATE INDEX IF NOT EXISTS idx_teams_user_id ON teams(user_id)",
			"CREATE INDEX IF NOT EXISTS idx_teams_updated_at ON teams(updated_at)",
		)
	},
	Down: func(db migrationSqliteDriver) error {
		return migrationExecSequence(
			db,
			"DROP INDEX IF EXISTS idx_teams_updated_at",
			"DROP INDEX IF EXISTS idx_teams_user_id",
			"DROP TABLE IF EXISTS teams",
		)
	},
}

var migrationV20 = IMigration{
	Version: 20,
	Name:    "Add lead_agent_id to teams, create mailbox and team_tasks tables",
	Up: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`CREATE TABLE IF NOT EXISTS teams (
      id TEXT PRIMARY KEY,
      user_id TEXT NOT NULL,
      name TEXT NOT NULL,
      workspace TEXT NOT NULL,
      workspace_mode TEXT NOT NULL DEFAULT 'shared',
      agents TEXT NOT NULL DEFAULT '[]',
      created_at INTEGER NOT NULL,
      updated_at INTEGER NOT NULL,
      FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
    )`,
			"CREATE INDEX IF NOT EXISTS idx_teams_user_id ON teams(user_id)",
			"CREATE INDEX IF NOT EXISTS idx_teams_updated_at ON teams(updated_at)",
		); err != nil {
			return err
		}

		if err := db.Exec(`ALTER TABLE teams ADD COLUMN lead_agent_id TEXT NOT NULL DEFAULT ''`); err != nil {
			// Column already exists in some dev databases; ignore like TS try/catch.
		}

		return migrationExecSequence(
			db,
			`CREATE TABLE IF NOT EXISTS mailbox (
      id TEXT PRIMARY KEY,
      team_id TEXT NOT NULL,
      to_agent_id TEXT NOT NULL,
      from_agent_id TEXT NOT NULL,
      type TEXT NOT NULL DEFAULT 'message',
      content TEXT NOT NULL,
      summary TEXT,
      read INTEGER NOT NULL DEFAULT 0,
      created_at INTEGER NOT NULL,
      FOREIGN KEY (team_id) REFERENCES teams(id) ON DELETE CASCADE
    )`,
			"CREATE INDEX IF NOT EXISTS idx_mailbox_to ON mailbox(team_id, to_agent_id, read)",
			`CREATE TABLE IF NOT EXISTS team_tasks (
      id TEXT PRIMARY KEY,
      team_id TEXT NOT NULL,
      subject TEXT NOT NULL,
      description TEXT,
      status TEXT NOT NULL DEFAULT 'pending',
      owner TEXT,
      blocked_by TEXT NOT NULL DEFAULT '[]',
      blocks TEXT NOT NULL DEFAULT '[]',
      metadata TEXT NOT NULL DEFAULT '{}',
      created_at INTEGER NOT NULL,
      updated_at INTEGER NOT NULL,
      FOREIGN KEY (team_id) REFERENCES teams(id) ON DELETE CASCADE
    )`,
			"CREATE INDEX IF NOT EXISTS idx_tasks_team ON team_tasks(team_id, status)",
		)
	},
	Down: func(db migrationSqliteDriver) error {
		return migrationExecSequence(
			db,
			"DROP INDEX IF EXISTS idx_tasks_team",
			"DROP TABLE IF EXISTS team_tasks",
			"DROP INDEX IF EXISTS idx_mailbox_to",
			"DROP TABLE IF EXISTS mailbox",
		)
	},
}

var migrationV21 = IMigration{
	Version: 21,
	Name:    "Add 'aionrs' to conversations type CHECK",
	Up: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`CREATE TABLE IF NOT EXISTS conversations_new (
        id TEXT PRIMARY KEY,
        user_id TEXT NOT NULL,
        name TEXT NOT NULL,
        type TEXT NOT NULL CHECK(type IN ('gemini', 'acp', 'codex', 'openclaw-gateway', 'nanobot', 'remote', 'aionrs')),
        extra TEXT NOT NULL,
        model TEXT,
        status TEXT CHECK(status IN ('pending', 'running', 'finished')),
        source TEXT,
        channel_chat_id TEXT,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL,
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
      )`,
			`INSERT INTO conversations_new (id, user_id, name, type, extra, model, status, source, channel_chat_id, created_at, updated_at)
      SELECT id, user_id, name, type, extra, model, status, source, channel_chat_id, created_at, updated_at FROM conversations`,
			"DROP TABLE conversations",
			"ALTER TABLE conversations_new RENAME TO conversations",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_id ON conversations(user_id)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_updated_at ON conversations(updated_at)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_type ON conversations(type)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_updated ON conversations(user_id, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source ON conversations(source)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_updated ON conversations(source, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_chat ON conversations(source, channel_chat_id, updated_at DESC)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v21] Added 'aionrs' to conversations type CHECK")
		return nil
	},
	Down: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`DELETE FROM messages WHERE conversation_id IN (SELECT id FROM conversations WHERE type = 'aionrs')`,
			`DELETE FROM conversations WHERE type = 'aionrs'`,
			`CREATE TABLE IF NOT EXISTS conversations_rollback (
        id TEXT PRIMARY KEY,
        user_id TEXT NOT NULL,
        name TEXT NOT NULL,
        type TEXT NOT NULL CHECK(type IN ('gemini', 'acp', 'codex', 'openclaw-gateway', 'nanobot', 'remote')),
        extra TEXT NOT NULL,
        model TEXT,
        status TEXT CHECK(status IN ('pending', 'running', 'finished')),
        source TEXT,
        channel_chat_id TEXT,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL,
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
      )`,
			`INSERT INTO conversations_rollback (id, user_id, name, type, extra, model, status, source, channel_chat_id, created_at, updated_at)
      SELECT id, user_id, name, type, extra, model, status, source, channel_chat_id, created_at, updated_at FROM conversations`,
			"DROP TABLE conversations",
			"ALTER TABLE conversations_rollback RENAME TO conversations",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_id ON conversations(user_id)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_updated_at ON conversations(updated_at)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_type ON conversations(type)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_updated ON conversations(user_id, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source ON conversations(source)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_updated ON conversations(source, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_chat ON conversations(source, channel_chat_id, updated_at DESC)",
		); err != nil {
			return err
		}

		log.Printf("[Migration v21] Rolled back: Removed 'aionrs' from conversations type CHECK")
		return nil
	},
}

var migrationV22 = IMigration{
	Version: 22,
	Name:    "Remove type CHECK, add cron columns, hidden messages",
	Up: func(db migrationSqliteDriver) error {
		if err := migrationExecSequence(
			db,
			`CREATE TABLE IF NOT EXISTS conversations_new (
        id TEXT PRIMARY KEY,
        user_id TEXT NOT NULL,
        name TEXT NOT NULL,
        type TEXT NOT NULL,
        extra TEXT NOT NULL,
        model TEXT,
        status TEXT CHECK(status IN ('pending', 'running', 'finished')),
        source TEXT,
        channel_chat_id TEXT,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL,
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
      )`,
			`INSERT INTO conversations_new (id, user_id, name, type, extra, model, status, source, channel_chat_id, created_at, updated_at)
      SELECT id, user_id, name, type, extra, model, status, source, channel_chat_id, created_at, updated_at FROM conversations`,
			"DROP TABLE conversations",
			"ALTER TABLE conversations_new RENAME TO conversations",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_id ON conversations(user_id)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_updated_at ON conversations(updated_at)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_type ON conversations(type)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_user_updated ON conversations(user_id, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source ON conversations(source)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_updated ON conversations(source, updated_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_conversations_source_chat ON conversations(source, channel_chat_id, updated_at DESC)",
			`CREATE INDEX IF NOT EXISTS idx_conversations_cron_job_id ON conversations(json_extract(extra, '$.cronJobId'))`,
		); err != nil {
			return err
		}

		cronColumns, err := migrationColumnNamesFromPragma(db, "table_info(cron_jobs)", nil)
		if err != nil {
			return err
		}
		if _, exists := cronColumns["execution_mode"]; !exists {
			if err := db.Exec(`ALTER TABLE cron_jobs ADD COLUMN execution_mode TEXT DEFAULT 'existing'`); err != nil {
				return err
			}
		}
		if _, exists := cronColumns["agent_config"]; !exists {
			if err := db.Exec(`ALTER TABLE cron_jobs ADD COLUMN agent_config TEXT`); err != nil {
				return err
			}
		}
		if err := db.Exec(`UPDATE cron_jobs SET execution_mode = 'new_conversation' WHERE conversation_id = '' OR conversation_id IS NULL`); err != nil {
			return err
		}

		messageColumns, err := migrationColumnNamesFromPragma(db, "table_info(messages)", nil)
		if err != nil {
			return err
		}
		if _, exists := messageColumns["hidden"]; !exists {
			if err := db.Exec(`ALTER TABLE messages ADD COLUMN hidden INTEGER DEFAULT 0`); err != nil {
				return err
			}
		}

		log.Printf("[Migration v22] Removed type CHECK, added cron columns, hidden messages")
		return nil
	},
	Down: func(_ migrationSqliteDriver) error {
		log.Printf("[Migration v22] Rollback skipped: re-adding CHECK constraint could reject existing data.")
		return nil
	},
}

// ALL_MIGRATIONS mirrors the ordered TypeScript migration list.
var ALL_MIGRATIONS = []IMigration{
	migrationV1, migrationV2, migrationV3, migrationV4, migrationV5, migrationV6,
	migrationV7, migrationV8, migrationV9, migrationV10, migrationV11, migrationV12,
	migrationV13, migrationV14, migrationV15, migrationV16, migrationV17, migrationV18,
	migrationV19, migrationV20, migrationV21, migrationV22,
}

// GetMigrationsToRun mirrors getMigrationsToRun() from TypeScript.
func GetMigrationsToRun(fromVersion int, toVersion int) []IMigration {
	migrations := make([]IMigration, 0, len(ALL_MIGRATIONS))
	for _, migration := range ALL_MIGRATIONS {
		if migration.Version > fromVersion && migration.Version <= toVersion {
			migrations = append(migrations, migration)
		}
	}

	sort.Slice(migrations, func(i int, j int) bool {
		return migrations[i].Version < migrations[j].Version
	})

	return migrations
}

// GetMigrationsToRollback mirrors getMigrationsToRollback() from TypeScript.
func GetMigrationsToRollback(fromVersion int, toVersion int) []IMigration {
	migrations := make([]IMigration, 0, len(ALL_MIGRATIONS))
	for _, migration := range ALL_MIGRATIONS {
		if migration.Version > toVersion && migration.Version <= fromVersion {
			migrations = append(migrations, migration)
		}
	}

	sort.Slice(migrations, func(i int, j int) bool {
		return migrations[i].Version > migrations[j].Version
	})

	return migrations
}

// RunMigrations mirrors runMigrations() from TypeScript.
func RunMigrations(db migrationSqliteDriver, fromVersion int, toVersion int) error {
	if fromVersion == toVersion {
		log.Printf("[Migrations] Already at target version")
		return nil
	}

	if fromVersion > toVersion {
		return fmt.Errorf("[Migrations] Downgrade not supported in production. Use rollbackMigration() for testing only.")
	}

	migrations := GetMigrationsToRun(fromVersion, toVersion)
	if len(migrations) == 0 {
		log.Printf("[Migrations] No migrations needed from v%d to v%d", fromVersion, toVersion)
		return nil
	}

	log.Printf("[Migrations] Running %d migrations from v%d to v%d", len(migrations), fromVersion, toVersion)

	if _, err := db.Pragma("foreign_keys = OFF", nil); err != nil {
		return err
	}

	runAll := db.Transaction(func() error {
		for _, migration := range migrations {
			log.Printf("[Migrations] Running migration v%d: %s", migration.Version, migration.Name)

			if err := migration.Up(db); err != nil {
				log.Printf("[Migrations] ✗ Migration v%d failed: %v", migration.Version, err)
				return err
			}

			log.Printf("[Migrations] ✓ Migration v%d completed", migration.Version)
		}

		fkViolations, err := db.Pragma("foreign_key_check", nil)
		if err != nil {
			return err
		}

		violationCount, err := migrationRowCount(fkViolations)
		if err != nil {
			return err
		}

		if violationCount > 0 {
			log.Printf("[Migrations] Foreign key violations detected: %v", fkViolations)
			return fmt.Errorf("[Migrations] Foreign key check failed: %d violation(s)", violationCount)
		}

		return nil
	})
	if runAll == nil {
		return fmt.Errorf("transaction returned nil runner")
	}

	err := runAll()
	if err != nil {
		log.Printf("[Migrations] Migration failed, all changes rolled back: %v", err)
	}

	if _, pragmaErr := db.Pragma("foreign_keys = ON", nil); pragmaErr != nil {
		if err != nil {
			return fmt.Errorf("%w; failed to re-enable foreign_keys: %v", err, pragmaErr)
		}
		return pragmaErr
	}

	if err != nil {
		return err
	}

	log.Printf("[Migrations] All migrations completed successfully")
	return nil
}

// RollbackMigrations mirrors rollbackMigrations() from TypeScript.
func RollbackMigrations(db migrationSqliteDriver, fromVersion int, toVersion int) error {
	if fromVersion <= toVersion {
		return fmt.Errorf("[Migrations] Cannot rollback to a higher or equal version")
	}

	migrations := GetMigrationsToRollback(fromVersion, toVersion)
	if len(migrations) == 0 {
		log.Printf("[Migrations] No rollback needed from v%d to v%d", fromVersion, toVersion)
		return nil
	}

	log.Printf("[Migrations] Rolling back %d migrations from v%d to v%d", len(migrations), fromVersion, toVersion)
	log.Printf("[Migrations] WARNING: This may cause data loss!")

	if _, err := db.Pragma("foreign_keys = OFF", nil); err != nil {
		return err
	}

	rollbackAll := db.Transaction(func() error {
		for _, migration := range migrations {
			log.Printf("[Migrations] Rolling back migration v%d: %s", migration.Version, migration.Name)

			if err := migration.Down(db); err != nil {
				log.Printf("[Migrations] ✗ Rollback v%d failed: %v", migration.Version, err)
				return err
			}

			log.Printf("[Migrations] ✓ Rollback v%d completed", migration.Version)
		}

		fkViolations, err := db.Pragma("foreign_key_check", nil)
		if err != nil {
			return err
		}

		violationCount, err := migrationRowCount(fkViolations)
		if err != nil {
			return err
		}

		if violationCount > 0 {
			log.Printf("[Migrations] Foreign key violations detected after rollback: %v", fkViolations)
			return fmt.Errorf("[Migrations] Foreign key check failed: %d violation(s)", violationCount)
		}

		return nil
	})
	if rollbackAll == nil {
		return fmt.Errorf("transaction returned nil runner")
	}

	err := rollbackAll()
	if err != nil {
		log.Printf("[Migrations] Rollback failed: %v", err)
	}

	if _, pragmaErr := db.Pragma("foreign_keys = ON", nil); pragmaErr != nil {
		if err != nil {
			return fmt.Errorf("%w; failed to re-enable foreign_keys: %v", err, pragmaErr)
		}
		return pragmaErr
	}

	if err != nil {
		return err
	}

	log.Printf("[Migrations] All rollbacks completed successfully")
	return nil
}

// GetMigrationHistory mirrors the simplified TypeScript implementation.
func GetMigrationHistory(db migrationSqliteDriver) ([]MigrationHistoryEntry, error) {
	currentVersion, err := migrationReadUserVersion(db)
	if err != nil {
		return nil, err
	}

	return []MigrationHistoryEntry{
		{
			Version:   currentVersion,
			Name:      "Current schema version",
			Timestamp: time.Now().UnixMilli(),
		},
	}, nil
}

// IsMigrationApplied mirrors isMigrationApplied() from TypeScript.
func IsMigrationApplied(db migrationSqliteDriver, version int) (bool, error) {
	currentVersion, err := migrationReadUserVersion(db)
	if err != nil {
		return false, err
	}

	return currentVersion >= version, nil
}
