/**
 * @license
 * Copyright 2025 Google LLC
 * SPDX-License-Identifier: Apache-2.0
 */

package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// This file mirrors src/process/agent/gemini/cli/settings.ts.
//
// TODO(refactor-go): Replace the file-local fallbacks that currently use
// SETTINGS_DIRECTORY_NAME with direct Go mirrors of @office-ai/aioncli-core
// exports such as GEMINI_DIR once those shared definitions exist.

const SETTINGS_DIRECTORY_NAME = ".gemini"

var (
	USER_SETTINGS_DIR         = filepath.Join(settingsUserHomeDir(), SETTINGS_DIRECTORY_NAME)
	USER_SETTINGS_PATH        = filepath.Join(USER_SETTINGS_DIR, "settings.json")
	DEFAULT_EXCLUDED_ENV_VARS = []string{"DEBUG", "DEBUG_MODE"}
)

var settingsEnvVarPattern = regexp.MustCompile(`\$(?:(\w+)|{([^}]+)})`)

type DnsResolutionOrder string

const (
	DnsResolutionOrderIPv4First DnsResolutionOrder = "ipv4first"
	DnsResolutionOrderVerbatim  DnsResolutionOrder = "verbatim"
)

type SettingScope string

const (
	SettingScopeUser      SettingScope = "User"
	SettingScopeWorkspace SettingScope = "Workspace"
	SettingScopeSystem    SettingScope = "System"
)

type SummarizeToolOutputSettings struct {
	TokenBudget *int `json:"tokenBudget,omitempty"`
}

type AccessibilitySettings struct {
	EnableLoadingPhrases *bool `json:"enableLoadingPhrases,omitempty"`
	ScreenReader         *bool `json:"screenReader,omitempty"`
}

type SettingsError struct {
	Message string `json:"message"`
	Path    string `json:"path"`
}

type SettingsFile struct {
	Settings    Settings       `json:"settings"`
	Path        string         `json:"path"`
	rawSettings map[string]any `json:"-"`
}

type LoadedSettings struct {
	System    SettingsFile    `json:"system"`
	User      SettingsFile    `json:"user"`
	Workspace SettingsFile    `json:"workspace"`
	Errors    []SettingsError `json:"errors"`

	merged    Settings
	mergedRaw map[string]any
}

func NewLoadedSettings(
	system SettingsFile,
	user SettingsFile,
	workspace SettingsFile,
	errors []SettingsError,
) *LoadedSettings {
	loaded := &LoadedSettings{
		System:    system,
		User:      user,
		Workspace: workspace,
		Errors:    append([]SettingsError(nil), errors...),
	}
	loaded.merged, loaded.mergedRaw = loaded.computeMergedSettings()
	return loaded
}

func (loaded *LoadedSettings) Merged() Settings {
	return cloneSettingsValue(loaded.merged)
}

func (loaded *LoadedSettings) computeMergedSettings() (Settings, map[string]any) {
	mergedRaw := mergeSettingsMaps(
		loaded.User.rawSettings,
		loaded.Workspace.rawSettings,
		loaded.System.rawSettings,
	)
	mergedSettings, err := projectSettings(mergedRaw)
	if err != nil {
		log.Printf("settings: failed to project merged settings: %v", err)
		return Settings{}, mergedRaw
	}
	return mergedSettings, mergedRaw
}

func (loaded *LoadedSettings) ForScope(scope SettingScope) *SettingsFile {
	switch scope {
	case SettingScopeUser:
		return &loaded.User
	case SettingScopeWorkspace:
		return &loaded.Workspace
	case SettingScopeSystem:
		return &loaded.System
	default:
		panic(fmt.Sprintf("invalid scope: %s", scope))
	}
}

