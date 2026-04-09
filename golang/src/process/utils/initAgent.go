/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"

	commontypes "ditto-golang/src/common/types"
	commonutils "ditto-golang/src/common/utils"
)

// TODO(refactor-go): Replace the reflection-based option readers below with
// direct typed access once the Go mirror of process/services/IConversationService
// exposes the stable CreateConversationParams shape everywhere.

type SetupAssistantWorkspaceOptions struct {
	AgentType            string
	Backend              string
	EnabledSkills        []string
	ExcludeBuiltinSkills []string
	ExtraSkillPaths      []string
}

type workspaceBuildResult struct {
	Workspace       string
	CustomWorkspace bool
}

// HasNativeSkillSupport re-exports the ACP backend capability helper for
// backward compatibility.
func HasNativeSkillSupport(agentTypeOrBackend string) bool {
	return commontypes.HasNativeSkillSupport(agentTypeOrBackend)
}

// SetupAssistantWorkspace sets up native skill symlinks inside a temporary
// workspace so CLIs with native SkillManager support can auto-discover them.
func SetupAssistantWorkspace(workspace string, options SetupAssistantWorkspaceOptions) error {
	key := options.Backend
	if key == "" {
		key = options.AgentType
	}

	skillsDirs := commontypes.GetSkillsDirsForBackend(key)
	if len(skillsDirs) == 0 {
		return nil
	}

	autoSkillsDir := GetAutoSkillsDir()
	userSkillsDir := GetSkillsDir()
	excludeSet := make(map[string]struct{}, len(options.ExcludeBuiltinSkills))
	for _, skillName := range options.ExcludeBuiltinSkills {
		excludeSet[skillName] = struct{}{}
	}

	for _, skillsRelDir := range skillsDirs {
		targetSkillsDir := filepath.Join(workspace, skillsRelDir)
		if err := os.MkdirAll(targetSkillsDir, 0o755); err != nil {
			return err
		}

		autoSkillNames := []string{}
		autoSkillSet := map[string]struct{}{}
		if entries, err := os.ReadDir(autoSkillsDir); err == nil {
			for _, entry := range entries {
				autoSkillNames = append(autoSkillNames, entry.Name())
				autoSkillSet[entry.Name()] = struct{}{}
			}
		}

		for _, skillName := range autoSkillNames {
			if _, excluded := excludeSet[skillName]; excluded {
				continue
			}

			sourceSkillDir := filepath.Join(autoSkillsDir, skillName)
			targetSkillDir := filepath.Join(targetSkillsDir, skillName)

			if _, err := os.Stat(sourceSkillDir); err != nil {
				log.Printf("[setupAssistantWorkspace] Builtin skill directory not found: %s", sourceSkillDir)
				continue
			}

			if _, err := os.Lstat(targetSkillDir); err == nil {
				continue
			}

			if err := initAgentCreateSkillLink(sourceSkillDir, targetSkillDir); err != nil {
				log.Printf("[setupAssistantWorkspace] Builtin skill directory not found: %s", sourceSkillDir)
				continue
			}

			log.Printf("[setupAssistantWorkspace] Symlinked builtin skill: %s -> %s", skillName, targetSkillDir)
		}

		for _, skillName := range options.EnabledSkills {
			if _, alreadyBuiltin := autoSkillSet[skillName]; alreadyBuiltin {
				continue
			}

			builtinCandidate := filepath.Join(GetBuiltinSkillsCopyDir(), skillName)
			userCandidate := filepath.Join(userSkillsDir, skillName)
			sourceSkillDir := userCandidate
			if initAgentPathExists(builtinCandidate) {
				sourceSkillDir = builtinCandidate
			}
			targetSkillDir := filepath.Join(targetSkillsDir, skillName)

			if _, err := os.Stat(sourceSkillDir); err != nil {
				log.Printf("[setupAssistantWorkspace] Skill directory not found: %s", sourceSkillDir)
				continue
			}

			if _, err := os.Lstat(targetSkillDir); err == nil {
				continue
			}

			if err := initAgentCreateSkillLink(sourceSkillDir, targetSkillDir); err != nil {
				log.Printf("[setupAssistantWorkspace] Skill directory not found: %s", sourceSkillDir)
				continue
			}

			log.Printf("[setupAssistantWorkspace] Symlinked skill: %s -> %s", skillName, targetSkillDir)
		}

		for _, extraPath := range options.ExtraSkillPaths {
			skillDirName := filepath.Base(extraPath)
			targetSkillDir := filepath.Join(targetSkillsDir, skillDirName)

			if _, err := os.Stat(extraPath); err != nil {
				log.Printf("[setupAssistantWorkspace] Extra skill directory not found: %s", extraPath)
				continue
			}

			if _, err := os.Lstat(targetSkillDir); err == nil {
				continue
			}

			if err := initAgentCreateSkillLink(extraPath, targetSkillDir); err != nil {
				log.Printf("[setupAssistantWorkspace] Extra skill directory not found: %s", extraPath)
				continue
			}

			log.Printf("[setupAssistantWorkspace] Symlinked extra skill: %s -> %s", extraPath, targetSkillDir)
		}
	}

	return nil
}

