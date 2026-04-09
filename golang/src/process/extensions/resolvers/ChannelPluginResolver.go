/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package resolvers

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	extensions "ditto-golang/src/process/extensions"
	"ditto-golang/src/process/extensions/protocol"
	"ditto-golang/src/process/extensions/resolvers/utils"
	"ditto-golang/src/process/extensions/sandbox"
)

var debugEnabled = func() bool {
	value := os.Getenv("AIONUI_EXTENSION_DEBUG")
	return value == "1" || value == "true"
}()

var requiredChannelPluginMethods = []string{"start", "stop", "sendMessage"}

type channelPluginEntry struct {
	Constructor any                         `json:"constructor"`
	Meta        extensions.ExtChannelPlugin `json:"meta"`
}

type channelPluginRuntimeResolution struct {
	Constructor      any
	DuckTypedWrapped bool
}

func logSecurity(message string) {
	if debugEnabled {
		log.Printf("[Extension Security] %s", message)
	}
}

// ResolveChannelPlugins mirrors src/process/extensions/resolvers/ChannelPluginResolver.ts.
func ResolveChannelPlugins(loadedExtensions []extensions.LoadedExtension) map[string]channelPluginEntry {
	result := make(map[string]channelPluginEntry)

	for _, ext := range loadedExtensions {
		plugins := ext.Manifest.Contributes.ChannelPlugins
		if len(plugins) == 0 {
			continue
		}

		for _, plugin := range plugins {
			entryPath := utils.ResolveRuntimeEntryPath(ext.Directory, plugin.EntryPoint)
			if entryPath == nil {
				fallbackPath := resolveChannelPluginAbsolutePath(ext.Directory, plugin.EntryPoint)
				if !sandbox.IsPathWithinDirectory(fallbackPath, ext.Directory) {
					log.Printf("[Extension] Path traversal detected in channel plugin: %s", plugin.EntryPoint)
					continue
				}
				if _, err := os.Stat(fallbackPath); err != nil {
					log.Printf(
						"[Extension] Channel plugin entry not found (dist/source): %s (%s)",
						plugin.EntryPoint,
						ext.Manifest.Name,
					)
					continue
				}

				log.Printf(
					"[Extension] Channel plugin runtime entry resolver failed unexpectedly: %s (%s)",
					plugin.EntryPoint,
					ext.Manifest.Name,
				)
				continue
			}

			if _, exists := result[plugin.Type]; exists {
				log.Printf(`[Extension] Duplicate channel plugin type "%s", skipping`, plugin.Type)
				continue
			}

			logSecurity(
				fmt.Sprintf(
					"Loading channel plugin %q from: %s\n  WARNING: This code will run with FULL process privileges.\n  WARNING: Only load extensions from trusted sources.",
					plugin.Type,
					*entryPath,
				),
			)

			// TODO(refactor-go): Migrate to SandboxHost (Worker Thread) instead of
			// running in the main process. Channel plugin code currently executes
			// with full process privileges and should be isolated in a sandbox.
			resolution, err := resolveChannelPluginRuntime(plugin.Type, *entryPath)
			if err != nil {
				log.Printf(`[Extension] Failed to load channel plugin "%s": %v`, plugin.Type, err)
				continue
			}
			if resolution == nil {
				continue
			}

			meta := plugin
			meta.Icon = resolveChannelPluginIcon(plugin.Icon, ext.Directory)

			result[plugin.Type] = channelPluginEntry{
				Constructor: resolution.Constructor,
				Meta:        meta,
			}

			suffix := ""
			if resolution.DuckTypedWrapped {
				suffix = " [duck-typed-wrapped]"
			}

			log.Printf(
				"[Extension] Loaded channel plugin: %s from %s%s",
				plugin.Type,
				ext.Manifest.Name,
				suffix,
			)
			logSecurity(fmt.Sprintf(`Channel plugin "%s" loaded successfully`, plugin.Type))
		}
	}

	return result
}

func resolveChannelPluginRuntime(
	pluginType string,
	entryPath string,
) (*channelPluginRuntimeResolution, error) {
	module, err := loadChannelPluginModule(entryPath)
	if err != nil {
		return nil, err
	}

	pluginClass, err := resolveChannelPluginClass(module)
	if err != nil {
		return nil, err
	}

	isInternal, isDuckValid, err := validateChannelPluginClass(pluginClass)
	if err != nil {
		return nil, err
	}

	if !isInternal && !isDuckValid {
		log.Printf(
			`[Extension] Channel plugin "%s": exported class must extend BasePlugin or implement the required methods (%s)`,
			pluginType,
			strings.Join(requiredChannelPluginMethods, ", "),
		)
		return nil, nil
	}

	constructor := pluginClass
	duckTypedWrapped := false
	if !isInternal {
		constructor, err = createDuckTypedWrapper(pluginType, pluginClass)
		if err != nil {
			return nil, err
		}
		duckTypedWrapped = true
	}

	return &channelPluginRuntimeResolution{
		Constructor:      constructor,
		DuckTypedWrapped: duckTypedWrapped,
	}, nil
}

func loadChannelPluginModule(entryPath string) (any, error) {
	return nil, channelPluginResolverTodo(
		"wire JS module loading for extension channel plugin entry %q",
		entryPath,
	)
}

func resolveChannelPluginClass(module any) (any, error) {
	_ = module
	return nil, channelPluginResolverTodo(
		"wire channel plugin export resolution (default, Plugin, CommonJS, first export)",
	)
}

func validateChannelPluginClass(pluginClass any) (bool, bool, error) {
	_ = pluginClass
	return false, false, channelPluginResolverTodo(
		"wire BasePlugin inheritance and duck-typed channel plugin validation",
	)
}

func createDuckTypedWrapper(pluginType string, pluginClass any) (any, error) {
	_ = pluginClass
	return nil, channelPluginResolverTodo(
		"wire duck-typed wrapper for external channel plugin %q",
		pluginType,
	)
}

func resolveChannelPluginIcon(icon *string, extensionDir string) *string {
	if icon == nil {
		return nil
	}

	if *icon == "" || hasChannelPluginAbsoluteIconPrefix(*icon) {
		return channelPluginCloneStringPtr(*icon)
	}

	absPath := resolveChannelPluginAbsolutePath(extensionDir, *icon)
	iconURL := protocol.ToAssetURL(absPath)
	return &iconURL
}

func hasChannelPluginAbsoluteIconPrefix(icon string) bool {
	return strings.HasPrefix(icon, "http:") ||
		strings.HasPrefix(icon, "https:") ||
		strings.HasPrefix(icon, "data:") ||
		strings.HasPrefix(icon, "aion-asset:") ||
		strings.HasPrefix(icon, "file:")
}

func resolveChannelPluginAbsolutePath(extensionDir string, targetPath string) string {
	candidatePath := targetPath
	if !filepath.IsAbs(candidatePath) {
		candidatePath = filepath.Join(extensionDir, targetPath)
	}

	absolutePath, err := filepath.Abs(candidatePath)
	if err != nil {
		return filepath.Clean(candidatePath)
	}

	return filepath.Clean(absolutePath)
}

func channelPluginCloneStringPtr(value string) *string {
	cloned := value
	return &cloned
}

func channelPluginResolverTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
