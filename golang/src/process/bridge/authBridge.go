/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"reflect"
	"time"

	"ditto-golang/src/common/adapter"
)

const (
	authBridgeLoginTimeout = 2 * time.Minute
	authBridgeVerifyDelay  = 500 * time.Millisecond
)

var authBridgeStringPointerType = reflect.TypeOf((*string)(nil))

// Temporary injection points for the Go mirror of @office-ai/aioncli-core.
// This file keeps only direct dependency edges and does not implement local
// OAuth behavior.
var (
	authBridgeAuthTypeLoginWithGoogle   any
	authBridgeStorageGetOAuthCredsPath  func() string
	authBridgeGetOauthInfoWithCache     func(proxy *string) (*authBridgeOauthInfo, error)
	authBridgeNewConfig                 func(options authBridgeConfigOptions) any
	authBridgeLoginWithOauth            func(authType any, config any) (any, error)
	authBridgeClearCachedCredentialFile func() error
)

type authBridgeConfigOptions struct {
	Proxy     *string `json:"proxy,omitempty"`
	SessionID string  `json:"sessionId"`
	TargetDir string  `json:"targetDir"`
	DebugMode bool    `json:"debugMode"`
	Cwd       string  `json:"cwd"`
	Model     string  `json:"model"`
}

type authBridgeOauthInfo struct {
	Email string `json:"email"`
}

type authBridgeCredentialsFile struct {
	RefreshToken *string `json:"refresh_token,omitempty"`
}

type authBridgeGoogleAuthStatusData struct {
	Account string `json:"account"`
}

type authBridgeGoogleAuthProviderResult struct {
	Success bool
	Data    *authBridgeGoogleAuthStatusData
	Msg     *string
}

type authBridgeLoginCallResult struct {
	Client any
	Err    error
}

// InitAuthBridge mirrors src/process/bridge/authBridge.ts.
func InitAuthBridge() {
	authBridgeRegisterGoogleAuthProvider(adapter.GoogleAuth.Status, authBridgeHandleStatus)
	authBridgeRegisterGoogleAuthProvider(adapter.GoogleAuth.Login, authBridgeHandleLogin)

	adapter.GoogleAuth.Logout.Provider(func(_ struct{}) (struct{}, error) {
		return authBridgeHandleLogout()
	})
}

func authBridgeHandleStatus(proxy *string) authBridgeGoogleAuthProviderResult {
	credsPath, err := authBridgeGetOAuthCredsPath()
	if err != nil {
		return authBridgeFailure(err.Error())
	}

	if _, err := os.Stat(credsPath); err != nil {
		if os.IsNotExist(err) {
			return authBridgeGoogleAuthProviderResult{Success: false}
		}

		return authBridgeFailure(err.Error())
	}

	info, err := authBridgeFetchOauthInfo(proxy)
	if err != nil {
		return authBridgeFailure(err.Error())
	}

	if info != nil {
		return authBridgeSuccessAccount(info.Email)
	}

	credsContent, err := os.ReadFile(credsPath)
	if err != nil {
		log.Printf("[Auth] Error checking credentials file: %v", err)
		return authBridgeGoogleAuthProviderResult{Success: false}
	}

	var creds authBridgeCredentialsFile
	if err := json.Unmarshal(credsContent, &creds); err != nil {
		log.Printf("[Auth] Error checking credentials file: %v", err)
		return authBridgeGoogleAuthProviderResult{Success: false}
	}

	if creds.RefreshToken != nil && *creds.RefreshToken != "" {
		log.Printf("[Auth] Credentials exist with refresh_token, returning success")
		return authBridgeSuccessAccount("Logged in (refresh needed)")
	}

	return authBridgeGoogleAuthProviderResult{Success: false}
}

