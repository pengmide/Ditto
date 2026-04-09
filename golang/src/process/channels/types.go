/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package channels

import "strings"

// PrimitiveValue represents extension-defined primitive values carried over
// from the TypeScript types file.
type PrimitiveValue = any

// BuiltinPluginType is the built-in platform type for channel plugins.
type BuiltinPluginType string

const (
	BuiltinPluginTypeTelegram BuiltinPluginType = "telegram"
	BuiltinPluginTypeSlack    BuiltinPluginType = "slack"
	BuiltinPluginTypeDiscord  BuiltinPluginType = "discord"
	BuiltinPluginTypeLark     BuiltinPluginType = "lark"
	BuiltinPluginTypeDingTalk BuiltinPluginType = "dingtalk"
	BuiltinPluginTypeWeixin   BuiltinPluginType = "weixin"
)

// PluginType represents the platform type for both built-in and extension plugins.
type PluginType string

const (
	PluginTypeTelegram PluginType = "telegram"
	PluginTypeSlack    PluginType = "slack"
	PluginTypeDiscord  PluginType = "discord"
	PluginTypeLark     PluginType = "lark"
	PluginTypeDingTalk PluginType = "dingtalk"
	PluginTypeWeixin   PluginType = "weixin"
)

// PluginStatus represents the plugin connection state.
type PluginStatus string

const (
	PluginStatusCreated      PluginStatus = "created"
	PluginStatusInitializing PluginStatus = "initializing"
	PluginStatusReady        PluginStatus = "ready"
	PluginStatusStarting     PluginStatus = "starting"
	PluginStatusRunning      PluginStatus = "running"
	PluginStatusStopping     PluginStatus = "stopping"
	PluginStatusStopped      PluginStatus = "stopped"
	PluginStatusError        PluginStatus = "error"
)

// PluginMode represents the plugin runtime mode.
type PluginMode string

const (
	PluginModePolling   PluginMode = "polling"
	PluginModeWebhook   PluginMode = "webhook"
	PluginModeWebsocket PluginMode = "websocket"
)

// ExtensionFieldType represents the supported dynamic UI field types.
type ExtensionFieldType string

const (
	ExtensionFieldTypeText     ExtensionFieldType = "text"
	ExtensionFieldTypePassword ExtensionFieldType = "password"
	ExtensionFieldTypeSelect   ExtensionFieldType = "select"
	ExtensionFieldTypeNumber   ExtensionFieldType = "number"
	ExtensionFieldTypeBoolean  ExtensionFieldType = "boolean"
)

// PluginCredentials stores credentials for built-in and extension plugins.
type PluginCredentials struct {
	Token             *string                   `json:"token,omitempty"`
	AppID             *string                   `json:"appId,omitempty"`
	AppSecret         *string                   `json:"appSecret,omitempty"`
	EncryptKey        *string                   `json:"encryptKey,omitempty"`
	VerificationToken *string                   `json:"verificationToken,omitempty"`
	ClientID          *string                   `json:"clientId,omitempty"`
	ClientSecret      *string                   `json:"clientSecret,omitempty"`
	AccountID         *string                   `json:"accountId,omitempty"`
	BotToken          *string                   `json:"botToken,omitempty"`
	Extra             map[string]PrimitiveValue `json:"-"`
}

// PluginConfigOptions stores per-plugin configuration values.
type PluginConfigOptions struct {
	Mode           *PluginMode               `json:"mode,omitempty"`
	WebhookURL     *string                   `json:"webhookUrl,omitempty"`
	RateLimit      *int64                    `json:"rateLimit,omitempty"`
	RequireMention *bool                     `json:"requireMention,omitempty"`
	Extra          map[string]PrimitiveValue `json:"-"`
}

