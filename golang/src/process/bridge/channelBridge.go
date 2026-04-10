/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"reflect"
	"sort"
	"strings"

	"ditto-golang/src/common/adapter"
	commonconfig "ditto-golang/src/common/config"
	channels "ditto-golang/src/process/channels"
	channelcore "ditto-golang/src/process/channels/core"
	channelpairing "ditto-golang/src/process/channels/pairing"
	processextensions "ditto-golang/src/process/extensions"
	processutils "ditto-golang/src/process/utils"
)

var _ = adapter.Channel

var channelBridgeBuiltinTypes = []string{
	"telegram",
	"lark",
	"dingtalk",
	"slack",
	"discord",
	"weixin",
}

var channelBridgeBuiltinNames = map[string]string{
	"telegram": "Telegram",
	"lark":     "Lark",
	"dingtalk": "DingTalk",
	"slack":    "Slack",
	"discord":  "Discord",
	"weixin":   "WeChat",
}

func init() {
	processutils.RegisterInitBridgeStandaloneChannelBridge(func(channelRepo any) {
		InitChannelBridge(channelRepo)
	})
}

type channelBridgeEnablePluginRequest struct {
	PluginID string         `json:"pluginId"`
	Config   map[string]any `json:"config"`
}

type channelBridgeTestExtraConfig struct {
	AppID     *string `json:"appId,omitempty"`
	AppSecret *string `json:"appSecret,omitempty"`
}

type channelBridgeTestPluginRequest struct {
	PluginID    string                        `json:"pluginId"`
	Token       string                        `json:"token"`
	ExtraConfig *channelBridgeTestExtraConfig `json:"extraConfig,omitempty"`
}

type channelBridgeTestPluginData struct {
	Success     bool    `json:"success"`
	BotUsername *string `json:"botUsername,omitempty"`
	Error       *string `json:"error,omitempty"`
}

type channelBridgeSyncSettingsRequest struct {
	Platform string                        `json:"platform"`
	Agent    channelBridgeSyncAgentConfig  `json:"agent"`
	Model    *channelBridgeSyncModelConfig `json:"model,omitempty"`
}

type channelBridgeSyncAgentConfig struct {
	Backend       string  `json:"backend"`
	CustomAgentID *string `json:"customAgentId,omitempty"`
	Name          *string `json:"name,omitempty"`
}

type channelBridgeSyncModelConfig struct {
	ID       string `json:"id"`
	UseModel string `json:"useModel"`
}

