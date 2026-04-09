/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import (
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	processutils "ditto-golang/src/process/utils"
)

var (
	acpSkillManagerFrontmatterPattern = regexp.MustCompile(`(?s)^---\s*\n(.*?)\n---`)
	acpSkillManagerNamePattern        = regexp.MustCompile(`(?m)^name:\s*['"]?([^'"\n]+)['"]?\s*$`)
	acpSkillManagerDescriptionPattern = regexp.MustCompile(`(?m)^description:\s*['"]?(.+?)['"]?\s*$`)
	acpSkillManagerBodyPattern        = regexp.MustCompile(`(?s)^---\s*\n.*?\n---\s*\n?`)
	acpSkillManagerLoadPattern        = regexp.MustCompile(`(?i)\[LOAD_SKILL:\s*([^\]]+)\]`)

	acpSkillManagerInstance    *AcpSkillManager
	acpSkillManagerInstanceKey *string
)

// SkillDefinition mirrors src/process/task/AcpSkillManager.ts SkillDefinition.
type SkillDefinition struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Location    string  `json:"location"`
	Body        *string `json:"body,omitempty"`
}

// SkillIndex mirrors src/process/task/AcpSkillManager.ts SkillIndex.
type SkillIndex struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// AcpSkillManager mirrors src/process/task/AcpSkillManager.ts AcpSkillManager.
type AcpSkillManager struct {
	skills          map[string]*SkillDefinition
	autoSkills      map[string]*SkillDefinition
	extensionSkills map[string]*SkillDefinition
	skillsOrder     []string
	autoSkillsOrder []string
	extensionOrder  []string
	skillsDir       string
	autoSkillsDir   string
	initialized     bool
	autoInitialized bool
	extensionInited bool
}

// NewAcpSkillManager creates a new skill manager with optional skills directory override.
func NewAcpSkillManager(skillsDir *string) *AcpSkillManager {
	resolvedSkillsDir := processutils.GetSkillsDir()
	if skillsDir != nil && *skillsDir != "" {
		resolvedSkillsDir = *skillsDir
	}

	return &AcpSkillManager{
		skills:          make(map[string]*SkillDefinition),
		autoSkills:      make(map[string]*SkillDefinition),
		extensionSkills: make(map[string]*SkillDefinition),
		skillsOrder:     make([]string, 0),
		autoSkillsOrder: make([]string, 0),
		extensionOrder:  make([]string, 0),
		skillsDir:       resolvedSkillsDir,
		autoSkillsDir:   processutils.GetAutoSkillsDir(),
	}
}

// GetAcpSkillManagerInstance mirrors AcpSkillManager.getInstance().
func GetAcpSkillManagerInstance(enabledSkills []string) *AcpSkillManager {
	cacheKey := buildAcpSkillManagerCacheKey(enabledSkills)

	if acpSkillManagerInstance != nil && acpSkillManagerInstanceKey != nil && *acpSkillManagerInstanceKey == cacheKey {
		return acpSkillManagerInstance
	}

	acpSkillManagerInstance = NewAcpSkillManager(nil)
	acpSkillManagerInstanceKey = stringPointer(cacheKey)

	return acpSkillManagerInstance
}

// ResetAcpSkillManagerInstance mirrors AcpSkillManager.resetInstance().
func ResetAcpSkillManagerInstance() {
	acpSkillManagerInstance = nil
	acpSkillManagerInstanceKey = nil
}

// DiscoverAutoSkills discovers builtin auto-injected skills without loading their bodies.
func (manager *AcpSkillManager) DiscoverAutoSkills() {
	if manager.autoInitialized {
		return
	}

	builtinDir := manager.autoSkillsDir
	if !fileExists(builtinDir) {
		log.Printf("[AcpSkillManager] Builtin skills directory not found: %s", builtinDir)
		manager.autoInitialized = true
		return
	}

	entries, err := os.ReadDir(builtinDir)
	if err != nil {
		log.Printf("[AcpSkillManager] Failed to discover builtin skills: %v", err)
		manager.autoInitialized = true
		return
	}

	for _, entry := range entries {
		if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
			continue
		}

		skillName := entry.Name()
		skillFile := filepath.Join(builtinDir, skillName, "SKILL.md")
		if !fileExists(skillFile) {
			continue
		}

		content, readErr := os.ReadFile(skillFile)
		if readErr != nil {
			log.Printf("[AcpSkillManager] Failed to load builtin skill %s: %v", skillName, readErr)
			continue
		}

		name, description := parseFrontmatter(string(content))
		skillDef := &SkillDefinition{
			Name:        stringOrDefault(name, skillName),
			Description: stringOrDefault(description, "Builtin Skill: "+skillName),
			Location:    skillFile,
		}

		manager.autoSkills[skillName] = skillDef
		manager.autoSkillsOrder = append(manager.autoSkillsOrder, skillName)
	}

	log.Printf("[AcpSkillManager] Discovered %d builtin skills", len(manager.autoSkills))
	manager.autoInitialized = true
}

