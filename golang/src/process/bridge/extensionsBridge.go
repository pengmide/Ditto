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
	"reflect"
	"sync"
	"time"

	"ditto-golang/src/common/adapter"
	bridgeservices "ditto-golang/src/process/bridge/services"
	processextensions "ditto-golang/src/process/extensions"
	processutils "ditto-golang/src/process/utils"
)

var _ = adapter.Extensions

const extensionsBridgeActivitySnapshotTTLMS int64 = 3000

type ExtensionsBridgeRuntime struct {
	GetRegistry func() any
}

type extensionsBridgeActivitySnapshotFlight struct {
	done     chan struct{}
	snapshot adapter.IExtensionAgentActivitySnapshot
	err      error
}

type extensionsBridgeLoadedExtensionManifest struct {
	Name        string  `json:"name"`
	DisplayName string  `json:"displayName"`
	Version     string  `json:"version"`
	Description *string `json:"description,omitempty"`
	Lifecycle   any     `json:"lifecycle,omitempty"`
}

type extensionsBridgeLoadedExtension struct {
	Manifest  extensionsBridgeLoadedExtensionManifest `json:"manifest"`
	Source    string                                  `json:"source"`
	Directory string                                  `json:"directory"`
}

type extensionsBridgeWebUIRoute struct {
	Path string `json:"path"`
	Auth *bool  `json:"auth,omitempty"`
}

type extensionsBridgeWebUIStaticAsset struct {
	URLPrefix string `json:"urlPrefix"`
	Directory string `json:"directory"`
}

type extensionsBridgeWebUIContributionConfig struct {
	APIRoutes    []extensionsBridgeWebUIRoute       `json:"apiRoutes,omitempty"`
	StaticAssets []extensionsBridgeWebUIStaticAsset `json:"staticAssets,omitempty"`
}

type extensionsBridgeWebUIContribution struct {
	ExtensionName string                                  `json:"extensionName"`
	Config        extensionsBridgeWebUIContributionConfig `json:"config"`
}

var (
	extensionsBridgeRuntimeMu sync.RWMutex
	extensionsBridgeRuntime   ExtensionsBridgeRuntime

	extensionsBridgeActivitySnapshotMu       sync.Mutex
	extensionsBridgeActivitySnapshotCache    *adapter.IExtensionAgentActivitySnapshot
	extensionsBridgeActivitySnapshotCachedAt int64
	extensionsBridgeActivitySnapshotInFlight *extensionsBridgeActivitySnapshotFlight
)

func init() {
	RegisterExtensionsBridgeRuntime(ExtensionsBridgeRuntime{
		GetRegistry: func() any {
			return processextensions.GetInstance()
		},
	})

	processutils.RegisterInitBridgeStandaloneExtensionsBridge(func(repo any, workerTaskManager any) {
		InitExtensionsBridge(repo, workerTaskManager)
	})
}

// RegisterExtensionsBridgeRuntime wires the runtime dependencies used by this file.
func RegisterExtensionsBridgeRuntime(runtime ExtensionsBridgeRuntime) {
	extensionsBridgeRuntimeMu.Lock()
	extensionsBridgeRuntime = runtime
	extensionsBridgeRuntimeMu.Unlock()
}

func currentExtensionsBridgeRuntime() ExtensionsBridgeRuntime {
	extensionsBridgeRuntimeMu.RLock()
	defer extensionsBridgeRuntimeMu.RUnlock()

	return extensionsBridgeRuntime
}

func currentExtensionsBridgeRegistry() (any, error) {
	runtime := currentExtensionsBridgeRuntime()
	if runtime.GetRegistry == nil {
		return nil, extensionsBridgeTodo(
			"wire process/extensions.ExtensionRegistry.getInstance() for extensionsBridge",
		)
	}

	registry := runtime.GetRegistry()
	if extensionsBridgeIsNil(registry) {
		return nil, extensionsBridgeTodo(
			"process/extensions.ExtensionRegistry.getInstance() returned <nil> for extensionsBridge",
		)
	}

	return registry, nil
}