// ChannelPluginConfig is the plugin configuration stored in the database.
type ChannelPluginConfig struct {
	ID            string               `json:"id"`
	Type          PluginType           `json:"type"`
	Name          string               `json:"name"`
	Enabled       bool                 `json:"enabled"`
	Credentials   *PluginCredentials   `json:"credentials,omitempty"`
	Config        *PluginConfigOptions `json:"config,omitempty"`
	Status        PluginStatus         `json:"status"`
	LastConnected *int64               `json:"lastConnected,omitempty"`
	CreatedAt     int64                `json:"createdAt"`
	UpdatedAt     int64                `json:"updatedAt"`
}

// ExtensionFieldMeta describes an extension-contributed UI field.
type ExtensionFieldMeta struct {
	Key      string             `json:"key"`
	Label    string             `json:"label"`
	Type     ExtensionFieldType `json:"type"`
	Required *bool              `json:"required,omitempty"`
	Options  []string           `json:"options,omitempty"`
	Default  PrimitiveValue     `json:"default,omitempty"`
}

// ExtensionMeta stores extension-provided channel plugin metadata.
type ExtensionMeta struct {
	CredentialFields []ExtensionFieldMeta `json:"credentialFields,omitempty"`
	ConfigFields     []ExtensionFieldMeta `json:"configFields,omitempty"`
	Description      *string              `json:"description,omitempty"`
	ExtensionName    *string              `json:"extensionName,omitempty"`
	Icon             *string              `json:"icon,omitempty"`
}

// ChannelPluginStatus is the plugin status shape used in IPC responses.
type ChannelPluginStatus struct {
	ID            string         `json:"id"`
	Type          PluginType     `json:"type"`
	Name          string         `json:"name"`
	Enabled       bool           `json:"enabled"`
	Connected     bool           `json:"connected"`
	Status        PluginStatus   `json:"status"`
	LastConnected *int64         `json:"lastConnected,omitempty"`
	Error         *string        `json:"error,omitempty"`
	ActiveUsers   int64          `json:"activeUsers"`
	BotUsername   *string        `json:"botUsername,omitempty"`
	HasToken      *bool          `json:"hasToken,omitempty"`
	IsExtension   *bool          `json:"isExtension,omitempty"`
	ExtensionMeta *ExtensionMeta `json:"extensionMeta,omitempty"`
}

// ChannelUser represents an authorized user in the assistant system.
type ChannelUser struct {
	ID             string     `json:"id"`
	PlatformUserID string     `json:"platformUserId"`
	PlatformType   PluginType `json:"platformType"`
	DisplayName    *string    `json:"displayName,omitempty"`
	AuthorizedAt   int64      `json:"authorizedAt"`
	LastActive     *int64     `json:"lastActive,omitempty"`
	SessionID      *string    `json:"sessionId,omitempty"`
}

// ChannelUserRow is the database row shape for assistant users.
type ChannelUserRow struct {
	ID             string     `json:"id"`
	PlatformUserID string     `json:"platform_user_id"`
	PlatformType   PluginType `json:"platform_type"`
	DisplayName    *string    `json:"display_name,omitempty"`
	AuthorizedAt   int64      `json:"authorized_at"`
	LastActive     *int64     `json:"last_active,omitempty"`
	SessionID      *string    `json:"session_id,omitempty"`
}

// ChannelAgentType represents supported agent backends for channel sessions.
type ChannelAgentType string

const (
	ChannelAgentTypeGemini          ChannelAgentType = "gemini"
	ChannelAgentTypeACP             ChannelAgentType = "acp"
	ChannelAgentTypeCodex           ChannelAgentType = "codex"
	ChannelAgentTypeOpenClawGateway ChannelAgentType = "openclaw-gateway"
)

// ChannelSession represents a user session in the assistant system.
type ChannelSession struct {
	ID             string           `json:"id"`
	UserID         string           `json:"userId"`
	AgentType      ChannelAgentType `json:"agentType"`
	ConversationID *string          `json:"conversationId,omitempty"`
	Workspace      *string          `json:"workspace,omitempty"`
	ChatID         *string          `json:"chatId,omitempty"`
	CreatedAt      int64            `json:"createdAt"`
	LastActivity   int64            `json:"lastActivity"`
}