func (loaded *LoadedSettings) SetValue(scope SettingScope, key string, value any) {
	settingsFile := loaded.ForScope(scope)
	if settingsFile.rawSettings == nil {
		settingsFile.rawSettings = settingsToRaw(settingsFile.Settings)
	}
	settingsFile.rawSettings[key] = value

	projected, err := projectSettings(settingsFile.rawSettings)
	if err != nil {
		log.Printf("settings: failed to apply %s=%v for scope %s: %v", key, value, scope, err)
		return
	}

	settingsFile.Settings = projected
	loaded.merged, loaded.mergedRaw = loaded.computeMergedSettings()
	SaveSettings(settingsFile)
}

func GetSystemSettingsPath() string {
	if value := os.Getenv("GEMINI_CLI_SYSTEM_SETTINGS_PATH"); value != "" {
		return value
	}

	switch runtime.GOOS {
	case "darwin":
		return "/Library/Application Support/aioncli/settings.json"
	case "windows":
		return `C:\ProgramData\aioncli\settings.json`
	default:
		return "/etc/aioncli/settings.json"
	}
}

func GetWorkspaceSettingsPath(workspaceDir string) string {
	return filepath.Join(workspaceDir, SETTINGS_DIRECTORY_NAME, "settings.json")
}

func resolveEnvVarsInString(value string) string {
	return settingsEnvVarPattern.ReplaceAllStringFunc(value, func(match string) string {
		matches := settingsEnvVarPattern.FindStringSubmatch(match)
		if len(matches) < 3 {
			return match
		}

		name := matches[1]
		if name == "" {
			name = matches[2]
		}

		if envValue, ok := os.LookupEnv(name); ok {
			return envValue
		}
		return match
	})
}

func resolveEnvVarsInObject(value any) any {
	switch typed := value.(type) {
	case nil, bool, float64, int, int32, int64, uint, uint32, uint64, json.Number:
		return typed
	case string:
		return resolveEnvVarsInString(typed)
	case []any:
		resolved := make([]any, len(typed))
		for index, item := range typed {
			resolved[index] = resolveEnvVarsInObject(item)
		}
		return resolved
	case map[string]any:
		resolved := make(map[string]any, len(typed))
		for key, item := range typed {
			resolved[key] = resolveEnvVarsInObject(item)
		}
		return resolved
	default:
		return typed
	}
}

func findEnvFile(startDir string) string {
	currentDir, err := filepath.Abs(startDir)
	if err != nil {
		currentDir = startDir
	}

	for {
		geminiEnvPath := filepath.Join(currentDir, SETTINGS_DIRECTORY_NAME, ".env")
		if settingsFileExists(geminiEnvPath) {
			return geminiEnvPath
		}

		envPath := filepath.Join(currentDir, ".env")
		if settingsFileExists(envPath) {
			return envPath
		}

		parentDir := filepath.Dir(currentDir)
		if parentDir == currentDir || parentDir == "" {
			homeDir := settingsUserHomeDir()
			if homeDir == "" {
				return ""
			}

			homeGeminiEnvPath := filepath.Join(homeDir, SETTINGS_DIRECTORY_NAME, ".env")
			if settingsFileExists(homeGeminiEnvPath) {
				return homeGeminiEnvPath
			}

			homeEnvPath := filepath.Join(homeDir, ".env")
			if settingsFileExists(homeEnvPath) {
				return homeEnvPath
			}
			return ""
		}

		currentDir = parentDir
	}
}

func SetUpCloudShellEnvironment(envFilePath string) {
	if envFilePath != "" && settingsFileExists(envFilePath) {
		parsedEnv, err := parseDotenvFile(envFilePath)
		if err == nil {
			if project, ok := parsedEnv["GOOGLE_CLOUD_PROJECT"]; ok && project != "" {
				_ = os.Setenv("GOOGLE_CLOUD_PROJECT", project)
				return
			}
		}
	}

	_ = os.Setenv("GOOGLE_CLOUD_PROJECT", "cloudshell-gca")
}

func LoadEnvironment(settings *Settings) {
	loadEnvironmentWithRaw(settings, nil)
}