func makeGetActivitySnapshot(
	builder *bridgeservices.ActivitySnapshotBuilder,
) func() (adapter.IExtensionAgentActivitySnapshot, error) {
	return func() (adapter.IExtensionAgentActivitySnapshot, error) {
		now := time.Now().UnixMilli()

		extensionsBridgeActivitySnapshotMu.Lock()
		if extensionsBridgeActivitySnapshotCache != nil &&
			now-extensionsBridgeActivitySnapshotCachedAt <= extensionsBridgeActivitySnapshotTTLMS {
			snapshot := *extensionsBridgeActivitySnapshotCache
			extensionsBridgeActivitySnapshotMu.Unlock()
			return snapshot, nil
		}

		if extensionsBridgeActivitySnapshotInFlight != nil {
			flight := extensionsBridgeActivitySnapshotInFlight
			extensionsBridgeActivitySnapshotMu.Unlock()
			<-flight.done
			return flight.snapshot, flight.err
		}

		flight := &extensionsBridgeActivitySnapshotFlight{
			done: make(chan struct{}),
		}
		extensionsBridgeActivitySnapshotInFlight = flight
		extensionsBridgeActivitySnapshotMu.Unlock()

		snapshot, err := builder.Build()

		extensionsBridgeActivitySnapshotMu.Lock()
		if err == nil {
			cached := snapshot
			extensionsBridgeActivitySnapshotCache = &cached
			extensionsBridgeActivitySnapshotCachedAt = time.Now().UnixMilli()
		}
		flight.snapshot = snapshot
		flight.err = err
		extensionsBridgeActivitySnapshotInFlight = nil
		close(flight.done)
		extensionsBridgeActivitySnapshotMu.Unlock()

		return snapshot, err
	}
}

