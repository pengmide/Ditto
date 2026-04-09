/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package resolvers

import (
	"log"
	"os"
	"path/filepath"
	"strings"

	extensions "ditto-golang/src/process/extensions"
	"ditto-golang/src/process/extensions/protocol"
	"ditto-golang/src/process/extensions/sandbox"
)

const (
	assistantResolverKindAssistant = "assistant"
	assistantResolverKindAgent     = "agent"
)

// ResolveAssistants mirrors src/process/extensions/resolvers/AssistantResolver.ts.
func ResolveAssistants(loadedExtensions []extensions.LoadedExtension) []map[string]any {
	assistants := make([]map[string]any, 0)

	for _, ext := range loadedExtensions {
		declaredAssistants := ext.Manifest.Contributes.Assistants
		if len(declaredAssistants) == 0 {
			continue
		}

		for _, assistant := range declaredAssistants {
			config, err := convertAssistant(assistant, ext, assistantResolverKindAssistant)
			if err != nil {
				log.Printf(
					`[Extensions] Failed to resolve assistant "%s" from %s: %v`,
					assistant.ID,
					ext.Manifest.Name,
					err,
				)
				continue
			}

			assistants = append(assistants, config)
		}
	}

	return assistants
}

// ResolveAgents mirrors the TS agent resolver sourced from contributes.agents.
func ResolveAgents(loadedExtensions []extensions.LoadedExtension) []map[string]any {
	agents := make([]map[string]any, 0)

	for _, ext := range loadedExtensions {
		declaredAgents := ext.Manifest.Contributes.Agents
		if len(declaredAgents) == 0 {
			continue
		}

		for _, agent := range declaredAgents {
			config, err := convertAssistant(agent, ext, assistantResolverKindAgent)
			if err != nil {
				log.Printf(
					`[Extensions] Failed to resolve agent "%s" from %s: %v`,
					agent.ID,
					ext.Manifest.Name,
					err,
				)
				continue
			}

			agents = append(agents, config)
		}
	}

	return agents
}

func convertAssistant(
	assistant extensions.ExtAssistant,
	ext extensions.LoadedExtension,
	kind string,
) (map[string]any, error) {
	context := readContextFile(assistant.ContextFile, ext.Directory)

	var description any
	if assistant.Description != nil {
		description = *assistant.Description
	}

	var avatar any
	if assistant.Avatar != nil && *assistant.Avatar != "" {
		avatar = resolveAssistantIconPath(*assistant.Avatar, ext.Directory)
	}

	return map[string]any{
		"id":              "ext-" + assistant.ID,
		"name":            assistant.Name,
		"description":     description,
		"avatar":          avatar,
		"presetAgentType": assistant.PresetAgentType,
		"context":         context,
		"models":          assistant.Models,
		"enabledSkills":   assistant.EnabledSkills,
		"prompts":         assistant.Prompts,
		"isPreset":        true,
		"isBuiltin":       false,
		"enabled":         true,
		"_source":         "extension",
		"_extensionName":  ext.Manifest.Name,
		"_kind":           kind,
	}, nil
}

func readContextFile(relativePath string, extensionDir string) string {
	absolutePath := resolveAssistantAbsolutePath(relativePath, extensionDir)
	if !sandbox.IsPathWithinDirectory(absolutePath, extensionDir) {
		log.Printf("[Extensions] Context file path traversal attempt: %s", relativePath)
		return ""
	}

	if _, err := os.Stat(absolutePath); err != nil {
		if os.IsNotExist(err) {
			log.Printf("[Extensions] Context file not found: %s", absolutePath)
		} else {
			log.Printf("[Extensions] Failed to read context file %s: %v", absolutePath, err)
		}
		return ""
	}

	content, err := os.ReadFile(absolutePath)
	if err != nil {
		log.Printf("[Extensions] Failed to read context file %s: %v", absolutePath, err)
		return ""
	}

	return string(content)
}

func resolveAssistantIconPath(icon string, extensionDir string) any {
	if strings.HasPrefix(icon, "http://") || strings.HasPrefix(icon, "https://") {
		return icon
	}

	if !strings.Contains(icon, "/") && !strings.Contains(icon, `\`) && !strings.Contains(icon, ".") {
		return icon
	}

	absolutePath := resolveAssistantAbsolutePath(icon, extensionDir)
	if !sandbox.IsPathWithinDirectory(absolutePath, extensionDir) {
		log.Printf("[Extensions] Assistant icon path traversal attempt: %s", icon)
		return nil
	}

	return protocol.ToAssetURL(absolutePath)
}

func resolveAssistantAbsolutePath(targetPath string, extensionDir string) string {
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
