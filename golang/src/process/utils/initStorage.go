/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	presets "ditto-golang/src/common/config/presets"
	database "ditto-golang/src/process/services/database"
)

const (
	storagePathConfig        = "aionui-config.txt"
	storagePathChatMessage   = "aionui-chat-message.txt"
	storagePathChat          = "aionui-chat.txt"
	storagePathEnv           = ".aionui-env"
	storagePathAssistants    = "assistants"
	storagePathSkills        = "skills"
	storagePathBuiltinSkills = "builtin-skills"
	storagePathCronSkills    = "cron-skills"

	builtinImageGenID   = "builtin-image-gen"
	builtinImageGenName = "aionui-image-generation"
)

var builtinImageGenLegacyNames = []string{
	"AionUi Image Generation",
	builtinImageGenID,
}

const BUILTIN_IMAGE_GEN_ID = builtinImageGenID

// TODO(refactor-go): Replace builtinImageGenName / builtinImageGenLegacyNames
// with direct imports from the Go mirror of
// src/process/resources/builtinMcp/constants.ts once that file exists.
//
// TODO(refactor-go): Replace the local file-backed ProcessConfig / ProcessChat /
// ProcessChatMessage / ProcessEnv implementations with direct interceptor wiring
// into the shared Go storage runtime once common/config/storage.go gains the
// actual builder/interceptor implementation.
//
// TODO(refactor-go): Replace initStorageGetDatabase and the assistant resource
// path helpers below with direct calls into the mirrored database export and
// common/platform packages once those files are implemented.
//
// TODO(refactor-go): Register application.systemInfo.provider against the Go
// IPC bridge once common/adapter/ipcBridge.go is safe to import without pulling
// in unresolved placeholder files.

type initStorageAionUIDirConfig struct {
	WorkDir  string `json:"workDir"`
	CacheDir string `json:"cacheDir"`
}

type initStorageSystemDir struct {
	CacheDir string `json:"cacheDir"`
	WorkDir  string `json:"workDir"`
	LogDir   string `json:"logDir"`
	Platform string `json:"platform"`
	Arch     string `json:"arch"`
}

type initStorageImageGenerationModelConfig struct {
	Platform string `json:"platform,omitempty"`
	BaseURL  string `json:"baseUrl,omitempty"`
	APIKey   string `json:"apiKey,omitempty"`
	UseModel string `json:"useModel,omitempty"`
	Switch   *bool  `json:"switch,omitempty"`
}

type initStorageAssistantConfig struct {
	ID              string              `json:"id"`
	Name            string              `json:"name"`
	NameI18n        map[string]string   `json:"nameI18n,omitempty"`
	Description     string              `json:"description,omitempty"`
	DescriptionI18n map[string]string   `json:"descriptionI18n,omitempty"`
	Avatar          string              `json:"avatar,omitempty"`
	Enabled         *bool               `json:"enabled,omitempty"`
	IsPreset        *bool               `json:"isPreset,omitempty"`
	IsBuiltin       *bool               `json:"isBuiltin,omitempty"`
	PresetAgentType string              `json:"presetAgentType,omitempty"`
	EnabledSkills   []string            `json:"enabledSkills,omitempty"`
	PromptsI18n     map[string][]string `json:"promptsI18n,omitempty"`
}

type initStorageMcpServer struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Description  *string        `json:"description,omitempty"`
	Enabled      bool           `json:"enabled"`
	Builtin      *bool          `json:"builtin,omitempty"`
	Transport    map[string]any `json:"transport"`
	CreatedAt    int64          `json:"createdAt"`
	UpdatedAt    int64          `json:"updatedAt"`
	OriginalJSON string         `json:"originalJson"`
}

type fileBuilder struct {
	pathResolver func() string
	mu           sync.Mutex
}

type jsonFileBuilder struct {
	file *fileBuilder
}

type chatFileStore struct {
	base *jsonFileBuilder
}

type conversationHistoryStore struct {
	dirResolver func() string
}

var (
	getHomePage = initStorageMustConfigPath

	envFile            = newJSONFileBuilder(func() string { return filepath.Join(getHomePage(), storagePathEnv) })
	ProcessEnv         = envFile
	configFile         = newJSONFileBuilder(func() string { return filepath.Join(getCacheDir(), storagePathConfig) })
	ProcessConfig      = configFile
	_chatMessageFile   = newJSONFileBuilder(func() string { return filepath.Join(getCacheDir(), storagePathChatMessage) })
	_chatFile          = newJSONFileBuilder(func() string { return filepath.Join(getCacheDir(), storagePathChat) })
	ProcessChat        = &chatFileStore{base: _chatFile}
	ProcessChatMessage = &conversationHistoryStore{
		dirResolver: getCacheDir,
	}

	dirConfigOnce sync.Once
	dirConfig     *initStorageAionUIDirConfig

	cacheDirOnce  sync.Once
	cacheDirValue string

	skillsContentCache   = map[string]string{}
	skillsContentCacheMu sync.RWMutex
)

func migrateLegacyData() bool {
	oldDir, err := initStorageGetTempPath()
	if err != nil {
		log.Printf("[AionUi] 数据迁移失败: %v", err)
		return false
	}

	newDir, err := initStorageGetConfigPath()
	if err != nil {
		log.Printf("[AionUi] 数据迁移失败: %v", err)
		return false
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[AionUi] 数据迁移失败: %v", recovered)
		}
	}()

	isNewDirEmpty := !pathExists(newDir) || func() bool {
		entries, readErr := os.ReadDir(newDir)
		if readErr != nil {
			log.Printf("[AionUi] Warning: Could not read new directory during migration check: %v", readErr)
			return false
		}
		return len(entries) == 0
	}()

	if !pathExists(oldDir) || !isNewDirEmpty {
		return false
	}

	if err := os.MkdirAll(newDir, 0o755); err != nil {
		log.Printf("[AionUi] 数据迁移失败: %v", err)
		return false
	}

	if err := CopyDirectoryRecursively(oldDir, newDir, nil); err != nil {
		log.Printf("[AionUi] 数据迁移失败: %v", err)
		return false
	}

	if VerifyDirectoryFiles(oldDir, newDir) && filepath.Clean(oldDir) != filepath.Clean(newDir) {
		if err := os.RemoveAll(oldDir); err != nil {
			log.Printf("[AionUi] 原目录清理失败，请手动删除: %s %v", oldDir, err)
		}
	}

	return true
}

