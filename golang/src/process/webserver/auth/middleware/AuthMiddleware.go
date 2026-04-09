/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package middleware

import (
	"log"
	"os"
	"time"

	authservice "ditto-golang/src/process/webserver/auth/service"
	webconfig "ditto-golang/src/process/webserver/config"
	webtypes "ditto-golang/src/process/webserver/types"
)

const authMiddlewareTimeLayout = "2006-01-02T15:04:05.000Z"

var (
	// TODO(refactor-go): CreateAuthMiddleware should be provided by
	// golang/src/process/webserver/auth/middleware/TokenMiddleware.go.
	jsonAuthMiddleware webtypes.RequestHandler = CreateAuthMiddleware("json")
)

// AuthMiddleware mirrors src/process/webserver/auth/middleware/AuthMiddleware.ts.
//
// The TS source is a static middleware class. The Go mirror keeps the same
// middleware group semantics through a zero-value namespace type plus package
// level helpers for direct use by route wiring.
type AuthMiddleware struct{}

// AuthenticateToken mirrors AuthMiddleware.authenticateToken().
func AuthenticateToken(req webtypes.Request, res webtypes.Response, next webtypes.NextFunction) {
	AuthMiddleware{}.AuthenticateToken(req, res, next)
}

// AuthenticateToken mirrors AuthMiddleware.authenticateToken().
func (AuthMiddleware) AuthenticateToken(
	req webtypes.Request,
	res webtypes.Response,
	next webtypes.NextFunction,
) {
	jsonAuthMiddleware(req, res, next)
}

// CorsMiddleware mirrors AuthMiddleware.corsMiddleware().
func CorsMiddleware(req webtypes.Request, res webtypes.Response, next webtypes.NextFunction) {
	AuthMiddleware{}.CorsMiddleware(req, res, next)
}