// InitChannelBridge mirrors src/process/bridge/channelBridge.ts.
//
// TODO(refactor-go): Replace channelRepo any with the canonical Go mirror of
// process/services/database.IChannelRepository once
// golang/src/process/services/database/IChannelRepository.go exposes stable
// method signatures. This file intentionally keeps repository access as a
// direct external call boundary and does not add a local shim.
func InitChannelBridge(channelRepo any) {
	log.Printf("[ChannelBridge] Initializing...")

	adapter.Channel.GetPluginStatus.Provider(func(_ struct{}) (adapter.IBridgeResponse[[]adapter.IChannelPluginStatus], error) {
		statuses, err := channelBridgeGetPluginStatuses(channelRepo)
		if err != nil {
			log.Printf("[ChannelBridge] getPluginStatus error: %v", err)
			return channelBridgeErrorResponse[[]adapter.IChannelPluginStatus](err.Error()), nil
		}

		return channelBridgeDataResponse(statuses), nil
	})

	channelBridgeRegisterMirrorProvider[
		channelBridgeEnablePluginRequest,
		adapter.IBridgeResponse[struct{}],
	](
		adapter.Channel.EnablePlugin,
		func(request channelBridgeEnablePluginRequest) (adapter.IBridgeResponse[struct{}], error) {
			manager := channelcore.GetChannelManager()
			result := manager.EnablePlugin(request.PluginID, request.Config)
			if !result.Success {
				return channelBridgeErrorResponse[struct{}](
					channelBridgeStringValue(result.Error, "Failed to enable plugin"),
				), nil
			}

			return channelBridgeSuccessResponse[struct{}](), nil
		},
	)

	adapter.Channel.DisablePlugin.Provider(func(request struct {
		PluginID string `json:"pluginId"`
	}) (adapter.IBridgeResponse[struct{}], error) {
		manager := channelcore.GetChannelManager()
		result := manager.DisablePlugin(request.PluginID)
		if !result.Success {
			return channelBridgeErrorResponse[struct{}](
				channelBridgeStringValue(result.Error, "Failed to disable plugin"),
			), nil
		}

		return channelBridgeSuccessResponse[struct{}](), nil
	})

	channelBridgeRegisterMirrorProvider[
		channelBridgeTestPluginRequest,
		adapter.IBridgeResponse[channelBridgeTestPluginData],
	](
		adapter.Channel.TestPlugin,
		func(request channelBridgeTestPluginRequest) (adapter.IBridgeResponse[channelBridgeTestPluginData], error) {
			manager := channelcore.GetChannelManager()

			var extraConfig *channelcore.ChannelManagerTestPluginConfig
			if request.ExtraConfig != nil {
				extraConfig = &channelcore.ChannelManagerTestPluginConfig{
					AppID:     request.ExtraConfig.AppID,
					AppSecret: request.ExtraConfig.AppSecret,
				}
			}

			result := manager.TestPlugin(request.PluginID, request.Token, extraConfig)
			return channelBridgeDataResponse(channelBridgeTestPluginData{
				Success:     result.Success,
				BotUsername: channelBridgeCloneStringPtr(result.BotUsername),
				Error:       channelBridgeCloneStringPtr(result.Error),
			}), nil
		},
	)

	adapter.Channel.GetPendingPairings.Provider(func(_ struct{}) (adapter.IBridgeResponse[[]adapter.IChannelPairingRequest], error) {
		items, err := channelBridgeLoadRepoSlice[adapter.IChannelPairingRequest](
			channelRepo,
			"GetPendingPairingRequests",
		)
		if err != nil {
			log.Printf("[ChannelBridge] getPendingPairings error: %v", err)
			return channelBridgeErrorResponse[[]adapter.IChannelPairingRequest](err.Error()), nil
		}

		return channelBridgeDataResponse(items), nil
	})

	adapter.Channel.ApprovePairing.Provider(func(request struct {
		Code string `json:"code"`
	}) (adapter.IBridgeResponse[struct{}], error) {
		pairingService := channelpairing.GetPairingService()
		result := pairingService.ApprovePairing(request.Code)
		if !channelBridgeResultSuccess(result) {
			return channelBridgeErrorResponse[struct{}](
				channelBridgeResultErrorMessage(result, "Failed to approve pairing"),
			), nil
		}

		log.Printf("[ChannelBridge] Approved pairing for code %s", request.Code)
		return channelBridgeSuccessResponse[struct{}](), nil
	})

	adapter.Channel.RejectPairing.Provider(func(request struct {
		Code string `json:"code"`
	}) (adapter.IBridgeResponse[struct{}], error) {
		pairingService := channelpairing.GetPairingService()
		result := pairingService.RejectPairing(request.Code)
		if !channelBridgeResultSuccess(result) {
			return channelBridgeErrorResponse[struct{}](
				channelBridgeResultErrorMessage(result, "Failed to reject pairing"),
			), nil
		}

		log.Printf("[ChannelBridge] Rejected pairing code %s", request.Code)
		return channelBridgeSuccessResponse[struct{}](), nil
	})

	adapter.Channel.GetAuthorizedUsers.Provider(func(_ struct{}) (adapter.IBridgeResponse[[]adapter.IChannelUser], error) {
		items, err := channelBridgeLoadRepoSlice[adapter.IChannelUser](
			channelRepo,
			"GetChannelUsers",
		)
		if err != nil {
			log.Printf("[ChannelBridge] getAuthorizedUsers error: %v", err)
			return channelBridgeErrorResponse[[]adapter.IChannelUser](err.Error()), nil
		}

		return channelBridgeDataResponse(items), nil
	})

	adapter.Channel.RevokeUser.Provider(func(request struct {
		UserID string `json:"userId"`
	}) (adapter.IBridgeResponse[struct{}], error) {
		if err := channelBridgeCallRepoVoid(channelRepo, "DeleteChannelUser", request.UserID); err != nil {
			log.Printf("[ChannelBridge] revokeUser error: %v", err)
			return channelBridgeErrorResponse[struct{}](err.Error()), nil
		}

		log.Printf("[ChannelBridge] Revoked user %s", request.UserID)
		return channelBridgeSuccessResponse[struct{}](), nil
	})

	adapter.Channel.GetActiveSessions.Provider(func(_ struct{}) (adapter.IBridgeResponse[[]adapter.IChannelSession], error) {
		items, err := channelBridgeLoadRepoSlice[adapter.IChannelSession](
			channelRepo,
			"GetChannelSessions",
		)
		if err != nil {
			log.Printf("[ChannelBridge] getActiveSessions error: %v", err)
			return channelBridgeErrorResponse[[]adapter.IChannelSession](err.Error()), nil
		}

		return channelBridgeDataResponse(items), nil
	})

	channelBridgeRegisterMirrorProvider[
		channelBridgeSyncSettingsRequest,
		adapter.IBridgeResponse[struct{}],
	](
		adapter.Channel.SyncChannelSettings,
		func(request channelBridgeSyncSettingsRequest) (adapter.IBridgeResponse[struct{}], error) {
			manager := channelcore.GetChannelManager()

			agentSelection := channelcore.ChannelManagerAgentSelection{
				Backend:       request.Agent.Backend,
				CustomAgentID: request.Agent.CustomAgentID,
				Name:          request.Agent.Name,
			}

			var model *commonconfig.ProviderModelSelection
			if request.Model != nil {
				model = &commonconfig.ProviderModelSelection{
					ID:       request.Model.ID,
					UseModel: request.Model.UseModel,
				}
			}

			result := manager.SyncChannelSettings(
				channels.ChannelPlatform(request.Platform),
				agentSelection,
				model,
			)
			if !result.Success {
				return channelBridgeErrorResponse[struct{}](
					channelBridgeStringValue(result.Error, "Failed to sync channel settings"),
				), nil
			}

			return channelBridgeSuccessResponse[struct{}](), nil
		},
	)

	log.Printf("[ChannelBridge] Initialized")
}