func buildWorkspaceWidthFiles(
	defaultWorkspaceName string,
	workspace string,
	_defaultFiles []string,
	providedCustomWorkspace *bool,
) (workspaceBuildResult, error) {
	customWorkspace := workspace != ""
	if providedCustomWorkspace != nil {
		customWorkspace = *providedCustomWorkspace
	}

	if workspace == "" {
		tempPath := GetSystemDir().WorkDir
		workspace = filepath.Join(tempPath, defaultWorkspaceName)
		if err := os.MkdirAll(workspace, 0o755); err != nil {
			return workspaceBuildResult{}, err
		}
	} else {
		absolutePath, err := filepath.Abs(workspace)
		if err == nil {
			workspace = absolutePath
		} else {
			workspace = filepath.Clean(workspace)
		}
	}

	return workspaceBuildResult{
		Workspace:       workspace,
		CustomWorkspace: customWorkspace,
	}, nil
}

func CreateGeminiAgent(
	model any,
	workspace string,
	defaultFiles []string,
	webSearchEngine string,
	customWorkspace bool,
	contextFileName string,
	presetRules string,
	enabledSkills []string,
	presetAssistantID string,
	sessionMode string,
	isHealthCheck bool,
	extraSkillPaths []string,
	excludeBuiltinSkills []string,
) (commontypes.ChatConversation, error) {
	result, err := buildWorkspaceWidthFiles(
		fmt.Sprintf("gemini-temp-%d", time.Now().UnixMilli()),
		workspace,
		defaultFiles,
		&customWorkspace,
	)
	if err != nil {
		return nil, err
	}

	if !result.CustomWorkspace {
		if err := SetupAssistantWorkspace(result.Workspace, SetupAssistantWorkspaceOptions{
			AgentType:            "gemini",
			EnabledSkills:        enabledSkills,
			ExtraSkillPaths:      extraSkillPaths,
			ExcludeBuiltinSkills: excludeBuiltinSkills,
		}); err != nil {
			return nil, err
		}
	}

	return commontypes.ChatConversation{
		"type":  "gemini",
		"model": model,
		"extra": map[string]any{
			"workspace":         result.Workspace,
			"customWorkspace":   result.CustomWorkspace,
			"webSearchEngine":   webSearchEngine,
			"contextFileName":   contextFileName,
			"presetRules":       presetRules,
			"contextContent":    presetRules,
			"enabledSkills":     enabledSkills,
			"presetAssistantId": presetAssistantID,
			"sessionMode":       sessionMode,
			"isHealthCheck":     isHealthCheck,
		},
		"desc":       initAgentDesc(result.CustomWorkspace, result.Workspace),
		"createTime": time.Now().UnixMilli(),
		"modifyTime": time.Now().UnixMilli(),
		"name":       result.Workspace,
		"id":         commonutils.UUID(),
	}, nil
}

