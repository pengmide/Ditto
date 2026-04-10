/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package pairing

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"reflect"
	"strings"
	"sync"
	"time"

	adapter "ditto-golang/src/common/adapter"
	channels "ditto-golang/src/process/channels"
	database "ditto-golang/src/process/services/database"
)

const (
	pairingServiceCodeLength              = 6
	pairingServiceCodeExpiryMs      int64 = 10 * 60 * 1000
	pairingServiceCleanupIntervalMs       = 60 * 1000
	pairingServiceMaxCodeAttempts         = 10
)

// PairingService mirrors src/process/channels/pairing/PairingService.ts.
//
// TODO(refactor-go): Replace pairingServiceGetDatabase with a direct import
// from src/process/services/database/index.ts once the Go mirror exposes a
// stable package-level GetDatabase() entry point and concrete result types.
// This file intentionally keeps the database as a direct external call
// boundary and does not add a local shim.
type PairingService struct {
	mu sync.Mutex

	cleanupTicker *time.Ticker
	cleanupStop   chan struct{}
	cleanupDone   chan struct{}
}

var (
	pairingServiceInstance   *PairingService
	pairingServiceInstanceMu sync.Mutex
)

// NewPairingService creates the pairing service and starts the cleanup loop.
func NewPairingService() (*PairingService, error) {
	service := &PairingService{}
	service.startCleanupInterval()
	return service, nil
}

// GetPairingService returns the singleton pairing service instance.
func GetPairingService() *PairingService {
	pairingServiceInstanceMu.Lock()
	defer pairingServiceInstanceMu.Unlock()

	if pairingServiceInstance == nil {
		service, err := NewPairingService()
		if err != nil {
			panic(err)
		}
		pairingServiceInstance = service
	}

	return pairingServiceInstance
}

// GeneratePairingCode generates or reuses a pairing code for a platform user.
func (service *PairingService) GeneratePairingCode(
	platformUserID string,
	platformType channels.PluginType,
	displayName *string,
) (map[string]any, error) {
	if service == nil {
		return nil, pairingServiceTodo("PairingService receiver is nil")
	}

	db, err := pairingServiceSafeGetDatabase()
	if err != nil {
		return nil, err
	}

	existingRequests, err := pairingServiceGetPendingPairingRequests(db)
	if err != nil {
		return nil, err
	}

	now := time.Now().UnixMilli()
	for _, request := range existingRequests {
		if request.PlatformUserID == platformUserID &&
			request.PlatformType == platformType &&
			request.Status == channels.PairingStatusPending &&
			request.ExpiresAt > now {
			return pairingServiceCodeResult(request.Code, request.ExpiresAt), nil
		}
	}

	code, err := service.generateUniqueCode()
	if err != nil {
		return nil, err
	}

	requestedAt := time.Now().UnixMilli()
	expiresAt := requestedAt + pairingServiceCodeExpiryMs

	request := channels.ChannelPairingRequest{
		Code:           code,
		PlatformUserID: platformUserID,
		PlatformType:   platformType,
		DisplayName:    pairingServiceCloneStringPtr(displayName),
		RequestedAt:    requestedAt,
		ExpiresAt:      expiresAt,
		Status:         channels.PairingStatusPending,
	}

	createResult, err := pairingServiceCallMethod(db, "CreatePairingRequest", request)
	if err != nil {
		return nil, err
	}

	if err := pairingServiceRequireSuccess(createResult, "Failed to create pairing request"); err != nil {
		return nil, err
	}

	pairingServiceEmitPairingRequested(request)
	return pairingServiceCodeResult(code, expiresAt), nil
}

