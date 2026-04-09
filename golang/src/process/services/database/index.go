/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package database

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	commonconfig "ditto-golang/src/common/config"
	"ditto-golang/src/common/platform"
	channels "ditto-golang/src/process/channels"
	channelutils "ditto-golang/src/process/channels/utils"
	"ditto-golang/src/process/services/database/drivers"
)

type databaseIndexRunResult struct {
	Changes int `json:"changes"`
}

type databaseIndexPreparedStatement interface {
	Run(args ...any) (databaseIndexRunResult, error)
	Get(args ...any) (any, error)
	All(args ...any) (any, error)
}

type databaseIndexDriver interface {
	Prepare(sql string) databaseIndexPreparedStatement
	Exec(sql string) error
	Pragma(sql string, options any) (any, error)
	Transaction(fn func() error) func() error
	Close() error
}

type databaseIndexSchemaDriver struct {
	driver databaseIndexDriver
}

func (wrapper databaseIndexSchemaDriver) Exec(sql string) error {
	return wrapper.driver.Exec(sql)
}

func (wrapper databaseIndexSchemaDriver) Pragma(sql string, options *schemaPragmaOptions) (any, error) {
	return wrapper.driver.Pragma(sql, options)
}

type databaseIndexMigrationStatement struct {
	statement databaseIndexPreparedStatement
}

func (wrapper databaseIndexMigrationStatement) All(args ...any) (any, error) {
	return wrapper.statement.All(args...)
}

type databaseIndexMigrationDriver struct {
	driver databaseIndexDriver
}

func (wrapper databaseIndexMigrationDriver) Prepare(sql string) migrationStatement {
	statement := wrapper.driver.Prepare(sql)
	if statement == nil {
		return nil
	}

	return databaseIndexMigrationStatement{statement: statement}
}

func (wrapper databaseIndexMigrationDriver) Exec(sql string) error {
	return wrapper.driver.Exec(sql)
}

func (wrapper databaseIndexMigrationDriver) Pragma(sql string, options *migrationPragmaOptions) (any, error) {
	return wrapper.driver.Pragma(sql, options)
}

func (wrapper databaseIndexMigrationDriver) Transaction(fn func() error) func() error {
	return wrapper.driver.Transaction(fn)
}

// TODO(refactor-go): Replace these local remote-agent placeholders with direct
// imports from process/agent/remote once that package is migrated and package-complete.
type RemoteAgentStatus string

const remoteAgentStatusUnknown RemoteAgentStatus = "unknown"

type RemoteAgentConfig struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Protocol         string            `json:"protocol"`
	URL              string            `json:"url"`
	AuthType         string            `json:"authType"`
	AuthToken        *string           `json:"authToken,omitempty"`
	Avatar           *string           `json:"avatar,omitempty"`
	Description      *string           `json:"description,omitempty"`
	DeviceID         *string           `json:"deviceId,omitempty"`
	DevicePublicKey  *string           `json:"devicePublicKey,omitempty"`
	DevicePrivateKey *string           `json:"devicePrivateKey,omitempty"`
	DeviceToken      *string           `json:"deviceToken,omitempty"`
	AllowInsecure    bool              `json:"allowInsecure"`
	Status           RemoteAgentStatus `json:"status"`
	LastConnectedAt  *int64            `json:"lastConnectedAt,omitempty"`
	CreatedAt        int64             `json:"createdAt"`
	UpdatedAt        int64             `json:"updatedAt"`
}

type databaseIndexCountRow struct {
	Count int `json:"count"`
}

type databaseIndexConversationMessageSearchRow struct {
	IConversationRow
	MessageID        string       `json:"message_id"`
	MessageType      TMessageType `json:"message_type"`
	MessageContent   string       `json:"message_content"`
	MessageCreatedAt int64        `json:"message_created_at"`
}

type databaseIndexAssistantPluginRow struct {
	ID            string  `json:"id"`
	Type          string  `json:"type"`
	Name          string  `json:"name"`
	Enabled       int     `json:"enabled"`
	Config        string  `json:"config"`
	Status        *string `json:"status,omitempty"`
	LastConnected *int64  `json:"last_connected,omitempty"`
	CreatedAt     int64   `json:"created_at"`
	UpdatedAt     int64   `json:"updated_at"`
}

type databaseIndexStoredChannelPluginConfig struct {
	Credentials *channels.PluginCredentials   `json:"credentials,omitempty"`
	Config      *channels.PluginConfigOptions `json:"config,omitempty"`
}

type databaseIndexRemoteAgentRow struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	Protocol         string  `json:"protocol"`
	URL              string  `json:"url"`
	AuthType         string  `json:"auth_type"`
	AuthToken        *string `json:"auth_token,omitempty"`
	Avatar           *string `json:"avatar,omitempty"`
	Description      *string `json:"description,omitempty"`
	DeviceID         *string `json:"device_id,omitempty"`
	DevicePublicKey  *string `json:"device_public_key,omitempty"`
	DevicePrivateKey *string `json:"device_private_key,omitempty"`
	DeviceToken      *string `json:"device_token,omitempty"`
	AllowInsecure    *int    `json:"allow_insecure,omitempty"`
	Status           *string `json:"status,omitempty"`
	LastConnectedAt  *int64  `json:"last_connected_at,omitempty"`
	CreatedAt        int64   `json:"created_at"`
	UpdatedAt        int64   `json:"updated_at"`
}

type AionUIDatabase struct {
	db                        databaseIndexDriver
	defaultUserID             string
	systemPasswordPlaceholder string
}

var (
	dbInstanceMu sync.Mutex
	dbResolved   *AionUIDatabase
)

func CreateAionUIDatabase(dbPath string) (*AionUIDatabase, error) {
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}

	driver, err := databaseIndexCreateDriver(dbPath)
	if err == nil {
		instance := &AionUIDatabase{
			db:                        driver,
			defaultUserID:             "system_default_user",
			systemPasswordPlaceholder: "",
		}
		if initErr := instance.initialize(); initErr != nil {
			return nil, initErr
		}
		return instance, nil
	}

	message := err.Error()
	if strings.Contains(message, "NODE_MODULE_VERSION") ||
		strings.Contains(message, "was compiled against") ||
		strings.Contains(message, "dlopen") {
		log.Printf("[Database] Native module load error; recovery skipped: %s", message)
		return nil, err
	}

	log.Printf("[Database] Failed to initialize, attempting recovery: %v", err)

	if _, statErr := os.Stat(dbPath); statErr == nil {
		backupPath := fmt.Sprintf("%s.backup.%d", dbPath, time.Now().UnixMilli())
		if renameErr := os.Rename(dbPath, backupPath); renameErr == nil {
			log.Printf("[Database] Backed up corrupted database to: %s", backupPath)
		} else if removeErr := os.Remove(dbPath); removeErr == nil {
			log.Printf("[Database] Deleted corrupted database file")
		} else {
			return nil, fmt.Errorf(
				"database is corrupted and cannot be recovered. Please manually delete: %s: %w",
				dbPath,
				removeErr,
			)
		}
	}

	for _, suffix := range []string{"-wal", "-shm"} {
		sidecar := dbPath + suffix
		if _, statErr := os.Stat(sidecar); statErr != nil {
			continue
		}

		if removeErr := os.Remove(sidecar); removeErr != nil {
			log.Printf("[Database] Could not remove sidecar %s: %v", sidecar, removeErr)
		} else {
			log.Printf("[Database] Removed stale WAL sidecar: %s", sidecar)
		}
	}

	driver, err = databaseIndexCreateDriver(dbPath)
	if err != nil {
		return nil, err
	}

	instance := &AionUIDatabase{
		db:                        driver,
		defaultUserID:             "system_default_user",
		systemPasswordPlaceholder: "",
	}
	if initErr := instance.initialize(); initErr != nil {
		return nil, initErr
	}

	return instance, nil
}

func (database *AionUIDatabase) initialize() error {
	if err := InitSchema(databaseIndexSchemaDriver{driver: database.db}); err != nil {
		log.Printf("[Database] Initialization failed: %v", err)
		return err
	}

	currentVersion, err := GetDatabaseVersion(databaseIndexSchemaDriver{driver: database.db})
	if err != nil {
		log.Printf("[Database] Initialization failed: %v", err)
		return err
	}

	if currentVersion < CurrentDBVersion {
		if err := database.runMigrations(currentVersion, CurrentDBVersion); err != nil {
			log.Printf("[Database] Initialization failed: %v", err)
			return err
		}

		if err := SetDatabaseVersion(databaseIndexSchemaDriver{driver: database.db}, CurrentDBVersion); err != nil {
			log.Printf("[Database] Initialization failed: %v", err)
			return err
		}
	}

	if err := database.ensureSystemUser(); err != nil {
		log.Printf("[Database] Initialization failed: %v", err)
		return err
	}

	return nil
}

func (database *AionUIDatabase) runMigrations(from int, to int) error {
	return RunMigrations(databaseIndexMigrationDriver{driver: database.db}, from, to)
}

func (database *AionUIDatabase) ensureSystemUser() error {
	now := time.Now().UnixMilli()
	statement := database.db.Prepare(
		`INSERT OR IGNORE INTO users (id, username, email, password_hash, avatar_path, created_at, updated_at, last_login, jwt_secret)
         VALUES (?, ?, NULL, ?, NULL, ?, ?, NULL, NULL)`,
	)
	if statement == nil {
		return fmt.Errorf("prepare returned nil for ensureSystemUser")
	}

	_, err := statement.Run(
		database.defaultUserID,
		database.defaultUserID,
		database.systemPasswordPlaceholder,
		now,
		now,
	)
	return err
}

