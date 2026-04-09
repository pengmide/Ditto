/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package extensions

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
)

var (
	extensionNamePattern = regexp.MustCompile(`^[a-z0-9-]+$`)
	semverPattern        = regexp.MustCompile(`^\d+\.\d+\.\d+(-[\w.]+)?$`)
	semverRangePattern   = regexp.MustCompile(`^\^?\d+\.\d+\.\d+(-[\w.]+)?$`)
)

// ============ Reserved Prefixes ============

var RESERVED_NAME_PREFIXES = []string{"aion-", "internal-", "builtin-", "system-"}

// ValidateExtensionName mirrors the TS helper that only checks reserved prefixes.
func ValidateExtensionName(name string) bool {
	for _, prefix := range RESERVED_NAME_PREFIXES {
		if strings.HasPrefix(name, prefix) {
			return false
		}
	}

	return true
}

// ============ Shared Primitive Types ============

type PrimitiveValue = any

// ============ Extension Meta Types ============

type ExtensionEngine struct {
	AionUI *string `json:"aionui,omitempty"`
}

type ExtI18nConfig struct {
	LocalesDir    *string `json:"localesDir,omitempty"`
	DefaultLocale *string `json:"defaultLocale,omitempty"`
}

type ExtLifecycleHook struct {
	Script     string `json:"script"`
	Timeout    *int64 `json:"timeout,omitempty"`
	shorthand  *bool  `json:"-"`
	hasScript  bool   `json:"-"`
	hasTimeout bool   `json:"-"`
}

func (hook *ExtLifecycleHook) UnmarshalJSON(data []byte) error {
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}

	*hook = ExtLifecycleHook{}

	switch typed := decoded.(type) {
	case string:
		hook.Script = typed
		hook.shorthand = ptr(true)
		hook.hasScript = true
		return nil
	case map[string]any:
		var raw struct {
			Script  *json.RawMessage `json:"script"`
			Timeout *json.RawMessage `json:"timeout"`
		}
		if err := decodeStrictJSON(data, &raw); err != nil {
			return err
		}

		type lifecycleHookAlias ExtLifecycleHook
		var alias lifecycleHookAlias
		if err := decodeStrictJSON(data, &alias); err != nil {
			return err
		}

		*hook = ExtLifecycleHook(alias)
		hook.hasScript = raw.Script != nil
		hook.hasTimeout = raw.Timeout != nil
		return nil
	default:
		return fmt.Errorf("lifecycle hook: unsupported JSON type %T", decoded)
	}
}

func (hook ExtLifecycleHook) MarshalJSON() ([]byte, error) {
	if hook.shorthand != nil && *hook.shorthand && hook.Timeout == nil {
		return json.Marshal(hook.Script)
	}

	type lifecycleHookAlias ExtLifecycleHook
	return json.Marshal(lifecycleHookAlias{
		Script:  hook.Script,
		Timeout: hook.Timeout,
	})
}

type ExtLifecycle struct {
	OnInstall    *ExtLifecycleHook `json:"onInstall,omitempty"`
	OnActivate   *ExtLifecycleHook `json:"onActivate,omitempty"`
	OnDeactivate *ExtLifecycleHook `json:"onDeactivate,omitempty"`
	OnUninstall  *ExtLifecycleHook `json:"onUninstall,omitempty"`
}

type ExtNetworkPermission struct {
	Boolean        *bool    `json:"-"`
	AllowedDomains []string `json:"allowedDomains,omitempty"`
	Reasoning      *string  `json:"reasoning,omitempty"`
}

func (permission *ExtNetworkPermission) UnmarshalJSON(data []byte) error {
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}

	*permission = ExtNetworkPermission{}

	switch typed := decoded.(type) {
	case bool:
		permission.Boolean = &typed
		return nil
	case map[string]any:
		type networkPermissionAlias ExtNetworkPermission
		var alias networkPermissionAlias
		if err := decodeStrictJSON(data, &alias); err != nil {
			return err
		}

		*permission = ExtNetworkPermission(alias)
		return nil
	default:
		return fmt.Errorf("network permission: unsupported JSON type %T", decoded)
	}
}

func (permission ExtNetworkPermission) MarshalJSON() ([]byte, error) {
	if permission.Boolean != nil {
		return json.Marshal(*permission.Boolean)
	}

	type networkPermissionAlias ExtNetworkPermission
	return json.Marshal(networkPermissionAlias{
		AllowedDomains: permission.AllowedDomains,
		Reasoning:      permission.Reasoning,
	})
}

type ExtFilesystemScope string

const (
	ExtFilesystemScopeExtensionOnly ExtFilesystemScope = "extension-only"
	ExtFilesystemScopeWorkspace     ExtFilesystemScope = "workspace"
	ExtFilesystemScopeFull          ExtFilesystemScope = "full"
)

type ExtPermissions struct {
	Storage    *bool                 `json:"storage,omitempty"`
	Network    *ExtNetworkPermission `json:"network,omitempty"`
	Shell      *bool                 `json:"shell,omitempty"`
	Filesystem *ExtFilesystemScope   `json:"filesystem,omitempty"`
	Clipboard  *bool                 `json:"clipboard,omitempty"`
	ActiveUser *bool                 `json:"activeUser,omitempty"`
	Events     *bool                 `json:"events,omitempty"`
}

type ExtensionMeta struct {
	Name         string            `json:"name"`
	DisplayName  string            `json:"displayName"`
	Version      string            `json:"version"`
	Description  *string           `json:"description,omitempty"`
	Author       *string           `json:"author,omitempty"`
	Icon         *string           `json:"icon,omitempty"`
	Homepage     *string           `json:"homepage,omitempty"`
	APIVersion   *string           `json:"apiVersion,omitempty"`
	Dependencies map[string]string `json:"dependencies,omitempty"`
	Engine       *ExtensionEngine  `json:"engine,omitempty"`
	I18n         *ExtI18nConfig    `json:"i18n,omitempty"`
	Lifecycle    *ExtLifecycle     `json:"lifecycle,omitempty"`
	Permissions  *ExtPermissions   `json:"permissions,omitempty"`
}

