/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package auth

import (
	authmiddleware "ditto-golang/src/process/webserver/auth/middleware"
	authrepository "ditto-golang/src/process/webserver/auth/repository"
	authservice "ditto-golang/src/process/webserver/auth/service"
)

// index.go mirrors src/process/webserver/auth/index.ts.
//
// The TypeScript source is a unified export surface that re-exports auth
// middleware, repository, and service modules. Go does not have `export from`
// syntax across packages, so this file mirrors that behavior through package-
// level aliases and callable function values without adding new logic.

// Middleware
var (
	AuthMiddleware       = authmiddleware.AuthMiddleware{}
	TokenMiddleware      = authmiddleware.TokenMiddleware
	TokenUtils           = authmiddleware.TokenUtils
	CreateAuthMiddleware = authmiddleware.CreateAuthMiddleware
)

// Repository
var (
	UserRepository    = authrepository.UserRepository
	NewRateLimitStore = authrepository.NewRateLimitStore
)

// Service
var (
	AuthService = authservice.AuthService
)

// Exported types
type TokenPayload = authmiddleware.TokenPayload
type AuthUser = authrepository.AuthUser
type RateLimitStore = authrepository.RateLimitStore
type RateLimitEntry = authrepository.RateLimitEntry
