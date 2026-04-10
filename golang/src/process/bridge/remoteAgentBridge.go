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
	neturl "net/url"
	"reflect"
	"regexp"
	"strings"
	"time"

	"ditto-golang/src/common/adapter"
	commonutils "ditto-golang/src/common/utils"
	database "ditto-golang/src/process/services/database"
	processUtils "ditto-golang/src/process/utils"
)

var _ = adapter.RemoteAgent

var remoteAgentBridgeURLSchemePattern = regexp.MustCompile(`^[a-z][a-z0-9+\-.]*://`)

// TODO(refactor-go): Wire process/agent/openclaw.GenerateIdentity() into this
// hook once golang/src/process/agent/openclaw is safe to import here without
// pulling unresolved placeholder files into the compile path.
var remoteAgentBridgeGenerateOpenClawIdentity func() (remoteAgentBridgeDeviceIdentity, error)

// TODO(refactor-go): Wire a concrete Go WebSocket client into this hook to
// mirror the 10s connection test performed by src/process/bridge/remoteAgentBridge.ts.
var remoteAgentBridgeTestConnection func(
	input remoteAgentBridgeTestConnectionInput,
) (remoteAgentBridgeTestConnectionResult, error)

// TODO(refactor-go): Wire process/agent/openclaw.OpenClawGatewayConnection
// into this hook once golang/src/process/agent/openclaw/OpenClawGatewayConnection.go
// exposes a stable exported entry point.
var remoteAgentBridgeOpenClawHandshake func(
	input remoteAgentBridgeOpenClawHandshakeInput,
) (remoteAgentBridgeHandshakeResult, error)

func init() {
	processUtils.RegisterInitBridgeStandaloneRemoteAgentBridge(func() {
		InitRemoteAgentBridge()
	})
}

type remoteAgentBridgeDeviceIdentity struct {
	DeviceID      string
	PublicKeyPEM  string
	PrivateKeyPEM string
}

type remoteAgentBridgeValidatedWebSocketURL struct {
	URL string
}

type remoteAgentBridgeGetRequest struct {
	ID string `json:"id"`
}

type remoteAgentBridgeUpdateRequest struct {
	ID      string         `json:"id"`
	Updates map[string]any `json:"updates"`
}

type remoteAgentBridgeTestConnectionRequest struct {
	URL           string  `json:"url"`
	AuthType      string  `json:"authType"`
	AuthToken     *string `json:"authToken,omitempty"`
	AllowInsecure *bool   `json:"allowInsecure,omitempty"`
}

type remoteAgentBridgeTestConnectionInput struct {
	URL           string
	AuthType      string
	AuthToken     *string
	AllowInsecure bool
}