// ============ Field Types ============

type ExtFieldType string

const (
	ExtFieldTypeText     ExtFieldType = "text"
	ExtFieldTypePassword ExtFieldType = "password"
	ExtFieldTypeSelect   ExtFieldType = "select"
	ExtFieldTypeNumber   ExtFieldType = "number"
	ExtFieldTypeBoolean  ExtFieldType = "boolean"
)

type ExtField struct {
	Key      string         `json:"key"`
	Label    string         `json:"label"`
	Type     ExtFieldType   `json:"type"`
	Required *bool          `json:"required,omitempty"`
	Options  []string       `json:"options,omitempty"`
	Default  PrimitiveValue `json:"default,omitempty"`
	hasKey   bool           `json:"-"`
	hasLabel bool           `json:"-"`
	hasType  bool           `json:"-"`
}

func (field *ExtField) UnmarshalJSON(data []byte) error {
	var raw struct {
		Key   *json.RawMessage `json:"key"`
		Label *json.RawMessage `json:"label"`
		Type  *json.RawMessage `json:"type"`
	}
	if err := decodeStrictJSON(data, &raw); err != nil {
		return err
	}

	type extFieldAlias ExtField
	var alias extFieldAlias
	if err := decodeStrictJSON(data, &alias); err != nil {
		return err
	}

	*field = ExtField(alias)
	field.hasKey = raw.Key != nil
	field.hasLabel = raw.Label != nil
	field.hasType = raw.Type != nil
	return nil
}

// ============ ACP Adapter Types ============

var PRESET_AGENT_TYPES = []string{"gemini", "claude", "codex", "codebuddy", "opencode"}

type ExtAcpConnectionType string

const (
	ExtAcpConnectionTypeCLI       ExtAcpConnectionType = "cli"
	ExtAcpConnectionTypeStdio     ExtAcpConnectionType = "stdio"
	ExtAcpConnectionTypeWebSocket ExtAcpConnectionType = "websocket"
	ExtAcpConnectionTypeHTTP      ExtAcpConnectionType = "http"
)

type ExtAcpAdapterYoloModeType string

const (
	ExtAcpAdapterYoloModeTypeSession ExtAcpAdapterYoloModeType = "session"
	ExtAcpAdapterYoloModeTypeGlobal  ExtAcpAdapterYoloModeType = "global"
)

type ExtAcpAdapterYoloMode struct {
	Type        ExtAcpAdapterYoloModeType `json:"type"`
	SessionMode *string                   `json:"sessionMode,omitempty"`
}

type ExtAcpAdapterHealthCheck struct {
	VersionCommand string   `json:"versionCommand"`
	Timeout        *float64 `json:"timeout,omitempty"`
	hasVersion     bool     `json:"-"`
}

func (healthCheck *ExtAcpAdapterHealthCheck) UnmarshalJSON(data []byte) error {
	var raw struct {
		VersionCommand *json.RawMessage `json:"versionCommand"`
	}
	if err := decodeStrictJSON(data, &raw); err != nil {
		return err
	}

	type extAcpAdapterHealthCheckAlias ExtAcpAdapterHealthCheck
	var alias extAcpAdapterHealthCheckAlias
	if err := decodeStrictJSON(data, &alias); err != nil {
		return err
	}

	*healthCheck = ExtAcpAdapterHealthCheck(alias)
	healthCheck.hasVersion = raw.VersionCommand != nil
	return nil
}

type ExtAcpAdapter struct {
	ID                string                    `json:"id"`
	Name              string                    `json:"name"`
	Description       *string                   `json:"description,omitempty"`
	CLICommand        *string                   `json:"cliCommand,omitempty"`
	DefaultCLIPath    *string                   `json:"defaultCliPath,omitempty"`
	ACPArgs           []string                  `json:"acpArgs,omitempty"`
	Env               map[string]string         `json:"env,omitempty"`
	Icon              *string                   `json:"icon,omitempty"`
	AuthRequired      *bool                     `json:"authRequired,omitempty"`
	SupportsStreaming *bool                     `json:"supportsStreaming,omitempty"`
	ConnectionType    *ExtAcpConnectionType     `json:"connectionType,omitempty"`
	Endpoint          *string                   `json:"endpoint,omitempty"`
	Models            []string                  `json:"models,omitempty"`
	APIKeyFields      []ExtField                `json:"apiKeyFields,omitempty"`
	YoloMode          *ExtAcpAdapterYoloMode    `json:"yoloMode,omitempty"`
	HealthCheck       *ExtAcpAdapterHealthCheck `json:"healthCheck,omitempty"`
}

// ============ MCP Server Types ============

type ExtMcpTransportType string

const (
	ExtMcpTransportTypeStdio          ExtMcpTransportType = "stdio"
	ExtMcpTransportTypeSSE            ExtMcpTransportType = "sse"
	ExtMcpTransportTypeHTTP           ExtMcpTransportType = "http"
	ExtMcpTransportTypeStreamableHTTP ExtMcpTransportType = "streamable_http"
)

// ExtMcpTransport mirrors the TS discriminated union as a single tagged struct.
type ExtMcpTransport struct {
	Type    ExtMcpTransportType `json:"type"`
	Command *string             `json:"command,omitempty"`
	Args    []string            `json:"args,omitempty"`
	Env     map[string]string   `json:"env,omitempty"`
	URL     *string             `json:"url,omitempty"`
	Headers map[string]string   `json:"headers,omitempty"`
}

type ExtMcpServer struct {
	Name        string          `json:"name"`
	Description *string         `json:"description,omitempty"`
	Transport   ExtMcpTransport `json:"transport"`
	Enabled     *bool           `json:"enabled,omitempty"`
}

// ============ Assistant Types ============

