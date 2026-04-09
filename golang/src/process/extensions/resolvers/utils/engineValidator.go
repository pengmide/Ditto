/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"

	extensions "ditto-golang/src/process/extensions"
)

const EXTENSION_API_VERSION = "1.0.0"

var AIONUI_VERSION = getAionUIVersion()

type EngineValidationResult struct {
	Valid         bool     `json:"valid"`
	ExtensionName string   `json:"extensionName"`
	Issues        []string `json:"issues"`
}

type EngineCompatibilityIssue struct {
	Extension extensions.LoadedExtension `json:"extension"`
	Issues    []string                   `json:"issues"`
}

func getAionUIVersion() string {
	if appVersion := tryGetRuntimeVersion(); appVersion != "" {
		return appVersion
	}

	for _, candidate := range packageJSONCandidates() {
		version, ok := readPackageVersion(candidate)
		if ok {
			return version
		}
	}

	if version := os.Getenv("npm_package_version"); version != "" {
		return version
	}

	return "0.0.0"
}

func tryGetRuntimeVersion() string {
	// TODO(refactor-go): wire common/platform.getPlatformServices().paths.getVersion()
	// once golang/src/common/platform/index.go exists.
	return ""
}

func packageJSONCandidates() []string {
	candidates := make([]string, 0, 4)

	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(cwd, "package.json"))
	}

	if _, filename, _, ok := runtime.Caller(0); ok {
		fileDir := filepath.Dir(filename)
		candidates = append(
			candidates,
			filepath.Join(fileDir, "../../package.json"),
			filepath.Join(fileDir, "../../../package.json"),
			filepath.Join(fileDir, "../../../../../../package.json"),
		)
	}

	return candidates
}

func readPackageVersion(candidate string) (string, bool) {
	data, err := os.ReadFile(candidate)
	if err != nil {
		return "", false
	}

	var pkg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return "", false
	}

	if pkg.Version == "" {
		return "", false
	}

	return pkg.Version, true
}

func ValidateEngineCompatibility(extension extensions.LoadedExtension) EngineValidationResult {
	result := EngineValidationResult{
		Valid:         true,
		ExtensionName: extension.Manifest.Name,
		Issues:        make([]string, 0),
	}

	engine := extension.Manifest.Engine
	apiVersion := extension.Manifest.APIVersion

	if engine != nil && engine.AionUI != nil {
		if !satisfiesVersion(AIONUI_VERSION, *engine.AionUI) {
			result.Valid = false
			result.Issues = append(
				result.Issues,
				`Extension "`+extension.Manifest.Name+`" requires AionUI `+*engine.AionUI+` but current version is `+AIONUI_VERSION,
			)
		}
	}

	if apiVersion != nil {
		if !satisfiesVersion(EXTENSION_API_VERSION, *apiVersion) {
			result.Valid = false
			result.Issues = append(
				result.Issues,
				`Extension "`+extension.Manifest.Name+`" requires extension API `+*apiVersion+` but current API is `+EXTENSION_API_VERSION,
			)
		}
	}

	return result
}

func FilterByEngineCompatibility(
	extensionsList []extensions.LoadedExtension,
) (compatible []extensions.LoadedExtension, incompatible []EngineCompatibilityIssue) {
	compatible = make([]extensions.LoadedExtension, 0)
	incompatible = make([]EngineCompatibilityIssue, 0)

	for _, extension := range extensionsList {
		result := ValidateEngineCompatibility(extension)
		if result.Valid {
			compatible = append(compatible, extension)
			continue
		}

		incompatible = append(incompatible, EngineCompatibilityIssue{
			Extension: extension,
			Issues:    result.Issues,
		})

		for _, issue := range result.Issues {
			_, _ = os.Stderr.WriteString("[Extensions] Engine incompatibility: " + issue + "\n")
		}
	}

	return compatible, incompatible
}
