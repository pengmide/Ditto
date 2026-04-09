/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"

	extensions "ditto-golang/src/process/extensions"
)

var (
	envTemplateRegex = regexp.MustCompile(`\$\{env:([^}]+)\}`)

	globalStrictModeMu sync.Mutex
	globalStrictMode   *bool
)

type UndefinedEnvVariableError struct {
	VarName string
	message string
}

func (err *UndefinedEnvVariableError) Error() string {
	if err == nil {
		return ""
	}

	return err.message
}

func IsGlobalStrictMode() bool {
	globalStrictModeMu.Lock()
	defer globalStrictModeMu.Unlock()

	if globalStrictMode == nil {
		value := os.Getenv(extensions.AIONUI_STRICT_ENV_ENV)
		resolved := value == "1" || value == "true"
		globalStrictMode = &resolved
	}

	return *globalStrictMode
}

func ClearStrictModeCache() {
	globalStrictModeMu.Lock()
	globalStrictMode = nil
	globalStrictModeMu.Unlock()
}

func ResolveEnvTemplates(value string, options *extensions.EnvResolverOptions) (string, error) {
	strictMode := IsGlobalStrictMode()
	if options != nil && options.StrictMode != nil {
		strictMode = *options.StrictMode
	}

	undefinedVars := make([]string, 0)
	matches := envTemplateRegex.FindAllStringSubmatchIndex(value, -1)
	if len(matches) == 0 {
		return value, nil
	}

	var builder strings.Builder
	lastIndex := 0

	for _, match := range matches {
		fullStart := match[0]
		fullEnd := match[1]
		varNameStart := match[2]
		varNameEnd := match[3]

		builder.WriteString(value[lastIndex:fullStart])

		varName := value[varNameStart:varNameEnd]
		envValue, ok := os.LookupEnv(varName)
		if !ok {
			undefinedVars = append(undefinedVars, varName)
			if strictMode {
				return "", &UndefinedEnvVariableError{
					VarName: varName,
					message: fmt.Sprintf(
						`[Extensions] Strict mode: Required environment variable "%s" is not defined. Set the variable or disable strict mode (%s=0).`,
						varName,
						extensions.AIONUI_STRICT_ENV_ENV,
					),
				}
			}

			writeEnvWarning("[Extensions] Environment variable not defined: " + varName)
		} else {
			builder.WriteString(envValue)
		}

		lastIndex = fullEnd
	}

	builder.WriteString(value[lastIndex:])

	if !strictMode && len(undefinedVars) > 0 {
		writeEnvWarning(
			fmt.Sprintf(
				`[Extensions] %d undefined environment variable(s): %s. Enable strict mode (%s=1) to catch these errors early.`,
				len(undefinedVars),
				strings.Join(undefinedVars, ", "),
				extensions.AIONUI_STRICT_ENV_ENV,
			),
		)
	}

	return builder.String(), nil
}

func ResolveEnvInObject(obj any, options *extensions.EnvResolverOptions) (any, error) {
	switch typed := obj.(type) {
	case string:
		return ResolveEnvTemplates(typed, options)
	case []any:
		resolved := make([]any, len(typed))
		for index, item := range typed {
			value, err := ResolveEnvInObject(item, options)
			if err != nil {
				return nil, err
			}
			resolved[index] = value
		}
		return resolved, nil
	case map[string]any:
		resolved := make(map[string]any, len(typed))
		for key, value := range typed {
			nextValue, err := ResolveEnvInObject(value, options)
			if err != nil {
				return nil, err
			}
			resolved[key] = nextValue
		}
		return resolved, nil
	default:
		return obj, nil
	}
}

func writeEnvWarning(message string) {
	_, _ = os.Stderr.WriteString(message + "\n")
}