type ExtAssistant struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Description     *string  `json:"description,omitempty"`
	Avatar          *string  `json:"avatar,omitempty"`
	PresetAgentType string   `json:"presetAgentType"`
	ContextFile     string   `json:"contextFile"`
	Models          []string `json:"models,omitempty"`
	EnabledSkills   []string `json:"enabledSkills,omitempty"`
	Prompts         []string `json:"prompts,omitempty"`
}

type ExtAgent = ExtAssistant

// ============ Skill Types ============

type ExtSkill struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	File        string  `json:"file"`
}

// ============ Channel Plugin Types ============

type ExtChannelPlugin struct {
	Type             string     `json:"type"`
	Name             string     `json:"name"`
	Description      *string    `json:"description,omitempty"`
	Icon             *string    `json:"icon,omitempty"`
	EntryPoint       string     `json:"entryPoint"`
	CredentialFields []ExtField `json:"credentialFields,omitempty"`
	ConfigFields     []ExtField `json:"configFields,omitempty"`
}

// ============ WebUI Types ============

type ExtApiRoute struct {
	Path          string  `json:"path"`
	EntryPoint    string  `json:"entryPoint"`
	Description   *string `json:"description,omitempty"`
	Auth          *bool   `json:"auth,omitempty"`
	hasEntryPoint bool    `json:"-"`
}

func (route *ExtApiRoute) UnmarshalJSON(data []byte) error {
	var raw struct {
		EntryPoint *json.RawMessage `json:"entryPoint"`
	}
	if err := decodeStrictJSON(data, &raw); err != nil {
		return err
	}

	type extAPIRouteAlias ExtApiRoute
	var alias extAPIRouteAlias
	if err := decodeStrictJSON(data, &alias); err != nil {
		return err
	}

	*route = ExtApiRoute(alias)
	route.hasEntryPoint = raw.EntryPoint != nil
	return nil
}

type ExtWsHandler struct {
	Namespace     string  `json:"namespace"`
	EntryPoint    string  `json:"entryPoint"`
	Description   *string `json:"description,omitempty"`
	hasNamespace  bool    `json:"-"`
	hasEntryPoint bool    `json:"-"`
}

func (handler *ExtWsHandler) UnmarshalJSON(data []byte) error {
	var raw struct {
		Namespace  *json.RawMessage `json:"namespace"`
		EntryPoint *json.RawMessage `json:"entryPoint"`
	}
	if err := decodeStrictJSON(data, &raw); err != nil {
		return err
	}

	type extWsHandlerAlias ExtWsHandler
	var alias extWsHandlerAlias
	if err := decodeStrictJSON(data, &alias); err != nil {
		return err
	}

	*handler = ExtWsHandler(alias)
	handler.hasNamespace = raw.Namespace != nil
	handler.hasEntryPoint = raw.EntryPoint != nil
	return nil
}

type ExtMiddlewareOrder string

const (
	ExtMiddlewareOrderBefore ExtMiddlewareOrder = "before"
	ExtMiddlewareOrderAfter  ExtMiddlewareOrder = "after"
)

type ExtMiddleware struct {
	EntryPoint    string              `json:"entryPoint"`
	Description   *string             `json:"description,omitempty"`
	ApplyTo       *string             `json:"applyTo,omitempty"`
	Order         *ExtMiddlewareOrder `json:"order,omitempty"`
	hasEntryPoint bool                `json:"-"`
}

func (middleware *ExtMiddleware) UnmarshalJSON(data []byte) error {
	var raw struct {
		EntryPoint *json.RawMessage `json:"entryPoint"`
	}
	if err := decodeStrictJSON(data, &raw); err != nil {
		return err
	}

	type extMiddlewareAlias ExtMiddleware
	var alias extMiddlewareAlias
	if err := decodeStrictJSON(data, &alias); err != nil {
		return err
	}

	*middleware = ExtMiddleware(alias)
	middleware.hasEntryPoint = raw.EntryPoint != nil
	return nil
}

type ExtStaticAsset struct {
	URLPrefix    string  `json:"urlPrefix"`
	Directory    string  `json:"directory"`
	Description  *string `json:"description,omitempty"`
	hasDirectory bool    `json:"-"`
}

func (asset *ExtStaticAsset) UnmarshalJSON(data []byte) error {
	var raw struct {
		Directory *json.RawMessage `json:"directory"`
	}
	if err := decodeStrictJSON(data, &raw); err != nil {
		return err
	}

	type extStaticAssetAlias ExtStaticAsset
	var alias extStaticAssetAlias
	if err := decodeStrictJSON(data, &alias); err != nil {
		return err
	}

	*asset = ExtStaticAsset(alias)
	asset.hasDirectory = raw.Directory != nil
	return nil
}

type ExtWebui struct {
	APIRoutes    []ExtApiRoute    `json:"apiRoutes,omitempty"`
	WSHandlers   []ExtWsHandler   `json:"wsHandlers,omitempty"`
	Middleware   []ExtMiddleware  `json:"middleware,omitempty"`
	StaticAssets []ExtStaticAsset `json:"staticAssets,omitempty"`
}

// ============ Theme Types ============

type ExtTheme struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	File    string  `json:"file"`
	Cover   *string `json:"cover,omitempty"`
	hasID   bool    `json:"-"`
	hasName bool    `json:"-"`
	hasFile bool    `json:"-"`
}

func (theme *ExtTheme) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID   *json.RawMessage `json:"id"`
		Name *json.RawMessage `json:"name"`
		File *json.RawMessage `json:"file"`
	}
	if err := decodeStrictJSON(data, &raw); err != nil {
		return err
	}

	type extThemeAlias ExtTheme
	var alias extThemeAlias
	if err := decodeStrictJSON(data, &alias); err != nil {
		return err
	}

	*theme = ExtTheme(alias)
	theme.hasID = raw.ID != nil
	theme.hasName = raw.Name != nil
	theme.hasFile = raw.File != nil
	return nil
}

// ============ Model Provider Types ============

