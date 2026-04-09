/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package telegram

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	channels "ditto-golang/src/process/channels"
)

// TODO(refactor-go): Replace these minimal Telegram types with the real
// Telegram SDK or package-level Telegram definitions once the surrounding
// Telegram plugin files are implemented. They stay here only so
// TelegramAdapter.go can compile in isolation without introducing runtime
// behavior shims.

// TelegramContext mirrors the subset of Telegram context fields used by the
// adapter.
type TelegramContext struct {
	CallbackQuery *TelegramCallbackQuery `json:"callbackQuery,omitempty"`
	Message       *TelegramMessage       `json:"message,omitempty"`
}

// TelegramCallbackQuery mirrors Telegram callback query payload.
type TelegramCallbackQuery struct {
	ID      string           `json:"id"`
	From    *TelegramUser    `json:"from,omitempty"`
	Message *TelegramMessage `json:"message,omitempty"`
	Data    *string          `json:"data,omitempty"`
}

// TelegramUser mirrors Telegram user payload.
type TelegramUser struct {
	ID        int64   `json:"id"`
	Username  *string `json:"username,omitempty"`
	FirstName *string `json:"first_name,omitempty"`
	LastName  *string `json:"last_name,omitempty"`
}

// TelegramChat mirrors Telegram chat payload.
type TelegramChat struct {
	ID int64 `json:"id"`
}

// TelegramMessage mirrors the subset of Telegram message fields used by the
// adapter.
type TelegramMessage struct {
	MessageID      int64               `json:"message_id"`
	From           *TelegramUser       `json:"from,omitempty"`
	Chat           *TelegramChat       `json:"chat,omitempty"`
	Date           int64               `json:"date"`
	ReplyToMessage *TelegramMessage    `json:"reply_to_message,omitempty"`
	Text           *string             `json:"text,omitempty"`
	Photo          []TelegramPhotoSize `json:"photo,omitempty"`
	Caption        *string             `json:"caption,omitempty"`
	Document       *TelegramDocument   `json:"document,omitempty"`
	Voice          *TelegramVoice      `json:"voice,omitempty"`
	Audio          *TelegramAudio      `json:"audio,omitempty"`
	Video          *TelegramVideo      `json:"video,omitempty"`
	Sticker        *TelegramSticker    `json:"sticker,omitempty"`
}

// TelegramPhotoSize mirrors Telegram photo size payload.
type TelegramPhotoSize struct {
	FileID   string `json:"file_id"`
	Width    int64  `json:"width"`
	Height   int64  `json:"height"`
	FileSize *int64 `json:"file_size,omitempty"`
}

// TelegramDocument mirrors Telegram document payload.
type TelegramDocument struct {
	FileID   string  `json:"file_id"`
	FileName *string `json:"file_name,omitempty"`
	MimeType *string `json:"mime_type,omitempty"`
	FileSize *int64  `json:"file_size,omitempty"`
}

// TelegramVoice mirrors Telegram voice payload.
type TelegramVoice struct {
	FileID   string  `json:"file_id"`
	MimeType *string `json:"mime_type,omitempty"`
	FileSize *int64  `json:"file_size,omitempty"`
	Duration *int64  `json:"duration,omitempty"`
}

// TelegramAudio mirrors Telegram audio payload.
type TelegramAudio struct {
	FileID   string  `json:"file_id"`
	FileName *string `json:"file_name,omitempty"`
	MimeType *string `json:"mime_type,omitempty"`
	FileSize *int64  `json:"file_size,omitempty"`
	Duration *int64  `json:"duration,omitempty"`
}

// TelegramVideo mirrors Telegram video payload.
type TelegramVideo struct {
	FileID   string  `json:"file_id"`
	FileName *string `json:"file_name,omitempty"`
	MimeType *string `json:"mime_type,omitempty"`
	FileSize *int64  `json:"file_size,omitempty"`
	Duration *int64  `json:"duration,omitempty"`
}

// TelegramSticker mirrors Telegram sticker payload.
type TelegramSticker struct {
	FileID     string  `json:"file_id"`
	Emoji      *string `json:"emoji,omitempty"`
	IsAnimated bool    `json:"is_animated"`
}

