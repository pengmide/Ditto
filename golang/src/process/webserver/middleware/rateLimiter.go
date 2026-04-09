/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 *
 * Simple in-memory rate limiter middleware without external dependencies
 * 简单的内存速率限制中间件，无需外部依赖
 */

package middleware

import (
	"fmt"
	"sync"
	"time"

	webtypes "ditto-golang/src/process/webserver/types"
)

const (
	rateLimiterCleanupIntervalMs = int64(60000)
	rateLimiterTimeLayout        = "2006-01-02T15:04:05.000Z"
)

// RateLimitConfig mirrors the TS rate limiter configuration.
type RateLimitConfig struct {
	WindowMs               int64                             // Time window in milliseconds / 时间窗口（毫秒）
	Max                    int                               // Max requests per window / 每个窗口最大请求数
	Message                *string                           // Custom error message / 自定义错误消息
	KeyGenerator           func(req webtypes.Request) string // Custom key generator / 自定义key生成器
	SkipSuccessfulRequests bool                              // Skip counting successful requests / 跳过成功请求计数
	Skip                   func(req webtypes.Request) bool   // Function to skip certain requests / 跳过特定请求的函数
}

// RateLimitEntry stores the in-memory rate limit counter state.
type RateLimitEntry struct {
	Count     int   `json:"count"`
	ResetTime int64 `json:"resetTime"`
}

// RateLimitMiddleware mirrors the TS function-with-destroy shape using a Go wrapper.
type RateLimitMiddleware struct {
	Handler webtypes.RequestHandler
	Destroy func()
}

/**
 * In-memory store for rate limit tracking
 * 内存存储用于速率限制跟踪
 */
type RateLimitStore struct {
	mu       sync.RWMutex
	store    map[string]RateLimitEntry
	ticker   *time.Ticker
	stopCh   chan struct{}
	stopOnce sync.Once
}

func NewRateLimitStore() *RateLimitStore {
	s := &RateLimitStore{
		store:  make(map[string]RateLimitEntry),
		ticker: time.NewTicker(time.Duration(rateLimiterCleanupIntervalMs) * time.Millisecond),
		stopCh: make(chan struct{}),
	}

	go s.runCleanupLoop()

	return s
}

func (s *RateLimitStore) Get(key string) (RateLimitEntry, bool) {
	if s == nil {
		return RateLimitEntry{}, false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	entry, ok := s.store[key]
	return entry, ok
}

func (s *RateLimitStore) Set(key string, value RateLimitEntry) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.store == nil {
		s.store = make(map[string]RateLimitEntry)
	}
	s.store[key] = value
}

func (s *RateLimitStore) Delete(key string) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.store, key)
}

func (s *RateLimitStore) Cleanup() {
	if s == nil {
		return
	}

	now := time.Now().UnixMilli()

	s.mu.Lock()
	defer s.mu.Unlock()

	for key, entry := range s.store {
		if now > entry.ResetTime {
			delete(s.store, key)
		}
	}
}

func (s *RateLimitStore) Destroy() {
	if s == nil {
		return
	}

	s.stopOnce.Do(func() {
		if s.ticker != nil {
			s.ticker.Stop()
		}
		close(s.stopCh)

		s.mu.Lock()
		defer s.mu.Unlock()
		s.store = make(map[string]RateLimitEntry)
	})
}

func (s *RateLimitStore) runCleanupLoop() {
	if s == nil || s.ticker == nil {
		return
	}

	for {
		select {
		case <-s.ticker.C:
			s.Cleanup()
		case <-s.stopCh:
			return
		}
	}
}

/**
 * Create a rate limiter middleware
 * 创建速率限制中间件
 */
