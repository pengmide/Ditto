/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package channelutils

import (
	"os"
	"path/filepath"
	"testing"

	channels "ditto-golang/src/process/channels"
)

func TestResolveChannelSendProtocolResolvesOnlyWorkspaceFiles(t *testing.T) {
	workspace := t.TempDir()
	insidePath := filepath.Join(workspace, "notes", "report.txt")
	if err := os.MkdirAll(filepath.Dir(insidePath), 0o755); err != nil {
		t.Fatalf("mkdir inside path: %v", err)
	}
	if err := os.WriteFile(insidePath, []byte("report"), 0o644); err != nil {
		t.Fatalf("write inside file: %v", err)
	}

	outsideDir := t.TempDir()
	outsidePath := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsidePath, []byte("secret"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}

	content := "before\n\n" +
		"[AIONUI_CHANNEL_SEND]{\"type\":\"file\",\"path\":\"notes/report.txt\",\"fileName\":\"report.txt\",\"caption\":\"Quarterly report\"}[/AIONUI_CHANNEL_SEND]\n\n" +
		"[AIONUI_CHANNEL_SEND]{\"type\":\"file\",\"path\":\"" + outsidePath + "\"}[/AIONUI_CHANNEL_SEND]\n\n" +
		"after"

	resolved, err := ResolveChannelSendProtocol(content, workspace)
	if err != nil {
		t.Fatalf("ResolveChannelSendProtocol returned error: %v", err)
	}

	if resolved.VisibleText != "before\n\nafter" {
		t.Fatalf("unexpected visible text: %q", resolved.VisibleText)
	}
	if len(resolved.MediaActions) != 1 {
		t.Fatalf("expected exactly one media action, got %d", len(resolved.MediaActions))
	}

	action := resolved.MediaActions[0]
	if action.Type != channels.ChannelMediaActionTypeFile {
		t.Fatalf("unexpected action type: %s", action.Type)
	}
	if action.Path != insidePath {
		t.Fatalf("unexpected resolved path: %q", action.Path)
	}
	if action.FileName == nil || *action.FileName != "report.txt" {
		t.Fatalf("unexpected file name: %+v", action.FileName)
	}
	if action.Caption == nil || *action.Caption != "Quarterly report" {
		t.Fatalf("unexpected caption: %+v", action.Caption)
	}
}

func TestResolveChannelSendProtocolReturnsVisibleTextWhenWorkspaceUnavailable(t *testing.T) {
	content := "hello\n\n[AIONUI_CHANNEL_SEND]{\"type\":\"image\",\"path\":\"image.png\"}[/AIONUI_CHANNEL_SEND]\n\nworld"

	resolved, err := ResolveChannelSendProtocol(content, "")
	if err != nil {
		t.Fatalf("ResolveChannelSendProtocol returned error: %v", err)
	}

	if resolved.VisibleText != "hello\n\nworld" {
		t.Fatalf("unexpected visible text: %q", resolved.VisibleText)
	}
	if len(resolved.MediaActions) != 0 {
		t.Fatalf("expected no media actions, got %d", len(resolved.MediaActions))
	}
}

func TestResolveChannelSendProtocolRejectsSymlinkEscape(t *testing.T) {
	workspace := t.TempDir()
	outsideDir := t.TempDir()
	outsidePath := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsidePath, []byte("secret"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}

	linkPath := filepath.Join(workspace, "escape.txt")
	if err := os.Symlink(outsidePath, linkPath); err != nil {
		t.Fatalf("create symlink: %v", err)
	}

	content := "[AIONUI_CHANNEL_SEND]{\"type\":\"file\",\"path\":\"escape.txt\"}[/AIONUI_CHANNEL_SEND]"
	resolved, err := ResolveChannelSendProtocol(content, workspace)
	if err != nil {
		t.Fatalf("ResolveChannelSendProtocol returned error: %v", err)
	}

	if len(resolved.MediaActions) != 0 {
		t.Fatalf("expected symlink escape to be rejected, got %d media actions", len(resolved.MediaActions))
	}
}

func TestExtractChannelSendProtocolKeepsMalformedBlockVisible(t *testing.T) {
	content := "before\n\n[AIONUI_CHANNEL_SEND]{not-json}[/AIONUI_CHANNEL_SEND]\n\nafter"

	extracted := ExtractChannelSendProtocol(content)

	if extracted.VisibleText != content {
		t.Fatalf("expected malformed block to remain visible, got %q", extracted.VisibleText)
	}
	if len(extracted.Actions) != 0 {
		t.Fatalf("expected no extracted actions, got %d", len(extracted.Actions))
	}
}
