/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package repository

import (
	"errors"
	"sync"

	database "ditto-golang/src/process/services/database"
)

// TODO(refactor-go): Replace the temporary runtime abstractions below with the
// concrete Go mirrors of:
// - src/process/services/database/export.ts
// - src/process/services/database/types.ts
//
// This file intentionally preserves only the current repository control flow
// and direct dependency edges. The database access layer must be wired from the
// dedicated Go database files instead of being shimmed locally here.

// AuthUser mirrors the Pick<IUser, ...> exported by
// src/process/webserver/auth/repository/UserRepository.ts.
type AuthUser struct {
	ID           string  `json:"id"`
	Username     string  `json:"username"`
	PasswordHash string  `json:"password_hash"`
	JWTSecret    *string `json:"jwt_secret,omitempty"`
	CreatedAt    int64   `json:"created_at"`
	UpdatedAt    int64   `json:"updated_at"`
	LastLogin    *int64  `json:"last_login,omitempty"`
}

// databaseUserRow is a temporary mirror of src/process/services/database/types.ts IUser.
type databaseUserRow struct {
	ID           string  `json:"id"`
	Username     string  `json:"username"`
	PasswordHash string  `json:"password_hash"`
	JWTSecret    *string `json:"jwt_secret,omitempty"`
	CreatedAt    int64   `json:"created_at"`
	UpdatedAt    int64   `json:"updated_at"`
	LastLogin    *int64  `json:"last_login,omitempty"`
}

// queryResult is a temporary mirror of IQueryResult<T>.
type queryResult[T any] struct {
	Success bool    `json:"success"`
	Data    *T      `json:"data,omitempty"`
	Error   *string `json:"error,omitempty"`
}

// UserRepositoryDatabase wires the DB methods consumed by this repository.
type UserRepositoryDatabase interface {
	HasUsers() queryResult[bool]
	GetSystemUser() *databaseUserRow
	SetSystemUserCredentials(username string, passwordHash string)
	CreateUser(username string, email *string, passwordHash string) queryResult[databaseUserRow]
	GetUserByUsername(username string) queryResult[databaseUserRow]
	GetUser(userID string) queryResult[databaseUserRow]
	GetAllUsers() queryResult[[]databaseUserRow]
	GetUserCount() queryResult[int]
	UpdateUserPassword(userID string, passwordHash string) queryResult[bool]
	UpdateUserUsername(userID string, username string) queryResult[bool]
	UpdateUserLastLogin(userID string) queryResult[bool]
	UpdateUserJwtSecret(userID string, jwtSecret string) queryResult[bool]
}

// UserRepositoryRuntime wires getDatabase() for this repository.
type UserRepositoryRuntime interface {
	GetDatabase() (UserRepositoryDatabase, error)
}

var (
	userRepositoryRuntimeMu sync.RWMutex
	userRepositoryRuntime   UserRepositoryRuntime
)

// RegisterUserRepositoryRuntime wires the external database runtime used by
// this repository without implementing it locally here.
func RegisterUserRepositoryRuntime(runtime UserRepositoryRuntime) {
	userRepositoryRuntimeMu.Lock()
	userRepositoryRuntime = runtime
	userRepositoryRuntimeMu.Unlock()
}

func currentUserRepositoryRuntime() UserRepositoryRuntime {
	userRepositoryRuntimeMu.RLock()
	defer userRepositoryRuntimeMu.RUnlock()

	return userRepositoryRuntime
}

type userRepositoryNamespace struct{}

// UserRepository mirrors the exported TS repository object.
var UserRepository = userRepositoryNamespace{}

type userRepositoryDirectDatabase struct {
	database *database.AionUIDatabase
}

func (adapter userRepositoryDirectDatabase) HasUsers() queryResult[bool] {
	if adapter.database == nil {
		return queryResult[bool]{Success: false, Error: firstNonEmptyStringPtr(nil, "database unavailable")}
	}

	result := adapter.database.HasUsers()
	return queryResult[bool]{
		Success: result.Success,
		Data:    result.Data,
		Error:   result.Error,
	}
}