func loadEnvironmentWithRaw(settings *Settings, settingsRaw map[string]any) {
	workingDir, err := os.Getwd()
	if err != nil {
		return
	}

	envFilePath := findEnvFile(workingDir)

	if os.Getenv("CLOUD_SHELL") == "true" {
		SetUpCloudShellEnvironment(envFilePath)
	}

	resolvedSettingsRaw := cloneMapAny(settingsRaw)
	if resolvedSettingsRaw == nil {
		if settings != nil {
			resolvedSettingsRaw = settingsToRaw(*settings)
		} else {
			workspaceSettingsPath := GetWorkspaceSettingsPath(workingDir)
			if settingsFileExists(workspaceSettingsPath) {
				rawSettings, _, loadErr := loadSettingsFile(workspaceSettingsPath)
				if loadErr == nil {
					resolvedSettingsRaw = rawSettings
				}
			}
		}
	}

	if envFilePath == "" {
		return
	}

	parsedEnv, err := parseDotenvFile(envFilePath)
	if err != nil {
		return
	}

	excludedVars := DEFAULT_EXCLUDED_ENV_VARS
	if rawExcluded := stringSliceFromAny(resolvedSettingsRaw["excludedProjectEnvVars"]); len(rawExcluded) > 0 {
		excludedVars = rawExcluded
	} else if resolvedSettingsRaw != nil {
		// TODO(refactor-go): Add excludedProjectEnvVars to cli.Settings once the
		// shared settings mirror is available in this repository.
	}

	isProjectEnvFile := !strings.Contains(envFilePath, SETTINGS_DIRECTORY_NAME)

	for key, value := range parsedEnv {
		if isProjectEnvFile && stringSliceContains(excludedVars, key) {
			continue
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		_ = os.Setenv(key, value)
	}
}

func LoadSettings(workspaceDir string) *LoadedSettings {
	systemSettingsPath := GetSystemSettingsPath()
	workspaceSettingsPath := GetWorkspaceSettingsPath(workspaceDir)

	systemSettings := SettingsFile{
		Path:        systemSettingsPath,
		rawSettings: map[string]any{},
	}
	userSettings := SettingsFile{
		Path:        USER_SETTINGS_PATH,
		rawSettings: map[string]any{},
	}
	workspaceSettings := SettingsFile{
		Path:        workspaceSettingsPath,
		rawSettings: map[string]any{},
	}
	settingsErrors := make([]SettingsError, 0)

	if raw, projected, err := loadSettingsFile(systemSettingsPath); err != nil {
		settingsErrors = append(settingsErrors, SettingsError{
			Message: settingsErrorMessage(err),
			Path:    systemSettingsPath,
		})
	} else {
		systemSettings.rawSettings = raw
		systemSettings.Settings = projected
	}

	if raw, projected, err := loadSettingsFile(USER_SETTINGS_PATH); err != nil {
		settingsErrors = append(settingsErrors, SettingsError{
			Message: settingsErrorMessage(err),
			Path:    USER_SETTINGS_PATH,
		})
	} else {
		userSettings.rawSettings = raw
		userSettings.Settings = projected
	}

	resolvedWorkspaceDir, err := filepath.Abs(workspaceDir)
	if err != nil {
		resolvedWorkspaceDir = workspaceDir
	}

	homeDir := settingsUserHomeDir()
	resolvedHomeDir := homeDir
	if homeDir != "" {
		if absoluteHomeDir, homeErr := filepath.Abs(homeDir); homeErr == nil {
			resolvedHomeDir = absoluteHomeDir
		}
	}

	realWorkspaceDir := resolveCanonicalPath(resolvedWorkspaceDir)
	realHomeDir := resolveCanonicalPath(resolvedHomeDir)

	if realWorkspaceDir != realHomeDir {
		if raw, projected, err := loadSettingsFile(workspaceSettingsPath); err != nil {
			settingsErrors = append(settingsErrors, SettingsError{
				Message: settingsErrorMessage(err),
				Path:    workspaceSettingsPath,
			})
		} else {
			workspaceSettings.rawSettings = raw
			workspaceSettings.Settings = projected
		}
	}

	loadedSettings := NewLoadedSettings(systemSettings, userSettings, workspaceSettings, settingsErrors)
	loadEnvironmentWithRaw(&loadedSettings.merged, loadedSettings.mergedRaw)
	return loadedSettings
}

func SaveSettings(settingsFile *SettingsFile) {
	if settingsFile == nil {
		return
	}

	dirPath := filepath.Dir(settingsFile.Path)
	if !settingsFileExists(dirPath) {
		if err := os.MkdirAll(dirPath, 0o755); err != nil {
			log.Printf("Error saving user settings file: %v", err)
			return
		}
	}

	rawSettings := settingsFile.rawSettings
	if rawSettings == nil {
		rawSettings = settingsToRaw(settingsFile.Settings)
	}

	content, err := json.MarshalIndent(rawSettings, "", "  ")
	if err != nil {
		log.Printf("Error saving user settings file: %v", err)
		return
	}

	if err := os.WriteFile(settingsFile.Path, append(content, '\n'), 0o644); err != nil {
		log.Printf("Error saving user settings file: %v", err)
	}
}

func loadSettingsFile(settingsPath string) (map[string]any, Settings, error) {
	if !settingsFileExists(settingsPath) {
		return map[string]any{}, Settings{}, nil
	}

	content, err := os.ReadFile(settingsPath)
	if err != nil {
		return nil, Settings{}, err
	}

	rawSettings := map[string]any{}
	stripped := stripJSONComments(string(content))
	if err := json.Unmarshal([]byte(stripped), &rawSettings); err != nil {
		return nil, Settings{}, err
	}

	resolvedRaw, ok := resolveEnvVarsInObject(rawSettings).(map[string]any)
	if !ok {
		return nil, Settings{}, fmt.Errorf("settings root must be an object")
	}

	projected, err := projectSettings(resolvedRaw)
	if err != nil {
		return nil, Settings{}, err
	}

	return resolvedRaw, projected, nil
}

func projectSettings(raw map[string]any) (Settings, error) {
	if raw == nil {
		return Settings{}, nil
	}

	buffer, err := json.Marshal(raw)
	if err != nil {
		return Settings{}, err
	}

	var settings Settings
	if err := json.Unmarshal(buffer, &settings); err != nil {
		return Settings{}, err
	}
	return settings, nil
}

func settingsToRaw(settings Settings) map[string]any {
	buffer, err := json.Marshal(settings)
	if err != nil {
		return map[string]any{}
	}

	var raw map[string]any
	if err := json.Unmarshal(buffer, &raw); err != nil {
		return map[string]any{}
	}
	if raw == nil {
		return map[string]any{}
	}
	return raw
}

func mergeSettingsMaps(user map[string]any, workspace map[string]any, system map[string]any) map[string]any {
	merged := map[string]any{}
	mergeMapInto(merged, user)
	mergeMapInto(merged, workspace)
	mergeMapInto(merged, system)

	if mergedMcpServers := mergeNestedSettingsMap(
		mapValueAsMap(user, "mcpServers"),
		mapValueAsMap(workspace, "mcpServers"),
		mapValueAsMap(system, "mcpServers"),
	); len(mergedMcpServers) > 0 {
		merged["mcpServers"] = mergedMcpServers
	}

	if mergedCustomThemes := mergeNestedSettingsMap(
		mapValueAsMap(user, "customThemes"),
		mapValueAsMap(workspace, "customThemes"),
		mapValueAsMap(system, "customThemes"),
	); len(mergedCustomThemes) > 0 {
		merged["customThemes"] = mergedCustomThemes
		// TODO(refactor-go): Add customThemes to cli.Settings once the shared
		// settings mirror is available in this repository.
	}

	return merged
}

func mergeMapInto(target map[string]any, source map[string]any) {
	for key, value := range source {
		target[key] = cloneAnyValue(value)
	}
}

func mergeNestedSettingsMap(parts ...map[string]any) map[string]any {
	merged := map[string]any{}
	for _, part := range parts {
		for key, value := range part {
			merged[key] = cloneAnyValue(value)
		}
	}
	return merged
}

func mapValueAsMap(source map[string]any, key string) map[string]any {
	if source == nil {
		return nil
	}
	value, ok := source[key]
	if !ok {
		return nil
	}
	typed, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	return typed
}

func cloneSettingsValue(settings Settings) Settings {
	projected, err := projectSettings(settingsToRaw(settings))
	if err != nil {
		return settings
	}
	return projected
}

func cloneMapAny(source map[string]any) map[string]any {
	if source == nil {
		return nil
	}

	cloned := make(map[string]any, len(source))
	for key, value := range source {
		cloned[key] = cloneAnyValue(value)
	}
	return cloned
}

func cloneAnyValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneMapAny(typed)
	case []any:
		cloned := make([]any, len(typed))
		for index, item := range typed {
			cloned[index] = cloneAnyValue(item)
		}
		return cloned
	default:
		return typed
	}
}

