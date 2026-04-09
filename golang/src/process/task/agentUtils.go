/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import (
	"fmt"
	"strings"

	processutils "ditto-golang/src/process/utils"
)

// FirstMessageConfig mirrors src/process/task/agentUtils.ts FirstMessageConfig.
type FirstMessageConfig struct {
	PresetContext *string  `json:"presetContext,omitempty"`
	EnabledSkills []string `json:"enabledSkills,omitempty"`
}

// BuildSystemInstructions mirrors src/process/task/agentUtils.ts buildSystemInstructions().
func BuildSystemInstructions(config FirstMessageConfig) *string {
	instructions := make([]string, 0)

	if config.PresetContext != nil && *config.PresetContext != "" {
		instructions = append(instructions, *config.PresetContext)
	}

	if len(config.EnabledSkills) > 0 {
		skillsContent := processutils.LoadSkillsContent(config.EnabledSkills)
		if skillsContent != "" {
			instructions = append(instructions, skillsContent)
		}
	}

	if len(instructions) == 0 {
		return nil
	}

	return stringPointer(strings.Join(instructions, "\n\n"))
}

// PrepareFirstMessage mirrors src/process/task/agentUtils.ts prepareFirstMessage().
func PrepareFirstMessage(content string, config FirstMessageConfig) string {
	systemInstructions := BuildSystemInstructions(config)
	if systemInstructions == nil {
		return content
	}

	return fmt.Sprintf(
		"[Assistant Rules - You MUST follow these instructions]\n%s\n\n[User Request]\n%s",
		*systemInstructions,
		content,
	)
}

// PrepareFirstMessageWithSkillsIndex mirrors
// src/process/task/agentUtils.ts prepareFirstMessageWithSkillsIndex().
func PrepareFirstMessageWithSkillsIndex(content string, config FirstMessageConfig) string {
	instructions := make([]string, 0)

	if config.PresetContext != nil && *config.PresetContext != "" {
		instructions = append(instructions, *config.PresetContext)
	}

	skillManager := GetAcpSkillManagerInstance(config.EnabledSkills)
	skillManager.DiscoverSkills(config.EnabledSkills)

	if skillManager.HasAnySkills() {
		skillsIndex := skillManager.GetSkillsIndex()
		if len(skillsIndex) > 0 {
			skillsDir := processutils.GetSkillsDir()
			builtinSkillsCopyDir := processutils.GetBuiltinSkillsCopyDir()
			builtinSkillsDir := builtinSkillsCopyDir + "/_builtin"
			indexText := BuildSkillsIndexText(skillsIndex)

			skillsInstruction := fmt.Sprintf(
				"%s\n\n[Skills Location]\n"+
					"Skills are stored in three locations:\n"+
					"- Builtin skills (auto-enabled): %s/{skill-name}/SKILL.md\n"+
					"- Bundled skills: %s/{skill-name}/SKILL.md\n"+
					"- User custom skills: %s/{skill-name}/SKILL.md\n\n"+
					"Each skill has a SKILL.md file containing detailed instructions.\n"+
					"To use a skill, read its SKILL.md file when needed.\n\n"+
					"For example:\n"+
					"- Builtin \"cron\" skill: %s/cron/SKILL.md\n"+
					"- Bundled \"pptx\" skill: %s/pptx/SKILL.md",
				indexText,
				builtinSkillsDir,
				builtinSkillsCopyDir,
				skillsDir,
				builtinSkillsDir,
				builtinSkillsCopyDir,
			)

			instructions = append(instructions, skillsInstruction)
		}
	}

	if len(instructions) == 0 {
		return content
	}

	systemInstructions := strings.Join(instructions, "\n\n")
	return fmt.Sprintf(
		"[Assistant Rules - You MUST follow these instructions]\n%s\n\n[User Request]\n%s",
		systemInstructions,
		content,
	)
}

// BuildSystemInstructionsWithSkillsIndex mirrors
// src/process/task/agentUtils.ts buildSystemInstructionsWithSkillsIndex().
func BuildSystemInstructionsWithSkillsIndex(config FirstMessageConfig) *string {
	instructions := make([]string, 0)

	if config.PresetContext != nil && *config.PresetContext != "" {
		instructions = append(instructions, *config.PresetContext)
	}

	skillManager := GetAcpSkillManagerInstance(config.EnabledSkills)
	skillManager.DiscoverSkills(config.EnabledSkills)

	if skillManager.HasAnySkills() {
		skillsIndex := skillManager.GetSkillsIndex()
		if len(skillsIndex) > 0 {
			indexText := BuildSkillsIndexText(skillsIndex)
			instructions = append(instructions, indexText)
		}
	}

	if len(instructions) == 0 {
		return nil
	}

	return stringPointer(strings.Join(instructions, "\n\n"))
}
