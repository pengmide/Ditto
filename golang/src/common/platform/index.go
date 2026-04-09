/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package platform

import (
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
)

// This file mirrors src/common/platform/index.ts.

type electronPlatformApp interface {
	GetPath(name string) string
	GetAppPath() string
	IsPackaged() bool
	GetName() string
	GetVersion() string
}

type platformRuntimeInfo struct {
	IsElectron  bool
	ProcessType string
}

var (
	platformServicesMu sync.RWMutex
	platformServices   *IPlatformServices

	// TODO(refactor-go): Replace these runtime hooks with direct Electron / Node
	// platform integrations once the surrounding platform layer is fully
	// migrated.
	platformGetRuntimeInfo = func() platformRuntimeInfo {
		return platformRuntimeInfo{}
	}
	platformGetElectronApp func() electronPlatformApp
)

func RegisterPlatformServices(services *IPlatformServices) {
	platformServicesMu.Lock()
	platformServices = services
	platformServicesMu.Unlock()
}

func IsElectronRuntime() bool {
	return platformGetRuntimeInfo().IsElectron
}

func GetPlatformServices() *IPlatformServices {
	platformServicesMu.RLock()
	existing := platformServices
	platformServicesMu.RUnlock()
	if existing != nil {
		return existing
	}

	platformServicesMu.Lock()
	defer platformServicesMu.Unlock()

	if platformServices != nil {
		return platformServices
	}

	runtimeInfo := platformGetRuntimeInfo()
	if !runtimeInfo.IsElectron {
		panic(platformError(
			"Services not registered. Call registerPlatformServices() before using platform APIs.",
		))
	}

	if runtimeInfo.ProcessType != "browser" {
		platformServices = NewNodePlatformServices()
		if platformServices == nil {
			panic(platformTodo(
				"common/platform.NewNodePlatformServices() returned <nil> during GetPlatformServices() fallback",
			))
		}

		return platformServices
	}

	if platformGetElectronApp == nil {
		panic(platformTodo(
			"wire Electron app access before using GetPlatformServices() auto-registration fallback",
		))
	}

	app := platformGetElectronApp()
	if app == nil {
		panic(platformTodo(
			"Electron app access returned <nil> during GetPlatformServices() auto-registration fallback",
		))
	}

	paths := &inlineElectronPlatformPaths{
		app: app,
	}
	platformServices = &IPlatformServices{
		Paths:        paths,
		Worker:       &inlineUnavailableWorkerFactory{},
		Power:        &inlineNoopPowerManager{},
		Notification: &inlineNoopNotificationService{},
	}

	return platformServices
}

// IPlatformServices, IPlatformPaths, IWorkerProcess, IWorkerProcessFactory,
// IPowerManager, and INotificationService are already exported at the package
// level in Go, so no extra re-export declarations are needed here.

type inlineElectronPlatformPaths struct {
	app electronPlatformApp
}

func (p *inlineElectronPlatformPaths) GetDataDir() string {
	return p.app.GetPath("userData")
}

func (p *inlineElectronPlatformPaths) GetTempDir() string {
	return p.app.GetPath("temp")
}

func (p *inlineElectronPlatformPaths) GetHomeDir() string {
	return p.app.GetPath("home")
}

func (p *inlineElectronPlatformPaths) GetLogsDir() string {
	logsDir, ok := platformSafeAppPath(p.app, "logs")
	if ok && logsDir != "" {
		return logsDir
	}

	userData := p.app.GetPath("userData")
	if userData == "" {
		return ""
	}

	return filepath.Join(userData, "logs")
}

func (p *inlineElectronPlatformPaths) GetAppPath() *string {
	value := p.app.GetAppPath()
	return platformStringPointer(value)
}

func (p *inlineElectronPlatformPaths) IsPackaged() bool {
	return p.app.IsPackaged()
}

func (p *inlineElectronPlatformPaths) GetSystemPath(name SystemPathName) *string {
	value := p.app.GetPath(string(name))
	return platformStringPointer(value)
}

func (p *inlineElectronPlatformPaths) GetName() string {
	return p.app.GetName()
}

func (p *inlineElectronPlatformPaths) GetVersion() string {
	return p.app.GetVersion()
}

func (p *inlineElectronPlatformPaths) NeedsCliSafeSymlinks() bool {
	return runtime.GOOS == "darwin"
}

type inlineUnavailableWorkerFactory struct{}

func (f *inlineUnavailableWorkerFactory) Fork(modulePath string, args []string, options WorkerForkOptions) IWorkerProcess {
	_, _, _ = modulePath, args, options
	panic(platformError("Worker not available before registerPlatformServices()"))
}

type inlineNoopPowerManager struct{}

func (m *inlineNoopPowerManager) PreventSleep() *int {
	return nil
}

func (m *inlineNoopPowerManager) AllowSleep(id *int) {
	_ = id
}

func (m *inlineNoopPowerManager) PreventDisplaySleep() *int {
	return nil
}

type inlineNoopNotificationService struct{}

func (s *inlineNoopNotificationService) Send(options NotificationOptions) {
	_ = options
}

func platformStringPointer(value string) *string {
	copied := value
	return &copied
}

func platformSafeAppPath(app electronPlatformApp, name string) (value string, ok bool) {
	defer func() {
		if recover() != nil {
			value = ""
			ok = false
		}
	}()

	return app.GetPath(name), true
}

func platformError(message string) error {
	return fmt.Errorf("[Platform] %s", message)
}

func platformTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
