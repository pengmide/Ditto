/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package weixin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	mrand "math/rand"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// TODO(refactor-go): WeixinMonitor.go still contains a temporary local typing
// placeholder. Once that file is allowed to change, remove the placeholder and
// switch it to use the real TypingManager implementation in this file.

const (
	weixinTypingIntervalMs     int64 = 10_000
	weixinTypingRetryDelayMs   int64 = 500
	weixinTypingMaxRetries           = 2
	weixinTypingCacheTTLMS     int64 = 24 * 60 * 60 * 1000
	weixinTypingInitialRetryMs int64 = 2_000
	weixinTypingMaxRetryMs     int64 = 60 * 60 * 1000
	weixinTypingAPITimeoutMs   int64 = 10_000
)

type weixinTypingConfigCacheEntry struct {
	TypingTicket string
	NextFetchAt  int64
	RetryDelayMs int64
}

type weixinTypingActiveSession struct {
	Ticker  *time.Ticker
	Stop    func() error
	Dispose func()
}

// TypingManagerOpts mirrors src/process/channels/plugins/weixin/WeixinTyping.ts
// TypingManagerOpts.
type TypingManagerOpts struct {
	BaseURL string
	Token   string
	// X-WECHAT-UIN header value. Generated once in startMonitor and passed through.
	WechatUin string
	// When canceled: clear all intervals and abort in-flight TYPING fetches.
	AbortSignal context.Context
	Log         func(msg string)
}

type weixinTypingAPIParams struct {
	BaseURL   string
	Token     string
	WechatUin string
	Endpoint  string
	Body      map[string]any
	TimeoutMs int64
	Signal    context.Context
}

type weixinTypingGetConfigParams struct {
	BaseURL      string
	Token        string
	WechatUin    string
	UserID       string
	ContextToken *string
	Signal       context.Context
}

type weixinTypingSendTypingParams struct {
	BaseURL      string
	Token        string
	WechatUin    string
	UserID       string
	TypingTicket string
	Status       int
	Signal       context.Context
}

type weixinTypingGetConfigResponse struct {
	Ret          *int64  `json:"ret,omitempty"`
	ErrCode      *int64  `json:"errcode,omitempty"`
	TypingTicket *string `json:"typing_ticket,omitempty"`
}

// TypingManager manages the WeChat "typing..." indicator lifecycle for all
// active conversations. One instance is shared across all concurrent messages.
type TypingManager struct {
	configCache    map[string]weixinTypingConfigCacheEntry
	activeSessions map[string]*weixinTypingActiveSession
	stopped        bool
	opts           TypingManagerOpts
	mu             sync.Mutex
}

// NewTypingManager creates a new TypingManager.
func NewTypingManager(opts TypingManagerOpts) *TypingManager {
	manager := &TypingManager{
		configCache:    make(map[string]weixinTypingConfigCacheEntry),
		activeSessions: make(map[string]*weixinTypingActiveSession),
		opts:           opts,
	}

	if manager.opts.Log == nil {
		manager.opts.Log = func(string) {}
	}

	if opts.AbortSignal != nil {
		go func() {
			<-opts.AbortSignal.Done()

			manager.mu.Lock()
			manager.stopped = true

			sessions := make([]*weixinTypingActiveSession, 0, len(manager.activeSessions))
			for _, session := range manager.activeSessions {
				sessions = append(sessions, session)
			}
			manager.activeSessions = make(map[string]*weixinTypingActiveSession)
			manager.mu.Unlock()

			for _, session := range sessions {
				if session != nil && session.Dispose != nil {
					session.Dispose()
				}
			}
		}()
	}

	return manager
}

func weixinTypingAPIPost(params weixinTypingAPIParams) (string, error) {
	urlText := strings.TrimRight(params.BaseURL, "/") + "/" + params.Endpoint
	bodyBytes, err := json.Marshal(params.Body)
	if err != nil {
		return "", err
	}

	parent := context.Background()
	if params.Signal != nil {
		parent = params.Signal
	}

	requestCtx, cancel := context.WithTimeout(parent, time.Duration(params.TimeoutMs)*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, urlText, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("AuthorizationType", "ilink_bot_token")
	req.Header.Set("Authorization", "Bearer "+params.Token)
	req.Header.Set("Content-Length", strconv.Itoa(len(bodyBytes)))
	req.Header.Set("X-WECHAT-UIN", params.WechatUin)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	textBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	text := string(textBytes)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("%s HTTP %d: %s", params.Endpoint, resp.StatusCode, text)
	}

	return text, nil
}

