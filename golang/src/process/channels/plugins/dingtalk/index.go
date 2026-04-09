/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

// Package dingtalk provides DingTalk channel plugin implementation.
//
// This package exports the following types and functions:
//
// Types:
//   - DingTalkPlugin: The main plugin struct
//   - TokenCache: Access token cache structure
//   - AICardSession: AI Card session tracking
//   - DWClientDownStream: DingTalk Stream message structure
//   - MenuAction: Menu button action
//   - DingTalkStreamMessage: Stream callback message data
//   - DingTalkButton: Card button structure
//   - DingTalkCard: Action card structure
//   - AgentDisplayInfo: Agent info for card display
//   - SessionInfo: Session information
//   - ToolOption: Tool confirmation option
//   - DingTalkContentType: Content type enum
//   - DingTalkSendParams: Send parameters
//   - ChatIdInfo: Parsed chat ID info
//   - AtUser: Mentioned user
//   - TextContent: Text message content
//   - RichTextItem: Rich text item
//   - RichText: Rich text content
//   - PictureContent: Picture message content
//   - AudioContent: Audio message content
//   - VideoContent: Video message content
//   - FileContent: File message content
//   - CardPrivateData: Card private data
//   - CardActionContent: Card action content
//   - DingTalkCardActionData: Card action callback data
//
// Functions:
//   - NewDingTalkPlugin(): Creates a new plugin instance
//   - TestConnection(): Tests DingTalk API connection
//   - EncodeChatId(): Encodes chat ID
//   - ParseChatId(): Parses encoded chat ID
//   - ToUnifiedIncomingMessage(): Converts to unified message
//   - ToUnifiedUser(): Converts to unified user
//   - ExtractMessageContent(): Extracts message content
//   - ToDingTalkSendParams(): Converts to send params
//   - BuildActionCard(): Builds action card
//   - ConvertHtmlToDingTalkMarkdown(): Converts HTML to markdown
//   - EscapeDingTalkMarkdown(): Escapes markdown characters
//   - SplitMessage(): Splits long messages
//   - BuildCardActionValue(): Builds card action value
//   - MapToActionCategory(): Maps action prefix to category
//   - ExtractCardAction(): Extracts card action
//   - CreateMainMenuCard(): Creates main menu card
//   - CreatePairingCard(): Creates pairing card
//   - CreatePairingStatusCard(): Creates pairing status card
//   - CreatePairingHelpCard(): Creates pairing help card
//   - CreateAgentSelectionCard(): Creates agent selection card
//   - CreateSessionStatusCard(): Creates session status card
//   - CreateHelpCard(): Creates help card
//   - CreateFeaturesCard(): Creates features card
//   - CreatePairingGuideCard(): Creates pairing guide card
//   - CreateTipsCard(): Creates tips card
//   - CreateResponseActionsCard(): Creates response actions card
//   - CreateErrorRecoveryCard(): Creates error recovery card
//   - CreateToolConfirmationCard(): Creates tool confirmation card
//   - CreateSettingsCard(): Creates settings card
//   - CreateTextCard(): Creates text card
//
// Constants:
//   - EventCacheTTL: Event cache TTL (5 minutes)
//   - EventCacheCleanupInterval: Cleanup interval (1 minute)
//   - DingTalkAPIBase: API base URL
//   - AICardTemplateID: AI Card template ID
//   - AICardStatusProcessing: Status "1"
//   - AICardStatusInputing: Status "2"
//   - AICardStatusFinished: Status "3"
//   - AICardStatusFailed: Status "5"
//   - DingTalkContentTypeText: "text"
//   - DingTalkContentTypeMarkdown: "markdown"
//   - DingTalkContentTypeActionCard: "actionCard"
//   - DingTalkMessageLimit: 4000
//   - EventAckSuccess: "SUCCESS"
//   - EventAckFail: "FAIL"
package dingtalk
