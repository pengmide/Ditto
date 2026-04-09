/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package weixin

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	channels "ditto-golang/src/process/channels"
)

// TODO(refactor-go): Move WeixinAttachment / WeixinChatRequest to
// golang/src/process/channels/plugins/weixin/WeixinMonitor.go once that file is
// implemented. They stay here only so WeixinAdapter.go can compile in
// isolation without adding runtime shims.

// WeixinAttachment mirrors src/process/channels/plugins/weixin/WeixinMonitor.ts
// WeixinAttachment.
type WeixinAttachment struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// WeixinChatRequest mirrors src/process/channels/plugins/weixin/WeixinMonitor.ts
// WeixinChatRequest.
type WeixinChatRequest struct {
	ConversationID string             `json:"conversationId"`
	Text           *string            `json:"text,omitempty"`
	Attachments    []WeixinAttachment `json:"attachments,omitempty"`
}

var (
	weixinStripTagRe = regexp.MustCompile(`<[^>]*>`)
	weixinEntityText = strings.NewReplacer(
		"&amp;", "&",
		"&lt;", "<",
		"&gt;", ">",
		"&quot;", "\"",
		"&#39;", "'",
		"&nbsp;", " ",
	)
)

// ==================== Inbound ====================

// ToUnifiedIncomingMessage converts a WeixinChatRequest to the unified incoming
// message format. Attachments are appended to the text as local file path
// markers so the agent can read them with its file-read tools.
func ToUnifiedIncomingMessage(request WeixinChatRequest) channels.UnifiedIncomingMessage {
	fullText := ""
	if request.Text != nil {
		fullText = *request.Text
	}

	if len(request.Attachments) > 0 {
		lines := make([]string, 0, len(request.Attachments))
		for _, attachment := range request.Attachments {
			if attachment.Kind == "image" {
				lines = append(lines, fmt.Sprintf("[Image: %s]", attachment.Path))
				continue
			}

			lines = append(lines, fmt.Sprintf("[File \"%s\": %s]", attachment.Name, attachment.Path))
		}

		attachmentText := strings.Join(lines, "\n")
		if fullText != "" {
			fullText = fullText + "\n\n" + attachmentText
		} else {
			fullText = attachmentText
		}
	}

	conversationID := request.ConversationID

	return channels.UnifiedIncomingMessage{
		ID:       conversationID,
		Platform: channels.PluginTypeWeixin,
		ChatID:   conversationID,
		User: channels.UnifiedUser{
			ID:          conversationID,
			DisplayName: weixinDisplayName(conversationID),
		},
		Content: channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeText,
			Text: fullText,
		},
		Timestamp: time.Now().UnixMilli(),
	}
}

// ==================== Text Formatting ====================

// StripHtml strips HTML tags and decodes common HTML entities to plain text.
// WeChat does not support HTML markup, so all outgoing text must be plain.
func StripHtml(html string) string {
	decoded := weixinEntityText.Replace(stripTags(html))
	return stripTags(decoded)
}

func stripTags(value string) string {
	result := value

	for {
		previous := result
		result = weixinStripTagRe.ReplaceAllString(result, "")
		if result == previous {
			return result
		}
	}
}

func weixinDisplayName(conversationID string) string {
	if len(conversationID) <= 6 {
		return conversationID
	}

	return conversationID[len(conversationID)-6:]
}
