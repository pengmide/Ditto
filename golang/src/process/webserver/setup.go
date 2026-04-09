/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package webserver

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"

	authmiddleware "ditto-golang/src/process/webserver/auth/middleware"
	webmiddleware "ditto-golang/src/process/webserver/middleware"
	webtypes "ditto-golang/src/process/webserver/types"
)

// TODO(refactor-go): Replace the runtime abstractions below with the concrete
// Go mirrors of the following files once they are migrated:
// - src/process/webserver/middleware/errorHandler.ts (errorHandler)
// - External middleware libraries: cookie-parser, tiny-csrf, cors
//
// This file intentionally mirrors the TS control flow and keeps only the
// direct dependency edges. Missing external behavior is wired through the
// runtime registration point below instead of being shimmed locally here.

// SetupApp mirrors the minimal Express app surface consumed by this file.
type SetupApp = webtypes.App

// SetupHandler is a middleware handler type.
type SetupHandler = webtypes.RequestHandler

// SetupRequest mirrors the minimal request surface.
type SetupRequest = webtypes.Request

// SetupResponse mirrors the minimal response surface.
type SetupResponse = webtypes.Response

// SetupNextFunction is the next function type.
type SetupNextFunction = webtypes.NextFunction

// csrfSecret is the module-level CSRF secret, generated once at startup.
var csrfSecret string
var csrfSecretOnce sync.Once

// GetCsrfSecret returns the CSRF secret, generating it if necessary.
// CSRF secret must be exactly 32 characters for AES-256-CBC.
// Priority: Environment variable > Random generation (different on each startup)
func GetCsrfSecret() string {
	csrfSecretOnce.Do(func() {
		// 优先使用环境变量 / Prefer environment variable
		envSecret := os.Getenv("CSRF_SECRET")
		if len(envSecret) == 32 {
			csrfSecret = envSecret
			return
		}

		// 生成随机 32 字符密钥（16 字节的 hex 编码）
		// Generate random 32-character secret (16 bytes hex encoded)
		bytes := make([]byte, 16)
		if _, err := rand.Read(bytes); err != nil {
			// Fallback: use a static secret (not recommended for production)
			log.Println("[security] Warning: Failed to generate random CSRF secret, using fallback")
			csrfSecret = "0123456789abcdef0123456789abcdef"
			return
		}
		csrfSecret = hex.EncodeToString(bytes)
		log.Println("[security] Generated random CSRF secret for this session")
	})

	return csrfSecret
}

// GetAllNonInternalIPs returns all non-internal IPv4 addresses (LAN, VPN, Tailscale, etc.)
// Mirrors getAllNonInternalIPs() from the TS source.
func GetAllNonInternalIPs() []string {
	ips := make([]string, 0)

	interfaces, err := net.Interfaces()
	if err != nil {
		return ips
	}

	for _, iface := range interfaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}

		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}

			if ip == nil {
				continue
			}

			// Check if IPv4 and not internal/loopback
			if ip.To4() != nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
				ips = append(ips, ip.String())
			}
		}
	}

	return ips
}

// SetupBasicMiddleware configures basic middleware for the app.
// Mirrors setupBasicMiddleware() from the TS source.
func SetupBasicMiddleware(app SetupApp) {
	// 请求体解析器
	// Body parsers
	// TODO(refactor-go): Body parser middleware should be provided by
	// golang/src/process/webserver/middleware/bodyParser.go or similar.
	app.Use(func(_ SetupRequest, _ SetupResponse, next SetupNextFunction) {
		next(nil)
	})

	// CSRF Protection using tiny-csrf (CodeQL compliant)
	// Must be applied after cookieParser and before routes
	// CSRF 保护使用 tiny-csrf（符合 CodeQL 要求）
	// 必须在 cookieParser 之后、路由之前应用
	// TODO(refactor-go): cookie-parser middleware should be provided by
	// golang/src/process/webserver/middleware/cookieParser.go
	app.Use(func(_ SetupRequest, _ SetupResponse, next SetupNextFunction) {
		next(nil)
	})

	// P1 安全修复：登录接口启用 CSRF 保护（前端已添加 withCsrfToken）
	// P1 Security fix: Enable CSRF for login (frontend already uses withCsrfToken)
	// 仅排除 QR 登录（有独立的一次性 token 保护机制）
	// Only exclude QR login (has its own one-time token protection)
	// TODO(refactor-go): tiny-csrf middleware should be provided by
	// golang/src/process/webserver/middleware/csrf.go
	_ = GetCsrfSecret() // Ensure CSRF secret is initialized
	app.Use(func(_ SetupRequest, _ SetupResponse, next SetupNextFunction) {
		// Protected methods: POST, PUT, DELETE, PATCH
		// Excluded paths: /login, /api/auth/qr-login, /api/upload
		next(nil)
	})

	// Attach CSRF token to response headers
	app.Use(func(req webtypes.Request, res webtypes.Response, next webtypes.NextFunction) {
		webmiddleware.AttachCsrfToken(req, res, next)
	})

	// 安全中间件
	// Security middleware
	app.Use(func(req webtypes.Request, res webtypes.Response, next webtypes.NextFunction) {
		authmiddleware.SecurityHeadersMiddleware(req, res, next)
	})
	app.Use(func(req webtypes.Request, res webtypes.Response, next webtypes.NextFunction) {
		authmiddleware.RequestLoggingMiddleware(req, res, next)
	})
}

