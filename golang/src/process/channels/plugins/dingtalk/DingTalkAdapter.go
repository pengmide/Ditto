/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package dingtalk

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ditto-golang/src/process/channels"
)

// ==================== Constants ====================

// DingTalk message length limit (for markdown messages)
const DingTalkMessageLimit = 4000

// ==================== Types ====================

// AtUser represents a user mentioned in the message
type AtUser struct {
	DingtalkId *string `json:"dingtalkId,omitempty"`
	StaffId    *string `json:"staffId,omitempty"`
}

// TextContent represents text message content
type TextContent struct {
	Content *string `json:"content,omitempty"`
}

// RichTextItem represents an item in rich text list
type RichTextItem struct {
	Text *string `json:"text,omitempty"`
	Type *string `json:"type,omitempty"`
}

// RichText represents rich text message content
type RichText struct {
	RichTextList *[]RichTextItem `json:"richTextList,omitempty"`
}

// PictureContent represents picture message content
type PictureContent struct {
	DownloadCode *string `json:"downloadCode,omitempty"`
	PhotoURL     *string `json:"photoURL,omitempty"`
}

// AudioContent represents audio message content
type AudioContent struct {
	DownloadCode *string `json:"downloadCode,omitempty"`
	Duration     *string `json:"duration,omitempty"`
	Recognition  *string `json:"recognition,omitempty"`
}

// VideoContent represents video message content
type VideoContent struct {
	DownloadCode *string `json:"downloadCode,omitempty"`
	Duration     *string `json:"duration,omitempty"`
	VideoType    *string `json:"videoType,omitempty"`
}

// FileContent represents file message content
type FileContent struct {
	DownloadCode *string `json:"downloadCode,omitempty"`
	FileName     *string `json:"fileName,omitempty"`
	FileSize     *string `json:"fileSize,omitempty"`
}

// DingTalkStreamMessage represents DingTalk Stream callback message data
type DingTalkStreamMessage struct {
	ConversationId            *string         `json:"conversationId,omitempty"`
	AtUsers                   *[]AtUser       `json:"atUsers,omitempty"`
	ChatbotCorpId             *string         `json:"chatbotCorpId,omitempty"`
	ChatbotUserId             *string         `json:"chatbotUserId,omitempty"`
	MsgId                     *string         `json:"msgId,omitempty"`
	SenderNick                *string         `json:"senderNick,omitempty"`
	IsAdmin                   *bool           `json:"isAdmin,omitempty"`
	SenderStaffId             *string         `json:"senderStaffId,omitempty"`
	SessionWebhookExpiredTime *int64          `json:"sessionWebhookExpiredTime,omitempty"`
	CreateAt                  *int64          `json:"createAt,omitempty"`
	SenderCorpId              *string         `json:"senderCorpId,omitempty"`
	ConversationType          *string         `json:"conversationType,omitempty"` // '1' = private, '2' = group
	Msgtype                   *string         `json:"msgtype,omitempty"`
	Text                      *TextContent    `json:"text,omitempty"`
	RichText                  *RichText       `json:"richText,omitempty"`
	Picture                   *PictureContent `json:"picture,omitempty"`
	Audio                     *AudioContent   `json:"audio,omitempty"`
	Video                     *VideoContent   `json:"video,omitempty"`
	File                      *FileContent    `json:"file,omitempty"`
	SessionWebhook            *string         `json:"sessionWebhook,omitempty"`
	RobotCode                 *string         `json:"robotCode,omitempty"`
}

// CardPrivateData represents private data in card action
type CardPrivateData struct {
	ActionIds *[]string          `json:"actionIds,omitempty"`
	Params    *map[string]string `json:"params,omitempty"`
}

// CardActionContent represents content in card action
type CardActionContent struct {
	CardPrivateData *CardPrivateData `json:"cardPrivateData,omitempty"`
}

// DingTalkCardActionData represents DingTalk card action callback data
type DingTalkCardActionData struct {
	OutTrackId *string            `json:"outTrackId,omitempty"`
	UserId     *string            `json:"userId,omitempty"`
	Content    *CardActionContent `json:"content,omitempty"`
}

// ChatIdInfo represents parsed chatId information
type ChatIdInfo struct {
	Type string
	Id   string
}

// DingTalkContentType represents DingTalk send content types
type DingTalkContentType string

const (
	DingTalkContentTypeText       DingTalkContentType = "text"
	DingTalkContentTypeMarkdown   DingTalkContentType = "markdown"
	DingTalkContentTypeActionCard DingTalkContentType = "actionCard"
)

