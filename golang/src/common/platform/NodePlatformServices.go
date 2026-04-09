/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type nodePackageInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type nodeWorkerProcess struct {
	// TODO(refactor-go): store the external Node child_process handle here.
}

func (process *nodeWorkerProcess) PostMessage(message any) {
	// TODO(refactor-go): call the bound child_process.send(message) API.
	_ = message
}

func (process *nodeWorkerProcess) On(event string, handler func(args ...any)) IWorkerProcess {
	// TODO(refactor-go): call the bound child_process.on(event, handler) API.
	_ = event
	_ = handler
	return process
}

func (process *nodeWorkerProcess) Kill() {
	// TODO(refactor-go): call the bound child_process.kill() API.
}

type nodePlatformPaths struct{}

func (paths *nodePlatformPaths) GetDataDir() string {
	if dataDir := os.Getenv("DATA_DIR"); dataDir != "" {
		return dataDir
	}

	return filepath.Join(paths.GetHomeDir(), ".aionui-server")
}

func (paths *nodePlatformPaths) GetTempDir() string {
	return os.TempDir()
}

func (paths *nodePlatformPaths) GetHomeDir() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	return homeDir
}

func (paths *nodePlatformPaths) GetLogsDir() string {
	if logsDir := os.Getenv("LOGS_DIR"); logsDir != "" {
		return logsDir
	}

	return filepath.Join(paths.GetHomeDir(), ".aionui-server", "logs")
}

func (paths *nodePlatformPaths) GetAppPath() *string {
	currentDirectory, err := os.Getwd()
	if err != nil {
		return nil
	}

	return &currentDirectory
}

func (paths *nodePlatformPaths) IsPackaged() bool {
	return os.Getenv("IS_PACKAGED") == "true"
}

func (paths *nodePlatformPaths) GetSystemPath(_ SystemPathName) *string {
	return nil
}

func (paths *nodePlatformPaths) GetName() string {
	if nodePlatformPackageInfo.Name != "" {
		return nodePlatformPackageInfo.Name
	}

	return "aionui"
}

func (paths *nodePlatformPaths) GetVersion() string {
	if nodePlatformPackageInfo.Version != "" {
		return nodePlatformPackageInfo.Version
	}

	return "0.0.0"
}

func (paths *nodePlatformPaths) NeedsCliSafeSymlinks() bool {
	return false
}

type nodeWorkerFactory struct{}

func (factory *nodeWorkerFactory) Fork(modulePath string, args []string, options WorkerForkOptions) IWorkerProcess {
	// TODO(refactor-go): call child_process.fork(modulePath, args, {
	//   cwd: opts.cwd,
	//   env: opts.env,
	//   serialization: "advanced",
	// }).
	// The advanced serialization note is preserved from the TS source.
	_, _, _ = modulePath, args, options

	return &nodeWorkerProcess{}
}

type nodePowerManager struct{}

func (manager *nodePowerManager) PreventSleep() *int {
	return nil
}

func (manager *nodePowerManager) AllowSleep(_ *int) {
}

func (manager *nodePowerManager) PreventDisplaySleep() *int {
	return nil
}

type nodeNotificationService struct{}

func (service *nodeNotificationService) Send(_ NotificationOptions) {
}

// NodePlatformServices mirrors the TS aggregate exported from
// src/common/platform/NodePlatformServices.ts and reuses the shared
// IPlatformServices contract shape.
type NodePlatformServices = IPlatformServices

var nodePlatformPackageInfo = loadNodePlatformPackageInfo()

func NewNodePlatformServices() *NodePlatformServices {
	return &NodePlatformServices{
		Paths:        &nodePlatformPaths{},
		Worker:       &nodeWorkerFactory{},
		Power:        &nodePowerManager{},
		Notification: &nodeNotificationService{},
	}
}

func loadNodePlatformPackageInfo() nodePackageInfo {
	currentDirectory, err := os.Getwd()
	if err != nil {
		return nodePackageInfo{
			Name:    "aionui",
			Version: "0.0.0",
		}
	}

	packageJSONPath := filepath.Join(currentDirectory, "package.json")
	packageJSONData, err := os.ReadFile(packageJSONPath)
	if err != nil {
		return nodePackageInfo{
			Name:    "aionui",
			Version: "0.0.0",
		}
	}

	var packageInfo nodePackageInfo
	if err := json.Unmarshal(packageJSONData, &packageInfo); err != nil {
		return nodePackageInfo{
			Name:    "aionui",
			Version: "0.0.0",
		}
	}

	return packageInfo
}