func (database *AionUIDatabase) GetSystemUser() *IUser {
	statement := database.db.Prepare("SELECT * FROM users WHERE id = ?")
	if statement == nil {
		return nil
	}

	row, err := statement.Get(database.defaultUserID)
	if err != nil {
		return nil
	}

	user, ok, err := databaseIndexDecodeStruct[IUser](row)
	if err != nil || !ok {
		return nil
	}

	return &user
}

func (database *AionUIDatabase) SetSystemUserCredentials(username string, passwordHash string) {
	statement := database.db.Prepare(
		`UPDATE users
         SET username = ?, password_hash = ?, updated_at = ?, created_at = COALESCE(created_at, ?)
         WHERE id = ?`,
	)
	if statement == nil {
		return
	}

	now := time.Now().UnixMilli()
	_, _ = statement.Run(username, passwordHash, now, now, database.defaultUserID)
}

func (database *AionUIDatabase) UpdateUserUsername(userID string, username string) IQueryResult[bool] {
	statement := database.db.Prepare("UPDATE users SET username = ?, updated_at = ? WHERE id = ?")
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for updateUserUsername"), ptr(false))
	}

	now := time.Now().UnixMilli()
	if _, err := statement.Run(username, now, userID); err != nil {
		return databaseIndexErrorResult[bool](err, ptr(false))
	}

	return databaseIndexSuccessResult(true)
}

func (database *AionUIDatabase) GetDriver() databaseIndexDriver {
	return database.db
}

func (database *AionUIDatabase) Close() {
	if database == nil || database.db == nil {
		return
	}

	if err := database.db.Close(); err != nil {
		log.Printf("[Database] Close error: %v", err)
	}
}

func (database *AionUIDatabase) CreateUser(
	username string,
	email *string,
	passwordHash string,
) IQueryResult[IUser] {
	statement := database.db.Prepare(
		`INSERT INTO users (id, username, email, password_hash, avatar_path, created_at, updated_at, last_login)
        VALUES (?, ?, ?, ?, NULL, ?, ?, NULL)`,
	)
	if statement == nil {
		return databaseIndexErrorResult[IUser](fmt.Errorf("prepare returned nil for createUser"), nil)
	}

	userID := fmt.Sprintf("user_%d", time.Now().UnixMilli())
	now := time.Now().UnixMilli()
	emailValue := any(nil)
	if email != nil {
		emailValue = *email
	}

	if _, err := statement.Run(userID, username, emailValue, passwordHash, now, now); err != nil {
		return databaseIndexErrorResult[IUser](err, nil)
	}

	user := IUser{
		ID:           userID,
		Username:     username,
		Email:        clonePtr(email),
		PasswordHash: passwordHash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	return databaseIndexSuccessResult(user)
}

func (database *AionUIDatabase) GetUser(userID string) IQueryResult[IUser] {
	statement := database.db.Prepare("SELECT * FROM users WHERE id = ?")
	if statement == nil {
		return databaseIndexErrorResult[IUser](fmt.Errorf("prepare returned nil for getUser"), nil)
	}

	row, err := statement.Get(userID)
	if err != nil {
		return databaseIndexErrorResult[IUser](err, nil)
	}

	user, ok, err := databaseIndexDecodeStruct[IUser](row)
	if err != nil {
		return databaseIndexErrorResult[IUser](err, nil)
	}
	if !ok {
		return IQueryResult[IUser]{
			Success: false,
			Error:   ptr("User not found"),
		}
	}

	return databaseIndexSuccessResult(user)
}

func (database *AionUIDatabase) GetUserByUsername(username string) IQueryResult[IUser] {
	statement := database.db.Prepare("SELECT * FROM users WHERE username = ?")
	if statement == nil {
		return databaseIndexErrorResult[IUser](fmt.Errorf("prepare returned nil for getUserByUsername"), nil)
	}

	row, err := statement.Get(username)
	if err != nil {
		return IQueryResult[IUser]{Success: false, Error: ptr(err.Error())}
	}

	user, ok, err := databaseIndexDecodeStruct[IUser](row)
	if err != nil {
		return IQueryResult[IUser]{Success: false, Error: ptr(err.Error())}
	}
	if !ok {
		return IQueryResult[IUser]{Success: true}
	}

	return databaseIndexSuccessResult(user)
}

func (database *AionUIDatabase) GetAllUsers() IQueryResult[[]IUser] {
	statement := database.db.Prepare("SELECT * FROM users ORDER BY created_at ASC")
	if statement == nil {
		return databaseIndexErrorResult[[]IUser](
			fmt.Errorf("prepare returned nil for getAllUsers"),
			ptr([]IUser{}),
		)
	}

	rows, err := statement.All()
	if err != nil {
		return databaseIndexErrorResult[[]IUser](err, ptr([]IUser{}))
	}

	users, err := databaseIndexDecodeSlice[IUser](rows)
	if err != nil {
		return databaseIndexErrorResult[[]IUser](err, ptr([]IUser{}))
	}

	return databaseIndexSuccessResult(databaseIndexSliceOrEmpty(users))
}

func (database *AionUIDatabase) GetUserCount() IQueryResult[int] {
	statement := database.db.Prepare("SELECT COUNT(*) as count FROM users")
	if statement == nil {
		return databaseIndexErrorResult[int](fmt.Errorf("prepare returned nil for getUserCount"), ptr(0))
	}

	row, err := statement.Get()
	if err != nil {
		return databaseIndexErrorResult[int](err, ptr(0))
	}

	countRow, ok, err := databaseIndexDecodeStruct[databaseIndexCountRow](row)
	if err != nil {
		return databaseIndexErrorResult[int](err, ptr(0))
	}
	if !ok {
		return databaseIndexSuccessResult(0)
	}

	return databaseIndexSuccessResult(countRow.Count)
}

func (database *AionUIDatabase) HasUsers() IQueryResult[bool] {
	statement := database.db.Prepare(
		`SELECT COUNT(*) as count FROM users WHERE password_hash IS NOT NULL AND TRIM(password_hash) != ''`,
	)
	if statement == nil {
		return IQueryResult[bool]{Success: false, Error: ptr("prepare returned nil for hasUsers")}
	}

	row, err := statement.Get()
	if err != nil {
		return IQueryResult[bool]{Success: false, Error: ptr(err.Error())}
	}

	countRow, ok, err := databaseIndexDecodeStruct[databaseIndexCountRow](row)
	if err != nil {
		return IQueryResult[bool]{Success: false, Error: ptr(err.Error())}
	}
	if !ok {
		return databaseIndexSuccessResult(false)
	}

	return databaseIndexSuccessResult(countRow.Count > 0)
}

func (database *AionUIDatabase) UpdateUserLastLogin(userID string) IQueryResult[bool] {
	statement := database.db.Prepare("UPDATE users SET last_login = ?, updated_at = ? WHERE id = ?")
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for updateUserLastLogin"), ptr(false))
	}

	now := time.Now().UnixMilli()
	if _, err := statement.Run(now, now, userID); err != nil {
		return databaseIndexErrorResult[bool](err, ptr(false))
	}

	return databaseIndexSuccessResult(true)
}

func (database *AionUIDatabase) UpdateUserPassword(userID string, newPasswordHash string) IQueryResult[bool] {
	statement := database.db.Prepare("UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?")
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for updateUserPassword"), ptr(false))
	}

	now := time.Now().UnixMilli()
	if _, err := statement.Run(newPasswordHash, now, userID); err != nil {
		return databaseIndexErrorResult[bool](err, ptr(false))
	}

	return databaseIndexSuccessResult(true)
}

func (database *AionUIDatabase) UpdateUserJWTSecret(userID string, jwtSecret string) IQueryResult[bool] {
	statement := database.db.Prepare("UPDATE users SET jwt_secret = ?, updated_at = ? WHERE id = ?")
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for updateUserJWTSecret"), ptr(false))
	}

	now := time.Now().UnixMilli()
	if _, err := statement.Run(jwtSecret, now, userID); err != nil {
		return databaseIndexErrorResult[bool](err, ptr(false))
	}

	return databaseIndexSuccessResult(true)
}

