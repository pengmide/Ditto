/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"ditto-golang/src/common/adapter"
	commonPlatform "ditto-golang/src/common/platform"
	processUtils "ditto-golang/src/process/utils"
)

var (
	// Temporary injection point for the Go mirror of:
	// - src/common/platform.getPlatformServices()
	notificationBridgeGetPlatformServices func() *commonPlatform.IPlatformServices
)

// ShowNotification mirrors src/process/bridge/notificationBridge.ts
// showNotification().
func ShowNotification(options adapter.INotificationOptions) error {
	notificationEnabled, err := notificationBridgeIsEnabled()
	if err != nil {
		return err
	}

	if !notificationEnabled {
		return nil
	}

	iconPath := getNotificationIcon()

	notificationService, err := notificationBridgeGetPlatformNotification()
	if err != nil {
		log.Printf("[Notification] Error creating notification: %v", err)
		return nil
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[Notification] Error creating notification: %v", recovered)
		}
	}()

	notificationService.Send(commonPlatform.NotificationOptions{
		Title: options.Title,
		Body:  options.Body,
		Icon:  iconPath,
	})

	return nil
}

// InitNotificationBridge mirrors src/process/bridge/notificationBridge.ts
// initNotificationBridge().
func InitNotificationBridge() {
	adapter.Notification.Show.Provider(func(options adapter.INotificationOptions) (struct{}, error) {
		return struct{}{}, ShowNotification(options)
	})
}

func getNotificationIcon() *string {
	defer func() {
		_ = recover()
	}()

	platformPaths, err := notificationBridgeGetPlatformPaths()
	if err != nil {
		return nil
	}

	var resourcesPath string
	if platformPaths.IsPackaged() {
		// TODO(refactor-go): Replace this with the direct Go mirror of
		// process.resourcesPath once the Electron main-process runtime exposes it.
		return nil
	}

	cwd, err := os.Getwd()
	if err != nil {
		return nil
	}
	resourcesPath = filepath.Join(cwd, "resources")

	iconPath := filepath.Join(resourcesPath, "app.png")
	if _, err := os.Stat(iconPath); err != nil {
		return nil
	}

	return &iconPath
}

func notificationBridgeIsEnabled() (bool, error) {
	notificationEnabled, err := processUtils.ProcessConfig.Get("system.notificationEnabled")
	if err != nil {
		return false, err
	}

	if typedValue, ok := notificationEnabled.(bool); ok && !typedValue {
		return false, nil
	}

	return true, nil
}

func notificationBridgeGetPlatformPaths() (commonPlatform.IPlatformPaths, error) {
	if notificationBridgeGetPlatformServices == nil {
		return nil, notificationBridgeTodo(
			"wire common/platform.getPlatformServices() before using notifications",
		)
	}

	platformServices := notificationBridgeGetPlatformServices()
	if platformServices == nil {
		return nil, notificationBridgeTodo(
			"common/platform.getPlatformServices() returned nil while using notifications",
		)
	}

	if platformServices.Paths == nil {
		return nil, notificationBridgeTodo(
			"wire platform.Paths before using notifications",
		)
	}

	return platformServices.Paths, nil
}

func notificationBridgeGetPlatformNotification() (commonPlatform.INotificationService, error) {
	if notificationBridgeGetPlatformServices == nil {
		return nil, notificationBridgeTodo(
			"wire common/platform.getPlatformServices() before using notifications",
		)
	}

	platformServices := notificationBridgeGetPlatformServices()
	if platformServices == nil {
		return nil, notificationBridgeTodo(
			"common/platform.getPlatformServices() returned nil while using notifications",
		)
	}

	if platformServices.Notification == nil {
		return nil, notificationBridgeTodo(
			"wire platform.Notification before using notifications",
		)
	}

	return platformServices.Notification, nil
}

func notificationBridgeTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
