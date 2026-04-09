/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package extensions

import "fmt"

const (
	AION_ASSET_PROTOCOL   = "aion-asset"
	AION_ASSET_HOST       = "asset"
	EXTENSION_API_VERSION = "1.0.0"
)

var (
	AIONUI_VERSION           = indexPlaceholderString("wire process/extensions/resolvers/utils.AIONUI_VERSION")
	ExtPermissionsSchema any = indexPlaceholderString(
		"wire process/extensions/sandbox.permissions.ExtPermissionsSchema",
	)
	ExtensionSystemEvents = indexExtensionSystemEvents{
		EXTENSION_ACTIVATED:   "extension.activated",
		EXTENSION_DEACTIVATED: "extension.deactivated",
		EXTENSION_INSTALLED:   "extension.installed",
		EXTENSION_UNINSTALLED: "extension.uninstalled",
		REGISTRY_RELOADED:     "registry.reloaded",
		STATES_PERSISTED:      "states.persisted",
	}
	ExtUIMessageTypes = indexExtUIMessageTypes{
		SAVE_CONFIG:     "ext:save-config",
		LOAD_CONFIG:     "ext:load-config",
		CONFIG_LOADED:   "ext:config-loaded",
		CONFIG_SAVED:    "ext:config-saved",
		THEME_INFO:      "ext:theme-info",
		THEME_CHANGED:   "ext:theme-changed",
		WILL_DEACTIVATE: "ext:will-deactivate",
		DID_CLEANUP:     "ext:did-cleanup",
		API_CALL:        "ext:api-call",
		API_RESPONSE:    "ext:api-response",
		UI_READY:        "ext:ui-ready",
		RESIZE:          "ext:resize",
	}
	ExtensionEventBus = &ExtensionEventBusHandle{}
)

type ExtensionLocaleData = map[string]map[string]any
type UndefinedEnvVariableError = extensionLoaderUndefinedEnvVariableError

type EnvResolverOptions struct {
	StrictMode *bool `json:"strictMode,omitempty"`
}

type ExtensionSystemEvent string

type ExtensionLifecyclePayload struct {
	ExtensionName string `json:"extensionName"`
	Version       string `json:"version"`
	Timestamp     int64  `json:"timestamp"`
}

type ExtensionEventHandler func(payload any)
type ExtensionLifecycleHandler func(payload ExtensionLifecyclePayload)
type UnsubscribeFunc func()

type indexExtensionSystemEvents struct {
	EXTENSION_ACTIVATED   ExtensionSystemEvent
	EXTENSION_DEACTIVATED ExtensionSystemEvent
	EXTENSION_INSTALLED   ExtensionSystemEvent
	EXTENSION_UNINSTALLED ExtensionSystemEvent
	REGISTRY_RELOADED     ExtensionSystemEvent
	STATES_PERSISTED      ExtensionSystemEvent
}

type ExtensionEventBusHandle struct{}

func GetExtensionEventBus() *ExtensionEventBusHandle {
	return ExtensionEventBus
}

func (bus *ExtensionEventBusHandle) Emit(_ string, _ any) {
	panic(indexTodo("wire process/extensions/lifecycle.extensionEventBus.emit()"))
}

func (bus *ExtensionEventBusHandle) On(_ string, _ ExtensionEventHandler) UnsubscribeFunc {
	panic(indexTodo("wire process/extensions/lifecycle.extensionEventBus.on()"))
}

func (bus *ExtensionEventBusHandle) EmitExtensionEvent(_ string, _ string, _ any) {
	panic(indexTodo("wire process/extensions/lifecycle.extensionEventBus.emitExtensionEvent()"))
}

func (bus *ExtensionEventBusHandle) OnExtensionEvent(
	_ string,
	_ string,
	_ ExtensionEventHandler,
) UnsubscribeFunc {
	panic(indexTodo("wire process/extensions/lifecycle.extensionEventBus.onExtensionEvent()"))
}