func (database *AionUIDatabase) CreateConversation(
	conversation TChatConversation,
	userID ...string,
) IQueryResult[TChatConversation] {
	finalUserID := database.defaultUserID
	if len(userID) > 0 && userID[0] != "" {
		finalUserID = userID[0]
	}

	row, err := ConversationToRow(conversation, finalUserID)
	if err != nil {
		return databaseIndexErrorResult[TChatConversation](err, nil)
	}

	statement := database.db.Prepare(
		`INSERT INTO conversations (id, user_id, name, type, extra, model, status, source, channel_chat_id, created_at, updated_at)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	)
	if statement == nil {
		return databaseIndexErrorResult[TChatConversation](fmt.Errorf("prepare returned nil for createConversation"), nil)
	}

	if _, err := statement.Run(
		row.ID,
		row.UserID,
		row.Name,
		row.Type,
		row.Extra,
		row.Model,
		row.Status,
		row.Source,
		row.ChannelChatID,
		row.CreatedAt,
		row.UpdatedAt,
	); err != nil {
		return databaseIndexErrorResult[TChatConversation](err, nil)
	}

	return databaseIndexSuccessResult(conversation)
}

func (database *AionUIDatabase) GetConversation(conversationID string) IQueryResult[TChatConversation] {
	statement := database.db.Prepare("SELECT * FROM conversations WHERE id = ?")
	if statement == nil {
		return databaseIndexErrorResult[TChatConversation](fmt.Errorf("prepare returned nil for getConversation"), nil)
	}

	rowValue, err := statement.Get(conversationID)
	if err != nil {
		return databaseIndexErrorResult[TChatConversation](err, nil)
	}

	row, ok, err := databaseIndexDecodeStruct[IConversationRow](rowValue)
	if err != nil {
		return databaseIndexErrorResult[TChatConversation](err, nil)
	}
	if !ok {
		return IQueryResult[TChatConversation]{
			Success: false,
			Error:   ptr("Conversation not found"),
		}
	}

	conversation, err := RowToConversation(row)
	if err != nil {
		return databaseIndexErrorResult[TChatConversation](err, nil)
	}

	return databaseIndexSuccessResult(conversation)
}

func (database *AionUIDatabase) FindChannelConversation(
	source ConversationSource,
	channelChatID string,
	conversationType string,
	backend *string,
	userID *string,
) IQueryResult[TChatConversation] {
	finalUserID := database.defaultUserID
	if userID != nil && *userID != "" {
		finalUserID = *userID
	}

	var (
		statement databaseIndexPreparedStatement
		rowValue  any
		err       error
	)

	if backend != nil && *backend != "" {
		statement = database.db.Prepare(
			`
            SELECT * FROM conversations
            WHERE user_id = ? AND source = ? AND channel_chat_id = ? AND type = ?
              AND json_extract(extra, '$.backend') = ?
            ORDER BY updated_at DESC
            LIMIT 1
          `,
		)
		if statement == nil {
			return databaseIndexErrorResult[TChatConversation](
				fmt.Errorf("prepare returned nil for findChannelConversation"),
				nil,
			)
		}

		rowValue, err = statement.Get(finalUserID, source, channelChatID, conversationType, *backend)
	} else {
		statement = database.db.Prepare(
			`
            SELECT * FROM conversations
            WHERE user_id = ? AND source = ? AND channel_chat_id = ? AND type = ?
            ORDER BY updated_at DESC
            LIMIT 1
          `,
		)
		if statement == nil {
			return databaseIndexErrorResult[TChatConversation](
				fmt.Errorf("prepare returned nil for findChannelConversation"),
				nil,
			)
		}

		rowValue, err = statement.Get(finalUserID, source, channelChatID, conversationType)
	}
	if err != nil {
		return databaseIndexErrorResult[TChatConversation](err, nil)
	}

	row, ok, err := databaseIndexDecodeStruct[IConversationRow](rowValue)
	if err != nil {
		return databaseIndexErrorResult[TChatConversation](err, nil)
	}
	if !ok {
		return IQueryResult[TChatConversation]{Success: true}
	}

	conversation, err := RowToConversation(row)
	if err != nil {
		return databaseIndexErrorResult[TChatConversation](err, nil)
	}

	return databaseIndexSuccessResult(conversation)
}

func (database *AionUIDatabase) UpdateChannelConversationModel(
	source ConversationSource,
	conversationType string,
	model TProviderWithModel,
	userID *string,
) IQueryResult[int] {
	finalUserID := database.defaultUserID
	if userID != nil && *userID != "" {
		finalUserID = *userID
	}

	modelJSON, err := json.Marshal(model)
	if err != nil {
		return databaseIndexErrorResult[int](err, nil)
	}

	statement := database.db.Prepare(
		`
        UPDATE conversations SET model = ?, updated_at = ?
        WHERE user_id = ? AND source = ? AND type = ?
      `,
	)
	if statement == nil {
		return databaseIndexErrorResult[int](fmt.Errorf("prepare returned nil for updateChannelConversationModel"), nil)
	}

	now := time.Now().UnixMilli()
	result, err := statement.Run(string(modelJSON), now, finalUserID, source, conversationType)
	if err != nil {
		return databaseIndexErrorResult[int](err, nil)
	}

	return databaseIndexSuccessResult(result.Changes)
}

func (database *AionUIDatabase) GetUserConversations(
	userID *string,
	page int,
	pageSize int,
) IPaginatedResult[TChatConversation] {
	finalUserID := database.defaultUserID
	if userID != nil && *userID != "" {
		finalUserID = *userID
	}
	if pageSize <= 0 {
		pageSize = 50
	}
	if page < 0 {
		page = 0
	}

	countStatement := database.db.Prepare("SELECT COUNT(*) as count FROM conversations WHERE user_id = ?")
	if countStatement == nil {
		return databaseIndexConversationPageResult(nil, 0, page, pageSize)
	}

	countValue, err := countStatement.Get(finalUserID)
	if err != nil {
		log.Printf("[Database] Get conversations count error: %v", err)
		return databaseIndexConversationPageResult(nil, 0, page, pageSize)
	}

	countRow, _, err := databaseIndexDecodeStruct[databaseIndexCountRow](countValue)
	if err != nil {
		log.Printf("[Database] Get conversations decode count error: %v", err)
		return databaseIndexConversationPageResult(nil, 0, page, pageSize)
	}

	rowsStatement := database.db.Prepare(
		`
            SELECT *
            FROM conversations
            WHERE user_id = ?
            ORDER BY updated_at DESC LIMIT ?
            OFFSET ?
          `,
	)
	if rowsStatement == nil {
		return databaseIndexConversationPageResult(nil, 0, page, pageSize)
	}

	rowsValue, err := rowsStatement.All(finalUserID, pageSize, page*pageSize)
	if err != nil {
		log.Printf("[Database] Get conversations error: %v", err)
		return databaseIndexConversationPageResult(nil, 0, page, pageSize)
	}

	rows, err := databaseIndexDecodeSlice[IConversationRow](rowsValue)
	if err != nil {
		log.Printf("[Database] Get conversations decode rows error: %v", err)
		return databaseIndexConversationPageResult(nil, 0, page, pageSize)
	}

	data := make([]TChatConversation, 0, len(rows))
	for _, row := range rows {
		conversation, convertErr := RowToConversation(row)
		if convertErr != nil {
			log.Printf("[Database] Skipping conversation row with unknown type: %s %s", row.Type, row.ID)
			continue
		}
		data = append(data, conversation)
	}

	return databaseIndexConversationPageResult(data, countRow.Count, page, pageSize)
}

func (database *AionUIDatabase) GetConversationsByCronJobID(cronJobID string) []TChatConversation {
	statement := database.db.Prepare(
		`SELECT * FROM conversations WHERE json_extract(extra, '$.cronJobId') = ? ORDER BY created_at DESC`,
	)
	if statement == nil {
		return []TChatConversation{}
	}

	rowsValue, err := statement.All(cronJobID)
	if err != nil {
		return []TChatConversation{}
	}

	rows, err := databaseIndexDecodeSlice[IConversationRow](rowsValue)
	if err != nil {
		return []TChatConversation{}
	}

	result := make([]TChatConversation, 0, len(rows))
	for _, row := range rows {
		conversation, convertErr := RowToConversation(row)
		if convertErr != nil {
			log.Printf("[Database] Skipping conversation row with unknown type: %s %s", row.Type, row.ID)
			continue
		}
		result = append(result, conversation)
	}

	return result
}

func (database *AionUIDatabase) UpdateConversation(
	conversationID string,
	updates map[string]any,
) IQueryResult[bool] {
	existing := database.GetConversation(conversationID)
	if !existing.Success || existing.Data == nil {
		return IQueryResult[bool]{Success: false, Error: ptr("Conversation not found")}
	}

	updated := make(TChatConversation, len(*existing.Data)+len(updates)+1)
	for key, value := range *existing.Data {
		updated[key] = value
	}
	for key, value := range updates {
		updated[key] = value
	}
	updated["modifyTime"] = time.Now().UnixMilli()

	row, err := ConversationToRow(updated, database.defaultUserID)
	if err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	statement := database.db.Prepare(
		`
        UPDATE conversations
        SET name       = ?,
            extra      = ?,
            model      = ?,
            status     = ?,
            updated_at = ?
        WHERE id = ?
      `,
	)
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for updateConversation"), nil)
	}

	if _, err := statement.Run(row.Name, row.Extra, row.Model, row.Status, row.UpdatedAt, conversationID); err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	return databaseIndexSuccessResult(true)
}

func (database *AionUIDatabase) DeleteConversation(conversationID string) IQueryResult[bool] {
	statement := database.db.Prepare("DELETE FROM conversations WHERE id = ?")
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for deleteConversation"), nil)
	}

	result, err := statement.Run(conversationID)
	if err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	return databaseIndexSuccessResult(result.Changes > 0)
}

func (database *AionUIDatabase) InsertMessage(message TMessage) IQueryResult[TMessage] {
	row, err := MessageToRow(message)
	if err != nil {
		return databaseIndexErrorResult[TMessage](err, nil)
	}

	statement := database.db.Prepare(
		`
        INSERT INTO messages (id, conversation_id, msg_id, type, content, position, status, hidden, created_at)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
      `,
	)
	if statement == nil {
		return databaseIndexErrorResult[TMessage](fmt.Errorf("prepare returned nil for insertMessage"), nil)
	}

	hidden := 0
	if row.Hidden != nil {
		hidden = *row.Hidden
	}

	if _, err := statement.Run(
		row.ID,
		row.ConversationID,
		row.MsgID,
		row.Type,
		row.Content,
		row.Position,
		row.Status,
		hidden,
		row.CreatedAt,
	); err != nil {
		return databaseIndexErrorResult[TMessage](err, nil)
	}

	return databaseIndexSuccessResult(message)
}

func (database *AionUIDatabase) GetConversationMessages(
	conversationID string,
	page int,
	pageSize int,
	order string,
) IPaginatedResult[TMessage] {
	if pageSize <= 0 {
		pageSize = 100
	}
	if page < 0 {
		page = 0
	}
	if order == "" {
		order = "ASC"
	}

	countStatement := database.db.Prepare("SELECT COUNT(*) as count FROM messages WHERE conversation_id = ?")
	if countStatement == nil {
		return databaseIndexMessagePageResult(nil, 0, page, pageSize)
	}

	countValue, err := countStatement.Get(conversationID)
	if err != nil {
		log.Printf("[Database] Get messages count error: %v", err)
		return databaseIndexMessagePageResult(nil, 0, page, pageSize)
	}

	countRow, _, err := databaseIndexDecodeStruct[databaseIndexCountRow](countValue)
	if err != nil {
		log.Printf("[Database] Get messages decode count error: %v", err)
		return databaseIndexMessagePageResult(nil, 0, page, pageSize)
	}

	rowsStatement := database.db.Prepare(
		fmt.Sprintf(
			`
            SELECT *
            FROM messages
            WHERE conversation_id = ?
            ORDER BY created_at %s LIMIT ?
            OFFSET ?
          `,
			order,
		),
	)
	if rowsStatement == nil {
		return databaseIndexMessagePageResult(nil, 0, page, pageSize)
	}

	rowsValue, err := rowsStatement.All(conversationID, pageSize, page*pageSize)
	if err != nil {
		log.Printf("[Database] Get messages error: %v", err)
		return databaseIndexMessagePageResult(nil, 0, page, pageSize)
	}

	rows, err := databaseIndexDecodeSlice[IMessageRow](rowsValue)
	if err != nil {
		log.Printf("[Database] Get messages decode rows error: %v", err)
		return databaseIndexMessagePageResult(nil, 0, page, pageSize)
	}

	data := make([]TMessage, 0, len(rows))
	for _, row := range rows {
		message, convertErr := RowToMessage(row)
		if convertErr != nil {
			log.Printf("[Database] Skipping message row %s: %v", row.ID, convertErr)
			continue
		}
		data = append(data, message)
	}

	return databaseIndexMessagePageResult(data, countRow.Count, page, pageSize)
}

func (database *AionUIDatabase) SearchConversationMessages(
	keyword string,
	userID *string,
	page int,
	pageSize int,
) IMessageSearchResponse {
	trimmedKeyword := strings.TrimSpace(keyword)
	if trimmedKeyword == "" {
		return IMessageSearchResponse{
			Items:    []IMessageSearchItem{},
			Total:    0,
			Page:     page,
			PageSize: pageSize,
			HasMore:  false,
		}
	}

	finalUserID := database.defaultUserID
	if userID != nil && *userID != "" {
		finalUserID = *userID
	}
	if page < 0 {
		page = 0
	}
	if pageSize <= 0 {
		pageSize = 20
	}

	escapedKeyword := databaseIndexEscapeLikePattern(trimmedKeyword)
	likePattern := "%" + escapedKeyword + "%"

	countStatement := database.db.Prepare(
		`
            SELECT COUNT(*) as count
            FROM messages m
            INNER JOIN conversations c ON c.id = m.conversation_id
            WHERE c.user_id = ?
              AND m.content LIKE ? ESCAPE '\'
          `,
	)
	if countStatement == nil {
		return IMessageSearchResponse{Items: []IMessageSearchItem{}, Total: 0, Page: page, PageSize: pageSize, HasMore: false}
	}

	countValue, err := countStatement.Get(finalUserID, likePattern)
	if err != nil {
		log.Printf("[Database] Search messages count error: %v", err)
		return IMessageSearchResponse{Items: []IMessageSearchItem{}, Total: 0, Page: page, PageSize: pageSize, HasMore: false}
	}

	countRow, _, err := databaseIndexDecodeStruct[databaseIndexCountRow](countValue)
	if err != nil {
		log.Printf("[Database] Search messages decode count error: %v", err)
		return IMessageSearchResponse{Items: []IMessageSearchItem{}, Total: 0, Page: page, PageSize: pageSize, HasMore: false}
	}

	rowsStatement := database.db.Prepare(
		`
            SELECT
              c.id,
              c.user_id,
              c.name,
              c.type,
              c.extra,
              c.model,
              c.status,
              c.source,
              c.channel_chat_id,
              c.created_at,
              c.updated_at,
              m.id as message_id,
              m.type as message_type,
              m.content as message_content,
              m.created_at as message_created_at
            FROM messages m
            INNER JOIN conversations c ON c.id = m.conversation_id
            WHERE c.user_id = ?
              AND m.content LIKE ? ESCAPE '\'
            ORDER BY m.created_at DESC
            LIMIT ? OFFSET ?
          `,
	)
	if rowsStatement == nil {
		return IMessageSearchResponse{Items: []IMessageSearchItem{}, Total: 0, Page: page, PageSize: pageSize, HasMore: false}
	}

	rowsValue, err := rowsStatement.All(finalUserID, likePattern, pageSize, page*pageSize)
	if err != nil {
		log.Printf("[Database] Search messages error: %v", err)
		return IMessageSearchResponse{Items: []IMessageSearchItem{}, Total: 0, Page: page, PageSize: pageSize, HasMore: false}
	}

	rows, err := databaseIndexDecodeSlice[databaseIndexConversationMessageSearchRow](rowsValue)
	if err != nil {
		log.Printf("[Database] Search messages decode rows error: %v", err)
		return IMessageSearchResponse{Items: []IMessageSearchItem{}, Total: 0, Page: page, PageSize: pageSize, HasMore: false}
	}

	items := make([]IMessageSearchItem, 0, len(rows))
	for _, row := range rows {
		conversation, convertErr := RowToConversation(row.IConversationRow)
		if convertErr != nil {
			log.Printf("[Database] Search messages skipping conversation %s: %v", row.ID, convertErr)
			continue
		}

		items = append(items, IMessageSearchItem{
			Conversation:     conversation,
			MessageID:        row.MessageID,
			MessageType:      row.MessageType,
			MessageCreatedAt: row.MessageCreatedAt,
			PreviewText:      databaseIndexExtractSearchPreviewText(row.MessageContent),
		})
	}

	return IMessageSearchResponse{
		Items:    items,
		Total:    countRow.Count,
		Page:     page,
		PageSize: pageSize,
		HasMore:  (page+1)*pageSize < countRow.Count,
	}
}

func (database *AionUIDatabase) UpdateMessage(messageID string, message TMessage) IQueryResult[bool] {
	row, err := MessageToRow(message)
	if err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	statement := database.db.Prepare(
		`
        UPDATE messages
        SET type     = ?,
            content  = ?,
            position = ?,
            status   = ?
        WHERE id = ?
      `,
	)
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for updateMessage"), nil)
	}

	result, err := statement.Run(row.Type, row.Content, row.Position, row.Status, messageID)
	if err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	return databaseIndexSuccessResult(result.Changes > 0)
}

func (database *AionUIDatabase) DeleteMessage(messageID string) IQueryResult[bool] {
	statement := database.db.Prepare("DELETE FROM messages WHERE id = ?")
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for deleteMessage"), nil)
	}

	result, err := statement.Run(messageID)
	if err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	return databaseIndexSuccessResult(result.Changes > 0)
}

func (database *AionUIDatabase) DeleteConversationMessages(conversationID string) IQueryResult[int] {
	statement := database.db.Prepare("DELETE FROM messages WHERE conversation_id = ?")
	if statement == nil {
		return databaseIndexErrorResult[int](fmt.Errorf("prepare returned nil for deleteConversationMessages"), nil)
	}

	result, err := statement.Run(conversationID)
	if err != nil {
		return databaseIndexErrorResult[int](err, nil)
	}

	return databaseIndexSuccessResult(result.Changes)
}

func (database *AionUIDatabase) GetMessageByMsgID(
	conversationID string,
	msgID string,
	messageType TMessageType,
) IQueryResult[TMessage] {
	statement := database.db.Prepare(
		`
        SELECT *
        FROM messages
        WHERE conversation_id = ?
          AND msg_id = ?
          AND type = ?
        ORDER BY created_at DESC LIMIT 1
      `,
	)
	if statement == nil {
		return databaseIndexErrorResult[TMessage](fmt.Errorf("prepare returned nil for getMessageByMsgID"), nil)
	}

	rowValue, err := statement.Get(conversationID, msgID, messageType)
	if err != nil {
		return databaseIndexErrorResult[TMessage](err, nil)
	}

	row, ok, err := databaseIndexDecodeStruct[IMessageRow](rowValue)
	if err != nil {
		return databaseIndexErrorResult[TMessage](err, nil)
	}
	if !ok {
		return IQueryResult[TMessage]{Success: true}
	}

	message, err := RowToMessage(row)
	if err != nil {
		return databaseIndexErrorResult[TMessage](err, nil)
	}

	return databaseIndexSuccessResult(message)
}

func (database *AionUIDatabase) GetChannelPlugins() IQueryResult[[]channels.ChannelPluginConfig] {
	statement := database.db.Prepare("SELECT * FROM assistant_plugins ORDER BY created_at ASC")
	if statement == nil {
		return databaseIndexErrorResult[[]channels.ChannelPluginConfig](
			fmt.Errorf("prepare returned nil for getChannelPlugins"),
			ptr([]channels.ChannelPluginConfig{}),
		)
	}

	rowsValue, err := statement.All()
	if err != nil {
		return databaseIndexErrorResult[[]channels.ChannelPluginConfig](err, ptr([]channels.ChannelPluginConfig{}))
	}

	rows, err := databaseIndexDecodeSlice[databaseIndexAssistantPluginRow](rowsValue)
	if err != nil {
		return databaseIndexErrorResult[[]channels.ChannelPluginConfig](err, ptr([]channels.ChannelPluginConfig{}))
	}

	plugins := make([]channels.ChannelPluginConfig, 0, len(rows))
	for _, row := range rows {
		plugin, convertErr := databaseIndexChannelPluginFromRow(row)
		if convertErr != nil {
			return databaseIndexErrorResult[[]channels.ChannelPluginConfig](convertErr, ptr([]channels.ChannelPluginConfig{}))
		}
		plugins = append(plugins, plugin)
	}

	return databaseIndexSuccessResult(databaseIndexSliceOrEmpty(plugins))
}

func (database *AionUIDatabase) GetChannelPlugin(pluginID string) IQueryResult[channels.ChannelPluginConfig] {
	statement := database.db.Prepare("SELECT * FROM assistant_plugins WHERE id = ?")
	if statement == nil {
		return databaseIndexErrorResult[channels.ChannelPluginConfig](
			fmt.Errorf("prepare returned nil for getChannelPlugin"),
			nil,
		)
	}

	rowValue, err := statement.Get(pluginID)
	if err != nil {
		return databaseIndexErrorResult[channels.ChannelPluginConfig](err, nil)
	}

	row, ok, err := databaseIndexDecodeStruct[databaseIndexAssistantPluginRow](rowValue)
	if err != nil {
		return databaseIndexErrorResult[channels.ChannelPluginConfig](err, nil)
	}
	if !ok {
		return IQueryResult[channels.ChannelPluginConfig]{Success: true}
	}

	plugin, err := databaseIndexChannelPluginFromRow(row)
	if err != nil {
		return databaseIndexErrorResult[channels.ChannelPluginConfig](err, nil)
	}

	return databaseIndexSuccessResult(plugin)
}

func (database *AionUIDatabase) UpsertChannelPlugin(plugin channels.ChannelPluginConfig) IQueryResult[bool] {
	now := time.Now().UnixMilli()
	statement := database.db.Prepare(
		`
        INSERT INTO assistant_plugins (id, type, name, enabled, config, status, last_connected, created_at, updated_at)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
        ON CONFLICT(id) DO UPDATE SET
          type = excluded.type,
          name = excluded.name,
          enabled = excluded.enabled,
          config = excluded.config,
          status = excluded.status,
          last_connected = excluded.last_connected,
          updated_at = excluded.updated_at
      `,
	)
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for upsertChannelPlugin"), nil)
	}

	storedConfig := databaseIndexStoredChannelPluginConfig{
		Credentials: channelutils.EncryptCredentials(plugin.Credentials),
		Config:      databaseIndexClonePluginConfigOptions(plugin.Config),
	}
	encodedConfig, err := json.Marshal(storedConfig)
	if err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	createdAt := plugin.CreatedAt
	if createdAt == 0 {
		createdAt = now
	}

	var lastConnected any
	if plugin.LastConnected != nil {
		lastConnected = *plugin.LastConnected
	}

	if _, err := statement.Run(
		plugin.ID,
		plugin.Type,
		plugin.Name,
		databaseIndexBoolToInt(plugin.Enabled),
		string(encodedConfig),
		plugin.Status,
		lastConnected,
		createdAt,
		now,
	); err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	return databaseIndexSuccessResult(true)
}

func (database *AionUIDatabase) UpdateChannelPluginStatus(
	pluginID string,
	status channels.PluginStatus,
	lastConnected *int64,
) IQueryResult[bool] {
	statement := database.db.Prepare(
		"UPDATE assistant_plugins SET status = ?, last_connected = COALESCE(?, last_connected), updated_at = ? WHERE id = ?",
	)
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for updateChannelPluginStatus"), nil)
	}

	now := time.Now().UnixMilli()
	var lastConnectedValue any
	if lastConnected != nil {
		lastConnectedValue = *lastConnected
	}

	if _, err := statement.Run(status, lastConnectedValue, now, pluginID); err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	return databaseIndexSuccessResult(true)
}

func (database *AionUIDatabase) DeleteChannelPlugin(pluginID string) IQueryResult[bool] {
	statement := database.db.Prepare("DELETE FROM assistant_plugins WHERE id = ?")
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for deleteChannelPlugin"), nil)
	}

	result, err := statement.Run(pluginID)
	if err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	return databaseIndexSuccessResult(result.Changes > 0)
}

func (database *AionUIDatabase) GetChannelUsers() IQueryResult[[]channels.ChannelUser] {
	statement := database.db.Prepare("SELECT * FROM assistant_users ORDER BY authorized_at DESC")
	if statement == nil {
		return databaseIndexErrorResult[[]channels.ChannelUser](
			fmt.Errorf("prepare returned nil for getChannelUsers"),
			ptr([]channels.ChannelUser{}),
		)
	}

	rowsValue, err := statement.All()
	if err != nil {
		return databaseIndexErrorResult[[]channels.ChannelUser](err, ptr([]channels.ChannelUser{}))
	}

	rows, err := databaseIndexDecodeSlice[channels.ChannelUserRow](rowsValue)
	if err != nil {
		return databaseIndexErrorResult[[]channels.ChannelUser](err, ptr([]channels.ChannelUser{}))
	}

	users := make([]channels.ChannelUser, 0, len(rows))
	for _, row := range rows {
		users = append(users, channels.RowToChannelUser(row))
	}

	return databaseIndexSuccessResult(databaseIndexSliceOrEmpty(users))
}

func (database *AionUIDatabase) GetChannelUserByPlatform(
	platformUserID string,
	platformType channels.PluginType,
) IQueryResult[channels.ChannelUser] {
	statement := database.db.Prepare(
		"SELECT * FROM assistant_users WHERE platform_user_id = ? AND platform_type = ?",
	)
	if statement == nil {
		return databaseIndexErrorResult[channels.ChannelUser](
			fmt.Errorf("prepare returned nil for getChannelUserByPlatform"),
			nil,
		)
	}

	rowValue, err := statement.Get(platformUserID, platformType)
	if err != nil {
		return databaseIndexErrorResult[channels.ChannelUser](err, nil)
	}

	row, ok, err := databaseIndexDecodeStruct[channels.ChannelUserRow](rowValue)
	if err != nil {
		return databaseIndexErrorResult[channels.ChannelUser](err, nil)
	}
	if !ok {
		return IQueryResult[channels.ChannelUser]{Success: true}
	}

	return databaseIndexSuccessResult(channels.RowToChannelUser(row))
}

func (database *AionUIDatabase) CreateChannelUser(user channels.ChannelUser) IQueryResult[channels.ChannelUser] {
	statement := database.db.Prepare(
		`
        INSERT INTO assistant_users (id, platform_user_id, platform_type, display_name, authorized_at, last_active, session_id)
        VALUES (?, ?, ?, ?, ?, ?, ?)
      `,
	)
	if statement == nil {
		return databaseIndexErrorResult[channels.ChannelUser](fmt.Errorf("prepare returned nil for createChannelUser"), nil)
	}

	row := channels.ChannelUserToRow(user)
	if _, err := statement.Run(
		row.ID,
		row.PlatformUserID,
		row.PlatformType,
		row.DisplayName,
		row.AuthorizedAt,
		row.LastActive,
		row.SessionID,
	); err != nil {
		return databaseIndexErrorResult[channels.ChannelUser](err, nil)
	}

	return databaseIndexSuccessResult(user)
}

func (database *AionUIDatabase) UpdateChannelUserActivity(userID string) IQueryResult[bool] {
	statement := database.db.Prepare("UPDATE assistant_users SET last_active = ? WHERE id = ?")
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for updateChannelUserActivity"), nil)
	}

	now := time.Now().UnixMilli()
	if _, err := statement.Run(now, userID); err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	return databaseIndexSuccessResult(true)
}

func (database *AionUIDatabase) DeleteChannelUser(userID string) IQueryResult[bool] {
	statement := database.db.Prepare("DELETE FROM assistant_users WHERE id = ?")
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for deleteChannelUser"), nil)
	}

	result, err := statement.Run(userID)
	if err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	return databaseIndexSuccessResult(result.Changes > 0)
}

func (database *AionUIDatabase) GetChannelSessions() IQueryResult[[]channels.ChannelSession] {
	statement := database.db.Prepare("SELECT * FROM assistant_sessions ORDER BY last_activity DESC")
	if statement == nil {
		return databaseIndexErrorResult[[]channels.ChannelSession](
			fmt.Errorf("prepare returned nil for getChannelSessions"),
			ptr([]channels.ChannelSession{}),
		)
	}

	rowsValue, err := statement.All()
	if err != nil {
		return databaseIndexErrorResult[[]channels.ChannelSession](err, ptr([]channels.ChannelSession{}))
	}

	rows, err := databaseIndexDecodeSlice[channels.ChannelSessionRow](rowsValue)
	if err != nil {
		return databaseIndexErrorResult[[]channels.ChannelSession](err, ptr([]channels.ChannelSession{}))
	}

	sessions := make([]channels.ChannelSession, 0, len(rows))
	for _, row := range rows {
		sessions = append(sessions, channels.RowToChannelSession(row))
	}

	return databaseIndexSuccessResult(databaseIndexSliceOrEmpty(sessions))
}

func (database *AionUIDatabase) GetChannelSessionByUser(userID string) IQueryResult[channels.ChannelSession] {
	statement := database.db.Prepare("SELECT * FROM assistant_sessions WHERE user_id = ?")
	if statement == nil {
		return databaseIndexErrorResult[channels.ChannelSession](
			fmt.Errorf("prepare returned nil for getChannelSessionByUser"),
			nil,
		)
	}

	rowValue, err := statement.Get(userID)
	if err != nil {
		return databaseIndexErrorResult[channels.ChannelSession](err, nil)
	}

	row, ok, err := databaseIndexDecodeStruct[channels.ChannelSessionRow](rowValue)
	if err != nil {
		return databaseIndexErrorResult[channels.ChannelSession](err, nil)
	}
	if !ok {
		return IQueryResult[channels.ChannelSession]{Success: true}
	}

	return databaseIndexSuccessResult(channels.RowToChannelSession(row))
}

func (database *AionUIDatabase) UpsertChannelSession(session channels.ChannelSession) IQueryResult[bool] {
	statement := database.db.Prepare(
		`
        INSERT INTO assistant_sessions (id, user_id, agent_type, conversation_id, workspace, chat_id, created_at, last_activity)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?)
        ON CONFLICT(id) DO UPDATE SET
          agent_type = excluded.agent_type,
          conversation_id = excluded.conversation_id,
          workspace = excluded.workspace,
          chat_id = excluded.chat_id,
          last_activity = excluded.last_activity
      `,
	)
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for upsertChannelSession"), nil)
	}

	now := time.Now().UnixMilli()
	row := channels.ChannelSessionToRow(session)
	createdAt := row.CreatedAt
	if createdAt == 0 {
		createdAt = now
	}
	lastActivity := row.LastActivity
	if lastActivity == 0 {
		lastActivity = now
	}

	if _, err := statement.Run(
		row.ID,
		row.UserID,
		row.AgentType,
		row.ConversationID,
		row.Workspace,
		row.ChatID,
		createdAt,
		lastActivity,
	); err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	return databaseIndexSuccessResult(true)
}

func (database *AionUIDatabase) DeleteChannelSession(sessionID string) IQueryResult[bool] {
	statement := database.db.Prepare("DELETE FROM assistant_sessions WHERE id = ?")
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for deleteChannelSession"), nil)
	}

	result, err := statement.Run(sessionID)
	if err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	return databaseIndexSuccessResult(result.Changes > 0)
}

func (database *AionUIDatabase) GetPendingPairingRequests() IQueryResult[[]channels.ChannelPairingRequest] {
	statement := database.db.Prepare(
		"SELECT * FROM assistant_pairing_codes WHERE status = 'pending' AND expires_at > ? ORDER BY requested_at DESC",
	)
	if statement == nil {
		return databaseIndexErrorResult[[]channels.ChannelPairingRequest](
			fmt.Errorf("prepare returned nil for getPendingPairingRequests"),
			ptr([]channels.ChannelPairingRequest{}),
		)
	}

	now := time.Now().UnixMilli()
	rowsValue, err := statement.All(now)
	if err != nil {
		return databaseIndexErrorResult[[]channels.ChannelPairingRequest](err, ptr([]channels.ChannelPairingRequest{}))
	}

	rows, err := databaseIndexDecodeSlice[channels.ChannelPairingCodeRow](rowsValue)
	if err != nil {
		return databaseIndexErrorResult[[]channels.ChannelPairingRequest](err, ptr([]channels.ChannelPairingRequest{}))
	}

	requests := make([]channels.ChannelPairingRequest, 0, len(rows))
	for _, row := range rows {
		requests = append(requests, channels.RowToPairingRequest(row))
	}

	return databaseIndexSuccessResult(databaseIndexSliceOrEmpty(requests))
}

func (database *AionUIDatabase) GetPairingRequestByCode(code string) IQueryResult[channels.ChannelPairingRequest] {
	statement := database.db.Prepare("SELECT * FROM assistant_pairing_codes WHERE code = ?")
	if statement == nil {
		return databaseIndexErrorResult[channels.ChannelPairingRequest](
			fmt.Errorf("prepare returned nil for getPairingRequestByCode"),
			nil,
		)
	}

	rowValue, err := statement.Get(code)
	if err != nil {
		return databaseIndexErrorResult[channels.ChannelPairingRequest](err, nil)
	}

	row, ok, err := databaseIndexDecodeStruct[channels.ChannelPairingCodeRow](rowValue)
	if err != nil {
		return databaseIndexErrorResult[channels.ChannelPairingRequest](err, nil)
	}
	if !ok {
		return IQueryResult[channels.ChannelPairingRequest]{Success: true}
	}

	return databaseIndexSuccessResult(channels.RowToPairingRequest(row))
}

func (database *AionUIDatabase) CreatePairingRequest(
	request channels.ChannelPairingRequest,
) IQueryResult[channels.ChannelPairingRequest] {
	statement := database.db.Prepare(
		`
        INSERT INTO assistant_pairing_codes (code, platform_user_id, platform_type, display_name, requested_at, expires_at, status)
        VALUES (?, ?, ?, ?, ?, ?, ?)
      `,
	)
	if statement == nil {
		return databaseIndexErrorResult[channels.ChannelPairingRequest](
			fmt.Errorf("prepare returned nil for createPairingRequest"),
			nil,
		)
	}

	row := channels.PairingRequestToRow(request)
	if _, err := statement.Run(
		row.Code,
		row.PlatformUserID,
		row.PlatformType,
		row.DisplayName,
		row.RequestedAt,
		row.ExpiresAt,
		row.Status,
	); err != nil {
		return databaseIndexErrorResult[channels.ChannelPairingRequest](err, nil)
	}

	return databaseIndexSuccessResult(request)
}

func (database *AionUIDatabase) UpdatePairingRequestStatus(
	code string,
	status channels.PairingStatus,
) IQueryResult[bool] {
	statement := database.db.Prepare("UPDATE assistant_pairing_codes SET status = ? WHERE code = ?")
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for updatePairingRequestStatus"), nil)
	}

	result, err := statement.Run(status, code)
	if err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	return databaseIndexSuccessResult(result.Changes > 0)
}

func (database *AionUIDatabase) CleanupExpiredPairingRequests() IQueryResult[int] {
	statement := database.db.Prepare(
		"DELETE FROM assistant_pairing_codes WHERE expires_at < ? OR status != 'pending'",
	)
	if statement == nil {
		return databaseIndexErrorResult[int](fmt.Errorf("prepare returned nil for cleanupExpiredPairingRequests"), ptr(0))
	}

	now := time.Now().UnixMilli()
	result, err := statement.Run(now)
	if err != nil {
		return databaseIndexErrorResult[int](err, ptr(0))
	}

	return databaseIndexSuccessResult(result.Changes)
}

func (database *AionUIDatabase) GetRemoteAgents() []RemoteAgentConfig {
	statement := database.db.Prepare("SELECT * FROM remote_agents ORDER BY created_at DESC")
	if statement == nil {
		return []RemoteAgentConfig{}
	}

	rowsValue, err := statement.All()
	if err != nil {
		log.Printf("[Database] getRemoteAgents error: %v", err)
		return []RemoteAgentConfig{}
	}

	rows, err := databaseIndexDecodeSlice[databaseIndexRemoteAgentRow](rowsValue)
	if err != nil {
		log.Printf("[Database] getRemoteAgents decode error: %v", err)
		return []RemoteAgentConfig{}
	}

	result := make([]RemoteAgentConfig, 0, len(rows))
	for _, row := range rows {
		result = append(result, databaseIndexRemoteAgentFromRow(row))
	}
	return result
}

func (database *AionUIDatabase) GetRemoteAgent(id string) *RemoteAgentConfig {
	statement := database.db.Prepare("SELECT * FROM remote_agents WHERE id = ?")
	if statement == nil {
		return nil
	}

	rowValue, err := statement.Get(id)
	if err != nil {
		log.Printf("[Database] getRemoteAgent error: %v", err)
		return nil
	}

	row, ok, err := databaseIndexDecodeStruct[databaseIndexRemoteAgentRow](rowValue)
	if err != nil {
		log.Printf("[Database] getRemoteAgent decode error: %v", err)
		return nil
	}
	if !ok {
		return nil
	}

	config := databaseIndexRemoteAgentFromRow(row)
	return &config
}

func (database *AionUIDatabase) CreateRemoteAgent(config RemoteAgentConfig) IQueryResult[RemoteAgentConfig] {
	statement := database.db.Prepare(
		`INSERT INTO remote_agents (id, name, protocol, url, auth_type, auth_token, allow_insecure, avatar, description, device_id, device_public_key, device_private_key, device_token, status, last_connected_at, created_at, updated_at)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	)
	if statement == nil {
		return databaseIndexErrorResult[RemoteAgentConfig](fmt.Errorf("prepare returned nil for createRemoteAgent"), nil)
	}

	var (
		authToken        any
		avatar           any
		description      any
		deviceID         any
		devicePublicKey  any
		devicePrivateKey any
		deviceToken      any
		lastConnectedAt  any
	)

	if config.AuthToken != nil {
		authToken = channelutils.EncryptString(*config.AuthToken)
	}
	if config.Avatar != nil {
		avatar = *config.Avatar
	}
	if config.Description != nil {
		description = *config.Description
	}
	if config.DeviceID != nil {
		deviceID = *config.DeviceID
	}
	if config.DevicePublicKey != nil {
		devicePublicKey = channelutils.EncryptString(*config.DevicePublicKey)
	}
	if config.DevicePrivateKey != nil {
		devicePrivateKey = channelutils.EncryptString(*config.DevicePrivateKey)
	}
	if config.DeviceToken != nil {
		deviceToken = channelutils.EncryptString(*config.DeviceToken)
	}
	if config.LastConnectedAt != nil {
		lastConnectedAt = *config.LastConnectedAt
	}

	status := config.Status
	if status == "" {
		status = remoteAgentStatusUnknown
	}

	if _, err := statement.Run(
		config.ID,
		config.Name,
		config.Protocol,
		config.URL,
		config.AuthType,
		authToken,
		databaseIndexBoolToInt(config.AllowInsecure),
		avatar,
		description,
		deviceID,
		devicePublicKey,
		devicePrivateKey,
		deviceToken,
		status,
		lastConnectedAt,
		config.CreatedAt,
		config.UpdatedAt,
	); err != nil {
		return databaseIndexErrorResult[RemoteAgentConfig](err, nil)
	}

	return databaseIndexSuccessResult(config)
}

