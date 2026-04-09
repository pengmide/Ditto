/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package extensions

import (
	"fmt"
	"log"
	"sync"
	"time"
)

type ExtensionState struct {
	Enabled        bool       `json:"enabled"`
	DisabledAt     *time.Time `json:"disabledAt,omitempty"`
	DisabledReason *string    `json:"disabledReason,omitempty"`
	Installed      bool       `json:"installed,omitempty"`
	LastVersion    *string    `json:"lastVersion,omitempty"`
}

type PermissionLevel string

const (
	PermissionLevelSafe      PermissionLevel = "safe"
	PermissionLevelModerate  PermissionLevel = "moderate"
	PermissionLevelDangerous PermissionLevel = "dangerous"
)

type PermissionSummary struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Level       PermissionLevel `json:"level"`
	Granted     bool            `json:"granted"`
}

type ResolvedSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Location    string `json:"location"`
}

type CSSTheme map[string]any

type WebUIContribution struct {
	Config        ExtWebui `json:"config"`
	Directory     string   `json:"directory"`
	ExtensionName string   `json:"extensionName,omitempty"`
}

type ResolvedSettingsTabAnchor struct {
	Anchor    string `json:"anchor"`
	Placement string `json:"placement"`
}

type ResolvedSettingsTab struct {
	ID            string                     `json:"id"`
	Name          string                     `json:"name"`
	Icon          *string                    `json:"icon,omitempty"`
	EntryURL      string                     `json:"entryUrl"`
	Position      *ResolvedSettingsTabAnchor `json:"position,omitempty"`
	Order         int                        `json:"order"`
	ExtensionName string                     `json:"_extensionName"`
}

type ResolvedModelProvider struct {
	ID            string   `json:"id"`
	Platform      string   `json:"platform"`
	Name          string   `json:"name"`
	BaseURL       *string  `json:"baseUrl,omitempty"`
	Models        []string `json:"models"`
	Logo          *string  `json:"logo,omitempty"`
	ExtensionName string   `json:"_extensionName"`
}

type AggregatedExtI18n map[string]map[string]map[string]any

type DisabledExtension struct {
	Name  string         `json:"name"`
	State ExtensionState `json:"state"`
}

type extensionRegistryChannelPluginEntry struct {
	Constructor any `json:"constructor"`
	Meta        any `json:"meta"`
}

type ExtensionRegistry struct {
	mu     sync.RWMutex
	initMu sync.Mutex

	extensions      []LoadedExtension
	initialized     bool
	extensionStates map[string]ExtensionState

	acpAdapters        []map[string]any
	mcpServers         []map[string]any
	assistants         []map[string]any
	agents             []map[string]any
	skills             []ResolvedSkill
	themes             []CSSTheme
	channelPlugins     map[string]extensionRegistryChannelPluginEntry
	webUIContributions []WebUIContribution
	settingsTabs       []ResolvedSettingsTab
	modelProviders     []ResolvedModelProvider
	extI18n            AggregatedExtI18n
}

type extensionRegistryReloadFlight struct {
	done chan struct{}
	err  error
}

type extensionRegistryDependencyMeta struct {
	Name         string
	Version      string
	Dependencies map[string]string
}

type extensionRegistryDependencyIssue struct {
	Message string
}

type extensionRegistryDependencyValidationResult struct {
	Valid     bool
	Issues    []extensionRegistryDependencyIssue
	LoadOrder []string
}

type extensionRegistryEngineCompatibilityIssue struct {
	Extension LoadedExtension
	Issues    []string
}

type extensionRegistryLifecycleEventBus interface {
	EmitLifecycle(event string, payload extensionRegistryLifecyclePayload)
}

type extensionRegistryLifecyclePayload struct {
	ExtensionName string `json:"extensionName"`
	Version       string `json:"version"`
	Timestamp     int64  `json:"timestamp"`
}

type extensionRegistryNoopEventBus struct{}

func (extensionRegistryNoopEventBus) EmitLifecycle(_ string, _ extensionRegistryLifecyclePayload) {}

var (
	extensionRegistrySingletonMu    sync.Mutex
	extensionRegistryInstance       *ExtensionRegistry
	extensionRegistryReloadInFlight *extensionRegistryReloadFlight
	extensionRegistryEventBus       extensionRegistryLifecycleEventBus = extensionRegistryNoopEventBus{}
)

