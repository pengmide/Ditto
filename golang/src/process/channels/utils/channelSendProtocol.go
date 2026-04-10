/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package channelutils

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	channels "ditto-golang/src/process/channels"
)

var (
	channelSendBlockRe        = regexp.MustCompile(`\[AIONUI_CHANNEL_SEND\]\s*([\s\S]*?)\s*\[/AIONUI_CHANNEL_SEND\]`)
	channelSendMultiNewlineRe = regexp.MustCompile(`\n{3,}`)
)

const channelSendMaxMediaBytes int64 = 200 * 1024 * 1024

// RawChannelMediaAction mirrors the raw media action shape parsed from protocol blocks.
type RawChannelMediaAction struct {
	Type     channels.ChannelMediaActionType `json:"type"`
	Path     string                          `json:"path"`
	FileName *string                         `json:"fileName,omitempty"`
	Caption  *string                         `json:"caption,omitempty"`
}

// ExtractChannelSendProtocolResult mirrors the TS extraction result.
type ExtractChannelSendProtocolResult struct {
	VisibleText string                  `json:"visibleText"`
	Actions     []RawChannelMediaAction `json:"actions"`
}

// ResolveChannelSendProtocolResult mirrors the TS resolution result.
type ResolveChannelSendProtocolResult struct {
	VisibleText  string                        `json:"visibleText"`
	MediaActions []channels.ChannelMediaAction `json:"mediaActions"`
}

func normalizeVisibleText(content string) string {
	return strings.TrimSpace(channelSendMultiNewlineRe.ReplaceAllString(content, "\n\n"))
}

func parseRawChannelMediaAction(jsonText string) *RawChannelMediaAction {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(jsonText), &parsed); err != nil {
		return nil
	}

	typeValue, typeOK := parsed["type"].(string)
	pathValue, pathOK := parsed["path"].(string)
	pathValue = strings.TrimSpace(pathValue)
	if !typeOK || !pathOK || pathValue == "" {
		return nil
	}

	var actionType channels.ChannelMediaActionType
	switch typeValue {
	case string(channels.ChannelMediaActionTypeImage):
		actionType = channels.ChannelMediaActionTypeImage
	case string(channels.ChannelMediaActionTypeFile):
		actionType = channels.ChannelMediaActionTypeFile
	default:
		return nil
	}

	action := &RawChannelMediaAction{
		Type: actionType,
		Path: pathValue,
	}

	if fileName, ok := parsed["fileName"].(string); ok {
		fileName = strings.TrimSpace(fileName)
		if fileName != "" {
			action.FileName = channelSendProtocolStringPtr(fileName)
		}
	}

	if caption, ok := parsed["caption"].(string); ok {
		caption = strings.TrimSpace(caption)
		if caption != "" {
			action.Caption = channelSendProtocolStringPtr(caption)
		}
	}

	return action
}

func isPathInsideWorkspace(candidatePath string, workspace string) bool {
	relative, err := filepath.Rel(workspace, candidatePath)
	if err != nil {
		return false
	}

	return relative != "" &&
		relative != "." &&
		!strings.HasPrefix(relative, "..") &&
		!filepath.IsAbs(relative)
}

// ExtractChannelSendProtocol extracts visible text and raw media actions from channel send blocks.
func ExtractChannelSendProtocol(content string) ExtractChannelSendProtocolResult {
	actions := make([]RawChannelMediaAction, 0)

	visibleText := normalizeVisibleText(channelSendBlockRe.ReplaceAllStringFunc(content, func(fullMatch string) string {
		submatches := channelSendBlockRe.FindStringSubmatch(fullMatch)
		if len(submatches) < 2 {
			return fullMatch
		}

		parsed := parseRawChannelMediaAction(submatches[1])
		if parsed == nil {
			return fullMatch
		}

		actions = append(actions, *parsed)
		return ""
	}))

	return ExtractChannelSendProtocolResult{
		VisibleText: visibleText,
		Actions:     actions,
	}
}

// ResolveChannelSendProtocol resolves extracted media actions against a caller-provided workspace.
//
// The TypeScript source resolves the workspace from conversation ID internally.
// The Go mirror intentionally accepts the workspace directly to keep this
// utility package free of database/runtime dependencies.
func ResolveChannelSendProtocol(content string, workspace string) (ResolveChannelSendProtocolResult, error) {
	extracted := ExtractChannelSendProtocol(content)
	result := ResolveChannelSendProtocolResult{
		VisibleText:  extracted.VisibleText,
		MediaActions: []channels.ChannelMediaAction{},
	}

	if len(extracted.Actions) == 0 {
		return result, nil
	}

	if workspace == "" {
		return result, nil
	}

	if _, err := os.Stat(workspace); err != nil {
		return result, nil
	}

	workspaceRoot, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return result, nil
	}

	mediaActions := make([]channels.ChannelMediaAction, 0, len(extracted.Actions))
	for _, action := range extracted.Actions {
		var resolvedPath string
		if filepath.IsAbs(action.Path) {
			resolvedPath, err = filepath.Abs(action.Path)
		} else {
			resolvedPath = filepath.Clean(filepath.Join(workspaceRoot, action.Path))
		}
		if err != nil || resolvedPath == "" {
			continue
		}

		pathInfo, err := os.Lstat(resolvedPath)
		if err != nil {
			continue
		}

		canonicalPath, err := filepath.EvalSymlinks(resolvedPath)
		if err != nil {
			continue
		}

		if !isPathInsideWorkspace(canonicalPath, workspaceRoot) {
			continue
		}

		stats := pathInfo
		if pathInfo.Mode()&os.ModeSymlink != 0 {
			stats, err = os.Stat(canonicalPath)
			if err != nil {
				continue
			}
		}

		if !stats.Mode().IsRegular() || stats.Size() > channelSendMaxMediaBytes {
			continue
		}

		mediaAction := channels.ChannelMediaAction{
			Type: action.Type,
			Path: canonicalPath,
		}
		if action.FileName != nil && *action.FileName != "" {
			mediaAction.FileName = channelSendProtocolStringPtr(*action.FileName)
		}
		if action.Caption != nil && *action.Caption != "" {
			mediaAction.Caption = channelSendProtocolStringPtr(*action.Caption)
		}

		mediaActions = append(mediaActions, mediaAction)
	}

	result.MediaActions = mediaActions
	return result, nil
}

func channelSendProtocolStringPtr(value string) *string {
	cloned := value
	return &cloned
}
