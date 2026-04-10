/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package routes

import (
	"log"

	processbridge "ditto-golang/src/process/bridge"
	authmiddleware "ditto-golang/src/process/webserver/auth/middleware"
	authrepository "ditto-golang/src/process/webserver/auth/repository"
	authservice "ditto-golang/src/process/webserver/auth/service"
	webconfig "ditto-golang/src/process/webserver/config"
	webmiddleware "ditto-golang/src/process/webserver/middleware"
	webtypes "ditto-golang/src/process/webserver/types"
)

// TODO(refactor-go): Replace the runtime abstractions below with the concrete
// Go mirrors of the following files once they are migrated:
// - src/process/bridge/webuiQR.ts (verifyQRTokenDirect)
// - src/process/webserver/types/express.go (Request/Response interfaces)
//
// This file intentionally mirrors the TS control flow and keeps only the
// direct dependency edges. Missing external behavior is wired through the
// runtime registration point below instead of being shimmed locally here.

// AuthRoutesNextFunction mirrors Express next(err?) callbacks used by this file.
type AuthRoutesNextFunction func(error)

// AuthRoutesRequestHandler mirrors the Express request handler shape used here.
type AuthRoutesRequestHandler func(AuthRoutesRequest, AuthRoutesResponse, AuthRoutesNextFunction)

// AuthRoutesApp mirrors the minimal app/router surface consumed by this file.
type AuthRoutesApp interface {
	Get(path string, handlers ...AuthRoutesRequestHandler)
	Post(path string, handlers ...AuthRoutesRequestHandler)
}

// AuthRoutesRequest mirrors the minimal request surface consumed by this file.
type AuthRoutesRequest interface {
	Body() any
	UserID() *string
	IP() string
	RemoteAddress() string
}

// CookieOptions mirrors the cookie options for setting cookies.
type CookieOptions struct {
	HTTPOnly bool   `json:"httpOnly"`
	Secure   bool   `json:"secure"`
	SameSite string `json:"sameSite"`
	MaxAge   int64  `json:"maxAge"`
}

// AuthRoutesResponse mirrors the minimal response surface consumed by this file.
type AuthRoutesResponse interface {
	Status(code int) AuthRoutesResponse
	JSON(payload any)
	Send(payload string)
	SetCookie(name string, value string, options CookieOptions)
	ClearCookie(name string)
}

// QRLoginResult mirrors the result from verifyQRTokenDirect.
type QRLoginResult struct {
	Success bool               `json:"success"`
	Msg     string             `json:"msg,omitempty"`
	Data    *QRLoginResultData `json:"data,omitempty"`
}

// QRLoginResultData mirrors the data inside QRLoginResult.
type QRLoginResultData struct {
	SessionToken string `json:"sessionToken"`
	Username     string `json:"username"`
}

// AuthRoutesRuntime wires the external dependencies consumed by this file.
type AuthRoutesRuntime struct {
	AuthRateLimiter            AuthRoutesRequestHandler
	APIRateLimiter             AuthRoutesRequestHandler
	AuthenticatedActionLimiter AuthRoutesRequestHandler
	ValidateLoginInput         AuthRoutesRequestHandler
	AuthenticateToken          AuthRoutesRequestHandler
	VerifyQRTokenDirect        func(qrToken string, clientIP string) *QRLoginResult
}

var authRoutesRuntime AuthRoutesRuntime

// RegisterAuthRoutesRuntime wires the external runtime used by this file.
func RegisterAuthRoutesRuntime(runtime AuthRoutesRuntime) {
	authRoutesRuntime = runtime
}

func currentAuthRoutesRuntime() AuthRoutesRuntime {
	return authRoutesRuntime
}

/**
 * QR 登录页面 HTML（静态，不包含用户输入）
 * QR login page HTML (static, no user input embedded)
 * JavaScript 直接从 URL 参数读取 token，避免 XSS
 * JavaScript reads token directly from URL params to prevent XSS
 */