const extensionRegistryEventRegistryReloaded = "registry.reloaded"

func GetExtensionRegistryInstance() *ExtensionRegistry {
	extensionRegistrySingletonMu.Lock()
	defer extensionRegistrySingletonMu.Unlock()

	if extensionRegistryInstance == nil {
		extensionRegistryInstance = newExtensionRegistry()
	}

	return extensionRegistryInstance
}

func GetInstance() *ExtensionRegistry {
	return GetExtensionRegistryInstance()
}

func ResetExtensionRegistryInstance() {
	extensionRegistrySingletonMu.Lock()
	extensionRegistryInstance = nil
	extensionRegistryReloadInFlight = nil
	extensionRegistrySingletonMu.Unlock()
}

func ResetInstance() {
	ResetExtensionRegistryInstance()
}

func HotReloadExtensionRegistry() error {
	extensionRegistrySingletonMu.Lock()
	if extensionRegistryReloadInFlight != nil {
		flight := extensionRegistryReloadInFlight
		extensionRegistrySingletonMu.Unlock()
		<-flight.done
		return flight.err
	}

	flight := &extensionRegistryReloadFlight{
		done: make(chan struct{}),
	}
	extensionRegistryReloadInFlight = flight
	extensionRegistrySingletonMu.Unlock()

	newRegistry := newExtensionRegistry()
	err := newRegistry.Initialize()
	if err == nil && newRegistry.IsInitialized() {
		extensionRegistrySingletonMu.Lock()
		extensionRegistryInstance = newRegistry
		extensionRegistrySingletonMu.Unlock()

		extensionRegistryEventBus.EmitLifecycle(
			extensionRegistryEventRegistryReloaded,
			extensionRegistryLifecyclePayload{
				ExtensionName: "*",
				Version:       "0.0.0",
				Timestamp:     time.Now().UnixMilli(),
			},
		)
	}

	extensionRegistrySingletonMu.Lock()
	flight.err = err
	close(flight.done)
	extensionRegistryReloadInFlight = nil
	extensionRegistrySingletonMu.Unlock()

	return err
}

func HotReload() error {
	return HotReloadExtensionRegistry()
}

func newExtensionRegistry() *ExtensionRegistry {
	return &ExtensionRegistry{
		extensionStates: make(map[string]ExtensionState),
		channelPlugins:  make(map[string]extensionRegistryChannelPluginEntry),
		extI18n:         make(AggregatedExtI18n),
	}
}