type remoteAgentBridgeTestConnectionResult struct {
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

type remoteAgentBridgeHandshakeRequest struct {
	ID string `json:"id"`
}

type remoteAgentBridgeHandshakeResult struct {
	Status string  `json:"status"`
	Error  *string `json:"error,omitempty"`
}

type remoteAgentBridgeOpenClawHandshakeInput struct {
	AgentID  string
	Agent    adapter.RemoteAgentConfig
	Database any
}

// InitRemoteAgentBridge mirrors src/process/bridge/remoteAgentBridge.ts.
func InitRemoteAgentBridge() {
	remoteAgentBridgeRegisterMirrorProvider[struct{}, []adapter.RemoteAgentConfig](
		adapter.RemoteAgent.List,
		func(_ struct{}) ([]adapter.RemoteAgentConfig, error) {
			db, err := remoteAgentBridgeSafeGetDatabase()
			if err != nil {
				return nil, err
			}

			return remoteAgentBridgeListRemoteAgents(db)
		},
	)

	remoteAgentBridgeRegisterMirrorProvider[remoteAgentBridgeGetRequest, *adapter.RemoteAgentConfig](
		adapter.RemoteAgent.Get,
		func(request remoteAgentBridgeGetRequest) (*adapter.RemoteAgentConfig, error) {
			db, err := remoteAgentBridgeSafeGetDatabase()
			if err != nil {
				return nil, err
			}

			return remoteAgentBridgeGetRemoteAgent(db, request.ID)
		},
	)

	remoteAgentBridgeRegisterMirrorProvider[adapter.RemoteAgentInput, adapter.RemoteAgentConfig](
		adapter.RemoteAgent.Create,
		func(input adapter.RemoteAgentInput) (adapter.RemoteAgentConfig, error) {
			db, err := remoteAgentBridgeSafeGetDatabase()
			if err != nil {
				return nil, err
			}

			now := time.Now().UnixMilli()
			deviceIdentity, err := remoteAgentBridgeResolveCreateIdentity(input)
			if err != nil {
				return nil, err
			}

			config := remoteAgentBridgeCloneRemoteAgentInput(input)
			config["id"] = commonutils.UUID()
			config["deviceId"] = remoteAgentBridgeStringOrNil(deviceIdentity.DeviceID)
			config["devicePublicKey"] = remoteAgentBridgeStringOrNil(deviceIdentity.PublicKeyPEM)
			config["devicePrivateKey"] = remoteAgentBridgeStringOrNil(deviceIdentity.PrivateKeyPEM)
			config["status"] = "unknown"
			config["createdAt"] = now
			config["updatedAt"] = now

			result, err := remoteAgentBridgeCallMethod(db, "CreateRemoteAgent", config)
			if err != nil {
				return nil, err
			}

			if !remoteAgentBridgeResultSuccess(result) || !remoteAgentBridgeValueExists(remoteAgentBridgeResultData(result)) {
				message := remoteAgentBridgeValueToString(remoteAgentBridgeResultError(result))
				if message == "" {
					message = "Failed to create remote agent"
				}
				return nil, fmt.Errorf("%s", message)
			}

			created, ok := remoteAgentBridgeDecodeJSONCompatible[adapter.RemoteAgentConfig](
				remoteAgentBridgeResultData(result),
			)
			if !ok {
				return nil, remoteAgentBridgeTodo("decode createRemoteAgent() result data")
			}

			return created, nil
		},
	)

	remoteAgentBridgeRegisterMirrorProvider[remoteAgentBridgeUpdateRequest, bool](
		adapter.RemoteAgent.Update,
		func(request remoteAgentBridgeUpdateRequest) (bool, error) {
			db, err := remoteAgentBridgeSafeGetDatabase()
			if err != nil {
				return false, err
			}

			dbUpdates := map[string]any{}
			remoteAgentBridgeCopyUpdateIfPresent(dbUpdates, request.Updates, "name", "name")
			remoteAgentBridgeCopyUpdateIfPresent(dbUpdates, request.Updates, "protocol", "protocol")
			remoteAgentBridgeCopyUpdateIfPresent(dbUpdates, request.Updates, "url", "url")
			remoteAgentBridgeCopyUpdateIfPresent(dbUpdates, request.Updates, "authType", "auth_type")
			remoteAgentBridgeCopyUpdateIfPresent(dbUpdates, request.Updates, "authToken", "auth_token")
			remoteAgentBridgeCopyUpdateIfPresent(dbUpdates, request.Updates, "avatar", "avatar")
			remoteAgentBridgeCopyUpdateIfPresent(dbUpdates, request.Updates, "description", "description")

			if allowInsecure, ok := request.Updates["allowInsecure"]; ok {
				if remoteAgentBridgeBoolFromAny(allowInsecure) {
					dbUpdates["allow_insecure"] = 1
				} else {
					dbUpdates["allow_insecure"] = 0
				}
			}

			result, err := remoteAgentBridgeCallMethod(db, "UpdateRemoteAgent", request.ID, dbUpdates)
			if err != nil {
				return false, err
			}

			return remoteAgentBridgeResultSuccess(result), nil
		},
	)

	remoteAgentBridgeRegisterMirrorProvider[remoteAgentBridgeGetRequest, bool](
		adapter.RemoteAgent.Delete,
		func(request remoteAgentBridgeGetRequest) (bool, error) {
			db, err := remoteAgentBridgeSafeGetDatabase()
			if err != nil {
				return false, err
			}

			result, err := remoteAgentBridgeCallMethod(db, "DeleteRemoteAgent", request.ID)
			if err != nil {
				return false, err
			}

			return remoteAgentBridgeResultSuccess(result), nil
		},
	)

	remoteAgentBridgeRegisterMirrorProvider[
		remoteAgentBridgeTestConnectionRequest,
		remoteAgentBridgeTestConnectionResult,
	](
		adapter.RemoteAgent.TestConnection,
		func(request remoteAgentBridgeTestConnectionRequest) (remoteAgentBridgeTestConnectionResult, error) {
			validated, err := remoteAgentBridgeValidateWebSocketURL(request.URL)
			if err != nil {
				return remoteAgentBridgeTestConnectionResult{
					Success: false,
					Error:   remoteAgentBridgeStringPointer(err.Error()),
				}, nil
			}

			if remoteAgentBridgeTestConnection == nil {
				message := remoteAgentBridgeTodo(
					"wire WebSocket client for remote-agent.test-connection",
				).Error()
				return remoteAgentBridgeTestConnectionResult{
					Success: false,
					Error:   &message,
				}, nil
			}

			result, testErr := remoteAgentBridgeTestConnection(remoteAgentBridgeTestConnectionInput{
				URL:           validated.URL,
				AuthType:      request.AuthType,
				AuthToken:     request.AuthToken,
				AllowInsecure: remoteAgentBridgeBoolValue(request.AllowInsecure),
			})
			if testErr != nil {
				message := testErr.Error()
				return remoteAgentBridgeTestConnectionResult{
					Success: false,
					Error:   &message,
				}, nil
			}

			return result, nil
		},
	)

	remoteAgentBridgeRegisterMirrorProvider[
		remoteAgentBridgeHandshakeRequest,
		remoteAgentBridgeHandshakeResult,
	](
		adapter.RemoteAgent.Handshake,
		func(request remoteAgentBridgeHandshakeRequest) (remoteAgentBridgeHandshakeResult, error) {
			log.Printf("[RemoteAgent] handshake start, agentId: %s", request.ID)

			db, err := remoteAgentBridgeSafeGetDatabase()
			if err != nil {
				return remoteAgentBridgeHandshakeResult{}, err
			}

			agent, err := remoteAgentBridgeGetRemoteAgent(db, request.ID)
			if err != nil {
				return remoteAgentBridgeHandshakeResult{}, err
			}
			if agent == nil {
				log.Printf("[RemoteAgent] handshake abort: agent not found")
				return remoteAgentBridgeHandshakeResult{
					Status: "error",
					Error:  remoteAgentBridgeStringPointer("Remote agent not found"),
				}, nil
			}

			if remoteAgentBridgeMapString(*agent, "protocol") != "openclaw" {
				return remoteAgentBridgeHandshakeResult{Status: "ok"}, nil
			}

			log.Printf(
				"[RemoteAgent] handshake connecting to %s hasDeviceToken: %t",
				remoteAgentBridgeMapString(*agent, "url"),
				remoteAgentBridgeValueExists(remoteAgentBridgeMapValue(*agent, "deviceToken")),
			)

			if remoteAgentBridgeOpenClawHandshake == nil {
				message := remoteAgentBridgeTodo(
					"wire process/agent/openclaw.OpenClawGatewayConnection before using remote-agent.handshake",
				).Error()
				return remoteAgentBridgeHandshakeResult{
					Status: "error",
					Error:  &message,
				}, nil
			}

			result, handshakeErr := remoteAgentBridgeOpenClawHandshake(remoteAgentBridgeOpenClawHandshakeInput{
				AgentID:  request.ID,
				Agent:    *agent,
				Database: db,
			})
			if handshakeErr != nil {
				message := handshakeErr.Error()
				return remoteAgentBridgeHandshakeResult{
					Status: "error",
					Error:  &message,
				}, nil
			}

			return result, nil
		},
	)
}

func remoteAgentBridgeValidateWebSocketURL(rawURL string) (remoteAgentBridgeValidatedWebSocketURL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return remoteAgentBridgeValidatedWebSocketURL{}, fmt.Errorf("Invalid URL")
	}

	normalized := trimmed
	if !remoteAgentBridgeURLSchemePattern.MatchString(trimmed) {
		normalized = "ws://" + trimmed
	}

	parsed, err := neturl.Parse(normalized)
	if err != nil || parsed == nil || parsed.Scheme == "" || parsed.Host == "" {
		return remoteAgentBridgeValidatedWebSocketURL{}, fmt.Errorf("Invalid URL")
	}

	if parsed.Scheme != "ws" && parsed.Scheme != "wss" {
		return remoteAgentBridgeValidatedWebSocketURL{}, fmt.Errorf(
			"Unsupported protocol: %s:",
			parsed.Scheme,
		)
	}

	return remoteAgentBridgeValidatedWebSocketURL{URL: parsed.String()}, nil
}

