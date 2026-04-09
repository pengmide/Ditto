/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package extensions

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
)

type ExtensionLoaderOptions struct {
	ContinueOnError *bool `json:"continueOnError,omitempty"`
	StrictMode      *bool `json:"strictMode,omitempty"`
}

type ExtensionLoader struct {
	options extensionLoaderResolvedOptions
}

type extensionLoaderResolvedOptions struct {
	ContinueOnError bool
	StrictMode      *bool
}

type extensionLoaderScanSource struct {
	Dir    string
	Source ExtensionSource
}

type extensionLoaderUndefinedEnvVariableError struct {
	VarName  string
	message  string
	causeErr error
}

func (err *extensionLoaderUndefinedEnvVariableError) Error() string {
	if err == nil {
		return ""
	}

	if err.message != "" {
		return err.message
	}

	if err.causeErr != nil {
		return err.causeErr.Error()
	}

	return fmt.Sprintf(`undefined environment variable: %s`, err.VarName)
}

func (err *extensionLoaderUndefinedEnvVariableError) Unwrap() error {
	if err == nil {
		return nil
	}

	return err.causeErr
}

func NewExtensionLoader(options *ExtensionLoaderOptions) *ExtensionLoader {
	resolved := extensionLoaderResolvedOptions{
		ContinueOnError: true,
	}

	if options != nil {
		if options.ContinueOnError != nil {
			resolved.ContinueOnError = *options.ContinueOnError
		}
		resolved.StrictMode = extensionLoaderCloneBoolPtr(options.StrictMode)
	}

	return &ExtensionLoader{
		options: resolved,
	}
}

func (loader *ExtensionLoader) LoadAll() ([]LoadedExtension, error) {
	if loader == nil {
		loader = NewExtensionLoader(nil)
	}

	scanSources := loader.getScanSources()
	allExtensions := make([]LoadedExtension, 0)
	seenNames := make(map[string]struct{})

	for _, scanSource := range scanSources {
		extensions, err := loader.scanDirectory(scanSource.Dir, scanSource.Source)
		if err != nil {
			return nil, err
		}

		for _, extension := range extensions {
			if _, exists := seenNames[extension.Manifest.Name]; exists {
				log.Printf(
					`[Extensions] Skipping duplicate extension "%s" from %s (already loaded)`,
					extension.Manifest.Name,
					extension.Directory,
				)
				continue
			}

			seenNames[extension.Manifest.Name] = struct{}{}
			allExtensions = append(allExtensions, extension)
		}
	}

	return allExtensions, nil
}

func (loader *ExtensionLoader) getScanSources() []extensionLoaderScanSource {
	if loader == nil {
		loader = NewExtensionLoader(nil)
	}

	sources := make([]extensionLoaderScanSource, 0)
	seen := make(map[string]struct{})
	envDirs := GetEnvExtensionsDirs()
	isE2ETest := os.Getenv("AIONUI_E2E_TEST") == "1"

	pushSource := func(dir string, source ExtensionSource) {
		normalized := extensionLoaderResolvePath(dir)
		if _, exists := seen[normalized]; exists {
			return
		}

		seen[normalized] = struct{}{}
		sources = append(sources, extensionLoaderScanSource{
			Dir:    normalized,
			Source: source,
		})
	}

	for _, dir := range envDirs {
		pushSource(dir, ExtensionSourceEnv)
	}

	if !isE2ETest {
		userDir := GetUserExtensionsDir()
		pushSource(userDir, ExtensionSourceLocal)

		appDataDir := GetAppDataExtensionsDir()
		if appDataDir != userDir {
			pushSource(appDataDir, ExtensionSourceAppData)
		}
	}

	return sources
}

func (loader *ExtensionLoader) scanDirectory(
	baseDir string,
	source ExtensionSource,
) ([]LoadedExtension, error) {
	if !extensionLoaderPathExists(baseDir) {
		return []LoadedExtension{}, nil
	}

	extensions := make([]LoadedExtension, 0)
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		log.Printf("[Extensions] Failed to scan directory %s: %v", baseDir, err)
		return extensions, nil
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		extensionDir := filepath.Join(baseDir, entry.Name())
		manifestPath := filepath.Join(extensionDir, EXTENSION_MANIFEST_FILE)
		if !extensionLoaderPathExists(manifestPath) {
			continue
		}

		loaded, loadErr := loader.loadManifest(extensionDir, manifestPath, source)
		if loadErr != nil {
			var undefinedEnvErr *extensionLoaderUndefinedEnvVariableError
			if errors.As(loadErr, &undefinedEnvErr) {
				if !loader.options.ContinueOnError {
					return nil, loadErr
				}

				log.Printf(
					"[Extensions] Failed to load extension from %s: %s",
					extensionDir,
					undefinedEnvErr.Error(),
				)
				continue
			}

			log.Printf("[Extensions] Failed to load extension from %s: %v", extensionDir, loadErr)
			continue
		}

		if loaded != nil {
			extensions = append(extensions, *loaded)
		}
	}

	return extensions, nil
}

func (loader *ExtensionLoader) loadManifest(
	extensionDir string,
	manifestPath string,
	source ExtensionSource,
) (*LoadedExtension, error) {
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}

	jsonStr, err := extensionLoaderStripJSONComments(string(raw))
	if err != nil {
		return nil, err
	}

	var parsed any
	if err := json.Unmarshal([]byte(jsonStr), &parsed); err != nil {
		log.Printf("[Extensions] Invalid JSON in %s: %v", manifestPath, err)
		return nil, nil
	}

	fileResolved, err := extensionLoaderResolveFileRefs(parsed, extensionDir)
	if err != nil {
		return nil, err
	}

	resolved, err := extensionLoaderResolveEnvInObject(
		fileResolved,
		&ExtensionLoaderOptions{
			ContinueOnError: extensionLoaderBoolPtr(loader.options.ContinueOnError),
			StrictMode:      extensionLoaderCloneBoolPtr(loader.options.StrictMode),
		},
	)
	if err != nil {
		return nil, err
	}

	manifestData, err := json.Marshal(resolved)
	if err != nil {
		return nil, err
	}

	manifest, err := ParseExtensionManifest(manifestData)
	if err != nil {
		log.Printf("[Extensions] Schema validation failed for %s: %v", manifestPath, err)
		return nil, nil
	}

	return &LoadedExtension{
		Manifest:  *manifest,
		Directory: extensionDir,
		Source:    source,
	}, nil
}

func extensionLoaderResolvePath(value string) string {
	resolved, err := filepath.Abs(value)
	if err == nil {
		return resolved
	}

	return filepath.Clean(value)
}

func extensionLoaderPathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func extensionLoaderCloneBoolPtr(value *bool) *bool {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}

func extensionLoaderBoolPtr(value bool) *bool {
	cloned := value
	return &cloned
}

func extensionLoaderStripJSONComments(input string) (string, error) {
	_ = input
	return "", extensionLoaderTodo(
		"wire stripJsonComments for process/extensions.ExtensionLoader.loadManifest()",
	)
}

func extensionLoaderResolveFileRefs(obj any, extensionDir string) (any, error) {
	_ = obj
	_ = extensionDir
	return nil, extensionLoaderTodo(
		"wire process/extensions/resolvers/utils.resolveFileRefs()",
	)
}

func extensionLoaderResolveEnvInObject(
	obj any,
	options *ExtensionLoaderOptions,
) (any, error) {
	_ = obj
	_ = options
	return nil, extensionLoaderTodo(
		"wire process/extensions/resolvers/utils.resolveEnvInObject()",
	)
}

func extensionLoaderTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
