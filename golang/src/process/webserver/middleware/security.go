/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package middleware

import (
	webconfig "ditto-golang/src/process/webserver/config"
	webtypes "ditto-golang/src/process/webserver/types"
)

// security.go mirrors src/process/webserver/middleware/security.ts.
//
// The TypeScript source exports predefined rate limiters plus a shared rate
// limiter factory. Those Go mirrors already live in rateLimiter.go under the
// same package namespace, so this file keeps that export surface explicit via
// blank-identifier references and implements the security.ts-specific
// AttachCsrfToken middleware here.
var (
	_ = AuthRateLimiter
	_ = APIRateLimiter
	_ = FileOperationLimiter
	_ = AuthenticatedActionLimiter
	_ = CreateRateLimiter
	_ = webconfig.CSRF_COOKIE_NAME
	_ = webconfig.SECURITY_CONFIG
)

// AttachCsrfToken mirrors attachCsrfToken(req, res, next) from the TS source.
func AttachCsrfToken(req webtypes.Request, res webtypes.Response, next webtypes.NextFunction) {
	// TODO(refactor-go): Request.CSRFToken() and Response.Locals() must come
	// from golang/src/process/webserver/types/express.go. This file keeps the
	// direct middleware calls and does not add a local shim.
	token := req.CSRFToken()
	if token != nil {
		res.SetHeader(webconfig.CSRF_HEADER_NAME, *token)

		locals := res.Locals()
		if locals != nil {
			locals["csrfToken"] = *token
		}
	}

	next(nil)
}