func remoteAgentBridgeResolveCreateIdentity(
	input adapter.RemoteAgentInput,
) (remoteAgentBridgeDeviceIdentity, error) {
	if remoteAgentBridgeMapString(input, "protocol") != "openclaw" {
		return remoteAgentBridgeDeviceIdentity{}, nil
	}

	if remoteAgentBridgeGenerateOpenClawIdentity == nil {
		return remoteAgentBridgeDeviceIdentity{}, remoteAgentBridgeTodo(
			"wire process/agent/openclaw.GenerateIdentity() before creating openclaw remote agents",
		)
	}

	return remoteAgentBridgeGenerateOpenClawIdentity()
}

func remoteAgentBridgeListRemoteAgents(db any) ([]adapter.RemoteAgentConfig, error) {
	result, err := remoteAgentBridgeCallMethod(db, "GetRemoteAgents")
	if err != nil {
		return nil, err
	}

	if remoteAgentBridgeIsNil(result) {
		return []adapter.RemoteAgentConfig{}, nil
	}

	items, ok := remoteAgentBridgeDecodeJSONCompatible[[]adapter.RemoteAgentConfig](result)
	if !ok {
		return nil, remoteAgentBridgeTodo("decode getRemoteAgents() result")
	}

	return items, nil
}

func remoteAgentBridgeGetRemoteAgent(
	db any,
	id string,
) (*adapter.RemoteAgentConfig, error) {
	result, err := remoteAgentBridgeCallMethod(db, "GetRemoteAgent", id)
	if err != nil {
		return nil, err
	}

	if remoteAgentBridgeIsNil(result) {
		return nil, nil
	}

	config, ok := remoteAgentBridgeDecodeJSONCompatible[adapter.RemoteAgentConfig](result)
	if !ok {
		return nil, remoteAgentBridgeTodo("decode getRemoteAgent(%q) result", id)
	}

	return &config, nil
}