func (adapter userRepositoryDirectDatabase) GetSystemUser() *databaseUserRow {
	if adapter.database == nil {
		return nil
	}

	return mapDatabaseUserRow(adapter.database.GetSystemUser())
}

func (adapter userRepositoryDirectDatabase) SetSystemUserCredentials(username string, passwordHash string) {
	if adapter.database == nil {
		return
	}

	adapter.database.SetSystemUserCredentials(username, passwordHash)
}

func (adapter userRepositoryDirectDatabase) CreateUser(
	username string,
	email *string,
	passwordHash string,
) queryResult[databaseUserRow] {
	if adapter.database == nil {
		return queryResult[databaseUserRow]{Success: false, Error: firstNonEmptyStringPtr(nil, "database unavailable")}
	}

	result := adapter.database.CreateUser(username, email, passwordHash)
	return queryResult[databaseUserRow]{
		Success: result.Success,
		Data:    mapDatabaseUserRow(result.Data),
		Error:   result.Error,
	}
}

func (adapter userRepositoryDirectDatabase) GetUserByUsername(username string) queryResult[databaseUserRow] {
	if adapter.database == nil {
		return queryResult[databaseUserRow]{Success: false, Error: firstNonEmptyStringPtr(nil, "database unavailable")}
	}

	result := adapter.database.GetUserByUsername(username)
	return queryResult[databaseUserRow]{
		Success: result.Success,
		Data:    mapDatabaseUserRow(result.Data),
		Error:   result.Error,
	}
}

func (adapter userRepositoryDirectDatabase) GetUser(userID string) queryResult[databaseUserRow] {
	if adapter.database == nil {
		return queryResult[databaseUserRow]{Success: false, Error: firstNonEmptyStringPtr(nil, "database unavailable")}
	}

	result := adapter.database.GetUser(userID)
	return queryResult[databaseUserRow]{
		Success: result.Success,
		Data:    mapDatabaseUserRow(result.Data),
		Error:   result.Error,
	}
}

func (adapter userRepositoryDirectDatabase) GetAllUsers() queryResult[[]databaseUserRow] {
	if adapter.database == nil {
		return queryResult[[]databaseUserRow]{Success: false, Error: firstNonEmptyStringPtr(nil, "database unavailable")}
	}

	result := adapter.database.GetAllUsers()
	rows := make([]databaseUserRow, 0)
	if result.Data != nil {
		rows = make([]databaseUserRow, 0, len(*result.Data))
		for index := range *result.Data {
			mapped := mapDatabaseUserRow(&(*result.Data)[index])
			if mapped != nil {
				rows = append(rows, *mapped)
			}
		}
	}

	return queryResult[[]databaseUserRow]{
		Success: result.Success,
		Data:    &rows,
		Error:   result.Error,
	}
}

func (adapter userRepositoryDirectDatabase) GetUserCount() queryResult[int] {
	if adapter.database == nil {
		return queryResult[int]{Success: false, Error: firstNonEmptyStringPtr(nil, "database unavailable")}
	}

	result := adapter.database.GetUserCount()
	return queryResult[int]{
		Success: result.Success,
		Data:    result.Data,
		Error:   result.Error,
	}
}

func (adapter userRepositoryDirectDatabase) UpdateUserPassword(userID string, passwordHash string) queryResult[bool] {
	if adapter.database == nil {
		return queryResult[bool]{Success: false, Error: firstNonEmptyStringPtr(nil, "database unavailable")}
	}

	result := adapter.database.UpdateUserPassword(userID, passwordHash)
	return queryResult[bool]{
		Success: result.Success,
		Data:    result.Data,
		Error:   result.Error,
	}
}

func (adapter userRepositoryDirectDatabase) UpdateUserUsername(userID string, username string) queryResult[bool] {
	if adapter.database == nil {
		return queryResult[bool]{Success: false, Error: firstNonEmptyStringPtr(nil, "database unavailable")}
	}

	result := adapter.database.UpdateUserUsername(userID, username)
	return queryResult[bool]{
		Success: result.Success,
		Data:    result.Data,
		Error:   result.Error,
	}
}

