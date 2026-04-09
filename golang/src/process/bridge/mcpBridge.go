/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"encoding/json"
	"fmt"
	"reflect"

	"ditto-golang/src/common/adapter"
)

// Temporary injection points for the Go mirrors of:
// - src/process/services/mcpServices/McpService.ts
// - src/process/services/mcpServices/McpOAuthService.ts
//
// This bridge intentionally keeps only the direct IPC registration and service
// call edges from src/process/bridge/mcpBridge.ts.
var (
	mcpBridgeMcpServiceGetAgentMcpConfigs           func([]mcpBridgeAgentDescriptor) ([]mcpBridgeAgentConfigGroup, error)
	mcpBridgeMcpServiceTestMcpConnection            func(adapter.IMcpServer) (mcpBridgeTestConnectionResult, error)
	mcpBridgeMcpServiceSyncMcpToAgents              func([]adapter.IMcpServer, []mcpBridgeAgentDescriptor) (mcpBridgeSyncResult, error)
	mcpBridgeMcpServiceRemoveMcpFromAgents          func(string, []mcpBridgeAgentDescriptor) (mcpBridgeSyncResult, error)
	mcpBridgeMcpOAuthServiceCheckOAuthStatus        func(adapter.IMcpServer) (mcpBridgeOAuthStatusResult, error)
	mcpBridgeMcpOAuthServiceLogin                   func(adapter.IMcpServer, any) (mcpBridgeOAuthLoginResult, error)
	mcpBridgeMcpOAuthServiceLogout                  func(string) error
	mcpBridgeMcpOAuthServiceGetAuthenticatedServers func() ([]string, error)
)

type mcpBridgeAgentDescriptor struct {
	Backend adapter.AcpBackend `json:"backend"`
	Name    string             `json:"name"`
	CLIPath *string            `json:"cliPath,omitempty"`
}

type mcpBridgeAgentConfigGroup struct {
	Source  adapter.McpSource    `json:"source"`
	Servers []adapter.IMcpServer `json:"servers"`
}

type mcpBridgeToolInfo struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
}

type mcpBridgeTestConnectionResult struct {
	Success         bool                `json:"success"`
	Tools           []mcpBridgeToolInfo `json:"tools,omitempty"`
	Error           *string             `json:"error,omitempty"`
	NeedsAuth       *bool               `json:"needsAuth,omitempty"`
	AuthMethod      *string             `json:"authMethod,omitempty"`
	WWWAuthenticate *string             `json:"wwwAuthenticate,omitempty"`
}

type mcpBridgeSyncToAgentsRequest struct {
	McpServers []adapter.IMcpServer       `json:"mcpServers"`
	Agents     []mcpBridgeAgentDescriptor `json:"agents"`
}

type mcpBridgeRemoveFromAgentsRequest struct {
	McpServerName string                     `json:"mcpServerName"`
	Agents        []mcpBridgeAgentDescriptor `json:"agents"`
}

type mcpBridgeSyncResult struct {
	Success bool                      `json:"success"`
	Results []mcpBridgeSyncResultItem `json:"results"`
}

