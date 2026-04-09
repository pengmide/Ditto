/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package lark

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	channels "ditto-golang/src/process/channels"
)

// ==================== Constants ====================

// LarkMessageLimit is the Lark message length limit (for text messages).
const LarkMessageLimit = 4000

// ==================== Types ====================

// LarkMessage represents the message payload inside a Lark event.
type LarkMessage struct {
	MessageID   *string `json:"message_id,omitempty"`
	ChatID      *string `json:"chat_id,omitempty"`
	ChatType    *string `json:"chat_type,omitempty"`
	Content     *string `json:"content,omitempty"`
	MessageType *string `json:"message_type,omitempty"`
	CreateTime  *string `json:"create_time,omitempty"`
}

// LarkSenderID represents the sender identifier payload inside a Lark event.
type LarkSenderID struct {
	UserID  *string `json:"user_id,omitempty"`
	OpenID  *string `json:"open_id,omitempty"`
	UnionID *string `json:"union_id,omitempty"`
}

// LarkSender represents the sender payload inside a Lark event.
type LarkSender struct {
	SenderID   *LarkSenderID `json:"sender_id,omitempty"`
	SenderType *string       `json:"sender_type,omitempty"`
	TenantKey  *string       `json:"tenant_key,omitempty"`
}

// LarkMessageEventPayload represents the event payload for a normal Lark message.
type LarkMessageEventPayload struct {
	Message *LarkMessage `json:"message,omitempty"`
	Sender  *LarkSender  `json:"sender,omitempty"`
}

// LarkMessageEvent represents the Lark message event structure.
type LarkMessageEvent struct {
	Event *LarkMessageEventPayload `json:"event,omitempty"`
}

// LarkCardAction represents the action payload for a card callback.
type LarkCardAction struct {
	Value  map[string]any `json:"value,omitempty"`
	Tag    *string        `json:"tag,omitempty"`
	Option *string        `json:"option,omitempty"`
}

// LarkOperator represents the operator payload for a card callback.
type LarkOperator struct {
	UserID *string `json:"user_id,omitempty"`
	OpenID *string `json:"open_id,omitempty"`
}

// LarkCardActionEventPayload represents the event payload for a card callback.
type LarkCardActionEventPayload struct {
	Action        *LarkCardAction `json:"action,omitempty"`
	Operator      *LarkOperator   `json:"operator,omitempty"`
	Token         *string         `json:"token,omitempty"`
	OpenMessageID *string         `json:"open_message_id,omitempty"`
	OpenChatID    *string         `json:"open_chat_id,omitempty"`
}

// LarkCardActionEvent represents the Lark card action event structure.
type LarkCardActionEvent struct {
	Event *LarkCardActionEventPayload `json:"event,omitempty"`
}

// LarkContentType represents Lark message content types.
type LarkContentType string

const (
	LarkContentTypeText        LarkContentType = "text"
	LarkContentTypeInteractive LarkContentType = "interactive"
	LarkContentTypeImage       LarkContentType = "image"
	LarkContentTypeFile        LarkContentType = "file"
)

// LarkSendParams represents Lark send parameters.
type LarkSendParams struct {
	ContentType LarkContentType `json:"contentType"`
	Content     any             `json:"content"`
	RawText     *string         `json:"rawText,omitempty"`
}

