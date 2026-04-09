/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 *
 * Reset password CLI utility for packaged applications
 * 打包应用的密码重置命令行工具
 */

package utils

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	database "ditto-golang/src/process/services/database"
	authservice "ditto-golang/src/process/webserver/auth/service"
)

// TODO(refactor-go): Wire the mirrored Go equivalents of
// process/services/database/export.{getDatabase,closeDatabase} and the bcrypt
// password hashing call used by src/process/utils/resetPasswordCLI.ts. This
// file intentionally keeps those dependency points explicit instead of adding a
// local database or hashing shim.

const (
	resetPasswordCLIColorReset  = "\x1b[0m"
	resetPasswordCLIColorBright = "\x1b[1m"
	resetPasswordCLIColorRed    = "\x1b[31m"
	resetPasswordCLIColorGreen  = "\x1b[32m"
	resetPasswordCLIColorYellow = "\x1b[33m"
	resetPasswordCLIColorBlue   = "\x1b[34m"
	resetPasswordCLIColorCyan   = "\x1b[36m"
)

type resetPasswordCLIExit struct {
	code int
}

func hashPassword(password string) string {
	return authservice.HashPassword(password)
}

func generatePassword() string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

	randomBytes := make([]byte, 12)
	if _, err := rand.Read(randomBytes); err != nil {
		panic(err)
	}

	password := make([]byte, len(randomBytes))
	for index, value := range randomBytes {
		password[index] = chars[int(value)%len(chars)]
	}

	return string(password)
}

func ResolveResetPasswordUsername(argv []string) string {
	resetPasswordIndex := -1
	for index, argument := range argv {
		if argument == "--resetpass" {
			resetPasswordIndex = index
			break
		}
	}

	if resetPasswordIndex == -1 {
		return "admin"
	}

	argsAfterCommand := argv[resetPasswordIndex+1:]
	for _, argument := range argsAfterCommand {
		if !strings.HasPrefix(argument, "--") {
			return argument
		}
	}

	return "admin"
}