func CreateAcpAgent(options any) (commontypes.ChatConversation, error) {
	extra, _ := initAgentLookup(options, "extra")
	backend, _ := initAgentStringFrom(extra, "backend")
	workspace, _ := initAgentStringFrom(extra, "workspace")
	defaultFiles, _ := initAgentStringSliceFrom(extra, "defaultFiles")
	customWorkspace, hasCustomWorkspace := initAgentBoolFrom(extra, "customWorkspace")
	enabledSkills, _ := initAgentStringSliceFrom(extra, "enabledSkills")
	extraSkillPaths, _ := initAgentStringSliceFrom(extra, "extraSkillPaths")
	excludeBuiltinSkills, _ := initAgentStringSliceFrom(extra, "excludeBuiltinSkills")

	result, err := buildWorkspaceWidthFiles(
		fmt.Sprintf("%s-temp-%d", backend, time.Now().UnixMilli()),
		workspace,
		defaultFiles,
		initAgentOptionalBool(customWorkspace, hasCustomWorkspace),
	)
	if err != nil {
		return nil, err
	}

	if !result.CustomWorkspace {
		if err := SetupAssistantWorkspace(result.Workspace, SetupAssistantWorkspaceOptions{
			Backend:              backend,
			EnabledSkills:        enabledSkills,
			ExtraSkillPaths:      extraSkillPaths,
			ExcludeBuiltinSkills: excludeBuiltinSkills,
		}); err != nil {
			return nil, err
		}
	}

	extraMap := map[string]any{
		"workspace":       result.Workspace,
		"customWorkspace": result.CustomWorkspace,
		"backend":         backend,
		"enabledSkills":   enabledSkills,
	}
	initAgentSetStringIfPresent(extraMap, "cliPath", extra, "cliPath")
	initAgentSetStringIfPresent(extraMap, "agentName", extra, "agentName")
	initAgentSetStringIfPresent(extraMap, "customAgentId", extra, "customAgentId")
	initAgentSetStringIfPresent(extraMap, "presetContext", extra, "presetContext")
	initAgentSetStringIfPresent(extraMap, "presetAssistantId", extra, "presetAssistantId")
	initAgentSetStringIfPresent(extraMap, "sessionMode", extra, "sessionMode")
	initAgentSetStringIfPresent(extraMap, "currentModelId", extra, "currentModelId")
	initAgentSetBoolIfPresent(extraMap, "isHealthCheck", extra, "isHealthCheck")
	if teamID, ok := initAgentStringFrom(extra, "teamId"); ok && teamID != "" {
		extraMap["teamId"] = teamID
	}

	return commontypes.ChatConversation{
		"type":       "acp",
		"extra":      extraMap,
		"createTime": time.Now().UnixMilli(),
		"modifyTime": time.Now().UnixMilli(),
		"name":       result.Workspace,
		"id":         commonutils.UUID(),
	}, nil
}

func CreateNanobotAgent(options any) (commontypes.ChatConversation, error) {
	extra, _ := initAgentLookup(options, "extra")
	workspace, _ := initAgentStringFrom(extra, "workspace")
	defaultFiles, _ := initAgentStringSliceFrom(extra, "defaultFiles")
	customWorkspace, hasCustomWorkspace := initAgentBoolFrom(extra, "customWorkspace")
	enabledSkills, _ := initAgentStringSliceFrom(extra, "enabledSkills")
	extraSkillPaths, _ := initAgentStringSliceFrom(extra, "extraSkillPaths")
	excludeBuiltinSkills, _ := initAgentStringSliceFrom(extra, "excludeBuiltinSkills")

	result, err := buildWorkspaceWidthFiles(
		fmt.Sprintf("nanobot-temp-%d", time.Now().UnixMilli()),
		workspace,
		defaultFiles,
		initAgentOptionalBool(customWorkspace, hasCustomWorkspace),
	)
	if err != nil {
		return nil, err
	}

	if !result.CustomWorkspace {
		if err := SetupAssistantWorkspace(result.Workspace, SetupAssistantWorkspaceOptions{
			AgentType:            "nanobot",
			EnabledSkills:        enabledSkills,
			ExtraSkillPaths:      extraSkillPaths,
			ExcludeBuiltinSkills: excludeBuiltinSkills,
		}); err != nil {
			return nil, err
		}
	}

	extraMap := map[string]any{
		"workspace":       result.Workspace,
		"customWorkspace": result.CustomWorkspace,
		"enabledSkills":   enabledSkills,
	}
	initAgentSetStringIfPresent(extraMap, "presetAssistantId", extra, "presetAssistantId")

	return commontypes.ChatConversation{
		"type":       "nanobot",
		"extra":      extraMap,
		"createTime": time.Now().UnixMilli(),
		"modifyTime": time.Now().UnixMilli(),
		"name":       result.Workspace,
		"id":         commonutils.UUID(),
	}, nil
}

