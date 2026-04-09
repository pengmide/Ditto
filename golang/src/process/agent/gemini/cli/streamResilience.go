/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package cli

import (
	"errors"
	"math"
	"math/rand/v2"
	"strings"
	"sync"
	"time"
)

/**
 * Stream Resilience Module - OAuth Stream Resilience Handling
 * Stream Resilience Module - OAuth 流式连接弹性处理
 *
 * Solves the issue of Gemini stream disconnection in OAuth mode.
 * 解决 OAuth 模式下 Gemini 断流问题
 *
 * Key Features:
 * 主要功能：
 * 1. SSE Reconnection Mechanism / SSE 重连机制
 * 2. Heartbeat Detection / 心跳检测
 * 3. Timeout Handling / 超时处理
 * 4. Connection State Monitoring / 连接状态监控
 */

var errStreamResilienceAborted = errors.New("Aborted")

// Stream Connection Configuration / 流式连接配置
type StreamResilienceConfig struct {
	// Maximum retries / 最大重试次数
	MaxRetries int `json:"maxRetries"`
	// Initial retry delay (ms) / 初始重试延迟 (ms)
	InitialRetryDelayMs int64 `json:"initialRetryDelayMs"`
	// Maximum retry delay (ms) / 最大重试延迟 (ms)
	MaxRetryDelayMs int64 `json:"maxRetryDelayMs"`
	// Heartbeat timeout (ms) / 心跳超时时间 (ms)
	HeartbeatTimeoutMs int64 `json:"heartbeatTimeoutMs"`
	// Single request timeout (ms) / 单次请求超时 (ms)
	RequestTimeoutMs int64 `json:"requestTimeoutMs"`
	// Enable auto-reconnect / 是否启用自动重连
	EnableAutoReconnect bool `json:"enableAutoReconnect"`
}

// Default Configuration / 默认配置
var DEFAULT_STREAM_RESILIENCE_CONFIG = StreamResilienceConfig{
	MaxRetries:          3,
	InitialRetryDelayMs: 1000,
	MaxRetryDelayMs:     10000,
	HeartbeatTimeoutMs:  90000,
	RequestTimeoutMs:    120000,
	EnableAutoReconnect: true,
}

// Stream State / 流状态
type StreamConnectionState string

const (
	StreamConnectionStateConnecting   StreamConnectionState = "connecting"
	StreamConnectionStateConnected    StreamConnectionState = "connected"
	StreamConnectionStateReconnecting StreamConnectionState = "reconnecting"
	StreamConnectionStateDisconnected StreamConnectionState = "disconnected"
	StreamConnectionStateFailed       StreamConnectionState = "failed"
)

const (
	streamConnectionEventStateChange     = "state_change"
	streamConnectionEventHeartbeatTimout = "heartbeat_timeout"
	streamConnectionEventRetryAttempt    = "retry_attempt"
	streamConnectionEventReconnectOK     = "reconnect_success"
	streamConnectionEventReconnectFailed = "reconnect_failed"
	streamHeartbeatCheckIntervalMs       = int64(5000)
	streamAbortPollIntervalMs            = int64(50)
)

// Connection Event Types / 连接事件类型
type StreamConnectionEvent struct {
	Type          string                 `json:"type"`
	State         *StreamConnectionState `json:"state,omitempty"`
	Reason        *string                `json:"reason,omitempty"`
	LastEventTime *int64                 `json:"lastEventTime,omitempty"`
	Attempt       *int                   `json:"attempt,omitempty"`
	MaxRetries    *int                   `json:"maxRetries,omitempty"`
	DelayMs       *int64                 `json:"delayMs,omitempty"`
	Error         error                  `json:"-"`
	ErrorMessage  *string                `json:"error,omitempty"`
}

// Stream Monitor / 流监控器
type StreamMonitor struct {
	mu sync.RWMutex

	lastEventTime     int64
	state             StreamConnectionState
	config            StreamResilienceConfig
	onConnectionEvent func(StreamConnectionEvent)
	heartbeatTicker   *time.Ticker
	heartbeatStopCh   chan struct{}
}

// NewStreamMonitor mirrors new StreamMonitor().
func NewStreamMonitor(
	config *StreamResilienceConfig,
	onConnectionEvent func(StreamConnectionEvent),
) *StreamMonitor {
	return &StreamMonitor{
		lastEventTime:     time.Now().UnixMilli(),
		state:             StreamConnectionStateDisconnected,
		config:            resolveStreamResilienceConfig(config),
		onConnectionEvent: onConnectionEvent,
	}
}