func CreateRateLimiter(config RateLimitConfig) RateLimitMiddleware {
	message := "Too many requests, please try again later"
	if config.Message != nil {
		message = *config.Message
	}

	keyGenerator := config.KeyGenerator
	if keyGenerator == nil {
		keyGenerator = func(req webtypes.Request) string {
			// TODO(refactor-go): Request should expose client IP / remote address
			// through golang/src/process/webserver/types/express.go.
			if ip := req.IP(); ip != "" {
				return ip
			}
			if remote := req.RemoteAddress(); remote != "" {
				return remote
			}
			return "unknown"
		}
	}

	skip := config.Skip
	if skip == nil {
		skip = func(_ webtypes.Request) bool {
			return false
		}
	}

	store := NewRateLimitStore()

	handler := func(req webtypes.Request, res webtypes.Response, next webtypes.NextFunction) {
		if skip(req) {
			next(nil)
			return
		}

		key := keyGenerator(req)
		now := time.Now().UnixMilli()

		entry, ok := store.Get(key)
		if !ok || now > entry.ResetTime {
			entry = RateLimitEntry{
				Count:     0,
				ResetTime: now + config.WindowMs,
			}
		}

		entry.Count++
		store.Set(key, entry)

		// TODO(refactor-go): Response header/status/json/finish hooks must come
		// from golang/src/process/webserver/types/express.go. This file keeps the
		// direct middleware calls and does not add a local shim.
		res.SetHeader("X-RateLimit-Limit", fmt.Sprintf("%d", config.Max))
		res.SetHeader("X-RateLimit-Remaining", fmt.Sprintf("%d", maxInt(0, config.Max-entry.Count)))
		res.SetHeader("X-RateLimit-Reset", time.UnixMilli(entry.ResetTime).UTC().Format(rateLimiterTimeLayout))

		if entry.Count > config.Max {
			retryAfter := retryAfterSeconds(entry.ResetTime, now)
			res.SetHeader("Retry-After", fmt.Sprintf("%d", retryAfter))
			res.Status(429).JSON(map[string]any{
				"error":      message,
				"retryAfter": retryAfter,
			})
			return
		}

		if config.SkipSuccessfulRequests {
			res.On("finish", func() {
				if res.StatusCode() < 400 {
					currentEntry, exists := store.Get(key)
					if !exists {
						return
					}

					currentEntry.Count = maxInt(0, currentEntry.Count-1)
					store.Set(key, currentEntry)
				}
			})
		}

		next(nil)
	}

	return RateLimitMiddleware{
		Handler: handler,
		Destroy: func() {
			store.Destroy()
		},
	}
}

/**
 * Predefined rate limiters for common use cases
 * 常见用例的预定义速率限制器
 */

// Authentication endpoints - strict limit / 认证端点 - 严格限制
var AuthRateLimiter = CreateRateLimiter(RateLimitConfig{
	WindowMs:               15 * 60 * 1000, // 15 minutes / 15分钟
	Max:                    5,              // 5 attempts per window / 每个窗口5次尝试
	Message:                stringPtr("Too many authentication attempts, please try again later"),
	SkipSuccessfulRequests: true, // Don't count successful logins / 不计算成功登录
})

// API endpoints - moderate limit / API端点 - 中等限制
var APIRateLimiter = CreateRateLimiter(RateLimitConfig{
	WindowMs: 60 * 1000, // 1 minute / 1分钟
	Max:      60,        // 60 requests per minute / 每分钟60次请求
	Message:  stringPtr("Too many API requests, please slow down"),
})

// File operations - moderate limit / 文件操作 - 中等限制
var FileOperationLimiter = CreateRateLimiter(RateLimitConfig{
	WindowMs: 60 * 1000, // 1 minute / 1分钟
	Max:      30,        // 30 operations per minute / 每分钟30次操作
	Message:  stringPtr("Too many file operations, please slow down"),
})

// WebSocket/Streaming - lenient limit / WebSocket/流式传输 - 宽松限制
var StreamingLimiter = CreateRateLimiter(RateLimitConfig{
	WindowMs: 60 * 1000, // 1 minute / 1分钟
	Max:      120,       // 120 requests per minute / 每分钟120次请求
	Message:  stringPtr("Too many streaming requests, please slow down"),
})

// Authenticated user actions - protect sensitive endpoints / 已认证用户操作 - 保护敏感端点
var AuthenticatedActionLimiter = CreateRateLimiter(RateLimitConfig{
	WindowMs: 60 * 1000, // 1 minute / 1分钟
	Max:      20,        // 20 actions per minute / 每分钟20次操作
	Message:  stringPtr("Too many sensitive actions, please try again later"),
	KeyGenerator: func(req webtypes.Request) string {
		// TODO(refactor-go): Request should expose the authenticated user from
		// golang/src/process/webserver/types/express.go.
		if userID := req.UserID(); userID != nil && *userID != "" {
			return "user:" + *userID
		}

		ip := req.IP()
		if ip == "" {
			ip = req.RemoteAddress()
		}
		if ip == "" {
			ip = "unknown"
		}

		return "ip:" + ip
	},
})

func retryAfterSeconds(resetTime int64, now int64) int64 {
	remainingMs := resetTime - now
	if remainingMs <= 0 {
		return 0
	}

	return (remainingMs + 999) / 1000
}

func maxInt(left int, right int) int {
	if left > right {
		return left
	}

	return right
}

func stringPtr(value string) *string {
	return &value
}
