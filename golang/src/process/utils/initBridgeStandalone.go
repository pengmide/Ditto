/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"log"

	database "ditto-golang/src/process/services/database"
)

// Bridge initialiser for standalone (no-Electron) mode.
// Skips Electron-only bridges:
//   - dialogBridge
//   - applicationBridge (partial — core handlers live in applicationBridgeCore)
//   - windowControlsBridge
//   - updateBridge
//   - webuiBridge
//
// shellBridge is replaced by shellBridgeStandalone (child_process-based) in
// the TS source. The Go mirror keeps the same call order, but only executes
// entries that have registered concrete implementations.

var (
	initBridgeStandaloneConversationServiceFactory    func(repo any) any
	initBridgeStandaloneWorkerTaskManagerFactory      func() any
	initBridgeStandaloneConversationBridgeInitializer func(conversationService any, workerTaskManager any)
	initBridgeStandaloneAcpBridgeInitializer          func(workerTaskManager any)
	initBridgeStandaloneAcpDetectorInitializer        func()
	initBridgeStandaloneChannelBridgeInitializer      func(channelRepo any)
	initBridgeStandaloneDatabaseBridgeInitializer     func(repo any)
	initBridgeStandaloneModelBridgeInitializer        func()
	initBridgeStandaloneRemoteAgentBridgeInitializer  func()
	initBridgeStandaloneExtensionsBridgeInitializer   func(repo any, workerTaskManager any)
	initBridgeStandaloneTaskBridgeInitializer         func(workerTaskManager any)
)

func init() {
	initBridgeStandaloneConfigureLogger()
}

// RegisterInitBridgeStandaloneConversationServiceFactory wires the standalone
// conversation service constructor from its mirrored package.
func RegisterInitBridgeStandaloneConversationServiceFactory(factory func(repo any) any) {
	initBridgeStandaloneConversationServiceFactory = factory
}

// RegisterInitBridgeStandaloneWorkerTaskManagerFactory wires the standalone
// worker task manager singleton getter from its mirrored package.
func RegisterInitBridgeStandaloneWorkerTaskManagerFactory(factory func() any) {
	initBridgeStandaloneWorkerTaskManagerFactory = factory
}

// RegisterInitBridgeStandaloneConversationBridge wires
// process/bridge.InitConversationBridge into this bootstrap file.
func RegisterInitBridgeStandaloneConversationBridge(initializer func(conversationService any, workerTaskManager any)) {
	initBridgeStandaloneConversationBridgeInitializer = initializer
}

// RegisterInitBridgeStandaloneAcpConversationBridge wires
// process/bridge.InitAcpConversationBridge into this bootstrap file.
func RegisterInitBridgeStandaloneAcpConversationBridge(initializer func(workerTaskManager any)) {
	initBridgeStandaloneAcpBridgeInitializer = initializer
}

// RegisterInitBridgeStandaloneAcpDetectorInitializer wires
// process/agent/acp.AcpDetectorInstance.Initialize into this bootstrap file.
func RegisterInitBridgeStandaloneAcpDetectorInitializer(initializer func()) {
	initBridgeStandaloneAcpDetectorInitializer = initializer
}

// RegisterInitBridgeStandaloneDatabaseBridge wires process/bridge.InitDatabaseBridge
// into this bootstrap file.
func RegisterInitBridgeStandaloneDatabaseBridge(initializer func(repo any)) {
	initBridgeStandaloneDatabaseBridgeInitializer = initializer
}

// RegisterInitBridgeStandaloneModelBridge wires process/bridge.InitModelBridge
// into this bootstrap file.
func RegisterInitBridgeStandaloneModelBridge(initializer func()) {
	initBridgeStandaloneModelBridgeInitializer = initializer
}

// RegisterInitBridgeStandaloneRemoteAgentBridge wires
// process/bridge.InitRemoteAgentBridge into this bootstrap file.
func RegisterInitBridgeStandaloneRemoteAgentBridge(initializer func()) {
	initBridgeStandaloneRemoteAgentBridgeInitializer = initializer
}

// RegisterInitBridgeStandaloneChannelBridge wires process/bridge.InitChannelBridge
// into this bootstrap file.
func RegisterInitBridgeStandaloneChannelBridge(initializer func(channelRepo any)) {
	initBridgeStandaloneChannelBridgeInitializer = initializer
}

// RegisterInitBridgeStandaloneExtensionsBridge wires process/bridge.InitExtensionsBridge
// into this bootstrap file.
func RegisterInitBridgeStandaloneExtensionsBridge(initializer func(repo any, workerTaskManager any)) {
	initBridgeStandaloneExtensionsBridgeInitializer = initializer
}

