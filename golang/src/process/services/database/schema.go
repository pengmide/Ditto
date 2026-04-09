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
)

// TODO(refactor-go): Replace these local schema-only driver contracts with
// direct imports from process/services/database/drivers once those Go files are
// package-complete. They remain local so this file can compile in isolation
// without adding shims in external placeholder files.
type schemaPragmaOptions struct {
	Simple *bool `json:"simple,omitempty"`
}

type schemaSqliteDriver interface {
	Exec(sql string) error
	Pragma(sql string, options *schemaPragmaOptions) (any, error)
}

// CurrentDBVersion mirrors CURRENT_DB_VERSION from schema.ts.
const CurrentDBVersion = 22

// InitSchema mirrors initSchema() from TypeScript.
func InitSchema(db schemaSqliteDriver) error {
	if _, err := db.Pragma("foreign_keys = ON", nil); err != nil {
		return err
	}

	if _, err := db.Pragma("busy_timeout = 5000", nil); err != nil {
		return err
	}

	if _, err := db.Pragma("journal_mode = WAL", nil); err != nil {
		log.Printf("[Database] Failed to enable WAL mode, using default journal mode: %v", err)
	}

	sqls := []string{
		`CREATE TABLE IF NOT EXISTS users (
    id TEXT PRIMARY KEY,
    username TEXT UNIQUE NOT NULL,
    email TEXT UNIQUE,
    password_hash TEXT NOT NULL,
    avatar_path TEXT,
    jwt_secret TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    last_login INTEGER
  )`,
		"CREATE INDEX IF NOT EXISTS idx_users_username ON users(username)",
		"CREATE INDEX IF NOT EXISTS idx_users_email ON users(email)",

		`CREATE TABLE IF NOT EXISTS conversations (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    name TEXT NOT NULL,
    type TEXT NOT NULL,
    extra TEXT NOT NULL,
    model TEXT,
    status TEXT CHECK(status IN ('pending', 'running', 'finished')),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
  )`,
		"CREATE INDEX IF NOT EXISTS idx_conversations_user_id ON conversations(user_id)",
		"CREATE INDEX IF NOT EXISTS idx_conversations_updated_at ON conversations(updated_at)",
		"CREATE INDEX IF NOT EXISTS idx_conversations_type ON conversations(type)",
		"CREATE INDEX IF NOT EXISTS idx_conversations_user_updated ON conversations(user_id, updated_at DESC)",

		`CREATE TABLE IF NOT EXISTS messages (
    id TEXT PRIMARY KEY,
    conversation_id TEXT NOT NULL,
    msg_id TEXT,
    type TEXT NOT NULL,
    content TEXT NOT NULL,
    position TEXT CHECK(position IN ('left', 'right', 'center', 'pop')),
    status TEXT CHECK(status IN ('finish', 'pending', 'error', 'work')),
    created_at INTEGER NOT NULL,
    FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE
  )`,
		"CREATE INDEX IF NOT EXISTS idx_messages_conversation_id ON messages(conversation_id)",
		"CREATE INDEX IF NOT EXISTS idx_messages_created_at ON messages(created_at)",
		"CREATE INDEX IF NOT EXISTS idx_messages_type ON messages(type)",
		"CREATE INDEX IF NOT EXISTS idx_messages_msg_id ON messages(msg_id)",
		"CREATE INDEX IF NOT EXISTS idx_messages_conversation_created ON messages(conversation_id, created_at)",

		`CREATE TABLE IF NOT EXISTS teams (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    name TEXT NOT NULL,
    workspace TEXT NOT NULL,
    workspace_mode TEXT NOT NULL DEFAULT 'shared',
    lead_agent_id TEXT NOT NULL DEFAULT '',
    agents TEXT NOT NULL DEFAULT '[]',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
  )`,
		"CREATE INDEX IF NOT EXISTS idx_teams_user_id ON teams(user_id)",
		"CREATE INDEX IF NOT EXISTS idx_teams_updated_at ON teams(updated_at)",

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
	}

	for _, sql := range sqls {
		if err := db.Exec(sql); err != nil {
			return err
		}
	}

	log.Printf("[Database] Schema initialized successfully")
	return nil
}

// GetDatabaseVersion mirrors getDatabaseVersion() from TypeScript.
func GetDatabaseVersion(db schemaSqliteDriver) (int, error) {
	simple := true
	value, err := db.Pragma("user_version", &schemaPragmaOptions{Simple: &simple})
	if err != nil {
		return 0, nil
	}

	return schemaInt(value)
}

// SetDatabaseVersion mirrors setDatabaseVersion() from TypeScript.
func SetDatabaseVersion(db schemaSqliteDriver, version int) error {
	_, err := db.Pragma(fmt.Sprintf("user_version = %d", version), nil)
	return err
}

func schemaInt(value any) (int, error) {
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
			return 0, fmt.Errorf("expected numeric user_version, got nil")
		}
		reflected = reflected.Elem()
	}

	if !reflected.IsValid() {
		return 0, fmt.Errorf("expected numeric user_version, got invalid value")
	}

	switch reflected.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return int(reflected.Int()), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return int(reflected.Uint()), nil
	case reflect.Float32, reflect.Float64:
		return int(reflected.Float()), nil
	}

	return 0, fmt.Errorf("unsupported user_version type %T", value)
}