// DingTalkSendParams represents DingTalk send parameters
type DingTalkSendParams struct {
	ContentType DingTalkContentType
	Content     map[string]interface{}
	RawText     *string
}

// ActionCardButton represents a button in action card
type ActionCardButton struct {
	Title     string `json:"title"`
	ActionURL string `json:"actionURL"`
}

// ==================== Incoming Message Conversion ====================

// EncodeChatId encodes chatId based on conversation type
// Private chat: user:{senderStaffId}
// Group chat: group:{conversationId}
func EncodeChatId(data DingTalkStreamMessage) string {
	if data.ConversationType != nil && *data.ConversationType == "1" {
		// Private chat
		if data.SenderStaffId != nil && *data.SenderStaffId != "" {
			return fmt.Sprintf("user:%s", *data.SenderStaffId)
		}
		if data.ChatbotUserId != nil && *data.ChatbotUserId != "" {
			return fmt.Sprintf("user:%s", *data.ChatbotUserId)
		}
		return "user:"
	}
	// Group chat
	if data.ConversationId != nil {
		return fmt.Sprintf("group:%s", *data.ConversationId)
	}
	return "group:"
}

// ParseChatId parses encoded chatId into type and id
func ParseChatId(chatId string) ChatIdInfo {
	if strings.HasPrefix(chatId, "user:") {
		return ChatIdInfo{Type: "user", Id: chatId[5:]}
	}
	if strings.HasPrefix(chatId, "group:") {
		return ChatIdInfo{Type: "group", Id: chatId[6:]}
	}
	// Default to user
	return ChatIdInfo{Type: "user", Id: chatId}
}

// ToUnifiedIncomingMessage converts DingTalk Stream callback data to unified incoming message
func ToUnifiedIncomingMessage(data DingTalkStreamMessage, actionInfo *channels.MessageAction) *channels.UnifiedIncomingMessage {
	// Handle card action
	if actionInfo != nil {
		userId := ""
		if data.SenderStaffId != nil {
			userId = *data.SenderStaffId
		}
		chatId := EncodeChatId(data)

		msgId := fmt.Sprintf("%d", time.Now().UnixMilli())
		if data.MsgId != nil {
			msgId = *data.MsgId
		}

		timestamp := time.Now().UnixMilli()
		if data.CreateAt != nil {
			timestamp = *data.CreateAt
		}

		displayName := fmt.Sprintf("User %s", userId)
		if len(userId) > 6 {
			displayName = fmt.Sprintf("User %s", userId[len(userId)-6:])
		}
		if data.SenderNick != nil && *data.SenderNick != "" {
			displayName = *data.SenderNick
		}

		return &channels.UnifiedIncomingMessage{
			ID:       msgId,
			Platform: channels.PluginTypeDingTalk,
			ChatID:   chatId,
			User: channels.UnifiedUser{
				ID:          userId,
				DisplayName: displayName,
			},
			Content: channels.UnifiedMessageContent{
				Type: channels.MessageContentTypeAction,
				Text: actionInfo.Name,
			},
			Action:    actionInfo,
			Timestamp: timestamp,
			// Raw: data, // TODO: 外部依赖需确认如何处理 raw 字段
		}
	}

	// Handle regular message
	if (data.SenderStaffId == nil || *data.SenderStaffId == "") && (data.ChatbotUserId == nil || *data.ChatbotUserId == "") {
		return nil
	}

	user := ToUnifiedUser(data)
	if user == nil {
		return nil
	}

	content := ExtractMessageContent(data)
	chatId := EncodeChatId(data)

	msgId := fmt.Sprintf("%d", time.Now().UnixMilli())
	if data.MsgId != nil {
		msgId = *data.MsgId
	}

	timestamp := time.Now().UnixMilli()
	if data.CreateAt != nil {
		timestamp = *data.CreateAt
	}

	return &channels.UnifiedIncomingMessage{
		ID:        msgId,
		Platform:  channels.PluginTypeDingTalk,
		ChatID:    chatId,
		User:      *user,
		Content:   content,
		Timestamp: timestamp,
		// Raw: data, // TODO: 外部依赖需确认如何处理 raw 字段
	}
}

