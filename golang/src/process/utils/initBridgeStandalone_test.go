/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"testing"

	database "ditto-golang/src/process/services/database"
)

func TestInitBridgeStandaloneCallsRendererCriticalInitializers(t *testing.T) {
	previousConversationFactory := initBridgeStandaloneConversationServiceFactory
	previousWorkerFactory := initBridgeStandaloneWorkerTaskManagerFactory
	previousConversationBridgeInitializer := initBridgeStandaloneConversationBridgeInitializer
	previousAcpBridgeInitializer := initBridgeStandaloneAcpBridgeInitializer
	previousAcpDetectorInitializer := initBridgeStandaloneAcpDetectorInitializer
	previousChannelBridgeInitializer := initBridgeStandaloneChannelBridgeInitializer
	previousDatabaseBridgeInitializer := initBridgeStandaloneDatabaseBridgeInitializer
	previousModelBridgeInitializer := initBridgeStandaloneModelBridgeInitializer
	previousExtensionsBridgeInitializer := initBridgeStandaloneExtensionsBridgeInitializer
	previousTaskBridgeInitializer := initBridgeStandaloneTaskBridgeInitializer

	t.Cleanup(func() {
		initBridgeStandaloneConversationServiceFactory = previousConversationFactory
		initBridgeStandaloneWorkerTaskManagerFactory = previousWorkerFactory
		initBridgeStandaloneConversationBridgeInitializer = previousConversationBridgeInitializer
		initBridgeStandaloneAcpBridgeInitializer = previousAcpBridgeInitializer
		initBridgeStandaloneAcpDetectorInitializer = previousAcpDetectorInitializer
		initBridgeStandaloneChannelBridgeInitializer = previousChannelBridgeInitializer
		initBridgeStandaloneDatabaseBridgeInitializer = previousDatabaseBridgeInitializer
		initBridgeStandaloneModelBridgeInitializer = previousModelBridgeInitializer
		initBridgeStandaloneExtensionsBridgeInitializer = previousExtensionsBridgeInitializer
		initBridgeStandaloneTaskBridgeInitializer = previousTaskBridgeInitializer
	})

	workerTaskManager := &struct {
		name string
	}{name: "worker-task-manager"}

	RegisterInitBridgeStandaloneConversationServiceFactory(func(repo any) any {
		return map[string]any{"repo": repo}
	})
	RegisterInitBridgeStandaloneWorkerTaskManagerFactory(func() any {
		return workerTaskManager
	})

	channelInitializerCalled := false
	databaseInitializerCalled := false
	modelInitializerCalled := false
	extensionsInitializerCalled := false
	taskInitializerCalled := false

	RegisterInitBridgeStandaloneChannelBridge(func(channelRepo any) {
		channelInitializerCalled = true
		if _, ok := channelRepo.(*database.SqliteChannelRepository); !ok {
			t.Fatalf("channel repo type = %T, want *database.SqliteChannelRepository", channelRepo)
		}
	})

	var databaseRepo any
	RegisterInitBridgeStandaloneDatabaseBridge(func(repo any) {
		databaseInitializerCalled = true
		databaseRepo = repo
		if _, ok := repo.(*database.SqliteConversationRepository); !ok {
			t.Fatalf("conversation repo type = %T, want *database.SqliteConversationRepository", repo)
		}
	})

	RegisterInitBridgeStandaloneModelBridge(func() {
		modelInitializerCalled = true
	})

	RegisterInitBridgeStandaloneExtensionsBridge(func(repo any, manager any) {
		extensionsInitializerCalled = true
		if repo != databaseRepo {
			t.Fatalf("extensions repo = %p, want %p", repo, databaseRepo)
		}
		if manager != workerTaskManager {
			t.Fatalf("extensions worker manager = %p, want %p", manager, workerTaskManager)
		}
	})

	RegisterInitBridgeStandaloneTaskBridge(func(workerTaskManager any) {
		taskInitializerCalled = true
		if workerTaskManager == nil {
			t.Fatal("expected task bridge workerTaskManager to be non-nil")
		}
	})

	InitBridgeStandalone()

	if !channelInitializerCalled {
		t.Fatal("expected standalone bootstrap to initialize channelBridge")
	}
	if !databaseInitializerCalled {
		t.Fatal("expected standalone bootstrap to initialize databaseBridge")
	}
	if !modelInitializerCalled {
		t.Fatal("expected standalone bootstrap to initialize modelBridge")
	}
	if !extensionsInitializerCalled {
		t.Fatal("expected standalone bootstrap to initialize extensionsBridge")
	}
	if !taskInitializerCalled {
		t.Fatal("expected standalone bootstrap to initialize taskBridge")
	}
}