// ChannelSessionRow is the database row shape for assistant sessions.
type ChannelSessionRow struct {
	ID             string           `json:"id"`
	UserID         string           `json:"user_id"`
	AgentType      ChannelAgentType `json:"agent_type"`
	ConversationID *string          `json:"conversation_id,omitempty"`
	Workspace      *string          `json:"workspace,omitempty"`
	ChatID         *string          `json:"chat_id,omitempty"`
	CreatedAt      int64            `json:"created_at"`
	LastActivity   int64            `json:"last_activity"`
}

// PairingStatus represents the pairing request state.
type PairingStatus string

const (
	PairingStatusPending  PairingStatus = "pending"
	PairingStatusApproved PairingStatus = "approved"
	PairingStatusRejected PairingStatus = "rejected"
	PairingStatusExpired  PairingStatus = "expired"
)

// ChannelPairingRequest represents a pending pairing request.
type ChannelPairingRequest struct {
	Code           string        `json:"code"`
	PlatformUserID string        `json:"platformUserId"`
	PlatformType   PluginType    `json:"platformType"`
	DisplayName    *string       `json:"displayName,omitempty"`
	RequestedAt    int64         `json:"requestedAt"`
	ExpiresAt      int64         `json:"expiresAt"`
	Status         PairingStatus `json:"status"`
}

// ChannelPairingCodeRow is the database row shape for pairing codes.
type ChannelPairingCodeRow struct {
	Code           string        `json:"code"`
	PlatformUserID string        `json:"platform_user_id"`
	PlatformType   PluginType    `json:"platform_type"`
	DisplayName    *string       `json:"display_name,omitempty"`
	RequestedAt    int64         `json:"requested_at"`
	ExpiresAt      int64         `json:"expires_at"`
	Status         PairingStatus `json:"status"`
}

// MessageContentType represents content types for unified messages.
type MessageContentType string

const (
	MessageContentTypeText     MessageContentType = "text"
	MessageContentTypePhoto    MessageContentType = "photo"
	MessageContentTypeDocument MessageContentType = "document"
	MessageContentTypeVoice    MessageContentType = "voice"
	MessageContentTypeAudio    MessageContentType = "audio"
	MessageContentTypeVideo    MessageContentType = "video"
	MessageContentTypeSticker  MessageContentType = "sticker"
	MessageContentTypeAction   MessageContentType = "action"
	MessageContentTypeCommand  MessageContentType = "command"
)

// UnifiedUser represents normalized user information across platforms.
type UnifiedUser struct {
	ID          string  `json:"id"`
	Username    *string `json:"username,omitempty"`
	DisplayName string  `json:"displayName"`
	AvatarURL   *string `json:"avatarUrl,omitempty"`
}

// AttachmentType represents supported attachment kinds for unified messages.
type AttachmentType string

const (
	AttachmentTypePhoto    AttachmentType = "photo"
	AttachmentTypeDocument AttachmentType = "document"
	AttachmentTypeVoice    AttachmentType = "voice"
	AttachmentTypeAudio    AttachmentType = "audio"
	AttachmentTypeVideo    AttachmentType = "video"
	AttachmentTypeSticker  AttachmentType = "sticker"
)

// UnifiedAttachment represents normalized attachment metadata.
type UnifiedAttachment struct {
	Type     AttachmentType `json:"type"`
	FileID   string         `json:"fileId"`
	FileName *string        `json:"fileName,omitempty"`
	MimeType *string        `json:"mimeType,omitempty"`
	Size     *int64         `json:"size,omitempty"`
	Duration *int64         `json:"duration,omitempty"`
}

// UnifiedMessageContent represents normalized message content.
type UnifiedMessageContent struct {
	Type        MessageContentType  `json:"type"`
	Text        string              `json:"text"`
	Attachments []UnifiedAttachment `json:"attachments,omitempty"`
}