func (database *AionUIDatabase) UpdateRemoteAgent(id string, updates map[string]any) IQueryResult[bool] {
	encryptedFields := map[string]struct{}{
		"auth_token":         {},
		"device_public_key":  {},
		"device_private_key": {},
		"device_token":       {},
	}

	keys := make([]string, 0, len(updates))
	for key := range updates {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	sets := make([]string, 0, len(keys)+1)
	values := make([]any, 0, len(keys)+2)
	for _, key := range keys {
		value := updates[key]
		sets = append(sets, key+" = ?")
		if _, encrypted := encryptedFields[key]; encrypted {
			if text, ok := value.(string); ok {
				values = append(values, channelutils.EncryptString(text))
				continue
			}
		}
		if value == nil {
			values = append(values, nil)
			continue
		}
		values = append(values, value)
	}

	sets = append(sets, "updated_at = ?")
	values = append(values, time.Now().UnixMilli(), id)

	statement := database.db.Prepare(fmt.Sprintf("UPDATE remote_agents SET %s WHERE id = ?", strings.Join(sets, ", ")))
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for updateRemoteAgent"), nil)
	}

	if _, err := statement.Run(values...); err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	return databaseIndexSuccessResult(true)
}

func (database *AionUIDatabase) DeleteRemoteAgent(id string) IQueryResult[bool] {
	statement := database.db.Prepare("DELETE FROM remote_agents WHERE id = ?")
	if statement == nil {
		return databaseIndexErrorResult[bool](fmt.Errorf("prepare returned nil for deleteRemoteAgent"), nil)
	}

	result, err := statement.Run(id)
	if err != nil {
		return databaseIndexErrorResult[bool](err, nil)
	}

	return databaseIndexSuccessResult(result.Changes > 0)
}

