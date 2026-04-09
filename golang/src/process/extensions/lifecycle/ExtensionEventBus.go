/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package lifecycle

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
)

const extensionEventBusMaxListeners = 200

// ExtensionSystemEvents mirrors the TS exported system event constants.
var ExtensionSystemEvents = struct {
	EXTENSION_ACTIVATED   ExtensionSystemEvent
	EXTENSION_DEACTIVATED ExtensionSystemEvent
	EXTENSION_INSTALLED   ExtensionSystemEvent
	EXTENSION_UNINSTALLED ExtensionSystemEvent
	REGISTRY_RELOADED     ExtensionSystemEvent
	STATES_PERSISTED      ExtensionSystemEvent
}{
	EXTENSION_ACTIVATED:   "extension.activated",
	EXTENSION_DEACTIVATED: "extension.deactivated",
	EXTENSION_INSTALLED:   "extension.installed",
	EXTENSION_UNINSTALLED: "extension.uninstalled",
	REGISTRY_RELOADED:     "registry.reloaded",
	STATES_PERSISTED:      "states.persisted",
}

// ExtensionSystemEvent mirrors:
// type ExtensionSystemEvent = (typeof ExtensionSystemEvents)[keyof typeof ExtensionSystemEvents]
type ExtensionSystemEvent string

// ExtensionLifecyclePayload mirrors the TS lifecycle event payload.
type ExtensionLifecyclePayload struct {
	ExtensionName string `json:"extensionName"`
	Version       string `json:"version"`
	Timestamp     int64  `json:"timestamp"`
}

// UnsubscribeFunc mirrors the cleanup function returned by TS wrapper methods.
type UnsubscribeFunc func()

// ExtensionEventHandler mirrors generic EventEmitter payload handlers.
type ExtensionEventHandler func(payload any)

// ExtensionLifecycleHandler mirrors typed lifecycle event handlers.
type ExtensionLifecycleHandler func(payload ExtensionLifecyclePayload)

type extensionEventListener struct {
	id      uint64
	key     uintptr
	handler ExtensionEventHandler
}

// extensionEventBus mirrors the TS-local ExtensionEventBus class.
//
// TS inherits from EventEmitter and sets max listeners to 200. This Go mirror
// keeps an in-memory listener list with synchronous dispatch and registration
// order preserved.
type extensionEventBus struct {
	mu sync.RWMutex

	nextListenerID uint64
	maxListeners   int
	listeners      map[string][]extensionEventListener
	handlerIndex   map[string]map[uintptr][]uint64
}

// ExtensionEventBus mirrors the exported singleton `extensionEventBus`.
var ExtensionEventBus = NewExtensionEventBus()

// NewExtensionEventBus creates a new event bus instance.
func NewExtensionEventBus() *extensionEventBus {
	return &extensionEventBus{
		maxListeners: extensionEventBusMaxListeners,
		listeners:    make(map[string][]extensionEventListener),
		handlerIndex: make(map[string]map[uintptr][]uint64),
	}
}

// GetExtensionEventBus returns the global extension event bus singleton.
func GetExtensionEventBus() *extensionEventBus {
	return ExtensionEventBus
}

// Emit mirrors EventEmitter.emit(event, payload).
func (bus *extensionEventBus) Emit(event string, payload any) {
	if bus == nil {
		return
	}

	handlers := bus.snapshotHandlers(event)
	for _, handler := range handlers {
		if handler != nil {
			handler(payload)
		}
	}
}

// On mirrors EventEmitter.on(event, handler) and returns an unsubscribe func.
func (bus *extensionEventBus) On(event string, handler ExtensionEventHandler) UnsubscribeFunc {
	if bus == nil || handler == nil {
		return func() {}
	}

	listener := extensionEventListener{
		id:      bus.nextID(),
		key:     extensionEventBusHandlerKey(handler),
		handler: handler,
	}

	bus.mu.Lock()
	bus.listeners[event] = append(bus.listeners[event], listener)
	if listener.key != 0 {
		if bus.handlerIndex[event] == nil {
			bus.handlerIndex[event] = make(map[uintptr][]uint64)
		}
		bus.handlerIndex[event][listener.key] = append(
			bus.handlerIndex[event][listener.key],
			listener.id,
		)
	}
	bus.mu.Unlock()

	return func() {
		bus.offByID(event, listener.id)
	}
}

// Off mirrors EventEmitter.off(event, handler) on a best-effort basis.
func (bus *extensionEventBus) Off(event string, handler ExtensionEventHandler) {
	if bus == nil || handler == nil {
		return
	}

	handlerKey := extensionEventBusHandlerKey(handler)
	if handlerKey == 0 {
		return
	}

	bus.mu.Lock()
	defer bus.mu.Unlock()

	handlerEventIndex := bus.handlerIndex[event]
	if handlerEventIndex == nil {
		return
	}

	listenerIDs := handlerEventIndex[handlerKey]
	if len(listenerIDs) == 0 {
		return
	}

	// Match the most recently registered handler for the same function pointer,
	// which is the closest Go mirror of EventEmitter.off(handler).
	listenerID := listenerIDs[len(listenerIDs)-1]
	bus.offByIDLocked(event, listenerID)
}

