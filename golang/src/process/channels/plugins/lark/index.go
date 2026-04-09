/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

// Package lark provides the Lark channel plugin implementation.
//
// This package exports the following capability groups:
//
// Plugin:
//   - LarkPlugin: The main plugin struct
//   - NewLarkPlugin(): Creates a new plugin instance
//   - TestConnection(): Tests Lark API connection
//
// Adapter:
//   - ToUnifiedIncomingMessage(): Converts Lark events to unified messages
//   - ToUnifiedUser(): Converts Lark sender data to unified user info
//   - ExtractCardAction(): Extracts unified actions from card callbacks
//   - ToLarkSendParams(): Converts unified outgoing messages to Lark send params
//   - ConvertHtmlToLarkMarkdown(): Converts HTML to Lark markdown
//   - EscapeLarkMarkdown(): Escapes Lark markdown text
//   - SplitMessage(): Splits long Lark messages
//   - BuildCardActionValue(): Builds card action payload values
//
// Cards:
//   - CreateMainMenuCard(): Creates the main menu card
//   - CreatePairingCard(): Creates the pairing card
//   - CreatePairingStatusCard(): Creates the pairing status card
//   - CreatePairingHelpCard(): Creates the pairing help card
//   - CreateAgentSelectionCard(): Creates the agent selection card
//   - CreateSessionStatusCard(): Creates the session status card
//   - CreateHelpCard(): Creates the help card
//   - CreateFeaturesCard(): Creates the features card
//   - CreatePairingGuideCard(): Creates the pairing guide card
//   - CreateTipsCard(): Creates the tips card
//   - CreateResponseActionsCard(): Creates the response actions card
//   - CreateErrorRecoveryCard(): Creates the error recovery card
//   - CreateToolConfirmationCard(): Creates the tool confirmation card
//   - CreateConfirmationCard(): Creates a generic confirmation card
//   - CreateSettingsCard(): Creates the settings card
//   - CreateTextCard(): Creates a plain text card
//   - ParseCardButtonValue(): Parses card button values
package lark
