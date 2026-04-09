/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package worker

// MainToWorkerMessageType mirrors the literal message types accepted by the
// worker runtime in src/process/worker/WorkerProtocol.ts.
type MainToWorkerMessageType string

const (
	MainToWorkerMessageTypeStart       MainToWorkerMessageType = "start"
	MainToWorkerMessageTypeStopStream  MainToWorkerMessageType = "stop.stream"
	MainToWorkerMessageTypeSendMessage MainToWorkerMessageType = "send.message"
)

// MainToWorkerMessage mirrors:
//
//	| { type: 'start'; data: unknown }
//	| { type: 'stop.stream'; data: Record<string, never> }
//	| { type: 'send.message'; data: unknown }
type MainToWorkerMessage struct {
	Type MainToWorkerMessageType `json:"type"`
	Data any                     `json:"data"`
}

// WorkerToMainEventType mirrors the known literal event types documented in
// src/process/worker/WorkerProtocol.ts. The event payload still accepts
// arbitrary strings to support agent-specific extensions such as
// "gemini.message" and "acp.message".
type WorkerToMainEventType string

const (
	WorkerToMainEventTypeComplete WorkerToMainEventType = "complete"
	WorkerToMainEventTypeError    WorkerToMainEventType = "error"
)

// WorkerToMainEvent mirrors:
//
//	| { type: 'complete'; data: unknown }
//	| { type: 'error'; data: unknown }
//	| { type: string; data: unknown; pipeId?: string }
type WorkerToMainEvent struct {
	Type   string `json:"type"`
	Data   any    `json:"data"`
	PipeID string `json:"pipeId,omitempty"`
}