// ToUnifiedUser converts DingTalk sender info to unified user format
func ToUnifiedUser(data DingTalkStreamMessage) *channels.UnifiedUser {
	var userId string
	if data.SenderStaffId != nil {
		userId = *data.SenderStaffId
	}
	if userId == "" {
		return nil
	}

	displayName := fmt.Sprintf("User %s", userId)
	if len(userId) > 6 {
		displayName = fmt.Sprintf("User %s", userId[len(userId)-6:])
	}
	if data.SenderNick != nil && *data.SenderNick != "" {
		displayName = *data.SenderNick
	}

	return &channels.UnifiedUser{
		ID:          userId,
		DisplayName: displayName,
	}
}

// ExtractMessageContent extracts message content from DingTalk message
func ExtractMessageContent(data DingTalkStreamMessage) channels.UnifiedMessageContent {
	msgtype := ""
	if data.Msgtype != nil {
		msgtype = *data.Msgtype
	}

	switch msgtype {
	case "text":
		text := ""
		if data.Text != nil && data.Text.Content != nil {
			text = *data.Text.Content
		}
		// Remove @bot mentions in group chats
		if data.ConversationType != nil && *data.ConversationType == "2" {
			re := regexp.MustCompile(`@\S+\s*`)
			text = strings.TrimSpace(re.ReplaceAllString(text, ""))
		}
		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeText,
			Text: text,
		}

	case "richText":
		var textParts []string
		if data.RichText != nil && data.RichText.RichTextList != nil {
			for _, item := range *data.RichText.RichTextList {
				if item.Type != nil && *item.Type == "text" && item.Text != nil {
					textParts = append(textParts, *item.Text)
				}
			}
		}
		text := strings.Join(textParts, "")
		if data.ConversationType != nil && *data.ConversationType == "2" {
			re := regexp.MustCompile(`@\S+\s*`)
			text = strings.TrimSpace(re.ReplaceAllString(text, ""))
		}
		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeText,
			Text: text,
		}

	case "picture":
		fileId := ""
		if data.Picture != nil && data.Picture.DownloadCode != nil {
			fileId = *data.Picture.DownloadCode
		}
		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypePhoto,
			Text: "",
			Attachments: []channels.UnifiedAttachment{
				{
					Type:   channels.AttachmentTypePhoto,
					FileID: fileId,
				},
			},
		}

	case "audio":
		text := ""
		if data.Audio != nil && data.Audio.Recognition != nil {
			text = *data.Audio.Recognition
		}
		fileId := ""
		var duration int64
		if data.Audio != nil {
			if data.Audio.DownloadCode != nil {
				fileId = *data.Audio.DownloadCode
			}
			if data.Audio.Duration != nil {
				d, _ := strconv.ParseInt(*data.Audio.Duration, 10, 64)
				duration = d
			}
		}
		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeAudio,
			Text: text,
			Attachments: []channels.UnifiedAttachment{
				{
					Type:     channels.AttachmentTypeAudio,
					FileID:   fileId,
					Duration: &duration,
				},
			},
		}

	case "video":
		fileId := ""
		var duration int64
		if data.Video != nil {
			if data.Video.DownloadCode != nil {
				fileId = *data.Video.DownloadCode
			}
			if data.Video.Duration != nil {
				d, _ := strconv.ParseInt(*data.Video.Duration, 10, 64)
				duration = d
			}
		}
		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeVideo,
			Text: "",
			Attachments: []channels.UnifiedAttachment{
				{
					Type:     channels.AttachmentTypeVideo,
					FileID:   fileId,
					Duration: &duration,
				},
			},
		}

	case "file":
		fileId := ""
		fileName := ""
		var size int64
		if data.File != nil {
			if data.File.DownloadCode != nil {
				fileId = *data.File.DownloadCode
			}
			if data.File.FileName != nil {
				fileName = *data.File.FileName
			}
			if data.File.FileSize != nil {
				s, _ := strconv.ParseInt(*data.File.FileSize, 10, 64)
				size = s
			}
		}
		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeDocument,
			Text: "",
			Attachments: []channels.UnifiedAttachment{
				{
					Type:     channels.AttachmentTypeDocument,
					FileID:   fileId,
					FileName: &fileName,
					Size:     &size,
				},
			},
		}

	default:
		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeText,
			Text: "",
		}
	}
}

// ==================== Outgoing Message Conversion ====================

