/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package cron

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	processUtils "ditto-golang/src/process/utils"
)

var (
	cronSkillDescriptionSanitizer = regexp.MustCompile(`[\r\n]+`)
	cronSkillParsePattern         = regexp.MustCompile(`(?s)^---\n(.*?)\n---\n+(.*)$`)
	cronSkillValidatePattern      = regexp.MustCompile(`(?s)^---\s*\n(.*?)\n---\s*\n+(.*)$`)
	cronSkillParseNamePattern     = regexp.MustCompile(`(?m)^name: (.+)$`)
	cronSkillParseDescPattern     = regexp.MustCompile(`(?m)^description: (.+)$`)
	cronSkillValidateNamePattern  = regexp.MustCompile(`(?m)^name:\s*(.+)$`)
	cronSkillValidateDescPattern  = regexp.MustCompile(`(?m)^description:\s*(.+)$`)

	cronSkillPlaceholderPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)^skill-name$`),
		regexp.MustCompile(`(?i)^one-line description`),
		regexp.MustCompile(`(?i)^your[- ]skill[- ]name`),
		regexp.MustCompile(`(?i)^description of`),
	}

	cronSkillPlaceholderBodyPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)^\(Full SKILL\.md body`),
		regexp.MustCompile(`(?i)^Full SKILL\.md body`),
		regexp.MustCompile(`(?i)^\(clear instructions for executing this task`),
		regexp.MustCompile(`(?i)^<Full instructions: output format, tone, sources to check`),
	}
)

// CronSkillContent mirrors parseCronSkillContent() return data.
type CronSkillContent struct {
	Name        string
	Description string
	Prompt      string
}

// ValidatedSkillContent mirrors validateSkillContent() return data.
type ValidatedSkillContent struct {
	Name        string
	Description string
	Body        string
}

// GetCronSkillDir returns the per-job cron skill directory path.
func GetCronSkillDir(jobID string) string {
	return filepath.Join(processUtils.GetCronSkillsDir(), jobID)
}

// BuildCronSkillContent builds the generated SKILL.md contents for a cron job.
func BuildCronSkillContent(
	name string,
	description string,
	prompt string,
	scheduleDescription *string,
) string {
	sanitizedDesc := strings.TrimSpace(
		cronSkillDescriptionSanitizer.ReplaceAllString(description, " "),
	)

	lines := []string{
		"---",
		fmt.Sprintf("name: %s", name),
		fmt.Sprintf("description: %s", sanitizedDesc),
		"---",
		"",
		fmt.Sprintf("This is a scheduled task: **%s**", name),
	}

	if scheduleDescription != nil && *scheduleDescription != "" {
		lines = append(lines, fmt.Sprintf("Schedule: %s", *scheduleDescription))
	}

	lines = append(
		lines,
		"",
		"## Instructions",
		"",
		"You are executing a scheduled task. Follow the instructions below directly.",
		"Do NOT ask clarifying questions — just execute the task and produce the result.",
		"",
		prompt,
	)

	return strings.Join(lines, "\n")
}

// ParseCronSkillContent extracts the frontmatter and user prompt from SKILL.md.
func ParseCronSkillContent(content string) *CronSkillContent {
	match := cronSkillParsePattern.FindStringSubmatch(content)
	if len(match) != 3 {
		return nil
	}

	frontmatter := match[1]
	body := match[2]

	nameMatch := cronSkillParseNamePattern.FindStringSubmatch(frontmatter)
	descMatch := cronSkillParseDescPattern.FindStringSubmatch(frontmatter)
	if len(nameMatch) < 2 || len(descMatch) < 2 {
		return nil
	}

	if nameMatch[1] == "" || descMatch[1] == "" {
		return nil
	}

	instructionsIdx := strings.Index(body, "## Instructions")
	if instructionsIdx != -1 {
		afterHeading := body[instructionsIdx:]
		promptLines := strings.Split(afterHeading, "\n")
		startIdx := 0

		for i := 1; i < len(promptLines); i++ {
			line := strings.TrimSpace(promptLines[i])
			if line == "" {
				continue
			}
			if strings.HasPrefix(line, "You are executing") || strings.HasPrefix(line, "Do NOT ask") {
				continue
			}

			startIdx = i
			break
		}

		body = strings.Join(promptLines[startIdx:], "\n")
	}

	return &CronSkillContent{
		Name:        strings.TrimSpace(nameMatch[1]),
		Description: strings.TrimSpace(descMatch[1]),
		Prompt:      strings.TrimRightFunc(body, unicode.IsSpace),
	}
}