// TelegramSendOptions mirrors Telegram send options.
type TelegramSendOptions struct {
	ParseMode             channels.OutgoingParseMode `json:"parse_mode,omitempty"`
	ReplyMarkup           any                        `json:"reply_markup,omitempty"`
	ReplyToMessageID      *int64                     `json:"reply_to_message_id,omitempty"`
	DisableNotification   *bool                      `json:"disable_notification,omitempty"`
	DisableWebPagePreview *bool                      `json:"disable_web_page_preview,omitempty"`
}

// TelegramSendParams represents Telegram send parameters.
type TelegramSendParams struct {
	Text    string              `json:"text"`
	Options TelegramSendOptions `json:"options"`
}

// TelegramCallbackData represents parsed callback data.
type TelegramCallbackData struct {
	Action string   `json:"action"`
	Params []string `json:"params"`
}

// TelegramMessageLimit is the Telegram message length limit.
const TelegramMessageLimit = 4096

var (
	telegramHTMLEscaper        = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	telegramCodeBlockRe        = regexp.MustCompile("(?s)```(\\w*)\\n?(.*?)```")
	telegramInlineCodeRe       = regexp.MustCompile("`([^`]+)`")
	telegramBoldAsteriskRe     = regexp.MustCompile(`\*\*(.+?)\*\*`)
	telegramBoldUnderscoreRe   = regexp.MustCompile(`__(.+?)__`)
	telegramItalicAsteriskRe   = regexp.MustCompile(`\*(.+?)\*`)
	telegramItalicUnderscoreRe = regexp.MustCompile(`_(.+?)_`)
	telegramMarkdownLinkRe     = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
)

// ==================== Incoming Message Conversion ====================

// ToUnifiedIncomingMessage converts Telegram context to unified incoming
// message. It supports both regular messages and callback queries.
func ToUnifiedIncomingMessage(ctx *TelegramContext) *channels.UnifiedIncomingMessage {
	if ctx == nil {
		return nil
	}

	if ctx.CallbackQuery != nil {
		callbackQuery := ctx.CallbackQuery
		user := ToUnifiedUser(callbackQuery.From)
		if user == nil {
			return nil
		}

		chatID := telegramChatIDString(nil)
		if callbackQuery.Message != nil {
			chatID = telegramChatIDString(callbackQuery.Message.Chat)
		}
		if chatID == "" {
			chatID = strconv.FormatInt(callbackQuery.From.ID, 10)
		}

		return &channels.UnifiedIncomingMessage{
			ID:       callbackQuery.ID,
			Platform: channels.PluginTypeTelegram,
			ChatID:   chatID,
			User:     *user,
			Content: channels.UnifiedMessageContent{
				Type: channels.MessageContentTypeAction,
				Text: stringOrEmpty(callbackQuery.Data),
			},
			Timestamp: time.Now().UnixMilli(),
			Raw:       callbackQuery,
		}
	}

	message := ctx.Message
	if message == nil {
		return nil
	}

	user := ToUnifiedUser(message.From)
	if user == nil {
		return nil
	}

	incoming := &channels.UnifiedIncomingMessage{
		ID:        strconv.FormatInt(message.MessageID, 10),
		Platform:  channels.PluginTypeTelegram,
		ChatID:    telegramChatIDString(message.Chat),
		User:      *user,
		Content:   extractMessageContent(message),
		Timestamp: message.Date * 1000,
		Raw:       message,
	}

	if message.ReplyToMessage != nil {
		replyToMessageID := strconv.FormatInt(message.ReplyToMessage.MessageID, 10)
		incoming.ReplyToMessageID = &replyToMessageID
	}

	return incoming
}

// ToUnifiedUser converts Telegram user to unified user format.
func ToUnifiedUser(telegramUser *TelegramUser) *channels.UnifiedUser {
	if telegramUser == nil {
		return nil
	}

	displayName := strings.TrimSpace(strings.Join([]string{
		stringOrEmpty(telegramUser.FirstName),
		stringOrEmpty(telegramUser.LastName),
	}, " "))
	if displayName == "" {
		displayName = stringOrEmpty(telegramUser.Username)
	}
	if displayName == "" {
		displayName = fmt.Sprintf("User %d", telegramUser.ID)
	}

	return &channels.UnifiedUser{
		ID:          strconv.FormatInt(telegramUser.ID, 10),
		Username:    telegramUser.Username,
		DisplayName: displayName,
		AvatarURL:   nil,
	}
}