func (database *AionUIDatabase) Vacuum() {
	if err := database.db.Exec("VACUUM"); err != nil {
		log.Printf("[Database] Vacuum failed: %v", err)
		return
	}

	log.Printf("[Database] Vacuum completed")
}

func GetDatabase() (*AionUIDatabase, error) {
	dbInstanceMu.Lock()
	defer dbInstanceMu.Unlock()

	if dbResolved != nil {
		return dbResolved, nil
	}

	dbPath, err := resolveDbPath()
	if err != nil {
		return nil, err
	}

	instance, err := CreateAionUIDatabase(dbPath)
	if err != nil {
		return nil, err
	}

	dbResolved = instance
	return instance, nil
}

func CloseDatabase() {
	dbInstanceMu.Lock()
	defer dbInstanceMu.Unlock()

	if dbResolved != nil {
		dbResolved.Close()
		dbResolved = nil
	}
}

func resolveDbPath() (string, error) {
	dataPath, err := databaseIndexGetDataPath()
	if err != nil {
		return "", err
	}

	return filepath.Join(dataPath, "aionui.db"), nil
}

type databaseIndexDriverStatementAdapter struct {
	getFunc func(args ...any) (any, error)
	allFunc func(args ...any) (any, error)
	runFunc func(args ...any) (databaseIndexRunResult, error)
}

