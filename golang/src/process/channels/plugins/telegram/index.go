/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

// Package telegram provides the Telegram channel plugin implementation.
//
// This package exports the following capability groups:
//
// Plugin:
//   - TelegramPlugin: The main plugin struct
//   - NewTelegramPlugin(): Creates a new plugin instance
//   - TestConnection(): Tests Telegram bot connection
//
// Adapter:
//   - ToUnifiedIncomingMessage(): Converts Telegram context to unified message
//   - ToUnifiedUser(): Converts Telegram user to unified user
//   - ToTelegramSendParams(): Converts unified outgoing messages to Telegram send params
//   - EscapeHTML(): Escapes Telegram HTML content
//   - EscapeMarkdownV2(): Escapes Telegram MarkdownV2 content
//   - MarkdownToTelegramHTML(): Converts markdown to Telegram HTML
//   - SplitMessage(): Splits long Telegram messages
//   - ParseCallbackData(): Parses callback query data
//   - BuildCallbackData(): Builds callback query data
//
// Keyboards:
//   - CreateMainMenuKeyboard(): Creates the main menu reply keyboard
//   - CreatePairingKeyboard(): Creates the pairing reply keyboard
//   - CreateAgentSelectionKeyboard(): Creates the agent selection inline keyboard
//   - CreateResponseActionsKeyboard(): Creates the response actions keyboard
//   - CreatePairingCodeKeyboard(): Creates the pairing code keyboard
//   - CreatePairingStatusKeyboard(): Creates the pairing status keyboard
//   - CreateConfirmationKeyboard(): Creates a generic confirmation keyboard
//   - CreateSessionControlKeyboard(): Creates the session control keyboard
//   - CreateHelpKeyboard(): Creates the help keyboard
//   - CreateErrorRecoveryKeyboard(): Creates the error recovery keyboard
//   - CreateToolConfirmationKeyboard(): Creates the tool confirmation keyboard
//   - RemoveKeyboard(): Builds reply keyboard removal markup
//   - MatchAction(): Matches callback action prefixes
//   - ExtractAction(): Extracts callback action
//   - ExtractCategory(): Extracts callback category
package telegram
