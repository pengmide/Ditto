/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package config

import "strings"

// SupportedLanguage mirrors src/common/config/i18n.ts SupportedLanguage.
type SupportedLanguage string

// LocaleData mirrors src/common/config/i18n.ts LocaleData.
type LocaleData map[string]map[string]any

// I18nConfig mirrors src/common/config/i18n-config.json.
type I18nConfig struct {
	ReferenceLanguage  SupportedLanguage   `json:"referenceLanguage"`
	FallbackLanguage   SupportedLanguage   `json:"fallbackLanguage"`
	SupportedLanguages []SupportedLanguage `json:"supportedLanguages"`
	Modules            []string            `json:"modules"`
}

// I18nSwitcher mirrors the anonymous i18n object consumed by
// src/common/config/i18n.ts ensureAndSwitch().
type I18nSwitcher interface {
	HasResourceBundle(lng string, ns string) bool
	AddResourceBundle(lng string, ns string, resource map[string]any, deep bool, overwrite bool)
	ChangeLanguage(lng string) error
}

var (
	i18nConfig = GetI18nConfig()

	SupportedLanguages []SupportedLanguage = i18nConfig.SupportedLanguages
	DefaultLanguage    SupportedLanguage   = i18nConfig.FallbackLanguage
)

// GetI18nConfig mirrors the shared i18n config JSON used by the TS runtime.
func GetI18nConfig() I18nConfig {
	return I18nConfig{
		ReferenceLanguage: "en-US",
		FallbackLanguage:  "en-US",
		SupportedLanguages: []SupportedLanguage{
			"zh-CN",
			"en-US",
			"ja-JP",
			"zh-TW",
			"ko-KR",
			"tr-TR",
		},
		Modules: []string{
			"common",
			"agentMode",
			"update",
			"login",
			"fileSelection",
			"preview",
			"conversation",
			"settings",
			"messages",
			"mcp",
			"acp",
			"codex",
			"tools",
			"gemini",
			"cron",
			"starOffice",
			"guid",
			"agent",
			"team",
		},
	}
}

// NormalizeLanguageCode mirrors src/common/config/i18n.ts
// normalizeLanguageCode().
func NormalizeLanguageCode(language string) SupportedLanguage {
	normalized := strings.ReplaceAll(language, "_", "-")

	for _, supportedLanguage := range SupportedLanguages {
		if string(supportedLanguage) == normalized {
			return supportedLanguage
		}
	}

	langOnly := strings.ToLower(strings.Split(normalized, "-")[0])
	switch langOnly {
	case "zh":
		return SupportedLanguage("zh-CN")
	case "ja":
		return SupportedLanguage("ja-JP")
	case "ko":
		return SupportedLanguage("ko-KR")
	case "tr":
		return SupportedLanguage("tr-TR")
	default:
		return DefaultLanguage
	}
}

// IsPlainObject mirrors src/common/config/i18n.ts isPlainObject().
func IsPlainObject(value any) bool {
	if value == nil {
		return false
	}

	_, ok := value.(map[string]any)
	return ok
}

// MergeWithFallback mirrors src/common/config/i18n.ts mergeWithFallback().
func MergeWithFallback(fallback map[string]any, target map[string]any) map[string]any {
	merged := make(map[string]any, len(fallback))
	for key, value := range fallback {
		merged[key] = value
	}

	for key, value := range target {
		fallbackValue := merged[key]

		if IsPlainObject(fallbackValue) && IsPlainObject(value) {
			merged[key] = MergeWithFallback(fallbackValue.(map[string]any), value.(map[string]any))
			continue
		}

		merged[key] = value
	}

	return merged
}

// EnsureAndSwitch mirrors src/common/config/i18n.ts ensureAndSwitch().
func EnsureAndSwitch(
	i18n I18nSwitcher,
	lang string,
	getTranslation func(locale string) (map[string]any, error),
) error {
	normalizedLang := NormalizeLanguageCode(lang)
	normalizedLanguage := string(normalizedLang)

	if !i18n.HasResourceBundle(normalizedLanguage, "translation") {
		translation, err := getTranslation(normalizedLanguage)
		if err != nil {
			return err
		}

		i18n.AddResourceBundle(normalizedLanguage, "translation", translation, true, true)
	}

	return i18n.ChangeLanguage(normalizedLanguage)
}