func (adapter databaseIndexDriverStatementAdapter) Get(args ...any) (any, error) {
	return adapter.getFunc(args...)
}

func (adapter databaseIndexDriverStatementAdapter) All(args ...any) (any, error) {
	return adapter.allFunc(args...)
}

func (adapter databaseIndexDriverStatementAdapter) Run(args ...any) (databaseIndexRunResult, error) {
	return adapter.runFunc(args...)
}

type databaseIndexDriverAdapter struct {
	prepareFunc     func(sql string) databaseIndexPreparedStatement
	execFunc        func(sql string) error
	pragmaFunc      func(sql string, options any) (any, error)
	transactionFunc func(fn func() error) func() error
	closeFunc       func() error
}

func (adapter databaseIndexDriverAdapter) Prepare(sql string) databaseIndexPreparedStatement {
	return adapter.prepareFunc(sql)
}

func (adapter databaseIndexDriverAdapter) Exec(sql string) error {
	return adapter.execFunc(sql)
}

func (adapter databaseIndexDriverAdapter) Pragma(sql string, options any) (any, error) {
	return adapter.pragmaFunc(sql, options)
}

func (adapter databaseIndexDriverAdapter) Transaction(fn func() error) func() error {
	return adapter.transactionFunc(fn)
}

func (adapter databaseIndexDriverAdapter) Close() error {
	return adapter.closeFunc()
}