func (registry *ExtensionRegistry) Initialize() error {
	if registry == nil {
		return extensionRegistryTodo("ExtensionRegistry receiver is nil")
	}

	registry.initMu.Lock()
	defer registry.initMu.Unlock()

	registry.mu.RLock()
	if registry.initialized {
		registry.mu.RUnlock()
		return nil
	}
	registry.mu.RUnlock()

	log.Printf("[Extensions] Initializing extension registry...")
	startTime := time.Now()

	loaded, err := extensionRegistryLoadAllExtensions()
	if err != nil {
		log.Printf("[Extensions] Failed to initialize registry: %v", err)
		return err
	}

	compatible, incompatible, err := extensionRegistryFilterByEngineCompatibility(loaded)
	if err != nil {
		log.Printf("[Extensions] Failed to initialize registry: %v", err)
		return err
	}
	if len(incompatible) > 0 {
		log.Printf("[Extensions] %d extension(s) skipped due to engine incompatibility", len(incompatible))
	}
	loaded = compatible

	dependencyMeta := make([]extensionRegistryDependencyMeta, 0, len(loaded))
	for _, ext := range loaded {
		dependencyMeta = append(dependencyMeta, extensionRegistryDependencyMeta{
			Name:         ext.Manifest.Name,
			Version:      ext.Manifest.Version,
			Dependencies: ext.Manifest.Dependencies,
		})
	}

	dependencyResult, err := extensionRegistryValidateDependencies(dependencyMeta)
	if err != nil {
		log.Printf("[Extensions] Failed to initialize registry: %v", err)
		return err
	}
	if dependencyResult != nil && !dependencyResult.Valid {
		for _, issue := range dependencyResult.Issues {
			log.Printf("[Extensions] Dependency issue: %s", issue.Message)
		}
	}

	if dependencyResult != nil {
		sortedMeta, sortErr := extensionRegistrySortByDependencyOrder(dependencyMeta, dependencyResult.LoadOrder)
		if sortErr != nil {
			log.Printf("[Extensions] Failed to initialize registry: %v", sortErr)
			return sortErr
		}

		loadedByName := make(map[string]LoadedExtension, len(loaded))
		for _, ext := range loaded {
			loadedByName[ext.Manifest.Name] = ext
		}

		reordered := make([]LoadedExtension, 0, len(sortedMeta))
		for _, item := range sortedMeta {
			loadedExtension, ok := loadedByName[item.Name]
			if ok {
				reordered = append(reordered, loadedExtension)
			}
		}
		loaded = reordered
	}

	persistedStates := extensionRegistryLoadPersistedStates()
	nextStates := make(map[string]ExtensionState, len(loaded))
	for _, ext := range loaded {
		if persisted, ok := persistedStates[ext.Manifest.Name]; ok {
			nextStates[ext.Manifest.Name] = cloneExtensionState(persisted)
			continue
		}

		nextStates[ext.Manifest.Name] = ExtensionState{
			Enabled:     true,
			Installed:   false,
			LastVersion: extensionRegistryOptionalStringPtr(ext.Manifest.Version),
		}
	}

	for _, ext := range loaded {
		state := nextStates[ext.Manifest.Name]
		if !state.Enabled {
			continue
		}

		isFirstInstall, isUpgrade := extensionRegistryNeedsInstallHook(
			ext.Manifest.Name,
			ext.Manifest.Version,
			persistedStates,
		)
		isFirstTime := isFirstInstall || isUpgrade

		if activateErr := extensionRegistryActivateExtension(ext, isFirstTime); activateErr != nil {
			log.Printf(
				`[Extensions] Lifecycle activation failed for "%s": %v`,
				ext.Manifest.Name,
				activateErr,
			)
			continue
		}

		state.Installed = true
		state.LastVersion = extensionRegistryOptionalStringPtr(ext.Manifest.Version)
		nextStates[ext.Manifest.Name] = state
	}

	extensionRegistrySavePersistedStates(nextStates)

	registry.mu.Lock()
	registry.extensions = cloneLoadedExtensions(loaded)
	registry.extensionStates = cloneExtensionStateMap(nextStates)
	registry.mu.Unlock()

	if err := registry.resolveContributions(); err != nil {
		log.Printf("[Extensions] Failed to initialize registry: %v", err)
		return err
	}

	registry.mu.Lock()
	registry.initialized = true
	extensionsCount := len(registry.extensions)
	acpAdaptersCount := len(registry.acpAdapters)
	mcpServersCount := len(registry.mcpServers)
	assistantsCount := len(registry.assistants)
	agentsCount := len(registry.agents)
	skillsCount := len(registry.skills)
	themesCount := len(registry.themes)
	channelPluginsCount := len(registry.channelPlugins)
	webUIContributionsCount := len(registry.webUIContributions)
	settingsTabsCount := len(registry.settingsTabs)
	modelProvidersCount := len(registry.modelProviders)
	extI18nLocaleCount := len(registry.extI18n)
	registry.mu.Unlock()

	log.Printf(
		"[Extensions] Registry initialized in %dms: %d extension(s), %d adapter(s), %d MCP server(s), %d assistant(s), %d agent(s), %d skill(s), %d theme(s), %d channel plugin(s), %d webui contribution(s), %d settings tab(s), %d model provider(s), %d i18n locale(s)",
		time.Since(startTime).Milliseconds(),
		extensionsCount,
		acpAdaptersCount,
		mcpServersCount,
		assistantsCount,
		agentsCount,
		skillsCount,
		themesCount,
		channelPluginsCount,
		webUIContributionsCount,
		settingsTabsCount,
		modelProvidersCount,
		extI18nLocaleCount,
	)

	return nil
}