func writeFile(filePath string, data string) error {
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filePath, []byte(data), 0o644)
}

func readFile(filePath string) ([]byte, error) {
	return os.ReadFile(filePath)
}

func rmFile(filePath string) error {
	return os.RemoveAll(filePath)
}

func copyFileWithDir(src string, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return copyFile(src, dest)
}

func newFileBuilder(pathResolver func() string) *fileBuilder {
	return &fileBuilder{pathResolver: pathResolver}
}

func (builder *fileBuilder) path() string {
	return builder.pathResolver()
}

func (builder *fileBuilder) write(data string) error {
	builder.mu.Lock()
	defer builder.mu.Unlock()
	return writeFile(builder.path(), data)
}

func (builder *fileBuilder) read() (string, error) {
	builder.mu.Lock()
	defer builder.mu.Unlock()
	data, err := readFile(builder.path())
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (builder *fileBuilder) copy(dest string) error {
	builder.mu.Lock()
	defer builder.mu.Unlock()
	return copyFileWithDir(builder.path(), dest)
}

func (builder *fileBuilder) rm() error {
	builder.mu.Lock()
	defer builder.mu.Unlock()
	return rmFile(builder.path())
}

func newJSONFileBuilder(pathResolver func() string) *jsonFileBuilder {
	return &jsonFileBuilder{
		file: newFileBuilder(pathResolver),
	}
}

func (builder *jsonFileBuilder) Path() string {
	return builder.file.path()
}

func (builder *jsonFileBuilder) encode(data string) string {
	return base64.StdEncoding.EncodeToString([]byte(url.PathEscape(data)))
}

func (builder *jsonFileBuilder) decode(data string) (string, error) {
	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", err
	}
	return url.PathUnescape(string(decoded))
}

func (builder *jsonFileBuilder) ToJSON() (any, error) {
	result, err := builder.file.read()
	if err != nil {
		return map[string]any{}, nil
	}

	if strings.TrimSpace(result) == "" {
		log.Printf("[Storage] Empty file detected: %s", builder.Path())
		return map[string]any{}, nil
	}

	decoded, err := builder.decode(result)
	if err != nil {
		return map[string]any{}, nil
	}

	if strings.TrimSpace(decoded) == "" {
		log.Printf("[Storage] Empty or corrupted content after decode: %s", builder.Path())
		return map[string]any{}, nil
	}

	var parsed any
	if err := json.Unmarshal([]byte(decoded), &parsed); err != nil {
		return map[string]any{}, nil
	}

	if strings.Contains(builder.Path(), "chat.txt") {
		if object, ok := parsed.(map[string]any); ok && len(object) == 0 {
			log.Printf("[Storage] Chat history file appears to be empty: %s", builder.Path())
		}
	}

	return parsed, nil
}

func (builder *jsonFileBuilder) SetJSON(data any) (any, error) {
	content, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}

	if err := builder.file.write(builder.encode(string(content))); err != nil {
		return nil, err
	}

	return data, nil
}

func (builder *jsonFileBuilder) ToJSONSync() any {
	raw, err := os.ReadFile(builder.Path())
	if err != nil {
		return map[string]any{}
	}

	decoded, err := builder.decode(string(raw))
	if err != nil {
		return map[string]any{}
	}

	var parsed any
	if err := json.Unmarshal([]byte(decoded), &parsed); err != nil {
		return map[string]any{}
	}

	return parsed
}

func (builder *jsonFileBuilder) Set(key string, value any) (any, error) {
	data, _ := builder.ToJSON()
	object := initStorageAsObject(data)
	object[key] = value
	if _, err := builder.SetJSON(object); err != nil {
		return nil, err
	}
	return value, nil
}

func (builder *jsonFileBuilder) Get(key string) (any, error) {
	data, _ := builder.ToJSON()
	return initStorageAsObject(data)[key], nil
}

func (builder *jsonFileBuilder) Remove(key string) (any, error) {
	data, _ := builder.ToJSON()
	object := initStorageAsObject(data)
	delete(object, key)
	return builder.SetJSON(object)
}

func (builder *jsonFileBuilder) Clear() (any, error) {
	return builder.SetJSON(map[string]any{})
}

func (builder *jsonFileBuilder) GetSync(key string) any {
	data := builder.ToJSONSync()
	return initStorageAsObject(data)[key]
}

func (builder *jsonFileBuilder) Update(key string, updateFn func(value any, data map[string]any) (any, error)) (any, error) {
	data, _ := builder.ToJSON()
	object := initStorageAsObject(data)
	value, err := updateFn(object[key], object)
	if err != nil {
		return nil, err
	}
	object[key] = value
	return builder.SetJSON(object)
}

func (builder *jsonFileBuilder) Backup(fullName string) error {
	dir := filepath.Dir(fullName)
	if !pathExists(dir) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}

	if err := builder.file.copy(fullName); err != nil {
		return err
	}

	return builder.file.rm()
}

func (store *chatFileStore) ToJSON() (any, error) {
	return store.base.ToJSON()
}

func (store *chatFileStore) SetJSON(data any) (any, error) {
	return store.base.SetJSON(data)
}

func (store *chatFileStore) Get(key string) (any, error) {
	data, err := store.base.Get(key)
	if err != nil {
		return nil, err
	}

	if key == "chat.history" {
		return migrateChatHistory(data), nil
	}

	return data, nil
}

func (store *chatFileStore) Set(key string, value any) (any, error) {
	return store.base.Set(key, value)
}

func (store *chatFileStore) GetSync(key string) any {
	data := store.base.GetSync(key)
	if key == "chat.history" {
		return migrateChatHistory(data)
	}
	return data
}

func (store *chatFileStore) Remove(key string) (any, error) {
	return store.base.Remove(key)
}

func (store *chatFileStore) Clear() (any, error) {
	return store.base.Clear()
}

func (store *chatFileStore) Update(key string, updateFn func(value any, data map[string]any) (any, error)) (any, error) {
	return store.base.Update(key, updateFn)
}

func (store *chatFileStore) Backup(fullName string) error {
	return store.base.Backup(fullName)
}

func buildMessageListStorage(conversationID string, dir string) *jsonFileBuilder {
	historyDir := filepath.Join(dir, "aionui-chat-history")
	if !pathExists(historyDir) {
		_ = os.MkdirAll(historyDir, 0o755)
	}

	return newJSONFileBuilder(func() string {
		return filepath.Join(dir, "aionui-chat-history", conversationID+".txt")
	})
}

