/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 *
 * Client-side CSRF helpers mirrored from the browser utility layer
 * 客户端 CSRF 工具函数，镜像浏览器侧工具层
 */

package middleware

import (
	"fmt"
	"net/url"
	"strings"
	"sync"

	webconfig "ditto-golang/src/process/webserver/config"
)

const (
	csrfClientExpiredAt = "Thu, 01 Jan 1970 00:00:00 GMT"
	csrfClientBodyKey   = "_csrf"
)

// TODO(refactor-go): Replace the temporary browser runtime abstractions below
// with the concrete Go mirrors of the WebUI/browser environment used by
// src/process/webserver/middleware/csrfClient.ts.
//
// This file intentionally keeps only the direct dependency edges and does not
// add a local browser shim.
type csrfClientDocumentRuntime interface {
	IsAvailable() bool
	Cookie() (string, error)
	SetCookie(value string) error
	Hostname() (string, error)
}

// TODO(refactor-go): Wire this logger from the shared runtime logger instead of
// implementing local logging behavior in this file.
type csrfClientLogger interface {
	Error(message string, err error)
}

// csrfClientMutableHeaders mirrors the minimal Headers.set(...) surface used by
// withCsrfHeader() in the TS source.
type csrfClientMutableHeaders interface {
	Set(name string, value string)
}

var (
	csrfClientRuntimeMu sync.RWMutex
	csrfClientRuntime   csrfClientDocumentRuntime

	csrfClientLoggerMu sync.RWMutex
	csrfClientLog      csrfClientLogger
)

// RegisterCSRFClientRuntime wires the external browser/document runtime used by
// this file without implementing it locally here.
func RegisterCSRFClientRuntime(runtime csrfClientDocumentRuntime) {
	csrfClientRuntimeMu.Lock()
	csrfClientRuntime = runtime
	csrfClientRuntimeMu.Unlock()
}

// RegisterCSRFClientLogger wires the external logger used by this file without
// implementing it locally here.
func RegisterCSRFClientLogger(logger csrfClientLogger) {
	csrfClientLoggerMu.Lock()
	csrfClientLog = logger
	csrfClientLoggerMu.Unlock()
}

// ClearCookie mirrors clearCookie(name, path = '/') from the TS source.
func ClearCookie(name string, path ...string) {
	defer func() {
		if recovered := recover(); recovered != nil {
			csrfClientLogRecovered("Failed to clear cookie:", recovered)
		}
	}()

	runtime := currentCSRFClientRuntime()
	if runtime == nil || !runtime.IsAvailable() {
		return
	}

	cookiePath := "/"
	if len(path) > 0 {
		cookiePath = path[0]
	}

	if err := runtime.SetCookie(csrfClientExpiredCookieValue(name, cookiePath, nil)); err != nil {
		csrfClientLogError("Failed to clear cookie:", err)
		return
	}

	if err := runtime.SetCookie(csrfClientExpiredCookieValue(name, "/", nil)); err != nil {
		csrfClientLogError("Failed to clear cookie:", err)
		return
	}

	hostname, err := runtime.Hostname()
	if err != nil {
		csrfClientLogError("Failed to clear cookie:", err)
		return
	}

	if err := runtime.SetCookie(csrfClientExpiredCookieValue(name, "/", &hostname)); err != nil {
		csrfClientLogError("Failed to clear cookie:", err)
	}
}

// ClearAllCookies mirrors clearAllCookies() from the TS source.
func ClearAllCookies() {
	defer func() {
		if recovered := recover(); recovered != nil {
			csrfClientLogRecovered("Failed to clear all cookies:", recovered)
		}
	}()

	runtime := currentCSRFClientRuntime()
	if runtime == nil || !runtime.IsAvailable() {
		return
	}

	cookieString, err := runtime.Cookie()
	if err != nil {
		csrfClientLogError("Failed to clear all cookies:", err)
		return
	}

	for _, cookie := range strings.Split(cookieString, ";") {
		name, _, _ := strings.Cut(cookie, "=")
		trimmedName := strings.TrimSpace(name)
		if trimmedName != "" {
			ClearCookie(trimmedName)
		}
	}
}

// GetCsrfToken mirrors getCsrfToken() from the TS source.
func GetCsrfToken() (token *string) {
	defer func() {
		if recovered := recover(); recovered != nil {
			csrfClientLogRecovered("Failed to get CSRF token:", recovered)
			token = nil
		}
	}()

	return readCookie(webconfig.CSRF_COOKIE_NAME)
}

// HasValidCsrfToken mirrors hasValidCsrfToken() from the TS source.
func HasValidCsrfToken() bool {
	token := GetCsrfToken()
	return token != nil && len(*token) > 0
}