const qrLoginPageHTML = `<!DOCTYPE html>
<html>
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>QR Login - AionUI</title>
  <style>
    body { font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif; display: flex; justify-content: center; align-items: center; min-height: 100vh; margin: 0; background: #f5f5f5; }
    .container { text-align: center; padding: 40px; background: white; border-radius: 12px; box-shadow: 0 2px 10px rgba(0,0,0,0.1); max-width: 400px; }
    .loading { color: #3498db; font-size: 18px; }
    .success { color: #27ae60; }
    .error { color: #e74c3c; }
    .spinner { border: 3px solid #f3f3f3; border-top: 3px solid #3498db; border-radius: 50%; width: 40px; height: 40px; animation: spin 1s linear infinite; margin: 20px auto; }
    @keyframes spin { 0% { transform: rotate(0deg); } 100% { transform: rotate(360deg); } }
    h2 { margin-bottom: 16px; }
    p { color: #666; margin-top: 12px; }
  </style>
</head>
<body>
  <div class="container" id="content">
    <div class="spinner"></div>
    <p class="loading">Verifying... / 验证中...</p>
  </div>
  <script>
    (async function() {
      var container = document.getElementById('content');
      var params = new URLSearchParams(window.location.search);
      var qrToken = params.get('token');
      if (!qrToken) {
        container.innerHTML = '<h2 class="error">Invalid QR Code</h2><p>The QR code is invalid or missing.</p><p>二维码无效或缺失。</p>';
        return;
      }
      try {
        var response = await fetch('/api/auth/qr-login', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ qrToken: qrToken }),
          credentials: 'include'
        });
        var data = await response.json();
        if (data.success) {
          container.innerHTML = '<h2 class="success">Login Successful!</h2><p>Redirecting... / 登录成功，正在跳转...</p>';
          setTimeout(function() { window.location.href = '/'; }, 1000);
        } else {
          // XSS 安全修复：使用 textContent 而非 innerHTML 插入错误消息
          // XSS Security fix: Use textContent instead of innerHTML for error message
          var h2 = document.createElement('h2');
          h2.className = 'error';
          h2.textContent = 'Login Failed';
          var p1 = document.createElement('p');
          p1.textContent = data.error || 'QR code expired or invalid';
          var p2 = document.createElement('p');
          p2.textContent = '二维码已过期或无效，请重新扫描。';
          container.innerHTML = '';
          container.appendChild(h2);
          container.appendChild(p1);
          container.appendChild(p2);
        }
      } catch (e) {
        container.innerHTML = '<h2 class="error">Error</h2><p>Network error. Please try again.</p><p>网络错误，请重试。</p>';
      }
    })();
  </script>
</body>
</html>`

// getAuthRateLimiter returns the auth rate limiter handler.
func getAuthRateLimiter() AuthRoutesRequestHandler {
	runtime := currentAuthRoutesRuntime()
	if runtime.AuthRateLimiter != nil {
		return runtime.AuthRateLimiter
	}
	return wrapWebtypesMiddleware(webmiddleware.AuthRateLimiter.Handler)
}

// getAPIRateLimiter returns the API rate limiter handler.
func getAPIRateLimiter() AuthRoutesRequestHandler {
	runtime := currentAuthRoutesRuntime()
	if runtime.APIRateLimiter != nil {
		return runtime.APIRateLimiter
	}
	return wrapWebtypesMiddleware(webmiddleware.APIRateLimiter.Handler)
}

// getAuthenticatedActionLimiter returns the authenticated action rate limiter handler.
func getAuthenticatedActionLimiter() AuthRoutesRequestHandler {
	runtime := currentAuthRoutesRuntime()
	if runtime.AuthenticatedActionLimiter != nil {
		return runtime.AuthenticatedActionLimiter
	}
	return wrapWebtypesMiddleware(webmiddleware.AuthenticatedActionLimiter.Handler)
}

// getValidateLoginInput returns the login input validation middleware.
func getValidateLoginInput() AuthRoutesRequestHandler {
	runtime := currentAuthRoutesRuntime()
	if runtime.ValidateLoginInput != nil {
		return runtime.ValidateLoginInput
	}
	// Use the predefined middleware from AuthMiddleware
	return wrapWebtypesMiddleware(authmiddleware.ValidateLoginInput)
}

