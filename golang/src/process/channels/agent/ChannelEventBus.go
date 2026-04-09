/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package agent

import (
	"reflect"
	"sync"

	adapter "ditto-golang/src/common/adapter"
)

// ChannelEvents mirrors the TS exported channel event names.
var ChannelEvents = struct {
	AGENT_MESSAGE string
}{
	AGENT_MESSAGE: "channel.agent.message",
}

// IAgentMessageEvent mirrors src/process/channels/agent/ChannelEventBus.ts.
//
// The TS type extends IResponseMessage and re-declares conversation_id with the
// same shape, so the Go mirror can reuse the existing shared IPC type directly.
type IAgentMessageEvent = adapter.IResponseMessage

type channelAgentMessageHandler func(event IAgentMessageEvent)

type channelAgentMessageListener struct {
	id      uint64
	key     uintptr
	handler channelAgentMessageHandler
}

// channelEventBus is the Go mirror of the TS-local ChannelEventBus class.
//
// TS uses EventEmitter and increases the max listener count to 100 to suppress
// warnings. This Go mirror keeps an in-memory listener list without an
// equivalent warning threshold.
type channelEventBus struct {
	mu sync.RWMutex

	nextAgentMessageListenerID uint64
	agentMessageListeners      []channelAgentMessageListener
	agentMessageHandlerIndex   map[uintptr][]uint64
}

// ChannelEventBus corresponds to the TS-exported channelEventBus singleton.
var ChannelEventBus = newChannelEventBus()

// GetChannelEventBus returns the global channel event bus singleton.
func GetChannelEventBus() *channelEventBus {
	return ChannelEventBus
}

func newChannelEventBus() *channelEventBus {
	return &channelEventBus{
		agentMessageListeners:    make([]channelAgentMessageListener, 0),
		agentMessageHandlerIndex: make(map[uintptr][]uint64),
	}
}

// EmitAgentMessage emits an agent message event to all current listeners.
func (b *channelEventBus) EmitAgentMessage(conversationID string, data adapter.IResponseMessage) {
	if b == nil {
		return
	}

	event := data
	event.ConversationID = conversationID

	handlers := b.snapshotAgentMessageHandlers()
	for _, handler := range handlers {
		if handler != nil {
			handler(event)
		}
	}
}

// OnAgentMessage registers an agent message listener and returns its cleanup
// function.
func (b *channelEventBus) OnAgentMessage(handler func(event IAgentMessageEvent)) func() {
	if b == nil || handler == nil {
		return func() {}
	}

	listener := channelAgentMessageListener{
		id:      b.nextListenerID(),
		key:     channelEventBusHandlerKey(handler),
		handler: channelAgentMessageHandler(handler),
	}

	b.mu.Lock()
	b.agentMessageListeners = append(b.agentMessageListeners, listener)
	if listener.key != 0 {
		b.agentMessageHandlerIndex[listener.key] = append(b.agentMessageHandlerIndex[listener.key], listener.id)
	}
	b.mu.Unlock()

	return func() {
		b.offAgentMessageByID(listener.id)
	}
}

// OffAgentMessage removes a previously registered agent message listener.
func (b *channelEventBus) OffAgentMessage(handler func(event IAgentMessageEvent)) {
	if b == nil || handler == nil {
		return
	}

	handlerKey := channelEventBusHandlerKey(handler)
	if handlerKey == 0 {
		return
	}

	b.mu.Lock()
	listenerIDs := b.agentMessageHandlerIndex[handlerKey]
	if len(listenerIDs) == 0 {
		b.mu.Unlock()
		return
	}

	// Go does not support direct equality checks for non-nil func values. Use
	// the most recently registered listener for the same code pointer as the
	// closest runtime mirror of EventEmitter.off(handler).
	listenerID := listenerIDs[len(listenerIDs)-1]
	b.offAgentMessageByIDLocked(listenerID)
	b.mu.Unlock()
}

func (b *channelEventBus) nextListenerID() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.nextAgentMessageListenerID++
	return b.nextAgentMessageListenerID
}

func (b *channelEventBus) snapshotAgentMessageHandlers() []channelAgentMessageHandler {
	b.mu.RLock()
	defer b.mu.RUnlock()

	handlers := make([]channelAgentMessageHandler, 0, len(b.agentMessageListeners))
	for _, listener := range b.agentMessageListeners {
		handlers = append(handlers, listener.handler)
	}

	return handlers
}

func (b *channelEventBus) offAgentMessageByID(listenerID uint64) {
	if b == nil {
		return
	}

	b.mu.Lock()
	b.offAgentMessageByIDLocked(listenerID)
	b.mu.Unlock()
}

func (b *channelEventBus) offAgentMessageByIDLocked(listenerID uint64) {
	for index, listener := range b.agentMessageListeners {
		if listener.id != listenerID {
			continue
		}

		b.agentMessageListeners = append(
			b.agentMessageListeners[:index],
			b.agentMessageListeners[index+1:]...,
		)
		b.removeAgentMessageHandlerIndexLocked(listener.key, listenerID)
		return
	}
}

func (b *channelEventBus) removeAgentMessageHandlerIndexLocked(handlerKey uintptr, listenerID uint64) {
	if handlerKey == 0 {
		return
	}

	listenerIDs := b.agentMessageHandlerIndex[handlerKey]
	for index := len(listenerIDs) - 1; index >= 0; index-- {
		if listenerIDs[index] != listenerID {
			continue
		}

		listenerIDs = append(listenerIDs[:index], listenerIDs[index+1:]...)
		if len(listenerIDs) == 0 {
			delete(b.agentMessageHandlerIndex, handlerKey)
		} else {
			b.agentMessageHandlerIndex[handlerKey] = listenerIDs
		}
		return
	}
}

func channelEventBusHandlerKey(handler func(event IAgentMessageEvent)) uintptr {
	if handler == nil {
		return 0
	}

	// TODO(refactor-go): If a future caller needs to distinguish multiple
	// closures compiled to the same code pointer, replace this best-effort key
	// with a stronger handler identity strategy.
	return reflect.ValueOf(handler).Pointer()
}