func channelBridgeGetPluginStatuses(channelRepo any) ([]adapter.IChannelPluginStatus, error) {
	dbPlugins := []channels.ChannelPluginConfig{}
	if result, err := channelBridgeCallMethod(channelRepo, "GetChannelPlugins"); err != nil {
		log.Printf(
			"[ChannelBridge] getChannelPlugins failed, proceeding with builtin-only list: %v",
			err,
		)
	} else if !channelBridgeResultSuccess(result) {
		log.Printf(
			"[ChannelBridge] getChannelPlugins failed, proceeding with builtin-only list: %s",
			channelBridgeResultErrorMessage(result, "unknown error"),
		)
	} else if decoded, ok := channelBridgeDecodeJSONValue[[]channels.ChannelPluginConfig](
		channelBridgeResultPayload(result),
	); ok && decoded != nil {
		dbPlugins = decoded
	}

	registry := processextensions.GetInstance()
	loadedExtensions := []processextensions.LoadedExtension{}
	if registry != nil {
		loadedExtensions = registry.GetLoadedExtensions()
	}

	statusOrder := make([]string, 0)
	statusByType := make(map[string]channels.ChannelPluginStatus)
	setStatus := func(pluginType string, status channels.ChannelPluginStatus) {
		if _, exists := statusByType[pluginType]; !exists {
			statusOrder = append(statusOrder, pluginType)
		}
		statusByType[pluginType] = status
	}

	enabledExtensionChannelTypes := make(map[string]struct{})
	if registry != nil {
		for pluginType := range registry.GetChannelPlugins() {
			enabledExtensionChannelTypes[pluginType] = struct{}{}
		}
	}

	for _, plugin := range dbPlugins {
		pluginType := string(plugin.Type)
		isExtension := !channelBridgeIsBuiltinType(pluginType)
		if isExtension {
			if _, exists := enabledExtensionChannelTypes[pluginType]; !exists {
				continue
			}
		}

		status := channels.ChannelPluginStatus{
			ID:            plugin.ID,
			Type:          plugin.Type,
			Name:          plugin.Name,
			Enabled:       plugin.Enabled,
			Connected:     plugin.Status == channels.PluginStatusRunning,
			Status:        plugin.Status,
			LastConnected: channelBridgeCloneInt64Ptr(plugin.LastConnected),
			ActiveUsers:   0,
			HasToken:      channelBridgeBoolPtr(channels.HasPluginCredentials(plugin.Type, plugin.Credentials)),
			IsExtension:   channelBridgeBoolPtr(isExtension),
		}
		if isExtension {
			status.ExtensionMeta = channelBridgeResolveExtensionMeta(
				pluginType,
				registry,
				loadedExtensions,
			)
		}

		setStatus(pluginType, status)
	}

	if registry != nil {
		extensionPlugins := registry.GetChannelPlugins()
		for _, pluginType := range channelBridgeOrderedExtensionPluginTypes(
			registry,
			loadedExtensions,
		) {
			if _, exists := statusByType[pluginType]; exists {
				continue
			}

			entry := extensionPlugins[pluginType]
			name := pluginType
			if meta, ok := channelBridgeDecodeJSONValue[processextensions.ExtChannelPlugin](
				channelBridgeLookupValue(entry, "Meta", "meta"),
			); ok && strings.TrimSpace(meta.Name) != "" {
				name = meta.Name
			}

			status := channels.ChannelPluginStatus{
				ID:            pluginType,
				Type:          channels.PluginType(pluginType),
				Name:          name,
				Enabled:       false,
				Connected:     false,
				Status:        channels.PluginStatusStopped,
				ActiveUsers:   0,
				HasToken:      channelBridgeBoolPtr(false),
				IsExtension:   channelBridgeBoolPtr(true),
				ExtensionMeta: channelBridgeResolveExtensionMeta(pluginType, registry, loadedExtensions),
			}
			setStatus(pluginType, status)
		}
	}

	for _, builtinType := range channelBridgeBuiltinTypes {
		if _, exists := statusByType[builtinType]; exists {
			continue
		}

		status := channels.ChannelPluginStatus{
			ID:          builtinType,
			Type:        channels.PluginType(builtinType),
			Name:        channelBridgeBuiltinNames[builtinType],
			Enabled:     false,
			Connected:   false,
			Status:      channels.PluginStatusStopped,
			ActiveUsers: 0,
			HasToken:    channelBridgeBoolPtr(false),
			IsExtension: channelBridgeBoolPtr(false),
		}
		setStatus(builtinType, status)
	}

	statuses := make([]adapter.IChannelPluginStatus, 0, len(statusOrder))
	for _, pluginType := range statusOrder {
		statuses = append(statuses, channelBridgePluginStatusMap(statusByType[pluginType]))
	}

	return statuses, nil
}