// RefreshPairingCode expires the current pending code and generates a new one.
func (service *PairingService) RefreshPairingCode(
	platformUserID string,
	platformType channels.PluginType,
	displayName *string,
) (map[string]any, error) {
	if service == nil {
		return nil, pairingServiceTodo("PairingService receiver is nil")
	}

	db, err := pairingServiceSafeGetDatabase()
	if err != nil {
		return nil, err
	}

	existingRequests, err := pairingServiceGetPendingPairingRequests(db)
	if err != nil {
		return nil, err
	}

	for _, request := range existingRequests {
		if request.PlatformUserID == platformUserID &&
			request.PlatformType == platformType &&
			request.Status == channels.PairingStatusPending {
			if _, updateErr := pairingServiceCallMethod(
				db,
				"UpdatePairingRequestStatus",
				request.Code,
				channels.PairingStatusExpired,
			); updateErr != nil {
				return nil, updateErr
			}
		}
	}

	return service.GeneratePairingCode(platformUserID, platformType, displayName)
}

// IsUserAuthorized reports whether the platform user already has an authorized account.
func (service *PairingService) IsUserAuthorized(platformUserID string, platformType channels.PluginType) bool {
	if service == nil {
		return false
	}

	db, err := pairingServiceSafeGetDatabase()
	if err != nil {
		log.Printf("[PairingService] Failed to get database for authorization check: %v", err)
		return false
	}

	result, err := pairingServiceCallMethod(db, "GetChannelUserByPlatform", platformUserID, platformType)
	if err != nil {
		log.Printf("[PairingService] Failed to load channel user: %v", err)
		return false
	}

	user, ok, err := pairingServiceDecodeSuccessfulData[channels.ChannelUser](result)
	if err != nil {
		log.Printf("[PairingService] Failed to decode channel user: %v", err)
		return false
	}

	return ok && user.ID != ""
}

// GetPairingRequest returns a pairing request by code.
func (service *PairingService) GetPairingRequest(code string) *channels.ChannelPairingRequest {
	if service == nil {
		return nil
	}

	db, err := pairingServiceSafeGetDatabase()
	if err != nil {
		log.Printf("[PairingService] Failed to get database for pairing lookup: %v", err)
		return nil
	}

	request, err := pairingServiceLookupPairingRequest(db, code)
	if err != nil {
		log.Printf("[PairingService] Failed to get pairing request: %v", err)
		return nil
	}

	return request
}

// GetPendingRequestForUser returns the current pending request for a platform user.
func (service *PairingService) GetPendingRequestForUser(
	platformUserID string,
	platformType channels.PluginType,
) *channels.ChannelPairingRequest {
	if service == nil {
		return nil
	}

	db, err := pairingServiceSafeGetDatabase()
	if err != nil {
		log.Printf("[PairingService] Failed to get database for pending pairing lookup: %v", err)
		return nil
	}

	requests, err := pairingServiceGetPendingPairingRequests(db)
	if err != nil {
		log.Printf("[PairingService] Failed to load pending pairing requests: %v", err)
		return nil
	}

	now := time.Now().UnixMilli()
	for _, request := range requests {
		if request.PlatformUserID == platformUserID &&
			request.PlatformType == platformType &&
			request.Status == channels.PairingStatusPending &&
			request.ExpiresAt > now {
			return pairingServicePairingRequestPtr(request)
		}
	}

	return nil
}

