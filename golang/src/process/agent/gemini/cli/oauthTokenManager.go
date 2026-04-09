/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package cli

import (
	"log"
	"sync"
	"time"
)

/**
 * OAuth Token Manager - Preventive Token Refresh Management
 * OAuth Token Manager - 预防性 Token 刷新管理
 *
 * Solves the issue of stream disconnection due to Token expiration in OAuth mode.
 * 解决 OAuth 模式下 Token 过期导致的断流问题
 *
 * Key Features:
 * 主要功能：
 * 1. Token Validity Monitoring / Token 有效期监控
 * 2. Preventive Refresh (refresh before expiration) / 预防性刷新（在过期前主动刷新）
 * 3. Refresh State Tracking / 刷新状态追踪
 * 4. Token Synchronization during concurrent requests / 并发请求时的 Token 同步
 */

// TODO(refactor-go): Replace the file-local AuthType placeholder below with the
// direct Go mirror of @office-ai/aioncli-core.AuthType once that shared
// dependency is available in this repository.

type AuthType string

const AuthTypeLoginWithGoogle AuthType = "LOGIN_WITH_GOOGLE"

// Token State / Token 状态
type TokenState string

const (
	TokenStateValid         TokenState = "valid"
	TokenStateExpiringSoon  TokenState = "expiring_soon"
	TokenStateExpired       TokenState = "expired"
	TokenStateRefreshing    TokenState = "refreshing"
	TokenStateRefreshFailed TokenState = "refresh_failed"
	TokenStateUnknown       TokenState = "unknown"
)

// Token Information / Token 信息
type TokenInfo struct {
	AccessToken      *string    `json:"accessToken,omitempty"`
	ExpiryTime       *int64     `json:"expiryTime,omitempty"`
	RefreshToken     *string    `json:"refreshToken,omitempty"`
	State            TokenState `json:"state"`
	LastRefreshTime  *int64     `json:"lastRefreshTime,omitempty"`
	LastRefreshError *string    `json:"lastRefreshError,omitempty"`
}

// Token Management Configuration / Token 管理配置
type TokenManagerConfig struct {
	// Pre-refresh window (ms) - How long before expiration to start refreshing.
	PreRefreshWindowMs int64 `json:"preRefreshWindowMs"`
	// Refresh timeout (ms).
	RefreshTimeoutMs int64 `json:"refreshTimeoutMs"`
	// Maximum refresh retries.
	MaxRefreshRetries int `json:"maxRefreshRetries"`
	// Refresh retry interval (ms).
	RefreshRetryIntervalMs int64 `json:"refreshRetryIntervalMs"`
}

// Default Configuration / 默认配置
var DEFAULT_TOKEN_MANAGER_CONFIG = TokenManagerConfig{
	PreRefreshWindowMs:     5 * 60 * 1000,
	RefreshTimeoutMs:       30 * 1000,
	MaxRefreshRetries:      3,
	RefreshRetryIntervalMs: 2000,
}

// Token Events / Token 事件
type TokenEvent struct {
	Type             string  `json:"type"`
	ExpiryTime       *int64  `json:"expiryTime,omitempty"`
	RemainingMs      *int64  `json:"remainingMs,omitempty"`
	NewExpiryTime    *int64  `json:"newExpiryTime,omitempty"`
	Error            *string `json:"error,omitempty"`
	RetriesRemaining *int    `json:"retriesRemaining,omitempty"`
}

type refreshAttemptResult struct {
	success bool
	err     error
}

/**
 * OAuth Token Manager
 * OAuth Token 管理器
 */
type OAuthTokenManager struct {
	mu sync.Mutex

	config          TokenManagerConfig
	tokenInfo       TokenInfo
	refreshDone     chan struct{}
	refreshResult   bool
	checkTicker     *time.Ticker
	checkStopCh     chan struct{}
	onTokenEvent    func(TokenEvent)
	refreshCallback func() (bool, error)
	authType        AuthType
}

