/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package middleware

import (
	"net/http"
	"strings"

	authrepository "ditto-golang/src/process/webserver/auth/repository"
	authservice "ditto-golang/src/process/webserver/auth/service"
	webconfig "ditto-golang/src/process/webserver/config"
	webtypes "ditto-golang/src/process/webserver/types"
)

const (
	tokenMiddlewareResponseTypeJSON = "json"
	tokenMiddlewareResponseTypeHTML = "html"
	tokenMiddlewareAuthHeaderPrefix = "Bearer "
	tokenMiddlewareHeaderAuth       = "Authorization"
	tokenMiddlewareHeaderWSProtocol = "Sec-WebSocket-Protocol"
	tokenMiddlewareUnauthorizedJSON = "Access denied. Please login first."
	tokenMiddlewareUnauthorizedHTML = "Access Denied"
)

// TokenPayload mirrors src/process/webserver/auth/middleware/TokenMiddleware.ts.
type TokenPayload struct {
	UserID   string `json:"userId"`
	Username string `json:"username"`
}

// tokenRequestUser mirrors the req.user payload assigned in the TS middleware.
type tokenRequestUser struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type validationStrategy interface {
	HandleUnauthorized(res webtypes.Response)
}

type jsonValidationStrategy struct{}

func (jsonValidationStrategy) HandleUnauthorized(res webtypes.Response) {
	// TODO(refactor-go): Response.Status().JSON() must come from
	// golang/src/process/webserver/types/express.go.
	res.Status(403).JSON(map[string]any{
		"success": false,
		"error":   tokenMiddlewareUnauthorizedJSON,
	})
}

type htmlValidationStrategy struct{}

func (htmlValidationStrategy) HandleUnauthorized(res webtypes.Response) {
	// TODO(refactor-go): Response.Status().Send() must come from
	// golang/src/process/webserver/types/express.go.
	res.Status(403).Send(tokenMiddlewareUnauthorizedHTML)
}

// ValidateTokenOptions mirrors the optional TokenMiddleware.validateToken input.
type ValidateTokenOptions struct {
	ResponseType string `json:"responseType,omitempty"`
}

type tokenUtilsNamespace struct{}

// TokenUtils mirrors the exported TokenUtils object from the TS source.
var TokenUtils = tokenUtilsNamespace{}

// ExtractFromRequest mirrors TokenUtils.extractFromRequest().
func (tokenUtilsNamespace) ExtractFromRequest(req webtypes.Request) *string {
	return tokenExtractorExtract(req)
}

type tokenMiddlewareNamespace struct{}

// TokenMiddleware mirrors the exported TokenMiddleware object from the TS source.
var TokenMiddleware = tokenMiddlewareNamespace{}

// ExtractToken mirrors TokenMiddleware.extractToken().
func (tokenMiddlewareNamespace) ExtractToken(req webtypes.Request) *string {
	return tokenExtractorExtract(req)
}

// IsTokenValid mirrors TokenMiddleware.isTokenValid().
func (tokenMiddlewareNamespace) IsTokenValid(token *string) bool {
	if token == nil {
		return false
	}

	// TODO(refactor-go): VerifyToken should be provided by
	// golang/src/process/webserver/auth/service/AuthService.go.
	return authservice.VerifyToken(*token) != nil
}

// ValidateToken mirrors TokenMiddleware.validateToken().
func (tokenMiddlewareNamespace) ValidateToken(options *ValidateTokenOptions) webtypes.RequestHandler {
	responseType := tokenMiddlewareResponseTypeJSON
	if options != nil && options.ResponseType != "" {
		responseType = options.ResponseType
	}

	return CreateAuthMiddleware(responseType)
}

// ExtractWebSocketToken mirrors TokenMiddleware.extractWebSocketToken().
func (tokenMiddlewareNamespace) ExtractWebSocketToken(req *http.Request) *string {
	return extractWebSocketToken(req)
}

// ValidateWebSocketToken mirrors TokenMiddleware.validateWebSocketToken().
func (tokenMiddlewareNamespace) ValidateWebSocketToken(token *string) bool {
	if token == nil {
		return false
	}

	// TODO(refactor-go): VerifyWebSocketToken should be provided by
	// golang/src/process/webserver/auth/service/AuthService.go.
	return authservice.VerifyWebSocketToken(*token) != nil
}

// CreateAuthMiddleware mirrors createAuthMiddleware() from the TS source.
func CreateAuthMiddleware(responseType string) webtypes.RequestHandler {
	strategy := validatorFactoryCreate(responseType)

	return func(req webtypes.Request, res webtypes.Response, next webtypes.NextFunction) {
		token := tokenExtractorExtract(req)
		if token == nil || *token == "" {
			strategy.HandleUnauthorized(res)
			return
		}

		// TODO(refactor-go): VerifyToken should be provided by
		// golang/src/process/webserver/auth/service/AuthService.go.
		decoded := authservice.VerifyToken(*token)
		if decoded == nil {
			strategy.HandleUnauthorized(res)
			return
		}

		// TODO(refactor-go): FindByID should be provided by
		// golang/src/process/webserver/auth/repository/UserRepository.go.
		user := authrepository.FindByID(decoded.UserID)
		if user == nil {
			strategy.HandleUnauthorized(res)
			return
		}

		// TODO(refactor-go): Request.SetUser(...) must come from
		// golang/src/process/webserver/types/express.go.
		req.SetUser(webtypes.RequestUser{
			ID:       user.ID,
			Username: user.Username,
		})

		next(nil)
	}
}

func validatorFactoryCreate(responseType string) validationStrategy {
	if responseType == tokenMiddlewareResponseTypeHTML {
		return htmlValidationStrategy{}
	}

	return jsonValidationStrategy{}
}

func tokenExtractorExtract(req webtypes.Request) *string {
	// TODO(refactor-go): Request.Header(...) and Request.Cookie(...) must come
	// from golang/src/process/webserver/types/express.go.
	authHeader := req.Header(tokenMiddlewareHeaderAuth)
	if strings.HasPrefix(authHeader, tokenMiddlewareAuthHeaderPrefix) {
		return stringPointer(authHeader[len(tokenMiddlewareAuthHeaderPrefix):])
	}

	// TODO(refactor-go): AUTH_CONFIG should be provided by
	// golang/src/process/webserver/config/constants.go.
	cookieToken := req.Cookie(webconfig.AUTH_CONFIG.COOKIE.NAME)
	if strings.TrimSpace(cookieToken) != "" {
		return stringPointer(cookieToken)
	}

	return nil
}

func extractWebSocketToken(req *http.Request) *string {
	if req == nil {
		return nil
	}

	authHeader := req.Header.Get(tokenMiddlewareHeaderAuth)
	if strings.HasPrefix(authHeader, tokenMiddlewareAuthHeaderPrefix) {
		return stringPointer(authHeader[len(tokenMiddlewareAuthHeaderPrefix):])
	}

	// TODO(refactor-go): AUTH_CONFIG should be provided by
	// golang/src/process/webserver/config/constants.go.
	if cookie, err := req.Cookie(webconfig.AUTH_CONFIG.COOKIE.NAME); err == nil && cookie != nil && cookie.Value != "" {
		return stringPointer(cookie.Value)
	}

	protocolHeader := req.Header.Get(tokenMiddlewareHeaderWSProtocol)
	if strings.TrimSpace(protocolHeader) != "" {
		firstProtocol := strings.TrimSpace(strings.Split(protocolHeader, ",")[0])
		if firstProtocol != "" {
			return stringPointer(firstProtocol)
		}
	}

	return nil
}

func stringPointer(value string) *string {
	return &value
}