// RegisterInitBridgeStandaloneTaskBridge wires process/bridge.InitTaskBridge
// into this bootstrap file.
func RegisterInitBridgeStandaloneTaskBridge(initializer func(workerTaskManager any)) {
	initBridgeStandaloneTaskBridgeInitializer = initializer
}

// InitBridgeStandalone mirrors src/process/utils/initBridgeStandalone.ts.
// The Go bootstrap currently executes only the providers needed by the
// standalone core chain and logs the remaining mirrored calls as skipped.
func InitBridgeStandalone() {
	repo, _ := initBridgeStandaloneNewSqliteConversationRepository()
	conversationService, _ := initBridgeStandaloneNewConversationService(repo)
	channelRepo, _ := initBridgeStandaloneNewSqliteChannelRepository()
	workerTaskManager, _ := initBridgeStandaloneWorkerTaskManager()

	initBridgeStandaloneRun("applicationBridgeCore", initBridgeStandaloneInitApplicationBridgeCore)
	initBridgeStandaloneRun("shellBridgeStandalone", initBridgeStandaloneInitShellBridgeStandalone)
	initBridgeStandaloneRun("fileWatchBridge", initBridgeStandaloneInitFileWatchBridge)
	initBridgeStandaloneRun("fsBridge", initBridgeStandaloneInitFsBridge)
	initBridgeStandaloneRun("conversationBridge", func() bool {
		return initBridgeStandaloneInitConversationBridge(conversationService, workerTaskManager)
	})
	initBridgeStandaloneRun("geminiConversationBridge", func() bool {
		return initBridgeStandaloneInitGeminiConversationBridge(workerTaskManager)
	})
	initBridgeStandaloneRun("geminiBridge", initBridgeStandaloneInitGeminiBridge)
	initBridgeStandaloneRun("bedrockBridge", initBridgeStandaloneInitBedrockBridge)
	initBridgeStandaloneRun("acpConversationBridge", func() bool {
		return initBridgeStandaloneInitAcpConversationBridge(workerTaskManager)
	})
	initBridgeStandaloneRun("authBridge", initBridgeStandaloneInitAuthBridge)
	initBridgeStandaloneRun("modelBridge", initBridgeStandaloneInitModelBridge)
	initBridgeStandaloneRun("previewHistoryBridge", initBridgeStandaloneInitPreviewHistoryBridge)
	initBridgeStandaloneRun("documentBridge", initBridgeStandaloneInitDocumentBridge)
	initBridgeStandaloneRun("pptPreviewBridge", initBridgeStandaloneInitPptPreviewBridge)
	initBridgeStandaloneRun("officeWatchBridge", initBridgeStandaloneInitOfficeWatchBridge)
	initBridgeStandaloneRun("channelBridge", func() bool {
		return initBridgeStandaloneInitChannelBridge(channelRepo)
	})
	initBridgeStandaloneRun("databaseBridge", func() bool {
		return initBridgeStandaloneInitDatabaseBridge(repo)
	})
	initBridgeStandaloneRun("remoteAgentBridge", initBridgeStandaloneInitRemoteAgentBridge)
	initBridgeStandaloneRun("extensionsBridge", func() bool {
		return initBridgeStandaloneInitExtensionsBridge(repo, workerTaskManager)
	})
	initBridgeStandaloneRun("systemSettingsBridge", initBridgeStandaloneInitSystemSettingsBridge)
	initBridgeStandaloneRun("cronBridge", initBridgeStandaloneInitCronBridge)
	initBridgeStandaloneRun("mcpBridge", initBridgeStandaloneInitMcpBridge)
	initBridgeStandaloneRun("notificationBridge", initBridgeStandaloneInitNotificationBridge)
	initBridgeStandaloneRun("taskBridge", func() bool {
		return initBridgeStandaloneInitTaskBridge(workerTaskManager)
	})
	initBridgeStandaloneRun("starOfficeBridge", initBridgeStandaloneInitStarOfficeBridge)
	initBridgeStandaloneRun("speechToTextBridge", initBridgeStandaloneInitSpeechToTextBridge)
	initBridgeStandaloneRun("acpDetector", initBridgeStandaloneInitializeAcpDetector)
}

func initBridgeStandaloneConfigureLogger() {
	// TODO(refactor-go): Wire the Go mirror of `@office-ai/platform` logger
	// runtime here and keep the module side effect identical to:
	//   logger.config({ print: true })
}

func initBridgeStandaloneLogSkip(name string) {
	log.Printf("[InitBridgeStandalone] Skip %s during standalone bootstrap", name)
}

func initBridgeStandaloneRun(name string, run func() bool) {
	if run != nil && run() {
		return
	}

	initBridgeStandaloneLogSkip(name)
}

func initBridgeStandaloneNewSqliteConversationRepository() (any, bool) {
	return database.NewSqliteConversationRepository(), true
}