// EmitExtensionEvent mirrors emitExtensionEvent(extensionName, eventName, payload).
func (bus *extensionEventBus) EmitExtensionEvent(
	extensionName string,
	eventName string,
	payload any,
) {
	bus.Emit(buildExtensionEventName(extensionName, eventName), payload)
}

// OnExtensionEvent mirrors onExtensionEvent(extensionName, eventName, handler).
func (bus *extensionEventBus) OnExtensionEvent(
	extensionName string,
	eventName string,
	handler ExtensionEventHandler,
) UnsubscribeFunc {
	return bus.On(buildExtensionEventName(extensionName, eventName), handler)
}

// EmitLifecycle mirrors emitLifecycle(event, payload).
func (bus *extensionEventBus) EmitLifecycle(
	event ExtensionSystemEvent,
	payload ExtensionLifecyclePayload,
) {
	bus.Emit(string(event), payload)
}

// EmitLifecycleRaw keeps a direct string-based lifecycle emit edge for future
// callers that have not been updated to the typed event alias yet.
func (bus *extensionEventBus) EmitLifecycleRaw(
	event string,
	payload ExtensionLifecyclePayload,
) {
	bus.Emit(event, payload)
}

// OnLifecycle mirrors onLifecycle(event, handler).
func (bus *extensionEventBus) OnLifecycle(
	event ExtensionSystemEvent,
	handler ExtensionLifecycleHandler,
) UnsubscribeFunc {
	if handler == nil {
		return func() {}
	}

	return bus.On(string(event), func(payload any) {
		typedPayload, ok := coerceExtensionLifecyclePayload(payload)
		if !ok {
			return
		}

		handler(typedPayload)
	})
}

func (bus *extensionEventBus) nextID() uint64 {
	bus.mu.Lock()
	defer bus.mu.Unlock()

	bus.nextListenerID++
	return bus.nextListenerID
}

func (bus *extensionEventBus) snapshotHandlers(event string) []ExtensionEventHandler {
	bus.mu.RLock()
	defer bus.mu.RUnlock()

	listeners := bus.listeners[event]
	handlers := make([]ExtensionEventHandler, 0, len(listeners))
	for _, listener := range listeners {
		handlers = append(handlers, listener.handler)
	}

	return handlers
}

func (bus *extensionEventBus) offByID(event string, listenerID uint64) {
	if bus == nil {
		return
	}

	bus.mu.Lock()
	bus.offByIDLocked(event, listenerID)
	bus.mu.Unlock()
}

func (bus *extensionEventBus) offByIDLocked(event string, listenerID uint64) {
	listeners := bus.listeners[event]
	for index, listener := range listeners {
		if listener.id != listenerID {
			continue
		}

		bus.listeners[event] = append(listeners[:index], listeners[index+1:]...)
		if len(bus.listeners[event]) == 0 {
			delete(bus.listeners, event)
		}
		bus.removeHandlerIndexLocked(event, listener.key, listenerID)
		return
	}
}

func (bus *extensionEventBus) removeHandlerIndexLocked(
	event string,
	handlerKey uintptr,
	listenerID uint64,
) {
	if handlerKey == 0 {
		return
	}

	handlerEventIndex := bus.handlerIndex[event]
	if handlerEventIndex == nil {
		return
	}

	listenerIDs := handlerEventIndex[handlerKey]
	for index := len(listenerIDs) - 1; index >= 0; index-- {
		if listenerIDs[index] != listenerID {
			continue
		}

		listenerIDs = append(listenerIDs[:index], listenerIDs[index+1:]...)
		if len(listenerIDs) == 0 {
			delete(handlerEventIndex, handlerKey)
			if len(handlerEventIndex) == 0 {
				delete(bus.handlerIndex, event)
			}
		} else {
			handlerEventIndex[handlerKey] = listenerIDs
		}
		return
	}
}

func buildExtensionEventName(extensionName string, eventName string) string {
	return fmt.Sprintf("%s:%s", extensionName, eventName)
}

func extensionEventBusHandlerKey(handler ExtensionEventHandler) uintptr {
	if handler == nil {
		return 0
	}

	// TODO(refactor-go): Replace this best-effort code-pointer identity if a
	// future caller needs to distinguish multiple closures compiled to the same
	// function pointer.
	return reflect.ValueOf(handler).Pointer()
}

func coerceExtensionLifecyclePayload(payload any) (ExtensionLifecyclePayload, bool) {
	switch typed := payload.(type) {
	case ExtensionLifecyclePayload:
		return typed, true
	case *ExtensionLifecyclePayload:
		if typed == nil {
			return ExtensionLifecyclePayload{}, false
		}
		return *typed, true
	default:
		var decoded ExtensionLifecyclePayload
		raw, err := json.Marshal(payload)
		if err != nil {
			return ExtensionLifecyclePayload{}, false
		}
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return ExtensionLifecyclePayload{}, false
		}
		return decoded, true
	}
}
