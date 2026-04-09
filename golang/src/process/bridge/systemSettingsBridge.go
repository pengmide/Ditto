/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"fmt"
	"log"

	"ditto-golang/src/common/adapter"
	commonPlatform "ditto-golang/src/common/platform"
	processUtils "ditto-golang/src/process/utils"
)

type systemSettingsBridgeCloseToTrayChangeListener func(enabled bool)
type systemSettingsBridgeLanguageChangeListener func()

var (
	systemSettingsBridgeKeepAwakeBlockerID    *int
	systemSettingsBridgeChangeListener        systemSettingsBridgeCloseToTrayChangeListener
	systemSettingsBridgeLanguageChangeHandler systemSettingsBridgeLanguageChangeListener

	// Temporary injection points for the Go mirrors of:
	// - src/common/platform.getPlatformServices()
	// - src/process/services/i18n.changeLanguage()
	systemSettingsBridgeGetPlatformServices func() *commonPlatform.IPlatformServices
	systemSettingsBridgeChangeLanguage      func(language string) error
)

// OnCloseToTrayChanged mirrors onCloseToTrayChanged() in
// src/process/bridge/systemSettingsBridge.ts.
func OnCloseToTrayChanged(listener systemSettingsBridgeCloseToTrayChangeListener) {
	systemSettingsBridgeChangeListener = listener
}

// OnLanguageChanged mirrors onLanguageChanged() in
// src/process/bridge/systemSettingsBridge.ts.
func OnLanguageChanged(listener systemSettingsBridgeLanguageChangeListener) {
	systemSettingsBridgeLanguageChangeHandler = listener
}

