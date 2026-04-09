/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package config

import (
	"fmt"
	"os"
	"sync"

	commonconfig "ditto-golang/src/common/config"
)

// CSRF token cookie/header identifiers (shared by server & WebUI).
const (
	CSRF_COOKIE_NAME = "aionui-csrf-token"
	CSRF_HEADER_NAME = "x-csrf-token"
)

type authTokenConfig struct {
	SESSION_EXPIRY          string
	WEBSOCKET_EXPIRY        string
	COOKIE_MAX_AGE          int64
	WEBSOCKET_TOKEN_MAX_AGE int64
}

type authRateLimitConfig struct {
	LOGIN_MAX_ATTEMPTS    int
	REGISTER_MAX_ATTEMPTS int
	WINDOW_MS             int64
}

type authDefaultUserConfig struct {
	USERNAME string
}

type authCookieOptionsConfig struct {
	HttpOnly bool
	Secure   bool
	SameSite string
}

type authCookieConfig struct {
	NAME    string
	OPTIONS authCookieOptionsConfig
}

type authConfig struct {
	TOKEN        authTokenConfig
	RATE_LIMIT   authRateLimitConfig
	DEFAULT_USER authDefaultUserConfig
	COOKIE       authCookieConfig
}

type websocketCloseCodesConfig struct {
	POLICY_VIOLATION int
	NORMAL_CLOSURE   int
}

type websocketConfig struct {
	HEARTBEAT_INTERVAL int64
	HEARTBEAT_TIMEOUT  int64
	CLOSE_CODES        websocketCloseCodesConfig
}

type serverCurrentConfig struct {
	host        string
	port        int
	allowRemote bool
}

type serverConfigNamespace struct {
	DEFAULT_HOST string
	REMOTE_HOST  string
	DEFAULT_PORT int
	BODY_LIMIT   string

	mu             sync.RWMutex
	_currentConfig serverCurrentConfig
}

type securityHeadersConfig struct {
	FRAME_OPTIONS        string
	CONTENT_TYPE_OPTIONS string
	XSS_PROTECTION       string
	REFERRER_POLICY      string
	CSP_DEV              string
	CSP_PROD             string
}

type csrfCookieOptionsConfig struct {
	HttpOnly bool
	SameSite string
	Secure   bool
	Path     string
}

type securityCSRFConfig struct {
	COOKIE_NAME    string
	HEADER_NAME    string
	TOKEN_LENGTH   int
	COOKIE_OPTIONS csrfCookieOptionsConfig
}

type securityConfig struct {
	HEADERS securityHeadersConfig
	CSRF    securityCSRFConfig
}

// CookieOptions mirrors the runtime return shape of getCookieOptions().
type CookieOptions struct {
	HTTPOnly bool   `json:"httpOnly"`
	Secure   bool   `json:"secure"`
	SameSite string `json:"sameSite"`
	MaxAge   *int64 `json:"maxAge,omitempty"`
}

// AUTH_CONFIG mirrors src/process/webserver/config/constants.ts AUTH_CONFIG.
var AUTH_CONFIG = authConfig{
	TOKEN: authTokenConfig{
		SESSION_EXPIRY:          "24h",
		WEBSOCKET_EXPIRY:        "5m",
		COOKIE_MAX_AGE:          30 * 24 * 60 * 60 * 1000,
		WEBSOCKET_TOKEN_MAX_AGE: 5 * 60,
	},
	RATE_LIMIT: authRateLimitConfig{
		LOGIN_MAX_ATTEMPTS:    5,
		REGISTER_MAX_ATTEMPTS: 3,
		WINDOW_MS:             15 * 60 * 1000,
	},
	DEFAULT_USER: authDefaultUserConfig{
		USERNAME: "admin",
	},
	COOKIE: authCookieConfig{
		NAME: "aionui-session",
		OPTIONS: authCookieOptionsConfig{
			HttpOnly: true,
			Secure:   false,
			SameSite: "strict",
		},
	},
}