// ActionCategory represents the action category.
type ActionCategory string

const (
	ActionCategoryPlatform ActionCategory = "platform"
	ActionCategorySystem   ActionCategory = "system"
	ActionCategoryChat     ActionCategory = "chat"
)

// MessageAction represents a unified action attached to a message.
type MessageAction struct {
	Type   ActionCategory    `json:"type"`
	Name   string            `json:"name"`
	Params map[string]string `json:"params,omitempty"`
}

// UnifiedIncomingMessage represents an incoming platform message.
type UnifiedIncomingMessage struct {
	ID               string                `json:"id"`
	Platform         PluginType            `json:"platform"`
	ChatID           string                `json:"chatId"`
	User             UnifiedUser           `json:"user"`
	Content          UnifiedMessageContent `json:"content"`
	Timestamp        int64                 `json:"timestamp"`
	ReplyToMessageID *string               `json:"replyToMessageId,omitempty"`
	Action           *MessageAction        `json:"action,omitempty"`
	Raw              any                   `json:"raw,omitempty"`
}

// MessageParseMode represents outgoing parse behavior for action responses.
type MessageParseMode string

const (
	MessageParseModePlain    MessageParseMode = "plain"
	MessageParseModeMarkdown MessageParseMode = "markdown"
	MessageParseModeHTML     MessageParseMode = "html"
)

// ActionButton represents an inline keyboard button.
type ActionButton struct {
	Label  string            `json:"label"`
	Action string            `json:"action"`
	Params map[string]string `json:"params,omitempty"`
}

// ChannelMediaActionType represents a media action kind.
type ChannelMediaActionType string

const (
	ChannelMediaActionTypeImage ChannelMediaActionType = "image"
	ChannelMediaActionTypeFile  ChannelMediaActionType = "file"
)

// ChannelMediaAction represents a media payload attached to an outgoing message.
type ChannelMediaAction struct {
	Type     ChannelMediaActionType `json:"type"`
	Path     string                 `json:"path"`
	FileName *string                `json:"fileName,omitempty"`
	Caption  *string                `json:"caption,omitempty"`
}

// UnifiedOutgoingMessageType represents outgoing platform message kinds.
type UnifiedOutgoingMessageType string

const (
	UnifiedOutgoingMessageTypeText    UnifiedOutgoingMessageType = "text"
	UnifiedOutgoingMessageTypeImage   UnifiedOutgoingMessageType = "image"
	UnifiedOutgoingMessageTypeFile    UnifiedOutgoingMessageType = "file"
	UnifiedOutgoingMessageTypeButtons UnifiedOutgoingMessageType = "buttons"
)

// OutgoingParseMode represents platform-specific rich text parse modes.
type OutgoingParseMode string

const (
	OutgoingParseModeHTML       OutgoingParseMode = "HTML"
	OutgoingParseModeMarkdownV2 OutgoingParseMode = "MarkdownV2"
	OutgoingParseModeMarkdown   OutgoingParseMode = "Markdown"
)

// UnifiedOutgoingMessage represents an outgoing system message.
type UnifiedOutgoingMessage struct {
	Type             UnifiedOutgoingMessageType `json:"type"`
	Text             *string                    `json:"text,omitempty"`
	ParseMode        *OutgoingParseMode         `json:"parseMode,omitempty"`
	Buttons          [][]ActionButton           `json:"buttons,omitempty"`
	Keyboard         [][]ActionButton           `json:"keyboard,omitempty"`
	ReplyMarkup      any                        `json:"replyMarkup,omitempty"`
	ImageURL         *string                    `json:"imageUrl,omitempty"`
	FileURL          *string                    `json:"fileUrl,omitempty"`
	FileName         *string                    `json:"fileName,omitempty"`
	MediaActions     []ChannelMediaAction       `json:"mediaActions,omitempty"`
	ReplyToMessageID *string                    `json:"replyToMessageId,omitempty"`
	Silent           *bool                      `json:"silent,omitempty"`
}