func ResetPasswordCLI(username string) {
	defer func() {
		recovered := recover()

		func() {
			defer func() {
				if closeRecovered := recover(); closeRecovered != nil && recovered == nil {
					recovered = closeRecovered
				}
			}()
			resetPasswordCLICloseDatabase()
		}()

		if recovered == nil {
			return
		}

		if exit, ok := recovered.(resetPasswordCLIExit); ok {
			os.Exit(exit.code)
		}

		errorMessage := resetPasswordCLIRecoverMessage(recovered)
		resetPasswordCLILogError(fmt.Sprintf("Error: %s", errorMessage))
		fmt.Fprintln(os.Stderr, recovered)
		os.Exit(1)
	}()

	resetPasswordCLILogInfo("Starting password reset...")
	resetPasswordCLILogInfo(fmt.Sprintf("Target user: %s", username))

	dbPath := filepath.Join(GetDataPath(), "aionui.db")
	resetPasswordCLILogInfo(fmt.Sprintf("Database path: %s", dbPath))

	db := resetPasswordCLIGetDatabase()
	hasUsersResult := resetPasswordCLICallMethod(db, "HasUsers")

	if !resetPasswordCLIResultSuccess(hasUsersResult) {
		panic(fmt.Errorf("%s", resetPasswordCLIResultError(hasUsersResult, "Failed to check database users")))
	}

	if !resetPasswordCLIAsBool(resetPasswordCLIResultData(hasUsersResult)) {
		resetPasswordCLILogError("Database is not initialized yet")
		resetPasswordCLILogInfo("")
		resetPasswordCLILogInfo("Please run AionUi at least once to initialize the database:")
		resetPasswordCLILogInfo("  aionui --webui")
		resetPasswordCLILogInfo("")
		resetPasswordCLILogInfo("Then you can reset the password using:")
		resetPasswordCLILogInfo("  aionui --resetpass <username>")
		panic(resetPasswordCLIExit{code: 1})
	}

	userResult := resetPasswordCLICallMethod(db, "GetUserByUsername", username)
	if !resetPasswordCLIResultSuccess(userResult) {
		panic(fmt.Errorf("%s", resetPasswordCLIResultError(userResult, fmt.Sprintf("Failed to query user '%s'", username))))
	}

	user := resetPasswordCLIResultData(userResult)
	if resetPasswordCLIIsNil(user) {
		resetPasswordCLILogError(fmt.Sprintf("User '%s' not found in database", username))
		resetPasswordCLILogInfo("")
		resetPasswordCLILogInfo("Available users:")

		allUsersResult := resetPasswordCLICallMethod(db, "GetAllUsers")
		if !resetPasswordCLIResultSuccess(allUsersResult) {
			panic(fmt.Errorf("%s", resetPasswordCLIResultError(allUsersResult, "Failed to list users")))
		}

		allUsers := resetPasswordCLIAsSlice(resetPasswordCLIResultData(allUsersResult))
		if len(allUsers) == 0 {
			resetPasswordCLILogInfo("  (no users found)")
		} else {
			for _, entry := range allUsers {
				resetPasswordCLILogInfo(fmt.Sprintf("  - %s", resetPasswordCLIValueString(entry, "username")))
			}
		}

		panic(resetPasswordCLIExit{code: 1})
	}

	userUsername := resetPasswordCLIValueString(user, "username")
	userID := resetPasswordCLIValue(user, "id")
	resetPasswordCLILogInfo(fmt.Sprintf("Found user: %s (ID: %v)", userUsername, userID))

	newPassword := generatePassword()
	hashedPassword := hashPassword(newPassword)

	updatePasswordResult := resetPasswordCLICallMethod(db, "UpdateUserPassword", userID, hashedPassword)
	if !resetPasswordCLIResultSuccess(updatePasswordResult) {
		panic(fmt.Errorf("%s", resetPasswordCLIResultError(updatePasswordResult, "Failed to update password")))
	}

	newJWTSecret := resetPasswordCLIGenerateJWTSecret()
	updateJWTSecretResult := resetPasswordCLICallMethod(db, "UpdateUserJwtSecret", userID, newJWTSecret)
	if !resetPasswordCLIResultSuccess(updateJWTSecretResult) {
		panic(fmt.Errorf("%s", resetPasswordCLIResultError(updateJWTSecretResult, "Failed to update JWT secret")))
	}

	fmt.Println()
	resetPasswordCLILogSuccess("Password reset successfully!")
	fmt.Println()
	resetPasswordCLILogHighlight("========================================")
	resetPasswordCLILogHighlight(fmt.Sprintf("  Username: %s", userUsername))
	resetPasswordCLILogHighlight(fmt.Sprintf("  New Password: %s", newPassword))
	resetPasswordCLILogHighlight("========================================")
	fmt.Println()
	resetPasswordCLILogWarning("JWT secret has been rotated")
	resetPasswordCLILogWarning("All previous tokens are now invalid")
	fmt.Println()
	resetPasswordCLILogInfo("Next steps:")
	resetPasswordCLILogInfo("   1. Refresh your browser (Cmd+R or Ctrl+R)")
	resetPasswordCLILogInfo("   2. You will be redirected to login page")
	resetPasswordCLILogInfo("   3. Login with the new password above")
	fmt.Println()
}

func resetPasswordCLILogInfo(message string) {
	fmt.Println(resetPasswordCLIColorBlue + "i" + resetPasswordCLIColorReset + " " + message)
}

func resetPasswordCLILogSuccess(message string) {
	fmt.Println(resetPasswordCLIColorGreen + "OK" + resetPasswordCLIColorReset + " " + message)
}

func resetPasswordCLILogError(message string) {
	fmt.Println(resetPasswordCLIColorRed + "ERR" + resetPasswordCLIColorReset + " " + message)
}

func resetPasswordCLILogWarning(message string) {
	fmt.Println(resetPasswordCLIColorYellow + "WARN" + resetPasswordCLIColorReset + " " + message)
}

func resetPasswordCLILogHighlight(message string) {
	fmt.Println(resetPasswordCLIColorCyan + resetPasswordCLIColorBright + message + resetPasswordCLIColorReset)
}

func resetPasswordCLIGetDatabase() any {
	db, err := database.GetDatabase()
	if err != nil {
		panic(err)
	}

	return db
}

func resetPasswordCLICloseDatabase() {
	database.CloseDatabase()
}

func resetPasswordCLIGenerateJWTSecret() string {
	buffer := make([]byte, 64)
	if _, err := rand.Read(buffer); err != nil {
		panic(err)
	}
	return hex.EncodeToString(buffer)
}