// NewOAuthTokenManager mirrors new OAuthTokenManager().
func NewOAuthTokenManager(
	authType AuthType,
	config *TokenManagerConfig,
	onTokenEvent func(TokenEvent),
) *OAuthTokenManager {
	resolvedConfig := DEFAULT_TOKEN_MANAGER_CONFIG
	if config != nil {
		resolvedConfig = TokenManagerConfig{
			PreRefreshWindowMs:     resolvedConfig.PreRefreshWindowMs,
			RefreshTimeoutMs:       resolvedConfig.RefreshTimeoutMs,
			MaxRefreshRetries:      resolvedConfig.MaxRefreshRetries,
			RefreshRetryIntervalMs: resolvedConfig.RefreshRetryIntervalMs,
		}
		if config.PreRefreshWindowMs != 0 {
			resolvedConfig.PreRefreshWindowMs = config.PreRefreshWindowMs
		}
		if config.RefreshTimeoutMs != 0 {
			resolvedConfig.RefreshTimeoutMs = config.RefreshTimeoutMs
		}
		if config.MaxRefreshRetries != 0 {
			resolvedConfig.MaxRefreshRetries = config.MaxRefreshRetries
		}
		if config.RefreshRetryIntervalMs != 0 {
			resolvedConfig.RefreshRetryIntervalMs = config.RefreshRetryIntervalMs
		}
	}

	return &OAuthTokenManager{
		config:       resolvedConfig,
		tokenInfo:    TokenInfo{State: TokenStateUnknown},
		onTokenEvent: onTokenEvent,
		authType:     authType,
	}
}

// SetRefreshCallback mirrors setRefreshCallback().
func (m *OAuthTokenManager) SetRefreshCallback(callback func() (bool, error)) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.refreshCallback = callback
}

// UpdateTokenInfo mirrors updateTokenInfo().
func (m *OAuthTokenManager) UpdateTokenInfo(accessToken *string, expiryTime *int64, refreshToken *string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.tokenInfo = TokenInfo{
		AccessToken:      copyStringPtr(accessToken),
		ExpiryTime:       copyInt64Ptr(expiryTime),
		RefreshToken:     copyStringPtr(refreshToken),
		State:            m.calculateTokenStateLocked(expiryTime),
		LastRefreshTime:  copyInt64Ptr(m.tokenInfo.LastRefreshTime),
		LastRefreshError: copyStringPtr(m.tokenInfo.LastRefreshError),
	}
}

// StartAutoCheck mirrors startAutoCheck().
func (m *OAuthTokenManager) StartAutoCheck(intervalMs ...int64) {
	interval := int64(30000)
	if len(intervalMs) > 0 && intervalMs[0] > 0 {
		interval = intervalMs[0]
	}

	m.StopAutoCheck()

	ticker := time.NewTicker(time.Duration(interval) * time.Millisecond)
	stopCh := make(chan struct{})

	m.mu.Lock()
	m.checkTicker = ticker
	m.checkStopCh = stopCh
	m.mu.Unlock()

	go func() {
		for {
			select {
			case <-ticker.C:
				m.CheckAndRefreshIfNeeded()
			case <-stopCh:
				return
			}
		}
	}()
}

// StopAutoCheck mirrors stopAutoCheck().
func (m *OAuthTokenManager) StopAutoCheck() {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.checkTicker != nil {
		m.checkTicker.Stop()
		m.checkTicker = nil
	}
	if m.checkStopCh != nil {
		close(m.checkStopCh)
		m.checkStopCh = nil
	}
}

// GetTokenState mirrors getTokenState().
func (m *OAuthTokenManager) GetTokenState() TokenState {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.tokenInfo.State
}

// GetRemainingValidTime mirrors getRemainingValidTime().
func (m *OAuthTokenManager) GetRemainingValidTime() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()

	return remainingValidTimeLocked(m.tokenInfo.ExpiryTime)
}

// IsTokenExpiringSoon mirrors isTokenExpiringSoon().
func (m *OAuthTokenManager) IsTokenExpiringSoon() bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	remaining := remainingValidTimeLocked(m.tokenInfo.ExpiryTime)
	return remaining >= 0 && remaining < m.config.PreRefreshWindowMs
}