func (bus *ExtensionEventBusHandle) EmitLifecycle(
	_ ExtensionSystemEvent,
	_ ExtensionLifecyclePayload,
) {
	panic(indexTodo("wire process/extensions/lifecycle.extensionEventBus.emitLifecycle()"))
}

func (bus *ExtensionEventBusHandle) OnLifecycle(
	_ ExtensionSystemEvent,
	_ ExtensionLifecycleHandler,
) UnsubscribeFunc {
	panic(indexTodo("wire process/extensions/lifecycle.extensionEventBus.onLifecycle()"))
}

type LifecycleHooks = ExtLifecycle

type LifecycleContext struct {
	ExtensionName string `json:"extensionName"`
	ExtensionDir  string `json:"extensionDir"`
	Version       string `json:"version"`
}

type ExtensionWatcher struct{}

func NewExtensionWatcher() *ExtensionWatcher {
	return &ExtensionWatcher{}
}

func (watcher *ExtensionWatcher) Start() {
	panic(indexTodo("wire process/extensions/lifecycle.ExtensionWatcher.Start()"))
}

func (watcher *ExtensionWatcher) Stop() {
	panic(indexTodo("wire process/extensions/lifecycle.ExtensionWatcher.Stop()"))
}

type indexExtUIMessageTypes struct {
	SAVE_CONFIG     string
	LOAD_CONFIG     string
	CONFIG_LOADED   string
	CONFIG_SAVED    string
	THEME_INFO      string
	THEME_CHANGED   string
	WILL_DEACTIVATE string
	DID_CLEANUP     string
	API_CALL        string
	API_RESPONSE    string
	UI_READY        string
	RESIZE          string
}

type ExtUIMessage struct {
	Type          string  `json:"type"`
	Data          any     `json:"data,omitempty"`
	RequestID     *string `json:"requestId,omitempty"`
	ExtensionName *string `json:"extensionName,omitempty"`
}