func resetPasswordCLICallMethod(receiver any, methodName string, args ...any) any {
	receiverValue := reflect.ValueOf(receiver)
	if !receiverValue.IsValid() {
		panic(fmt.Errorf("resetPasswordCLI: cannot call %s on <nil>", methodName))
	}

	method := receiverValue.MethodByName(methodName)
	if !method.IsValid() {
		panic(fmt.Errorf("resetPasswordCLI: method %s is not available on %T", methodName, receiver))
	}

	methodArgs := make([]reflect.Value, len(args))
	for index, argument := range args {
		methodArgs[index] = reflect.ValueOf(argument)
	}

	results := method.Call(methodArgs)
	switch len(results) {
	case 0:
		return nil
	case 1:
		return results[0].Interface()
	default:
		values := make([]any, len(results))
		for index, result := range results {
			values[index] = result.Interface()
		}
		return values
	}
}

func resetPasswordCLIResultSuccess(result any) bool {
	return resetPasswordCLIAsBool(resetPasswordCLIValue(result, "success"))
}

func resetPasswordCLIResultError(result any, fallback string) string {
	errorMessage := resetPasswordCLIAsString(resetPasswordCLIValue(result, "error"))
	if errorMessage == "" {
		return fallback
	}
	return errorMessage
}

func resetPasswordCLIResultData(result any) any {
	return resetPasswordCLIValue(result, "data")
}

func resetPasswordCLIValue(value any, key string) any {
	if value == nil {
		return nil
	}

	inspected := reflect.ValueOf(value)
	for inspected.IsValid() && (inspected.Kind() == reflect.Pointer || inspected.Kind() == reflect.Interface) {
		if inspected.IsNil() {
			return nil
		}
		inspected = inspected.Elem()
	}

	if !inspected.IsValid() {
		return nil
	}

	switch inspected.Kind() {
	case reflect.Map:
		for _, mapKey := range inspected.MapKeys() {
			if mapKey.Kind() != reflect.String {
				continue
			}

			if strings.EqualFold(mapKey.String(), key) {
				mapValue := inspected.MapIndex(mapKey)
				if mapValue.IsValid() {
					return mapValue.Interface()
				}
			}
		}
	case reflect.Struct:
		inspectedType := inspected.Type()
		for index := 0; index < inspectedType.NumField(); index++ {
			field := inspectedType.Field(index)
			if !strings.EqualFold(field.Name, key) {
				continue
			}

			fieldValue := inspected.Field(index)
			if fieldValue.IsValid() && fieldValue.CanInterface() {
				return fieldValue.Interface()
			}
		}
	}

	return nil
}

func resetPasswordCLIValueString(value any, key string) string {
	return resetPasswordCLIAsString(resetPasswordCLIValue(value, key))
}

func resetPasswordCLIAsBool(value any) bool {
	booleanValue, ok := value.(bool)
	return ok && booleanValue
}

func resetPasswordCLIAsString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case fmt.Stringer:
		return typed.String()
	default:
		return fmt.Sprint(typed)
	}
}

func resetPasswordCLIAsSlice(value any) []any {
	if value == nil {
		return []any{}
	}

	inspected := reflect.ValueOf(value)
	for inspected.IsValid() && (inspected.Kind() == reflect.Pointer || inspected.Kind() == reflect.Interface) {
		if inspected.IsNil() {
			return []any{}
		}
		inspected = inspected.Elem()
	}

	if !inspected.IsValid() || (inspected.Kind() != reflect.Array && inspected.Kind() != reflect.Slice) {
		return []any{}
	}

	items := make([]any, inspected.Len())
	for index := 0; index < inspected.Len(); index++ {
		items[index] = inspected.Index(index).Interface()
	}

	return items
}

func resetPasswordCLIIsNil(value any) bool {
	if value == nil {
		return true
	}

	inspected := reflect.ValueOf(value)
	switch inspected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return inspected.IsNil()
	default:
		return false
	}
}

func resetPasswordCLIRecoverMessage(recovered any) string {
	switch typed := recovered.(type) {
	case nil:
		return ""
	case error:
		return typed.Error()
	default:
		return fmt.Sprint(typed)
	}
}