func channelBridgeResolveExtensionMeta(
	pluginType string,
	registry *processextensions.ExtensionRegistry,
	loadedExtensions []processextensions.LoadedExtension,
) *channels.ExtensionMeta {
	if registry == nil {
		return nil
	}

	metaValue := registry.GetChannelPluginMeta(pluginType)
	meta, ok := channelBridgeDecodeJSONValue[processextensions.ExtChannelPlugin](metaValue)
	if !ok {
		return nil
	}

	result := &channels.ExtensionMeta{
		CredentialFields: channelBridgeConvertExtensionFields(meta.CredentialFields),
		ConfigFields:     channelBridgeConvertExtensionFields(meta.ConfigFields),
		Description:      channelBridgeCloneStringPtr(meta.Description),
	}

	if extensionName := channelBridgeFindExtensionName(pluginType, loadedExtensions); extensionName != nil {
		result.ExtensionName = extensionName
	}

	if meta.Icon != nil && *meta.Icon != "" {
		icon := *meta.Icon
		if channelBridgeIsAssetURL(icon) {
			result.Icon = channelBridgeStringPtr(icon)
		} else {
			// TODO(refactor-go): Wire process/extensions/protocol/assetProtocol.toAssetUrl()
			// for local extension channel plugin icons in channelBridge.
		}
	}

	if len(result.CredentialFields) == 0 {
		result.CredentialFields = nil
	}
	if len(result.ConfigFields) == 0 {
		result.ConfigFields = nil
	}

	if result.Description == nil &&
		result.ExtensionName == nil &&
		result.Icon == nil &&
		len(result.CredentialFields) == 0 &&
		len(result.ConfigFields) == 0 {
		return nil
	}

	return result
}

