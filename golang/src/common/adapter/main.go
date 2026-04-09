/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package adapter

import (
	"encoding/json"
	"log"
	"sync"
)

// TODO(refactor-go): Replace the file-local Electron bridge abstractions below
// with the concrete Go mirrors of:
// - src/common/adapter/main.ts
// - electron BrowserWindow/ipcMain bindings
// - @office-ai/platform bridge bindings
//
// This file intentionally preserves the current module's control flow and
// direct dependency edges only. Missing Electron runtime integration should be
// injected from external files instead of shimmed locally here.

// MainBridgeEmitter mirrors the bridge emitter used by main.ts.
type MainBridgeEmitter interface {
	Emit(name string, data any) any
}

// MainBridgeAdapter mirrors bridge.adapter({ emit, on }).
type MainBridgeAdapter struct {
	Emit func(name string, data any) any
	On   func(emitter MainBridgeEmitter)
}

// MainBridgeRuntime registers the main-process bridge adapter.
type MainBridgeRuntime interface {
	Adapter(adapter MainBridgeAdapter)
}

// MainIPCRuntime mirrors the ipcMain.handle registration used by main.ts.
type MainIPCRuntime interface {
	Handle(channel string, handler func(event any, info string) (any, error))
}

// MainWebContents mirrors the subset of BrowserWindow.webContents used here.
type MainWebContents interface {
	IsDestroyed() bool
	Send(channel string, payload string)
}

// MainWindow mirrors the subset of Electron BrowserWindow used by main.ts.
type MainWindow interface {
	IsDestroyed() bool
	WebContents() MainWebContents
	OnClosed(handler func())
}

// MainAdapterDependencies collects the external runtime integrations used by
// this file.
type MainAdapterDependencies struct {
	Bridge MainBridgeRuntime
	IPC    MainIPCRuntime
}

// MainBridgeEventData mirrors the JSON payload used for IPC communication.
type MainBridgeEventData struct {
	Name string `json:"name"`
	Data any    `json:"data"`
}

type mainRegistryBridgeEmitterAdapter struct {
	emitter MainBridgeEmitter
}

func (adapter mainRegistryBridgeEmitterAdapter) Emit(name string, data any) {
	if adapter.emitter == nil {
		return
	}

	_ = adapter.emitter.Emit(name, data)
}

var (
	mainAdapterMu          sync.Mutex
	mainAdapterDeps        MainAdapterDependencies
	mainAdapterInitialized bool
	adapterWindowList      []MainWindow
)

func init() {
	InitMainAdapter()
}

// RegisterMainAdapterDependencies wires the Electron runtime needed by this
// file. The first complete registration initializes the module.
func RegisterMainAdapterDependencies(deps MainAdapterDependencies) {
	mainAdapterMu.Lock()
	mainAdapterDeps = deps
	alreadyInitialized := mainAdapterInitialized
	mainAdapterMu.Unlock()

	if alreadyInitialized {
		return
	}

	InitMainAdapter()
}

// InitMainAdapter mirrors the module side effects in main.ts.
func InitMainAdapter() {
	mainAdapterMu.Lock()
	if mainAdapterInitialized {
		mainAdapterMu.Unlock()
		return
	}

	if mainAdapterDeps.Bridge == nil || mainAdapterDeps.IPC == nil {
		mainAdapterMu.Unlock()
		return
	}

	deps := mainAdapterDeps
	mainAdapterInitialized = true
	mainAdapterMu.Unlock()

	registerMainAdapter(deps)
}

func registerMainAdapter(deps MainAdapterDependencies) {
	deps.Bridge.Adapter(MainBridgeAdapter{
		Emit: func(name string, data any) any {
			serialized, err := json.Marshal(MainBridgeEventData{
				Name: name,
				Data: data,
			})
			if err != nil {
				// TODO(refactor-go): Route adapter logs through the shared logger
				// runtime once the Electron bridge bindings are ported.
				log.Printf("[adapter] Failed to serialize bridge event: %s %v", name, err)
				return nil
			}

			mainAdapterMu.Lock()
			targets := make([]MainWebContents, 0, len(adapterWindowList))
			for idx := len(adapterWindowList) - 1; idx >= 0; idx-- {
				win := adapterWindowList[idx]
				if win == nil || win.IsDestroyed() {
					adapterWindowList = append(adapterWindowList[:idx], adapterWindowList[idx+1:]...)
					continue
				}

				contents := win.WebContents()
				if contents == nil || contents.IsDestroyed() {
					adapterWindowList = append(adapterWindowList[:idx], adapterWindowList[idx+1:]...)
					continue
				}

				targets = append(targets, contents)
			}
			mainAdapterMu.Unlock()

			for _, contents := range targets {
				contents.Send(ADAPTER_BRIDGE_EVENT_KEY, string(serialized))
			}

			BroadcastToAll(name, data)
			return nil
		},
		On: func(emitter MainBridgeEmitter) {
			if emitter == nil {
				SetBridgeEmitter(nil)
			} else {
				SetBridgeEmitter(mainRegistryBridgeEmitterAdapter{emitter: emitter})
			}

			deps.IPC.Handle(ADAPTER_BRIDGE_EVENT_KEY, func(_ any, info string) (any, error) {
				var payload MainBridgeEventData
				if err := json.Unmarshal([]byte(info), &payload); err != nil {
					return nil, err
				}

				if emitter == nil {
					return nil, nil
				}

				return emitter.Emit(payload.Name, payload.Data), nil
			})
		},
	})
}

// InitMainAdapterWithWindow mirrors initMainAdapterWithWindow() in main.ts.
func InitMainAdapterWithWindow(win MainWindow) func() {
	if win == nil {
		return func() {}
	}

	mainAdapterMu.Lock()
	adapterWindowList = append(adapterWindowList, win)
	mainAdapterMu.Unlock()

	off := func() {
		mainAdapterMu.Lock()
		defer mainAdapterMu.Unlock()

		for idx, current := range adapterWindowList {
			if current != win {
				continue
			}

			adapterWindowList = append(adapterWindowList[:idx], adapterWindowList[idx+1:]...)
			return
		}
	}

	win.OnClosed(off)
	return off
}