func (adapter userRepositoryDirectDatabase) UpdateUserLastLogin(userID string) queryResult[bool] {
	if adapter.database == nil {
		return queryResult[bool]{Success: false, Error: firstNonEmptyStringPtr(nil, "database unavailable")}
	}

	result := adapter.database.UpdateUserLastLogin(userID)
	return queryResult[bool]{
		Success: result.Success,
		Data:    result.Data,
		Error:   result.Error,
	}
}

func (adapter userRepositoryDirectDatabase) UpdateUserJwtSecret(userID string, jwtSecret string) queryResult[bool] {
	if adapter.database == nil {
		return queryResult[bool]{Success: false, Error: firstNonEmptyStringPtr(nil, "database unavailable")}
	}

	result := adapter.database.UpdateUserJWTSecret(userID, jwtSecret)
	return queryResult[bool]{
		Success: result.Success,
		Data:    result.Data,
		Error:   result.Error,
	}
}

func unwrap[T any](result queryResult[T], errorMessage string) (*T, error) {
	if !result.Success || result.Data == nil {
		return nil, errors.New(firstNonEmptyString(result.Error, errorMessage))
	}

	return result.Data, nil
}

func mapUser(row *databaseUserRow) *AuthUser {
	if row == nil {
		return nil
	}

	return &AuthUser{
		ID:           row.ID,
		Username:     row.Username,
		PasswordHash: row.PasswordHash,
		JWTSecret:    row.JWTSecret,
		CreatedAt:    row.CreatedAt,
		UpdatedAt:    row.UpdatedAt,
		LastLogin:    row.LastLogin,
	}
}

func mapDatabaseUserRow(row *database.IUser) *databaseUserRow {
	if row == nil {
		return nil
	}

	return &databaseUserRow{
		ID:           row.ID,
		Username:     row.Username,
		PasswordHash: row.PasswordHash,
		JWTSecret:    row.JWTSecret,
		CreatedAt:    row.CreatedAt,
		UpdatedAt:    row.UpdatedAt,
		LastLogin:    row.LastLogin,
	}
}

func currentUserRepositoryDatabase() (UserRepositoryDatabase, error) {
	runtime := currentUserRepositoryRuntime()
	if runtime == nil {
		databaseInstance, err := database.GetDatabase()
		if err != nil {
			return nil, err
		}

		return userRepositoryDirectDatabase{database: databaseInstance}, nil
	}

	return runtime.GetDatabase()
}

func firstNonEmptyStringPtr(value *string, fallback string) *string {
	if value != nil && *value != "" {
		return value
	}

	return &fallback
}

// HasUsers mirrors UserRepository.hasUsers().
func (userRepositoryNamespace) HasUsers() (bool, error) {
	db, err := currentUserRepositoryDatabase()
	if err != nil {
		return false, err
	}

	result := db.HasUsers()
	if !result.Success {
		return false, errors.New(firstNonEmptyString(result.Error, "Failed to check users"))
	}

	if result.Data == nil {
		return false, nil
	}

	return *result.Data, nil
}

// GetSystemUser mirrors UserRepository.getSystemUser().
func (userRepositoryNamespace) GetSystemUser() (*AuthUser, error) {
	db, err := currentUserRepositoryDatabase()
	if err != nil {
		return nil, err
	}

	system := db.GetSystemUser()
	if system == nil {
		return nil, nil
	}

	return mapUser(system), nil
}

// SetSystemUserCredentials mirrors UserRepository.setSystemUserCredentials().
func (userRepositoryNamespace) SetSystemUserCredentials(username string, passwordHash string) error {
	db, err := currentUserRepositoryDatabase()
	if err != nil {
		return err
	}

	db.SetSystemUserCredentials(username, passwordHash)
	return nil
}

