/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package common

/**
 * @internal
 *
 * Null-safe Electron shim. Import ONLY from:
 *   - src/process/utils/tray.ts
 *   - src/process/services/conversionService.ts
 *   - src/common/platform/ElectronPlatformServices.ts (imports 'electron' directly, not this file)
 *
 * All other modules must use getPlatformServices() from '@/common/platform' instead.
 */

// TODO(refactor-go): Replace the injection points below with the concrete Go
// mirror of Electron runtime bindings once that layer exists.

type ElectronApp interface{}

type ElectronBrowserWindowClass interface{}

type ElectronMenuClass interface{}

type ElectronNativeImageClass interface{}

type ElectronNotificationClass interface{}

type ElectronTrayClass interface{}

// ElectronUtilityProcess mirrors the structural type for the module-level
// utilityProcess export (static side with fork()).
type ElectronUtilityProcessModule interface {
	Fork(
		modulePath string,
		args []string,
		options map[string]any,
	) any
}

// ElectronPowerSaveBlocker mirrors the structural type for the module-level
// powerSaveBlocker export.
type ElectronPowerSaveBlockerModule interface {
	Start(blockerType string) int
	Stop(id int)
	IsStarted(id int) bool
}

type ElectronNativeImageModule interface {
	CreateFromPath(path string) ElectronNativeImageClass
}

type ElectronModule struct {
	App              ElectronApp
	UtilityProcess   ElectronUtilityProcessModule
	PowerSaveBlocker ElectronPowerSaveBlockerModule
	BrowserWindow    ElectronBrowserWindowClass
	Menu             ElectronMenuClass
	NativeImage      ElectronNativeImageModule
	Notification     ElectronNotificationClass
	Tray             ElectronTrayClass
}

var (
	// TODO(refactor-go): Wire these to the real Electron environment/runtime check.
	electronSafeHasElectronRuntime func() bool
	electronSafeLoadElectronModule func() *ElectronModule
)

func loadElectron() *ElectronModule {
	if electronSafeHasElectronRuntime != nil && electronSafeHasElectronRuntime() {
		if electronSafeLoadElectronModule != nil {
			return electronSafeLoadElectronModule()
		}
	}
	return nil
}

var _electron = loadElectron()

var ElectronAppInstance ElectronApp

var ElectronUtilityProcess ElectronUtilityProcessModule

var ElectronPowerSaveBlocker ElectronPowerSaveBlockerModule

var ElectronBrowserWindow ElectronBrowserWindowClass

var ElectronNotification ElectronNotificationClass

var ElectronMenu ElectronMenuClass

var ElectronNativeImage ElectronNativeImageModule

var ElectronTray ElectronTrayClass

func init() {
	if _electron == nil {
		return
	}

	ElectronAppInstance = _electron.App
	ElectronUtilityProcess = _electron.UtilityProcess
	ElectronPowerSaveBlocker = _electron.PowerSaveBlocker
	ElectronBrowserWindow = _electron.BrowserWindow
	ElectronNotification = _electron.Notification
	ElectronMenu = _electron.Menu
	ElectronNativeImage = _electron.NativeImage
	ElectronTray = _electron.Tray
}