func stripJSONComments(input string) string {
	var builder strings.Builder
	builder.Grow(len(input))

	inString := false
	escaped := false
	inLineComment := false
	inBlockComment := false

	for index := 0; index < len(input); index++ {
		current := input[index]

		if inLineComment {
			if current == '\n' {
				inLineComment = false
				builder.WriteByte(current)
			}
			continue
		}

		if inBlockComment {
			if current == '*' && index+1 < len(input) && input[index+1] == '/' {
				inBlockComment = false
				index++
			}
			continue
		}

		if inString {
			builder.WriteByte(current)
			if escaped {
				escaped = false
				continue
			}
			if current == '\\' {
				escaped = true
				continue
			}
			if current == '"' {
				inString = false
			}
			continue
		}

		if current == '"' {
			inString = true
			builder.WriteByte(current)
			continue
		}

		if current == '/' && index+1 < len(input) {
			next := input[index+1]
			if next == '/' {
				inLineComment = true
				index++
				continue
			}
			if next == '*' {
				inBlockComment = true
				index++
				continue
			}
		}

		builder.WriteByte(current)
	}

	return builder.String()
}

func parseDotenvFile(path string) (map[string]string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseDotenv(string(content))
}

func parseDotenv(content string) (map[string]string, error) {
	result := map[string]string{}
	scanner := bufio.NewScanner(strings.NewReader(content))

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}

		index := strings.IndexRune(line, '=')
		if index <= 0 {
			continue
		}

		key := strings.TrimSpace(line[:index])
		value := parseDotenvValue(strings.TrimSpace(line[index+1:]))
		result[key] = value
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}

	return result, nil
}

func parseDotenvValue(value string) string {
	if value == "" {
		return ""
	}

	if strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`) && len(value) >= 2 {
		unquoted, err := strconv.Unquote(value)
		if err == nil {
			return unquoted
		}
		return strings.Trim(value, `"`)
	}

	if strings.HasPrefix(value, `'`) && strings.HasSuffix(value, `'`) && len(value) >= 2 {
		return value[1 : len(value)-1]
	}

	if commentIndex := strings.Index(value, " #"); commentIndex >= 0 {
		value = value[:commentIndex]
	}

	return strings.TrimSpace(value)
}

func stringSliceFromAny(value any) []string {
	switch typed := value.(type) {
	case []string:
		return append([]string(nil), typed...)
	case []any:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			text, ok := item.(string)
			if !ok {
				continue
			}
			result = append(result, text)
		}
		return result
	default:
		return nil
	}
}

func stringSliceContains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func resolveCanonicalPath(path string) string {
	if path == "" {
		return ""
	}

	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	return resolved
}

func settingsFileExists(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

func settingsUserHomeDir() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return homeDir
}

func settingsErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