// CreateUser mirrors UserRepository.createUser().
func (userRepositoryNamespace) CreateUser(username string, passwordHash string) (*AuthUser, error) {
	db, err := currentUserRepositoryDatabase()
	if err != nil {
		return nil, err
	}

	result := db.CreateUser(username, nil, passwordHash)
	user, err := unwrap(result, "Failed to create user")
	if err != nil {
		return nil, err
	}

	return mapUser(user), nil
}

// FindByUsername mirrors UserRepository.findByUsername().
func (userRepositoryNamespace) FindByUsername(username string) *AuthUser {
	db, err := currentUserRepositoryDatabase()
	if err != nil {
		return nil
	}

	result := db.GetUserByUsername(username)
	if !result.Success || result.Data == nil {
		return nil
	}

	return mapUser(result.Data)
}

// FindByID mirrors UserRepository.findById().
func (userRepositoryNamespace) FindByID(id string) *AuthUser {
	db, err := currentUserRepositoryDatabase()
	if err != nil {
		return nil
	}

	result := db.GetUser(id)
	if !result.Success || result.Data == nil {
		return nil
	}

	return mapUser(result.Data)
}

// FindByID preserves the package-level call shape already used by other Go files.
func FindByID(id string) *AuthUser {
	return UserRepository.FindByID(id)
}

// ListUsers mirrors UserRepository.listUsers().
func (userRepositoryNamespace) ListUsers() ([]AuthUser, error) {
	db, err := currentUserRepositoryDatabase()
	if err != nil {
		return nil, err
	}

	result := db.GetAllUsers()
	if !result.Success || result.Data == nil {
		return []AuthUser{}, nil
	}

	users := make([]AuthUser, 0, len(*result.Data))
	for i := range *result.Data {
		mapped := mapUser(&(*result.Data)[i])
		if mapped != nil {
			users = append(users, *mapped)
		}
	}

	return users, nil
}

// CountUsers mirrors UserRepository.countUsers().
func (userRepositoryNamespace) CountUsers() (int, error) {
	db, err := currentUserRepositoryDatabase()
	if err != nil {
		return 0, err
	}

	result := db.GetUserCount()
	if !result.Success {
		return 0, errors.New(firstNonEmptyString(result.Error, "Failed to count users"))
	}

	if result.Data == nil {
		return 0, nil
	}

	return *result.Data, nil
}

// UpdatePassword mirrors UserRepository.updatePassword().
func (userRepositoryNamespace) UpdatePassword(userID string, passwordHash string) error {
	db, err := currentUserRepositoryDatabase()
	if err != nil {
		return err
	}

	result := db.UpdateUserPassword(userID, passwordHash)
	if !result.Success {
		return errors.New(firstNonEmptyString(result.Error, "Failed to update user password"))
	}

	return nil
}

// UpdateUsername mirrors UserRepository.updateUsername().
func (userRepositoryNamespace) UpdateUsername(userID string, username string) error {
	db, err := currentUserRepositoryDatabase()
	if err != nil {
		return err
	}

	result := db.UpdateUserUsername(userID, username)
	if !result.Success {
		return errors.New(firstNonEmptyString(result.Error, "Failed to update username"))
	}

	return nil
}

// UpdateLastLogin mirrors UserRepository.updateLastLogin().
func (userRepositoryNamespace) UpdateLastLogin(userID string) error {
	db, err := currentUserRepositoryDatabase()
	if err != nil {
		return err
	}

	result := db.UpdateUserLastLogin(userID)
	if !result.Success {
		return errors.New(firstNonEmptyString(result.Error, "Failed to update last login"))
	}

	return nil
}

// UpdateJWTSecret mirrors UserRepository.updateJwtSecret().
func (userRepositoryNamespace) UpdateJWTSecret(userID string, jwtSecret string) error {
	db, err := currentUserRepositoryDatabase()
	if err != nil {
		return err
	}

	result := db.UpdateUserJwtSecret(userID, jwtSecret)
	if !result.Success {
		return errors.New(firstNonEmptyString(result.Error, "Failed to update JWT secret"))
	}

	return nil
}

func firstNonEmptyString(value *string, fallback string) string {
	if value == nil || *value == "" {
		return fallback
	}

	return *value
}