// ApprovePairing approves a pairing request and creates an authorized user if needed.
func (service *PairingService) ApprovePairing(code string) map[string]any {
	if service == nil {
		return pairingServiceErrorResult("PairingService receiver is nil")
	}

	db, err := pairingServiceSafeGetDatabase()
	if err != nil {
		return pairingServiceErrorResult(err.Error())
	}

	request, err := pairingServiceLookupPairingRequest(db, code)
	if err != nil {
		return pairingServiceErrorResult(err.Error())
	}

	if request == nil {
		return pairingServiceErrorResult("Pairing request not found")
	}

	if request.ExpiresAt < time.Now().UnixMilli() {
		if _, updateErr := pairingServiceCallMethod(
			db,
			"UpdatePairingRequestStatus",
			code,
			channels.PairingStatusExpired,
		); updateErr != nil {
			log.Printf("[PairingService] Failed to expire pairing request %s: %v", code, updateErr)
		}

		return pairingServiceErrorResult("Pairing code has expired")
	}

	if request.Status != channels.PairingStatusPending {
		return pairingServiceErrorResult(fmt.Sprintf("Pairing request already %s", request.Status))
	}

	existingUserResult, err := pairingServiceCallMethod(
		db,
		"GetChannelUserByPlatform",
		request.PlatformUserID,
		request.PlatformType,
	)
	if err != nil {
		return pairingServiceErrorResult(err.Error())
	}

	existingUser, ok, err := pairingServiceDecodeSuccessfulData[channels.ChannelUser](existingUserResult)
	if err != nil {
		return pairingServiceErrorResult(err.Error())
	}

	if ok && existingUser.ID != "" {
		if _, updateErr := pairingServiceCallMethod(
			db,
			"UpdatePairingRequestStatus",
			code,
			channels.PairingStatusApproved,
		); updateErr != nil {
			log.Printf("[PairingService] Failed to approve pairing request %s: %v", code, updateErr)
		}

		return pairingServiceApproveResult(existingUser)
	}

	now := time.Now().UnixMilli()
	user := channels.ChannelUser{
		ID:             fmt.Sprintf("assistant_user_%d_%s", now, pairingServiceRandomHexSuffix()),
		PlatformUserID: request.PlatformUserID,
		PlatformType:   request.PlatformType,
		DisplayName:    pairingServiceCloneStringPtr(request.DisplayName),
		AuthorizedAt:   now,
	}

	createResult, err := pairingServiceCallMethod(db, "CreateChannelUser", user)
	if err != nil {
		return pairingServiceErrorResult(err.Error())
	}

	if err := pairingServiceRequireSuccess(createResult, "Failed to create channel user"); err != nil {
		return pairingServiceErrorResult(err.Error())
	}

	if _, updateErr := pairingServiceCallMethod(
		db,
		"UpdatePairingRequestStatus",
		code,
		channels.PairingStatusApproved,
	); updateErr != nil {
		log.Printf("[PairingService] Failed to approve pairing request %s: %v", code, updateErr)
	}

	pairingServiceEmitUserAuthorized(user)
	return pairingServiceApproveResult(user)
}

// RejectPairing rejects a pairing request.
func (service *PairingService) RejectPairing(code string) map[string]any {
	if service == nil {
		return pairingServiceErrorResult("PairingService receiver is nil")
	}

	db, err := pairingServiceSafeGetDatabase()
	if err != nil {
		return pairingServiceErrorResult(err.Error())
	}

	request, err := pairingServiceLookupPairingRequest(db, code)
	if err != nil {
		return pairingServiceErrorResult(err.Error())
	}

	if request == nil {
		return pairingServiceErrorResult("Pairing request not found")
	}

	if _, updateErr := pairingServiceCallMethod(
		db,
		"UpdatePairingRequestStatus",
		code,
		channels.PairingStatusRejected,
	); updateErr != nil {
		log.Printf("[PairingService] Failed to reject pairing request %s: %v", code, updateErr)
	}

	return map[string]any{"success": true}
}

// GetPendingRequests returns all non-expired pending pairing requests.
func (service *PairingService) GetPendingRequests() []channels.ChannelPairingRequest {
	if service == nil {
		return []channels.ChannelPairingRequest{}
	}

	db, err := pairingServiceSafeGetDatabase()
	if err != nil {
		log.Printf("[PairingService] Failed to get database for pending requests: %v", err)
		return []channels.ChannelPairingRequest{}
	}

	requests, err := pairingServiceGetPendingPairingRequests(db)
	if err != nil {
		log.Printf("[PairingService] Failed to load pending requests: %v", err)
		return []channels.ChannelPairingRequest{}
	}

	now := time.Now().UnixMilli()
	filtered := make([]channels.ChannelPairingRequest, 0, len(requests))
	for _, request := range requests {
		if request.Status == channels.PairingStatusPending && request.ExpiresAt > now {
			filtered = append(filtered, request)
		}
	}

	return filtered
}