// extractMessageContent extracts message content from a Telegram message.
func extractMessageContent(message *TelegramMessage) channels.UnifiedMessageContent {
	if message == nil {
		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeText,
			Text: "",
		}
	}

	if message.Text != nil {
		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeText,
			Text: *message.Text,
		}
	}

	if len(message.Photo) > 0 {
		photo := getLargestPhoto(message.Photo)
		if photo != nil {
			mimeType := "image/jpeg"
			return channels.UnifiedMessageContent{
				Type: channels.MessageContentTypePhoto,
				Text: stringOrEmpty(message.Caption),
				Attachments: []channels.UnifiedAttachment{
					{
						Type:     channels.AttachmentTypePhoto,
						FileID:   photo.FileID,
						MimeType: &mimeType,
						Size:     photo.FileSize,
					},
				},
			}
		}
	}

	if message.Document != nil {
		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeDocument,
			Text: stringOrEmpty(message.Caption),
			Attachments: []channels.UnifiedAttachment{
				{
					Type:     channels.AttachmentTypeDocument,
					FileID:   message.Document.FileID,
					FileName: message.Document.FileName,
					MimeType: message.Document.MimeType,
					Size:     message.Document.FileSize,
				},
			},
		}
	}

	if message.Voice != nil {
		mimeType := message.Voice.MimeType
		if stringOrEmpty(mimeType) == "" {
			defaultMimeType := "audio/ogg"
			mimeType = &defaultMimeType
		}

		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeVoice,
			Text: "",
			Attachments: []channels.UnifiedAttachment{
				{
					Type:     channels.AttachmentTypeVoice,
					FileID:   message.Voice.FileID,
					MimeType: mimeType,
					Size:     message.Voice.FileSize,
					Duration: message.Voice.Duration,
				},
			},
		}
	}

	if message.Audio != nil {
		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeAudio,
			Text: stringOrEmpty(message.Caption),
			Attachments: []channels.UnifiedAttachment{
				{
					Type:     channels.AttachmentTypeAudio,
					FileID:   message.Audio.FileID,
					FileName: message.Audio.FileName,
					MimeType: message.Audio.MimeType,
					Size:     message.Audio.FileSize,
					Duration: message.Audio.Duration,
				},
			},
		}
	}

	if message.Video != nil {
		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeVideo,
			Text: stringOrEmpty(message.Caption),
			Attachments: []channels.UnifiedAttachment{
				{
					Type:     channels.AttachmentTypeVideo,
					FileID:   message.Video.FileID,
					FileName: message.Video.FileName,
					MimeType: message.Video.MimeType,
					Size:     message.Video.FileSize,
					Duration: message.Video.Duration,
				},
			},
		}
	}

	if message.Sticker != nil {
		mimeType := "image/webp"
		if message.Sticker.IsAnimated {
			mimeType = "application/x-tgsticker"
		}

		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeSticker,
			Text: stringOrEmpty(message.Sticker.Emoji),
			Attachments: []channels.UnifiedAttachment{
				{
					Type:     channels.AttachmentTypeSticker,
					FileID:   message.Sticker.FileID,
					MimeType: &mimeType,
				},
			},
		}
	}

	return channels.UnifiedMessageContent{
		Type: channels.MessageContentTypeText,
		Text: "",
	}
}

// getLargestPhoto returns the largest photo from the photo sizes array.
func getLargestPhoto(photos []TelegramPhotoSize) *TelegramPhotoSize {
	if len(photos) == 0 {
		return nil
	}

	largest := &photos[0]
	largestSize := largest.Width * largest.Height

	for index := 1; index < len(photos); index++ {
		current := &photos[index]
		currentSize := current.Width * current.Height
		if currentSize > largestSize {
			largest = current
			largestSize = currentSize
		}
	}

	return largest
}

// ==================== Outgoing Message Conversion ====================

// ToTelegramSendParams converts unified outgoing message to Telegram send
// parameters.
func ToTelegramSendParams(message channels.UnifiedOutgoingMessage) TelegramSendParams {
	parseMode := channels.OutgoingParseModeHTML
	if message.ParseMode != nil && *message.ParseMode != "" {
		parseMode = *message.ParseMode
	}

	options := TelegramSendOptions{
		ParseMode:           parseMode,
		DisableNotification: message.Silent,
	}

	if message.ReplyMarkup != nil {
		options.ReplyMarkup = message.ReplyMarkup
	}

	if message.ReplyToMessageID != nil && *message.ReplyToMessageID != "" {
		if replyToMessageID, err := strconv.ParseInt(*message.ReplyToMessageID, 10, 64); err == nil {
			options.ReplyToMessageID = &replyToMessageID
		}
	}

	text := ""
	if message.Text != nil {
		text = *message.Text
	}

	return TelegramSendParams{
		Text:    text,
		Options: options,
	}
}