// BotInfo represents bot identity data for display.
type BotInfo struct {
	ID          string  `json:"id"`
	Username    *string `json:"username,omitempty"`
	DisplayName string  `json:"displayName"`
}

// UnifiedActionContext stores normalized action context.
type UnifiedActionContext struct {
	Platform  PluginType `json:"platform"`
	UserID    string     `json:"userId"`
	ChatID    string     `json:"chatId"`
	MessageID *string    `json:"messageId,omitempty"`
	SessionID *string    `json:"sessionId,omitempty"`
}

// UnifiedAction represents a normalized action request.
type UnifiedAction struct {
	Action   string               `json:"action"`
	Category ActionCategory       `json:"category"`
	Params   map[string]string    `json:"params,omitempty"`
	Context  UnifiedActionContext `json:"context"`
}

// ActionResponseBehavior represents how an action result should be delivered.
type ActionResponseBehavior string

const (
	ActionResponseBehaviorSend   ActionResponseBehavior = "send"
	ActionResponseBehaviorEdit   ActionResponseBehavior = "edit"
	ActionResponseBehaviorAnswer ActionResponseBehavior = "answer"
)

// ActionResponse represents a normalized action response payload.
type ActionResponse struct {
	Text          *string                `json:"text,omitempty"`
	ParseMode     *MessageParseMode      `json:"parseMode,omitempty"`
	Buttons       [][]ActionButton       `json:"buttons,omitempty"`
	Keyboard      [][]ActionButton       `json:"keyboard,omitempty"`
	Behavior      ActionResponseBehavior `json:"behavior"`
	Toast         *string                `json:"toast,omitempty"`
	EditMessageID *string                `json:"editMessageId,omitempty"`
}

// AgentResponseType represents response events emitted by the agent.
type AgentResponseType string

const (
	AgentResponseTypeText        AgentResponseType = "text"
	AgentResponseTypeStreamStart AgentResponseType = "stream_start"
	AgentResponseTypeStreamChunk AgentResponseType = "stream_chunk"
	AgentResponseTypeStreamEnd   AgentResponseType = "stream_end"
	AgentResponseTypeError       AgentResponseType = "error"
)

// AgentResponseError stores structured agent error information.
type AgentResponseError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// AgentResponseMetadata stores optional usage metadata for agent responses.
type AgentResponseMetadata struct {
	Model      *string `json:"model,omitempty"`
	TokensUsed *int64  `json:"tokensUsed,omitempty"`
	Duration   *int64  `json:"duration,omitempty"`
}

// AgentResponse represents a normalized agent response payload.
type AgentResponse struct {
	Type             AgentResponseType      `json:"type"`
	Text             *string                `json:"text,omitempty"`
	Chunk            *string                `json:"chunk,omitempty"`
	Error            *AgentResponseError    `json:"error,omitempty"`
	Metadata         *AgentResponseMetadata `json:"metadata,omitempty"`
	SuggestedActions []ActionButton         `json:"suggestedActions,omitempty"`
}

// ChannelPlatform represents model configuration platforms for channels.
type ChannelPlatform string

const (
	ChannelPlatformTelegram ChannelPlatform = "telegram"
	ChannelPlatformLark     ChannelPlatform = "lark"
	ChannelPlatformDingTalk ChannelPlatform = "dingtalk"
	ChannelPlatformWeixin   ChannelPlatform = "weixin"
)

// ChannelConvTypeResolution stores the conversation type derived from a backend.
type ChannelConvTypeResolution struct {
	ConvType    string  `json:"convType"`
	ConvBackend *string `json:"convBackend,omitempty"`
}

