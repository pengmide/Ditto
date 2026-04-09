/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import (
	"regexp"
	"strings"
)

const (
	cronCommandKindCreate = "create"
	cronCommandKindList   = "list"
	cronCommandKindDelete = "delete"
)

var (
	cronCodeBlockPattern            = regexp.MustCompile("(?s)```.*?```")
	cronCreateBlockPattern          = regexp.MustCompile(`(?is)\[CRON_CREATE\]\s*\n?(.*?)\[/CRON_CREATE\]`)
	cronCreateOpenPattern           = regexp.MustCompile(`(?i)\[CRON_CREATE\]\s*\n?`)
	cronCreateClosePattern          = regexp.MustCompile(`(?i)\[/CRON_CREATE\]`)
	cronCreateFallbackStopPattern   = regexp.MustCompile(`(?i)\[CRON_(?:LIST|DELETE)`)
	cronListPattern                 = regexp.MustCompile(`(?i)\[CRON_LIST\]`)
	cronDeletePattern               = regexp.MustCompile(`(?i)\[CRON_DELETE:\s*([^\]]+)\]`)
	cronNamePattern                 = regexp.MustCompile(`(?i)name:\s*(.+)`)
	cronSchedulePattern             = regexp.MustCompile(`(?im)^schedule:\s*(.+)`)
	cronScheduleDescriptionPattern  = regexp.MustCompile(`(?i)schedule_description:\s*(.+)`)
	cronMessagePattern              = regexp.MustCompile(`(?i)message:\s*`)
	cronNextFieldPattern            = regexp.MustCompile(`(?i)\n(?:name|schedule|schedule_description):`)
	cronCommandPresencePattern      = regexp.MustCompile(`(?i)\[CRON_(?:CREATE|LIST|DELETE)`)
	stripCronCreatePattern          = regexp.MustCompile(`(?is)\[CRON_CREATE\][\s\S]*?\[/CRON_CREATE\]`)
	stripCronListPattern            = regexp.MustCompile(`(?i)\[CRON_LIST\]`)
	stripCronDeletePattern          = regexp.MustCompile(`(?i)\[CRON_DELETE:[^\]]+\]`)
	stripCronCollapseNewlinePattern = regexp.MustCompile(`\n{3,}`)
)

var cronDeletePlaceholders = map[string]struct{}{
	"任务id":    {},
	"task-id": {},
	"taskid":  {},
	"job-id":  {},
	"jobid":   {},
	"xxx":     {},
	"id":      {},
}

// CronCommand represents a detected cron command from agent content.
type CronCommand struct {
	Kind                string `json:"kind"`
	Name                string `json:"name,omitempty"`
	Schedule            string `json:"schedule,omitempty"`
	ScheduleDescription string `json:"scheduleDescription,omitempty"`
	Message             string `json:"message,omitempty"`
	JobID               string `json:"jobId,omitempty"`
}

// stripCodeBlocks removes fenced markdown code blocks before command detection.
func stripCodeBlocks(content string) string {
	return cronCodeBlockPattern.ReplaceAllString(content, "")
}

// DetectCronCommands scans message content and returns all detected cron commands.
func DetectCronCommands(content string) []CronCommand {
	if content == "" {
		return []CronCommand{}
	}

	cleanContent := stripCodeBlocks(content)
	commands := make([]CronCommand, 0)

	createMatches := cronCreateBlockPattern.FindAllStringSubmatch(cleanContent, -1)
	for _, match := range createMatches {
		if len(match) < 2 {
			continue
		}

		parsed := parseCronCreateBody(match[1])
		if parsed != nil {
			commands = append(commands, *parsed)
		}
	}

	if len(commands) == 0 && cronCreateOpenPattern.MatchString(cleanContent) && !cronCreateClosePattern.MatchString(cleanContent) {
		openLoc := cronCreateOpenPattern.FindStringIndex(cleanContent)
		if openLoc != nil {
			body := cleanContent[openLoc[1]:]
			stopLoc := cronCreateFallbackStopPattern.FindStringIndex(body)
			if stopLoc != nil {
				body = body[:stopLoc[0]]
			}

			parsed := parseCronCreateBody(body)
			if parsed != nil {
				commands = append(commands, *parsed)
			}
		}
	}

	if cronListPattern.MatchString(cleanContent) {
		commands = append(commands, CronCommand{Kind: cronCommandKindList})
	}

	deleteMatches := cronDeletePattern.FindAllStringSubmatch(cleanContent, -1)
	for _, match := range deleteMatches {
		if len(match) < 2 {
			continue
		}

		jobID := strings.TrimSpace(match[1])
		if jobID == "" {
			continue
		}

		if _, isPlaceholder := cronDeletePlaceholders[strings.ToLower(jobID)]; isPlaceholder {
			continue
		}

		commands = append(commands, CronCommand{
			Kind:  cronCommandKindDelete,
			JobID: jobID,
		})
	}

	return commands
}

func parseCronCreateBody(body string) *CronCommand {
	if body == "" {
		return nil
	}

	nameMatch := cronNamePattern.FindStringSubmatch(body)
	scheduleMatch := cronSchedulePattern.FindStringSubmatch(body)
	scheduleDescriptionMatch := cronScheduleDescriptionPattern.FindStringSubmatch(body)

	name := ""
	if len(nameMatch) >= 2 {
		name = strings.TrimSpace(nameMatch[1])
	}

	schedule := ""
	if len(scheduleMatch) >= 2 {
		schedule = strings.TrimSpace(scheduleMatch[1])
	}

	scheduleDescription := ""
	if len(scheduleDescriptionMatch) >= 2 {
		scheduleDescription = strings.TrimSpace(scheduleDescriptionMatch[1])
	}

	message := ""
	messageLoc := cronMessagePattern.FindStringIndex(body)
	if messageLoc != nil {
		messageBody := body[messageLoc[1]:]
		nextFieldLoc := cronNextFieldPattern.FindStringIndex(messageBody)
		if nextFieldLoc != nil {
			messageBody = messageBody[:nextFieldLoc[0]]
		}

		message = strings.TrimSpace(messageBody)
		if message != "" {
			message = strings.TrimSpace(cronCreateClosePattern.ReplaceAllString(message, ""))
		}
	}

	if name == "" || schedule == "" || scheduleDescription == "" || message == "" {
		return nil
	}

	return &CronCommand{
		Kind:                cronCommandKindCreate,
		Name:                name,
		Schedule:            schedule,
		ScheduleDescription: scheduleDescription,
		Message:             message,
	}
}

// HasCronCommands reports whether the content contains any cron command markers.
func HasCronCommands(content string) bool {
	if content == "" {
		return false
	}

	return cronCommandPresencePattern.MatchString(content)
}

// StripCronCommands removes cron commands from content for display.
func StripCronCommands(content string) string {
	if content == "" {
		return content
	}

	stripped := stripCronCreatePattern.ReplaceAllString(content, "")
	stripped = stripCronListPattern.ReplaceAllString(stripped, "")
	stripped = stripCronDeletePattern.ReplaceAllString(stripped, "")
	stripped = stripCronCollapseNewlinePattern.ReplaceAllString(stripped, "\n\n")

	return strings.TrimSpace(stripped)
}