// getAuthenticateToken returns the token authentication middleware.
func getAuthenticateToken() AuthRoutesRequestHandler {
	runtime := currentAuthRoutesRuntime()
	if runtime.AuthenticateToken != nil {
		return runtime.AuthenticateToken
	}
	// Use the predefined middleware from AuthMiddleware
	return wrapWebtypesMiddleware(authmiddleware.AuthenticateToken)
}

// wrapWebtypesMiddleware adapts webtypes.RequestHandler to AuthRoutesRequestHandler.
func wrapWebtypesMiddleware(handler webtypes.RequestHandler) AuthRoutesRequestHandler {
	return func(req AuthRoutesRequest, res AuthRoutesResponse, next AuthRoutesNextFunction) {
		requestProvider, requestOK := req.(interface {
			WebtypesRequest() webtypes.Request
		})
		responseProvider, responseOK := res.(interface {
			WebtypesResponse() webtypes.Response
		})
		if !requestOK || !responseOK {
			next(nil)
			return
		}

		handler(requestProvider.WebtypesRequest(), responseProvider.WebtypesResponse(), func(err error) {
			next(err)
		})
	}
}

// verifyQRTokenDirect verifies a QR token directly (no IPC).
// TODO(refactor-go): This should be provided by golang/src/process/bridge/webuiQR.go.
func verifyQRTokenDirect(qrToken string, clientIP string) *QRLoginResult {
	runtime := currentAuthRoutesRuntime()
	if runtime.VerifyQRTokenDirect != nil {
		return runtime.VerifyQRTokenDirect(qrToken, clientIP)
	}

	var clientIPValue *string
	if clientIP != "" {
		clientIPValue = &clientIP
	}

	result := processbridge.VerifyQRTokenDirect(qrToken, clientIPValue)
	response := &QRLoginResult{Success: result.Success}
	if result.Msg != nil {
		response.Msg = *result.Msg
	}
	if result.Data != nil {
		response.Data = &QRLoginResultData{
			SessionToken: result.Data.SessionToken,
			Username:     result.Data.Username,
		}
	}
	return response
}

// extractTokenFromRequest extracts the token from the request.
func extractTokenFromRequest(req AuthRoutesRequest) *string {
	requestProvider, ok := req.(interface {
		WebtypesRequest() webtypes.Request
	})
	if !ok {
		return nil
	}

	return authmiddleware.TokenMiddleware.ExtractToken(requestProvider.WebtypesRequest())
}

// runMiddlewareStack runs a stack of middleware handlers.
func runAuthMiddlewareStack(
	req AuthRoutesRequest,
	res AuthRoutesResponse,
	next AuthRoutesNextFunction,
	stack []AuthRoutesRequestHandler,
) {
	index := 0

	var dispatch func(error)
	dispatch = func(err error) {
		if err != nil {
			next(err)
			return
		}

		if index >= len(stack) {
			next(nil)
			return
		}

		current := stack[index]
		index++

		current(req, res, dispatch)
	}

	dispatch(nil)
}

