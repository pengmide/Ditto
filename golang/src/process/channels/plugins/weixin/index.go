/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

// Package weixin provides the Weixin channel plugin implementation.
//
// This package exports the following capability groups:
//
// Plugin:
//   - WeixinPlugin: The main plugin struct
//   - NewWeixinPlugin(): Creates a new plugin instance
//   - TestConnection(): Tests persisted Weixin connectivity state
//
// Adapter:
//   - ToUnifiedIncomingMessage(): Converts monitor requests to unified messages
//   - StripHtml(): Converts outgoing HTML content to plain Weixin-safe text
//
// Monitor:
//   - StartMonitor(): Starts the Weixin message monitor
//   - WeixinAgent: Agent callback contract used by the monitor
//   - MonitorOptions: Monitor configuration
//   - WeixinChatResponse: Monitor response payload
//
// Login:
//   - StartLogin(): Starts the Weixin login flow
//   - LoginCallbacks: Login callback hooks
//   - LoginHandle: Login lifecycle handle
//   - LoginDoneResult: Login completion payload
//
// Typing:
//   - NewTypingManager(): Creates the typing state manager
//   - TypingManager: Typing indicator manager
//   - TypingManagerOpts: Typing manager configuration
package weixin
