/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package platform

import (
	"path/filepath"
	"runtime"
)

// electronWorkerProcess wraps Electron's UtilityProcess.
// Since Go cannot directly call Electron APIs, the actual implementation
// is delegated to external bindings (marked with TODO(refactor-go)).
type electronWorkerProcess struct {
	// TODO(refactor-go): store the external Electron UtilityProcess handle here.
}

// PostMessage sends a message to the worker process.
func (e *electronWorkerProcess) PostMessage(message any) {
	// TODO(refactor-go): call the bound Electron utilityProcess.postMessage API.
	_ = message
}

// On registers an event handler for the worker process.
func (e *electronWorkerProcess) On(event string, handler func(args ...any)) IWorkerProcess {
	// TODO(refactor-go): call the bound Electron UtilityProcess.on API.
	_ = event
	_ = handler
	return e
}

// Kill terminates the worker process.
func (e *electronWorkerProcess) Kill() {
	// TODO(refactor-go): call the bound Electron UtilityProcess.kill API.
}

// electronPlatformPaths implements IPlatformPaths using Electron app APIs.
type electronPlatformPaths struct{}

// GetDataDir returns the persistent user data directory.
// Equivalent to app.getPath("userData").
func (e *electronPlatformPaths) GetDataDir() string {
	// TODO(refactor-go): return Electron app.getPath("userData").
	return ""
}

// GetTempDir returns the OS temp directory.
func (e *electronPlatformPaths) GetTempDir() string {
	// TODO(refactor-go): return Electron app.getPath("temp").
	return ""
}

// GetHomeDir returns the user home directory.
func (e *electronPlatformPaths) GetHomeDir() string {
	// TODO(refactor-go): return Electron app.getPath("home").
	return ""
}

// GetLogsDir returns the application log directory.
// Falls back to <userData>/logs if logs path is not available.
func (e *electronPlatformPaths) GetLogsDir() string {
	// TODO(refactor-go): call Electron app.getPath("logs") first and return it
	// when available. The fallback branch below preserves the TS catch block.
	userData := e.GetDataDir()
	if userData == "" {
		return ""
	}
	return filepath.Join(userData, "logs")
}

// GetAppPath returns the root path of the application bundle.
func (e *electronPlatformPaths) GetAppPath() *string {
	// TODO(refactor-go): return Electron app.getAppPath().
	return nil
}

// IsPackaged returns true when running from a packaged Electron build.
func (e *electronPlatformPaths) IsPackaged() bool {
	// TODO(refactor-go): return Electron app.isPackaged.
	return false
}

// GetSystemPath returns well-known system paths such as desktop, home, and downloads.
func (e *electronPlatformPaths) GetSystemPath(name SystemPathName) *string {
	// TODO(refactor-go): return Electron app.getPath(string(name)).
	_ = name
	return nil
}

// GetName returns the application name.
func (e *electronPlatformPaths) GetName() string {
	// TODO(refactor-go): return Electron app.getName().
	return ""
}

// GetVersion returns the application version string.
func (e *electronPlatformPaths) GetVersion() string {
	// TODO(refactor-go): return Electron app.getVersion().
	return ""
}

// NeedsCliSafeSymlinks returns true for Electron on macOS.
// This is where userData lives under "Application Support" and contains spaces.
func (e *electronPlatformPaths) NeedsCliSafeSymlinks() bool {
	return runtime.GOOS == "darwin"
}

// electronWorkerFactory creates worker child processes using Electron utilityProcess.
type electronWorkerFactory struct {
	paths IPlatformPaths
}

func mergeElectronWorkerEnv(dataDir string, env map[string]string) map[string]string {
	mergedEnv := map[string]string{
		"DATA_DIR": dataDir,
	}

	for key, value := range env {
		mergedEnv[key] = value
	}

	return mergedEnv
}

// Fork creates a new worker process.
// Propagates DATA_DIR so utility processes can use NodePlatformServices
// without needing access to app.getPath (unavailable in utility process).
func (e *electronWorkerFactory) Fork(modulePath string, args []string, options WorkerForkOptions) IWorkerProcess {
	resolvedOptions := WorkerForkOptions{
		Cwd: options.Cwd,
		Env: mergeElectronWorkerEnv(e.paths.GetDataDir(), options.Env),
	}

	// TODO(refactor-go): call Electron utilityProcess.fork(modulePath, args, {
	//   cwd: opts.cwd,
	//   env: { DATA_DIR: app.getPath("userData"), ...opts.env },
	// }).
	_ = modulePath
	_ = args
	_ = resolvedOptions
	return &electronWorkerProcess{}
}

// electronPowerManager implements IPowerManager using Electron powerSaveBlocker API.
type electronPowerManager struct{}

// PreventSleep prevents the system from sleeping.
// Returns a handle ID, or nil when not supported.
func (e *electronPowerManager) PreventSleep() *int {
	// TODO(refactor-go): call Electron
	// powerSaveBlocker.start("prevent-app-suspension").
	return nil
}

// AllowSleep allows the system to sleep.
// id may be nil; treats that as a safe no-op.
func (e *electronPowerManager) AllowSleep(id *int) {
	if id == nil {
		return
	}

	// TODO(refactor-go): call Electron powerSaveBlocker.stop(*id).
}

// PreventDisplaySleep prevents the display, and therefore the system, from sleeping.
// This is stronger than PreventSleep.
func (e *electronPowerManager) PreventDisplaySleep() *int {
	// TODO(refactor-go): call Electron
	// powerSaveBlocker.start("prevent-display-sleep").
	return nil
}

// electronNotificationService implements INotificationService using Electron Notification API.
type electronNotificationService struct{}

// Send sends a system notification.
func (e *electronNotificationService) Send(options NotificationOptions) {
	// TODO(refactor-go): call new Notification({ title, body }).show().
	_ = options
}

// ElectronPlatformServices mirrors the TS aggregate exported from
// src/common/platform/ElectronPlatformServices.ts and reuses the shared
// IPlatformServices contract shape.
type ElectronPlatformServices = IPlatformServices

// NewElectronPlatformServices creates a new Electron-specific platform services instance.
func NewElectronPlatformServices() *ElectronPlatformServices {
	paths := &electronPlatformPaths{}
	return &ElectronPlatformServices{
		Paths:        paths,
		Worker:       &electronWorkerFactory{paths: paths},
		Power:        &electronPowerManager{},
		Notification: &electronNotificationService{},
	}
}