// IsTokenExpired mirrors isTokenExpired().
func (m *OAuthTokenManager) IsTokenExpired() bool {
	return m.GetRemainingValidTime() == 0
}

// CheckAndRefreshIfNeeded mirrors checkAndRefreshIfNeeded().
func (m *OAuthTokenManager) CheckAndRefreshIfNeeded() bool {
	// Only manage Token for OAuth mode / 只对 OAuth 模式进行 Token 管理
	if m.authType != AuthTypeLoginWithGoogle {
		return true
	}

	m.mu.Lock()
	state := m.calculateTokenStateLocked(m.tokenInfo.ExpiryTime)
	m.tokenInfo.State = state
	expiryTime := copyInt64Ptr(m.tokenInfo.ExpiryTime)
	remainingMs := remainingValidTimeLocked(m.tokenInfo.ExpiryTime)
	m.mu.Unlock()

	switch state {
	case TokenStateValid:
		return true

	case TokenStateExpiringSoon:
		if expiryTime != nil {
			remaining := remainingMs
			m.emitTokenEvent(TokenEvent{
				Type:        "token_expiring_soon",
				ExpiryTime:  expiryTime,
				RemainingMs: &remaining,
			})
		}
		// Preventive refresh, but do not block current operation.
		go func() {
			_ = m.triggerRefresh()
		}()
		return true

	case TokenStateExpired:
		m.emitTokenEvent(TokenEvent{Type: "token_expired"})
		return m.triggerRefresh()

	case TokenStateRefreshing:
		return m.waitForRefresh()

	default:
		return true
	}
}

// ForceRefresh mirrors forceRefresh().
func (m *OAuthTokenManager) ForceRefresh() bool {
	return m.triggerRefresh()
}

func (m *OAuthTokenManager) triggerRefresh() bool {
	m.mu.Lock()
	if m.refreshDone != nil {
		done := m.refreshDone
		m.mu.Unlock()
		<-done
		return m.readRefreshResult()
	}

	if m.refreshCallback == nil {
		m.mu.Unlock()
		log.Printf("[OAuthTokenManager] No refresh callback set")
		return false
	}

	m.tokenInfo.State = TokenStateRefreshing
	done := make(chan struct{})
	m.refreshDone = done
	m.mu.Unlock()

	m.emitTokenEvent(TokenEvent{Type: "token_refresh_started"})

	result := m.executeRefresh()

	m.mu.Lock()
	m.refreshResult = result
	if m.refreshDone == done {
		close(done)
		m.refreshDone = nil
	}
	m.mu.Unlock()

	return result
}

func (m *OAuthTokenManager) executeRefresh() bool {
	lastError := "Unknown error"

	for attempt := 0; attempt < m.config.MaxRefreshRetries; attempt++ {
		success, err := m.runRefreshAttempt()
		if err == nil {
			if success {
				now := time.Now().UnixMilli()

				m.mu.Lock()
				m.tokenInfo.State = TokenStateValid
				m.tokenInfo.LastRefreshTime = &now
				m.tokenInfo.LastRefreshError = nil
				newExpiryTime := copyInt64Ptr(m.tokenInfo.ExpiryTime)
				m.mu.Unlock()

				if newExpiryTime == nil {
					fallback := time.Now().UnixMilli() + 3600000
					newExpiryTime = &fallback
				}

				m.emitTokenEvent(TokenEvent{
					Type:          "token_refresh_success",
					NewExpiryTime: newExpiryTime,
				})

				return true
			}
			continue
		}

		lastError = err.Error()
		retriesRemaining := m.config.MaxRefreshRetries - attempt - 1
		m.emitTokenEvent(TokenEvent{
			Type:             "token_refresh_failed",
			Error:            &lastError,
			RetriesRemaining: &retriesRemaining,
		})

		if retriesRemaining > 0 {
			m.delay(m.config.RefreshRetryIntervalMs)
		}
	}

	m.mu.Lock()
	m.tokenInfo.State = TokenStateRefreshFailed
	m.tokenInfo.LastRefreshError = &lastError
	m.mu.Unlock()

	return false
}