type ExtModelProvider struct {
	ID       string   `json:"id"`
	Platform string   `json:"platform"`
	Name     string   `json:"name"`
	BaseURL  *string  `json:"baseUrl,omitempty"`
	Models   []string `json:"models,omitempty"`
	Logo     *string  `json:"logo,omitempty"`
}

// ============ Settings Tab Types ============

var BUILTIN_SETTINGS_TAB_IDS = []string{
	"gemini",
	"model",
	"agent",
	"tools",
	"display",
	"webui",
	"system",
	"about",
}

type ExtSettingsTabPlacement string

const (
	ExtSettingsTabPlacementBefore ExtSettingsTabPlacement = "before"
	ExtSettingsTabPlacementAfter  ExtSettingsTabPlacement = "after"
)

type ExtSettingsTabPosition struct {
	Anchor    string                  `json:"anchor"`
	Placement ExtSettingsTabPlacement `json:"placement"`
}

type ExtSettingsTab struct {
	ID         string                  `json:"id"`
	Name       string                  `json:"name"`
	Icon       *string                 `json:"icon,omitempty"`
	EntryPoint string                  `json:"entryPoint"`
	Position   *ExtSettingsTabPosition `json:"position,omitempty"`
	Order      *float64                `json:"order,omitempty"`
}

// ============ Contributes Types ============

type ExtContributes struct {
	ACPAdapters    []ExtAcpAdapter    `json:"acpAdapters,omitempty"`
	MCPServers     []ExtMcpServer     `json:"mcpServers,omitempty"`
	Assistants     []ExtAssistant     `json:"assistants,omitempty"`
	Agents         []ExtAssistant     `json:"agents,omitempty"`
	Skills         []ExtSkill         `json:"skills,omitempty"`
	ChannelPlugins []ExtChannelPlugin `json:"channelPlugins,omitempty"`
	Webui          *ExtWebui          `json:"webui,omitempty"`
	Themes         []ExtTheme         `json:"themes,omitempty"`
	SettingsTabs   []ExtSettingsTab   `json:"settingsTabs,omitempty"`
	ModelProviders []ExtModelProvider `json:"modelProviders,omitempty"`
}

// ============ Full Manifest Types ============

type ExtensionManifest struct {
	ExtensionMeta
	Schema      *string        `json:"$schema,omitempty"`
	Contributes ExtContributes `json:"contributes"`
}

type ExtensionSource string

const (
	ExtensionSourceLocal   ExtensionSource = "local"
	ExtensionSourceAppData ExtensionSource = "appdata"
	ExtensionSourceEnv     ExtensionSource = "env"
)

type LoadedExtension struct {
	Manifest  ExtensionManifest `json:"manifest"`
	Directory string            `json:"directory"`
	Source    ExtensionSource   `json:"source"`
}

// ParseExtensionManifest strictly decodes a manifest JSON payload, applies
// defaults, then validates it.
func ParseExtensionManifest(data []byte) (*ExtensionManifest, error) {
	var manifest ExtensionManifest
	if err := decodeStrictJSON(data, &manifest); err != nil {
		return nil, err
	}

	if err := ValidateExtensionManifest(&manifest); err != nil {
		return nil, err
	}

	return &manifest, nil
}

func ValidateExtensionManifest(manifest *ExtensionManifest) error {
	if manifest == nil {
		return fmt.Errorf("extension manifest is required")
	}

	manifest.ApplyDefaults()
	return manifest.Validate()
}

func ValidateExtContributes(contributes *ExtContributes) error {
	if contributes == nil {
		return fmt.Errorf("contributes is required")
	}

	contributes.ApplyDefaults()
	return contributes.Validate()
}

func (manifest *ExtensionManifest) ApplyDefaults() {
	if manifest == nil {
		return
	}

	manifest.ExtensionMeta.ApplyDefaults()
	manifest.Contributes.ApplyDefaults()
}

func (manifest ExtensionManifest) Validate() error {
	if err := manifest.ExtensionMeta.Validate(); err != nil {
		return err
	}

	if err := manifest.Contributes.Validate(); err != nil {
		return prefixError("contributes", err)
	}

	return nil
}

func (meta *ExtensionMeta) ApplyDefaults() {
	if meta == nil {
		return
	}

	if meta.I18n != nil {
		meta.I18n.ApplyDefaults()
	}

	if meta.Permissions != nil {
		meta.Permissions.ApplyDefaults()
	}
}

func (meta ExtensionMeta) Validate() error {
	if !extensionNamePattern.MatchString(meta.Name) {
		return fmt.Errorf("name: extension name must be kebab-case")
	}

	if len(meta.Name) < 2 {
		return fmt.Errorf("name: extension name must be at least 2 characters")
	}

	if len(meta.Name) > 64 {
		return fmt.Errorf("name: extension name must be at most 64 characters")
	}

	if !ValidateExtensionName(meta.Name) {
		return fmt.Errorf(
			"name: extension name cannot start with reserved prefixes: %s",
			strings.Join(RESERVED_NAME_PREFIXES, ", "),
		)
	}

	if meta.DisplayName == "" {
		return fmt.Errorf("displayName: display name is required")
	}

	if !semverPattern.MatchString(meta.Version) {
		return fmt.Errorf("version: version must be semver format (e.g., 1.0.0)")
	}

	if meta.Homepage != nil && !isValidURL(*meta.Homepage) {
		return fmt.Errorf("homepage: homepage must be a valid URL")
	}

	if meta.APIVersion != nil && !semverRangePattern.MatchString(*meta.APIVersion) {
		return fmt.Errorf("apiVersion: apiVersion must be semver format")
	}

	for dependencyName, dependencyVersion := range meta.Dependencies {
		if !semverRangePattern.MatchString(dependencyVersion) {
			return fmt.Errorf(
				"dependencies.%s: dependency version must be semver format",
				dependencyName,
			)
		}
	}

	if meta.Engine != nil {
		if err := meta.Engine.Validate(); err != nil {
			return prefixError("engine", err)
		}
	}

	if meta.I18n != nil {
		if err := meta.I18n.Validate(); err != nil {
			return prefixError("i18n", err)
		}
	}

	if meta.Lifecycle != nil {
		if err := meta.Lifecycle.Validate(); err != nil {
			return prefixError("lifecycle", err)
		}
	}

	if meta.Permissions != nil {
		if err := meta.Permissions.Validate(); err != nil {
			return prefixError("permissions", err)
		}
	}

	return nil
}