func (store *conversationHistoryStore) Set(key string, data any) (any, error) {
	storage := buildMessageListStorage(key, store.dirResolver())
	return storage.SetJSON(data)
}

func (store *conversationHistoryStore) Get(key string) (any, error) {
	storage := buildMessageListStorage(key, store.dirResolver())
	data, err := storage.ToJSON()
	if err != nil {
		return []any{}, err
	}

	if list, ok := data.([]any); ok {
		return list, nil
	}

	return []any{}, nil
}

func (store *conversationHistoryStore) GetSync(key string) any {
	storage := buildMessageListStorage(key, store.dirResolver())
	data := storage.ToJSONSync()
	if list, ok := data.([]any); ok {
		return list
	}
	return []any{}
}

func (store *conversationHistoryStore) Backup(conversationID string) error {
	storage := buildMessageListStorage(conversationID, store.dirResolver())
	return storage.Backup(
		filepath.Join(
			store.dirResolver(),
			"aionui-chat-history",
			"backup",
			fmt.Sprintf("%s_%d.txt", conversationID, time.Now().UnixMilli()),
		),
	)
}

func migrateChatHistory(data any) any {
	history, ok := data.([]any)
	if !ok {
		return data
	}

	for _, entry := range history {
		conversation, ok := entry.(map[string]any)
		if !ok {
			continue
		}

		if initStorageValueString(conversation, "type") != "gemini" {
			continue
		}

		model, ok := conversation["model"].(map[string]any)
		if !ok {
			continue
		}

		if selectedModel, exists := model["selectedModel"]; exists {
			if _, hasUseModel := model["useModel"]; !hasUseModel {
				model["useModel"] = selectedModel
			}
			delete(model, "selectedModel")
		}
	}

	return history
}

func getDirConfig() *initStorageAionUIDirConfig {
	dirConfigOnce.Do(func() {
		raw := ProcessEnv.GetSync("aionui.dir")
		decoded, err := decodeValue[initStorageAionUIDirConfig](raw)
		if err != nil {
			return
		}

		if decoded.WorkDir == "" && decoded.CacheDir == "" {
			return
		}

		dirConfig = &decoded
	})

	return dirConfig
}

func getCacheDir() string {
	cacheDirOnce.Do(func() {
		cacheDirValue = getHomePage()
		if dir := getDirConfig(); dir != nil && dir.CacheDir != "" {
			cacheDirValue = dir.CacheDir
		}
	})

	return cacheDirValue
}

func GetAssistantsDir() string {
	return filepath.Join(getCacheDir(), storagePathAssistants)
}

func GetSkillsDir() string {
	return filepath.Join(getCacheDir(), storagePathSkills)
}

func GetBuiltinSkillsCopyDir() string {
	return filepath.Join(getCacheDir(), storagePathBuiltinSkills)
}

func GetAutoSkillsDir() string {
	return filepath.Join(GetBuiltinSkillsCopyDir(), "_builtin")
}

func GetCronSkillsDir() string {
	return filepath.Join(getCacheDir(), storagePathCronSkills)
}