// InitExtensionsBridge mirrors src/process/bridge/extensionsBridge.ts.
func InitExtensionsBridge(repo any, taskManager any) {
	getActivitySnapshot := makeGetActivitySnapshot(
		bridgeservices.NewActivitySnapshotBuilder(repo, taskManager),
	)

	adapter.Extensions.GetThemes.Provider(func(_ struct{}) ([]adapter.ICssTheme, error) {
		registry, err := currentExtensionsBridgeRegistry()
		if err != nil {
			log.Printf("[Extensions] Failed to get themes: %v", err)
			return []adapter.ICssTheme{}, nil
		}

		themesValue, err := extensionsBridgeCallMethod(registry, "GetThemes")
		if err != nil {
			log.Printf("[Extensions] Failed to get themes: %v", err)
			return []adapter.ICssTheme{}, nil
		}

		themes, ok := extensionsBridgeDecodeJSONValue[[]adapter.ICssTheme](themesValue)
		if !ok || themes == nil {
			return []adapter.ICssTheme{}, nil
		}

		return themes, nil
	})

	adapter.Extensions.GetLoadedExtensions.Provider(func(_ struct{}) ([]adapter.IExtensionInfo, error) {
		registry, err := currentExtensionsBridgeRegistry()
		if err != nil {
			log.Printf("[Extensions] Failed to get loaded extensions: %v", err)
			return []adapter.IExtensionInfo{}, nil
		}

		items, err := extensionsBridgeBuildLoadedExtensions(registry)
		if err != nil {
			log.Printf("[Extensions] Failed to get loaded extensions: %v", err)
			return []adapter.IExtensionInfo{}, nil
		}

		return items, nil
	})

	adapter.Extensions.GetAssistants.Provider(func(_ struct{}) ([]map[string]any, error) {
		registry, err := currentExtensionsBridgeRegistry()
		if err != nil {
			log.Printf("[Extensions] Failed to get assistants: %v", err)
			return []map[string]any{}, nil
		}

		value, err := extensionsBridgeCallMethod(registry, "GetAssistants")
		if err != nil {
			log.Printf("[Extensions] Failed to get assistants: %v", err)
			return []map[string]any{}, nil
		}

		items, ok := extensionsBridgeDecodeJSONValue[[]map[string]any](value)
		if !ok || items == nil {
			return []map[string]any{}, nil
		}

		return items, nil
	})

	adapter.Extensions.GetAcpAdapters.Provider(func(_ struct{}) ([]map[string]any, error) {
		registry, err := currentExtensionsBridgeRegistry()
		if err != nil {
			log.Printf("[Extensions] Failed to get ACP adapters: %v", err)
			return []map[string]any{}, nil
		}

		value, err := extensionsBridgeCallMethod(registry, "GetAcpAdapters")
		if err != nil {
			log.Printf("[Extensions] Failed to get ACP adapters: %v", err)
			return []map[string]any{}, nil
		}

		items, ok := extensionsBridgeDecodeJSONValue[[]map[string]any](value)
		if !ok || items == nil {
			return []map[string]any{}, nil
		}

		return items, nil
	})

	adapter.Extensions.GetAgents.Provider(func(_ struct{}) ([]map[string]any, error) {
		registry, err := currentExtensionsBridgeRegistry()
		if err != nil {
			log.Printf("[Extensions] Failed to get agents: %v", err)
			return []map[string]any{}, nil
		}

		value, err := extensionsBridgeCallMethod(registry, "GetAgents")
		if err != nil {
			log.Printf("[Extensions] Failed to get agents: %v", err)
			return []map[string]any{}, nil
		}

		items, ok := extensionsBridgeDecodeJSONValue[[]map[string]any](value)
		if !ok || items == nil {
			return []map[string]any{}, nil
		}

		return items, nil
	})

	adapter.Extensions.GetMcpServers.Provider(func(_ struct{}) ([]map[string]any, error) {
		registry, err := currentExtensionsBridgeRegistry()
		if err != nil {
			log.Printf("[Extensions] Failed to get MCP servers: %v", err)
			return []map[string]any{}, nil
		}

		value, err := extensionsBridgeCallMethod(registry, "GetMcpServers")
		if err != nil {
			log.Printf("[Extensions] Failed to get MCP servers: %v", err)
			return []map[string]any{}, nil
		}

		items, ok := extensionsBridgeDecodeJSONValue[[]map[string]any](value)
		if !ok || items == nil {
			return []map[string]any{}, nil
		}

		return items, nil
	})

	// TODO(refactor-go): Register adapter.Extensions.GetSkills.Provider once
	// common/adapter/ipcBridge.go exports iExtensionsSkillInfo.

	adapter.Extensions.GetSettingsTabs.Provider(func(_ struct{}) ([]adapter.IExtensionSettingsTab, error) {
		registry, err := currentExtensionsBridgeRegistry()
		if err != nil {
			log.Printf("[Extensions] Failed to get settings tabs: %v", err)
			return []adapter.IExtensionSettingsTab{}, nil
		}

		value, err := extensionsBridgeCallMethod(registry, "GetSettingsTabs")
		if err != nil {
			log.Printf("[Extensions] Failed to get settings tabs: %v", err)
			return []adapter.IExtensionSettingsTab{}, nil
		}

		items, ok := extensionsBridgeDecodeJSONValue[[]adapter.IExtensionSettingsTab](value)
		if !ok || items == nil {
			return []adapter.IExtensionSettingsTab{}, nil
		}

		return items, nil
	})

	adapter.Extensions.GetWebuiContributions.Provider(func(_ struct{}) ([]adapter.IExtensionWebuiContribution, error) {
		registry, err := currentExtensionsBridgeRegistry()
		if err != nil {
			log.Printf("[Extensions] Failed to get webui contributions: %v", err)
			return []adapter.IExtensionWebuiContribution{}, nil
		}

		items, err := extensionsBridgeBuildWebUIContributions(registry)
		if err != nil {
			log.Printf("[Extensions] Failed to get webui contributions: %v", err)
			return []adapter.IExtensionWebuiContribution{}, nil
		}

		return items, nil
	})

	adapter.Extensions.GetAgentActivitySnapshot.Provider(func(_ struct{}) (adapter.IExtensionAgentActivitySnapshot, error) {
		snapshot, err := getActivitySnapshot()
		if err != nil {
			log.Printf("[Extensions] Failed to build agent activity snapshot: %v", err)
			return extensionsBridgeDefaultActivitySnapshot(), nil
		}

		return snapshot, nil
	})

	adapter.Extensions.GetExtI18nForLocale.Provider(func(request struct {
		Locale string `json:"locale"`
	}) (map[string]any, error) {
		registry, err := currentExtensionsBridgeRegistry()
		if err != nil {
			log.Printf("[Extensions] Failed to get ext i18n for locale: %v", err)
			return map[string]any{}, nil
		}

		value, err := extensionsBridgeCallMethod(registry, "GetExtI18nForLocale", request.Locale)
		if err != nil {
			log.Printf("[Extensions] Failed to get ext i18n for locale: %v", err)
			return map[string]any{}, nil
		}

		items, ok := extensionsBridgeDecodeJSONValue[map[string]any](value)
		if !ok || items == nil {
			return map[string]any{}, nil
		}

		return items, nil
	})

	adapter.Extensions.EnableExtension.Provider(func(request struct {
		Name string `json:"name"`
	}) (adapter.IBridgeResponse[struct{}], error) {
		registry, err := currentExtensionsBridgeRegistry()
		if err != nil {
			log.Printf("[Extensions] Failed to enable %q: %v", request.Name, err)
			message := err.Error()
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &message,
			}, nil
		}

		value, err := extensionsBridgeCallMethod(registry, "EnableExtension", request.Name)
		if err != nil {
			log.Printf("[Extensions] Failed to enable %q: %v", request.Name, err)
			message := err.Error()
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &message,
			}, nil
		}

		success := extensionsBridgeBoolValue(value)
		if success {
			// TODO(refactor-go): Emit adapter.Extensions.StateChanged once
			// common/adapter/ipcBridge.go exports iExtensionsStateChangedEvent.
			return adapter.IBridgeResponse[struct{}]{Success: true}, nil
		}

		message := fmt.Sprintf("Failed to enable %q", request.Name)
		return adapter.IBridgeResponse[struct{}]{
			Success: false,
			Msg:     &message,
		}, nil
	})

	adapter.Extensions.DisableExtension.Provider(func(request struct {
		Name   string  `json:"name"`
		Reason *string `json:"reason,omitempty"`
	}) (adapter.IBridgeResponse[struct{}], error) {
		registry, err := currentExtensionsBridgeRegistry()
		if err != nil {
			log.Printf("[Extensions] Failed to disable %q: %v", request.Name, err)
			message := err.Error()
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &message,
			}, nil
		}

		value, err := extensionsBridgeCallMethod(registry, "DisableExtension", request.Name, request.Reason)
		if err != nil {
			log.Printf("[Extensions] Failed to disable %q: %v", request.Name, err)
			message := err.Error()
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &message,
			}, nil
		}

		success := extensionsBridgeBoolValue(value)
		if success {
			// TODO(refactor-go): Emit adapter.Extensions.StateChanged once
			// common/adapter/ipcBridge.go exports iExtensionsStateChangedEvent.
			return adapter.IBridgeResponse[struct{}]{Success: true}, nil
		}

		message := fmt.Sprintf("Failed to disable %q", request.Name)
		return adapter.IBridgeResponse[struct{}]{
			Success: false,
			Msg:     &message,
		}, nil
	})

	adapter.Extensions.GetPermissions.Provider(func(request struct {
		Name string `json:"name"`
	}) ([]adapter.IExtensionPermissionSummary, error) {
		registry, err := currentExtensionsBridgeRegistry()
		if err != nil {
			log.Printf("[Extensions] Failed to get permissions for %q: %v", request.Name, err)
			return []adapter.IExtensionPermissionSummary{}, nil
		}

		value, err := extensionsBridgeCallMethod(registry, "GetExtensionPermissions", request.Name)
		if err != nil {
			log.Printf("[Extensions] Failed to get permissions for %q: %v", request.Name, err)
			return []adapter.IExtensionPermissionSummary{}, nil
		}

		items, ok := extensionsBridgeDecodeJSONValue[[]adapter.IExtensionPermissionSummary](value)
		if !ok || items == nil {
			return []adapter.IExtensionPermissionSummary{}, nil
		}

		return items, nil
	})

	adapter.Extensions.GetRiskLevel.Provider(func(request struct {
		Name string `json:"name"`
	}) (string, error) {
		registry, err := currentExtensionsBridgeRegistry()
		if err != nil {
			log.Printf("[Extensions] Failed to get risk level for %q: %v", request.Name, err)
			return "safe", nil
		}

		value, err := extensionsBridgeCallMethod(registry, "GetExtensionRiskLevel", request.Name)
		if err != nil {
			log.Printf("[Extensions] Failed to get risk level for %q: %v", request.Name, err)
			return "safe", nil
		}

		riskLevel := extensionsBridgeStringValue(value)
		if riskLevel == "" {
			return "safe", nil
		}

		return riskLevel, nil
	})
}