var (
	larkQuoteEntityRe   = regexp.MustCompile(`(?i)&quot;`)
	larkApostropheRe    = regexp.MustCompile(`(?i)&#39;|&apos;`)
	larkHexEntityRe     = regexp.MustCompile(`(?i)&#x([0-9a-f]+);`)
	larkDecimalEntityRe = regexp.MustCompile(`&#(\d+);`)
	larkBoldRe          = regexp.MustCompile(`(?i)<b>(.+?)</b>`)
	larkStrongRe        = regexp.MustCompile(`(?i)<strong>(.+?)</strong>`)
	larkItalicRe        = regexp.MustCompile(`(?i)<i>(.+?)</i>`)
	larkEmphasisRe      = regexp.MustCompile(`(?i)<em>(.+?)</em>`)
	larkCodeRe          = regexp.MustCompile(`(?i)<code>(.+?)</code>`)
	larkPreCodeRe       = regexp.MustCompile(`(?i)<pre><code>([\s\S]+?)</code></pre>`)
	larkLinkRe          = regexp.MustCompile(`(?i)<a href="([^"]+)">(.+?)</a>`)
	larkSafeProtocolRe  = regexp.MustCompile(`^(https?://|mailto:|/)|^[^:]*$`)
	larkRemainingTagRe  = regexp.MustCompile(`<[^>]+>`)
	larkMarkdownEscaper = regexp.MustCompile("[\\\\*_`\\[\\]()~]")
)

// ==================== Incoming Message Conversion ====================

// ToUnifiedIncomingMessage converts a Lark event to unified incoming message.
func ToUnifiedIncomingMessage(
	event any,
	actionInfo *channels.MessageAction,
) *channels.UnifiedIncomingMessage {
	if actionInfo != nil {
		cardEvent, ok := coerceLarkCardActionEvent(event)
		if ok && cardEvent.Event != nil && cardEvent.Event.Operator != nil {
			userID := firstNonEmptyString(
				cardEvent.Event.Operator.UserID,
				cardEvent.Event.Operator.OpenID,
			)
			if userID == "" {
				return nil
			}

			return &channels.UnifiedIncomingMessage{
				ID:       stringOrDefault(cardEvent.Event.Token, currentTimestampString()),
				Platform: channels.PluginTypeLark,
				ChatID:   stringOrDefault(cardEvent.Event.OpenChatID, userID),
				User: channels.UnifiedUser{
					ID:          userID,
					DisplayName: buildLarkDisplayName(userID),
				},
				Content: channels.UnifiedMessageContent{
					Type: channels.MessageContentTypeAction,
					Text: actionInfo.Name,
				},
				Action:    actionInfo,
				Timestamp: time.Now().UnixMilli(),
				Raw:       event,
			}
		}
	}

	messageEvent, ok := coerceLarkMessageEvent(event)
	if !ok || messageEvent.Event == nil {
		return nil
	}

	message := messageEvent.Event.Message
	sender := messageEvent.Event.Sender
	if message == nil || sender == nil {
		return nil
	}

	userID := ""
	if sender.SenderID != nil {
		userID = firstNonEmptyString(sender.SenderID.UserID, sender.SenderID.OpenID)
	}
	if userID == "" {
		return nil
	}

	user := ToUnifiedUser(sender)
	if user == nil {
		return nil
	}

	return &channels.UnifiedIncomingMessage{
		ID:        stringOrDefault(message.MessageID, currentTimestampString()),
		Platform:  channels.PluginTypeLark,
		ChatID:    stringOrDefault(message.ChatID, userID),
		User:      *user,
		Content:   extractMessageContent(message),
		Timestamp: parseTimestamp(message.CreateTime),
		Raw:       event,
	}
}

// ToUnifiedUser converts Lark sender to unified user format.
func ToUnifiedUser(sender *LarkSender) *channels.UnifiedUser {
	if sender == nil || sender.SenderID == nil {
		return nil
	}

	userID := firstNonEmptyString(sender.SenderID.UserID, sender.SenderID.OpenID)
	if userID == "" {
		return nil
	}

	return &channels.UnifiedUser{
		ID:          userID,
		DisplayName: buildLarkDisplayName(userID),
	}
}

func coerceLarkMessageEvent(event any) (*LarkMessageEvent, bool) {
	switch value := event.(type) {
	case LarkMessageEvent:
		return &value, true
	case *LarkMessageEvent:
		if value != nil {
			return value, true
		}
	case map[string]any:
		var decoded LarkMessageEvent
		if err := decodeLarkMap(value, &decoded); err == nil {
			return &decoded, true
		}
	}

	return nil, false
}