func initBuiltinAssistantRules() error {
	assistantsDir := GetAssistantsDir()
	userSkillsDir := GetSkillsDir()
	builtinSkillsCopyDir := GetBuiltinSkillsCopyDir()

	resolveBuiltinDir := func(dirPath string) string {
		appPath := initStorageAppPath()
		var candidates []string

		if initStorageIsPackaged() {
			const resourcesPrefix = "src/process/resources/"
			prodPath := strings.TrimPrefix(dirPath, resourcesPrefix)
			candidates = []string{filepath.Join(appPath, prodPath)}
		} else {
			candidates = []string{filepath.Join(appPath, dirPath)}
		}

		for _, candidate := range candidates {
			if pathExists(candidate) {
				return candidate
			}
		}

		log.Printf("[AionUi] Could not find builtin %s directory, tried: %v", dirPath, candidates)
		return candidates[0]
	}

	presetsNeedDefaultRulesDir := false
	for _, preset := range presets.AssistantPresets {
		if preset.ResourceDir == "" && len(preset.RuleFiles) > 0 {
			presetsNeedDefaultRulesDir = true
			break
		}
	}

	rulesDir := ""
	if presetsNeedDefaultRulesDir {
		rulesDir = resolveBuiltinDir("rules")
	}

	builtinSkillsDir := resolveBuiltinDir("src/process/resources/skills")
	if !pathExists(builtinSkillsDir) {
		executable, executableErr := os.Executable()
		executableDir := "."
		if executableErr == nil {
			executableDir = filepath.Dir(executable)
		}

		cwd, cwdErr := os.Getwd()
		if cwdErr != nil {
			cwd = "."
		}

		skillsFallbacks := []string{
			filepath.Join(executableDir, "skills"),
			filepath.Join(executableDir, "..", "skills"),
			filepath.Join(cwd, "dist-server", "skills"),
		}

		for _, candidate := range skillsFallbacks {
			if pathExists(candidate) {
				builtinSkillsDir = candidate
				break
			}
		}
	}

	if pathExists(builtinSkillsDir) {
		if !pathExists(builtinSkillsCopyDir) {
			if err := os.MkdirAll(builtinSkillsCopyDir, 0o755); err != nil {
				return err
			}
		}

		if err := CopyDirectoryRecursively(builtinSkillsDir, builtinSkillsCopyDir, &CopyOptions{
			Overwrite: initStorageBoolPtr(true),
		}); err != nil {
			log.Printf("[AionUi] Failed to sync builtin skills directory: %v", err)
		} else {
			srcNames := map[string]struct{}{}
			srcEntries, _ := os.ReadDir(builtinSkillsDir)
			for _, entry := range srcEntries {
				if entry.IsDir() {
					srcNames[entry.Name()] = struct{}{}
				}
			}

			destEntries, _ := os.ReadDir(builtinSkillsCopyDir)
			for _, entry := range destEntries {
				if !entry.IsDir() {
					continue
				}

				if _, ok := srcNames[entry.Name()]; !ok {
					_ = os.RemoveAll(filepath.Join(builtinSkillsCopyDir, entry.Name()))
				}
			}
		}
	}

	for _, dir := range []string{
		userSkillsDir,
		GetCronSkillsDir(),
		assistantsDir,
	} {
		if !pathExists(dir) {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
	}

	for _, preset := range presets.AssistantPresets {
		assistantID := "builtin-" + preset.ID
		presetRulesDir := rulesDir
		presetSkillsDir := builtinSkillsDir
		if preset.ResourceDir != "" {
			presetRulesDir = resolveBuiltinDir(preset.ResourceDir)
			presetSkillsDir = resolveBuiltinDir(preset.ResourceDir)
		}

		if len(preset.RuleFiles) > 0 {
			for locale, ruleFile := range preset.RuleFiles {
				sourceRulesPath := filepath.Join(presetRulesDir, ruleFile)
				targetPath := filepath.Join(assistantsDir, fmt.Sprintf("%s.%s.md", assistantID, locale))

				if !pathExists(sourceRulesPath) {
					log.Printf("[AionUi] Source rule file not found: %s", sourceRulesPath)
					continue
				}

				content, err := os.ReadFile(sourceRulesPath)
				if err != nil {
					log.Printf("[AionUi] Failed to copy rule file %s: %v", ruleFile, err)
					continue
				}

				replaced := strings.ReplaceAll(string(content), "skills/", filepath.ToSlash(userSkillsDir)+"/")
				if err := os.WriteFile(targetPath, []byte(replaced), 0o644); err != nil {
					log.Printf("[AionUi] Failed to copy rule file %s: %v", ruleFile, err)
				}
			}
		} else {
			patternPrefix := assistantID + "."
			files, _ := os.ReadDir(assistantsDir)
			for _, file := range files {
				if strings.HasPrefix(file.Name(), patternPrefix) && strings.HasSuffix(file.Name(), ".md") {
					_ = os.Remove(filepath.Join(assistantsDir, file.Name()))
				}
			}
		}

		if len(preset.SkillFiles) > 0 {
			for locale, skillFile := range preset.SkillFiles {
				sourceSkillsPath := filepath.Join(presetSkillsDir, skillFile)
				targetPath := filepath.Join(assistantsDir, fmt.Sprintf("%s-skills.%s.md", assistantID, locale))

				if !pathExists(sourceSkillsPath) {
					log.Printf("[AionUi] Source skill file not found: %s", sourceSkillsPath)
					continue
				}

				content, err := os.ReadFile(sourceSkillsPath)
				if err != nil {
					log.Printf("[AionUi] Failed to copy skill file %s: %v", skillFile, err)
					continue
				}

				replaced := strings.ReplaceAll(string(content), "skills/", filepath.ToSlash(userSkillsDir)+"/")
				if err := os.WriteFile(targetPath, []byte(replaced), 0o644); err != nil {
					log.Printf("[AionUi] Failed to copy skill file %s: %v", skillFile, err)
				}
			}
		} else {
			patternPrefix := assistantID + "-skills."
			files, _ := os.ReadDir(assistantsDir)
			for _, file := range files {
				if strings.HasPrefix(file.Name(), patternPrefix) && strings.HasSuffix(file.Name(), ".md") {
					_ = os.Remove(filepath.Join(assistantsDir, file.Name()))
				}
			}
		}
	}

	return nil
}

func getBuiltinAssistants() []initStorageAssistantConfig {
	assistants := make([]initStorageAssistantConfig, 0, len(presets.AssistantPresets))

	for _, preset := range presets.AssistantPresets {
		enabledByDefault := preset.ID == "word-creator" ||
			preset.ID == "ppt-creator" ||
			preset.ID == "excel-creator" ||
			preset.ID == "academic-paper" ||
			preset.ID == "morph-ppt" ||
			preset.ID == "cowork" ||
			preset.ID == "openclaw-setup" ||
			preset.ID == "star-office-helper" ||
			preset.ID == "story-roleplay" ||
			preset.ID == "moltbook" ||
			preset.ID == "beautiful-mermaid"

		presetAgentType := "gemini"
		if preset.PresetAgentType != nil {
			presetAgentType = string(*preset.PresetAgentType)
		}

		assistants = append(assistants, initStorageAssistantConfig{
			ID:              "builtin-" + preset.ID,
			Name:            preset.NameI18n["en-US"],
			NameI18n:        cloneStringMap(preset.NameI18n),
			Description:     preset.DescriptionI18n["en-US"],
			DescriptionI18n: cloneStringMap(preset.DescriptionI18n),
			Avatar:          preset.Avatar,
			Enabled:         initStorageBoolPtr(enabledByDefault),
			IsPreset:        initStorageBoolPtr(true),
			IsBuiltin:       initStorageBoolPtr(true),
			PresetAgentType: presetAgentType,
			EnabledSkills:   append([]string(nil), preset.DefaultEnabledSkills...),
			PromptsI18n:     cloneStringSliceMap(preset.PromptsI18n),
		})
	}

	return assistants
}

func getDefaultMcpServers() []initStorageMcpServer {
	now := time.Now().UnixMilli()

	return []initStorageMcpServer{
		{
			ID:          fmt.Sprintf("mcp_default_%d_0", now),
			Name:        "chrome-devtools",
			Description: initStorageStringPtr("Default MCP server: chrome-devtools"),
			Enabled:     false,
			Transport: map[string]any{
				"type":    "stdio",
				"command": "npx",
				"args":    []string{"-y", "chrome-devtools-mcp@latest"},
			},
			CreatedAt:    now,
			UpdatedAt:    now,
			OriginalJSON: "{\n  \"chrome-devtools\": {\n    \"command\": \"npx\",\n    \"args\": [\"-y\", \"chrome-devtools-mcp@latest\"]\n  }\n}",
		},
	}
}

func getBuiltinMcpBaseDir() string {
	executable, err := os.Executable()
	if err != nil {
		return "."
	}

	mainModuleDir := filepath.Dir(executable)
	baseDir := mainModuleDir
	if filepath.Base(mainModuleDir) == "chunks" {
		baseDir = filepath.Dir(mainModuleDir)
	}

	if initStorageIsPackaged() {
		return strings.Replace(baseDir, "app.asar", "app.asar.unpacked", 1)
	}

	return baseDir
}

func GetBuiltinMcpScriptPath(scriptName string) string {
	return filepath.Clean(filepath.Join(getBuiltinMcpBaseDir(), scriptName+".js"))
}

func ensureBuiltinMcpServers() {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[AionUi] Failed to ensure built-in MCP servers: %v", recovered)
		}
	}()

	rawServers, err := configFile.Get("mcp.config")
	if err != nil {
		rawServers = nil
	}
	mcpServers := decodeMcpServers(rawServers)
	now := time.Now().UnixMilli()
	changed := false

	scriptPath := GetBuiltinMcpScriptPath("builtin-mcp-image-gen")

	existingIdx := -1
	for index, server := range mcpServers {
		if initStorageBoolFromValue(server.Builtin) && server.ID == builtinImageGenID {
			existingIdx = index
			break
		}
	}

	oldConfigRaw, _ := configFile.Get("tools.imageGenerationModel")
	oldConfig, _ := decodeValue[initStorageImageGenerationModelConfig](oldConfigRaw)
	shouldEnable := oldConfig.Switch != nil && *oldConfig.Switch

	buildEnvFromConfig := func(cfg initStorageImageGenerationModelConfig) map[string]string {
		env := map[string]string{}
		if cfg.Platform != "" {
			env["AIONUI_IMG_PLATFORM"] = cfg.Platform
		}
		if cfg.BaseURL != "" {
			env["AIONUI_IMG_BASE_URL"] = cfg.BaseURL
		}
		if cfg.APIKey != "" {
			env["AIONUI_IMG_API_KEY"] = cfg.APIKey
		}
		if cfg.UseModel != "" {
			env["AIONUI_IMG_MODEL"] = cfg.UseModel
		}
		return env
	}

	buildOriginalJSON := func(scriptPathValue string, env map[string]string) string {
		payload := map[string]any{
			builtinImageGenName: map[string]any{
				"command": "node",
				"args":    []string{scriptPathValue},
				"env":     env,
			},
		}
		data, marshalErr := json.MarshalIndent(payload, "", "  ")
		if marshalErr != nil {
			return "{}"
		}
		return string(data)
	}

	if existingIdx >= 0 {
		existing := mcpServers[existingIdx]
		needsNameMigration := existing.Name != builtinImageGenName && containsString(builtinImageGenLegacyNames, existing.Name)
		needsPathUpdate := transportType(existing.Transport) == "stdio" &&
			transportCommand(existing.Transport) == "node" &&
			(firstString(transportArgs(existing.Transport)) != scriptPath || needsNameMigration)
		needsMigration := shouldEnable && !existing.Enabled

		if needsNameMigration || needsPathUpdate || needsMigration {
			updatedTransport := cloneStringAnyMap(existing.Transport)
			if transportType(updatedTransport) == "stdio" {
				if needsPathUpdate {
					updatedTransport["args"] = []string{scriptPath}
				}
				if needsMigration {
					updatedTransport["env"] = mergeStringMaps(transportEnv(updatedTransport), buildEnvFromConfig(oldConfig))
				}
			}

			newOriginalJSON := existing.OriginalJSON
			if needsPathUpdate && transportType(updatedTransport) == "stdio" {
				newOriginalJSON = buildOriginalJSON(scriptPath, transportEnv(updatedTransport))
			}

			existing.Name = chooseString(needsNameMigration, builtinImageGenName, existing.Name)
			existing.Transport = updatedTransport
			existing.OriginalJSON = newOriginalJSON
			existing.Enabled = chooseBool(needsMigration, true, existing.Enabled)
			existing.UpdatedAt = now
			mcpServers[existingIdx] = existing
			changed = true
		}
	} else {
		env := buildEnvFromConfig(oldConfig)
		mcpServers = append(mcpServers, initStorageMcpServer{
			ID:          builtinImageGenID,
			Name:        builtinImageGenName,
			Description: initStorageStringPtr("Built-in image generation tool powered by AI models. Configure the model in Settings > Tools."),
			Enabled:     shouldEnable,
			Builtin:     initStorageBoolPtr(true),
			Transport: map[string]any{
				"type":    "stdio",
				"command": "node",
				"args":    []string{scriptPath},
				"env":     env,
			},
			CreatedAt:    now,
			UpdatedAt:    now,
			OriginalJSON: buildOriginalJSON(scriptPath, env),
		})
		changed = true
	}

	if changed {
		if _, err := configFile.Set("mcp.config", mcpServers); err == nil {
			log.Printf("[AionUi] Built-in MCP servers ensured")
		}
	}

	if shouldEnable {
		oldConfig.Switch = nil
		_, _ = configFile.Set("tools.imageGenerationModel", oldConfig)
	}
}