func channelBridgeConvertExtensionFields(
	fields []processextensions.ExtField,
) []channels.ExtensionFieldMeta {
	if len(fields) == 0 {
		return nil
	}

	result := make([]channels.ExtensionFieldMeta, 0, len(fields))
	for _, field := range fields {
		options := append([]string(nil), field.Options...)
		result = append(result, channels.ExtensionFieldMeta{
			Key:      field.Key,
			Label:    field.Label,
			Type:     channels.ExtensionFieldType(field.Type),
			Required: channelBridgeCloneBoolPtr(field.Required),
			Options:  options,
			Default:  field.Default,
		})
	}

	return result
}

func channelBridgeFindExtensionName(
	pluginType string,
	loadedExtensions []processextensions.LoadedExtension,
) *string {
	for _, extension := range loadedExtensions {
		for _, plugin := range extension.Manifest.Contributes.ChannelPlugins {
			if plugin.Type != pluginType {
				continue
			}

			name := strings.TrimSpace(extension.Manifest.DisplayName)
			if name == "" {
				name = strings.TrimSpace(extension.Manifest.Name)
			}
			if name == "" {
				return nil
			}

			return channelBridgeStringPtr(name)
		}
	}

	return nil
}

func channelBridgePluginStatusMap(
	status channels.ChannelPluginStatus,
) adapter.IChannelPluginStatus {
	var result adapter.IChannelPluginStatus
	if raw, err := json.Marshal(status); err == nil {
		if err := json.Unmarshal(raw, &result); err == nil && result != nil {
			return result
		}
	}

	return adapter.IChannelPluginStatus{}
}

func channelBridgeOrderedExtensionPluginTypes(
	registry *processextensions.ExtensionRegistry,
	loadedExtensions []processextensions.LoadedExtension,
) []string {
	if registry == nil {
		return nil
	}

	entries := registry.GetChannelPlugins()
	if len(entries) == 0 {
		return nil
	}

	seen := make(map[string]struct{}, len(entries))
	ordered := make([]string, 0, len(entries))

	for _, extension := range loadedExtensions {
		for _, plugin := range extension.Manifest.Contributes.ChannelPlugins {
			if _, exists := entries[plugin.Type]; !exists {
				continue
			}
			if _, exists := seen[plugin.Type]; exists {
				continue
			}

			seen[plugin.Type] = struct{}{}
			ordered = append(ordered, plugin.Type)
		}
	}

	remaining := make([]string, 0, len(entries)-len(seen))
	for pluginType := range entries {
		if _, exists := seen[pluginType]; exists {
			continue
		}

		remaining = append(remaining, pluginType)
	}
	sort.Strings(remaining)

	return append(ordered, remaining...)
}