func weixinTypingCallGetConfig(params weixinTypingGetConfigParams) (string, error) {
	body := map[string]any{
		"ilink_user_id": params.UserID,
		"base_info":     map[string]any{},
	}
	if params.ContextToken != nil {
		body["context_token"] = *params.ContextToken
	}

	text, err := weixinTypingAPIPost(weixinTypingAPIParams{
		BaseURL:   params.BaseURL,
		Token:     params.Token,
		WechatUin: params.WechatUin,
		Endpoint:  "ilink/bot/getconfig",
		Body:      body,
		TimeoutMs: weixinTypingAPITimeoutMs,
		Signal:    params.Signal,
	})
	if err != nil {
		return "", err
	}

	var resp weixinTypingGetConfigResponse
	if err := json.Unmarshal([]byte(text), &resp); err != nil {
		return "", err
	}

	if (resp.Ret != nil && *resp.Ret != 0) || (resp.ErrCode != nil && *resp.ErrCode != 0) {
		return "", fmt.Errorf("getconfig API error: ret=%s errcode=%s", weixinTypingInt64String(resp.Ret), weixinTypingInt64String(resp.ErrCode))
	}

	if resp.TypingTicket == nil {
		return "", nil
	}

	return *resp.TypingTicket, nil
}

func weixinTypingCallSendTyping(params weixinTypingSendTypingParams) error {
	_, err := weixinTypingAPIPost(weixinTypingAPIParams{
		BaseURL:   params.BaseURL,
		Token:     params.Token,
		WechatUin: params.WechatUin,
		Endpoint:  "ilink/bot/sendtyping",
		Body: map[string]any{
			"ilink_user_id": params.UserID,
			"typing_ticket": params.TypingTicket,
			"status":        params.Status,
			"base_info":     map[string]any{},
		},
		TimeoutMs: weixinTypingAPITimeoutMs,
		Signal:    params.Signal,
	})
	return err
}

func (m *TypingManager) isStoppedOrAborted() bool {
	m.mu.Lock()
	stopped := m.stopped
	m.mu.Unlock()

	return stopped || (m.opts.AbortSignal != nil && m.opts.AbortSignal.Err() != nil)
}

func (m *TypingManager) getActiveSession(userID string) *weixinTypingActiveSession {
	m.mu.Lock()
	session := m.activeSessions[userID]
	m.mu.Unlock()
	return session
}

func (m *TypingManager) getTypingTicket(userID string, contextToken *string) string {
	now := weixinTypingNowMs()

	m.mu.Lock()
	entry, exists := m.configCache[userID]
	if exists && now < entry.NextFetchAt {
		m.mu.Unlock()
		return entry.TypingTicket
	}
	m.mu.Unlock()

	ticket, err := weixinTypingCallGetConfig(weixinTypingGetConfigParams{
		BaseURL:      m.opts.BaseURL,
		Token:        m.opts.Token,
		WechatUin:    m.opts.WechatUin,
		UserID:       userID,
		ContextToken: contextToken,
		Signal:       m.opts.AbortSignal,
	})
	if err == nil {
		m.mu.Lock()
		m.configCache[userID] = weixinTypingConfigCacheEntry{
			TypingTicket: ticket,
			NextFetchAt:  now + int64(mrand.Float64()*float64(weixinTypingCacheTTLMS)),
			RetryDelayMs: weixinTypingInitialRetryMs,
		}
		m.mu.Unlock()
		return ticket
	}

	m.opts.Log(fmt.Sprintf("[weixin-typing] getConfig failed for %s: %s", userID, err.Error()))

	m.mu.Lock()
	prev, hasPrev := m.configCache[userID]
	prevDelay := weixinTypingInitialRetryMs
	if hasPrev && prev.RetryDelayMs > 0 {
		prevDelay = prev.RetryDelayMs
	}
	nextDelay := prevDelay * 2
	if nextDelay > weixinTypingMaxRetryMs {
		nextDelay = weixinTypingMaxRetryMs
	}

	nextFetchAt := now + weixinTypingInitialRetryMs
	typingTicket := ""
	if hasPrev {
		nextFetchAt = now + nextDelay
		typingTicket = prev.TypingTicket
	}

	m.configCache[userID] = weixinTypingConfigCacheEntry{
		TypingTicket: typingTicket,
		NextFetchAt:  nextFetchAt,
		RetryDelayMs: nextDelay,
	}
	m.mu.Unlock()

	return typingTicket
}