func (engine ExtensionEngine) Validate() error {
	if engine.AionUI != nil && !semverRangePattern.MatchString(*engine.AionUI) {
		return fmt.Errorf("aionui: engine version must be semver format")
	}

	return nil
}

func (config *ExtI18nConfig) ApplyDefaults() {
	if config == nil {
		return
	}

	if config.LocalesDir == nil {
		config.LocalesDir = ptr("i18n")
	}

	if config.DefaultLocale == nil {
		config.DefaultLocale = ptr("en-US")
	}
}

func (config ExtI18nConfig) Validate() error {
	return nil
}

func (lifecycle ExtLifecycle) Validate() error {
	if lifecycle.OnInstall != nil {
		if err := lifecycle.OnInstall.Validate(); err != nil {
			return prefixError("onInstall", err)
		}
	}

	if lifecycle.OnActivate != nil {
		if err := lifecycle.OnActivate.Validate(); err != nil {
			return prefixError("onActivate", err)
		}
	}

	if lifecycle.OnDeactivate != nil {
		if err := lifecycle.OnDeactivate.Validate(); err != nil {
			return prefixError("onDeactivate", err)
		}
	}

	if lifecycle.OnUninstall != nil {
		if err := lifecycle.OnUninstall.Validate(); err != nil {
			return prefixError("onUninstall", err)
		}
	}

	return nil
}

func (hook ExtLifecycleHook) Validate() error {
	if !hook.hasScript {
		return fmt.Errorf("script: required")
	}

	if hook.Timeout != nil && *hook.Timeout <= 0 {
		return fmt.Errorf("timeout: timeout must be a positive integer")
	}

	return nil
}

func (permissions *ExtPermissions) ApplyDefaults() {
	if permissions == nil {
		return
	}

	if permissions.Storage == nil {
		permissions.Storage = ptr(false)
	}

	if permissions.Network == nil {
		permissions.Network = &ExtNetworkPermission{Boolean: ptr(false)}
	}

	if permissions.Shell == nil {
		permissions.Shell = ptr(false)
	}

	if permissions.Filesystem == nil {
		permissions.Filesystem = ptr(ExtFilesystemScopeExtensionOnly)
	}

	if permissions.Clipboard == nil {
		permissions.Clipboard = ptr(false)
	}

	if permissions.ActiveUser == nil {
		permissions.ActiveUser = ptr(false)
	}

	if permissions.Events == nil {
		permissions.Events = ptr(true)
	}
}

func (permissions ExtPermissions) Validate() error {
	if permissions.Network != nil {
		if err := permissions.Network.Validate(); err != nil {
			return prefixError("network", err)
		}
	}

	if permissions.Filesystem != nil {
		switch *permissions.Filesystem {
		case ExtFilesystemScopeExtensionOnly, ExtFilesystemScopeWorkspace, ExtFilesystemScopeFull:
		default:
			return fmt.Errorf("filesystem: filesystem must be one of extension-only, workspace, full")
		}
	}

	return nil
}

func (permission ExtNetworkPermission) Validate() error {
	if permission.Boolean != nil {
		return nil
	}

	if len(permission.AllowedDomains) == 0 {
		return fmt.Errorf("allowedDomains: allowedDomains must contain at least one domain")
	}

	return nil
}

func (field ExtField) Validate() error {
	if !field.hasKey {
		return fmt.Errorf("key: required")
	}

	if !field.hasLabel {
		return fmt.Errorf("label: required")
	}

	if !field.hasType {
		return fmt.Errorf("type: required")
	}

	switch field.Type {
	case ExtFieldTypeText, ExtFieldTypePassword, ExtFieldTypeSelect, ExtFieldTypeNumber, ExtFieldTypeBoolean:
	default:
		return fmt.Errorf("type: field type must be one of text, password, select, number, boolean")
	}

	if !isAllowedFieldDefault(field.Default) {
		return fmt.Errorf("default: default must be string, number, or boolean")
	}

	return nil
}

func (adapter *ExtAcpAdapter) ApplyDefaults() {
	if adapter == nil {
		return
	}

	if adapter.ConnectionType == nil {
		adapter.ConnectionType = ptr(ExtAcpConnectionTypeCLI)
	}
}

func (adapter ExtAcpAdapter) Validate() error {
	if adapter.ID == "" {
		return fmt.Errorf("id: ACP adapter id is required")
	}

	if adapter.Name == "" {
		return fmt.Errorf("name: ACP adapter name is required")
	}

	if adapter.ConnectionType == nil {
		return fmt.Errorf("connectionType: connection type is required")
	}

	switch *adapter.ConnectionType {
	case ExtAcpConnectionTypeCLI, ExtAcpConnectionTypeStdio, ExtAcpConnectionTypeWebSocket, ExtAcpConnectionTypeHTTP:
	default:
		return fmt.Errorf("connectionType: connection type must be one of cli, stdio, websocket, http")
	}

	for index, field := range adapter.APIKeyFields {
		if err := field.Validate(); err != nil {
			return prefixError(fmt.Sprintf("apiKeyFields[%d]", index), err)
		}
	}

	if adapter.YoloMode != nil {
		if err := adapter.YoloMode.Validate(); err != nil {
			return prefixError("yoloMode", err)
		}
	}

	if adapter.HealthCheck != nil {
		if err := adapter.HealthCheck.Validate(); err != nil {
			return prefixError("healthCheck", err)
		}
	}

	switch *adapter.ConnectionType {
	case ExtAcpConnectionTypeCLI, ExtAcpConnectionTypeStdio:
		if !hasTruthyString(adapter.CLICommand) && !hasTruthyString(adapter.DefaultCLIPath) {
			return fmt.Errorf(
				"connectionType: CLI/stdio adapters require cliCommand or defaultCliPath; websocket/http adapters require endpoint",
			)
		}
	case ExtAcpConnectionTypeWebSocket, ExtAcpConnectionTypeHTTP:
		if !hasTruthyString(adapter.Endpoint) {
			return fmt.Errorf(
				"connectionType: CLI/stdio adapters require cliCommand or defaultCliPath; websocket/http adapters require endpoint",
			)
		}
	}

	return nil
}