// WriteCronSkillFile writes a generated SKILL.md file for a cron job.
func WriteCronSkillFile(
	jobID string,
	name string,
	description string,
	prompt string,
	scheduleDescription *string,
) (string, error) {
	dir := filepath.Join(processUtils.GetCronSkillsDir(), jobID)
	filePath := filepath.Join(dir, "SKILL.md")

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	content := BuildCronSkillContent(name, description, prompt, scheduleDescription)
	if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
		return "", err
	}

	return filePath, nil
}

// ValidateSkillContent validates raw SKILL.md content before it is persisted.
func ValidateSkillContent(content string) *ValidatedSkillContent {
	if content == "" {
		return nil
	}

	match := cronSkillValidatePattern.FindStringSubmatch(content)
	if len(match) != 3 {
		return nil
	}

	frontmatter := match[1]
	body := strings.TrimSpace(match[2])

	nameMatch := cronSkillValidateNamePattern.FindStringSubmatch(frontmatter)
	descMatch := cronSkillValidateDescPattern.FindStringSubmatch(frontmatter)
	if len(nameMatch) < 2 || len(descMatch) < 2 {
		return nil
	}

	name := strings.TrimSpace(nameMatch[1])
	description := strings.TrimSpace(descMatch[1])
	if name == "" || description == "" || body == "" {
		return nil
	}

	if isPlaceholder(name, cronSkillPlaceholderPatterns) {
		return nil
	}
	if isPlaceholder(description, cronSkillPlaceholderPatterns) {
		return nil
	}
	if isPlaceholder(body, cronSkillPlaceholderBodyPatterns) {
		return nil
	}

	return &ValidatedSkillContent{
		Name:        name,
		Description: description,
		Body:        body,
	}
}

// WriteRawCronSkillFile writes validated raw SKILL.md content for a cron job.
func WriteRawCronSkillFile(jobID string, rawContent string) (string, error) {
	validated := ValidateSkillContent(rawContent)
	if validated == nil {
		return "", fmt.Errorf(
			"Invalid SKILL.md content: must have YAML frontmatter with name/description and a non-empty body",
		)
	}

	dir := filepath.Join(processUtils.GetCronSkillsDir(), jobID)
	filePath := filepath.Join(dir, "SKILL.md")

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filePath, []byte(rawContent), 0o644); err != nil {
		return "", err
	}

	return filePath, nil
}

// ReadCronSkillContent returns the raw SKILL.md content for a cron job.
func ReadCronSkillContent(jobID string) (*string, error) {
	filePath := filepath.Join(processUtils.GetCronSkillsDir(), jobID, "SKILL.md")
	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, nil
	}

	return cronSkillStringPointer(string(content)), nil
}

// HasCronSkillFile reports whether a per-task SKILL.md exists for the job.
func HasCronSkillFile(jobID string) (bool, error) {
	filePath := filepath.Join(processUtils.GetCronSkillsDir(), jobID, "SKILL.md")
	if _, err := os.Stat(filePath); err != nil {
		return false, nil
	}

	return true, nil
}

// DeleteCronSkillFile removes the cron job's skill directory.
func DeleteCronSkillFile(jobID string) error {
	dir := filepath.Join(processUtils.GetCronSkillsDir(), jobID)
	return os.RemoveAll(dir)
}

func isPlaceholder(value string, patterns []*regexp.Regexp) bool {
	trimmed := strings.TrimSpace(value)
	for _, pattern := range patterns {
		if pattern.MatchString(trimmed) {
			return true
		}
	}

	return false
}

func cronSkillStringPointer(value string) *string {
	return &value
}
