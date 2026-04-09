/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package database

import (
	"fmt"
	"log"
	"sync"
	"time"
)

// StreamBufferMode mirrors the per-buffer update mode in the TS implementation.
type StreamBufferMode string

const (
	streamBufferModeAccumulate StreamBufferMode = "accumulate"
	streamBufferModeReplace    StreamBufferMode = "replace"
)

// StreamBuffer mirrors the in-memory streaming aggregation state.
type StreamBuffer struct {
	MessageID      string
	ConversationID string
	CurrentContent string
	ChunkCount     int
	LastDBUpdate   int64
	UpdateTimer    *time.Timer
	Mode           StreamBufferMode
}

// StreamingConfig mirrors the optional TS constructor config.
type StreamingConfig struct {
	UpdateInterval *time.Duration
	ChunkBatchSize *int
}

type streamingMessageBufferQueryResult struct {
	Success bool
	Data    TMessage
	Error   *string
}

type streamingMessageBufferMutationResult struct {
	Success bool
	Error   *string
}

// streamingMessageBufferDatabase mirrors the minimal database surface directly
// consumed by this file.
type streamingMessageBufferDatabase interface {
	GetMessageByMsgID(conversationID string, msgID string, messageType TMessageType) streamingMessageBufferQueryResult
	UpdateMessage(messageID string, message TMessage) streamingMessageBufferMutationResult
	InsertMessage(message TMessage) streamingMessageBufferMutationResult
}

// streamingMessageBufferRuntime wires process/services/database/export.GetDatabase()
// without implementing that dependency locally in this file.
type streamingMessageBufferRuntime interface {
	GetDatabase() (streamingMessageBufferDatabase, error)
}

type streamingMessageBufferTextContent struct {
	Content string `json:"content"`
}

var (
	streamingMessageBufferRuntimeMu  sync.RWMutex
	streamingMessageBufferRuntimeRef streamingMessageBufferRuntime
)

// RegisterStreamingMessageBufferRuntime wires the external database runtime for
// StreamingMessageBuffer.
func RegisterStreamingMessageBufferRuntime(runtime streamingMessageBufferRuntime) {
	streamingMessageBufferRuntimeMu.Lock()
	streamingMessageBufferRuntimeRef = runtime
	streamingMessageBufferRuntimeMu.Unlock()
}

func currentStreamingMessageBufferRuntime() streamingMessageBufferRuntime {
	streamingMessageBufferRuntimeMu.RLock()
	defer streamingMessageBufferRuntimeMu.RUnlock()

	return streamingMessageBufferRuntimeRef
}

func currentStreamingMessageBufferDatabase() (streamingMessageBufferDatabase, error) {
	runtime := currentStreamingMessageBufferRuntime()
	if runtime == nil {
		return nil, fmt.Errorf(
			"TODO(refactor-go): wire process/services/database/export.GetDatabase() for StreamingMessageBuffer",
		)
	}

	return runtime.GetDatabase()
}

// StreamingMessageBuffer mirrors the TS streaming buffer manager.
type StreamingMessageBuffer struct {
	mu             sync.Mutex
	buffers        map[string]*StreamBuffer
	updateInterval time.Duration
	chunkBatchSize int
}

// NewStreamingMessageBuffer creates a new streaming buffer manager.
func NewStreamingMessageBuffer(config *StreamingConfig) *StreamingMessageBuffer {
	buffer := &StreamingMessageBuffer{
		buffers:        make(map[string]*StreamBuffer),
		updateInterval: 300 * time.Millisecond,
		chunkBatchSize: 20,
	}

	if config != nil {
		if config.UpdateInterval != nil {
			buffer.updateInterval = *config.UpdateInterval
		}
		if config.ChunkBatchSize != nil {
			buffer.chunkBatchSize = *config.ChunkBatchSize
		}
	}

	return buffer
}