func (registry *ExtensionRegistry) DisableExtension(name string, reason *string) (bool, error) {
	if registry == nil {
		return false, extensionRegistryTodo("ExtensionRegistry receiver is nil")
	}

	registry.mu.RLock()
	state, ok := registry.extensionStates[name]
	registry.mu.RUnlock()
	if !ok {
		log.Printf(`[Extensions] Cannot disable: extension "%s" not found`, name)
		return false, nil
	}
	if !state.Enabled {
		log.Printf(`[Extensions] Extension "%s" is already disabled`, name)
		return false, nil
	}

	if ext, ok := registry.findExtensionByName(name); ok {
		if err := extensionRegistryDeactivateExtension(ext); err != nil {
			log.Printf(`[Extensions] Deactivation hook failed for "%s": %v`, name, err)
		}
	}

	now := time.Now()
	state.Enabled = false
	state.DisabledAt = &now
	state.DisabledReason = extensionRegistryCloneOptionalString(reason)

	registry.mu.Lock()
	registry.extensionStates[name] = state
	stateSnapshot := cloneExtensionStateMap(registry.extensionStates)
	registry.mu.Unlock()

	log.Printf(
		`[Extensions] Disabled extension "%s"%s`,
		name,
		extensionRegistryFormatDisableReason(reason),
	)

	extensionRegistrySavePersistedStates(stateSnapshot)

	if err := registry.resolveContributions(); err != nil {
		return false, err
	}

	return true, nil
}

func (registry *ExtensionRegistry) EnableExtension(name string) (bool, error) {
	if registry == nil {
		return false, extensionRegistryTodo("ExtensionRegistry receiver is nil")
	}

	registry.mu.RLock()
	state, ok := registry.extensionStates[name]
	registry.mu.RUnlock()
	if !ok {
		log.Printf(`[Extensions] Cannot enable: extension "%s" not found`, name)
		return false, nil
	}
	if state.Enabled {
		log.Printf(`[Extensions] Extension "%s" is already enabled`, name)
		return false, nil
	}

	state.Enabled = true
	state.DisabledAt = nil
	state.DisabledReason = nil

	registry.mu.Lock()
	registry.extensionStates[name] = state
	registry.mu.Unlock()

	if ext, ok := registry.findExtensionByName(name); ok {
		if err := extensionRegistryActivateExtension(ext, false); err != nil {
			log.Printf(`[Extensions] Activation hook failed for "%s": %v`, name, err)
		}
	}

	log.Printf(`[Extensions] Enabled extension "%s"`, name)

	registry.mu.RLock()
	stateSnapshot := cloneExtensionStateMap(registry.extensionStates)
	registry.mu.RUnlock()
	extensionRegistrySavePersistedStates(stateSnapshot)

	if err := registry.resolveContributions(); err != nil {
		return false, err
	}

	return true, nil
}