func cleanupOrphanedHealthCheckConversations() {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[AionUi] Failed to cleanup orphaned health-check conversations: %v", recovered)
		}
	}()

	db := initStorageGetDatabase()
	pageSize := 1000
	idsToDelete := []string{}
	page := 0
	hasMore := true

	for hasMore {
		result := initStorageCallMethod(db, "GetUserConversations", nil, page, pageSize)
		for _, conversation := range initStorageAsSlice(initStorageValue(result, "data")) {
			extra := initStorageValue(conversation, "extra")
			if initStorageValueBool(extra, "isHealthCheck") {
				id := initStorageValueString(conversation, "id")
				if id != "" {
					idsToDelete = append(idsToDelete, id)
				}
			}
		}

		hasMore = initStorageValueBool(result, "hasMore")
		page++
	}

	deletedCount := 0
	for _, id := range idsToDelete {
		deleted := initStorageCallMethod(db, "DeleteConversation", id)
		if initStorageResultSuccess(deleted) && initStorageResultBoolData(deleted) {
			deletedCount++
		}
	}

	if deletedCount > 0 {
		log.Printf("[AionUi] Cleaned up %d orphaned health-check conversation(s) on startup", deletedCount)
	}
}

func InitStorage() {
	t0 := time.Now()
	mark := func(label string) {
		log.Printf("[AionUi:init] %s +%dms", label, time.Since(t0).Milliseconds())
	}

	mark("start")

	_ = migrateLegacyData()
	mark("1. migrateLegacyData")

	homePage, homeErr := initStorageGetConfigPath()
	dataPath, dataErr := initStorageGetDataPath()
	if homeErr != nil || dataErr != nil {
		log.Printf("[AionUi] initStorage path resolution failed: config=%v data=%v", homeErr, dataErr)
		return
	}

	EnsureDirectory(homePage)
	EnsureDirectory(dataPath)

	// TODO(refactor-go): Wire the Go storage runtime interceptor API from
	// common/config/storage.go once it exists. For now these exported stores are
	// used directly and the shared storage namespaces remain untouched.
	mark("3. storage interceptors")

	electronKnown := false
	hasElectron := false
	if detected, err := initStorageHasElectronAppPath(); err == nil {
		electronKnown = true
		hasElectron = detected
	} else {
		log.Printf("[AionUi] Failed to detect Electron runtime: %v", err)
	}

	if electronKnown && !hasElectron {
		MigrateFromElectronConfig(ProcessConfig)

		importFrom := os.Getenv("IMPORT_CONFIG_FROM")
		if importFrom != "" {
			overwrite := os.Getenv("IMPORT_CONFIG_OVERWRITE") == "true"
			ImportConfigFromFile(importFrom, overwrite, ProcessConfig)
		}
	}

	existingMcpConfig, _ := configFile.Get("mcp.config")
	if len(decodeMcpServers(existingMcpConfig)) == 0 {
		if _, err := configFile.Set("mcp.config", getDefaultMcpServers()); err == nil {
			log.Printf("[AionUi] Default MCP servers initialized")
		}
	}

	ensureBuiltinMcpServers()
	mark("4. MCP config")

	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf("[AionUi] Failed to initialize builtin assistants: %v", recovered)
			}
		}()

		if err := initBuiltinAssistantRules(); err != nil {
			log.Printf("[AionUi] Failed to initialize builtin assistants: %v", err)
			return
		}
		mark("5.1 initBuiltinAssistantRules")

		existingAgentsRaw, _ := configFile.Get("acp.customAgents")
		existingAgents, _ := decodeValue[[]initStorageAssistantConfig](existingAgentsRaw)
		builtinAssistants := getBuiltinAssistants()

		assistantEnabledMigrationKey := "migration.assistantEnabledFixed"
		migrationDone := initStorageBoolFromValue(configFile.GetSync(assistantEnabledMigrationKey))
		needsMigration := !migrationDone && len(existingAgents) > 0

		builtinSkillsMigrationKey := "migration.builtinDefaultSkillsAdded_v2"
		builtinSkillsMigrationDone := initStorageBoolFromValue(configFile.GetSync(builtinSkillsMigrationKey))
		needsBuiltinSkillsMigration := !builtinSkillsMigrationDone

		promptsI18nMigrationKey := "migration.promptsI18nAdded"
		promptsI18nMigrationDone := initStorageBoolFromValue(configFile.GetSync(promptsI18nMigrationKey))
		needsPromptsI18nMigration := !promptsI18nMigrationDone

		updatedAgents := append([]initStorageAssistantConfig(nil), existingAgents...)
		hasChanges := false

		for _, builtin := range builtinAssistants {
			index := -1
			for i, existing := range updatedAgents {
				if existing.ID == builtin.ID {
					index = i
					break
				}
			}

			if index >= 0 {
				existing := updatedAgents[index]

				promptsI18nMissing := len(existing.PromptsI18n) == 0 && len(builtin.PromptsI18n) > 0
				promptsI18nChanged := !reflect.DeepEqual(existing.PromptsI18n, builtin.PromptsI18n)
				needsPromptsI18nUpdate := needsPromptsI18nMigration || promptsI18nMissing || promptsI18nChanged

				nameI18nMissing := len(existing.NameI18n) == 0 && len(builtin.NameI18n) > 0
				nameI18nChanged := !reflect.DeepEqual(existing.NameI18n, builtin.NameI18n)
				descriptionI18nMissing := len(existing.DescriptionI18n) == 0 && len(builtin.DescriptionI18n) > 0
				descriptionI18nChanged := !reflect.DeepEqual(existing.DescriptionI18n, builtin.DescriptionI18n)

				shouldUpdate := existing.Name != builtin.Name ||
					existing.Description != builtin.Description ||
					existing.Avatar != builtin.Avatar ||
					!initStorageBoolEqual(existing.IsPreset, builtin.IsPreset) ||
					!initStorageBoolEqual(existing.IsBuiltin, builtin.IsBuiltin) ||
					nameI18nMissing ||
					nameI18nChanged ||
					descriptionI18nMissing ||
					descriptionI18nChanged ||
					needsPromptsI18nUpdate

				needsEnabledFix := existing.Enabled == nil || needsMigration
				resolvedEnabled := existing.Enabled
				if needsEnabledFix {
					resolvedEnabled = builtin.Enabled
				}

				resolvedPresetAgentType := existing.PresetAgentType
				if resolvedPresetAgentType == "" {
					resolvedPresetAgentType = builtin.PresetAgentType
				}

				resolvedEnabledSkills := append([]string(nil), existing.EnabledSkills...)
				needsSkillsMigration := needsBuiltinSkillsMigration && len(builtin.EnabledSkills) > 0 && len(existing.EnabledSkills) == 0
				if needsSkillsMigration {
					resolvedEnabledSkills = append([]string(nil), builtin.EnabledSkills...)
				}

				if shouldUpdate || needsEnabledFix || needsSkillsMigration || needsPromptsI18nUpdate {
					updatedAgents[index] = initStorageAssistantConfig{
						ID:              existing.ID,
						Name:            builtin.Name,
						NameI18n:        cloneStringMap(builtin.NameI18n),
						Description:     builtin.Description,
						DescriptionI18n: cloneStringMap(builtin.DescriptionI18n),
						Avatar:          builtin.Avatar,
						Enabled:         resolvedEnabled,
						IsPreset:        builtin.IsPreset,
						IsBuiltin:       builtin.IsBuiltin,
						PresetAgentType: resolvedPresetAgentType,
						EnabledSkills:   append([]string(nil), resolvedEnabledSkills...),
						PromptsI18n:     cloneStringSliceMap(builtin.PromptsI18n),
					}
					hasChanges = true
				}
			} else {
				updatedAgents = append([]initStorageAssistantConfig{builtin}, updatedAgents...)
				hasChanges = true
			}
		}

		if hasChanges {
			_, _ = configFile.Set("acp.customAgents", updatedAgents)
		}
		if needsMigration {
			_, _ = configFile.Set(assistantEnabledMigrationKey, true)
		}
		if needsBuiltinSkillsMigration {
			_, _ = configFile.Set(builtinSkillsMigrationKey, true)
		}
		if needsPromptsI18nMigration {
			_, _ = configFile.Set(promptsI18nMigrationKey, true)
		}
		mark("5.2 assistant config + migrations")
	}()

	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf("[InitStorage] Database initialization failed, falling back to file-based storage: %v", recovered)
			}
		}()

		_ = initStorageGetDatabase()
		cleanupOrphanedHealthCheckConversations()
	}()
	mark("6. database")

	if electronKnown && hasElectron {
		// TODO(refactor-go): Register application.systemInfo.provider here once
		// common/adapter/ipcBridge.go is safe to import and its unexported
		// provider payload types can be wired without broadening this refactor.
	}

	mark("done")
}