func authBridgeHandleLogin(proxy *string) authBridgeGoogleAuthProviderResult {
	config, err := authBridgeBuildConfig(authBridgeConfigOptions{
		Proxy:     proxy,
		SessionID: "",
		TargetDir: "",
		DebugMode: false,
		Cwd:       "",
		Model:     "",
	})
	if err != nil {
		log.Printf("[Auth] Login error: %v", err)
		return authBridgeFailure(err.Error())
	}

	client, err := authBridgeRunLoginWithTimeout(config)
	if err != nil {
		log.Printf("[Auth] Login error: %v", err)
		return authBridgeFailure(err.Error())
	}

	if authBridgeHasValue(client) {
		time.Sleep(authBridgeVerifyDelay)

		oauthInfo, err := authBridgeFetchOauthInfo(proxy)
		if err != nil {
			log.Printf("[Auth] Failed to verify credentials after login: %v", err)
			return authBridgeFailure(fmt.Sprintf("Login verification failed: %s", err.Error()))
		}

		if oauthInfo != nil && oauthInfo.Email != "" {
			log.Printf("[Auth] Login successful, account: %s", oauthInfo.Email)
			return authBridgeSuccessAccount(oauthInfo.Email)
		}

		log.Printf("[Auth] Login completed but no credentials found")
		return authBridgeFailure("Login completed but credentials were not saved. Please try again.")
	}

	return authBridgeFailure("Login failed: No client returned")
}

func authBridgeHandleLogout() (struct{}, error) {
	if authBridgeClearCachedCredentialFile == nil {
		return struct{}{}, authBridgeTodo("wire @office-ai/aioncli-core.clearCachedCredentialFile() before using google.auth.logout")
	}

	if err := authBridgeClearCachedCredentialFile(); err != nil {
		return struct{}{}, err
	}

	return struct{}{}, nil
}

func authBridgeGetOAuthCredsPath() (string, error) {
	if authBridgeStorageGetOAuthCredsPath == nil {
		return "", authBridgeTodo("wire @office-ai/aioncli-core.Storage.getOAuthCredsPath() before using google.auth.status")
	}

	return authBridgeStorageGetOAuthCredsPath(), nil
}

func authBridgeFetchOauthInfo(proxy *string) (*authBridgeOauthInfo, error) {
	if authBridgeGetOauthInfoWithCache == nil {
		return nil, authBridgeTodo("wire @office-ai/aioncli-core.getOauthInfoWithCache() before using authBridge")
	}

	return authBridgeGetOauthInfoWithCache(proxy)
}

func authBridgeBuildConfig(options authBridgeConfigOptions) (any, error) {
	if authBridgeNewConfig == nil {
		return nil, authBridgeTodo("wire @office-ai/aioncli-core.Config constructor before using google.auth.login")
	}

	return authBridgeNewConfig(options), nil
}

func authBridgeRunLoginWithTimeout(config any) (any, error) {
	if authBridgeAuthTypeLoginWithGoogle == nil {
		return nil, authBridgeTodo("wire @office-ai/aioncli-core.AuthType.LOGIN_WITH_GOOGLE before using google.auth.login")
	}

	if authBridgeLoginWithOauth == nil {
		return nil, authBridgeTodo("wire @office-ai/aioncli-core.loginWithOauth() before using google.auth.login")
	}

	resultChannel := make(chan authBridgeLoginCallResult, 1)

	go func() {
		client, err := authBridgeLoginWithOauth(authBridgeAuthTypeLoginWithGoogle, config)
		resultChannel <- authBridgeLoginCallResult{
			Client: client,
			Err:    err,
		}
	}()

	timer := time.NewTimer(authBridgeLoginTimeout)
	defer timer.Stop()

	select {
	case result := <-resultChannel:
		return result.Client, result.Err
	case <-timer.C:
		return nil, fmt.Errorf("Login timed out after 2 minutes")
	}
}