// CorsMiddleware mirrors AuthMiddleware.corsMiddleware().
func (AuthMiddleware) CorsMiddleware(
	req webtypes.Request,
	res webtypes.Response,
	next webtypes.NextFunction,
) {
	// TODO(refactor-go): SetHeader/SendStatus/Method must come from
	// golang/src/process/webserver/types/express.go.
	res.SetHeader("Access-Control-Allow-Origin", "*")
	res.SetHeader("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
	res.SetHeader("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept, Authorization")

	if req.Method() == "OPTIONS" {
		res.SendStatus(200)
		return
	}

	next(nil)
}

// SecurityHeadersMiddleware mirrors AuthMiddleware.securityHeadersMiddleware().
func SecurityHeadersMiddleware(req webtypes.Request, res webtypes.Response, next webtypes.NextFunction) {
	AuthMiddleware{}.SecurityHeadersMiddleware(req, res, next)
}

// SecurityHeadersMiddleware mirrors AuthMiddleware.securityHeadersMiddleware().
func (AuthMiddleware) SecurityHeadersMiddleware(
	_ webtypes.Request,
	res webtypes.Response,
	next webtypes.NextFunction,
) {
	// TODO(refactor-go): SECURITY_CONFIG should be provided by
	// golang/src/process/webserver/config/constants.go.
	res.SetHeader("X-Frame-Options", webconfig.SECURITY_CONFIG.HEADERS.FRAME_OPTIONS)
	res.SetHeader("X-Content-Type-Options", webconfig.SECURITY_CONFIG.HEADERS.CONTENT_TYPE_OPTIONS)
	res.SetHeader("X-XSS-Protection", webconfig.SECURITY_CONFIG.HEADERS.XSS_PROTECTION)
	res.SetHeader("Referrer-Policy", webconfig.SECURITY_CONFIG.HEADERS.REFERRER_POLICY)

	isDevelopment := os.Getenv("NODE_ENV") == "development"
	cspPolicy := webconfig.SECURITY_CONFIG.HEADERS.CSP_PROD
	if isDevelopment {
		cspPolicy = webconfig.SECURITY_CONFIG.HEADERS.CSP_DEV
	}

	res.SetHeader("Content-Security-Policy", cspPolicy)

	next(nil)
}

// RequestLoggingMiddleware mirrors AuthMiddleware.requestLoggingMiddleware().
func RequestLoggingMiddleware(req webtypes.Request, res webtypes.Response, next webtypes.NextFunction) {
	AuthMiddleware{}.RequestLoggingMiddleware(req, res, next)
}

// RequestLoggingMiddleware mirrors AuthMiddleware.requestLoggingMiddleware().
func (AuthMiddleware) RequestLoggingMiddleware(
	req webtypes.Request,
	res webtypes.Response,
	next webtypes.NextFunction,
) {
	start := time.Now()

	// TODO(refactor-go): IP/RemoteAddress/Method/URL/On/StatusCode must come
	// from golang/src/process/webserver/types/express.go.
	ip := req.IP()
	if ip == "" {
		ip = req.RemoteAddress()
	}
	if ip == "" {
		ip = "unknown"
	}

	log.Printf(
		"[%s] %s %s - %s",
		time.Now().UTC().Format(authMiddlewareTimeLayout),
		req.Method(),
		req.URL(),
		ip,
	)

	res.On("finish", func() {
		duration := time.Since(start).Milliseconds()

		log.Printf(
			"[%s] %s %s - %d - %dms",
			time.Now().UTC().Format(authMiddlewareTimeLayout),
			req.Method(),
			req.URL(),
			res.StatusCode(),
			duration,
		)
	})

	next(nil)
}

// ValidateLoginInput mirrors AuthMiddleware.validateLoginInput().
func ValidateLoginInput(req webtypes.Request, res webtypes.Response, next webtypes.NextFunction) {
	AuthMiddleware{}.ValidateLoginInput(req, res, next)
}

// ValidateLoginInput mirrors AuthMiddleware.validateLoginInput().
func (AuthMiddleware) ValidateLoginInput(
	req webtypes.Request,
	res webtypes.Response,
	next webtypes.NextFunction,
) {
	// TODO(refactor-go): Request.Body() plus Status/JSON response helpers must
	// come from golang/src/process/webserver/types/express.go.
	body, _ := req.Body().(map[string]any)
	username, hasUsername := body["username"]
	password, hasPassword := body["password"]

	if !hasUsername || username == nil || !hasPassword || password == nil {
		res.Status(400).JSON(map[string]any{
			"success": false,
			"error":   "Username and password are required.",
		})
		return
	}

	usernameString, usernameOK := username.(string)
	passwordString, passwordOK := password.(string)
	if !usernameOK || !passwordOK {
		res.Status(400).JSON(map[string]any{
			"success": false,
			"error":   "Username and password must be strings.",
		})
		return
	}

	if len(usernameString) > 32 || len(passwordString) > 128 {
		res.Status(400).JSON(map[string]any{
			"success": false,
			"error":   "Invalid input length.",
		})
		return
	}

	next(nil)
}

// ValidateRegisterInput mirrors AuthMiddleware.validateRegisterInput().
func ValidateRegisterInput(req webtypes.Request, res webtypes.Response, next webtypes.NextFunction) {
	AuthMiddleware{}.ValidateRegisterInput(req, res, next)
}

// ValidateRegisterInput mirrors AuthMiddleware.validateRegisterInput().
func (AuthMiddleware) ValidateRegisterInput(
	req webtypes.Request,
	res webtypes.Response,
	next webtypes.NextFunction,
) {
	// TODO(refactor-go): Request.Body() plus Status/JSON response helpers must
	// come from golang/src/process/webserver/types/express.go.
	body, _ := req.Body().(map[string]any)
	username, hasUsername := body["username"]
	password, hasPassword := body["password"]

	if !hasUsername || username == nil || !hasPassword || password == nil {
		res.Status(400).JSON(map[string]any{
			"success": false,
			"error":   "Username and password are required.",
		})
		return
	}

	// TODO(refactor-go): ValidateUsername should be provided by
	// golang/src/process/webserver/auth/service/AuthService.go.
	usernameValidation := authservice.ValidateUsername(username.(string))
	if !usernameValidation.IsValid {
		res.Status(400).JSON(map[string]any{
			"success": false,
			"error":   "Invalid username.",
			"details": usernameValidation.Errors,
		})
		return
	}

	// TODO(refactor-go): ValidatePasswordStrength should be provided by
	// golang/src/process/webserver/auth/service/AuthService.go.
	passwordValidation := authservice.ValidatePasswordStrength(password.(string))
	if !passwordValidation.IsValid {
		res.Status(400).JSON(map[string]any{
			"success": false,
			"error":   "Password does not meet security requirements.",
			"details": passwordValidation.Errors,
		})
		return
	}

	next(nil)
}