func GetSystemDir() initStorageSystemDir {
	dirConfig := getDirConfig()
	workDir := initStorageMustDataPath()
	if dirConfig != nil && dirConfig.WorkDir != "" {
		workDir = dirConfig.WorkDir
	}

	return initStorageSystemDir{
		CacheDir: getCacheDir(),
		WorkDir:  workDir,
		LogDir:   initStorageLogsDir(),
		Platform: runtime.GOOS,
		Arch:     runtime.GOARCH,
	}
}

func LoadSkillsContent(enabledSkills []string) string {
	if len(enabledSkills) == 0 {
		return ""
	}

	cacheKeyParts := append([]string(nil), enabledSkills...)
	sort.Strings(cacheKeyParts)
	cacheKey := strings.Join(cacheKeyParts, ",")

	skillsContentCacheMu.RLock()
	if cached, ok := skillsContentCache[cacheKey]; ok {
		skillsContentCacheMu.RUnlock()
		return cached
	}
	skillsContentCacheMu.RUnlock()

	skillsDir := GetSkillsDir()
	builtinSkillsDir := GetAutoSkillsDir()
	skillContents := make([]string, 0, len(enabledSkills))

	for _, skillName := range enabledSkills {
		candidates := []string{
			filepath.Join(builtinSkillsDir, skillName, "SKILL.md"),
			filepath.Join(GetBuiltinSkillsCopyDir(), skillName, "SKILL.md"),
			filepath.Join(skillsDir, skillName, "SKILL.md"),
			filepath.Join(skillsDir, skillName+".md"),
		}

		var content string
		for _, candidate := range candidates {
			if !pathExists(candidate) {
				continue
			}

			data, err := os.ReadFile(candidate)
			if err != nil {
				log.Printf("[AionUi] Failed to load skill %s: %v", skillName, err)
				continue
			}

			content = string(data)
			break
		}

		if strings.TrimSpace(content) != "" {
			skillContents = append(skillContents, fmt.Sprintf("## Skill: %s\n%s", skillName, content))
		}
	}

	result := ""
	if len(skillContents) > 0 {
		result = "[Available Skills]\n" + strings.Join(skillContents, "\n\n")
	}

	skillsContentCacheMu.Lock()
	skillsContentCache[cacheKey] = result
	skillsContentCacheMu.Unlock()

	return result
}