// ==================== Text Formatting ====================

// EscapeHTML escapes special characters for Telegram HTML format.
func EscapeHTML(text string) string {
	return telegramHTMLEscaper.Replace(text)
}

// EscapeMarkdownV2 escapes special characters for Telegram MarkdownV2 format.
func EscapeMarkdownV2(text string) string {
	var builder strings.Builder
	builder.Grow(len(text) * 2)

	for _, value := range text {
		if isTelegramMarkdownV2Special(value) {
			builder.WriteByte('\\')
		}
		builder.WriteRune(value)
	}

	return builder.String()
}

// MarkdownToTelegramHTML converts Markdown to Telegram HTML.
func MarkdownToTelegramHTML(text string) string {
	result := EscapeHTML(text)
	result = telegramCodeBlockRe.ReplaceAllString(result, "<pre><code>$2</code></pre>")
	result = telegramInlineCodeRe.ReplaceAllString(result, "<code>$1</code>")
	result = telegramBoldAsteriskRe.ReplaceAllString(result, "<b>$1</b>")
	result = telegramBoldUnderscoreRe.ReplaceAllString(result, "<b>$1</b>")
	result = telegramItalicAsteriskRe.ReplaceAllString(result, "<i>$1</i>")
	result = telegramItalicUnderscoreRe.ReplaceAllString(result, "<i>$1</i>")
	result = telegramMarkdownLinkRe.ReplaceAllString(result, "<a href=\"$2\">$1</a>")
	return result
}

// ==================== Message Length Utilities ====================

// SplitMessage splits long text into chunks that fit Telegram's message limit.
func SplitMessage(text string, maxLength ...int) []string {
	limit := TelegramMessageLimit
	if len(maxLength) > 0 && maxLength[0] > 0 {
		limit = maxLength[0]
	}

	remaining := []rune(text)
	if len(remaining) <= limit {
		return []string{text}
	}

	chunks := make([]string, 0, (len(remaining)/limit)+1)
	for len(remaining) > 0 {
		if len(remaining) <= limit {
			chunks = append(chunks, string(remaining))
			break
		}

		splitIndex := limit
		newlineSearchStart := limit * 4 / 5

		lastNewline := lastIndexRuneWithin(remaining, '\n', limit)
		if lastNewline > newlineSearchStart {
			splitIndex = lastNewline + 1
		} else {
			lastSpace := lastIndexRuneWithin(remaining, ' ', limit)
			if lastSpace > newlineSearchStart {
				splitIndex = lastSpace + 1
			}
		}

		chunks = append(chunks, strings.TrimSpace(string(remaining[:splitIndex])))
		remaining = []rune(strings.TrimSpace(string(remaining[splitIndex:])))
	}

	return chunks
}

// ==================== Callback Query Utilities ====================

// ParseCallbackData parses callback query data.
func ParseCallbackData(data string) TelegramCallbackData {
	parts := strings.Split(data, ":")
	params := []string{}
	if len(parts) > 1 {
		params = parts[1:]
	}

	return TelegramCallbackData{
		Action: parts[0],
		Params: params,
	}
}

// BuildCallbackData builds a callback data string.
func BuildCallbackData(action string, params ...string) string {
	parts := append([]string{action}, params...)
	return strings.Join(parts, ":")
}

func telegramChatIDString(chat *TelegramChat) string {
	if chat == nil {
		return ""
	}

	return strconv.FormatInt(chat.ID, 10)
}

func stringOrEmpty(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func lastIndexRuneWithin(values []rune, target rune, end int) int {
	if len(values) == 0 {
		return -1
	}

	index := end
	if index >= len(values) {
		index = len(values) - 1
	}

	for ; index >= 0; index-- {
		if values[index] == target {
			return index
		}
	}

	return -1
}

func isTelegramMarkdownV2Special(value rune) bool {
	switch value {
	case '_', '*', '[', ']', '(', ')', '~', '`', '>', '#', '+', '-', '=', '|', '{', '}', '.', '!', '\\':
		return true
	default:
		return false
	}
}