func initBridgeStandaloneNewConversationService(repo any) (any, bool) {
	if repo == nil || initBridgeStandaloneConversationServiceFactory == nil {
		return nil, false
	}

	return initBridgeStandaloneConversationServiceFactory(repo), true
}

func initBridgeStandaloneNewSqliteChannelRepository() (any, bool) {
	return &database.SqliteChannelRepository{}, true
}

func initBridgeStandaloneWorkerTaskManager() (any, bool) {
	if initBridgeStandaloneWorkerTaskManagerFactory == nil {
		return nil, false
	}

	return initBridgeStandaloneWorkerTaskManagerFactory(), true
}

func initBridgeStandaloneInitApplicationBridgeCore() bool {
	return false
}

func initBridgeStandaloneInitShellBridgeStandalone() bool {
	return false
}

func initBridgeStandaloneInitFileWatchBridge() bool {
	return false
}

func initBridgeStandaloneInitFsBridge() bool {
	return false
}

func initBridgeStandaloneInitConversationBridge(conversationService any, workerTaskManager any) bool {
	if conversationService == nil ||
		workerTaskManager == nil ||
		initBridgeStandaloneConversationBridgeInitializer == nil {
		return false
	}

	initBridgeStandaloneConversationBridgeInitializer(conversationService, workerTaskManager)
	return true
}

func initBridgeStandaloneInitGeminiConversationBridge(workerTaskManager any) bool {
	_ = workerTaskManager
	return false
}

func initBridgeStandaloneInitGeminiBridge() bool {
	return false
}

func initBridgeStandaloneInitBedrockBridge() bool {
	return false
}

func initBridgeStandaloneInitAcpConversationBridge(workerTaskManager any) bool {
	if workerTaskManager == nil || initBridgeStandaloneAcpBridgeInitializer == nil {
		return false
	}

	initBridgeStandaloneAcpBridgeInitializer(workerTaskManager)
	return true
}

func initBridgeStandaloneInitAuthBridge() bool {
	return false
}

func initBridgeStandaloneInitModelBridge() bool {
	if initBridgeStandaloneModelBridgeInitializer == nil {
		return false
	}

	initBridgeStandaloneModelBridgeInitializer()
	return true
}

func initBridgeStandaloneInitPreviewHistoryBridge() bool {
	return false
}

func initBridgeStandaloneInitDocumentBridge() bool {
	return false
}

func initBridgeStandaloneInitPptPreviewBridge() bool {
	return false
}

func initBridgeStandaloneInitOfficeWatchBridge() bool {
	return false
}

func initBridgeStandaloneInitChannelBridge(channelRepo any) bool {
	if channelRepo == nil || initBridgeStandaloneChannelBridgeInitializer == nil {
		return false
	}

	initBridgeStandaloneChannelBridgeInitializer(channelRepo)
	return true
}

func initBridgeStandaloneInitDatabaseBridge(repo any) bool {
	if repo == nil || initBridgeStandaloneDatabaseBridgeInitializer == nil {
		return false
	}

	initBridgeStandaloneDatabaseBridgeInitializer(repo)
	return true
}

func initBridgeStandaloneInitRemoteAgentBridge() bool {
	if initBridgeStandaloneRemoteAgentBridgeInitializer == nil {
		return false
	}

	initBridgeStandaloneRemoteAgentBridgeInitializer()
	return true
}

func initBridgeStandaloneInitExtensionsBridge(repo any, workerTaskManager any) bool {
	if repo == nil ||
		workerTaskManager == nil ||
		initBridgeStandaloneExtensionsBridgeInitializer == nil {
		return false
	}

	initBridgeStandaloneExtensionsBridgeInitializer(repo, workerTaskManager)
	return true
}

func initBridgeStandaloneInitSystemSettingsBridge() bool {
	return false
}

func initBridgeStandaloneInitCronBridge() bool {
	return false
}

func initBridgeStandaloneInitMcpBridge() bool {
	return false
}

func initBridgeStandaloneInitNotificationBridge() bool {
	return false
}

func initBridgeStandaloneInitTaskBridge(workerTaskManager any) bool {
	if workerTaskManager == nil || initBridgeStandaloneTaskBridgeInitializer == nil {
		return false
	}

	initBridgeStandaloneTaskBridgeInitializer(workerTaskManager)
	return true
}

func initBridgeStandaloneInitStarOfficeBridge() bool {
	return false
}

func initBridgeStandaloneInitSpeechToTextBridge() bool {
	return false
}

func initBridgeStandaloneInitializeAcpDetector() bool {
	if initBridgeStandaloneAcpDetectorInitializer == nil {
		return false
	}

	initBridgeStandaloneAcpDetectorInitializer()
	return true
}
