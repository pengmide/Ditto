/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"fmt"
	"log"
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
// the TS source. The Go mirror keeps that direct dependency edge here and
// leaves the external bridge implementation to future files.

func init() {
	initBridgeStandaloneConfigureLogger()
}

// InitBridgeStandalone mirrors src/process/utils/initBridgeStandalone.ts.
func InitBridgeStandalone() {
	log.Printf("[InitBridgeStandalone] Bootstrap allowlist active; skipping unresolved bridge registrations")

	for _, bridgeName := range []string{
		"applicationBridgeCore",
		"shellBridgeStandalone",
		"fileWatchBridge",
		"fsBridge",
		"conversationBridge",
		"geminiConversationBridge",
		"geminiBridge",
		"bedrockBridge",
		"acpConversationBridge",
		"authBridge",
		"modelBridge",
		"previewHistoryBridge",
		"documentBridge",
		"pptPreviewBridge",
		"officeWatchBridge",
		"channelBridge",
		"databaseBridge",
		"extensionsBridge",
		"systemSettingsBridge",
		"cronBridge",
		"mcpBridge",
		"notificationBridge",
		"taskBridge",
		"starOfficeBridge",
		"speechToTextBridge",
		"acpDetector",
	} {
		initBridgeStandaloneLogSkip(bridgeName)
	}
}

func initBridgeStandaloneConfigureLogger() {
	// TODO(refactor-go): Wire the Go mirror of `@office-ai/platform` logger
	// runtime here and keep the module side effect identical to:
	//   logger.config({ print: true })
}

func initBridgeStandaloneLogSkip(name string) {
	log.Printf("[InitBridgeStandalone] Skip %s during standalone bootstrap", name)
}

func initBridgeStandaloneNewSqliteConversationRepository() any {
	panic(initBridgeStandaloneTodo(
		"wire process/services/database.NewSqliteConversationRepository() from golang/src/process/services/database/SqliteConversationRepository.go",
	))
}

func initBridgeStandaloneNewConversationService(repo any) any {
	_ = repo
	panic(initBridgeStandaloneTodo(
		"wire process/services.NewConversationServiceImpl(repo) from golang/src/process/services/ConversationServiceImpl.go",
	))
}

func initBridgeStandaloneNewSqliteChannelRepository() any {
	panic(initBridgeStandaloneTodo(
		"wire process/services/database.NewSqliteChannelRepository() from golang/src/process/services/database/SqliteChannelRepository.go",
	))
}

func initBridgeStandaloneWorkerTaskManager() any {
	panic(initBridgeStandaloneTodo(
		"wire process/task/workerTaskManagerSingleton workerTaskManager from golang/src/process/task/workerTaskManagerSingleton.go",
	))
}

func initBridgeStandaloneInitApplicationBridgeCore() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitApplicationBridgeCore() from golang/src/process/bridge/applicationBridgeCore.go",
	))
}

func initBridgeStandaloneInitShellBridgeStandalone() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitShellBridgeStandalone() from golang/src/process/bridge/shellBridgeStandalone.go",
	))
}

func initBridgeStandaloneInitFileWatchBridge() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitFileWatchBridge() from golang/src/process/bridge/fileWatchBridge.go",
	))
}

func initBridgeStandaloneInitFsBridge() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitFsBridge() from golang/src/process/bridge/fsBridge.go",
	))
}

func initBridgeStandaloneInitConversationBridge(conversationService any, workerTaskManager any) {
	_, _ = conversationService, workerTaskManager
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitConversationBridge(conversationService, workerTaskManager) from golang/src/process/bridge/conversationBridge.go",
	))
}

func initBridgeStandaloneInitGeminiConversationBridge(workerTaskManager any) {
	_ = workerTaskManager
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitGeminiConversationBridge(workerTaskManager) from golang/src/process/bridge/geminiConversationBridge.go",
	))
}

func initBridgeStandaloneInitGeminiBridge() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitGeminiBridge() from golang/src/process/bridge/geminiBridge.go",
	))
}

func initBridgeStandaloneInitBedrockBridge() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitBedrockBridge() from golang/src/process/bridge/bedrockBridge.go",
	))
}

func initBridgeStandaloneInitAcpConversationBridge(workerTaskManager any) {
	_ = workerTaskManager
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitAcpConversationBridge(workerTaskManager) from golang/src/process/bridge/acpConversationBridge.go",
	))
}

func initBridgeStandaloneInitAuthBridge() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitAuthBridge() from golang/src/process/bridge/authBridge.go",
	))
}

func initBridgeStandaloneInitModelBridge() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitModelBridge() from golang/src/process/bridge/modelBridge.go",
	))
}

func initBridgeStandaloneInitPreviewHistoryBridge() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitPreviewHistoryBridge() from golang/src/process/bridge/previewHistoryBridge.go",
	))
}

func initBridgeStandaloneInitDocumentBridge() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitDocumentBridge() from golang/src/process/bridge/documentBridge.go",
	))
}

func initBridgeStandaloneInitPptPreviewBridge() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitPptPreviewBridge() from golang/src/process/bridge/pptPreviewBridge.go",
	))
}

func initBridgeStandaloneInitOfficeWatchBridge() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitOfficeWatchBridge() from golang/src/process/bridge/officeWatchBridge.go",
	))
}

func initBridgeStandaloneInitChannelBridge(channelRepo any) {
	_ = channelRepo
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitChannelBridge(channelRepo) from golang/src/process/bridge/channelBridge.go",
	))
}

func initBridgeStandaloneInitDatabaseBridge(repo any) {
	_ = repo
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitDatabaseBridge(repo) from golang/src/process/bridge/databaseBridge.go",
	))
}

func initBridgeStandaloneInitExtensionsBridge(repo any, workerTaskManager any) {
	_, _ = repo, workerTaskManager
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitExtensionsBridge(repo, workerTaskManager) from golang/src/process/bridge/extensionsBridge.go",
	))
}

func initBridgeStandaloneInitSystemSettingsBridge() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitSystemSettingsBridge() from golang/src/process/bridge/systemSettingsBridge.go",
	))
}

func initBridgeStandaloneInitCronBridge() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitCronBridge() from golang/src/process/bridge/cronBridge.go",
	))
}

func initBridgeStandaloneInitMcpBridge() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitMcpBridge() from golang/src/process/bridge/mcpBridge.go",
	))
}

func initBridgeStandaloneInitNotificationBridge() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitNotificationBridge() from golang/src/process/bridge/notificationBridge.go",
	))
}

func initBridgeStandaloneInitTaskBridge(workerTaskManager any) {
	_ = workerTaskManager
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitTaskBridge(workerTaskManager) from golang/src/process/bridge/taskBridge.go",
	))
}

func initBridgeStandaloneInitStarOfficeBridge() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitStarOfficeBridge() from golang/src/process/bridge/starOfficeBridge.go",
	))
}

func initBridgeStandaloneInitSpeechToTextBridge() {
	panic(initBridgeStandaloneTodo(
		"wire process/bridge.InitSpeechToTextBridge() from golang/src/process/bridge/speechToTextBridge.go",
	))
}

func initBridgeStandaloneInitializeAcpDetector() {
	panic(initBridgeStandaloneTodo(
		"wire process/agent/acp.AcpDetectorInstance.Initialize() from golang/src/process/agent/acp/AcpDetector.go",
	))
}

func initBridgeStandaloneTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