func ClearSkillsCache() {
	skillsContentCacheMu.Lock()
	skillsContentCache = map[string]string{}
	skillsContentCacheMu.Unlock()
}

func initStorageAppPath() string {
	cwd, err := os.Getwd()
	if err == nil && cwd != "" {
		return cwd
	}

	executable, executableErr := os.Executable()
	if executableErr == nil && executable != "" {
		return filepath.Dir(executable)
	}

	panic(initStorageTodo("resolve platform app path"))
}

func initStorageIsPackaged() bool {
	return os.Getenv("IS_PACKAGED") == "true"
}

func initStorageLogsDir() string {
	if logsDir := strings.TrimSpace(os.Getenv("LOGS_DIR")); logsDir != "" {
		return logsDir
	}

	homeDir, err := os.UserHomeDir()
	if err != nil || homeDir == "" {
		return filepath.Join(getCacheDir(), "logs")
	}

	return filepath.Join(homeDir, ".aionui-server", "logs")
}

func initStorageGetDatabase() any {
	db, err := database.GetDatabase()
	if err != nil {
		panic(err)
	}

	return db
}

func initStorageGetConfigPath() (value string, err error) {
	defer initStorageRecoverAsError("GetConfigPath", &err)
	value = GetConfigPath()
	return value, err
}

func initStorageGetDataPath() (value string, err error) {
	defer initStorageRecoverAsError("GetDataPath", &err)
	value = GetDataPath()
	return value, err
}

func initStorageGetTempPath() (value string, err error) {
	defer initStorageRecoverAsError("GetTempPath", &err)
	value = GetTempPath()
	return value, err
}

func initStorageHasElectronAppPath() (value bool, err error) {
	defer initStorageRecoverAsError("HasElectronAppPath", &err)
	value = HasElectronAppPath()
	return value, err
}

func initStorageMustConfigPath() string {
	value, err := initStorageGetConfigPath()
	if err != nil {
		panic(err)
	}
	return value
}

func initStorageMustDataPath() string {
	value, err := initStorageGetDataPath()
	if err != nil {
		panic(err)
	}
	return value
}

func initStorageRecoverAsError(action string, target *error) {
	if recovered := recover(); recovered != nil {
		switch typed := recovered.(type) {
		case error:
			*target = fmt.Errorf("%s failed: %w", action, typed)
		default:
			*target = fmt.Errorf("%s failed: %v", action, typed)
		}
	}
}

func initStorageTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}

func initStorageCallMethod(receiver any, methodName string, args ...any) any {
	receiverValue := reflect.ValueOf(receiver)
	if !receiverValue.IsValid() {
		panic(fmt.Errorf("initStorage: cannot call %s on <nil>", methodName))
	}

	method := receiverValue.MethodByName(methodName)
	if !method.IsValid() {
		panic(fmt.Errorf("initStorage: method %s is not available on %T", methodName, receiver))
	}

	methodType := method.Type()
	methodArgs := make([]reflect.Value, len(args))
	for index, argument := range args {
		if argument == nil {
			methodArgs[index] = reflect.Zero(methodType.In(index))
			continue
		}

		value := reflect.ValueOf(argument)
		if value.Type().AssignableTo(methodType.In(index)) {
			methodArgs[index] = value
			continue
		}

		if value.Type().ConvertibleTo(methodType.In(index)) {
			methodArgs[index] = value.Convert(methodType.In(index))
			continue
		}

		methodArgs[index] = value
	}

	results := method.Call(methodArgs)
	switch len(results) {
	case 0:
		return nil
	case 1:
		return results[0].Interface()
	default:
		values := make([]any, len(results))
		for index, result := range results {
			values[index] = result.Interface()
		}
		return values
	}
}