// NormalizeOrigin normalizes and validates an origin URL.
// Mirrors normalizeOrigin() from the TS source.
func NormalizeOrigin(origin string) string {
	if !strings.HasPrefix(origin, "http://") && !strings.HasPrefix(origin, "https://") {
		return ""
	}

	// Parse the URL to extract protocol and host
	protocol := "http://"
	rest := origin
	if strings.HasPrefix(origin, "https://") {
		protocol = "https://"
		rest = strings.TrimPrefix(origin, "https://")
	} else {
		rest = strings.TrimPrefix(origin, "http://")
	}

	// Extract host and port
	hostPort := rest
	if idx := strings.IndexAny(rest, "/?#"); idx != -1 {
		hostPort = rest[:idx]
	}

	return protocol + hostPort
}

// GetConfiguredOrigins returns the set of configured allowed origins.
// Mirrors getConfiguredOrigins() from the TS source.
func GetConfiguredOrigins(port int, allowRemote bool) map[string]bool {
	baseOrigins := make(map[string]bool)
	portText := strconv.Itoa(port)
	baseOrigins["http://localhost:"+portText] = true
	baseOrigins["http://127.0.0.1:"+portText] = true

	// When remote access is enabled, add all network interface IPs
	if allowRemote {
		allIPs := GetAllNonInternalIPs()
		for _, ip := range allIPs {
			origin := "http://" + ip + ":" + portText
			baseOrigins[origin] = true
			log.Printf("[CORS] Added IP to allowed origins: %s", origin)
		}
	}

	if baseURL := os.Getenv("SERVER_BASE_URL"); baseURL != "" {
		if normalized := NormalizeOrigin(baseURL); normalized != "" {
			baseOrigins[normalized] = true
		}
	}

	extraOrigins := os.Getenv("AIONUI_ALLOWED_ORIGINS")
	if extraOrigins != "" {
		parts := strings.Split(extraOrigins, ",")
		for _, origin := range parts {
			trimmed := strings.TrimSpace(origin)
			if trimmed == "" {
				continue
			}
			if normalized := NormalizeOrigin(trimmed); normalized != "" {
				baseOrigins[normalized] = true
			}
		}
	}

	return baseOrigins
}

// CorsRequest is a request with an Origin header.
type CorsRequest = webtypes.Request

// CorsResponse is a response that can set CORS headers.
type CorsResponse = webtypes.Response

// CorsNextFunction is the next function for CORS handling.
type CorsNextFunction = webtypes.NextFunction

// SetupCors configures CORS based on server mode.
// Mirrors setupCors() from the TS source.
func SetupCors(app SetupApp, port int, allowRemote bool) {
	allowedOrigins := GetConfiguredOrigins(port, allowRemote)

	// TODO(refactor-go): CORS middleware should be provided by
	// golang/src/process/webserver/middleware/cors.go or external library
	app.Use(func(req CorsRequest, res CorsResponse, next CorsNextFunction) {
		origin := req.Header("Origin")

		if origin == "" {
			// Requests like curl or same-origin don't send an Origin header
			next(nil)
			return
		}

		if origin == "null" {
			next(nil)
			return
		}

		normalizedOrigin := NormalizeOrigin(origin)
		if normalizedOrigin != "" && allowedOrigins[normalizedOrigin] {
			res.SetHeader("Access-Control-Allow-Origin", origin)
			res.SetHeader("Access-Control-Allow-Credentials", "true")
			next(nil)
			return
		}

		// Origin not allowed
		next(nil)
	})
}

// ErrorHandlerFunc is the error handler function type.
type ErrorHandlerFunc func(err error, req http.Request, res http.ResponseWriter, next func())

// SetupErrorHandler configures error handling middleware (must be registered last).
// Mirrors setupErrorHandler() from the TS source.
func SetupErrorHandler(app SetupApp) {
	// TODO(refactor-go): errorHandler should be provided by
	// golang/src/process/webserver/middleware/errorHandler.go
	app.Use(func(_ SetupRequest, _ SetupResponse, next SetupNextFunction) {
		next(nil)
	})
}