// DiscoverSkills discovers enabled optional skills after loading builtin skills first.
func (manager *AcpSkillManager) DiscoverSkills(enabledSkills []string) {
	manager.DiscoverAutoSkills()
	manager.discoverExtensionSkills(enabledSkills)

	if manager.initialized {
		return
	}

	if len(enabledSkills) == 0 {
		manager.initialized = true
		return
	}

	dirsToScan := []string{
		processutils.GetBuiltinSkillsCopyDir(),
		manager.skillsDir,
	}

	for _, dir := range dirsToScan {
		if !fileExists(dir) {
			continue
		}

		entries, err := os.ReadDir(dir)
		if err != nil {
			log.Printf("[AcpSkillManager] Failed to discover skills in %s: %v", dir, err)
			continue
		}

		for _, entry := range entries {
			if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
				continue
			}

			skillName := entry.Name()
			if skillName == "_builtin" {
				continue
			}

			if !containsString(enabledSkills, skillName) {
				continue
			}

			if _, exists := manager.skills[skillName]; exists {
				continue
			}

			skillFile := filepath.Join(dir, skillName, "SKILL.md")
			if !fileExists(skillFile) {
				continue
			}

			content, readErr := os.ReadFile(skillFile)
			if readErr != nil {
				log.Printf("[AcpSkillManager] Failed to load skill %s: %v", skillName, readErr)
				continue
			}

			name, description := parseFrontmatter(string(content))
			manager.skills[skillName] = &SkillDefinition{
				Name:        stringOrDefault(name, skillName),
				Description: stringOrDefault(description, "Skill: "+skillName),
				Location:    skillFile,
			}
			manager.skillsOrder = append(manager.skillsOrder, skillName)
		}
	}

	log.Printf("[AcpSkillManager] Discovered %d optional skills", len(manager.skills))
	manager.initialized = true
}

// GetSkillsIndex returns lightweight indexes for optional, builtin, and extension skills.
func (manager *AcpSkillManager) GetSkillsIndex() []SkillIndex {
	allSkills := make([]SkillIndex, 0, len(manager.skills)+len(manager.autoSkills)+len(manager.extensionSkills))

	for _, skillKey := range manager.skillsOrder {
		skill, exists := manager.skills[skillKey]
		if !exists || skill == nil {
			continue
		}

		allSkills = append(allSkills, SkillIndex{
			Name:        skill.Name,
			Description: skill.Description,
		})
	}

	for _, skillKey := range manager.autoSkillsOrder {
		skill, exists := manager.autoSkills[skillKey]
		if !exists || skill == nil {
			continue
		}

		allSkills = append(allSkills, SkillIndex{
			Name:        skill.Name,
			Description: skill.Description,
		})
	}

	for _, skillKey := range manager.extensionOrder {
		skill, exists := manager.extensionSkills[skillKey]
		if !exists || skill == nil {
			continue
		}

		allSkills = append(allSkills, SkillIndex{
			Name:        skill.Name,
			Description: skill.Description,
		})
	}

	return allSkills
}

// GetBuiltinSkillsIndex returns lightweight indexes for builtin skills only.
func (manager *AcpSkillManager) GetBuiltinSkillsIndex() []SkillIndex {
	results := make([]SkillIndex, 0, len(manager.autoSkills))

	for _, skillKey := range manager.autoSkillsOrder {
		skill, exists := manager.autoSkills[skillKey]
		if !exists || skill == nil {
			continue
		}

		results = append(results, SkillIndex{
			Name:        skill.Name,
			Description: skill.Description,
		})
	}

	return results
}

// HasAnySkills reports whether any builtin, optional, or extension skills are available.
func (manager *AcpSkillManager) HasAnySkills() bool {
	return len(manager.autoSkills) > 0 || len(manager.skills) > 0 || len(manager.extensionSkills) > 0
}

// GetSkill loads and returns a single skill by name.
func (manager *AcpSkillManager) GetSkill(name string) *SkillDefinition {
	skill, exists := manager.skills[name]
	if !exists {
		skill, exists = manager.autoSkills[name]
	}
	if !exists {
		skill, exists = manager.extensionSkills[name]
	}
	if !exists || skill == nil {
		return nil
	}

	if skill.Body == nil {
		content, err := os.ReadFile(skill.Location)
		if err != nil {
			log.Printf("[AcpSkillManager] Failed to load skill body for %s: %v", name, err)
			skill.Body = stringPointer("")
		} else {
			skill.Body = stringPointer(extractBody(string(content)))
		}
	}

	return skill
}