type mcpBridgeSyncResultItem struct {
	Agent   string  `json:"agent"`
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

type mcpBridgeOAuthStatusResult struct {
	IsAuthenticated bool    `json:"isAuthenticated"`
	NeedsLogin      bool    `json:"needsLogin"`
	Error           *string `json:"error,omitempty"`
}

type mcpBridgeOAuthLoginRequest struct {
	Server adapter.IMcpServer `json:"server"`
	Config any                `json:"config,omitempty"`
}

type mcpBridgeOAuthLoginResult struct {
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

// InitMcpBridge mirrors src/process/bridge/mcpBridge.ts.
func InitMcpBridge() {
	mcpBridgeRegisterMirrorProvider[[]mcpBridgeAgentDescriptor, adapter.IBridgeResponse[[]mcpBridgeAgentConfigGroup]](
		adapter.McpService.GetAgentMcpConfigs,
		func(request []mcpBridgeAgentDescriptor) (adapter.IBridgeResponse[[]mcpBridgeAgentConfigGroup], error) {
			result, err := mcpBridgeGetAgentMcpConfigs(request)
			if err != nil {
				return mcpBridgeFailureResponse[[]mcpBridgeAgentConfigGroup](
					err,
					"Unknown error getting MCP configs",
				), nil
			}

			return mcpBridgeSuccessResponse(result), nil
		},
	)

	mcpBridgeRegisterMirrorProvider[adapter.IMcpServer, adapter.IBridgeResponse[mcpBridgeTestConnectionResult]](
		adapter.McpService.TestMcpConnection,
		func(request adapter.IMcpServer) (adapter.IBridgeResponse[mcpBridgeTestConnectionResult], error) {
			result, err := mcpBridgeTestMcpConnection(request)
			if err != nil {
				return mcpBridgeFailureResponse[mcpBridgeTestConnectionResult](
					err,
					"Unknown error testing MCP connection",
				), nil
			}

			return mcpBridgeSuccessResponse(result), nil
		},
	)

	mcpBridgeRegisterMirrorProvider[mcpBridgeSyncToAgentsRequest, adapter.IBridgeResponse[mcpBridgeSyncResult]](
		adapter.McpService.SyncMcpToAgents,
		func(request mcpBridgeSyncToAgentsRequest) (adapter.IBridgeResponse[mcpBridgeSyncResult], error) {
			result, err := mcpBridgeSyncMcpToAgents(request.McpServers, request.Agents)
			if err != nil {
				return mcpBridgeFailureResponse[mcpBridgeSyncResult](
					err,
					"Unknown error syncing MCP to agents",
				), nil
			}

			return mcpBridgeSuccessResponse(result), nil
		},
	)

	mcpBridgeRegisterMirrorProvider[mcpBridgeRemoveFromAgentsRequest, adapter.IBridgeResponse[mcpBridgeSyncResult]](
		adapter.McpService.RemoveMcpFromAgents,
		func(request mcpBridgeRemoveFromAgentsRequest) (adapter.IBridgeResponse[mcpBridgeSyncResult], error) {
			result, err := mcpBridgeRemoveMcpFromAgents(request.McpServerName, request.Agents)
			if err != nil {
				return mcpBridgeFailureResponse[mcpBridgeSyncResult](
					err,
					"Unknown error removing MCP from agents",
				), nil
			}

			return mcpBridgeSuccessResponse(result), nil
		},
	)

	mcpBridgeRegisterMirrorProvider[adapter.IMcpServer, adapter.IBridgeResponse[mcpBridgeOAuthStatusResult]](
		adapter.McpService.CheckOAuthStatus,
		func(request adapter.IMcpServer) (adapter.IBridgeResponse[mcpBridgeOAuthStatusResult], error) {
			result, err := mcpBridgeCheckOAuthStatus(request)
			if err != nil {
				return mcpBridgeFailureResponse[mcpBridgeOAuthStatusResult](
					err,
					"Unknown error checking OAuth status",
				), nil
			}

			return mcpBridgeSuccessResponse(result), nil
		},
	)

	mcpBridgeRegisterMirrorProvider[mcpBridgeOAuthLoginRequest, adapter.IBridgeResponse[mcpBridgeOAuthLoginResult]](
		adapter.McpService.LoginMcpOAuth,
		func(request mcpBridgeOAuthLoginRequest) (adapter.IBridgeResponse[mcpBridgeOAuthLoginResult], error) {
			result, err := mcpBridgeLoginMcpOAuth(request.Server, request.Config)
			if err != nil {
				return mcpBridgeFailureResponse[mcpBridgeOAuthLoginResult](
					err,
					"Unknown error during OAuth login",
				), nil
			}

			return mcpBridgeSuccessResponse(result), nil
		},
	)

	mcpBridgeRegisterMirrorProvider[string, adapter.IBridgeResponse[struct{}]](
		adapter.McpService.LogoutMcpOAuth,
		func(request string) (adapter.IBridgeResponse[struct{}], error) {
			if err := mcpBridgeLogoutMcpOAuth(request); err != nil {
				return mcpBridgeFailureResponse[struct{}](
					err,
					"Unknown error during OAuth logout",
				), nil
			}

			return adapter.IBridgeResponse[struct{}]{Success: true}, nil
		},
	)

	mcpBridgeRegisterMirrorProvider[struct{}, adapter.IBridgeResponse[[]string]](
		adapter.McpService.GetAuthenticatedServers,
		func(struct{}) (adapter.IBridgeResponse[[]string], error) {
			result, err := mcpBridgeGetAuthenticatedServers()
			if err != nil {
				return mcpBridgeFailureResponse[[]string](
					err,
					"Unknown error getting authenticated servers",
				), nil
			}

			return mcpBridgeSuccessResponse(result), nil
		},
	)
}

func mcpBridgeGetAgentMcpConfigs(
	agents []mcpBridgeAgentDescriptor,
) ([]mcpBridgeAgentConfigGroup, error) {
	if mcpBridgeMcpServiceGetAgentMcpConfigs == nil {
		return nil, mcpBridgeTodo(
			"wire process/services/mcpServices/McpService.getAgentMcpConfigs() before using mcp.get-agent-configs",
		)
	}

	return mcpBridgeMcpServiceGetAgentMcpConfigs(agents)
}

func mcpBridgeTestMcpConnection(
	server adapter.IMcpServer,
) (mcpBridgeTestConnectionResult, error) {
	if mcpBridgeMcpServiceTestMcpConnection == nil {
		return mcpBridgeTestConnectionResult{}, mcpBridgeTodo(
			"wire process/services/mcpServices/McpService.testMcpConnection() before using mcp.test-connection",
		)
	}

	return mcpBridgeMcpServiceTestMcpConnection(server)
}

func mcpBridgeSyncMcpToAgents(
	mcpServers []adapter.IMcpServer,
	agents []mcpBridgeAgentDescriptor,
) (mcpBridgeSyncResult, error) {
	if mcpBridgeMcpServiceSyncMcpToAgents == nil {
		return mcpBridgeSyncResult{}, mcpBridgeTodo(
			"wire process/services/mcpServices/McpService.syncMcpToAgents() before using mcp.sync-to-agents",
		)
	}

	return mcpBridgeMcpServiceSyncMcpToAgents(mcpServers, agents)
}

func mcpBridgeRemoveMcpFromAgents(
	mcpServerName string,
	agents []mcpBridgeAgentDescriptor,
) (mcpBridgeSyncResult, error) {
	if mcpBridgeMcpServiceRemoveMcpFromAgents == nil {
		return mcpBridgeSyncResult{}, mcpBridgeTodo(
			"wire process/services/mcpServices/McpService.removeMcpFromAgents() before using mcp.remove-from-agents",
		)
	}

	return mcpBridgeMcpServiceRemoveMcpFromAgents(mcpServerName, agents)
}

func mcpBridgeCheckOAuthStatus(
	server adapter.IMcpServer,
) (mcpBridgeOAuthStatusResult, error) {
	if mcpBridgeMcpOAuthServiceCheckOAuthStatus == nil {
		return mcpBridgeOAuthStatusResult{}, mcpBridgeTodo(
			"wire process/services/mcpServices/McpOAuthService.checkOAuthStatus() before using mcp.check-oauth-status",
		)
	}

	return mcpBridgeMcpOAuthServiceCheckOAuthStatus(server)
}

func mcpBridgeLoginMcpOAuth(
	server adapter.IMcpServer,
	config any,
) (mcpBridgeOAuthLoginResult, error) {
	if mcpBridgeMcpOAuthServiceLogin == nil {
		return mcpBridgeOAuthLoginResult{}, mcpBridgeTodo(
			"wire process/services/mcpServices/McpOAuthService.login() before using mcp.login-oauth",
		)
	}

	return mcpBridgeMcpOAuthServiceLogin(server, config)
}

func mcpBridgeLogoutMcpOAuth(serverName string) error {
	if mcpBridgeMcpOAuthServiceLogout == nil {
		return mcpBridgeTodo(
			"wire process/services/mcpServices/McpOAuthService.logout() before using mcp.logout-oauth",
		)
	}

	return mcpBridgeMcpOAuthServiceLogout(serverName)
}

func mcpBridgeGetAuthenticatedServers() ([]string, error) {
	if mcpBridgeMcpOAuthServiceGetAuthenticatedServers == nil {
		return nil, mcpBridgeTodo(
			"wire process/services/mcpServices/McpOAuthService.getAuthenticatedServers() before using mcp.get-authenticated-servers",
		)
	}

	return mcpBridgeMcpOAuthServiceGetAuthenticatedServers()
}

func mcpBridgeSuccessResponse[Data any](data Data) adapter.IBridgeResponse[Data] {
	return adapter.IBridgeResponse[Data]{
		Success: true,
		Data:    &data,
	}
}

func mcpBridgeFailureResponse[Data any](
	err error,
	fallbackMessage string,
) adapter.IBridgeResponse[Data] {
	msg := mcpBridgeErrorMessage(err, fallbackMessage)
	return adapter.IBridgeResponse[Data]{
		Success: false,
		Msg:     &msg,
	}
}

func mcpBridgeErrorMessage(err error, fallbackMessage string) string {
	if err != nil {
		return err.Error()
	}

	return fallbackMessage
}

func mcpBridgeRegisterMirrorProvider[Request any, Response any](
	provider any,
	handler func(request Request) (Response, error),
) {
	mcpBridgeRegisterCustomProvider(
		provider,
		func(requestValue reflect.Value) (any, error) {
			return mcpBridgeDecodeReflectValue[Request](requestValue)
		},
		func(request any) (any, error) {
			typedRequest, _ := request.(Request)
			return handler(typedRequest)
		},
	)
}

func mcpBridgeRegisterCustomProvider(
	provider any,
	decode func(requestValue reflect.Value) (any, error),
	handler func(request any) (any, error),
) {
	providerValue := reflect.ValueOf(provider)
	providerMethod := providerValue.MethodByName("Provider")
	if !providerMethod.IsValid() {
		panic(mcpBridgeTodo("wire provider registration on %T", provider))
	}

	providerMethodType := providerMethod.Type()
	if providerMethodType.NumIn() != 1 {
		panic(mcpBridgeTodo("unexpected Provider signature on %T", provider))
	}

	handlerType := providerMethodType.In(0)
	if handlerType.Kind() != reflect.Func || handlerType.NumIn() != 1 || handlerType.NumOut() != 2 {
		panic(mcpBridgeTodo("unexpected provider handler shape on %T", provider))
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
			outputValue, err = mcpBridgeConvertToReflectValue(response, handlerType.Out(0))
		}

		errorValue := reflect.Zero(handlerType.Out(1))
		if err != nil {
			errorValue = reflect.ValueOf(err).Convert(handlerType.Out(1))
		}

		return []reflect.Value{outputValue, errorValue}
	})

	providerMethod.Call([]reflect.Value{bridgedHandler})
}

func mcpBridgeDecodeReflectValue[T any](value reflect.Value) (T, error) {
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

func mcpBridgeConvertToReflectValue(source any, targetType reflect.Type) (reflect.Value, error) {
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
		targetType.Kind() != reflect.Slice {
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

func mcpBridgeTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