type ExtUIResponse struct {
	ExtUIMessage
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

type ExtUIMessageHandler func(message ExtUIMessage, respond func(response ExtUIResponse))

type ExtensionUIBridge struct{}

func GetUIBridge(_ string) *ExtensionUIBridge {
	return &ExtensionUIBridge{}
}

func DisposeUIBridge(_ string) {
	panic(indexTodo("wire process/extensions/protocol.DisposeUIBridge()"))
}

func DisposeAllUIBridges() {
	panic(indexTodo("wire process/extensions/protocol.DisposeAllUIBridges()"))
}

func (bridge *ExtensionUIBridge) OnMessage(_ string, _ ExtUIMessageHandler) {
	panic(indexTodo("wire process/extensions/protocol.ExtensionUIBridge.OnMessage()"))
}

func (bridge *ExtensionUIBridge) OffMessage(_ string) {
	panic(indexTodo("wire process/extensions/protocol.ExtensionUIBridge.OffMessage()"))
}

func (bridge *ExtensionUIBridge) SetPostToUI(_ func(message ExtUIResponse)) {
	panic(indexTodo("wire process/extensions/protocol.ExtensionUIBridge.SetPostToUI()"))
}

func (bridge *ExtensionUIBridge) PostToUI(_ ExtUIResponse) {
	panic(indexTodo("wire process/extensions/protocol.ExtensionUIBridge.PostToUI()"))
}

func (bridge *ExtensionUIBridge) HandleUIMessage(_ ExtUIMessage) {
	panic(indexTodo("wire process/extensions/protocol.ExtensionUIBridge.HandleUIMessage()"))
}

func (bridge *ExtensionUIBridge) Dispose() {
	panic(indexTodo("wire process/extensions/protocol.ExtensionUIBridge.Dispose()"))
}

type SandboxMessage map[string]any
type SandboxApiHandler func(args ...any) (any, error)
type SandboxUIMessageHandler func(extensionName string, payload any)

type SandboxHostOptions struct {
	ExtensionName string                       `json:"extensionName"`
	ExtensionDir  string                       `json:"extensionDir"`
	EntryPoint    string                       `json:"entryPoint"`
	Permissions   ExtPermissions               `json:"permissions"`
	InitTimeout   *int64                       `json:"initTimeout,omitempty"`
	CallTimeout   *int64                       `json:"callTimeout,omitempty"`
	APIHandlers   map[string]SandboxApiHandler `json:"apiHandlers,omitempty"`
	OnUIMessage   SandboxUIMessageHandler      `json:"-"`
}

type SandboxHost struct{}

func CreateSandbox(_ SandboxHostOptions) (*SandboxHost, error) {
	return nil, indexTodo("wire process/extensions/sandbox.createSandbox()")
}

func DestroySandbox(_ string) error {
	return indexTodo("wire process/extensions/sandbox.destroySandbox()")
}

func DestroyAllSandboxes() error {
	return indexTodo("wire process/extensions/sandbox.destroyAllSandboxes()")
}

func GetSandbox(_ string) *SandboxHost {
	return &SandboxHost{}
}

func (host *SandboxHost) Start() error {
	return indexTodo("wire process/extensions/sandbox.SandboxHost.Start()")
}

func (host *SandboxHost) Call(_ string, _ []any) (any, error) {
	return nil, indexTodo("wire process/extensions/sandbox.SandboxHost.Call()")
}

func (host *SandboxHost) Emit(_ string, _ any) {
	panic(indexTodo("wire process/extensions/sandbox.SandboxHost.Emit()"))
}

func (host *SandboxHost) Stop() error {
	return indexTodo("wire process/extensions/sandbox.SandboxHost.Stop()")
}

func (host *SandboxHost) Running() bool {
	panic(indexTodo("wire process/extensions/sandbox.SandboxHost.running"))
}

type ExtensionStorage struct{}

func GetExtensionStorage() *ExtensionStorage {
	return &ExtensionStorage{}
}

func (storage *ExtensionStorage) Get(_ string, _ string) (any, error) {
	return nil, indexTodo("wire process/extensions/sandbox.ExtensionStorage.Get()")
}

func (storage *ExtensionStorage) Set(_ string, _ string, _ any) error {
	return indexTodo("wire process/extensions/sandbox.ExtensionStorage.Set()")
}

func (storage *ExtensionStorage) Delete(_ string, _ string) error {
	return indexTodo("wire process/extensions/sandbox.ExtensionStorage.Delete()")
}

func (storage *ExtensionStorage) CreateAPIHandlers(_ string) map[string]SandboxApiHandler {
	panic(indexTodo("wire process/extensions/sandbox.ExtensionStorage.CreateAPIHandlers()"))
}

type ExtensionDependencyMeta struct {
	Name         string            `json:"name"`
	Version      string            `json:"version"`
	Dependencies map[string]string `json:"dependencies,omitempty"`
}

type DependencyIssue struct {
	Type             string  `json:"type"`
	ExtensionName    string  `json:"extensionName"`
	DependencyName   string  `json:"dependencyName"`
	RequiredVersion  *string `json:"requiredVersion,omitempty"`
	InstalledVersion *string `json:"installedVersion,omitempty"`
	Message          string  `json:"message"`
}

type DependencyValidationResult struct {
	Valid     bool              `json:"valid"`
	Issues    []DependencyIssue `json:"issues"`
	LoadOrder []string          `json:"loadOrder"`
}

type EngineValidationResult struct {
	Valid         bool     `json:"valid"`
	ExtensionName string   `json:"extensionName"`
	Issues        []string `json:"issues"`
}

type EngineCompatibilityIssue struct {
	Extension LoadedExtension `json:"extension"`
	Issues    []string        `json:"issues"`
}

func ToAssetURL(_ string) string {
	panic(indexTodo("wire process/extensions/protocol.toAssetUrl()"))
}

func ResolveThemes(_ []LoadedExtension) ([]CSSTheme, error) {
	return nil, indexTodo("wire process/extensions/resolvers.resolveThemes()")
}

func ResolveExtensionI18n(_ []LoadedExtension) (AggregatedExtI18n, error) {
	return nil, indexTodo("wire process/extensions/resolvers.resolveExtensionI18n()")
}

func GetExtI18nForLocale(_ AggregatedExtI18n, _ string) (map[string]any, error) {
	return nil, indexTodo("wire process/extensions/resolvers.getExtI18nForLocale()")
}

func ResolveEnvTemplates(_ string, _ *EnvResolverOptions) (string, error) {
	return "", indexTodo("wire process/extensions/resolvers/utils.resolveEnvTemplates()")
}

func ResolveEnvInObject(_ any, _ *EnvResolverOptions) (any, error) {
	return nil, indexTodo("wire process/extensions/resolvers/utils.resolveEnvInObject()")
}

func IsGlobalStrictMode() bool {
	panic(indexTodo("wire process/extensions/resolvers/utils.isGlobalStrictMode()"))
}

func ClearStrictModeCache() {
	panic(indexTodo("wire process/extensions/resolvers/utils.clearStrictModeCache()"))
}

func ResolveFileRefs(_ any, _ string, _ map[string]struct{}) (any, error) {
	return nil, indexTodo("wire process/extensions/resolvers/utils.resolveFileRefs()")
}

func ValidateDependencies(
	_ []ExtensionDependencyMeta,
) (*DependencyValidationResult, error) {
	return nil, indexTodo("wire process/extensions/resolvers/utils.validateDependencies()")
}

func SortByDependencyOrder(
	_ []ExtensionDependencyMeta,
	_ []string,
) ([]ExtensionDependencyMeta, error) {
	return nil, indexTodo("wire process/extensions/resolvers/utils.sortByDependencyOrder()")
}

func ActivateExtension(_ LoadedExtension, _ bool) error {
	return indexTodo("wire process/extensions/lifecycle.activateExtension()")
}

func DeactivateExtension(_ LoadedExtension) error {
	return indexTodo("wire process/extensions/lifecycle.deactivateExtension()")
}

func UninstallExtension(_ LoadedExtension) error {
	return indexTodo("wire process/extensions/lifecycle.uninstallExtension()")
}

func LoadPersistedStates() map[string]ExtensionState {
	panic(indexTodo("wire process/extensions/lifecycle.loadPersistedStates()"))
}

func SavePersistedStates(_ map[string]ExtensionState) {
	panic(indexTodo("wire process/extensions/lifecycle.savePersistedStates()"))
}

func NeedsInstallHook(
	_ string,
	_ string,
	_ map[string]ExtensionState,
) (bool, bool) {
	panic(indexTodo("wire process/extensions/lifecycle.needsInstallHook()"))
}

func AnalyzePermissions(_ *ExtPermissions) ([]PermissionSummary, error) {
	return nil, indexTodo("wire process/extensions/sandbox.analyzePermissions()")
}

func GetOverallRiskLevel(_ *ExtPermissions) (PermissionLevel, error) {
	return PermissionLevelSafe, indexTodo("wire process/extensions/sandbox.getOverallRiskLevel()")
}

func ValidateEngineCompatibility(_ LoadedExtension) (*EngineValidationResult, error) {
	return nil, indexTodo("wire process/extensions/resolvers/utils.validateEngineCompatibility()")
}

func FilterByEngineCompatibility(
	_ []LoadedExtension,
) ([]LoadedExtension, []EngineCompatibilityIssue, error) {
	return nil, nil, indexTodo("wire process/extensions/resolvers/utils.filterByEngineCompatibility()")
}

func indexPlaceholderString(format string, args ...any) string {
	return indexTodo(format, args...).Error()
}

func indexTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