// CleanupExpired removes expired pairing requests.
func (service *PairingService) CleanupExpired() int64 {
	if service == nil {
		return 0
	}

	db, err := pairingServiceSafeGetDatabase()
	if err != nil {
		log.Printf("[PairingService] Failed to get database for cleanup: %v", err)
		return 0
	}

	result, err := pairingServiceCallMethod(db, "CleanupExpiredPairingRequests")
	if err != nil {
		log.Printf("[PairingService] Failed to cleanup expired pairings: %v", err)
		return 0
	}

	cleaned, ok, err := pairingServiceDecodeSuccessfulData[int64](result)
	if err != nil {
		log.Printf("[PairingService] Failed to decode cleanup result: %v", err)
		return 0
	}

	if !ok {
		return 0
	}

	return cleaned
}

// Stop stops the cleanup interval.
func (service *PairingService) Stop() {
	if service == nil {
		return
	}

	service.mu.Lock()
	stop := service.cleanupStop
	done := service.cleanupDone
	service.cleanupTicker = nil
	service.cleanupStop = nil
	service.cleanupDone = nil
	if stop != nil {
		close(stop)
	}
	service.mu.Unlock()

	if done != nil {
		<-done
	}
}

func (service *PairingService) generateUniqueCode() (string, error) {
	db, err := pairingServiceSafeGetDatabase()
	if err != nil {
		return "", err
	}

	attempts := 0
	for attempts < pairingServiceMaxCodeAttempts {
		code := service.generateRandomCode()

		result, err := pairingServiceCallMethod(db, "GetPairingRequestByCode", code)
		if err != nil {
			return "", err
		}

		existing, ok, err := pairingServiceDecodeSuccessfulData[channels.ChannelPairingRequest](result)
		if err != nil {
			return "", err
		}

		if !ok || existing.Code == "" {
			return code, nil
		}

		if existing.Status != channels.PairingStatusPending || existing.ExpiresAt < time.Now().UnixMilli() {
			return code, nil
		}

		attempts++
	}

	return "", fmt.Errorf("Failed to generate unique pairing code")
}

func (service *PairingService) generateRandomCode() string {
	randomBytes := make([]byte, pairingServiceCodeLength)
	if _, err := rand.Read(randomBytes); err != nil {
		return fmt.Sprintf("%06d", time.Now().UnixNano()%1000000)
	}

	code := make([]byte, pairingServiceCodeLength)
	for index, value := range randomBytes {
		code[index] = byte('0' + (value % 10))
	}

	return string(code)
}

func (service *PairingService) startCleanupInterval() {
	if service == nil {
		return
	}

	service.mu.Lock()
	if service.cleanupStop != nil {
		service.mu.Unlock()
		return
	}

	ticker := time.NewTicker(time.Duration(pairingServiceCleanupIntervalMs) * time.Millisecond)
	stop := make(chan struct{})
	done := make(chan struct{})
	service.cleanupTicker = ticker
	service.cleanupStop = stop
	service.cleanupDone = done
	service.mu.Unlock()

	go func() {
		defer close(done)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				cleaned := service.CleanupExpired()
				if cleaned > 0 {
					log.Printf("[PairingService] Cleaned up %d expired pairing requests", cleaned)
				}
			case <-stop:
				return
			}
		}
	}()
}

func pairingServiceLookupPairingRequest(db any, code string) (*channels.ChannelPairingRequest, error) {
	result, err := pairingServiceCallMethod(db, "GetPairingRequestByCode", code)
	if err != nil {
		return nil, err
	}

	request, ok, err := pairingServiceDecodeSuccessfulData[channels.ChannelPairingRequest](result)
	if err != nil || !ok || request.Code == "" {
		return nil, err
	}

	return pairingServicePairingRequestPtr(request), nil
}