// ToDingTalkSendParams converts unified outgoing message to DingTalk send parameters
func ToDingTalkSendParams(message channels.UnifiedOutgoingMessage) DingTalkSendParams {
	// If message has replyMarkup (card), send as actionCard
	if message.ReplyMarkup != nil {
		return DingTalkSendParams{
			ContentType: DingTalkContentTypeActionCard,
			Content:     message.ReplyMarkup.(map[string]interface{}), // TODO: 需要类型断言处理
		}
	}

	// If message has buttons, convert to actionCard
	if len(message.Buttons) > 0 {
		card := BuildActionCard(message.Text, message.Buttons)
		return DingTalkSendParams{
			ContentType: DingTalkContentTypeActionCard,
			Content:     card,
		}
	}

	// Default to markdown message
	text := ""
	if message.Text != nil {
		text = *message.Text
	}
	return DingTalkSendParams{
		ContentType: DingTalkContentTypeMarkdown,
		Content: map[string]interface{}{
			"title": "Message",
			"text":  text,
		},
		RawText: &text,
	}
}

// BuildActionCard builds an action card with buttons
func BuildActionCard(text *string, buttons [][]channels.ActionButton) map[string]interface{} {
	markdownText := ""
	if text != nil {
		markdownText = ConvertHtmlToDingTalkMarkdown(*text)
	}

	btnList := []map[string]string{}

	for _, row := range buttons {
		for _, button := range row {
			paramsJSON, _ := json.Marshal(button.Params)
			actionURL := fmt.Sprintf(
				"dingtalk://dingtalkclient/action/openAppAction?action=%s&params=%s",
				url.QueryEscape(button.Action),
				url.QueryEscape(string(paramsJSON)),
			)
			btnList = append(btnList, map[string]string{
				"title":     button.Label,
				"actionURL": actionURL,
			})
		}
	}

	return map[string]interface{}{
		"title":          "Message",
		"text":           markdownText,
		"btnOrientation": "1", // Horizontal layout
		"btns":           btnList,
	}
}

// ==================== Text Formatting ====================

// ConvertHtmlToDingTalkMarkdown converts HTML to DingTalk markdown format
// DingTalk supports a subset of markdown
//
// Security measures:
// - Decodes only safe HTML entities
// - Does NOT decode `<`, `>`, `&` to prevent tag injection
// - Uses protocol whitelist for links
// - Case-insensitive matching
func ConvertHtmlToDingTalkMarkdown(html string) string {
	result := html

	// 1. Decode safe HTML entities
	result = strings.ReplaceAll(result, "&quot;", "\"")
	result = strings.ReplaceAll(result, "&#39;", "'")
	result = strings.ReplaceAll(result, "&apos;", "'")

	// Decode hex entities: &#xHHHH;
	hexRe := regexp.MustCompile(`(?i)&#x([0-9a-f]+);`)
	result = hexRe.ReplaceAllStringFunc(result, func(match string) string {
		hexStr := hexRe.FindStringSubmatch(match)[1]
		code, err := strconv.ParseInt(hexStr, 16, 32)
		if err != nil {
			return match
		}
		return string(rune(code))
	})

	// Decode decimal entities: &#DDDD;
	decRe := regexp.MustCompile(`&#(\d+);`)
	result = decRe.ReplaceAllStringFunc(result, func(match string) string {
		decStr := decRe.FindStringSubmatch(match)[1]
		code, err := strconv.ParseInt(decStr, 10, 32)
		if err != nil {
			return match
		}
		return string(rune(code))
	})

	// 2. Convert HTML tags to markdown (case-insensitive)
	bRe := regexp.MustCompile(`(?i)<b>(.+?)</b>`)
	result = bRe.ReplaceAllString(result, "**$1**")

	strongRe := regexp.MustCompile(`(?i)<strong>(.+?)</strong>`)
	result = strongRe.ReplaceAllString(result, "**$1**")

	iRe := regexp.MustCompile(`(?i)<i>(.+?)</i>`)
	result = iRe.ReplaceAllString(result, "*$1*")

	emRe := regexp.MustCompile(`(?i)<em>(.+?)</em>`)
	result = emRe.ReplaceAllString(result, "*$1*")

	codeRe := regexp.MustCompile(`(?i)<code>(.+?)</code>`)
	result = codeRe.ReplaceAllString(result, "`$1`")

	preCodeRe := regexp.MustCompile(`(?i)<pre><code>([\s\S]+?)</code></pre>`)
	result = preCodeRe.ReplaceAllString(result, "```\n$1\n```")

	// 3. Convert links with protocol whitelist
	linkRe := regexp.MustCompile(`(?i)<a href="([^"]+)">(.+?)</a>`)
	result = linkRe.ReplaceAllStringFunc(result, func(match string) string {
		submatches := linkRe.FindStringSubmatch(match)
		if len(submatches) < 3 {
			return match
		}
		urlStr := submatches[1]
		text := submatches[2]
		normalizedUrl := strings.ToLower(strings.TrimSpace(urlStr))
		safeUrlRe := regexp.MustCompile(`^(https?://|mailto:|/|^[^:]*$)`)
		isSafeUrl := safeUrlRe.MatchString(normalizedUrl)
		if isSafeUrl {
			return fmt.Sprintf("[%s](%s)", text, urlStr)
		}
		return text
	})

	// 4. Remove all remaining HTML tags (loop until stable)
	prevResult := ""
	tagRe := regexp.MustCompile(`<[^>]+>`)
	for prevResult != result {
		prevResult = result
		result = tagRe.ReplaceAllString(result, "")
	}

	return result
}