func (registry *ExtensionRegistry) IsExtensionEnabled(name string) bool {
	if registry == nil {
		return false
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()

	state, ok := registry.extensionStates[name]
	return ok && state.Enabled
}

func (registry *ExtensionRegistry) GetExtensionState(name string) *ExtensionState {
	if registry == nil {
		return nil
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()

	state, ok := registry.extensionStates[name]
	if !ok {
		return nil
	}

	cloned := cloneExtensionState(state)
	return &cloned
}

func (registry *ExtensionRegistry) GetDisabledExtensions() []DisabledExtension {
	if registry == nil {
		return nil
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()

	result := make([]DisabledExtension, 0)
	for name, state := range registry.extensionStates {
		if !state.Enabled {
			result = append(result, DisabledExtension{
				Name:  name,
				State: cloneExtensionState(state),
			})
		}
	}

	return result
}

func (registry *ExtensionRegistry) GetExtensionPermissions(name string) []PermissionSummary {
	if registry == nil {
		return nil
	}

	ext, ok := registry.findExtensionByName(name)
	if !ok {
		return []PermissionSummary{}
	}

	summaries, err := extensionRegistryAnalyzePermissions(ext.Manifest.Permissions)
	if err != nil {
		log.Printf(`[Extensions] Failed to analyze permissions for "%s": %v`, name, err)
		return []PermissionSummary{}
	}

	return clonePermissionSummaries(summaries)
}

func (registry *ExtensionRegistry) GetExtensionRiskLevel(name string) PermissionLevel {
	if registry == nil {
		return PermissionLevelSafe
	}

	ext, ok := registry.findExtensionByName(name)
	if !ok {
		return PermissionLevelSafe
	}

	riskLevel, err := extensionRegistryGetOverallRiskLevel(ext.Manifest.Permissions)
	if err != nil {
		log.Printf(`[Extensions] Failed to analyze risk level for "%s": %v`, name, err)
		return PermissionLevelSafe
	}

	return riskLevel
}

func (registry *ExtensionRegistry) GetEventBus() any {
	return extensionRegistryEventBus
}

func (registry *ExtensionRegistry) GetLoadedExtensions() []LoadedExtension {
	if registry == nil {
		return nil
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()

	return cloneLoadedExtensions(registry.extensions)
}

func (registry *ExtensionRegistry) GetAcpAdapters() []map[string]any {
	if registry == nil {
		return nil
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()

	return cloneMapSlice(registry.acpAdapters)
}

func (registry *ExtensionRegistry) GetMcpServers() []map[string]any {
	if registry == nil {
		return nil
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()

	return cloneMapSlice(registry.mcpServers)
}

func (registry *ExtensionRegistry) GetAssistants() []map[string]any {
	if registry == nil {
		return nil
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()

	return cloneMapSlice(registry.assistants)
}

func (registry *ExtensionRegistry) GetAgents() []map[string]any {
	if registry == nil {
		return nil
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()

	return cloneMapSlice(registry.agents)
}

func (registry *ExtensionRegistry) GetSkills() []ResolvedSkill {
	if registry == nil {
		return nil
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()

	return cloneResolvedSkills(registry.skills)
}

func (registry *ExtensionRegistry) GetThemes() []CSSTheme {
	if registry == nil {
		return nil
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()

	return cloneThemes(registry.themes)
}

func (registry *ExtensionRegistry) GetChannelPlugins() map[string]extensionRegistryChannelPluginEntry {
	if registry == nil {
		return nil
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()

	return cloneChannelPlugins(registry.channelPlugins)
}

func (registry *ExtensionRegistry) GetChannelPluginMeta(kind string) any {
	if registry == nil {
		return nil
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()

	entry, ok := registry.channelPlugins[kind]
	if !ok {
		return nil
	}

	return entry.Meta
}

func (registry *ExtensionRegistry) GetWebUIContributions() []WebUIContribution {
	if registry == nil {
		return nil
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()

	return cloneWebUIContributions(registry.webUIContributions)
}

func (registry *ExtensionRegistry) GetWebuiContributions() []WebUIContribution {
	return registry.GetWebUIContributions()
}

func (registry *ExtensionRegistry) GetSettingsTabs() []ResolvedSettingsTab {
	if registry == nil {
		return nil
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()

	return cloneResolvedSettingsTabs(registry.settingsTabs)
}

func (registry *ExtensionRegistry) GetModelProviders() []ResolvedModelProvider {
	if registry == nil {
		return nil
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()

	return cloneResolvedModelProviders(registry.modelProviders)
}

func (registry *ExtensionRegistry) GetExtI18n() AggregatedExtI18n {
	if registry == nil {
		return nil
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()

	return cloneAggregatedExtI18n(registry.extI18n)
}

func (registry *ExtensionRegistry) GetExtI18nForLocale(locale string) map[string]any {
	if registry == nil {
		return map[string]any{}
	}

	registry.mu.RLock()
	aggregated := cloneAggregatedExtI18n(registry.extI18n)
	registry.mu.RUnlock()

	resolved, err := extensionRegistryGetExtI18nForLocale(aggregated, locale)
	if err != nil {
		log.Printf("[Extensions] Failed to get ext i18n for locale %q: %v", locale, err)
		return map[string]any{}
	}

	return resolved
}

func (registry *ExtensionRegistry) IsInitialized() bool {
	if registry == nil {
		return false
	}

	registry.mu.RLock()
	defer registry.mu.RUnlock()
	return registry.initialized
}

func (registry *ExtensionRegistry) resolveContributions() error {
	if registry == nil {
		return extensionRegistryTodo("ExtensionRegistry receiver is nil")
	}

	registry.mu.RLock()
	enabledExtensions := make([]LoadedExtension, 0, len(registry.extensions))
	for _, ext := range registry.extensions {
		state, ok := registry.extensionStates[ext.Manifest.Name]
		if ok && state.Enabled {
			enabledExtensions = append(enabledExtensions, ext)
		}
	}
	registry.mu.RUnlock()

	acpAdapters, err := extensionRegistryResolveAcpAdapters(enabledExtensions)
	if err != nil {
		return err
	}
	mcpServers, err := extensionRegistryResolveMcpServers(enabledExtensions)
	if err != nil {
		return err
	}
	skills, err := extensionRegistryResolveSkills(enabledExtensions)
	if err != nil {
		return err
	}
	themes, err := extensionRegistryResolveThemes(enabledExtensions)
	if err != nil {
		return err
	}
	channelPlugins, err := extensionRegistryResolveChannelPlugins(enabledExtensions)
	if err != nil {
		return err
	}
	webUIContributions, err := extensionRegistryResolveWebUIContributions(enabledExtensions)
	if err != nil {
		return err
	}
	settingsTabs, err := extensionRegistryResolveSettingsTabs(enabledExtensions)
	if err != nil {
		return err
	}
	modelProviders, err := extensionRegistryResolveModelProviders(enabledExtensions)
	if err != nil {
		return err
	}

	assistants, err := extensionRegistryResolveAssistants(enabledExtensions)
	if err != nil {
		return err
	}
	agents, err := extensionRegistryResolveAgents(enabledExtensions)
	if err != nil {
		return err
	}
	extI18n, err := extensionRegistryResolveExtensionI18n(enabledExtensions)
	if err != nil {
		return err
	}

	registry.mu.Lock()
	registry.acpAdapters = cloneMapSlice(acpAdapters)
	registry.mcpServers = cloneMapSlice(mcpServers)
	registry.skills = cloneResolvedSkills(skills)
	registry.themes = cloneThemes(themes)
	registry.channelPlugins = cloneChannelPlugins(channelPlugins)
	registry.webUIContributions = cloneWebUIContributions(webUIContributions)
	registry.settingsTabs = cloneResolvedSettingsTabs(settingsTabs)
	registry.modelProviders = cloneResolvedModelProviders(modelProviders)
	registry.assistants = cloneMapSlice(assistants)
	registry.agents = cloneMapSlice(agents)
	registry.extI18n = cloneAggregatedExtI18n(extI18n)
	registry.mu.Unlock()

	return nil
}

func (registry *ExtensionRegistry) findExtensionByName(name string) (LoadedExtension, bool) {
	registry.mu.RLock()
	defer registry.mu.RUnlock()

	for _, ext := range registry.extensions {
		if ext.Manifest.Name == name {
			return ext, true
		}
	}

	return LoadedExtension{}, false
}

func cloneExtensionState(value ExtensionState) ExtensionState {
	cloned := value
	if value.DisabledAt != nil {
		timestamp := *value.DisabledAt
		cloned.DisabledAt = &timestamp
	}
	if value.DisabledReason != nil {
		cloned.DisabledReason = extensionRegistryOptionalStringPtr(*value.DisabledReason)
	}
	if value.LastVersion != nil {
		cloned.LastVersion = extensionRegistryOptionalStringPtr(*value.LastVersion)
	}
	return cloned
}

func cloneExtensionStateMap(input map[string]ExtensionState) map[string]ExtensionState {
	if input == nil {
		return map[string]ExtensionState{}
	}

	cloned := make(map[string]ExtensionState, len(input))
	for key, value := range input {
		cloned[key] = cloneExtensionState(value)
	}

	return cloned
}

func cloneLoadedExtensions(input []LoadedExtension) []LoadedExtension {
	if input == nil {
		return nil
	}

	cloned := make([]LoadedExtension, len(input))
	copy(cloned, input)
	return cloned
}

func cloneMapSlice(input []map[string]any) []map[string]any {
	if input == nil {
		return nil
	}

	cloned := make([]map[string]any, 0, len(input))
	for _, item := range input {
		next := make(map[string]any, len(item))
		for key, value := range item {
			next[key] = value
		}
		cloned = append(cloned, next)
	}

	return cloned
}

func cloneResolvedSkills(input []ResolvedSkill) []ResolvedSkill {
	if input == nil {
		return nil
	}

	cloned := make([]ResolvedSkill, len(input))
	copy(cloned, input)
	return cloned
}

func cloneThemes(input []CSSTheme) []CSSTheme {
	if input == nil {
		return nil
	}

	cloned := make([]CSSTheme, 0, len(input))
	for _, theme := range input {
		next := make(CSSTheme, len(theme))
		for key, value := range theme {
			next[key] = value
		}
		cloned = append(cloned, next)
	}

	return cloned
}

func cloneChannelPlugins(
	input map[string]extensionRegistryChannelPluginEntry,
) map[string]extensionRegistryChannelPluginEntry {
	if input == nil {
		return map[string]extensionRegistryChannelPluginEntry{}
	}

	cloned := make(map[string]extensionRegistryChannelPluginEntry, len(input))
	for key, value := range input {
		cloned[key] = value
	}

	return cloned
}

func cloneWebUIContributions(input []WebUIContribution) []WebUIContribution {
	if input == nil {
		return nil
	}

	cloned := make([]WebUIContribution, len(input))
	copy(cloned, input)
	return cloned
}

func cloneResolvedSettingsTabs(input []ResolvedSettingsTab) []ResolvedSettingsTab {
	if input == nil {
		return nil
	}

	cloned := make([]ResolvedSettingsTab, len(input))
	copy(cloned, input)
	return cloned
}

func cloneResolvedModelProviders(input []ResolvedModelProvider) []ResolvedModelProvider {
	if input == nil {
		return nil
	}

	cloned := make([]ResolvedModelProvider, len(input))
	copy(cloned, input)
	return cloned
}

func cloneAggregatedExtI18n(input AggregatedExtI18n) AggregatedExtI18n {
	if input == nil {
		return AggregatedExtI18n{}
	}

	cloned := make(AggregatedExtI18n, len(input))
	for locale, namespaces := range input {
		namespaceClone := make(map[string]map[string]any, len(namespaces))
		for namespace, modules := range namespaces {
			moduleClone := make(map[string]any, len(modules))
			for moduleName, value := range modules {
				moduleClone[moduleName] = value
			}
			namespaceClone[namespace] = moduleClone
		}
		cloned[locale] = namespaceClone
	}

	return cloned
}

func clonePermissionSummaries(input []PermissionSummary) []PermissionSummary {
	if input == nil {
		return nil
	}

	cloned := make([]PermissionSummary, len(input))
	copy(cloned, input)
	return cloned
}

func extensionRegistryFormatDisableReason(reason *string) string {
	if reason == nil || *reason == "" {
		return ""
	}

	return fmt.Sprintf(": %s", *reason)
}

func extensionRegistryOptionalStringPtr(value string) *string {
	cloned := value
	return &cloned
}

func extensionRegistryCloneOptionalString(value *string) *string {
	if value == nil {
		return nil
	}

	return extensionRegistryOptionalStringPtr(*value)
}

func extensionRegistryLoadAllExtensions() ([]LoadedExtension, error) {
	return nil, extensionRegistryTodo("wire process/extensions.ExtensionLoader.LoadAll()")
}

func extensionRegistryFilterByEngineCompatibility(
	loaded []LoadedExtension,
) ([]LoadedExtension, []extensionRegistryEngineCompatibilityIssue, error) {
	return nil, nil, extensionRegistryTodo(
		"wire process/extensions/resolvers/utils.filterByEngineCompatibility()",
	)
}

func extensionRegistryValidateDependencies(
	extensions []extensionRegistryDependencyMeta,
) (*extensionRegistryDependencyValidationResult, error) {
	return nil, extensionRegistryTodo(
		"wire process/extensions/resolvers/utils.validateDependencies()",
	)
}

func extensionRegistrySortByDependencyOrder(
	extensions []extensionRegistryDependencyMeta,
	loadOrder []string,
) ([]extensionRegistryDependencyMeta, error) {
	return nil, extensionRegistryTodo(
		"wire process/extensions/resolvers/utils.sortByDependencyOrder()",
	)
}

func extensionRegistryLoadPersistedStates() map[string]ExtensionState {
	log.Printf(
		"[Extensions] TODO(refactor-go): wire process/extensions/lifecycle.loadPersistedStates(); using empty persisted state map",
	)
	return map[string]ExtensionState{}
}

func extensionRegistrySavePersistedStates(_ map[string]ExtensionState) {
	log.Printf(
		"[Extensions] TODO(refactor-go): wire process/extensions/lifecycle.savePersistedStates(); skipping persistence",
	)
}

func extensionRegistryNeedsInstallHook(
	extensionName string,
	currentVersion string,
	persistedStates map[string]ExtensionState,
) (bool, bool) {
	log.Printf(
		"[Extensions] TODO(refactor-go): wire process/extensions/lifecycle.needsInstallHook(); defaulting to first-install detection for %q",
		extensionName,
	)

	persisted, ok := persistedStates[extensionName]
	if !ok || !persisted.Installed {
		return true, false
	}
	if persisted.LastVersion != nil && *persisted.LastVersion != currentVersion {
		return false, true
	}
	return false, false
}

func extensionRegistryActivateExtension(extension LoadedExtension, isFirstTime bool) error {
	return extensionRegistryTodo(
		"wire process/extensions/lifecycle.activateExtension(%q, %t)",
		extension.Manifest.Name,
		isFirstTime,
	)
}

func extensionRegistryDeactivateExtension(extension LoadedExtension) error {
	return extensionRegistryTodo(
		"wire process/extensions/lifecycle.deactivateExtension(%q)",
		extension.Manifest.Name,
	)
}

func extensionRegistryResolveAcpAdapters(
	extensions []LoadedExtension,
) ([]map[string]any, error) {
	return nil, extensionRegistryTodo(
		"wire process/extensions/resolvers.resolveAcpAdapters()",
	)
}

func extensionRegistryResolveMcpServers(
	extensions []LoadedExtension,
) ([]map[string]any, error) {
	return nil, extensionRegistryTodo(
		"wire process/extensions/resolvers.resolveMcpServers()",
	)
}

func extensionRegistryResolveAssistants(
	extensions []LoadedExtension,
) ([]map[string]any, error) {
	return nil, extensionRegistryTodo(
		"wire process/extensions/resolvers.resolveAssistants()",
	)
}

func extensionRegistryResolveAgents(
	extensions []LoadedExtension,
) ([]map[string]any, error) {
	return nil, extensionRegistryTodo(
		"wire process/extensions/resolvers.resolveAgents()",
	)
}

func extensionRegistryResolveSkills(
	extensions []LoadedExtension,
) ([]ResolvedSkill, error) {
	return nil, extensionRegistryTodo(
		"wire process/extensions/resolvers.resolveSkills()",
	)
}

func extensionRegistryResolveThemes(
	extensions []LoadedExtension,
) ([]CSSTheme, error) {
	return nil, extensionRegistryTodo(
		"wire process/extensions/resolvers.resolveThemes()",
	)
}

func extensionRegistryResolveChannelPlugins(
	extensions []LoadedExtension,
) (map[string]extensionRegistryChannelPluginEntry, error) {
	return nil, extensionRegistryTodo(
		"wire process/extensions/resolvers.resolveChannelPlugins()",
	)
}

func extensionRegistryResolveWebUIContributions(
	extensions []LoadedExtension,
) ([]WebUIContribution, error) {
	return nil, extensionRegistryTodo(
		"wire process/extensions/resolvers.resolveWebuiContributions()",
	)
}

func extensionRegistryResolveSettingsTabs(
	extensions []LoadedExtension,
) ([]ResolvedSettingsTab, error) {
	return nil, extensionRegistryTodo(
		"wire process/extensions/resolvers.resolveSettingsTabs()",
	)
}

func extensionRegistryResolveModelProviders(
	extensions []LoadedExtension,
) ([]ResolvedModelProvider, error) {
	return nil, extensionRegistryTodo(
		"wire process/extensions/resolvers.resolveModelProviders()",
	)
}

func extensionRegistryResolveExtensionI18n(
	extensions []LoadedExtension,
) (AggregatedExtI18n, error) {
	return nil, extensionRegistryTodo(
		"wire process/extensions/resolvers.resolveExtensionI18n()",
	)
}

func extensionRegistryGetExtI18nForLocale(
	aggregated AggregatedExtI18n,
	locale string,
) (map[string]any, error) {
	return nil, extensionRegistryTodo(
		"wire process/extensions/resolvers.getExtI18nForLocale(%q)",
		locale,
	)
}

func extensionRegistryAnalyzePermissions(
	permissions *ExtPermissions,
) ([]PermissionSummary, error) {
	return nil, extensionRegistryTodo(
		"wire process/extensions/sandbox.analyzePermissions()",
	)
}

func extensionRegistryGetOverallRiskLevel(
	permissions *ExtPermissions,
) (PermissionLevel, error) {
	return PermissionLevelSafe, extensionRegistryTodo(
		"wire process/extensions/sandbox.getOverallRiskLevel()",
	)
}

func extensionRegistryTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