func pairingServiceGetPendingPairingRequests(db any) ([]channels.ChannelPairingRequest, error) {
	result, err := pairingServiceCallMethod(db, "GetPendingPairingRequests")
	if err != nil {
		return nil, err
	}

	requests, ok, err := pairingServiceDecodeSuccessfulData[[]channels.ChannelPairingRequest](result)
	if err != nil {
		return nil, err
	}

	if !ok || requests == nil {
		return []channels.ChannelPairingRequest{}, nil
	}

	return requests, nil
}

func pairingServiceSafeGetDatabase() (_ any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = pairingServiceRecoveredError(recovered)
		}
	}()

	database := pairingServiceGetDatabase()
	if pairingServiceIsNil(database) {
		return nil, pairingServiceTodo("process/services/database.GetDatabase() returned <nil>")
	}

	return database, nil
}

func pairingServiceGetDatabase() any {
	currentDatabase, err := database.GetDatabase()
	if err != nil {
		panic(err)
	}

	return currentDatabase
}

func pairingServiceDecodeResultData[T any](result any) (T, bool, error) {
	var zero T
	if result == nil {
		return zero, false, nil
	}

	if err, ok := result.(error); ok && err != nil {
		return zero, false, err
	}

	if successValue := pairingServiceLookupValue(result, "success", "Success"); successValue != nil {
		success, ok := successValue.(bool)
		if ok && !success {
			message := pairingServiceLookupString(result, "error", "Error", "message", "Message", "msg", "Msg")
			if message == "" {
				message = "Database operation failed"
			}
			return zero, false, fmt.Errorf("%s", message)
		}

		data := pairingServiceLookupValue(result, "data", "Data")
		if data == nil {
			return zero, false, nil
		}

		decoded, ok := pairingServiceDecodeJSONValue[T](data)
		if !ok {
			return zero, false, pairingServiceTodo("failed to decode result data %T", data)
		}

		return decoded, true, nil
	}

	decoded, ok := pairingServiceDecodeJSONValue[T](result)
	if !ok {
		return zero, false, pairingServiceTodo("failed to decode result value %T", result)
	}

	return decoded, true, nil
}

func pairingServiceDecodeSuccessfulData[T any](result any) (T, bool, error) {
	var zero T
	if result == nil {
		return zero, false, nil
	}

	if err, ok := result.(error); ok && err != nil {
		return zero, false, err
	}

	if successValue := pairingServiceLookupValue(result, "success", "Success"); successValue != nil {
		success, ok := successValue.(bool)
		if ok && !success {
			return zero, false, nil
		}
	}

	return pairingServiceDecodeResultData[T](result)
}

func pairingServiceRequireSuccess(result any, defaultMessage string) error {
	if result == nil {
		return nil
	}

	if err, ok := result.(error); ok && err != nil {
		return err
	}

	if successValue := pairingServiceLookupValue(result, "success", "Success"); successValue != nil {
		success, ok := successValue.(bool)
		if ok && !success {
			message := pairingServiceLookupString(result, "error", "Error", "message", "Message", "msg", "Msg")
			if message == "" {
				message = defaultMessage
			}
			return fmt.Errorf("%s", message)
		}
	}

	return nil
}

func pairingServiceCallMethod(target any, methodName string, args ...any) (any, error) {
	if pairingServiceIsNil(target) {
		return nil, pairingServiceTodo("cannot call %s on <nil>", methodName)
	}

	targetValue := reflect.ValueOf(target)
	method := targetValue.MethodByName(methodName)
	if !method.IsValid() && targetValue.Kind() != reflect.Pointer && targetValue.CanAddr() {
		method = targetValue.Addr().MethodByName(methodName)
	}

	if !method.IsValid() {
		return nil, pairingServiceTodo("method %s is not available on %T", methodName, target)
	}

	callArgs, err := pairingServiceBuildCallArgs(method.Type(), args)
	if err != nil {
		return nil, err
	}

	results := method.Call(callArgs)
	if len(results) == 0 {
		return nil, nil
	}

	errorType := reflect.TypeOf((*error)(nil)).Elem()
	last := results[len(results)-1]
	if last.IsValid() && last.Type().Implements(errorType) {
		if !last.IsNil() {
			return nil, last.Interface().(error)
		}

		if len(results) == 1 {
			return nil, nil
		}

		return results[0].Interface(), nil
	}

	return results[0].Interface(), nil
}