// EscapeDingTalkMarkdown escapes special characters for DingTalk markdown
func EscapeDingTalkMarkdown(text string) string {
	replacer := strings.NewReplacer(
		"\\", "\\\\",
		"*", "\\*",
		"_", "\\_",
		"`", "\\`",
		"[", "\\[",
		"]", "\\]",
		"(", "\\(",
		")", "\\)",
		"~", "\\~",
	)
	return replacer.Replace(text)
}

// ==================== Message Length Utilities ====================

// SplitMessage splits long text into chunks that fit DingTalk's message limit
func SplitMessage(text string, maxLength ...int) []string {
	limit := DingTalkMessageLimit
	if len(maxLength) > 0 {
		limit = maxLength[0]
	}

	if len(text) <= limit {
		return []string{text}
	}

	var chunks []string
	remaining := text

	for len(remaining) > 0 {
		if len(remaining) <= limit {
			chunks = append(chunks, remaining)
			break
		}

		// Find a good split point (prefer newline, then space)
		splitIndex := limit

		newlineSearchStart := int(float64(limit) * 0.8)
		lastNewline := strings.LastIndex(remaining[:limit], "\n")
		if lastNewline > newlineSearchStart {
			splitIndex = lastNewline + 1
		} else {
			lastSpace := strings.LastIndex(remaining[:limit], " ")
			if lastSpace > newlineSearchStart {
				splitIndex = lastSpace + 1
			}
		}

		chunks = append(chunks, strings.TrimSpace(remaining[:splitIndex]))
		remaining = strings.TrimSpace(remaining[splitIndex:])
	}

	return chunks
}

// ==================== Card Action Utilities ====================

// BuildCardActionValue builds card action value object
func BuildCardActionValue(action string, params *map[string]string) map[string]string {
	result := map[string]string{
		"action": action,
	}
	if params != nil {
		for k, v := range *params {
			result[k] = v
		}
	}
	return result
}

// MapToActionCategory maps action prefix to valid ActionCategory
func MapToActionCategory(prefix string) string {
	if prefix == "pairing" {
		return "platform"
	}
	if prefix == "chat" {
		return "chat"
	}
	return "system"
}

// ExtractCardAction extracts action info from DingTalk card callback
func ExtractCardAction(params map[string]string) *channels.MessageAction {
	actionName := ""
	if val, ok := params["action"]; ok {
		actionName = val
	}
	if actionName == "" {
		return nil
	}

	// Parse action name and params
	// Format: "category.action" or "category.action:param1=value1"
	var fullAction, paramsStr string
	if idx := strings.Index(actionName, ":"); idx != -1 {
		fullAction = actionName[:idx]
		paramsStr = actionName[idx+1:]
	} else {
		fullAction = actionName
	}

	var prefix, name string
	if strings.Contains(fullAction, ".") {
		parts := strings.SplitN(fullAction, ".", 2)
		prefix = parts[0]
		name = parts[1]
	} else {
		prefix = "system"
		name = fullAction
	}

	actionParams := map[string]string{}
	if paramsStr != "" {
		for _, param := range strings.Split(paramsStr, ",") {
			if idx := strings.Index(param, "="); idx != -1 {
				key := param[:idx]
				val := param[idx+1:]
				if key != "" && val != "" {
					actionParams[key] = val
				}
			}
		}
	}

	// Merge with other action values
	for key, val := range params {
		if key != "action" {
			actionParams[key] = val
		}
	}

	var actionCategory channels.ActionCategory
	switch MapToActionCategory(prefix) {
	case "platform":
		actionCategory = channels.ActionCategoryPlatform
	case "chat":
		actionCategory = channels.ActionCategoryChat
	default:
		actionCategory = channels.ActionCategorySystem
	}

	return &channels.MessageAction{
		Type:   actionCategory,
		Name:   fmt.Sprintf("%s.%s", prefix, name),
		Params: actionParams,
	}
}