// Append mirrors append() in the TS implementation.
func (manager *StreamingMessageBuffer) Append(
	id string,
	messageID string,
	conversationID string,
	chunk string,
	mode StreamBufferMode,
) {
	now := time.Now().UnixMilli()

	manager.mu.Lock()

	buffer := manager.buffers[messageID]
	if buffer == nil {
		buffer = &StreamBuffer{
			MessageID:      messageID,
			ConversationID: conversationID,
			CurrentContent: chunk,
			ChunkCount:     1,
			LastDBUpdate:   now,
			Mode:           mode,
		}
		manager.buffers[messageID] = buffer
	} else {
		if buffer.Mode == streamBufferModeAccumulate {
			buffer.CurrentContent += chunk
		} else {
			buffer.CurrentContent = chunk
		}
		buffer.ChunkCount++
	}

	if buffer.UpdateTimer != nil {
		buffer.UpdateTimer.Stop()
		buffer.UpdateTimer = nil
	}

	shouldUpdate := buffer.ChunkCount%manager.chunkBatchSize == 0 ||
		now-buffer.LastDBUpdate > manager.updateInterval.Milliseconds()

	if shouldUpdate {
		manager.mu.Unlock()
		manager.flushBuffer(id, messageID, false)
		return
	}

	var timer *time.Timer
	timer = time.AfterFunc(manager.updateInterval, func() {
		manager.flushScheduledBuffer(id, messageID, timer)
	})
	buffer.UpdateTimer = timer

	manager.mu.Unlock()
}

func (manager *StreamingMessageBuffer) flushScheduledBuffer(
	id string,
	messageID string,
	timer *time.Timer,
) {
	manager.mu.Lock()

	buffer := manager.buffers[messageID]
	if buffer == nil || buffer.UpdateTimer != timer {
		manager.mu.Unlock()
		return
	}

	buffer.UpdateTimer = nil
	manager.mu.Unlock()

	manager.flushBuffer(id, messageID, false)
}

func (manager *StreamingMessageBuffer) flushBuffer(
	id string,
	messageID string,
	clearBuffer bool,
) {
	manager.mu.Lock()

	buffer := manager.buffers[messageID]
	if buffer == nil {
		manager.mu.Unlock()
		return
	}

	snapshot := StreamBuffer{
		MessageID:      buffer.MessageID,
		ConversationID: buffer.ConversationID,
		CurrentContent: buffer.CurrentContent,
		ChunkCount:     buffer.ChunkCount,
		LastDBUpdate:   buffer.LastDBUpdate,
		Mode:           buffer.Mode,
	}

	manager.mu.Unlock()

	db, err := currentStreamingMessageBufferDatabase()
	if err != nil {
		log.Printf("[StreamingBuffer] Failed to flush buffer for %s: %v", messageID, err)
		return
	}

	createdAt := time.Now().UnixMilli()
	message := &IMessage[streamingMessageBufferTextContent]{
		IMessageBase: IMessageBase{
			ID:             id,
			MsgID:          ptr(messageID),
			ConversationID: snapshot.ConversationID,
			Type:           TMessageType("text"),
			CreatedAt:      ptr(createdAt),
			Status:         ptr(MessageStatus("pending")),
			Position:       ptr(MessagePosition("left")),
		},
		Content: streamingMessageBufferTextContent{
			Content: snapshot.CurrentContent,
		},
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[StreamingBuffer] Failed to flush buffer for %s: %v", messageID, recovered)
		}
	}()

	existing := db.GetMessageByMsgID(snapshot.ConversationID, messageID, TMessageType("text"))

	if existing.Success && existing.Data != nil && existing.Data.GetBase() != nil {
		db.UpdateMessage(existing.Data.GetBase().ID, message)
	} else {
		db.InsertMessage(message)
	}

	manager.mu.Lock()
	defer manager.mu.Unlock()

	currentBuffer := manager.buffers[messageID]
	if currentBuffer == nil {
		return
	}

	currentBuffer.LastDBUpdate = time.Now().UnixMilli()

	if clearBuffer {
		if currentBuffer.UpdateTimer != nil {
			currentBuffer.UpdateTimer.Stop()
			currentBuffer.UpdateTimer = nil
		}
		delete(manager.buffers, messageID)
	}
}

// streamingBuffer mirrors the exported TS singleton instance.
var streamingBuffer = NewStreamingMessageBuffer(nil)