func databaseIndexCreateDriver(dbPath string) (databaseIndexDriver, error) {
	rawDriver, err := drivers.CreateDriver(dbPath)
	if err != nil {
		message := strings.TrimSpace(err.Error())
		message = strings.TrimPrefix(message, "TODO(refactor-go): ")
		return nil, fmt.Errorf("sqlite driver initialization failed: %s", message)
	}

	switch typed := rawDriver.(type) {
	case drivers.ISqliteDriver:
		return databaseIndexWrapSharedDriver(typed), nil
	case *drivers.BetterSqlite3Driver:
		return databaseIndexWrapBetterDriver(typed), nil
	case *drivers.BunSqliteDriver:
		return databaseIndexWrapBunDriver(typed), nil
	default:
		return nil, fmt.Errorf("unsupported sqlite driver type %T", rawDriver)
	}
}

func databaseIndexWrapSharedDriver(driver drivers.ISqliteDriver) databaseIndexDriver {
	return databaseIndexDriverAdapter{
		prepareFunc: func(sql string) databaseIndexPreparedStatement {
			statement := driver.Prepare(sql)
			return databaseIndexDriverStatementAdapter{
				getFunc: statement.Get,
				allFunc: func(args ...any) (any, error) {
					return statement.All(args...)
				},
				runFunc: func(args ...any) (databaseIndexRunResult, error) {
					result, err := statement.Run(args...)
					return databaseIndexRunResult{Changes: result.Changes}, err
				},
			}
		},
		execFunc: driver.Exec,
		pragmaFunc: func(sql string, options any) (any, error) {
			var pragmaOptions *drivers.PragmaOptions
			if typed, ok := options.(*schemaPragmaOptions); ok && typed != nil {
				pragmaOptions = &drivers.PragmaOptions{Simple: typed.Simple}
			}
			if typed, ok := options.(*migrationPragmaOptions); ok && typed != nil {
				pragmaOptions = &drivers.PragmaOptions{Simple: typed.Simple}
			}
			return driver.Pragma(sql, pragmaOptions)
		},
		transactionFunc: func(fn func() error) func() error {
			transaction := driver.Transaction(func(args ...any) (any, error) {
				_ = args
				return nil, fn()
			})
			return func() error {
				_, err := transaction()
				return err
			}
		},
		closeFunc: driver.Close,
	}
}

func databaseIndexWrapBetterDriver(driver *drivers.BetterSqlite3Driver) databaseIndexDriver {
	return databaseIndexDriverAdapter{
		prepareFunc: func(sql string) databaseIndexPreparedStatement {
			statement := driver.Prepare(sql)
			return databaseIndexDriverStatementAdapter{
				getFunc: statement.Get,
				allFunc: func(args ...any) (any, error) {
					return statement.All(args...)
				},
				runFunc: func(args ...any) (databaseIndexRunResult, error) {
					result, err := statement.Run(args...)
					return databaseIndexRunResult{Changes: result.Changes}, err
				},
			}
		},
		execFunc: driver.Exec,
		pragmaFunc: func(sql string, options any) (any, error) {
			var pragmaOptions *drivers.BetterSqlite3PragmaOptions
			if typed, ok := options.(*schemaPragmaOptions); ok && typed != nil {
				pragmaOptions = &drivers.BetterSqlite3PragmaOptions{Simple: typed.Simple}
			}
			if typed, ok := options.(*migrationPragmaOptions); ok && typed != nil {
				pragmaOptions = &drivers.BetterSqlite3PragmaOptions{Simple: typed.Simple}
			}
			return driver.Pragma(sql, pragmaOptions)
		},
		transactionFunc: func(fn func() error) func() error {
			transaction := driver.Transaction(func(args ...any) (any, error) {
				_ = args
				return nil, fn()
			})
			return func() error {
				_, err := transaction()
				return err
			}
		},
		closeFunc: driver.Close,
	}
}