func coerceLarkCardActionEvent(event any) (*LarkCardActionEvent, bool) {
	switch value := event.(type) {
	case LarkCardActionEvent:
		return &value, true
	case *LarkCardActionEvent:
		if value != nil {
			return value, true
		}
	case map[string]any:
		var decoded LarkCardActionEvent
		if err := decodeLarkMap(value, &decoded); err == nil {
			return &decoded, true
		}
	}

	return nil, false
}

func decodeLarkMap(data map[string]any, target any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}

	return json.Unmarshal(raw, target)
}

func extractMessageContent(message *LarkMessage) channels.UnifiedMessageContent {
	if message == nil {
		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeText,
			Text: "",
		}
	}

	content := parseLarkContent(message.Content)

	switch stringOrDefault(message.MessageType, "") {
	case "text":
		text := ""
		if contentMap, ok := content.(map[string]any); ok {
			text = larkStringFromMap(contentMap, "text")
		} else {
			text = fmt.Sprint(content)
		}

		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeText,
			Text: text,
		}

	case "image":
		fileID := ""
		if contentMap, ok := content.(map[string]any); ok {
			fileID = larkStringFromMap(contentMap, "image_key")
		}

		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypePhoto,
			Text: "",
			Attachments: []channels.UnifiedAttachment{
				{
					Type:   channels.AttachmentTypePhoto,
					FileID: fileID,
				},
			},
		}

	case "file":
		fileID := ""
		fileName := ""
		if contentMap, ok := content.(map[string]any); ok {
			fileID = larkStringFromMap(contentMap, "file_key")
			fileName = larkStringFromMap(contentMap, "file_name")
		}

		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeDocument,
			Text: "",
			Attachments: []channels.UnifiedAttachment{
				{
					Type:     channels.AttachmentTypeDocument,
					FileID:   fileID,
					FileName: stringPtr(fileName),
				},
			},
		}

	case "audio":
		fileID := ""
		duration := int64(0)
		if contentMap, ok := content.(map[string]any); ok {
			fileID = larkStringFromMap(contentMap, "file_key")
			duration = larkInt64FromMap(contentMap, "duration")
		}

		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeAudio,
			Text: "",
			Attachments: []channels.UnifiedAttachment{
				{
					Type:     channels.AttachmentTypeAudio,
					FileID:   fileID,
					Duration: int64Ptr(duration),
				},
			},
		}

	default:
		return channels.UnifiedMessageContent{
			Type: channels.MessageContentTypeText,
			Text: stringifyLarkContent(content),
		}
	}
}

func parseLarkContent(raw *string) any {
	if raw == nil || *raw == "" {
		return map[string]any{}
	}

	var content any
	if err := json.Unmarshal([]byte(*raw), &content); err != nil {
		return *raw
	}

	return content
}

func stringifyLarkContent(content any) string {
	switch typed := content.(type) {
	case map[string]any, []any:
		raw, err := json.Marshal(typed)
		if err != nil {
			return ""
		}
		return string(raw)
	default:
		return fmt.Sprint(content)
	}
}

func larkStringFromMap(data map[string]any, key string) string {
	value, ok := data[key]
	if !ok {
		return ""
	}

	text, ok := value.(string)
	if !ok {
		return ""
	}

	return text
}

func larkInt64FromMap(data map[string]any, key string) int64 {
	switch value := data[key].(type) {
	case int:
		return int64(value)
	case int32:
		return int64(value)
	case int64:
		return value
	case float32:
		return int64(value)
	case float64:
		return int64(value)
	default:
		return 0
	}
}

// ==================== Card Action Handling ====================

func mapToActionCategory(prefix string) channels.ActionCategory {
	if prefix == "pairing" {
		return channels.ActionCategoryPlatform
	}
	if prefix == "chat" {
		return channels.ActionCategoryChat
	}

	return channels.ActionCategorySystem
}