// WithCsrfHeader mirrors withCsrfHeader(headers = {}) from the TS source.
func WithCsrfHeader[T any](headers T) (result T) {
	result = headers

	token := GetCsrfToken()
	if token == nil || *token == "" {
		return result
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			csrfClientLogRecovered("Failed to attach CSRF header:", recovered)
			result = headers
		}
	}()

	switch typedHeaders := any(headers).(type) {
	case csrfClientMutableHeaders:
		typedHeaders.Set(webconfig.CSRF_HEADER_NAME, *token)
		return headers
	case [][2]string:
		normalized := make([][2]string, 0, len(typedHeaders)+1)
		for _, header := range typedHeaders {
			if strings.EqualFold(header[0], webconfig.CSRF_HEADER_NAME) {
				continue
			}
			normalized = append(normalized, header)
		}
		normalized = append(normalized, [2]string{webconfig.CSRF_HEADER_NAME, *token})
		return csrfClientCastOrFallback(normalized, headers)
	case map[string]string:
		plainHeaders := make(map[string]string, len(typedHeaders)+1)
		for key, value := range typedHeaders {
			plainHeaders[key] = value
		}
		plainHeaders[webconfig.CSRF_HEADER_NAME] = *token
		return csrfClientCastOrFallback(plainHeaders, headers)
	}

	return result
}

// WithCsrfToken mirrors withCsrfToken(body) from the TS source.
func WithCsrfToken[T any](body T) (result T) {
	result = body

	token := GetCsrfToken()
	if token == nil || *token == "" {
		return result
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			csrfClientLogRecovered("Failed to attach CSRF token:", recovered)
			result = body
		}
	}()

	if any(body) == nil {
		return csrfClientCastOrFallback(map[string]any{
			csrfClientBodyKey: *token,
		}, body)
	}

	switch typedBody := any(body).(type) {
	case map[string]any:
		enrichedBody := make(map[string]any, len(typedBody)+1)
		for key, value := range typedBody {
			enrichedBody[key] = value
		}
		enrichedBody[csrfClientBodyKey] = *token
		return csrfClientCastOrFallback(enrichedBody, body)
	}

	return result
}

func currentCSRFClientRuntime() csrfClientDocumentRuntime {
	csrfClientRuntimeMu.RLock()
	defer csrfClientRuntimeMu.RUnlock()

	return csrfClientRuntime
}

func currentCSRFClientLogger() csrfClientLogger {
	csrfClientLoggerMu.RLock()
	defer csrfClientLoggerMu.RUnlock()

	return csrfClientLog
}

func readCookie(name string) *string {
	runtime := currentCSRFClientRuntime()
	if runtime == nil || !runtime.IsAvailable() {
		return nil
	}

	cookieString, err := runtime.Cookie()
	if err != nil {
		csrfClientLogError("Failed to read cookie:", err)
		return nil
	}

	if cookieString == "" {
		return nil
	}

	cookies, err := csrfClientParseCookieString(cookieString)
	if err != nil {
		csrfClientLogError("Failed to read cookie:", err)
		return nil
	}

	value, ok := cookies[name]
	if !ok {
		return nil
	}

	return csrfClientStringPointer(value)
}

func csrfClientParseCookieString(cookieString string) (map[string]string, error) {
	cookies := make(map[string]string)

	for _, segment := range strings.Split(cookieString, ";") {
		trimmedSegment := strings.TrimSpace(segment)
		if trimmedSegment == "" {
			continue
		}

		name, value, found := strings.Cut(trimmedSegment, "=")
		trimmedName := strings.TrimSpace(name)
		if trimmedName == "" {
			continue
		}

		rawValue := ""
		if found {
			rawValue = strings.TrimSpace(value)
		}

		decodedValue, err := url.PathUnescape(rawValue)
		if err != nil {
			return nil, err
		}

		cookies[trimmedName] = decodedValue
	}

	return cookies, nil
}

func csrfClientExpiredCookieValue(name string, path string, domain *string) string {
	cookie := fmt.Sprintf("%s=; expires=%s; path=%s", name, csrfClientExpiredAt, path)
	if domain != nil {
		cookie += "; domain=" + *domain
	}
	return cookie
}

func csrfClientCastOrFallback[T any](value any, fallback T) T {
	typedValue, ok := value.(T)
	if ok {
		return typedValue
	}
	return fallback
}

func csrfClientLogError(message string, err error) {
	logger := currentCSRFClientLogger()
	if logger == nil {
		return
	}

	logger.Error(message, err)
}

func csrfClientLogRecovered(message string, recovered any) {
	csrfClientLogError(message, fmt.Errorf("panic: %v", recovered))
}

func csrfClientStringPointer(value string) *string {
	return &value
}