// Start mirrors start().
func (m *StreamMonitor) Start() {
	if m == nil {
		return
	}

	m.setState(StreamConnectionStateConnecting, nil)

	m.mu.Lock()
	m.lastEventTime = time.Now().UnixMilli()
	m.mu.Unlock()

	m.startHeartbeatCheck()
}

// RecordEvent mirrors recordEvent().
func (m *StreamMonitor) RecordEvent() {
	if m == nil {
		return
	}

	now := time.Now().UnixMilli()

	m.mu.Lock()
	m.lastEventTime = now
	state := m.state
	m.mu.Unlock()

	if state == StreamConnectionStateConnecting || state == StreamConnectionStateReconnecting {
		m.setState(StreamConnectionStateConnected, nil)
	}
}

// Stop mirrors stop().
func (m *StreamMonitor) Stop() {
	if m == nil {
		return
	}

	m.stopHeartbeatCheck()
	m.setState(StreamConnectionStateDisconnected, nil)
}

// MarkFailed mirrors markFailed().
func (m *StreamMonitor) MarkFailed(reason string) {
	if m == nil {
		return
	}

	m.stopHeartbeatCheck()
	m.setState(StreamConnectionStateFailed, streamResilienceStringPtr(reason))
}

// MarkReconnecting mirrors markReconnecting().
func (m *StreamMonitor) MarkReconnecting() {
	if m == nil {
		return
	}

	m.setState(StreamConnectionStateReconnecting, nil)
}