func channelBridgeLoadRepoSlice[T any](channelRepo any, methodName string) ([]T, error) {
	result, err := channelBridgeCallMethod(channelRepo, methodName)
	if err != nil {
		return nil, err
	}

	if !channelBridgeResultSuccess(result) {
		return nil, errors.New(channelBridgeResultErrorMessage(result, methodName+" failed"))
	}

	payload := channelBridgeResultPayload(result)
	if payload == nil {
		return []T{}, nil
	}

	items, ok := channelBridgeDecodeJSONValue[[]T](payload)
	if !ok || items == nil {
		return []T{}, nil
	}

	return items, nil
}

func channelBridgeCallRepoVoid(channelRepo any, methodName string, args ...any) error {
	result, err := channelBridgeCallMethod(channelRepo, methodName, args...)
	if err != nil {
		return err
	}

	if !channelBridgeResultSuccess(result) {
		return errors.New(channelBridgeResultErrorMessage(result, methodName+" failed"))
	}

	return nil
}

func channelBridgeSuccessResponse[D any]() adapter.IBridgeResponse[D] {
	return adapter.IBridgeResponse[D]{Success: true}
}

func channelBridgeDataResponse[D any](data D) adapter.IBridgeResponse[D] {
	return adapter.IBridgeResponse[D]{
		Success: true,
		Data:    &data,
	}
}

func channelBridgeErrorResponse[D any](message string) adapter.IBridgeResponse[D] {
	return adapter.IBridgeResponse[D]{
		Success: false,
		Msg:     channelBridgeStringPtr(message),
	}
}

func channelBridgeRegisterMirrorProvider[Request any, Response any](
	provider any,
	handler func(request Request) (Response, error),
) {
	channelBridgeRegisterCustomProvider(
		provider,
		func(requestValue reflect.Value) (any, error) {
			return channelBridgeDecodeReflectValue[Request](requestValue)
		},
		func(request any) (any, error) {
			typedRequest, _ := request.(Request)
			return handler(typedRequest)
		},
	)
}

func channelBridgeRegisterCustomProvider(
	provider any,
	decode func(requestValue reflect.Value) (any, error),
	handler func(request any) (any, error),
) {
	providerValue := reflect.ValueOf(provider)
	providerMethod := providerValue.MethodByName("Provider")
	if !providerMethod.IsValid() {
		panic(channelBridgeTodo("wire provider registration on %T", provider))
	}

	providerMethodType := providerMethod.Type()
	if providerMethodType.NumIn() != 1 {
		panic(channelBridgeTodo("unexpected Provider signature on %T", provider))
	}

	handlerType := providerMethodType.In(0)
	if handlerType.Kind() != reflect.Func || handlerType.NumIn() != 1 || handlerType.NumOut() != 2 {
		panic(channelBridgeTodo("unexpected provider handler shape on %T", provider))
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
			outputValue, err = channelBridgeConvertToReflectValue(response, handlerType.Out(0))
		}

		errorValue := reflect.Zero(handlerType.Out(1))
		if err != nil {
			errorValue = reflect.ValueOf(err).Convert(handlerType.Out(1))
		}

		return []reflect.Value{outputValue, errorValue}
	})

	providerMethod.Call([]reflect.Value{bridgedHandler})
}