func remoteAgentBridgeCloneRemoteAgentInput(
	input adapter.RemoteAgentInput,
) adapter.RemoteAgentConfig {
	if input == nil {
		return adapter.RemoteAgentConfig{}
	}

	cloned := make(adapter.RemoteAgentConfig, len(input)+6)
	for key, value := range input {
		cloned[key] = value
	}

	return cloned
}

func remoteAgentBridgeCopyUpdateIfPresent(
	target map[string]any,
	updates map[string]any,
	sourceKey string,
	targetKey string,
) {
	if updates == nil {
		return
	}

	if value, ok := updates[sourceKey]; ok {
		target[targetKey] = value
	}
}

func remoteAgentBridgeGetDatabase() any {
	db, err := database.GetDatabase()
	if err != nil {
		panic(err)
	}

	return db
}

func remoteAgentBridgeSafeGetDatabase() (_ any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = remoteAgentBridgeRecoveredError(recovered)
		}
	}()

	database := remoteAgentBridgeGetDatabase()
	if remoteAgentBridgeIsNil(database) {
		return nil, remoteAgentBridgeTodo("process/services/database.GetDatabase() returned <nil>")
	}

	return database, nil
}

func remoteAgentBridgeRegisterMirrorProvider[Request any, Response any](
	provider any,
	handler func(request Request) (Response, error),
) {
	remoteAgentBridgeRegisterCustomProvider(
		provider,
		func(requestValue reflect.Value) (any, error) {
			return remoteAgentBridgeDecodeReflectValue[Request](requestValue)
		},
		func(request any) (any, error) {
			typedRequest, _ := request.(Request)
			return handler(typedRequest)
		},
	)
}