// RegisterAuthRoutes mirrors registerAuthRoutes(app) from the TS source.
func RegisterAuthRoutes(app AuthRoutesApp) {
	authRateLimiter := getAuthRateLimiter()
	apiRateLimiter := getAPIRateLimiter()
	authenticatedActionLimiter := getAuthenticatedActionLimiter()
	validateLoginInput := getValidateLoginInput()
	authenticateToken := getAuthenticateToken()

	/**
	 * 用户登录 - Login endpoint
	 * POST /login
	 */
	// Login attempts are strictly rate limited to defend against brute force
	// 登录尝试严格限流，防止暴力破解
	app.Post("/login",
		authRateLimiter,
		validateLoginInput,
		func(req AuthRoutesRequest, res AuthRoutesResponse, _ AuthRoutesNextFunction) {
			body, _ := req.Body().(map[string]any)
			username, _ := body["username"].(string)
			password, _ := body["password"].(string)

			// Get user from database
			user := authrepository.UserRepository.FindByUsername(username)
			if user == nil {
				// Use constant time verification to prevent timing attacks
				authservice.ConstantTimeVerifyMissingUser()
				res.Status(401).JSON(map[string]any{
					"success": false,
					"message": "Invalid username or password",
				})
				return
			}

			// Verify password with constant time
			isValidPassword := authservice.ConstantTimeVerify(password, user.PasswordHash, true)
			if !isValidPassword {
				res.Status(401).JSON(map[string]any{
					"success": false,
					"message": "Invalid username or password",
				})
				return
			}

			// Generate JWT token
			token := authservice.GenerateToken(user)

			// Update last login
			if err := authrepository.UserRepository.UpdateLastLogin(user.ID); err != nil {
				log.Printf("[Auth] Failed to update last login: %v", err)
			}

			// Set secure cookie（远程模式下启用 secure 标志）
			// Set secure cookie (enable secure flag in remote mode)
			cookieOptions := webconfig.GetCookieOptions()
			res.SetCookie(webconfig.AUTH_CONFIG.COOKIE.NAME, token, CookieOptions{
				HTTPOnly: cookieOptions.HTTPOnly,
				Secure:   cookieOptions.Secure,
				SameSite: cookieOptions.SameSite,
				MaxAge:   webconfig.AUTH_CONFIG.TOKEN.COOKIE_MAX_AGE,
			})

			res.JSON(map[string]any{
				"success": true,
				"message": "Login successful",
				"user": map[string]any{
					"id":       user.ID,
					"username": user.Username,
				},
				"token": token,
			})
		},
	)

	/**
	 * 用户登出 - Logout endpoint
	 * POST /logout
	 */
	// Authenticated endpoints reuse shared limiter keyed by user/IP
	// 已登录接口复用按用户/IP 计数的限流器
	app.Post("/logout",
		apiRateLimiter,
		authenticateToken,
		authenticatedActionLimiter,
		func(req AuthRoutesRequest, res AuthRoutesResponse, _ AuthRoutesNextFunction) {
			// 将当前 token 加入黑名单 / Blacklist current token
			token := extractTokenFromRequest(req)
			if token != nil {
				authservice.BlacklistToken(*token)
			}

			res.ClearCookie(webconfig.AUTH_CONFIG.COOKIE.NAME)
			res.JSON(map[string]any{
				"success": true,
				"message": "Logged out successfully",
			})
		},
	)

	/**
	 * 获取认证状态 - Get authentication status
	 * GET /api/auth/status
	 */
	// Rate limit auth status endpoint to prevent enumeration
	// 为认证状态端点添加速率限制以防止枚举攻击
	app.Get("/api/auth/status",
		apiRateLimiter,
		func(_ AuthRoutesRequest, res AuthRoutesResponse, _ AuthRoutesNextFunction) {
			hasUsers, err := authrepository.UserRepository.HasUsers()
			if err != nil {
				log.Printf("[Auth] Auth status error: %v", err)
				res.Status(500).JSON(map[string]any{
					"success": false,
					"error":   "Internal server error",
				})
				return
			}

			userCount, err := authrepository.UserRepository.CountUsers()
			if err != nil {
				log.Printf("[Auth] Auth status error: %v", err)
				res.Status(500).JSON(map[string]any{
					"success": false,
					"error":   "Internal server error",
				})
				return
			}

			res.JSON(map[string]any{
				"success":         true,
				"needsSetup":      !hasUsers,
				"userCount":       userCount,
				"isAuthenticated": false, // Will be determined by frontend based on token
			})
		},
	)

	/**
	 * 获取当前用户信息 - Get current user (protected route)
	 * GET /api/auth/user
	 */
	// Add rate limiting for authenticated user info endpoint
	// 为已认证用户信息端点添加速率限制
	app.Get("/api/auth/user",
		apiRateLimiter,
		authenticateToken,
		authenticatedActionLimiter,
		func(req AuthRoutesRequest, res AuthRoutesResponse, _ AuthRoutesNextFunction) {
			// Get user ID from request context
			userID := req.UserID()
			if userID == nil {
				res.Status(401).JSON(map[string]any{
					"success": false,
					"error":   "Unauthorized",
				})
				return
			}

			user := authrepository.UserRepository.FindByID(*userID)
			if user == nil {
				res.Status(404).JSON(map[string]any{
					"success": false,
					"error":   "User not found",
				})
				return
			}

			res.JSON(map[string]any{
				"success": true,
				"user": map[string]any{
					"id":       user.ID,
					"username": user.Username,
				},
			})
		},
	)

	/**
	 * 修改密码 - Change password endpoint (protected route)
	 * POST /api/auth/change-password
	 */
	app.Post("/api/auth/change-password",
		apiRateLimiter,
		authenticateToken,
		authenticatedActionLimiter,
		func(req AuthRoutesRequest, res AuthRoutesResponse, _ AuthRoutesNextFunction) {
			body, _ := req.Body().(map[string]any)
			currentPassword, _ := body["currentPassword"].(string)
			newPassword, _ := body["newPassword"].(string)

			if currentPassword == "" || newPassword == "" {
				res.Status(400).JSON(map[string]any{
					"success": false,
					"error":   "Current password and new password are required",
				})
				return
			}

			// Validate new password strength
			passwordValidation := authservice.ValidatePasswordStrength(newPassword)
			if !passwordValidation.IsValid {
				res.Status(400).JSON(map[string]any{
					"success": false,
					"error":   "New password does not meet security requirements",
					"details": passwordValidation.Errors,
				})
				return
			}

			// Get current user
			userID := req.UserID()
			if userID == nil {
				res.Status(401).JSON(map[string]any{
					"success": false,
					"error":   "Unauthorized",
				})
				return
			}

			user := authrepository.UserRepository.FindByID(*userID)
			if user == nil {
				res.Status(404).JSON(map[string]any{
					"success": false,
					"error":   "User not found",
				})
				return
			}

			// Verify current password
			isValidPassword := authservice.VerifyPassword(currentPassword, user.PasswordHash)
			if !isValidPassword {
				res.Status(401).JSON(map[string]any{
					"success": false,
					"error":   "Current password is incorrect",
				})
				return
			}

			// Hash new password
			newPasswordHash := authservice.HashPassword(newPassword)

			// Update password
			if err := authrepository.UserRepository.UpdatePassword(user.ID, newPasswordHash); err != nil {
				log.Printf("[Auth] Change password error: %v", err)
				res.Status(500).JSON(map[string]any{
					"success": false,
					"error":   "Internal server error",
				})
				return
			}

			// Invalidate all tokens after password change
			authservice.InvalidateAllTokens()

			res.JSON(map[string]any{
				"success": true,
				"message": "Password changed successfully",
			})
		},
	)

	/**
	 * Token 刷新 - Token refresh endpoint
	 * POST /api/auth/refresh
	 */
	app.Post("/api/auth/refresh",
		apiRateLimiter,
		authenticatedActionLimiter,
		func(req AuthRoutesRequest, res AuthRoutesResponse, _ AuthRoutesNextFunction) {
			body, _ := req.Body().(map[string]any)
			token, _ := body["token"].(string)

			if token == "" {
				res.Status(400).JSON(map[string]any{
					"success": false,
					"error":   "Token is required",
				})
				return
			}

			newToken := authservice.RefreshToken(token)
			if newToken == nil {
				res.Status(401).JSON(map[string]any{
					"success": false,
					"error":   "Invalid or expired token",
				})
				return
			}

			res.JSON(map[string]any{
				"success": true,
				"token":   *newToken,
			})
		},
	)

	/**
	 * 生成 WebSocket Token - Generate WebSocket token
	 * GET /api/ws-token
	 *
	 * 注意：现在 WebSocket 直接复用主 token，此接口返回主 token 以保持向后兼容
	 * Note: WebSocket now reuses the main token, this endpoint returns the main token for backward compatibility
	 */
	// Rate limit WebSocket token endpoint
	// 为 WebSocket token 端点添加速率限制
	app.Get("/api/ws-token",
		apiRateLimiter,
		authenticatedActionLimiter,
		func(req AuthRoutesRequest, res AuthRoutesResponse, next AuthRoutesNextFunction) {
			sessionToken := extractTokenFromRequest(req)

			if sessionToken == nil {
				appError := webmiddleware.CreateAppError("Unauthorized: Invalid or missing session", 401, "unauthorized")
				res.Status(appError.StatusCode).JSON(map[string]any{
					"success": false,
					"error":   appError.Message,
					"code":    appError.Code,
				})
				return
			}

			decoded := authservice.VerifyToken(*sessionToken)
			if decoded == nil {
				appError := webmiddleware.CreateAppError("Unauthorized: Invalid session token", 401, "unauthorized")
				res.Status(appError.StatusCode).JSON(map[string]any{
					"success": false,
					"error":   appError.Message,
					"code":    appError.Code,
				})
				return
			}

			user := authrepository.UserRepository.FindByID(decoded.UserID)
			if user == nil {
				appError := webmiddleware.CreateAppError("Unauthorized: User not found", 401, "unauthorized")
				res.Status(appError.StatusCode).JSON(map[string]any{
					"success": false,
					"error":   appError.Message,
					"code":    appError.Code,
				})
				return
			}

			// 直接返回主 token，不再生成单独的 WebSocket token
			res.JSON(map[string]any{
				"success":   true,
				"wsToken":   *sessionToken,                              // 复用主 token
				"expiresIn": webconfig.AUTH_CONFIG.TOKEN.COOKIE_MAX_AGE, // 使用主 token 的过期时间
			})
		},
	)

	/**
	 * 二维码登录验证 - QR code login verification
	 * POST /api/auth/qr-login
	 */
	app.Post("/api/auth/qr-login",
		authRateLimiter,
		func(req AuthRoutesRequest, res AuthRoutesResponse, _ AuthRoutesNextFunction) {
			body, _ := req.Body().(map[string]any)
			qrToken, _ := body["qrToken"].(string)

			if qrToken == "" {
				res.Status(400).JSON(map[string]any{
					"success": false,
					"error":   "QR token is required",
				})
				return
			}

			// 获取客户端 IP（用于本地网络限制验证）
			// Get client IP (for local network restriction verification)
			clientIP := req.IP()
			if clientIP == "" {
				clientIP = req.RemoteAddress()
			}

			// 直接验证 QR token（无需 IPC）/ Verify QR token directly (no IPC)
			result := verifyQRTokenDirect(qrToken, clientIP)

			if result == nil || !result.Success || result.Data == nil {
				errMsg := "Invalid or expired QR token"
				if result != nil && result.Msg != "" {
					errMsg = result.Msg
				}
				res.Status(401).JSON(map[string]any{
					"success": false,
					"error":   errMsg,
				})
				return
			}

			// 设置 session cookie（远程模式下启用 secure 标志）
			// Set session cookie (enable secure flag in remote mode)
			cookieOptions := webconfig.GetCookieOptions()
			res.SetCookie(webconfig.AUTH_CONFIG.COOKIE.NAME, result.Data.SessionToken, CookieOptions{
				HTTPOnly: cookieOptions.HTTPOnly,
				Secure:   cookieOptions.Secure,
				SameSite: cookieOptions.SameSite,
				MaxAge:   webconfig.AUTH_CONFIG.TOKEN.COOKIE_MAX_AGE,
			})

			res.JSON(map[string]any{
				"success": true,
				"user": map[string]any{
					"username": result.Data.Username,
				},
				"token": result.Data.SessionToken,
			})
		},
	)

	/**
	 * 二维码登录页面 - QR code login page
	 * GET /qr-login
	 * 安全处理：返回静态 HTML，JavaScript 从 URL 读取 token，避免 XSS
	 * Security: Return static HTML, JavaScript reads token from URL to prevent XSS
	 */
	app.Get("/qr-login",
		func(_ AuthRoutesRequest, res AuthRoutesResponse, _ AuthRoutesNextFunction) {
			res.Send(qrLoginPageHTML)
		},
	)
}