func extensionsBridgeBuildLoadedExtensions(registry any) ([]adapter.IExtensionInfo, error) {
	value, err := extensionsBridgeCallMethod(registry, "GetLoadedExtensions")
	if err != nil {
		return nil, err
	}

	rawItems := extensionsBridgeSliceValues(value)
	items := make([]adapter.IExtensionInfo, 0, len(rawItems))
	for _, rawItem := range rawItems {
		loaded, ok := extensionsBridgeDecodeJSONValue[extensionsBridgeLoadedExtension](rawItem)
		if !ok {
			return nil, extensionsBridgeTodo(
				"decode loaded extension from %T for extensionsBridge",
				rawItem,
			)
		}

		enabledValue, err := extensionsBridgeCallMethod(
			registry,
			"IsExtensionEnabled",
			loaded.Manifest.Name,
		)
		if err != nil {
			return nil, err
		}

		riskValue, err := extensionsBridgeCallMethod(
			registry,
			"GetExtensionRiskLevel",
			loaded.Manifest.Name,
		)
		if err != nil {
			return nil, err
		}

		items = append(items, adapter.IExtensionInfo{
			Name:         loaded.Manifest.Name,
			DisplayName:  loaded.Manifest.DisplayName,
			Version:      loaded.Manifest.Version,
			Description:  loaded.Manifest.Description,
			Source:       loaded.Source,
			Directory:    loaded.Directory,
			Enabled:      extensionsBridgeBoolValue(enabledValue),
			RiskLevel:    extensionsBridgeStringValue(riskValue),
			HasLifecycle: extensionsBridgeValueExists(loaded.Manifest.Lifecycle),
		})
	}

	return items, nil
}