// GetSkills loads and returns multiple skills by name.
func (manager *AcpSkillManager) GetSkills(names []string) []SkillDefinition {
	results := make([]SkillDefinition, 0)

	for _, name := range names {
		skill := manager.GetSkill(name)
		if skill != nil {
			results = append(results, *skill)
		}
	}

	return results
}

// HasSkill reports whether the named skill exists in any discovered source.
func (manager *AcpSkillManager) HasSkill(name string) bool {
	_, hasAuto := manager.autoSkills[name]
	_, hasOptional := manager.skills[name]
	_, hasExtension := manager.extensionSkills[name]

	return hasAuto || hasOptional || hasExtension
}

// ClearCache clears cached skill bodies without re-scanning indexes.
func (manager *AcpSkillManager) ClearCache() {
	for _, skill := range manager.autoSkills {
		if skill != nil {
			skill.Body = nil
		}
	}

	for _, skill := range manager.skills {
		if skill != nil {
			skill.Body = nil
		}
	}

	for _, skill := range manager.extensionSkills {
		if skill != nil {
			skill.Body = nil
		}
	}
}

// BuildSkillsIndexText builds the first-message skills index prompt.
func BuildSkillsIndexText(skills []SkillIndex) string {
	if len(skills) == 0 {
		return ""
	}

	lines := make([]string, 0, len(skills))
	for _, skill := range skills {
		lines = append(lines, "- "+skill.Name+": "+skill.Description)
	}

	return "[Available Skills]\n" +
		"The following skills are available. When you need detailed instructions for a specific skill,\n" +
		"you can request it by outputting: [LOAD_SKILL: skill-name]\n\n" +
		strings.Join(lines, "\n")
}

// DetectSkillLoadRequest extracts requested skill names from [LOAD_SKILL: ...] markers.
func DetectSkillLoadRequest(content string) []string {
	matches := acpSkillManagerLoadPattern.FindAllStringSubmatch(content, -1)
	requested := make([]string, 0, len(matches))

	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		requested = append(requested, strings.TrimSpace(match[1]))
	}

	return requested
}

// BuildSkillContentText builds injected skill content text.
func BuildSkillContentText(skills []SkillDefinition) string {
	if len(skills) == 0 {
		return ""
	}

	parts := make([]string, 0, len(skills))
	for _, skill := range skills {
		body := ""
		if skill.Body != nil {
			body = *skill.Body
		}

		parts = append(parts, "[Skill: "+skill.Name+"]\n"+body)
	}

	return strings.Join(parts, "\n\n")
}

func (manager *AcpSkillManager) discoverExtensionSkills(enabledSkills []string) {
	if manager.extensionInited {
		return
	}

	_ = enabledSkills

	// TODO(refactor-go): Load extension-contributed skills through the Go mirror
	// of src/process/extensions/ExtensionRegistry.ts once that package exists.
	// The TypeScript source uses:
	//   const registry = ExtensionRegistry.getInstance();
	//   const extSkills = registry.getSkills();
	manager.extensionInited = true
}

func parseFrontmatter(content string) (*string, *string) {
	matches := acpSkillManagerFrontmatterPattern.FindStringSubmatch(content)
	if len(matches) < 2 {
		return nil, nil
	}

	frontmatter := matches[1]

	var name *string
	if nameMatch := acpSkillManagerNamePattern.FindStringSubmatch(frontmatter); len(nameMatch) >= 2 {
		name = stringPointer(strings.TrimSpace(nameMatch[1]))
	}

	var description *string
	if descriptionMatch := acpSkillManagerDescriptionPattern.FindStringSubmatch(frontmatter); len(descriptionMatch) >= 2 {
		description = stringPointer(strings.TrimSpace(descriptionMatch[1]))
	}

	return name, description
}

func extractBody(content string) string {
	return strings.TrimSpace(acpSkillManagerBodyPattern.ReplaceAllString(content, ""))
}

func buildAcpSkillManagerCacheKey(enabledSkills []string) string {
	if len(enabledSkills) == 0 {
		return "all"
	}

	sortedSkills := append([]string(nil), enabledSkills...)
	sort.Strings(sortedSkills)
	cacheKey := strings.Join(sortedSkills, ",")
	if cacheKey == "" {
		return "all"
	}

	return cacheKey
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}

	return false
}

func fileExists(target string) bool {
	_, err := os.Stat(target)
	return err == nil
}

func stringOrDefault(value *string, fallback string) string {
	if value == nil || *value == "" {
		return fallback
	}

	return *value
}

func stringPointer(value string) *string {
	copied := value
	return &copied
}