func (m *OAuthTokenManager) calculateTokenStateLocked(expiryTime *int64) TokenState {
	if m.tokenInfo.State == TokenStateRefreshing {
		return TokenStateRefreshing
	}

	if expiryTime == nil {
		return TokenStateUnknown
	}

	remaining := *expiryTime - time.Now().UnixMilli()
	if remaining <= 0 {
		return TokenStateExpired
	}
	if remaining < m.config.PreRefreshWindowMs {
		return TokenStateExpiringSoon
	}
	return TokenStateValid
}

func (m *OAuthTokenManager) delay(ms int64) {
	if ms <= 0 {
		return
	}
	time.Sleep(time.Duration(ms) * time.Millisecond)
}

// Dispose mirrors dispose().
func (m *OAuthTokenManager) Dispose() {
	m.StopAutoCheck()

	m.mu.Lock()
	defer m.mu.Unlock()

	m.refreshDone = nil
}

func (m *OAuthTokenManager) emitTokenEvent(event TokenEvent) {
	m.mu.Lock()
	handler := m.onTokenEvent
	m.mu.Unlock()

	if handler != nil {
		handler(event)
	}
}

func (m *OAuthTokenManager) readRefreshResult() bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.refreshResult
}

func (m *OAuthTokenManager) runRefreshAttempt() (bool, error) {
	m.mu.Lock()
	callback := m.refreshCallback
	timeoutMs := m.config.RefreshTimeoutMs
	m.mu.Unlock()

	if callback == nil {
		return false, nil
	}

	resultCh := make(chan refreshAttemptResult, 1)
	go func() {
		success, err := callback()
		resultCh <- refreshAttemptResult{success: success, err: err}
	}()

	timeout := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
	defer timeout.Stop()

	select {
	case result := <-resultCh:
		return result.success, result.err
	case <-timeout.C:
		return false, newOAuthTokenManagerError("Refresh timeout")
	}
}

func (m *OAuthTokenManager) waitForRefresh() bool {
	m.mu.Lock()
	done := m.refreshDone
	m.mu.Unlock()

	if done != nil {
		<-done
		return m.readRefreshResult()
	}
	return false
}

// Global Token Manager Instance (Lazy loaded) / 全局 Token 管理器实例（懒加载）
var (
	globalTokenManager   *OAuthTokenManager
	globalTokenManagerMu sync.Mutex
)

// GetGlobalTokenManager mirrors getGlobalTokenManager().
func GetGlobalTokenManager(authType AuthType) *OAuthTokenManager {
	globalTokenManagerMu.Lock()
	defer globalTokenManagerMu.Unlock()

	if globalTokenManager == nil || globalTokenManager.authType != authType {
		globalTokenManager = NewOAuthTokenManager(authType, nil, nil)
	}
	return globalTokenManager
}

// ResetGlobalTokenManager mirrors resetGlobalTokenManager().
func ResetGlobalTokenManager() {
	globalTokenManagerMu.Lock()
	defer globalTokenManagerMu.Unlock()

	if globalTokenManager != nil {
		globalTokenManager.Dispose()
		globalTokenManager = nil
	}
}

func copyInt64Ptr(value *int64) *int64 {
	if value == nil {
		return nil
	}
	result := *value
	return &result
}

func copyStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	result := *value
	return &result
}

func remainingValidTimeLocked(expiryTime *int64) int64 {
	if expiryTime == nil {
		return -1
	}
	remaining := *expiryTime - time.Now().UnixMilli()
	if remaining < 0 {
		return 0
	}
	return remaining
}

type oauthTokenManagerError struct {
	message string
}

func (e *oauthTokenManagerError) Error() string {
	if e == nil {
		return ""
	}
	return e.message
}

func newOAuthTokenManagerError(message string) error {
	return &oauthTokenManagerError{message: message}
}