func CreateRemoteAgent(options any) (commontypes.ChatConversation, error) {
	extra, _ := initAgentLookup(options, "extra")
	workspace, _ := initAgentStringFrom(extra, "workspace")
	defaultFiles, _ := initAgentStringSliceFrom(extra, "defaultFiles")
	customWorkspace, hasCustomWorkspace := initAgentBoolFrom(extra, "customWorkspace")
	enabledSkills, _ := initAgentStringSliceFrom(extra, "enabledSkills")
	extraSkillPaths, _ := initAgentStringSliceFrom(extra, "extraSkillPaths")
	excludeBuiltinSkills, _ := initAgentStringSliceFrom(extra, "excludeBuiltinSkills")
	remoteAgentID, _ := initAgentStringFrom(extra, "remoteAgentId")

	result, err := buildWorkspaceWidthFiles(
		fmt.Sprintf("remote-temp-%d", time.Now().UnixMilli()),
		workspace,
		defaultFiles,
		initAgentOptionalBool(customWorkspace, hasCustomWorkspace),
	)
	if err != nil {
		return nil, err
	}

	if !result.CustomWorkspace {
		if err := SetupAssistantWorkspace(result.Workspace, SetupAssistantWorkspaceOptions{
			EnabledSkills:        enabledSkills,
			ExtraSkillPaths:      extraSkillPaths,
			ExcludeBuiltinSkills: excludeBuiltinSkills,
		}); err != nil {
			return nil, err
		}
	}

	extraMap := map[string]any{
		"workspace":       result.Workspace,
		"customWorkspace": result.CustomWorkspace,
		"remoteAgentId":   remoteAgentID,
		"enabledSkills":   enabledSkills,
	}
	initAgentSetStringIfPresent(extraMap, "presetAssistantId", extra, "presetAssistantId")

	return commontypes.ChatConversation{
		"type":       "remote",
		"extra":      extraMap,
		"createTime": time.Now().UnixMilli(),
		"modifyTime": time.Now().UnixMilli(),
		"name":       result.Workspace,
		"id":         commonutils.UUID(),
	}, nil
}

func CreateAionrsAgent(options any) (commontypes.ChatConversation, error) {
	extra, _ := initAgentLookup(options, "extra")
	model, _ := initAgentLookup(options, "model")
	workspace, _ := initAgentStringFrom(extra, "workspace")
	defaultFiles, _ := initAgentStringSliceFrom(extra, "defaultFiles")
	customWorkspace, hasCustomWorkspace := initAgentBoolFrom(extra, "customWorkspace")

	result, err := buildWorkspaceWidthFiles(
		fmt.Sprintf("aionrs-temp-%d", time.Now().UnixMilli()),
		workspace,
		defaultFiles,
		initAgentOptionalBool(customWorkspace, hasCustomWorkspace),
	)
	if err != nil {
		return nil, err
	}

	extraMap := map[string]any{
		"workspace":       result.Workspace,
		"customWorkspace": result.CustomWorkspace,
	}
	initAgentSetStringIfPresent(extraMap, "presetRules", extra, "presetRules")
	if enabledSkills, ok := initAgentStringSliceFrom(extra, "enabledSkills"); ok {
		extraMap["enabledSkills"] = enabledSkills
	}
	initAgentSetStringIfPresent(extraMap, "presetAssistantId", extra, "presetAssistantId")
	initAgentSetStringIfPresent(extraMap, "sessionMode", extra, "sessionMode")

	return commontypes.ChatConversation{
		"type":       "aionrs",
		"model":      model,
		"extra":      extraMap,
		"desc":       initAgentDesc(result.CustomWorkspace, result.Workspace),
		"createTime": time.Now().UnixMilli(),
		"modifyTime": time.Now().UnixMilli(),
		"name":       result.Workspace,
		"id":         commonutils.UUID(),
	}, nil
}

