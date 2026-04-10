/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package main

import (
	"log"
	"sync"

	"ditto-golang/src/common/adapter"
	"ditto-golang/src/common/platform"
	_ "ditto-golang/src/process/bridge"
	channelcore "ditto-golang/src/process/channels/core"
	processextensions "ditto-golang/src/process/extensions"
	_ "ditto-golang/src/process/services"
	database "ditto-golang/src/process/services/database"
	"ditto-golang/src/process/services/database/drivers"
	processutils "ditto-golang/src/process/utils"
	"ditto-golang/src/process/webserver"
)

type standaloneRuntime struct{}

type standaloneBridgeRuntime struct{}

type standaloneBridgeEmitter struct{}

type standaloneCreateDriverRuntime struct{}

var standaloneDatabaseRuntimeOnce sync.Once
var standaloneIPCBridgeRuntimeOnce sync.Once

func init() {
	RegisterServerRuntime(standaloneRuntime{})
}

func configureStandaloneDatabaseRuntime() {
	standaloneDatabaseRuntimeOnce.Do(func() {
		drivers.RegisterModerncSqliteRuntime()
		drivers.RegisterCreateDriverRuntime(standaloneCreateDriverRuntime{})
		database.RegisterSqliteConversationRepositoryDatabaseRuntime()
		database.RegisterSqliteChannelRepositoryDatabaseRuntime()
	})
}

func configureStandaloneIPCBridgeRuntime() {
	standaloneIPCBridgeRuntimeOnce.Do(func() {
		adapter.RegisterIPCBridgeRuntime(adapter.NewStandaloneIPCBridgeRuntime(adapter.BroadcastToAll))
	})
}

func (standaloneBridgeRuntime) Adapter(adapterValue adapter.StandaloneBridgeAdapter) {
	if adapterValue.On != nil {
		adapterValue.On(standaloneBridgeEmitter{})
	}
}

func (standaloneBridgeEmitter) Emit(name string, data any) {
	if err := adapter.DispatchIPCBridgeMessage(name, data); err != nil {
		log.Printf("[standalone] Failed to dispatch bridge message %q: %v", name, err)
	}
}

func (standaloneCreateDriverRuntime) UseBunDriver() bool {
	return false
}

func (standaloneRuntime) RegisterNodePlatform() error {
	return platform.RegisterNodePlatform()
}

func (standaloneRuntime) InitStandaloneAdapter() error {
	configureStandaloneIPCBridgeRuntime()
	adapter.RegisterStandaloneAdapterDependencies(adapter.StandaloneAdapterDependencies{
		Bridge:         standaloneBridgeRuntime{},
		BroadcastToAll: adapter.BroadcastToAll,
		SetBridgeEmitter: func(emitter adapter.StandaloneBridgeEmitter) {
			if emitter == nil {
				adapter.SetBridgeEmitter(nil)
				return
			}

			adapter.SetBridgeEmitter(emitter)
		},
	})
	adapter.InitStandaloneAdapter()
	return nil
}

func (standaloneRuntime) InitBridgeStandalone() error {
	processutils.InitBridgeStandalone()
	return nil
}

func (standaloneRuntime) StartWebServerWithInstance(port int, allowRemote bool) (serverWebServerInstance, error) {
	return webserver.StartWebServerWithInstance(port, allowRemote)
}

func (standaloneRuntime) CleanupWebAdapter() {
	webserver.CleanupWebAdapter()
}

func (standaloneRuntime) InitStorage() error {
	configureStandaloneDatabaseRuntime()
	processutils.InitStorage()
	return nil
}

func (standaloneRuntime) InitializeExtensionRegistry() error {
	return processextensions.GetInstance().Initialize()
}

func (standaloneRuntime) InitializeChannelManager() error {
	return channelcore.GetChannelManager().Initialize()
}

func (standaloneRuntime) ShutdownChannelManager() error {
	return nil
}

func (standaloneRuntime) CloseDatabase() {
	database.CloseDatabase()
}

func (standaloneRuntime) ResetPasswordCLI(username string) error {
	configureStandaloneDatabaseRuntime()
	processutils.ResetPasswordCLI(username)
	return nil
}

func (standaloneRuntime) ResolveResetPasswordUsername(argv []string) string {
	return processutils.ResolveResetPasswordUsername(argv)
}