func pairingServiceBuildCallArgs(methodType reflect.Type, args []any) ([]reflect.Value, error) {
	if methodType.IsVariadic() {
		return nil, pairingServiceTodo("variadic external methods are not supported")
	}

	if len(args) != methodType.NumIn() {
		return nil, pairingServiceTodo("expected %d args, got %d", methodType.NumIn(), len(args))
	}

	callArgs := make([]reflect.Value, 0, len(args))
	for index, argument := range args {
		paramType := methodType.In(index)
		if argument == nil {
			callArgs = append(callArgs, reflect.Zero(paramType))
			continue
		}

		argumentValue := reflect.ValueOf(argument)
		if argumentValue.IsValid() && argumentValue.Type().AssignableTo(paramType) {
			callArgs = append(callArgs, argumentValue)
			continue
		}

		if argumentValue.IsValid() && argumentValue.Type().ConvertibleTo(paramType) {
			callArgs = append(callArgs, argumentValue.Convert(paramType))
			continue
		}

		converted, ok := pairingServiceJSONConvert(argument, paramType)
		if !ok {
			return nil, pairingServiceTodo(
				"cannot convert argument %d (%T) to %s",
				index,
				argument,
				paramType.String(),
			)
		}

		callArgs = append(callArgs, converted)
	}

	return callArgs, nil
}

func pairingServiceJSONConvert(value any, targetType reflect.Type) (reflect.Value, bool) {
	if targetType.Kind() == reflect.Interface {
		return reflect.ValueOf(value), true
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return reflect.Value{}, false
	}

	if targetType.Kind() == reflect.Pointer {
		target := reflect.New(targetType.Elem())
		if err := json.Unmarshal(raw, target.Interface()); err != nil {
			return reflect.Value{}, false
		}
		return target, true
	}

	target := reflect.New(targetType)
	if err := json.Unmarshal(raw, target.Interface()); err != nil {
		return reflect.Value{}, false
	}

	return target.Elem(), true
}

func pairingServiceDecodeJSONValue[T any](value any) (T, bool) {
	var zero T
	if value == nil {
		return zero, false
	}

	if typed, ok := value.(T); ok {
		return typed, true
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return zero, false
	}

	var decoded T
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return zero, false
	}

	return decoded, true
}

func pairingServiceLookupValue(value any, keys ...string) any {
	if value == nil {
		return nil
	}

	if direct, ok := value.(map[string]any); ok {
		for _, key := range keys {
			if resolved, exists := direct[key]; exists {
				return resolved
			}
		}
	}

	current := reflect.ValueOf(value)
	for current.IsValid() && (current.Kind() == reflect.Pointer || current.Kind() == reflect.Interface) {
		if current.IsNil() {
			return nil
		}
		current = current.Elem()
	}

	if !current.IsValid() {
		return nil
	}

	if current.Kind() == reflect.Map {
		for _, key := range keys {
			entry := current.MapIndex(reflect.ValueOf(key))
			if entry.IsValid() && entry.CanInterface() {
				return entry.Interface()
			}
		}
		return nil
	}

	if current.Kind() != reflect.Struct {
		return nil
	}

	currentType := current.Type()
	for index := 0; index < current.NumField(); index++ {
		fieldType := currentType.Field(index)
		fieldValue := current.Field(index)

		if !fieldValue.IsValid() || !fieldValue.CanInterface() {
			continue
		}

		for _, key := range keys {
			if fieldType.Name == key ||
				strings.EqualFold(fieldType.Name, key) ||
				pairingServiceJSONFieldName(fieldType.Tag.Get("json")) == key {
				return fieldValue.Interface()
			}
		}
	}

	return nil
}

