/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package i18n

import (
	"fmt"
	"log"
	"strings"
	"sync"
)

const (
	languageKey    = "aionui_language"
	systemLanguage = "system"
)

// TODO(refactor-go): Replace these placeholder resource maps with the Go
// mirrors of mobile/src/i18n/locales/en-US.json and zh-CN.json once the mobile
// locale assets are migrated into the Go runtime.
var resources = map[string]I18nResourceBundle{
	"en-US": {
		Translation: map[string]any{},
	},
	"zh-CN": {
		Translation: map[string]any{},
	},
}

type I18nResourceBundle struct {
	Translation map[string]any `json:"translation"`
}

type I18nInterpolationOptions struct {
	EscapeValue bool `json:"escapeValue"`
}

type I18nReactOptions struct {
	UseSuspense bool `json:"useSuspense"`
}

type I18nInitOptions struct {
	Resources     map[string]I18nResourceBundle `json:"resources"`
	Lng           string                        `json:"lng"`
	FallbackLng   string                        `json:"fallbackLng"`
	Interpolation I18nInterpolationOptions      `json:"interpolation"`
	React         I18nReactOptions              `json:"react"`
}

// I18nRuntime mirrors the minimum i18n instance surface directly consumed by
// mobile/src/i18n/index.ts.
type I18nRuntime interface {
	Init(options I18nInitOptions) error
	ChangeLanguage(language string) error
}

var (
	i18nRuntimeMu  sync.RWMutex
	i18nRuntimeRef I18nRuntime
)

func GetI18n() I18nRuntime {
	i18nRuntimeMu.RLock()
	defer i18nRuntimeMu.RUnlock()

	return i18nRuntimeRef
}

func InitI18n() (I18nRuntime, error) {
	runtime, err := getOrCreateI18nRuntime()
	if err != nil {
		return nil, err
	}

	lng := getInitialLanguage()
	if err := runtime.Init(I18nInitOptions{
		Resources:   cloneResources(resources),
		Lng:         lng,
		FallbackLng: "en-US",
		Interpolation: I18nInterpolationOptions{
			EscapeValue: false,
		},
		React: I18nReactOptions{
			UseSuspense: false,
		},
	}); err != nil {
		return nil, err
	}

	return runtime, nil
}

func ChangeLanguage(lang string) error {
	if err := i18nStorageSetItem(languageKey, lang); err != nil {
		log.Printf("[i18n] Failed to change language: %v", err)
		return err
	}

	runtime, err := getOrCreateI18nRuntime()
	if err != nil {
		log.Printf("[i18n] Failed to change language: %v", err)
		return err
	}

	targetLanguage := lang
	if lang == systemLanguage {
		targetLanguage = detectDeviceLanguage()
	}

	if err := runtime.ChangeLanguage(targetLanguage); err != nil {
		log.Printf("[i18n] Failed to change language: %v", err)
		return err
	}

	return nil
}

func GetLanguagePreference() string {
	stored, err := i18nStorageGetItem(languageKey)
	if err != nil {
		return systemLanguage
	}
	if stored == "" {
		return systemLanguage
	}

	return stored
}

func detectDeviceLanguage() string {
	deviceLocale, err := i18nGetDeviceLocale()
	if err != nil || deviceLocale == "" {
		deviceLocale = "en"
	}

	if strings.HasPrefix(strings.ToLower(deviceLocale), "zh") {
		return "zh-CN"
	}

	return "en-US"
}

func getInitialLanguage() string {
	stored, err := i18nStorageGetItem(languageKey)
	if err == nil {
		if stored == systemLanguage {
			return detectDeviceLanguage()
		}
		if stored != "" {
			if _, exists := resources[stored]; exists {
				return stored
			}
		}
	}

	return detectDeviceLanguage()
}

func getOrCreateI18nRuntime() (I18nRuntime, error) {
	i18nRuntimeMu.RLock()
	current := i18nRuntimeRef
	i18nRuntimeMu.RUnlock()
	if current != nil {
		return current, nil
	}

	runtime, err := newI18nRuntime()
	if err != nil {
		return nil, err
	}

	i18nRuntimeMu.Lock()
	defer i18nRuntimeMu.Unlock()
	if i18nRuntimeRef == nil {
		i18nRuntimeRef = runtime
	}

	return i18nRuntimeRef, nil
}

func cloneResources(input map[string]I18nResourceBundle) map[string]I18nResourceBundle {
	cloned := make(map[string]I18nResourceBundle, len(input))
	for locale, bundle := range input {
		cloned[locale] = I18nResourceBundle{
			Translation: cloneTranslationMap(bundle.Translation),
		}
	}
	return cloned
}

func cloneTranslationMap(input map[string]any) map[string]any {
	if input == nil {
		return map[string]any{}
	}

	cloned := make(map[string]any, len(input))
	for key, value := range input {
		cloned[key] = value
	}
	return cloned
}

func newI18nRuntime() (I18nRuntime, error) {
	return nil, fmt.Errorf("TODO(refactor-go): wire i18n runtime for process/services/i18n")
}

func i18nGetDeviceLocale() (string, error) {
	return "", fmt.Errorf("TODO(refactor-go): wire expo-localization equivalent for device locale detection")
}

func i18nStorageGetItem(_ string) (string, error) {
	return "", fmt.Errorf("TODO(refactor-go): wire AsyncStorage equivalent for process/services/i18n")
}

func i18nStorageSetItem(_, _ string) error {
	return fmt.Errorf("TODO(refactor-go): wire AsyncStorage equivalent for process/services/i18n")
}