func extensionsBridgeBuildWebUIContributions(registry any) ([]adapter.IExtensionWebuiContribution, error) {
	value, err := extensionsBridgeCallMethod(registry, "GetWebuiContributions")
	if err != nil {
		// TODO(refactor-go): Rename this direct call to GetWebUIContributions()
		// once the canonical Go mirror of ExtensionRegistry settles on method
		// casing and the external package stops being a placeholder.
		value, err = extensionsBridgeCallMethod(registry, "GetWebUIContributions")
		if err != nil {
			return nil, err
		}
	}

	rawItems := extensionsBridgeSliceValues(value)
	items := make([]adapter.IExtensionWebuiContribution, 0, len(rawItems))
	for _, rawItem := range rawItems {
		contribution, ok := extensionsBridgeDecodeJSONValue[extensionsBridgeWebUIContribution](rawItem)
		if !ok {
			return nil, extensionsBridgeTodo(
				"decode webui contribution from %T for extensionsBridge",
				rawItem,
			)
		}

		apiRoutes := make([]adapter.IExtensionWebuiRoute, 0, len(contribution.Config.APIRoutes))
		for _, route := range contribution.Config.APIRoutes {
			auth := true
			if route.Auth != nil {
				auth = *route.Auth
			}

			apiRoutes = append(apiRoutes, adapter.IExtensionWebuiRoute{
				Path: route.Path,
				Auth: auth,
			})
		}

		staticAssets := make([]adapter.IExtensionWebuiStaticAsset, 0, len(contribution.Config.StaticAssets))
		for _, asset := range contribution.Config.StaticAssets {
			staticAssets = append(staticAssets, adapter.IExtensionWebuiStaticAsset{
				URLPrefix: asset.URLPrefix,
				Directory: asset.Directory,
			})
		}

		items = append(items, adapter.IExtensionWebuiContribution{
			ExtensionName: contribution.ExtensionName,
			APIRoutes:     apiRoutes,
			StaticAssets:  staticAssets,
		})
	}

	return items, nil
}

func extensionsBridgeDefaultActivitySnapshot() adapter.IExtensionAgentActivitySnapshot {
	return adapter.IExtensionAgentActivitySnapshot{
		GeneratedAt:          time.Now().UnixMilli(),
		TotalConversations:   0,
		RunningConversations: 0,
		Agents:               []adapter.IExtensionAgentActivityItem{},
	}
}