func (mode ExtAcpAdapterYoloMode) Validate() error {
	switch mode.Type {
	case ExtAcpAdapterYoloModeTypeSession, ExtAcpAdapterYoloModeTypeGlobal:
		return nil
	default:
		return fmt.Errorf("type: yoloMode.type must be one of session, global")
	}
}

func (healthCheck ExtAcpAdapterHealthCheck) Validate() error {
	if !healthCheck.hasVersion {
		return fmt.Errorf("versionCommand: required")
	}

	return nil
}

func (server *ExtMcpServer) ApplyDefaults() {
	if server == nil {
		return
	}

	if server.Enabled == nil {
		server.Enabled = ptr(true)
	}
}

func (server ExtMcpServer) Validate() error {
	if server.Name == "" {
		return fmt.Errorf("name: MCP server name is required")
	}

	if err := server.Transport.Validate(); err != nil {
		return prefixError("transport", err)
	}

	return nil
}

func (transport ExtMcpTransport) Validate() error {
	switch transport.Type {
	case ExtMcpTransportTypeStdio:
		if transport.Command == nil {
			return fmt.Errorf("command: stdio transport requires command")
		}
	case ExtMcpTransportTypeSSE, ExtMcpTransportTypeHTTP, ExtMcpTransportTypeStreamableHTTP:
		if transport.URL == nil {
			return fmt.Errorf("url: %s transport requires url", transport.Type)
		}
	default:
		return fmt.Errorf("type: unsupported transport type %q", transport.Type)
	}

	return nil
}

func (assistant ExtAssistant) Validate() error {
	if assistant.ID == "" {
		return fmt.Errorf("id: assistant id is required")
	}

	if assistant.Name == "" {
		return fmt.Errorf("name: assistant name is required")
	}

	if assistant.PresetAgentType == "" {
		return fmt.Errorf("presetAgentType: presetAgentType must be a non-empty string")
	}

	if assistant.ContextFile == "" {
		return fmt.Errorf("contextFile: contextFile is required")
	}

	return nil
}

func (skill ExtSkill) Validate() error {
	if skill.Name == "" {
		return fmt.Errorf("name: skill name is required")
	}

	if skill.File == "" {
		return fmt.Errorf("file: skill file path is required")
	}

	return nil
}

func (plugin ExtChannelPlugin) Validate() error {
	if plugin.Type == "" {
		return fmt.Errorf("type: channel plugin type is required")
	}

	if plugin.Name == "" {
		return fmt.Errorf("name: channel plugin name is required")
	}

	if plugin.EntryPoint == "" {
		return fmt.Errorf("entryPoint: entryPoint is required")
	}

	for index, field := range plugin.CredentialFields {
		if err := field.Validate(); err != nil {
			return prefixError(fmt.Sprintf("credentialFields[%d]", index), err)
		}
	}

	for index, field := range plugin.ConfigFields {
		if err := field.Validate(); err != nil {
			return prefixError(fmt.Sprintf("configFields[%d]", index), err)
		}
	}

	return nil
}

func (route *ExtApiRoute) ApplyDefaults() {
	if route == nil {
		return
	}

	if route.Auth == nil {
		route.Auth = ptr(true)
	}
}

func (route ExtApiRoute) Validate() error {
	if route.Path == "" {
		return fmt.Errorf("path: WebUI route path is required")
	}

	if !route.hasEntryPoint {
		return fmt.Errorf("entryPoint: required")
	}

	return nil
}

func (handler ExtWsHandler) Validate() error {
	if !handler.hasNamespace {
		return fmt.Errorf("namespace: required")
	}

	if !handler.hasEntryPoint {
		return fmt.Errorf("entryPoint: required")
	}

	return nil
}

func (middleware *ExtMiddleware) ApplyDefaults() {
	if middleware == nil {
		return
	}

	if middleware.ApplyTo == nil {
		middleware.ApplyTo = ptr("/**")
	}

	if middleware.Order == nil {
		middleware.Order = ptr(ExtMiddlewareOrderBefore)
	}
}

func (middleware ExtMiddleware) Validate() error {
	if !middleware.hasEntryPoint {
		return fmt.Errorf("entryPoint: required")
	}

	if middleware.Order != nil {
		switch *middleware.Order {
		case ExtMiddlewareOrderBefore, ExtMiddlewareOrderAfter:
		default:
			return fmt.Errorf("order: order must be one of before, after")
		}
	}

	return nil
}

func (asset ExtStaticAsset) Validate() error {
	if asset.URLPrefix == "" {
		return fmt.Errorf("urlPrefix: WebUI static asset urlPrefix is required")
	}

	if !asset.hasDirectory {
		return fmt.Errorf("directory: required")
	}

	return nil
}

func (webui *ExtWebui) ApplyDefaults() {
	if webui == nil {
		return
	}

	for index := range webui.APIRoutes {
		webui.APIRoutes[index].ApplyDefaults()
	}

	for index := range webui.Middleware {
		webui.Middleware[index].ApplyDefaults()
	}
}

