/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package adapter

import (
	"fmt"
	"sync"
)

const ipcBridgeSubscribePrefix = "subscribe-"
const ipcBridgeSubscribeCallbackPrefix = "subscribe.callback-"

type ipcBridgeRequestEnvelope struct {
	ID   string `json:"id"`
	Data any    `json:"data"`
}

type standaloneIpcBridgeRuntime struct {
	mu sync.RWMutex

	broadcast func(name string, data any)

	providers   map[string]func(request any) (any, error)
	subscribers map[string]map[uint64]func(payload any)
	nextID      uint64
}

func NewStandaloneIPCBridgeRuntime(broadcast func(name string, data any)) IPCBridgeRuntime {
	if broadcast == nil {
		broadcast = BroadcastToAll
	}

	return &standaloneIpcBridgeRuntime{
		broadcast:   broadcast,
		providers:   make(map[string]func(request any) (any, error)),
		subscribers: make(map[string]map[uint64]func(payload any)),
	}
}

func DispatchIPCBridgeMessage(name string, data any) error {
	runtime := currentIPCBridgeRuntime()
	if runtime == nil {
		return fmt.Errorf("TODO(refactor-go): wire IPC bridge runtime before dispatching %q", name)
	}

	if providerName, ok := trimIPCBridgeSubscribePrefix(name); ok {
		envelope, err := decodeIPCBridgeValue[ipcBridgeRequestEnvelope](data)
		if err != nil {
			return err
		}

		result, invokeErr := runtime.InvokeProvider(providerName, envelope.Data)
		if invokeErr != nil {
			result = ipcBridgeErrorPayload(invokeErr)
		}

		callbackName := ipcBridgeSubscribeCallbackPrefix + providerName + envelope.ID
		return runtime.Emit(callbackName, result)
	}

	return runtime.Emit(name, data)
}

func trimIPCBridgeSubscribePrefix(name string) (string, bool) {
	if len(name) <= len(ipcBridgeSubscribePrefix) || name[:len(ipcBridgeSubscribePrefix)] != ipcBridgeSubscribePrefix {
		return "", false
	}

	return name[len(ipcBridgeSubscribePrefix):], true
}

func ipcBridgeErrorPayload(err error) map[string]any {
	if err == nil {
		return nil
	}

	message := err.Error()
	return map[string]any{
		"success": false,
		"msg":     message,
		"error":   message,
	}
}

func (runtime *standaloneIpcBridgeRuntime) InvokeProvider(name string, request any) (any, error) {
	if runtime == nil {
		return nil, fmt.Errorf("standalone IPC bridge runtime is nil")
	}

	runtime.mu.RLock()
	handler := runtime.providers[name]
	runtime.mu.RUnlock()

	if handler == nil {
		return nil, fmt.Errorf("TODO(refactor-go): wire IPC provider %q", name)
	}

	return handler(request)
}

func (runtime *standaloneIpcBridgeRuntime) RegisterProvider(name string, handler func(request any) (any, error)) {
	if runtime == nil {
		return
	}

	runtime.mu.Lock()
	runtime.providers[name] = handler
	runtime.mu.Unlock()
}

func (runtime *standaloneIpcBridgeRuntime) Emit(name string, payload any) error {
	if runtime == nil {
		return fmt.Errorf("standalone IPC bridge runtime is nil")
	}

	runtime.mu.RLock()
	subscriberSet := runtime.subscribers[name]
	subscribers := make([]func(payload any), 0, len(subscriberSet))
	for _, handler := range subscriberSet {
		subscribers = append(subscribers, handler)
	}
	broadcast := runtime.broadcast
	runtime.mu.RUnlock()

	for _, handler := range subscribers {
		if handler == nil {
			continue
		}

		handler(payload)
	}

	if broadcast != nil {
		broadcast(name, payload)
	}

	return nil
}

func (runtime *standaloneIpcBridgeRuntime) Subscribe(
	name string,
	handler func(payload any),
) (EmitterUnsubscribe, error) {
	if runtime == nil {
		return nil, fmt.Errorf("standalone IPC bridge runtime is nil")
	}
	if handler == nil {
		return nil, fmt.Errorf("subscribe handler for %q is nil", name)
	}

	runtime.mu.Lock()
	id := runtime.nextID
	runtime.nextID++
	if runtime.subscribers[name] == nil {
		runtime.subscribers[name] = make(map[uint64]func(payload any))
	}
	runtime.subscribers[name][id] = handler
	runtime.mu.Unlock()

	return func() {
		runtime.mu.Lock()
		defer runtime.mu.Unlock()

		subscriberSet := runtime.subscribers[name]
		if subscriberSet == nil {
			return
		}

		delete(subscriberSet, id)
		if len(subscriberSet) == 0 {
			delete(runtime.subscribers, name)
		}
	}, nil
}

func (runtime *standaloneIpcBridgeRuntime) Unsubscribe(name string, _handler any) error {
	if runtime == nil {
		return fmt.Errorf("standalone IPC bridge runtime is nil")
	}

	return nil
}