func CreateOpenClawAgent(options any) (commontypes.ChatConversation, error) {
	extra, _ := initAgentLookup(options, "extra")
	workspace, _ := initAgentStringFrom(extra, "workspace")
	defaultFiles, _ := initAgentStringSliceFrom(extra, "defaultFiles")
	customWorkspace, hasCustomWorkspace := initAgentBoolFrom(extra, "customWorkspace")
	enabledSkills, _ := initAgentStringSliceFrom(extra, "enabledSkills")
	extraSkillPaths, _ := initAgentStringSliceFrom(extra, "extraSkillPaths")
	excludeBuiltinSkills, _ := initAgentStringSliceFrom(extra, "excludeBuiltinSkills")
	backend, backendFound := initAgentStringFrom(extra, "backend")
	agentName, agentNameFound := initAgentStringFrom(extra, "agentName")
	cliPath, cliPathFound := initAgentStringFrom(extra, "cliPath")

	result, err := buildWorkspaceWidthFiles(
		fmt.Sprintf("openclaw-temp-%d", time.Now().UnixMilli()),
		workspace,
		defaultFiles,
		initAgentOptionalBool(customWorkspace, hasCustomWorkspace),
	)
	if err != nil {
		return nil, err
	}

	if !result.CustomWorkspace {
		if err := SetupAssistantWorkspace(result.Workspace, SetupAssistantWorkspaceOptions{
			EnabledSkills:        enabledSkills,
			ExtraSkillPaths:      extraSkillPaths,
			ExcludeBuiltinSkills: excludeBuiltinSkills,
		}); err != nil {
			return nil, err
		}
	}

	var expectedIdentityHash any
	if identityHash := ComputeOpenClawIdentityHash(&result.Workspace); identityHash != nil {
		expectedIdentityHash = *identityHash
	}

	runtimeValidationRaw, _ := initAgentLookup(extra, "runtimeValidation")
	switchedAt, hasSwitchedAt := initAgentInt64From(runtimeValidationRaw, "switchedAt")
	if !hasSwitchedAt {
		switchedAt = time.Now().UnixMilli()
	}

	gateway := map[string]any{
		"cliPath": nil,
	}
	if cliPathFound {
		gateway["cliPath"] = cliPath
	}

	runtimeValidation := map[string]any{
		"expectedWorkspace":    result.Workspace,
		"expectedBackend":      nil,
		"expectedAgentName":    nil,
		"expectedCliPath":      nil,
		"expectedIdentityHash": expectedIdentityHash,
		"switchedAt":           switchedAt,
	}
	if backendFound {
		runtimeValidation["expectedBackend"] = backend
	}
	if agentNameFound {
		runtimeValidation["expectedAgentName"] = agentName
	}
	if cliPathFound {
		runtimeValidation["expectedCliPath"] = cliPath
	}

	extraMap := map[string]any{
		"workspace":         result.Workspace,
		"customWorkspace":   result.CustomWorkspace,
		"gateway":           gateway,
		"runtimeValidation": runtimeValidation,
		"enabledSkills":     enabledSkills,
	}
	if backendFound {
		extraMap["backend"] = backend
	}
	if agentNameFound {
		extraMap["agentName"] = agentName
	}
	initAgentSetStringIfPresent(extraMap, "presetAssistantId", extra, "presetAssistantId")

	return commontypes.ChatConversation{
		"type":       "openclaw-gateway",
		"extra":      extraMap,
		"createTime": time.Now().UnixMilli(),
		"modifyTime": time.Now().UnixMilli(),
		"name":       result.Workspace,
		"id":         commonutils.UUID(),
	}, nil
}

func initAgentCreateSkillLink(source string, target string) error {
	if runtime.GOOS == "windows" {
		command := exec.Command("cmd", "/c", "mklink", "/J", target, source)
		output, err := command.CombinedOutput()
		if err != nil {
			message := strings.TrimSpace(string(output))
			if message != "" {
				return fmt.Errorf("%w: %s", err, message)
			}
			return err
		}
		return nil
	}

	return os.Symlink(source, target)
}

func initAgentOptionalBool(value bool, ok bool) *bool {
	if !ok {
		return nil
	}
	return &value
}

func initAgentDesc(customWorkspace bool, workspace string) string {
	if customWorkspace {
		return workspace
	}
	return ""
}

func initAgentPathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func initAgentSetStringIfPresent(target map[string]any, targetKey string, source any, sourceKey string) {
	if value, ok := initAgentStringFrom(source, sourceKey); ok {
		target[targetKey] = value
	}
}

func initAgentSetBoolIfPresent(target map[string]any, targetKey string, source any, sourceKey string) {
	if value, ok := initAgentBoolFrom(source, sourceKey); ok {
		target[targetKey] = value
	}
}