func databaseIndexWrapBunDriver(driver *drivers.BunSqliteDriver) databaseIndexDriver {
	return databaseIndexDriverAdapter{
		prepareFunc: func(sql string) databaseIndexPreparedStatement {
			statement := driver.Prepare(sql)
			return databaseIndexDriverStatementAdapter{
				getFunc: statement.Get,
				allFunc: func(args ...any) (any, error) {
					return statement.All(args...)
				},
				runFunc: func(args ...any) (databaseIndexRunResult, error) {
					result, err := statement.Run(args...)
					return databaseIndexRunResult{Changes: result.Changes}, err
				},
			}
		},
		execFunc: driver.Exec,
		pragmaFunc: func(sql string, options any) (any, error) {
			var pragmaOptions *drivers.BunSqlitePragmaOptions
			if typed, ok := options.(*schemaPragmaOptions); ok && typed != nil {
				pragmaOptions = &drivers.BunSqlitePragmaOptions{Simple: typed.Simple}
			}
			if typed, ok := options.(*migrationPragmaOptions); ok && typed != nil {
				pragmaOptions = &drivers.BunSqlitePragmaOptions{Simple: typed.Simple}
			}
			return driver.Pragma(sql, pragmaOptions)
		},
		transactionFunc: func(fn func() error) func() error {
			transaction := driver.Transaction(func(args ...any) (any, error) {
				_ = args
				return nil, fn()
			})
			return func() error {
				_, err := transaction()
				return err
			}
		},
		closeFunc: driver.Close,
	}
}

func databaseIndexEnsureCliSafePath(targetPath string, symlinkName string) string {
	paths := platform.GetPlatformServices().Paths
	if !paths.NeedsCliSafeSymlinks() {
		return targetPath
	}

	homePath := paths.GetHomeDir()
	if strings.TrimSpace(homePath) == "" {
		return targetPath
	}

	symlinkPath := filepath.Join(homePath, symlinkName)

	if stats, err := os.Lstat(symlinkPath); err == nil {
		switch {
		case stats.Mode()&os.ModeSymlink != 0:
			target, readErr := os.Readlink(symlinkPath)
			if readErr == nil && target == targetPath {
				if _, statErr := os.Stat(targetPath); statErr != nil {
					_ = os.MkdirAll(targetPath, 0o755)
				}
				return symlinkPath
			}
			if removeErr := os.Remove(symlinkPath); removeErr != nil {
				return targetPath
			}
		case stats.IsDir():
			return targetPath
		default:
			if removeErr := os.Remove(symlinkPath); removeErr != nil {
				return targetPath
			}
		}
	}

	if err := os.MkdirAll(targetPath, 0o755); err != nil {
		return targetPath
	}

	if err := os.Symlink(targetPath, symlinkPath); err != nil {
		return targetPath
	}

	return symlinkPath
}

func databaseIndexGetDataPath() (string, error) {
	rootPath := platform.GetPlatformServices().Paths.GetDataDir()
	if strings.TrimSpace(rootPath) == "" {
		return "", fmt.Errorf("platform data directory is empty")
	}

	dataPath := filepath.Join(rootPath, "aionui")
	return databaseIndexEnsureCliSafePath(
		dataPath,
		commonconfig.GetEnvAwareName(".aionui"),
	), nil
}

func databaseIndexSuccessResult[T any](value T) IQueryResult[T] {
	return IQueryResult[T]{
		Success: true,
		Data:    ptr(value),
	}
}

func databaseIndexErrorResult[T any](err error, data *T) IQueryResult[T] {
	result := IQueryResult[T]{
		Success: false,
	}
	if err != nil {
		message := err.Error()
		result.Error = &message
	}
	if data != nil {
		result.Data = data
	}
	return result
}

func databaseIndexConversationPageResult(
	data []TChatConversation,
	total int,
	page int,
	pageSize int,
) IPaginatedResult[TChatConversation] {
	return IPaginatedResult[TChatConversation]{
		Data:     databaseIndexSliceOrEmpty(data),
		Total:    total,
		Page:     page,
		PageSize: pageSize,
		HasMore:  (page+1)*pageSize < total,
	}
}

func databaseIndexMessagePageResult(
	data []TMessage,
	total int,
	page int,
	pageSize int,
) IPaginatedResult[TMessage] {
	return IPaginatedResult[TMessage]{
		Data:     databaseIndexSliceOrEmpty(data),
		Total:    total,
		Page:     page,
		PageSize: pageSize,
		HasMore:  (page+1)*pageSize < total,
	}
}

func databaseIndexBoolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func databaseIndexSliceOrEmpty[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

func databaseIndexDecodeStruct[T any](value any) (T, bool, error) {
	var zero T
	if value == nil {
		return zero, false, nil
	}

	if typed, ok := value.(T); ok {
		return typed, true, nil
	}

	encoded, err := json.Marshal(value)
	if err != nil {
		return zero, false, err
	}
	if string(encoded) == "null" {
		return zero, false, nil
	}

	var decoded T
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return zero, false, err
	}

	return decoded, true, nil
}

func databaseIndexDecodeSlice[T any](value any) ([]T, error) {
	if value == nil {
		return []T{}, nil
	}

	if typed, ok := value.([]T); ok {
		return databaseIndexSliceOrEmpty(typed), nil
	}

	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}

	var decoded []T
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return nil, err
	}

	return databaseIndexSliceOrEmpty(decoded), nil
}

func databaseIndexChannelPluginFromRow(row databaseIndexAssistantPluginRow) (channels.ChannelPluginConfig, error) {
	stored := databaseIndexStoredChannelPluginConfig{}
	configJSON := strings.TrimSpace(row.Config)
	if configJSON != "" {
		if err := json.Unmarshal([]byte(configJSON), &stored); err != nil {
			return channels.ChannelPluginConfig{}, err
		}
	}

	status := channels.PluginStatusStopped
	if row.Status != nil && *row.Status != "" {
		status = channels.PluginStatus(*row.Status)
	}

	return channels.ChannelPluginConfig{
		ID:            row.ID,
		Type:          channels.PluginType(row.Type),
		Name:          row.Name,
		Enabled:       row.Enabled == 1,
		Credentials:   channelutils.DecryptCredentials(stored.Credentials),
		Config:        databaseIndexClonePluginConfigOptions(stored.Config),
		Status:        status,
		LastConnected: clonePtr(row.LastConnected),
		CreatedAt:     row.CreatedAt,
		UpdatedAt:     row.UpdatedAt,
	}, nil
}

func databaseIndexClonePluginConfigOptions(config *channels.PluginConfigOptions) *channels.PluginConfigOptions {
	if config == nil {
		return nil
	}

	cloned := *config
	cloned.Mode = clonePtr(config.Mode)
	cloned.WebhookURL = clonePtr(config.WebhookURL)
	cloned.RateLimit = clonePtr(config.RateLimit)
	cloned.RequireMention = clonePtr(config.RequireMention)
	if config.Extra != nil {
		cloned.Extra = make(map[string]channels.PrimitiveValue, len(config.Extra))
		for key, value := range config.Extra {
			cloned.Extra[key] = value
		}
	}
	return &cloned
}

func databaseIndexRemoteAgentFromRow(row databaseIndexRemoteAgentRow) RemoteAgentConfig {
	status := remoteAgentStatusUnknown
	if row.Status != nil && *row.Status != "" {
		status = RemoteAgentStatus(*row.Status)
	}

	return RemoteAgentConfig{
		ID:               row.ID,
		Name:             row.Name,
		Protocol:         row.Protocol,
		URL:              row.URL,
		AuthType:         row.AuthType,
		AuthToken:        databaseIndexDecryptOptionalString(row.AuthToken),
		Avatar:           clonePtr(row.Avatar),
		Description:      clonePtr(row.Description),
		DeviceID:         clonePtr(row.DeviceID),
		DevicePublicKey:  databaseIndexDecryptOptionalString(row.DevicePublicKey),
		DevicePrivateKey: databaseIndexDecryptOptionalString(row.DevicePrivateKey),
		DeviceToken:      databaseIndexDecryptOptionalString(row.DeviceToken),
		AllowInsecure:    row.AllowInsecure != nil && *row.AllowInsecure != 0,
		Status:           status,
		LastConnectedAt:  clonePtr(row.LastConnectedAt),
		CreatedAt:        row.CreatedAt,
		UpdatedAt:        row.UpdatedAt,
	}
}

func databaseIndexDecryptOptionalString(value *string) *string {
	if value == nil || *value == "" {
		return nil
	}

	decrypted := channelutils.DecryptString(*value)
	return &decrypted
}

func databaseIndexEscapeLikePattern(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(value)
}

func databaseIndexExtractSearchPreviewText(rawContent string) string {
	var parsed any
	if err := json.Unmarshal([]byte(rawContent), &parsed); err != nil {
		return strings.Join(strings.Fields(rawContent), " ")
	}

	bucket := make([]string, 0)
	databaseIndexCollectStrings(parsed, &bucket)
	previewText := strings.Join(bucket, " ")
	previewText = strings.Join(strings.Fields(previewText), " ")
	if previewText != "" {
		return previewText
	}

	return strings.Join(strings.Fields(rawContent), " ")
}

func databaseIndexCollectStrings(value any, bucket *[]string) {
	switch typed := value.(type) {
	case string:
		normalized := strings.TrimSpace(typed)
		if normalized != "" {
			*bucket = append(*bucket, normalized)
		}
	case []any:
		for _, item := range typed {
			databaseIndexCollectStrings(item, bucket)
		}
	case map[string]any:
		for _, item := range typed {
			databaseIndexCollectStrings(item, bucket)
		}
	}
}