func (m *TypingManager) sendTypingRetry(userID string, ticket string) error {
	delay := weixinTypingRetryDelayMs

	for attempt := 0; attempt <= weixinTypingMaxRetries; attempt++ {
		err := weixinTypingCallSendTyping(weixinTypingSendTypingParams{
			BaseURL:      m.opts.BaseURL,
			Token:        m.opts.Token,
			WechatUin:    m.opts.WechatUin,
			UserID:       userID,
			TypingTicket: ticket,
			Status:       1,
			Signal:       m.opts.AbortSignal,
		})
		if err == nil {
			return nil
		}

		if attempt == weixinTypingMaxRetries {
			m.opts.Log(fmt.Sprintf("[weixin-typing] sendTyping failed for %s: %s", userID, err.Error()))
			return nil
		}

		weixinTypingSleep(delay)
		delay *= 2
	}

	return nil
}

func (m *TypingManager) sendCancel(userID string, ticket string) error {
	_ = weixinTypingCallSendTyping(weixinTypingSendTypingParams{
		BaseURL:      m.opts.BaseURL,
		Token:        m.opts.Token,
		WechatUin:    m.opts.WechatUin,
		UserID:       userID,
		TypingTicket: ticket,
		Status:       2,
		Signal:       nil,
	})

	return nil
}

// StartTyping starts the typing indicator for userID and returns an idempotent
// stop function.
func (m *TypingManager) StartTyping(userID string, contextToken *string) (func() error, error) {
	if m.isStoppedOrAborted() {
		return weixinTypingNoopStop, nil
	}

	existing := m.getActiveSession(userID)
	if existing != nil && existing.Stop != nil {
		if err := existing.Stop(); err != nil {
			return nil, err
		}
	}

	ticket := m.getTypingTicket(userID, contextToken)
	if ticket == "" {
		return weixinTypingNoopStop, nil
	}

	go func() {
		_ = m.sendTypingRetry(userID, ticket)
	}()

	if m.isStoppedOrAborted() {
		return weixinTypingNoopStop, nil
	}

	ticker := time.NewTicker(time.Duration(weixinTypingIntervalMs) * time.Millisecond)
	doneCh := make(chan struct{})

	var disposeOnce sync.Once
	dispose := func() {
		disposeOnce.Do(func() {
			ticker.Stop()
			close(doneCh)
			m.mu.Lock()
			delete(m.activeSessions, userID)
			m.mu.Unlock()
		})
	}

	var stopOnce sync.Once
	stop := func() error {
		stopOnce.Do(func() {
			dispose()
			_ = m.sendCancel(userID, ticket)
		})
		return nil
	}

	go func() {
		for {
			select {
			case <-ticker.C:
				if !m.isStoppedOrAborted() {
					go func() {
						_ = m.sendTypingRetry(userID, ticket)
					}()
				}
			case <-doneCh:
				return
			}
		}
	}()

	m.mu.Lock()
	m.activeSessions[userID] = &weixinTypingActiveSession{
		Ticker:  ticker,
		Stop:    stop,
		Dispose: dispose,
	}
	m.mu.Unlock()

	return stop, nil
}

func weixinTypingNoopStop() error {
	return nil
}

func weixinTypingSleep(ms int64) {
	time.Sleep(time.Duration(ms) * time.Millisecond)
}

func weixinTypingNowMs() int64 {
	return time.Now().UnixMilli()
}

func weixinTypingInt64String(value *int64) string {
	if value == nil {
		return "<nil>"
	}

	return strconv.FormatInt(*value, 10)
}