// HasPluginCredentials checks whether a plugin has valid credentials configured.
func HasPluginCredentials(pluginType PluginType, credentials *PluginCredentials) bool {
	if credentials == nil {
		return false
	}

	switch pluginType {
	case PluginTypeLark:
		return isNonEmptyStringPtr(credentials.AppID) && isNonEmptyStringPtr(credentials.AppSecret)
	case PluginTypeDingTalk:
		return isNonEmptyStringPtr(credentials.ClientID) && isNonEmptyStringPtr(credentials.ClientSecret)
	case PluginTypeTelegram:
		return isNonEmptyStringPtr(credentials.Token)
	case PluginTypeWeixin:
		return isNonEmptyStringPtr(credentials.AccountID) && isNonEmptyStringPtr(credentials.BotToken)
	default:
		return hasAnyCredentialValue(credentials)
	}
}

// RowToChannelUser converts a database row to a ChannelUser.
func RowToChannelUser(row ChannelUserRow) ChannelUser {
	return ChannelUser{
		ID:             row.ID,
		PlatformUserID: row.PlatformUserID,
		PlatformType:   row.PlatformType,
		DisplayName:    cloneStringPtr(row.DisplayName),
		AuthorizedAt:   row.AuthorizedAt,
		LastActive:     cloneInt64Ptr(row.LastActive),
		SessionID:      cloneStringPtr(row.SessionID),
	}
}

// ChannelUserToRow converts a ChannelUser to a database row.
func ChannelUserToRow(user ChannelUser) ChannelUserRow {
	return ChannelUserRow{
		ID:             user.ID,
		PlatformUserID: user.PlatformUserID,
		PlatformType:   user.PlatformType,
		DisplayName:    cloneStringPtr(user.DisplayName),
		AuthorizedAt:   user.AuthorizedAt,
		LastActive:     cloneInt64Ptr(user.LastActive),
		SessionID:      cloneStringPtr(user.SessionID),
	}
}

// RowToChannelSession converts a database row to a ChannelSession.
func RowToChannelSession(row ChannelSessionRow) ChannelSession {
	return ChannelSession{
		ID:             row.ID,
		UserID:         row.UserID,
		AgentType:      row.AgentType,
		ConversationID: cloneStringPtr(row.ConversationID),
		Workspace:      cloneStringPtr(row.Workspace),
		ChatID:         cloneStringPtr(row.ChatID),
		CreatedAt:      row.CreatedAt,
		LastActivity:   row.LastActivity,
	}
}

// ChannelSessionToRow converts a ChannelSession to a database row.
func ChannelSessionToRow(session ChannelSession) ChannelSessionRow {
	return ChannelSessionRow{
		ID:             session.ID,
		UserID:         session.UserID,
		AgentType:      session.AgentType,
		ConversationID: cloneStringPtr(session.ConversationID),
		Workspace:      cloneStringPtr(session.Workspace),
		ChatID:         cloneStringPtr(session.ChatID),
		CreatedAt:      session.CreatedAt,
		LastActivity:   session.LastActivity,
	}
}

// RowToPairingRequest converts a database row to a ChannelPairingRequest.
func RowToPairingRequest(row ChannelPairingCodeRow) ChannelPairingRequest {
	return ChannelPairingRequest{
		Code:           row.Code,
		PlatformUserID: row.PlatformUserID,
		PlatformType:   row.PlatformType,
		DisplayName:    cloneStringPtr(row.DisplayName),
		RequestedAt:    row.RequestedAt,
		ExpiresAt:      row.ExpiresAt,
		Status:         row.Status,
	}
}

// PairingRequestToRow converts a ChannelPairingRequest to a database row.
func PairingRequestToRow(request ChannelPairingRequest) ChannelPairingCodeRow {
	return ChannelPairingCodeRow{
		Code:           request.Code,
		PlatformUserID: request.PlatformUserID,
		PlatformType:   request.PlatformType,
		DisplayName:    cloneStringPtr(request.DisplayName),
		RequestedAt:    request.RequestedAt,
		ExpiresAt:      request.ExpiresAt,
		Status:         request.Status,
	}
}