func channelBridgeDecodeReflectValue[T any](value reflect.Value) (T, error) {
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

func channelBridgeConvertToReflectValue(source any, targetType reflect.Type) (reflect.Value, error) {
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

func channelBridgeCallMethod(target any, methodName string, args ...any) (any, error) {
	if channelBridgeIsNil(target) {
		return nil, channelBridgeTodo("cannot call %s on <nil>", methodName)
	}

	targetValue := reflect.ValueOf(target)
	method := targetValue.MethodByName(methodName)
	if !method.IsValid() && targetValue.Kind() != reflect.Pointer && targetValue.CanAddr() {
		method = targetValue.Addr().MethodByName(methodName)
	}

	if !method.IsValid() {
		return nil, channelBridgeTodo("method %s is not available on %T", methodName, target)
	}

	callArgs, err := channelBridgeBuildCallArgs(method.Type(), args)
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

func channelBridgeBuildCallArgs(methodType reflect.Type, args []any) ([]reflect.Value, error) {
	if methodType.IsVariadic() {
		return nil, channelBridgeTodo("variadic external methods are not supported")
	}

	if len(args) != methodType.NumIn() {
		return nil, channelBridgeTodo("expected %d args, got %d", methodType.NumIn(), len(args))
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

		converted, ok := channelBridgeJSONConvert(argument, paramType)
		if !ok {
			return nil, channelBridgeTodo(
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

func channelBridgeJSONConvert(value any, targetType reflect.Type) (reflect.Value, bool) {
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

func channelBridgeDecodeJSONValue[T any](value any) (T, bool) {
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

func channelBridgeLookupValue(value any, keys ...string) any {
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

	switch current.Kind() {
	case reflect.Map:
		for _, key := range keys {
			mapKey := reflect.ValueOf(key)
			if mapKey.Type().AssignableTo(current.Type().Key()) {
				resolved := current.MapIndex(mapKey)
				if resolved.IsValid() {
					return resolved.Interface()
				}
			}
		}
	case reflect.Struct:
		for _, key := range keys {
			field := current.FieldByName(key)
			if field.IsValid() && field.CanInterface() {
				return field.Interface()
			}
		}
	}

	return nil
}

func channelBridgeResultSuccess(value any) bool {
	successValue := channelBridgeLookupValue(value, "success", "Success")
	if successValue == nil {
		return true
	}

	success, ok := successValue.(bool)
	return ok && success
}

func channelBridgeResultData(value any) any {
	return channelBridgeLookupValue(value, "data", "Data")
}

func channelBridgeResultPayload(value any) any {
	if data := channelBridgeResultData(value); data != nil {
		return data
	}

	return value
}

func channelBridgeResultErrorMessage(value any, fallback string) string {
	message := channelBridgeLookupString(
		value,
		"msg",
		"Msg",
		"error",
		"Error",
		"message",
		"Message",
	)
	if strings.TrimSpace(message) != "" {
		return message
	}

	return fallback
}

func channelBridgeLookupString(value any, keys ...string) string {
	resolved := channelBridgeLookupValue(value, keys...)
	switch typed := resolved.(type) {
	case string:
		return typed
	case *string:
		if typed != nil {
			return *typed
		}
	}

	return ""
}

func channelBridgeIsNil(value any) bool {
	if value == nil {
		return true
	}

	current := reflect.ValueOf(value)
	switch current.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func:
		return current.IsNil()
	default:
		return false
	}
}

func channelBridgeTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}

func channelBridgeIsBuiltinType(pluginType string) bool {
	for _, builtinType := range channelBridgeBuiltinTypes {
		if pluginType == builtinType {
			return true
		}
	}

	return false
}

func channelBridgeIsAssetURL(value string) bool {
	return strings.HasPrefix(value, "http://") ||
		strings.HasPrefix(value, "https://") ||
		strings.HasPrefix(value, "data:") ||
		strings.HasPrefix(value, "file://") ||
		strings.HasPrefix(value, "aion-asset://")
}

func channelBridgeStringPtr(value string) *string {
	result := value
	return &result
}

func channelBridgeBoolPtr(value bool) *bool {
	result := value
	return &result
}

func channelBridgeCloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	result := *value
	return &result
}

func channelBridgeCloneBoolPtr(value *bool) *bool {
	if value == nil {
		return nil
	}

	result := *value
	return &result
}

func channelBridgeCloneInt64Ptr(value *int64) *int64 {
	if value == nil {
		return nil
	}

	result := *value
	return &result
}

func channelBridgeStringValue(value *string, fallback string) string {
	if value != nil && strings.TrimSpace(*value) != "" {
		return *value
	}

	return fallback
}