func remoteAgentBridgeRegisterCustomProvider(
	provider any,
	decode func(requestValue reflect.Value) (any, error),
	handler func(request any) (any, error),
) {
	providerValue := reflect.ValueOf(provider)
	providerMethod := providerValue.MethodByName("Provider")
	if !providerMethod.IsValid() {
		panic(remoteAgentBridgeTodo("wire provider registration on %T", provider))
	}

	providerMethodType := providerMethod.Type()
	if providerMethodType.NumIn() != 1 {
		panic(remoteAgentBridgeTodo("unexpected Provider signature on %T", provider))
	}

	handlerType := providerMethodType.In(0)
	if handlerType.Kind() != reflect.Func || handlerType.NumIn() != 1 || handlerType.NumOut() != 2 {
		panic(remoteAgentBridgeTodo("unexpected provider handler shape on %T", provider))
	}

	bridgedHandler := reflect.MakeFunc(handlerType, func(arguments []reflect.Value) []reflect.Value {
		var request any
		var err error

		if len(arguments) > 0 && decode != nil {
			request, err = decode(arguments[0])
		}

		var response any
		if err == nil {
			response, err = handler(request)
		}

		outputValue := reflect.Zero(handlerType.Out(0))
		if err == nil {
			outputValue, err = remoteAgentBridgeConvertToReflectValue(response, handlerType.Out(0))
		}

		errorValue := reflect.Zero(handlerType.Out(1))
		if err != nil {
			errorValue = reflect.ValueOf(err).Convert(handlerType.Out(1))
		}

		return []reflect.Value{outputValue, errorValue}
	})

	providerMethod.Call([]reflect.Value{bridgedHandler})
}

func remoteAgentBridgeDecodeReflectValue[T any](value reflect.Value) (T, error) {
	var result T

	for value.IsValid() && value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return result, nil
		}
		value = value.Elem()
	}

	if !value.IsValid() {
		return result, nil
	}

	content, err := json.Marshal(value.Interface())
	if err != nil {
		return result, err
	}

	if string(content) == "null" {
		return result, nil
	}

	if err := json.Unmarshal(content, &result); err != nil {
		return result, err
	}

	return result, nil
}

func remoteAgentBridgeConvertToReflectValue(source any, targetType reflect.Type) (reflect.Value, error) {
	if source == nil {
		return reflect.Zero(targetType), nil
	}

	sourceValue := reflect.ValueOf(source)
	if sourceValue.IsValid() && sourceValue.Type().AssignableTo(targetType) {
		return sourceValue, nil
	}

	if sourceValue.IsValid() &&
		sourceValue.Type().ConvertibleTo(targetType) &&
		targetType.Kind() != reflect.Struct &&
		targetType.Kind() != reflect.Slice &&
		targetType.Kind() != reflect.Map {
		return sourceValue.Convert(targetType), nil
	}

	content, err := json.Marshal(source)
	if err != nil {
		return reflect.Zero(targetType), err
	}

	targetPointer := reflect.New(targetType)
	if !targetPointer.CanInterface() {
		return reflect.Zero(targetType), fmt.Errorf(
			"target type %s cannot be interfaced",
			targetType.String(),
		)
	}

	if err := json.Unmarshal(content, targetPointer.Interface()); err != nil {
		return reflect.Zero(targetType), err
	}

	return targetPointer.Elem(), nil
}