func (webui ExtWebui) Validate() error {
	for index, route := range webui.APIRoutes {
		if err := route.Validate(); err != nil {
			return prefixError(fmt.Sprintf("apiRoutes[%d]", index), err)
		}
	}

	for index, handler := range webui.WSHandlers {
		if err := handler.Validate(); err != nil {
			return prefixError(fmt.Sprintf("wsHandlers[%d]", index), err)
		}
	}

	for index, middleware := range webui.Middleware {
		if err := middleware.Validate(); err != nil {
			return prefixError(fmt.Sprintf("middleware[%d]", index), err)
		}
	}

	for index, asset := range webui.StaticAssets {
		if err := asset.Validate(); err != nil {
			return prefixError(fmt.Sprintf("staticAssets[%d]", index), err)
		}
	}

	return nil
}

func (provider ExtModelProvider) Validate() error {
	if provider.ID == "" {
		return fmt.Errorf("id: model provider id is required")
	}

	if provider.Platform == "" {
		return fmt.Errorf("platform: platform is required")
	}

	if provider.Name == "" {
		return fmt.Errorf("name: provider name is required")
	}

	return nil
}

func (theme ExtTheme) Validate() error {
	if !theme.hasID {
		return fmt.Errorf("id: required")
	}

	if !theme.hasName {
		return fmt.Errorf("name: required")
	}

	if !theme.hasFile {
		return fmt.Errorf("file: required")
	}

	return nil
}

func (tab *ExtSettingsTab) ApplyDefaults() {
	if tab == nil {
		return
	}

	if tab.Order == nil {
		tab.Order = ptr(100.0)
	}
}

func (tab ExtSettingsTab) Validate() error {
	if tab.ID == "" {
		return fmt.Errorf("id: settings tab id is required")
	}

	if tab.Name == "" {
		return fmt.Errorf("name: settings tab name is required")
	}

	if tab.EntryPoint == "" {
		return fmt.Errorf("entryPoint: entryPoint is required")
	}

	if tab.Position != nil {
		if err := tab.Position.Validate(); err != nil {
			return prefixError("position", err)
		}
	}

	return nil
}

func (position ExtSettingsTabPosition) Validate() error {
	if position.Anchor == "" {
		return fmt.Errorf("anchor: anchor is required")
	}

	switch position.Placement {
	case ExtSettingsTabPlacementBefore, ExtSettingsTabPlacementAfter:
		return nil
	default:
		return fmt.Errorf("placement: placement must be one of before, after")
	}
}

func (contributes *ExtContributes) ApplyDefaults() {
	if contributes == nil {
		return
	}

	for index := range contributes.ACPAdapters {
		contributes.ACPAdapters[index].ApplyDefaults()
	}

	for index := range contributes.MCPServers {
		contributes.MCPServers[index].ApplyDefaults()
	}

	if contributes.Webui != nil {
		contributes.Webui.ApplyDefaults()
	}

	for index := range contributes.SettingsTabs {
		contributes.SettingsTabs[index].ApplyDefaults()
	}
}

func (contributes ExtContributes) Validate() error {
	for index, adapter := range contributes.ACPAdapters {
		if err := adapter.Validate(); err != nil {
			return prefixError(fmt.Sprintf("acpAdapters[%d]", index), err)
		}
	}

	for index, server := range contributes.MCPServers {
		if err := server.Validate(); err != nil {
			return prefixError(fmt.Sprintf("mcpServers[%d]", index), err)
		}
	}

	for index, assistant := range contributes.Assistants {
		if err := assistant.Validate(); err != nil {
			return prefixError(fmt.Sprintf("assistants[%d]", index), err)
		}
	}

	for index, agent := range contributes.Agents {
		if err := agent.Validate(); err != nil {
			return prefixError(fmt.Sprintf("agents[%d]", index), err)
		}
	}

	for index, skill := range contributes.Skills {
		if err := skill.Validate(); err != nil {
			return prefixError(fmt.Sprintf("skills[%d]", index), err)
		}
	}

	for index, plugin := range contributes.ChannelPlugins {
		if err := plugin.Validate(); err != nil {
			return prefixError(fmt.Sprintf("channelPlugins[%d]", index), err)
		}
	}

	if contributes.Webui != nil {
		if err := contributes.Webui.Validate(); err != nil {
			return prefixError("webui", err)
		}
	}

	for index, theme := range contributes.Themes {
		if err := theme.Validate(); err != nil {
			return prefixError(fmt.Sprintf("themes[%d]", index), err)
		}
	}

	for index, provider := range contributes.ModelProviders {
		if err := provider.Validate(); err != nil {
			return prefixError(fmt.Sprintf("modelProviders[%d]", index), err)
		}
	}

	for index, tab := range contributes.SettingsTabs {
		if err := tab.Validate(); err != nil {
			return prefixError(fmt.Sprintf("settingsTabs[%d]", index), err)
		}
	}

	if err := validateContributeIDs(contributes); err != nil {
		return err
	}

	return nil
}