func initAgentLookup(source any, key string) (any, bool) {
	if source == nil {
		return nil, false
	}

	value := reflect.ValueOf(source)
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return nil, false
		}
		value = value.Elem()
	}

	if !value.IsValid() {
		return nil, false
	}

	switch value.Kind() {
	case reflect.Map:
		for _, mapKey := range value.MapKeys() {
			if mapKey.Kind() != reflect.String {
				continue
			}
			if strings.EqualFold(mapKey.String(), key) {
				resolved := value.MapIndex(mapKey)
				if !resolved.IsValid() {
					return nil, true
				}
				return resolved.Interface(), true
			}
		}
	case reflect.Struct:
		valueType := value.Type()
		for index := 0; index < valueType.NumField(); index++ {
			field := valueType.Field(index)
			tagName := strings.Split(field.Tag.Get("json"), ",")[0]
			if !strings.EqualFold(field.Name, key) && (tagName == "" || !strings.EqualFold(tagName, key)) {
				continue
			}

			fieldValue := value.Field(index)
			if !fieldValue.IsValid() || !fieldValue.CanInterface() {
				return nil, true
			}
			return fieldValue.Interface(), true
		}
	}

	return nil, false
}

func initAgentStringFrom(source any, key string) (string, bool) {
	value, ok := initAgentLookup(source, key)
	if !ok {
		return "", false
	}
	return initAgentStringValue(value)
}

func initAgentStringValue(value any) (string, bool) {
	if value == nil {
		return "", false
	}

	reflected := reflect.ValueOf(value)
	for reflected.IsValid() && (reflected.Kind() == reflect.Pointer || reflected.Kind() == reflect.Interface) {
		if reflected.IsNil() {
			return "", false
		}
		reflected = reflected.Elem()
	}

	if !reflected.IsValid() {
		return "", false
	}

	if reflected.Kind() == reflect.String {
		return reflected.String(), true
	}

	if stringer, ok := reflected.Interface().(fmt.Stringer); ok {
		return stringer.String(), true
	}

	return fmt.Sprint(reflected.Interface()), true
}

func initAgentBoolFrom(source any, key string) (bool, bool) {
	value, ok := initAgentLookup(source, key)
	if !ok {
		return false, false
	}
	return initAgentBoolValue(value)
}

func initAgentBoolValue(value any) (bool, bool) {
	if value == nil {
		return false, false
	}

	reflected := reflect.ValueOf(value)
	for reflected.IsValid() && (reflected.Kind() == reflect.Pointer || reflected.Kind() == reflect.Interface) {
		if reflected.IsNil() {
			return false, false
		}
		reflected = reflected.Elem()
	}

	if !reflected.IsValid() || reflected.Kind() != reflect.Bool {
		return false, false
	}

	return reflected.Bool(), true
}

func initAgentStringSliceFrom(source any, key string) ([]string, bool) {
	value, ok := initAgentLookup(source, key)
	if !ok {
		return nil, false
	}
	return initAgentStringSliceValue(value)
}

func initAgentStringSliceValue(value any) ([]string, bool) {
	if value == nil {
		return nil, false
	}

	reflected := reflect.ValueOf(value)
	for reflected.IsValid() && (reflected.Kind() == reflect.Pointer || reflected.Kind() == reflect.Interface) {
		if reflected.IsNil() {
			return nil, false
		}
		reflected = reflected.Elem()
	}

	if !reflected.IsValid() || (reflected.Kind() != reflect.Slice && reflected.Kind() != reflect.Array) {
		return nil, false
	}

	result := make([]string, 0, reflected.Len())
	for index := 0; index < reflected.Len(); index++ {
		item := reflected.Index(index)
		if !item.IsValid() || !item.CanInterface() {
			continue
		}

		text, ok := initAgentStringValue(item.Interface())
		if !ok {
			continue
		}
		result = append(result, text)
	}

	return result, true
}

func initAgentInt64From(source any, key string) (int64, bool) {
	value, ok := initAgentLookup(source, key)
	if !ok {
		return 0, false
	}

	if value == nil {
		return 0, false
	}

	reflected := reflect.ValueOf(value)
	for reflected.IsValid() && (reflected.Kind() == reflect.Pointer || reflected.Kind() == reflect.Interface) {
		if reflected.IsNil() {
			return 0, false
		}
		reflected = reflected.Elem()
	}

	if !reflected.IsValid() {
		return 0, false
	}

	switch reflected.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return reflected.Int(), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return int64(reflected.Uint()), true
	case reflect.Float32, reflect.Float64:
		return int64(reflected.Float()), true
	default:
		return 0, false
	}
}
