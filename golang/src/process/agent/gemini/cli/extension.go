/**
 * @license
 * Copyright 2025 Google LLC
 * SPDX-License-Identifier: Apache-2.0
 */

package cli

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
)

const (
	EXTENSIONS_DIRECTORY_NAME  = ".gemini/extensions"
	EXTENSIONS_CONFIG_FILENAME = "gemini-extension.json"
)

type extensionConfigFile struct {
	Name            string         `json:"name"`
	Version         string         `json:"version"`
	McpServers      map[string]any `json:"mcpServers,omitempty"`
	ContextFileName any            `json:"contextFileName,omitempty"`
	ExcludeTools    []string       `json:"excludeTools,omitempty"`
}

func init() {
	geminiCliAnnotateActiveExtensions = AnnotateActiveExtensions
}

// LoadExtensions mirrors src/process/agent/gemini/cli/extension.ts loadExtensions().
func LoadExtensions(workspaceDir string) []GeminiCLIExtension {
	allExtensions := append(loadExtensionsFromDir(workspaceDir), loadExtensionsFromDir(extensionUserHomeDir())...)

	uniqueExtensions := make(map[string]GeminiCLIExtension, len(allExtensions))
	orderedNames := make([]string, 0, len(allExtensions))
	for _, extension := range allExtensions {
		if _, exists := uniqueExtensions[extension.Name]; exists {
			continue
		}
		uniqueExtensions[extension.Name] = extension
		orderedNames = append(orderedNames, extension.Name)
	}

	result := make([]GeminiCLIExtension, 0, len(orderedNames))
	for _, name := range orderedNames {
		result = append(result, uniqueExtensions[name])
	}
	return result
}

func loadExtensionsFromDir(dir string) []GeminiCLIExtension {
	if dir == "" {
		return []GeminiCLIExtension{}
	}

	extensionsDir := filepath.Join(dir, EXTENSIONS_DIRECTORY_NAME)
	entries, err := os.ReadDir(extensionsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []GeminiCLIExtension{}
		}
		log.Printf("Warning: failed to read extensions directory %s: %v", extensionsDir, err)
		return []GeminiCLIExtension{}
	}

	extensions := make([]GeminiCLIExtension, 0, len(entries))
	for _, entry := range entries {
		extensionDir := filepath.Join(extensionsDir, entry.Name())
		extension := loadExtension(extensionDir)
		if extension != nil {
			extensions = append(extensions, *extension)
		}
	}
	return extensions
}

func loadExtension(extensionDir string) *GeminiCLIExtension {
	stat, err := os.Stat(extensionDir)
	if err != nil {
		log.Printf("Warning: failed to stat extension path %s: %v", extensionDir, err)
		return nil
	}
	if !stat.IsDir() {
		log.Printf("Warning: unexpected file %s in extensions directory.", extensionDir)
		return nil
	}

	configFilePath := filepath.Join(extensionDir, EXTENSIONS_CONFIG_FILENAME)
	if _, err := os.Stat(configFilePath); err != nil {
		if os.IsNotExist(err) {
			log.Printf(
				"Warning: extension directory %s does not contain a config file %s.",
				extensionDir,
				configFilePath,
			)
			return nil
		}
		log.Printf("Warning: failed to access extension config %s: %v", configFilePath, err)
		return nil
	}

	configContent, err := os.ReadFile(configFilePath)
	if err != nil {
		log.Printf("Warning: error parsing extension config in %s: %v", configFilePath, err)
		return nil
	}

	var config extensionConfigFile
	if err := json.Unmarshal(configContent, &config); err != nil {
		log.Printf("Warning: error parsing extension config in %s: %v", configFilePath, err)
		return nil
	}
	if config.Name == "" || config.Version == "" {
		log.Printf("Invalid extension config in %s: missing name or version.", configFilePath)
		return nil
	}

	contextFileNames := getContextFileNames(config)
	contextFiles := make([]string, 0, len(contextFileNames))
	for _, contextFileName := range contextFileNames {
		contextFilePath := filepath.Join(extensionDir, contextFileName)
		if _, err := os.Stat(contextFilePath); err == nil {
			contextFiles = append(contextFiles, contextFilePath)
		}
	}

	return &GeminiCLIExtension{
		Name:         config.Name,
		Version:      config.Version,
		IsActive:     true,
		Path:         extensionDir,
		ContextFiles: contextFiles,
		ID:           config.Name + "-" + config.Version,
		McpServers:   cloneMap(config.McpServers),
		ExcludeTools: cloneStringSlice(config.ExcludeTools),
	}
}

func getContextFileNames(config extensionConfigFile) []string {
	if config.ContextFileName == nil {
		return []string{"QWEN.md"}
	}

	switch value := config.ContextFileName.(type) {
	case string:
		return []string{value}
	case []string:
		return cloneStringSlice(value)
	case []any:
		contextFileNames := make([]string, 0, len(value))
		for _, item := range value {
			name, ok := item.(string)
			if !ok {
				continue
			}
			contextFileNames = append(contextFileNames, name)
		}
		if len(contextFileNames) > 0 {
			return contextFileNames
		}
	}

	return []string{"QWEN.md"}
}

// AnnotateActiveExtensions mirrors src/process/agent/gemini/cli/extension.ts
// annotateActiveExtensions().
func AnnotateActiveExtensions(
	extensions []GeminiCLIExtension,
	enabledExtensionNames []string,
) []GeminiCLIExtension {
	if len(enabledExtensionNames) == 0 {
		annotated := cloneExtensions(extensions)
		for index := range annotated {
			annotated[index].IsActive = true
		}
		return annotated
	}

	lowerCaseEnabledExtensions := make(map[string]struct{}, len(enabledExtensionNames))
	for _, name := range enabledExtensionNames {
		lowerCaseEnabledExtensions[strings.ToLower(strings.TrimSpace(name))] = struct{}{}
	}

	if len(lowerCaseEnabledExtensions) == 1 {
		if _, ok := lowerCaseEnabledExtensions["none"]; ok {
			annotated := cloneExtensions(extensions)
			for index := range annotated {
				annotated[index].IsActive = false
			}
			return annotated
		}
	}

	notFoundNames := make(map[string]struct{}, len(lowerCaseEnabledExtensions))
	for name := range lowerCaseEnabledExtensions {
		notFoundNames[name] = struct{}{}
	}

	annotated := cloneExtensions(extensions)
	for index := range annotated {
		lowerCaseName := strings.ToLower(annotated[index].Name)
		_, isActive := lowerCaseEnabledExtensions[lowerCaseName]
		annotated[index].IsActive = isActive
		if isActive {
			delete(notFoundNames, lowerCaseName)
		}
	}

	for requestedName := range notFoundNames {
		log.Printf("Extension not found: %s", requestedName)
	}

	return annotated
}

func extensionUserHomeDir() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return homeDir
}