func validateContributeIDs(contributes ExtContributes) error {
	if duplicates := findDuplicates(mapACPAdapterIDs(contributes.ACPAdapters)); len(duplicates) > 0 {
		return fmt.Errorf("Duplicate ACP adapter IDs: %s", strings.Join(duplicates, ", "))
	}

	if duplicates := findDuplicates(mapAssistantIDs(contributes.Assistants)); len(duplicates) > 0 {
		return fmt.Errorf("Duplicate assistant IDs: %s", strings.Join(duplicates, ", "))
	}

	if duplicates := findDuplicates(mapAssistantIDs(contributes.Agents)); len(duplicates) > 0 {
		return fmt.Errorf("Duplicate agent IDs: %s", strings.Join(duplicates, ", "))
	}

	if len(contributes.Assistants) > 0 && len(contributes.Agents) > 0 {
		assistantIDs := make(map[string]struct{}, len(contributes.Assistants))
		collisions := make([]string, 0)
		for _, assistant := range contributes.Assistants {
			assistantIDs[assistant.ID] = struct{}{}
		}

		for _, agent := range contributes.Agents {
			if _, ok := assistantIDs[agent.ID]; ok {
				collisions = appendUnique(collisions, agent.ID)
			}
		}

		if len(collisions) > 0 {
			return fmt.Errorf("Agent IDs collide with assistant IDs: %s", strings.Join(collisions, ", "))
		}
	}

	if duplicates := findDuplicates(mapMCPServerNames(contributes.MCPServers)); len(duplicates) > 0 {
		return fmt.Errorf("Duplicate MCP server names: %s", strings.Join(duplicates, ", "))
	}

	if duplicates := findDuplicates(mapSkillNames(contributes.Skills)); len(duplicates) > 0 {
		return fmt.Errorf("Duplicate skill names: %s", strings.Join(duplicates, ", "))
	}

	if duplicates := findDuplicates(mapChannelPluginTypes(contributes.ChannelPlugins)); len(duplicates) > 0 {
		return fmt.Errorf("Duplicate channel plugin types: %s", strings.Join(duplicates, ", "))
	}

	if duplicates := findDuplicates(mapThemeIDs(contributes.Themes)); len(duplicates) > 0 {
		return fmt.Errorf("Duplicate theme IDs: %s", strings.Join(duplicates, ", "))
	}

	if duplicates := findDuplicates(mapSettingsTabIDs(contributes.SettingsTabs)); len(duplicates) > 0 {
		return fmt.Errorf("Duplicate settings tab IDs: %s", strings.Join(duplicates, ", "))
	}

	if contributes.Webui != nil {
		if duplicates := findDuplicates(mapAPIRoutePaths(contributes.Webui.APIRoutes)); len(duplicates) > 0 {
			return fmt.Errorf("Duplicate WebUI API route paths: %s", strings.Join(duplicates, ", "))
		}

		if duplicates := findDuplicates(mapWSHandlerNamespaces(contributes.Webui.WSHandlers)); len(duplicates) > 0 {
			return fmt.Errorf("Duplicate WebUI WS namespaces: %s", strings.Join(duplicates, ", "))
		}

		if duplicates := findDuplicates(mapStaticAssetPrefixes(contributes.Webui.StaticAssets)); len(duplicates) > 0 {
			return fmt.Errorf("Duplicate WebUI static asset prefixes: %s", strings.Join(duplicates, ", "))
		}
	}

	if duplicates := findDuplicates(mapModelProviderIDs(contributes.ModelProviders)); len(duplicates) > 0 {
		return fmt.Errorf("Duplicate model provider IDs: %s", strings.Join(duplicates, ", "))
	}

	return nil
}

func mapACPAdapterIDs(items []ExtAcpAdapter) []string {
	values := make([]string, 0, len(items))
	for _, item := range items {
		values = append(values, item.ID)
	}

	return values
}

func mapAssistantIDs(items []ExtAssistant) []string {
	values := make([]string, 0, len(items))
	for _, item := range items {
		values = append(values, item.ID)
	}

	return values
}

func mapMCPServerNames(items []ExtMcpServer) []string {
	values := make([]string, 0, len(items))
	for _, item := range items {
		values = append(values, item.Name)
	}

	return values
}

func mapSkillNames(items []ExtSkill) []string {
	values := make([]string, 0, len(items))
	for _, item := range items {
		values = append(values, item.Name)
	}

	return values
}

func mapChannelPluginTypes(items []ExtChannelPlugin) []string {
	values := make([]string, 0, len(items))
	for _, item := range items {
		values = append(values, item.Type)
	}

	return values
}

func mapThemeIDs(items []ExtTheme) []string {
	values := make([]string, 0, len(items))
	for _, item := range items {
		values = append(values, item.ID)
	}

	return values
}

func mapSettingsTabIDs(items []ExtSettingsTab) []string {
	values := make([]string, 0, len(items))
	for _, item := range items {
		values = append(values, item.ID)
	}

	return values
}

func mapAPIRoutePaths(items []ExtApiRoute) []string {
	values := make([]string, 0, len(items))
	for _, item := range items {
		values = append(values, item.Path)
	}

	return values
}

func mapWSHandlerNamespaces(items []ExtWsHandler) []string {
	values := make([]string, 0, len(items))
	for _, item := range items {
		values = append(values, item.Namespace)
	}

	return values
}

func mapStaticAssetPrefixes(items []ExtStaticAsset) []string {
	values := make([]string, 0, len(items))
	for _, item := range items {
		values = append(values, item.URLPrefix)
	}

	return values
}

func mapModelProviderIDs(items []ExtModelProvider) []string {
	values := make([]string, 0, len(items))
	for _, item := range items {
		values = append(values, item.ID)
	}

	return values
}

func findDuplicates(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	duplicates := make([]string, 0)
	duplicateSet := make(map[string]struct{})

	for _, value := range values {
		if _, ok := seen[value]; ok {
			if _, recorded := duplicateSet[value]; !recorded {
				duplicates = append(duplicates, value)
				duplicateSet[value] = struct{}{}
			}
			continue
		}

		seen[value] = struct{}{}
	}

	return duplicates
}

func appendUnique(values []string, candidate string) []string {
	for _, value := range values {
		if value == candidate {
			return values
		}
	}

	return append(values, candidate)
}

func decodeStrictJSON(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(target); err != nil {
		return err
	}

	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return fmt.Errorf("unexpected trailing JSON content")
		}

		return err
	}

	return nil
}

func prefixError(path string, err error) error {
	if err == nil {
		return nil
	}

	return fmt.Errorf("%s: %w", path, err)
}

func isValidURL(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}

	return parsed.Scheme != "" && parsed.Host != ""
}

func hasTruthyString(value *string) bool {
	return value != nil && strings.TrimSpace(*value) != ""
}

func isAllowedFieldDefault(value any) bool {
	if value == nil {
		return true
	}

	switch value.(type) {
	case string, bool, float64, float32, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, json.Number:
		return true
	default:
		return false
	}
}

func ptr[T any](value T) *T {
	return &value
}