// GetState mirrors getState().
func (m *StreamMonitor) GetState() StreamConnectionState {
	if m == nil {
		return StreamConnectionStateDisconnected
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state
}

// GetLastEventTime mirrors getLastEventTime().
func (m *StreamMonitor) GetLastEventTime() int64 {
	if m == nil {
		return 0
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.lastEventTime
}

// IsHeartbeatTimeout mirrors isHeartbeatTimeout().
func (m *StreamMonitor) IsHeartbeatTimeout() bool {
	if m == nil {
		return false
	}

	m.mu.RLock()
	lastEventTime := m.lastEventTime
	heartbeatTimeoutMs := m.config.HeartbeatTimeoutMs
	m.mu.RUnlock()

	return time.Now().UnixMilli()-lastEventTime > heartbeatTimeoutMs
}

func (m *StreamMonitor) setState(state StreamConnectionState, reason *string) {
	if m == nil {
		return
	}

	var shouldNotify bool

	m.mu.Lock()
	if m.state != state {
		m.state = state
		shouldNotify = true
	}
	onConnectionEvent := m.onConnectionEvent
	m.mu.Unlock()

	if !shouldNotify || onConnectionEvent == nil {
		return
	}

	stateCopy := state
	onConnectionEvent(StreamConnectionEvent{
		Type:   streamConnectionEventStateChange,
		State:  &stateCopy,
		Reason: streamResilienceCopyStringPtr(reason),
	})
}

func (m *StreamMonitor) startHeartbeatCheck() {
	if m == nil {
		return
	}

	m.stopHeartbeatCheck()

	ticker := time.NewTicker(time.Duration(streamHeartbeatCheckIntervalMs) * time.Millisecond)
	stopCh := make(chan struct{})

	m.mu.Lock()
	m.heartbeatTicker = ticker
	m.heartbeatStopCh = stopCh
	onConnectionEvent := m.onConnectionEvent
	m.mu.Unlock()

	go func() {
		for {
			select {
			case <-ticker.C:
				if !m.IsHeartbeatTimeout() || onConnectionEvent == nil {
					continue
				}

				lastEventTime := m.GetLastEventTime()
				onConnectionEvent(StreamConnectionEvent{
					Type:          streamConnectionEventHeartbeatTimout,
					LastEventTime: streamResilienceInt64Ptr(lastEventTime),
				})
			case <-stopCh:
				return
			}
		}
	}()
}

func (m *StreamMonitor) stopHeartbeatCheck() {
	if m == nil {
		return
	}

	m.mu.Lock()
	ticker := m.heartbeatTicker
	stopCh := m.heartbeatStopCh
	m.heartbeatTicker = nil
	m.heartbeatStopCh = nil
	m.mu.Unlock()

	if ticker != nil {
		ticker.Stop()
	}
	if stopCh != nil {
		close(stopCh)
	}
}

// TODO(refactor-go): Replace StreamEventIterator with the direct Go mirror of
// the shared Gemini stream iterator abstraction once it is available.
type StreamEventIterator[T any] interface {
	Next() (event T, ok bool, err error)
}

type streamResilienceIterator[T any] struct {
	mu sync.Mutex

	stream   StreamEventIterator[T]
	monitor  *StreamMonitor
	started  bool
	finished bool
}

func (w *streamResilienceIterator[T]) Next() (T, bool, error) {
	var zero T

	if w == nil {
		return zero, false, nil
	}

	w.mu.Lock()
	if w.finished {
		w.mu.Unlock()
		return zero, false, nil
	}

	if !w.started {
		w.started = true
		w.monitor.Start()
	}
	stream := w.stream
	monitor := w.monitor
	w.mu.Unlock()

	event, ok, err := stream.Next()
	if err != nil {
		monitor.MarkFailed(err.Error())
		monitor.Stop()

		w.mu.Lock()
		w.finished = true
		w.mu.Unlock()
		return zero, false, err
	}

	if !ok {
		monitor.Stop()

		w.mu.Lock()
		w.finished = true
		w.mu.Unlock()
		return zero, false, nil
	}

	monitor.RecordEvent()
	return event, true, nil
}

/**
 * Stream Wrapper with Resilience
 * Wraps original stream, adding heartbeat detection and timeout handling
 * 带弹性处理的流包装器
 * 包装原始流，添加心跳检测和超时处理
 */
func WrapStreamWithResilience[T any](
	stream StreamEventIterator[T],
	config *StreamResilienceConfig,
	onConnectionEvent func(StreamConnectionEvent),
) StreamEventIterator[T] {
	if stream == nil {
		return &streamResilienceIterator[T]{
			stream:  &emptyStreamEventIterator[T]{},
			monitor: NewStreamMonitor(config, onConnectionEvent),
		}
	}

	return &streamResilienceIterator[T]{
		stream:  stream,
		monitor: NewStreamMonitor(config, onConnectionEvent),
	}
}

type emptyStreamEventIterator[T any] struct{}

func (emptyStreamEventIterator[T]) Next() (event T, ok bool, err error) {
	return event, false, nil
}

/**
 * Delay function
 * 延迟函数
 */
func Delay(ms int64, signal AbortSignal) error {
	if isStreamResilienceSignalAborted(signal) {
		return errStreamResilienceAborted
	}

	if ms <= 0 {
		if isStreamResilienceSignalAborted(signal) {
			return errStreamResilienceAborted
		}
		return nil
	}

	timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
	defer timer.Stop()

	if signal == nil {
		<-timer.C
		return nil
	}

	// TODO(refactor-go): Replace polling with the shared AbortSignal abort event
	// subscription once that direct dependency is available in Go.
	pollTicker := time.NewTicker(time.Duration(streamAbortPollIntervalMs) * time.Millisecond)
	defer pollTicker.Stop()

	for {
		select {
		case <-timer.C:
			return nil
		case <-pollTicker.C:
			if isStreamResilienceSignalAborted(signal) {
				return errStreamResilienceAborted
			}
		}
	}
}

/**
 * Calculate Exponential Backoff Delay
 * 计算指数退避延迟
 */
func CalculateBackoffDelay(attempt int, config StreamResilienceConfig) int64 {
	baseDelay := float64(config.InitialRetryDelayMs) * math.Pow(2, float64(attempt))
	jitter := baseDelay * 0.3 * (rand.Float64()*2 - 1)
	delay := baseDelay + jitter

	if delay < 0 {
		delay = 0
	}

	if delay > float64(config.MaxRetryDelayMs) {
		delay = float64(config.MaxRetryDelayMs)
	}

	return int64(delay)
}

/**
 * Check if error is retryable
 * 检查错误是否可重试
 */
func IsRetryableError(err error) bool {
	if err == nil {
		return false
	}

	message := strings.ToLower(err.Error())
	if strings.Contains(message, "fetch failed") ||
		strings.Contains(message, "network") ||
		strings.Contains(message, "timeout") ||
		strings.Contains(message, "connection") ||
		strings.Contains(message, "econnreset") ||
		strings.Contains(message, "socket hang up") {
		return true
	}

	return strings.Contains(message, "429") ||
		strings.Contains(message, "503") ||
		strings.Contains(message, "502") ||
		strings.Contains(message, "504")
}

/**
 * Tool Call Guard
 * Prevents tool calls from being cancelled during execution
 * 工具调用保护器
 * 防止工具调用在执行过程中被取消
 */
type ToolCallGuard struct {
	mu sync.RWMutex

	protectedCallIDs map[string]struct{}
	completedCallIDs map[string]struct{}
}

// NewToolCallGuard mirrors new ToolCallGuard().
func NewToolCallGuard() *ToolCallGuard {
	return &ToolCallGuard{
		protectedCallIDs: map[string]struct{}{},
		completedCallIDs: map[string]struct{}{},
	}
}

// Protect mirrors protect().
func (g *ToolCallGuard) Protect(callID string) {
	if g == nil {
		return
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.protectedCallIDs[callID] = struct{}{}
}

// IsProtected mirrors isProtected().
func (g *ToolCallGuard) IsProtected(callID string) bool {
	if g == nil {
		return false
	}

	g.mu.RLock()
	defer g.mu.RUnlock()
	_, ok := g.protectedCallIDs[callID]
	return ok
}

// Complete mirrors complete().
func (g *ToolCallGuard) Complete(callID string) {
	if g == nil {
		return
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.protectedCallIDs, callID)
	g.completedCallIDs[callID] = struct{}{}
}

// IsCompleted mirrors isCompleted().
func (g *ToolCallGuard) IsCompleted(callID string) bool {
	if g == nil {
		return false
	}

	g.mu.RLock()
	defer g.mu.RUnlock()
	_, ok := g.completedCallIDs[callID]
	return ok
}

// Unprotect mirrors unprotect().
func (g *ToolCallGuard) Unprotect(callID string) {
	if g == nil {
		return
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.protectedCallIDs, callID)
}

// Clear mirrors clear().
func (g *ToolCallGuard) Clear() {
	if g == nil {
		return
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.protectedCallIDs = map[string]struct{}{}
	g.completedCallIDs = map[string]struct{}{}
}

// GetProtectedCallIDs mirrors getProtectedCallIds().
func (g *ToolCallGuard) GetProtectedCallIDs() []string {
	if g == nil {
		return []string{}
	}

	g.mu.RLock()
	defer g.mu.RUnlock()

	result := make([]string, 0, len(g.protectedCallIDs))
	for callID := range g.protectedCallIDs {
		result = append(result, callID)
	}
	return result
}

// GetProtectedCallIds preserves the original TypeScript acronym casing.
func (g *ToolCallGuard) GetProtectedCallIds() []string {
	return g.GetProtectedCallIDs()
}

// Global Tool Call Guard Instance / 全局工具调用保护器实例
var GlobalToolCallGuard = NewToolCallGuard()

// globalToolCallGuard preserves the original TypeScript symbol spelling for the
// in-package migration path.
var globalToolCallGuard = GlobalToolCallGuard

func resolveStreamResilienceConfig(config *StreamResilienceConfig) StreamResilienceConfig {
	resolved := DEFAULT_STREAM_RESILIENCE_CONFIG
	if config == nil {
		return resolved
	}

	if config.MaxRetries != 0 {
		resolved.MaxRetries = config.MaxRetries
	}
	if config.InitialRetryDelayMs != 0 {
		resolved.InitialRetryDelayMs = config.InitialRetryDelayMs
	}
	if config.MaxRetryDelayMs != 0 {
		resolved.MaxRetryDelayMs = config.MaxRetryDelayMs
	}
	if config.HeartbeatTimeoutMs != 0 {
		resolved.HeartbeatTimeoutMs = config.HeartbeatTimeoutMs
	}
	if config.RequestTimeoutMs != 0 {
		resolved.RequestTimeoutMs = config.RequestTimeoutMs
	}
	if config.EnableAutoReconnect != DEFAULT_STREAM_RESILIENCE_CONFIG.EnableAutoReconnect {
		resolved.EnableAutoReconnect = config.EnableAutoReconnect
	}

	return resolved
}

func isStreamResilienceSignalAborted(signal AbortSignal) bool {
	if signal == nil {
		return false
	}

	abortedSignal, ok := any(signal).(interface {
		Aborted() bool
	})
	return ok && abortedSignal.Aborted()
}

func streamResilienceStringPtr(value string) *string {
	return &value
}

func streamResilienceCopyStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	copied := *value
	return &copied
}

func streamResilienceInt64Ptr(value int64) *int64 {
	return &value
}