func remoteAgentBridgeCallMethod(target any, methodName string, args ...any) (any, error) {
	if remoteAgentBridgeIsNil(target) {
		return nil, remoteAgentBridgeTodo("cannot call %s on <nil>", methodName)
	}

	targetValue := reflect.ValueOf(target)
	method := targetValue.MethodByName(methodName)
	if !method.IsValid() && targetValue.Kind() != reflect.Pointer && targetValue.CanAddr() {
		method = targetValue.Addr().MethodByName(methodName)
	}

	if !method.IsValid() {
		return nil, remoteAgentBridgeTodo("method %s is not available on %T", methodName, target)
	}

	callArgs, err := remoteAgentBridgeBuildCallArgs(method.Type(), args)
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

func remoteAgentBridgeBuildCallArgs(methodType reflect.Type, args []any) ([]reflect.Value, error) {
	if methodType.IsVariadic() {
		return nil, remoteAgentBridgeTodo("variadic external methods are not supported")
	}

	if len(args) != methodType.NumIn() {
		return nil, remoteAgentBridgeTodo("expected %d args, got %d", methodType.NumIn(), len(args))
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

		converted, ok := remoteAgentBridgeJSONConvert(argument, paramType)
		if !ok {
			return nil, remoteAgentBridgeTodo(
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

func remoteAgentBridgeJSONConvert(value any, targetType reflect.Type) (reflect.Value, bool) {
	if targetType.Kind() == reflect.Interface {
		return reflect.ValueOf(value), true
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return reflect.Value{}, false
	}

	target := reflect.New(targetType)
	if err := json.Unmarshal(raw, target.Interface()); err != nil {
		return reflect.Value{}, false
	}

	if targetType.Kind() == reflect.Pointer {
		return target, true
	}

	return target.Elem(), true
}

func remoteAgentBridgeDecodeJSONCompatible[T any](value any) (T, bool) {
	var decoded T
	if value == nil {
		return decoded, false
	}

	bytes, err := json.Marshal(value)
	if err != nil {
		return decoded, false
	}

	if err := json.Unmarshal(bytes, &decoded); err != nil {
		return decoded, false
	}

	return decoded, true
}

func remoteAgentBridgeResultSuccess(result any) bool {
	successValue, ok := remoteAgentBridgeValueAsBool(remoteAgentBridgeLookupValue(result, "success", "Success"))
	if ok {
		return successValue
	}

	return remoteAgentBridgeValueExists(remoteAgentBridgeResultData(result))
}

func remoteAgentBridgeResultData(result any) any {
	data := remoteAgentBridgeLookupValue(result, "data", "Data")
	if remoteAgentBridgeValueExists(data) {
		return data
	}

	return result
}

func remoteAgentBridgeResultError(result any) any {
	if value := remoteAgentBridgeLookupValue(
		result,
		"error",
		"Error",
		"message",
		"Message",
	); remoteAgentBridgeValueExists(value) {
		return value
	}

	return nil
}

func remoteAgentBridgeLookupValue(value any, keys ...string) any {
	lookup := remoteAgentBridgeLookupReflectValue(reflect.ValueOf(value), keys...)
	if !lookup.IsValid() || !lookup.CanInterface() {
		return nil
	}

	return lookup.Interface()
}

func remoteAgentBridgeLookupReflectValue(value reflect.Value, keys ...string) reflect.Value {
	value = remoteAgentBridgeIndirect(value)
	if !value.IsValid() {
		return reflect.Value{}
	}

	for _, key := range keys {
		switch value.Kind() {
		case reflect.Map:
			iter := value.MapRange()
			for iter.Next() {
				if iter.Key().Kind() != reflect.String {
					continue
				}
				if strings.EqualFold(iter.Key().String(), key) {
					return iter.Value()
				}
			}
		case reflect.Struct:
			if field := remoteAgentBridgeStructField(value, key); field.IsValid() {
				return field
			}
		}
	}

	return reflect.Value{}
}

func remoteAgentBridgeStructField(value reflect.Value, key string) reflect.Value {
	valueType := value.Type()
	for index := 0; index < value.NumField(); index++ {
		fieldType := valueType.Field(index)
		fieldValue := value.Field(index)

		if fieldType.Anonymous {
			if nested := remoteAgentBridgeLookupReflectValue(fieldValue, key); nested.IsValid() {
				return nested
			}
		}

		if strings.EqualFold(fieldType.Name, key) ||
			strings.EqualFold(remoteAgentBridgeJSONFieldName(fieldType.Tag.Get("json")), key) {
			return fieldValue
		}
	}

	return reflect.Value{}
}

func remoteAgentBridgeIndirect(value reflect.Value) reflect.Value {
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return reflect.Value{}
		}
		value = value.Elem()
	}

	return value
}

func remoteAgentBridgeJSONFieldName(tag string) string {
	if tag == "" {
		return ""
	}

	if index := strings.Index(tag, ","); index >= 0 {
		return tag[:index]
	}

	return tag
}

func remoteAgentBridgeMapValue(values map[string]any, keys ...string) any {
	for _, key := range keys {
		for existingKey, value := range values {
			if strings.EqualFold(existingKey, key) {
				return value
			}
		}
	}

	return nil
}

func remoteAgentBridgeMapString(values map[string]any, keys ...string) string {
	return remoteAgentBridgeValueToString(remoteAgentBridgeMapValue(values, keys...))
}

func remoteAgentBridgeValueAsBool(value any) (bool, bool) {
	switch typed := value.(type) {
	case bool:
		return typed, true
	case *bool:
		if typed == nil {
			return false, false
		}
		return *typed, true
	default:
		return false, false
	}
}

func remoteAgentBridgeBoolFromAny(value any) bool {
	if result, ok := remoteAgentBridgeValueAsBool(value); ok {
		return result
	}

	switch typed := value.(type) {
	case int:
		return typed != 0
	case int64:
		return typed != 0
	case float64:
		return typed != 0
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "true")
	default:
		return false
	}
}

func remoteAgentBridgeValueToString(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case *string:
		if typed == nil {
			return ""
		}
		return strings.TrimSpace(*typed)
	case error:
		return strings.TrimSpace(typed.Error())
	default:
		return ""
	}
}

func remoteAgentBridgeStringOrNil(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}

	return value
}

func remoteAgentBridgeStringPointer(value string) *string {
	if value == "" {
		return nil
	}

	return &value
}

func remoteAgentBridgeBoolValue(value *bool) bool {
	return value != nil && *value
}

func remoteAgentBridgeValueExists(value any) bool {
	if value == nil {
		return false
	}

	current := reflect.ValueOf(value)
	if !current.IsValid() {
		return false
	}

	switch current.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func:
		return !current.IsNil()
	default:
		return true
	}
}

func remoteAgentBridgeIsNil(value any) bool {
	if value == nil {
		return true
	}

	current := reflect.ValueOf(value)
	if !current.IsValid() {
		return true
	}

	switch current.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func:
		return current.IsNil()
	default:
		return false
	}
}

func remoteAgentBridgeRecoveredError(recovered any) error {
	switch typed := recovered.(type) {
	case error:
		return typed
	case string:
		return fmt.Errorf("%s", typed)
	default:
		return fmt.Errorf("%v", typed)
	}
}

func remoteAgentBridgeTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