func pairingServiceLookupString(value any, keys ...string) string {
	return pairingServiceValueToString(pairingServiceLookupValue(value, keys...))
}

func pairingServiceValueToString(value any) string {
	if value == nil {
		return ""
	}

	switch typed := value.(type) {
	case string:
		return typed
	case *string:
		if typed == nil {
			return ""
		}
		return *typed
	case fmt.Stringer:
		return typed.String()
	case error:
		return typed.Error()
	}

	current := reflect.ValueOf(value)
	for current.IsValid() && (current.Kind() == reflect.Pointer || current.Kind() == reflect.Interface) {
		if current.IsNil() {
			return ""
		}
		current = current.Elem()
	}

	if !current.IsValid() {
		return ""
	}

	if current.Kind() == reflect.String {
		return current.String()
	}

	return fmt.Sprint(value)
}

func pairingServiceJSONFieldName(tag string) string {
	if tag == "" {
		return ""
	}

	name := strings.Split(tag, ",")[0]
	if name == "-" {
		return ""
	}

	return name
}

func pairingServiceEmitPairingRequested(request channels.ChannelPairingRequest) {
	payload := adapter.IChannelPairingRequest{
		"code":           request.Code,
		"platformUserId": request.PlatformUserID,
		"platformType":   request.PlatformType,
		"requestedAt":    request.RequestedAt,
		"expiresAt":      request.ExpiresAt,
		"status":         request.Status,
	}
	if request.DisplayName != nil {
		payload["displayName"] = *request.DisplayName
	}

	if err := adapter.Channel.PairingRequested.Emit(payload); err != nil {
		log.Printf("[PairingService] Failed to emit pairingRequested: %v", err)
	}
}

func pairingServiceEmitUserAuthorized(user channels.ChannelUser) {
	payload := adapter.IChannelUser{
		"id":             user.ID,
		"platformUserId": user.PlatformUserID,
		"platformType":   user.PlatformType,
		"authorizedAt":   user.AuthorizedAt,
	}
	if user.DisplayName != nil {
		payload["displayName"] = *user.DisplayName
	}
	if user.LastActive != nil {
		payload["lastActive"] = *user.LastActive
	}
	if user.SessionID != nil {
		payload["sessionId"] = *user.SessionID
	}

	if err := adapter.Channel.UserAuthorized.Emit(payload); err != nil {
		log.Printf("[PairingService] Failed to emit userAuthorized: %v", err)
	}
}

func pairingServiceCodeResult(code string, expiresAt int64) map[string]any {
	return map[string]any{
		"code":      code,
		"expiresAt": expiresAt,
	}
}

func pairingServiceApproveResult(user channels.ChannelUser) map[string]any {
	return map[string]any{
		"success": true,
		"user":    user,
	}
}

func pairingServiceErrorResult(message string) map[string]any {
	return map[string]any{
		"success": false,
		"error":   message,
	}
}

func pairingServicePairingRequestPtr(request channels.ChannelPairingRequest) *channels.ChannelPairingRequest {
	cloned := request
	return &cloned
}

func pairingServiceCloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}

func pairingServiceRandomHexSuffix() string {
	randomBytes := make([]byte, 4)
	if _, err := rand.Read(randomBytes); err != nil {
		return fmt.Sprintf("%06x", time.Now().UnixNano()&0xffffff)
	}

	return hex.EncodeToString(randomBytes)[:6]
}

func pairingServiceIsNil(value any) bool {
	if value == nil {
		return true
	}

	current := reflect.ValueOf(value)
	switch current.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return current.IsNil()
	default:
		return false
	}
}

func pairingServiceRecoveredError(recovered any) error {
	if err, ok := recovered.(error); ok {
		return err
	}

	return fmt.Errorf("%v", recovered)
}

func pairingServiceTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
