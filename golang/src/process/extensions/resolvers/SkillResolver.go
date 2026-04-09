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

	extensions "ditto-golang/src/process/extensions"
	"ditto-golang/src/process/extensions/sandbox"
)

// ResolveSkills mirrors src/process/extensions/resolvers/SkillResolver.ts.
func ResolveSkills(loadedExtensions []extensions.LoadedExtension) []extensions.ResolvedSkill {
	skills := make([]extensions.ResolvedSkill, 0)

	for _, ext := range loadedExtensions {
		declaredSkills := ext.Manifest.Contributes.Skills
		if len(declaredSkills) == 0 {
			continue
		}

		for _, skill := range declaredSkills {
			resolved := convertSkill(skill, ext)
			if resolved != nil {
				skills = append(skills, *resolved)
			}
		}
	}

	return skills
}

func convertSkill(skill extensions.ExtSkill, ext extensions.LoadedExtension) *extensions.ResolvedSkill {
	absolutePath := resolveSkillPathAgainstExtensionDir(ext.Directory, skill.File)
	if !sandbox.IsPathWithinDirectory(absolutePath, ext.Directory) {
		log.Printf("[Extensions] Skill file path traversal attempt: %s in %s", skill.File, ext.Manifest.Name)
		return nil
	}

	if _, err := os.Stat(absolutePath); err != nil {
		log.Printf("[Extensions] Skill file not found: %s (extension: %s)", absolutePath, ext.Manifest.Name)
		return nil
	}

	description := "Skill from extension: " + ext.Manifest.Name
	if skill.Description != nil {
		description = *skill.Description
	}

	return &extensions.ResolvedSkill{
		Name:        skill.Name,
		Description: description,
		Location:    absolutePath,
	}
}

func resolveSkillPathAgainstExtensionDir(extensionDir string, relativePath string) string {
	resolvedPath := relativePath
	if !filepath.IsAbs(relativePath) {
		resolvedPath = filepath.Join(extensionDir, relativePath)
	}

	if absPath, err := filepath.Abs(resolvedPath); err == nil {
		return absPath
	}

	return resolvedPath
}