// ExtractCardAction extracts action info from Lark card action.
func ExtractCardAction(action *LarkCardAction) *channels.MessageAction {
	if action == nil || action.Value == nil {
		return nil
	}

	actionName, _ := action.Value["action"].(string)
	if actionName == "" {
		return nil
	}

	actionParts := strings.Split(actionName, ":")
	fullAction := actionParts[0]
	paramsStr := ""
	if len(actionParts) > 1 {
		paramsStr = actionParts[1]
	}

	prefix := "system"
	name := fullAction
	if strings.Contains(fullAction, ".") {
		nameParts := strings.Split(fullAction, ".")
		if len(nameParts) > 0 {
			prefix = nameParts[0]
		}
		if len(nameParts) > 1 {
			name = nameParts[1]
		}
	}

	params := map[string]string{}
	if paramsStr != "" {
		for _, param := range strings.Split(paramsStr, ",") {
			parts := strings.Split(param, "=")
			if len(parts) < 2 {
				continue
			}

			key := parts[0]
			value := parts[1]
			if key != "" && value != "" {
				params[key] = value
			}
		}
	}

	for key, value := range action.Value {
		if key == "action" {
			continue
		}

		stringValue, ok := value.(string)
		if ok {
			params[key] = stringValue
		}
	}

	return &channels.MessageAction{
		Type:   mapToActionCategory(prefix),
		Name:   prefix + "." + name,
		Params: params,
	}
}

// ==================== Outgoing Message Conversion ====================

// ToLarkSendParams converts unified outgoing message to Lark send parameters.
func ToLarkSendParams(message channels.UnifiedOutgoingMessage) LarkSendParams {
	if message.ReplyMarkup != nil {
		return LarkSendParams{
			ContentType: LarkContentTypeInteractive,
			Content:     message.ReplyMarkup,
		}
	}

	if len(message.Buttons) > 0 {
		text := stringOrDefault(message.Text, "")
		return LarkSendParams{
			ContentType: LarkContentTypeInteractive,
			Content:     buildInteractiveCard(text, message.Buttons),
		}
	}

	text := stringOrDefault(message.Text, "")
	return LarkSendParams{
		ContentType: LarkContentTypeText,
		Content: map[string]any{
			"text": text,
		},
		RawText: stringPtr(text),
	}
}

func buildInteractiveCard(text string, buttons [][]channels.ActionButton) map[string]any {
	elements := make([]map[string]any, 0)

	if text != "" {
		elements = append(elements, map[string]any{
			"tag":     "markdown",
			"content": ConvertHtmlToLarkMarkdown(text),
		})
	}

	if len(buttons) > 0 {
		actions := make([]map[string]any, 0)

		for _, row := range buttons {
			for _, button := range row {
				value := map[string]any{
					"action": button.Action,
				}
				for key, paramValue := range button.Params {
					value[key] = paramValue
				}

				actions = append(actions, map[string]any{
					"tag": "button",
					"text": map[string]any{
						"tag":     "plain_text",
						"content": button.Label,
					},
					"type":  "primary",
					"value": value,
				})
			}
		}

		elements = append(elements, map[string]any{
			"tag":     "action",
			"actions": actions,
		})
	}

	return map[string]any{
		"config": map[string]any{
			"wide_screen_mode": true,
		},
		"elements": elements,
	}
}

// ==================== Text Formatting ====================