// WEBSOCKET_CONFIG mirrors src/process/webserver/config/constants.ts WEBSOCKET_CONFIG.
var WEBSOCKET_CONFIG = websocketConfig{
	HEARTBEAT_INTERVAL: 30000,
	HEARTBEAT_TIMEOUT:  60000,
	CLOSE_CODES: websocketCloseCodesConfig{
		POLICY_VIOLATION: 1008,
		NORMAL_CLOSURE:   1000,
	},
}

// SERVER_CONFIG mirrors src/process/webserver/config/constants.ts SERVER_CONFIG.
var SERVER_CONFIG = &serverConfigNamespace{
	DEFAULT_HOST: "127.0.0.1",
	REMOTE_HOST:  "0.0.0.0",
	DEFAULT_PORT: commonconfig.WEBUIDefaultPort,
	BODY_LIMIT:   "10mb",
	_currentConfig: serverCurrentConfig{
		host:        "127.0.0.1",
		port:        commonconfig.WEBUIDefaultPort,
		allowRemote: false,
	},
}

// SECURITY_CONFIG mirrors src/process/webserver/config/constants.ts SECURITY_CONFIG.
var SECURITY_CONFIG = securityConfig{
	HEADERS: securityHeadersConfig{
		FRAME_OPTIONS:        "DENY",
		CONTENT_TYPE_OPTIONS: "nosniff",
		XSS_PROTECTION:       "1; mode=block",
		REFERRER_POLICY:      "strict-origin-when-cross-origin",
		CSP_DEV:              "default-src 'self'; script-src 'self' 'unsafe-inline' 'unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https:; font-src 'self' data:; connect-src 'self' ws: wss: blob:; media-src 'self' blob:;",
		CSP_PROD:             "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https:; font-src 'self' data:; connect-src 'self' ws: wss: blob:; media-src 'self' blob:;",
	},
	CSRF: securityCSRFConfig{
		COOKIE_NAME:  CSRF_COOKIE_NAME,
		HEADER_NAME:  CSRF_HEADER_NAME,
		TOKEN_LENGTH: 32,
		COOKIE_OPTIONS: csrfCookieOptionsConfig{
			HttpOnly: false,
			SameSite: "strict",
			Secure:   false,
			Path:     "/",
		},
	},
}

// SetServerConfig mirrors SERVER_CONFIG.setServerConfig().
func (config *serverConfigNamespace) SetServerConfig(port int, allowRemote bool) {
	if config == nil {
		return
	}

	config.mu.Lock()
	config._currentConfig.port = port
	config._currentConfig.allowRemote = allowRemote
	if allowRemote {
		config._currentConfig.host = config.REMOTE_HOST
	} else {
		config._currentConfig.host = config.DEFAULT_HOST
	}
	config.mu.Unlock()
}

// IsRemoteMode mirrors SERVER_CONFIG.isRemoteMode.
func (config *serverConfigNamespace) IsRemoteMode() bool {
	if config == nil {
		return false
	}

	config.mu.RLock()
	defer config.mu.RUnlock()

	return config._currentConfig.allowRemote
}

// BaseURL mirrors SERVER_CONFIG.BASE_URL.
func (config *serverConfigNamespace) BaseURL() string {
	if baseURL := os.Getenv("SERVER_BASE_URL"); baseURL != "" {
		return baseURL
	}

	if config == nil {
		return ""
	}

	config.mu.RLock()
	host := config._currentConfig.host
	port := config._currentConfig.port
	config.mu.RUnlock()

	if host == config.REMOTE_HOST {
		host = config.DEFAULT_HOST
	}

	return fmt.Sprintf("http://%s:%d", host, port)
}

// GetCookieOptions mirrors getCookieOptions().
func GetCookieOptions() CookieOptions {
	isHTTPS := os.Getenv("AIONUI_HTTPS") == "true" ||
		(os.Getenv("NODE_ENV") == "production" && os.Getenv("HTTPS") == "true")

	sameSite := AUTH_CONFIG.COOKIE.OPTIONS.SameSite
	if SERVER_CONFIG.IsRemoteMode() && !isHTTPS {
		sameSite = "lax"
	}

	return CookieOptions{
		HTTPOnly: AUTH_CONFIG.COOKIE.OPTIONS.HttpOnly,
		Secure:   isHTTPS,
		SameSite: sameSite,
		MaxAge:   nil,
	}
}