// InitSystemSettingsBridge mirrors src/process/bridge/systemSettingsBridge.ts.
func InitSystemSettingsBridge() {
	adapter.SystemSettings.GetCloseToTray.Provider(func(struct{}) (bool, error) {
		return systemSettingsBridgeGetBoolConfig("system.closeToTray", false)
	})

	adapter.SystemSettings.SetCloseToTray.Provider(func(request struct {
		Enabled bool `json:"enabled"`
	}) (struct{}, error) {
		if _, err := processUtils.ProcessConfig.Set("system.closeToTray", request.Enabled); err != nil {
			return struct{}{}, err
		}

		if systemSettingsBridgeChangeListener != nil {
			systemSettingsBridgeChangeListener(request.Enabled)
		}

		return struct{}{}, nil
	})

	adapter.SystemSettings.GetNotificationEnabled.Provider(func(struct{}) (bool, error) {
		return systemSettingsBridgeGetBoolConfig("system.notificationEnabled", true)
	})

	adapter.SystemSettings.SetNotificationEnabled.Provider(func(request struct {
		Enabled bool `json:"enabled"`
	}) (struct{}, error) {
		if _, err := processUtils.ProcessConfig.Set("system.notificationEnabled", request.Enabled); err != nil {
			return struct{}{}, err
		}

		return struct{}{}, nil
	})

	adapter.SystemSettings.GetCronNotificationEnabled.Provider(func(struct{}) (bool, error) {
		return systemSettingsBridgeGetBoolConfig("system.cronNotificationEnabled", false)
	})

	adapter.SystemSettings.SetCronNotificationEnabled.Provider(func(request struct {
		Enabled bool `json:"enabled"`
	}) (struct{}, error) {
		if _, err := processUtils.ProcessConfig.Set("system.cronNotificationEnabled", request.Enabled); err != nil {
			return struct{}{}, err
		}

		return struct{}{}, nil
	})

	adapter.SystemSettings.GetKeepAwake.Provider(func(struct{}) (bool, error) {
		return systemSettingsBridgeGetBoolConfig("system.keepAwake", false)
	})

	adapter.SystemSettings.SetKeepAwake.Provider(func(request struct {
		Enabled bool `json:"enabled"`
	}) (struct{}, error) {
		if _, err := processUtils.ProcessConfig.Set("system.keepAwake", request.Enabled); err != nil {
			return struct{}{}, err
		}

		power, err := systemSettingsBridgeGetPowerManager()
		if err != nil {
			return struct{}{}, err
		}

		if request.Enabled && systemSettingsBridgeKeepAwakeBlockerID == nil {
			systemSettingsBridgeKeepAwakeBlockerID = power.PreventDisplaySleep()
		} else if !request.Enabled && systemSettingsBridgeKeepAwakeBlockerID != nil {
			power.AllowSleep(systemSettingsBridgeKeepAwakeBlockerID)
			systemSettingsBridgeKeepAwakeBlockerID = nil
		}

		return struct{}{}, nil
	})

	adapter.SystemSettings.ChangeLanguage.Provider(func(request struct {
		Language string `json:"language"`
	}) (struct{}, error) {
		if err := adapter.SystemSettings.LanguageChanged.Emit(struct {
			Language string `json:"language"`
		}{
			Language: request.Language,
		}); err != nil {
			log.Printf("[SystemSettings] Failed to emit languageChanged: %v", err)
		}

		if systemSettingsBridgeLanguageChangeHandler != nil {
			systemSettingsBridgeLanguageChangeHandler()
		}

		go func(language string) {
			if err := systemSettingsBridgeRunChangeLanguage(language); err != nil {
				log.Printf("[SystemSettings] Main process changeLanguage failed: %v", err)
			}
		}(request.Language)

		return struct{}{}, nil
	})

	go func() {
		enabled, err := systemSettingsBridgeGetBoolConfig("system.keepAwake", false)
		if err != nil {
			log.Printf("[SystemSettings] Failed to restore keep-awake: %v", err)
			return
		}

		if !enabled {
			return
		}

		power, err := systemSettingsBridgeGetPowerManager()
		if err != nil {
			log.Printf("[SystemSettings] Failed to restore keep-awake: %v", err)
			return
		}

		systemSettingsBridgeKeepAwakeBlockerID = power.PreventDisplaySleep()
		log.Printf("[SystemSettings] Keep-awake restored on startup")
	}()

	adapter.SystemSettings.GetSaveUploadToWorkspace.Provider(func(struct{}) (bool, error) {
		return systemSettingsBridgeGetBoolConfig("upload.saveToWorkspace", false)
	})

	adapter.SystemSettings.SetSaveUploadToWorkspace.Provider(func(request struct {
		Enabled bool `json:"enabled"`
	}) (struct{}, error) {
		if _, err := processUtils.ProcessConfig.Set("upload.saveToWorkspace", request.Enabled); err != nil {
			return struct{}{}, err
		}

		return struct{}{}, nil
	})
}

func systemSettingsBridgeGetBoolConfig(key string, defaultValue bool) (bool, error) {
	value, err := processUtils.ProcessConfig.Get(key)
	if err != nil {
		return defaultValue, err
	}

	if value == nil {
		return defaultValue, nil
	}

	typedValue, ok := value.(bool)
	if !ok {
		return defaultValue, nil
	}

	return typedValue, nil
}

func systemSettingsBridgeGetPowerManager() (commonPlatform.IPowerManager, error) {
	if systemSettingsBridgeGetPlatformServices == nil {
		return nil, systemSettingsBridgeTodo(
			"wire common/platform.getPlatformServices() before using system keep-awake settings",
		)
	}

	platformServices := systemSettingsBridgeGetPlatformServices()
	if platformServices == nil {
		return nil, systemSettingsBridgeTodo(
			"common/platform.getPlatformServices() returned nil while using system keep-awake settings",
		)
	}

	if platformServices.Power == nil {
		return nil, systemSettingsBridgeTodo(
			"wire platform.Power before using system keep-awake settings",
		)
	}

	return platformServices.Power, nil
}

func systemSettingsBridgeRunChangeLanguage(language string) error {
	if systemSettingsBridgeChangeLanguage == nil {
		return systemSettingsBridgeTodo(
			"wire process/services/i18n.changeLanguage() before using system-settings:change-language",
		)
	}

	return systemSettingsBridgeChangeLanguage(language)
}

func systemSettingsBridgeTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