// ConvertHtmlToLarkMarkdown converts HTML to Lark markdown format.
func ConvertHtmlToLarkMarkdown(html string) string {
	result := html

	result = larkQuoteEntityRe.ReplaceAllString(result, `"`)
	result = larkApostropheRe.ReplaceAllString(result, `'`)
	result = larkHexEntityRe.ReplaceAllStringFunc(result, func(match string) string {
		submatches := larkHexEntityRe.FindStringSubmatch(match)
		if len(submatches) < 2 {
			return match
		}

		codePoint, err := strconv.ParseInt(submatches[1], 16, 32)
		if err != nil {
			return match
		}

		return string(rune(codePoint))
	})
	result = larkDecimalEntityRe.ReplaceAllStringFunc(result, func(match string) string {
		submatches := larkDecimalEntityRe.FindStringSubmatch(match)
		if len(submatches) < 2 {
			return match
		}

		codePoint, err := strconv.ParseInt(submatches[1], 10, 32)
		if err != nil {
			return match
		}

		return string(rune(codePoint))
	})

	result = larkBoldRe.ReplaceAllString(result, `**$1**`)
	result = larkStrongRe.ReplaceAllString(result, `**$1**`)
	result = larkItalicRe.ReplaceAllString(result, `*$1*`)
	result = larkEmphasisRe.ReplaceAllString(result, `*$1*`)
	result = larkCodeRe.ReplaceAllString(result, "`$1`")
	result = larkPreCodeRe.ReplaceAllString(result, "```\n$1\n```")

	result = larkLinkRe.ReplaceAllStringFunc(result, func(match string) string {
		submatches := larkLinkRe.FindStringSubmatch(match)
		if len(submatches) < 3 {
			return match
		}

		url := submatches[1]
		text := submatches[2]
		normalizedURL := strings.ToLower(strings.TrimSpace(url))
		if larkSafeProtocolRe.MatchString(normalizedURL) {
			return "[" + text + "](" + url + ")"
		}

		return text
	})

	previous := ""
	for previous != result {
		previous = result
		result = larkRemainingTagRe.ReplaceAllString(result, "")
	}

	return result
}

// EscapeLarkMarkdown escapes special characters for Lark markdown.
func EscapeLarkMarkdown(text string) string {
	return larkMarkdownEscaper.ReplaceAllString(text, `\$0`)
}

// ==================== Message Length Utilities ====================

// SplitMessage splits long text into chunks that fit Lark's message limit.
func SplitMessage(text string, maxLength ...int) []string {
	limit := LarkMessageLimit
	if len(maxLength) > 0 {
		limit = maxLength[0]
	}

	if len(text) <= limit {
		return []string{text}
	}

	chunks := make([]string, 0)
	remaining := text

	for len(remaining) > 0 {
		if len(remaining) <= limit {
			chunks = append(chunks, remaining)
			break
		}

		splitIndex := limit
		searchStart := int(float64(limit) * 0.8)

		lastNewline := strings.LastIndex(remaining[:limit], "\n")
		if lastNewline > searchStart {
			splitIndex = lastNewline + 1
		} else {
			lastSpace := strings.LastIndex(remaining[:limit], " ")
			if lastSpace > searchStart {
				splitIndex = lastSpace + 1
			}
		}

		chunks = append(chunks, strings.TrimSpace(remaining[:splitIndex]))
		remaining = strings.TrimSpace(remaining[splitIndex:])
	}

	return chunks
}

// ==================== Callback Data Utilities ====================

// BuildCardActionValue builds card action value object.
func BuildCardActionValue(action string, params map[string]string) map[string]string {
	result := map[string]string{
		"action": action,
	}
	for key, value := range params {
		result[key] = value
	}

	return result
}

func buildLarkDisplayName(userID string) string {
	if len(userID) <= 6 {
		return "User " + userID
	}

	return "User " + userID[len(userID)-6:]
}

func currentTimestampString() string {
	return strconv.FormatInt(time.Now().UnixMilli(), 10)
}

func parseTimestamp(raw *string) int64 {
	if raw == nil {
		return time.Now().UnixMilli()
	}

	timestamp, err := strconv.ParseInt(*raw, 10, 64)
	if err != nil {
		return time.Now().UnixMilli()
	}

	return timestamp
}

func firstNonEmptyString(values ...*string) string {
	for _, value := range values {
		if value != nil && *value != "" {
			return *value
		}
	}

	return ""
}

func stringOrDefault(value *string, fallback string) string {
	if value == nil || *value == "" {
		return fallback
	}

	return *value
}

func stringPtr(value string) *string {
	result := value
	return &result
}

func int64Ptr(value int64) *int64 {
	result := value
	return &result
}