func initStorageResultSuccess(result any) bool {
	return initStorageValueBool(result, "success")
}

func initStorageResultBoolData(result any) bool {
	value, ok := initStorageValue(result, "data").(bool)
	return ok && value
}

func initStorageValueString(value any, key string) string {
	resolved := initStorageValue(value, key)
	switch typed := resolved.(type) {
	case string:
		return typed
	case fmt.Stringer:
		return typed.String()
	case nil:
		return ""
	default:
		return fmt.Sprint(typed)
	}
}

func initStorageValueBool(value any, key string) bool {
	return initStorageBoolFromValue(initStorageValue(value, key))
}

func initStorageValue(value any, key string) any {
	if value == nil {
		return nil
	}

	inspected := reflect.ValueOf(value)
	for inspected.IsValid() && (inspected.Kind() == reflect.Pointer || inspected.Kind() == reflect.Interface) {
		if inspected.IsNil() {
			return nil
		}
		inspected = inspected.Elem()
	}

	if !inspected.IsValid() {
		return nil
	}

	switch inspected.Kind() {
	case reflect.Map:
		for _, mapKey := range inspected.MapKeys() {
			if mapKey.Kind() != reflect.String {
				continue
			}

			if strings.EqualFold(mapKey.String(), key) {
				mapValue := inspected.MapIndex(mapKey)
				if mapValue.IsValid() {
					return mapValue.Interface()
				}
			}
		}
	case reflect.Struct:
		inspectedType := inspected.Type()
		for index := 0; index < inspectedType.NumField(); index++ {
			field := inspectedType.Field(index)
			if strings.EqualFold(field.Name, key) {
				fieldValue := inspected.Field(index)
				if fieldValue.IsValid() && fieldValue.CanInterface() {
					return fieldValue.Interface()
				}
			}

			tagName := strings.Split(field.Tag.Get("json"), ",")[0]
			if tagName != "" && strings.EqualFold(tagName, key) {
				fieldValue := inspected.Field(index)
				if fieldValue.IsValid() && fieldValue.CanInterface() {
					return fieldValue.Interface()
				}
			}
		}
	}

	return nil
}

func initStorageAsObject(value any) map[string]any {
	if object, ok := value.(map[string]any); ok && object != nil {
		return object
	}
	return map[string]any{}
}

func initStorageAsSlice(value any) []any {
	if value == nil {
		return []any{}
	}

	inspected := reflect.ValueOf(value)
	for inspected.IsValid() && (inspected.Kind() == reflect.Pointer || inspected.Kind() == reflect.Interface) {
		if inspected.IsNil() {
			return []any{}
		}
		inspected = inspected.Elem()
	}

	if !inspected.IsValid() || (inspected.Kind() != reflect.Array && inspected.Kind() != reflect.Slice) {
		return []any{}
	}

	result := make([]any, inspected.Len())
	for index := 0; index < inspected.Len(); index++ {
		result[index] = inspected.Index(index).Interface()
	}
	return result
}

func initStorageBoolPtr(value bool) *bool {
	return &value
}

func initStorageStringPtr(value string) *string {
	return &value
}

func initStorageBoolEqual(left *bool, right *bool) bool {
	if left == nil && right == nil {
		return true
	}
	if left == nil || right == nil {
		return false
	}
	return *left == *right
}

func initStorageBoolFromValue(value any) bool {
	boolean, ok := value.(bool)
	return ok && boolean
}

func cloneStringMap(source map[string]string) map[string]string {
	if len(source) == 0 {
		return nil
	}

	target := make(map[string]string, len(source))
	for key, value := range source {
		target[key] = value
	}
	return target
}

func cloneStringSliceMap(source map[string][]string) map[string][]string {
	if len(source) == 0 {
		return nil
	}

	target := make(map[string][]string, len(source))
	for key, value := range source {
		target[key] = append([]string(nil), value...)
	}
	return target
}

func cloneStringAnyMap(source map[string]any) map[string]any {
	if len(source) == 0 {
		return map[string]any{}
	}

	target := make(map[string]any, len(source))
	for key, value := range source {
		target[key] = value
	}
	return target
}

func mergeStringMaps(left map[string]string, right map[string]string) map[string]string {
	merged := map[string]string{}
	for key, value := range left {
		merged[key] = value
	}
	for key, value := range right {
		merged[key] = value
	}
	return merged
}

func chooseString(condition bool, whenTrue string, whenFalse string) string {
	if condition {
		return whenTrue
	}
	return whenFalse
}

func chooseBool(condition bool, whenTrue bool, whenFalse bool) bool {
	if condition {
		return whenTrue
	}
	return whenFalse
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func firstString(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func transportType(transport map[string]any) string {
	return initStorageValueString(transport, "type")
}

func transportCommand(transport map[string]any) string {
	return initStorageValueString(transport, "command")
}

func transportArgs(transport map[string]any) []string {
	raw := initStorageValue(transport, "args")
	if raw == nil {
		return []string{}
	}

	if typed, ok := raw.([]string); ok {
		return append([]string(nil), typed...)
	}

	values := initStorageAsSlice(raw)
	result := make([]string, 0, len(values))
	for _, value := range values {
		if text, ok := value.(string); ok {
			result = append(result, text)
		}
	}
	return result
}

func transportEnv(transport map[string]any) map[string]string {
	raw := initStorageValue(transport, "env")
	if raw == nil {
		return map[string]string{}
	}

	decoded, err := decodeValue[map[string]string](raw)
	if err != nil {
		return map[string]string{}
	}
	return decoded
}

func decodeMcpServers(raw any) []initStorageMcpServer {
	decoded, err := decodeValue[[]initStorageMcpServer](raw)
	if err != nil || decoded == nil {
		return []initStorageMcpServer{}
	}
	return decoded
}

func decodeValue[T any](input any) (T, error) {
	var zero T
	if input == nil {
		return zero, nil
	}

	data, err := json.Marshal(input)
	if err != nil {
		return zero, err
	}

	if len(data) == 0 || string(data) == "null" {
		return zero, nil
	}

	if err := json.Unmarshal(data, &zero); err != nil {
		return zero, err
	}
	return zero, nil
}