// IsBuiltinChannelPlatform reports whether a string is a known built-in channel platform.
func IsBuiltinChannelPlatform(value string) bool {
	switch ChannelPlatform(value) {
	case ChannelPlatformTelegram, ChannelPlatformLark, ChannelPlatformDingTalk, ChannelPlatformWeixin:
		return true
	default:
		return false
	}
}

// IsChannelPlatform reports whether the value is a valid channel platform.
func IsChannelPlatform(value string) bool {
	return value != ""
}

// ResolveChannelConvType resolves a backend string to conversation type metadata.
func ResolveChannelConvType(backend string) ChannelConvTypeResolution {
	switch backend {
	case string(ChannelAgentTypeCodex):
		return ChannelConvTypeResolution{ConvType: string(ChannelAgentTypeCodex)}
	case string(ChannelAgentTypeGemini):
		return ChannelConvTypeResolution{ConvType: string(ChannelAgentTypeGemini)}
	case string(ChannelAgentTypeOpenClawGateway):
		return ChannelConvTypeResolution{ConvType: string(ChannelAgentTypeOpenClawGateway)}
	default:
		return ChannelConvTypeResolution{
			ConvType:    string(ChannelAgentTypeACP),
			ConvBackend: stringPtr(backend),
		}
	}
}

// GetChannelConversationName builds a structured conversation name for a channel platform.
func GetChannelConversationName(platform string, channelType *string, backend *string, chatID *string) string {
	shortPlatform := map[string]string{
		string(ChannelPlatformTelegram): "tg",
		string(ChannelPlatformDingTalk): "ding",
		string(ChannelPlatformWeixin):   "wx",
	}

	parts := []string{firstNonEmptyString(shortPlatform[platform], platform)}

	if isNonEmptyStringPtr(channelType) {
		parts = append(parts, *channelType)
	}

	if isNonEmptyStringPtr(channelType) && *channelType == string(ChannelAgentTypeACP) && isNonEmptyStringPtr(backend) {
		parts = append(parts, *backend)
	}

	if isNonEmptyStringPtr(chatID) {
		parts = append(parts, firstRunes(*chatID, 8))
	}

	return strings.Join(parts, "-")
}

func hasAnyCredentialValue(credentials *PluginCredentials) bool {
	if credentials == nil {
		return false
	}

	knownValues := []PrimitiveValue{
		derefStringPtr(credentials.Token),
		derefStringPtr(credentials.AppID),
		derefStringPtr(credentials.AppSecret),
		derefStringPtr(credentials.EncryptKey),
		derefStringPtr(credentials.VerificationToken),
		derefStringPtr(credentials.ClientID),
		derefStringPtr(credentials.ClientSecret),
		derefStringPtr(credentials.AccountID),
		derefStringPtr(credentials.BotToken),
	}

	for _, value := range knownValues {
		if isNonEmptyPrimitiveValue(value) {
			return true
		}
	}

	for _, value := range credentials.Extra {
		if isNonEmptyPrimitiveValue(value) {
			return true
		}
	}

	return false
}

func isNonEmptyPrimitiveValue(value PrimitiveValue) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case string:
		return typed != ""
	case *string:
		return isNonEmptyStringPtr(typed)
	case bool:
		return true
	case *bool:
		return typed != nil
	case int:
		return true
	case int8:
		return true
	case int16:
		return true
	case int32:
		return true
	case int64:
		return true
	case uint:
		return true
	case uint8:
		return true
	case uint16:
		return true
	case uint32:
		return true
	case uint64:
		return true
	case float32:
		return true
	case float64:
		return true
	default:
		return true
	}
}

func isNonEmptyStringPtr(value *string) bool {
	return value != nil && *value != ""
}

func cloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	return stringPtr(*value)
}

func cloneInt64Ptr(value *int64) *int64 {
	if value == nil {
		return nil
	}

	return int64Ptr(*value)
}

func derefStringPtr(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func stringPtr(value string) *string {
	return &value
}

func int64Ptr(value int64) *int64 {
	return &value
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}

	return ""
}

func firstRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}

	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}

	return string(runes[:limit])
}