func authBridgeRegisterGoogleAuthProvider(
	provider any,
	handler func(proxy *string) authBridgeGoogleAuthProviderResult,
) {
	providerValue := reflect.ValueOf(provider)
	providerMethod := providerValue.MethodByName("Provider")
	if !providerMethod.IsValid() {
		panic(authBridgeTodo("wire GoogleAuth provider registration on %T", provider))
	}

	providerMethodType := providerMethod.Type()
	if providerMethodType.NumIn() != 1 {
		panic(authBridgeTodo("unexpected GoogleAuth.Provider signature on %T", provider))
	}

	handlerType := providerMethodType.In(0)
	if handlerType.Kind() != reflect.Func || handlerType.NumIn() != 1 || handlerType.NumOut() != 2 {
		panic(authBridgeTodo("unexpected GoogleAuth provider handler shape on %T", provider))
	}

	bridgedHandler := reflect.MakeFunc(handlerType, func(arguments []reflect.Value) []reflect.Value {
		var proxy *string
		if len(arguments) > 0 {
			proxy = authBridgeExtractProxy(arguments[0])
		}

		result := handler(proxy)
		return []reflect.Value{
			authBridgeBuildGoogleAuthResponse(handlerType.Out(0), result),
			reflect.Zero(handlerType.Out(1)),
		}
	})

	providerMethod.Call([]reflect.Value{bridgedHandler})
}

func authBridgeExtractProxy(request reflect.Value) *string {
	if !request.IsValid() {
		return nil
	}

	if request.Kind() == reflect.Pointer {
		if request.IsNil() {
			return nil
		}
		request = request.Elem()
	}

	if request.Kind() != reflect.Struct {
		return nil
	}

	proxyField := request.FieldByName("Proxy")
	if !proxyField.IsValid() || proxyField.Type() != authBridgeStringPointerType {
		return nil
	}

	if proxyField.IsNil() {
		return nil
	}

	value, ok := proxyField.Interface().(*string)
	if !ok {
		return nil
	}

	return value
}

func authBridgeBuildGoogleAuthResponse(
	responseType reflect.Type,
	result authBridgeGoogleAuthProviderResult,
) reflect.Value {
	responseValue := reflect.New(responseType).Elem()

	successField := responseValue.FieldByName("Success")
	msgField := responseValue.FieldByName("Msg")
	dataField := responseValue.FieldByName("Data")

	if !successField.IsValid() || !successField.CanSet() {
		panic(authBridgeTodo("unexpected GoogleAuth response shape: missing Success on %s", responseType.String()))
	}

	successField.SetBool(result.Success)

	if msgField.IsValid() && msgField.CanSet() && result.Msg != nil {
		msgField.Set(reflect.ValueOf(result.Msg))
	}

	if dataField.IsValid() && dataField.CanSet() && result.Data != nil {
		if dataField.Kind() != reflect.Pointer {
			panic(authBridgeTodo("unexpected GoogleAuth response shape: Data is not a pointer on %s", responseType.String()))
		}

		dataValue := reflect.New(dataField.Type().Elem())
		accountField := dataValue.Elem().FieldByName("Account")
		if !accountField.IsValid() || !accountField.CanSet() || accountField.Kind() != reflect.String {
			panic(authBridgeTodo("unexpected GoogleAuth data shape: missing Account on %s", dataField.Type().String()))
		}

		accountField.SetString(result.Data.Account)
		dataField.Set(dataValue)
	}

	return responseValue
}

func authBridgeHasValue(value any) bool {
	if value == nil {
		return false
	}

	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return !reflected.IsNil()
	default:
		return true
	}
}

func authBridgeSuccessAccount(account string) authBridgeGoogleAuthProviderResult {
	return authBridgeGoogleAuthProviderResult{
		Success: true,
		Data: &authBridgeGoogleAuthStatusData{
			Account: account,
		},
	}
}

func authBridgeFailure(msg string) authBridgeGoogleAuthProviderResult {
	return authBridgeGoogleAuthProviderResult{
		Success: false,
		Msg:     authBridgeStringPointer(msg),
	}
}

func authBridgeStringPointer(value string) *string {
	return &value
}

func authBridgeTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
