/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package webtypes

import (
	"io"
	"net/http"
)

// RequestUser mirrors the Pick<AuthUser, 'id' | 'username'> type from the TS source.
// This is attached to the request by authentication middleware.
type RequestUser struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

// Request mirrors the Express Request interface with extensions.
// Based on src/process/webserver/types/express.d.ts which extends Express.Request with:
//   - user?: Pick<AuthUser, 'id' | 'username'>
//   - cookies?: Record<string, string>
//   - csrfToken?: () => string
//
// This interface is consumed by:
//   - auth/middleware/AuthMiddleware.go
//   - auth/middleware/TokenMiddleware.go
//   - middleware/security.go
//   - middleware/errorHandler.go
//   - middleware/rateLimiter.go
type Request interface {
	// Standard Express/HTTP request properties
	Path() string
	URL() string
	Method() string
	Header(name string) string
	HeaderMap() http.Header
	Body() any
	BodyReader() io.Reader

	// Connection info
	IP() string
	RemoteAddress() string

	// Authentication extensions (from express.d.ts)
	// User returns the authenticated user info attached by middleware
	User() *RequestUser

	// SetUser attaches user info to the request (used by auth middleware)
	SetUser(user RequestUser)

	// UserID returns the user ID if authenticated (convenience method)
	UserID() *string

	// Cookies returns the cookies from the request
	Cookies() map[string]string

	// Cookie returns a specific cookie value by name
	Cookie(name string) string

	// CSRFToken returns the CSRF token for this request
	// Mirrors req.csrfToken() from the TS source
	CSRFToken() *string

	// On registers an event listener for the request (used for 'close' events)
	On(event string, callback func())
}

// Response mirrors the Express Response interface.
// This interface is consumed by:
//   - auth/middleware/AuthMiddleware.go
//   - auth/middleware/TokenMiddleware.go
//   - middleware/security.go
//   - middleware/errorHandler.go
//   - middleware/rateLimiter.go
type Response interface {
	// Header operations
	SetHeader(name string, value string)
	RemoveHeader(name string)
	Header(name string) string

	// Status and response chain
	Status(code int) Response
	StatusCode() int

	// Response methods
	JSON(payload any)
	Send(payload string)
	SendStatus(code int)
	SendFile(filePath string, callback func(error))

	// Low-level response operations
	Write(data string) error
	WriteHead(statusCode int, headers http.Header)
	End()
	EndString(body string)
	EndBytes(body []byte)

	// Streaming
	StreamFrom(reader io.Reader) error
	Pipe(writer io.Writer) error

	// State checks
	HeadersSent() bool

	// Lifecycle
	Destroy()

	// Event handling (for 'finish' events used by rate limiter)
	On(event string, callback func())

	// Locals returns the response-local variables map
	// Used by middleware/security.go AttachCsrfToken
	Locals() map[string]any
}

// NextFunction mirrors Express's next(err?) callback.
// Called by middleware to pass control to the next handler.
type NextFunction func(error)

// RequestHandler mirrors Express's RequestHandler type.
// This is the standard handler signature used throughout the webserver.
type RequestHandler func(Request, Response, NextFunction)

// App mirrors the minimal Express application interface.
// Used by route registration functions.
type App interface {
	Use(handlers ...RequestHandler)
	Get(path string, handlers ...RequestHandler)
	Post(path string, handlers ...RequestHandler)
	Put(path string, handlers ...RequestHandler)
	Delete(path string, handlers ...RequestHandler)
	Patch(path string, handlers ...RequestHandler)
}

// Cookies mirrors Record<string, string> from the TS source.
// Key-value store for HTTP cookies.
type Cookies map[string]string