func extensionsBridgeDecodeJSONValue[T any](value any) (T, bool) {
	var zero T
	if !extensionsBridgeValueExists(value) {
		return zero, false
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

func extensionsBridgeCallMethod(target any, methodName string, args ...any) (any, error) {
	if extensionsBridgeIsNil(target) {
		return nil, extensionsBridgeTodo("cannot call %s on <nil>", methodName)
	}

	targetValue := reflect.ValueOf(target)
	method := targetValue.MethodByName(methodName)
	if !method.IsValid() {
		if targetValue.Kind() != reflect.Pointer && targetValue.CanAddr() {
			method = targetValue.Addr().MethodByName(methodName)
		}
	}

	if !method.IsValid() {
		return nil, extensionsBridgeTodo("method %s is not available on %T", methodName, target)
	}

	callArgs, err := extensionsBridgeBuildCallArgs(method.Type(), args)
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

func extensionsBridgeBuildCallArgs(methodType reflect.Type, args []any) ([]reflect.Value, error) {
	fixedArgCount := methodType.NumIn()
	isVariadic := methodType.IsVariadic()
	if isVariadic {
		fixedArgCount--
		if len(args) < fixedArgCount {
			return nil, extensionsBridgeTodo("expected at least %d args, got %d", fixedArgCount, len(args))
		}
	} else if len(args) != fixedArgCount {
		return nil, extensionsBridgeTodo("expected %d args, got %d", fixedArgCount, len(args))
	}

	callArgs := make([]reflect.Value, 0, len(args))
	for index, argument := range args {
		var paramType reflect.Type
		if isVariadic && index >= fixedArgCount {
			paramType = methodType.In(methodType.NumIn() - 1).Elem()
		} else {
			paramType = methodType.In(index)
		}

		if argument == nil {
			callArgs = append(callArgs, reflect.Zero(paramType))
			continue
		}

		argumentValue := reflect.ValueOf(argument)
		if argumentValue.Type().AssignableTo(paramType) {
			callArgs = append(callArgs, argumentValue)
			continue
		}
		if argumentValue.Type().ConvertibleTo(paramType) {
			callArgs = append(callArgs, argumentValue.Convert(paramType))
			continue
		}

		return nil, extensionsBridgeTodo(
			"cannot convert argument %d (%T) to %s",
			index,
			argument,
			paramType.String(),
		)
	}

	return callArgs, nil
}

func extensionsBridgeSliceValues(value any) []any {
	reflectValue := extensionsBridgeIndirect(reflect.ValueOf(value))
	if !reflectValue.IsValid() {
		return nil
	}
	if reflectValue.Kind() != reflect.Slice && reflectValue.Kind() != reflect.Array {
		return nil
	}

	items := make([]any, 0, reflectValue.Len())
	for index := 0; index < reflectValue.Len(); index++ {
		items = append(items, reflectValue.Index(index).Interface())
	}

	return items
}

func extensionsBridgeStringValue(value any) string {
	reflectValue := extensionsBridgeIndirect(reflect.ValueOf(value))
	if !reflectValue.IsValid() {
		return ""
	}

	if reflectValue.Kind() == reflect.String {
		return reflectValue.String()
	}

	return fmt.Sprint(reflectValue.Interface())
}

func extensionsBridgeBoolValue(value any) bool {
	reflectValue := extensionsBridgeIndirect(reflect.ValueOf(value))
	if !reflectValue.IsValid() {
		return false
	}

	if reflectValue.Kind() == reflect.Bool {
		return reflectValue.Bool()
	}

	return false
}

func extensionsBridgeValueExists(value any) bool {
	if value == nil {
		return false
	}

	reflectValue := reflect.ValueOf(value)
	return extensionsBridgeIndirect(reflectValue).IsValid()
}

func extensionsBridgeIsNil(value any) bool {
	if value == nil {
		return true
	}

	reflectValue := reflect.ValueOf(value)
	switch reflectValue.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflectValue.IsNil()
	default:
		return false
	}
}

func extensionsBridgeIndirect(value reflect.Value) reflect.Value {
	for value.IsValid() && (value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer) {
		if value.IsNil() {
			return reflect.Value{}
		}
		value = value.Elem()
	}

	return value
}

func extensionsBridgeTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
