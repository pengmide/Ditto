/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package openclaw

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	openClawGatewayDefaultURL          = "ws://127.0.0.1:18789"
	openClawGatewayMaxPayloadBytes     = 25 * 1024 * 1024
	openClawGatewayInitialBackoff      = 1 * time.Second
	openClawGatewayMaxBackoff          = 30 * time.Second
	openClawGatewayConnectDelay        = 750 * time.Millisecond
	openClawGatewayDefaultTickInterval = 30 * time.Second
	openClawGatewayMaxReconnects       = 10
	openClawGatewayWebSocketOpen       = 1
)

var (
	openClawGatewayCloseCodeHints = map[int]string{
		1000: "normal closure",
		1006: "abnormal closure (no close frame)",
		1008: "policy violation",
		1012: "service restart",
	}
	openClawGatewayPairingRequiredPattern = regexp.MustCompile(`(?i)pairing.required`)
)

type OpenClawGatewayClientOptions struct {
	URL                 *string
	Token               *string
	Password            *string
	InstanceID          *string
	ClientName          *string
	ClientDisplayName   *string
	ClientVersion       *string
	Platform            *string
	Mode                *GatewayClientMode
	Role                *string
	Scopes              []string
	MinProtocol         *int
	MaxProtocol         *int
	RejectUnauthorized  *bool
	DeviceIdentity      *DeviceIdentity
	DeviceToken         *string
	OnDeviceTokenIssued func(string)
	OnEvent             func(EventFrame)
	OnHelloOk           func(HelloOk)
	OnConnectError      func(error)
	OnClose             func(code int, reason string)
}

type openClawGatewayResolvedClientOptions struct {
	URL                 string
	Token               *string
	Password            *string
	InstanceID          *string
	ClientName          string
	ClientDisplayName   *string
	ClientVersion       string
	Platform            string
	Mode                GatewayClientMode
	Role                string
	Scopes              []string
	MinProtocol         int
	MaxProtocol         int
	RejectUnauthorized  bool
	DeviceIdentity      *DeviceIdentity
	DeviceToken         *string
	OnDeviceTokenIssued func(string)
	OnEvent             func(EventFrame)
	OnHelloOk           func(HelloOk)
	OnConnectError      func(error)
	OnClose             func(code int, reason string)
}

type PendingRequest struct {
	ch          chan openClawGatewayPendingResult
	expectFinal bool
}

type openClawGatewayPendingResult struct {
	payload json.RawMessage
	err     error
}

type openClawGatewayRequestOptions struct {
	expectFinal bool
}

type openClawGatewayResponseError struct {
	Code    string
	Message string
	Details json.RawMessage
}

func (e *openClawGatewayResponseError) Error() string {
	if e == nil || e.Message == "" {
		return "Unknown error"
	}

	return e.Message
}

type openClawGatewayWebSocketOptions struct {
	MaxPayload         int64
	RejectUnauthorized bool
}

type openClawGatewayWebSocket interface {
	OnOpen(func())
	OnMessage(func(any))
	OnClose(func(code int, reason any))
	OnError(func(error))
	SendText(string) error
	Close(code int, reason string) error
	ReadyState() int
}

// TODO(refactor-go): Wire the concrete WebSocket implementation for OpenClaw.
var openClawGatewayNewWebSocket func(
	url string,
	options openClawGatewayWebSocketOptions,
) (openClawGatewayWebSocket, error)

type OpenClawGatewayConnection struct {
	mu sync.Mutex

	ws   openClawGatewayWebSocket
	opts openClawGatewayResolvedClientOptions

	pending map[string]*PendingRequest

	backoffMs         time.Duration
	reconnectAttempts int
	maxReconnects     int
	reconnectTimer    *time.Timer

	closed bool

	lastSeq      *int
	connectNonce *string
	connectSent  bool
	connectTimer *time.Timer

	lastTick       *time.Time
	tickIntervalMs time.Duration
	tickStop       chan struct{}

	isConnected bool
	helloOk     *HelloOk
	sessionKey  *string

	deviceIdentity DeviceIdentity
}

func init() {
	openClawGatewayConnectionFactory = func(
		config openClawGatewayConnectionFactoryConfig,
	) (openClawGatewayConnectionRuntime, error) {
		return NewOpenClawGatewayConnection(OpenClawGatewayClientOptions{
			URL:            stringPtr(config.URL),
			Token:          config.Token,
			Password:       config.Password,
			OnEvent:        config.OnEvent,
			OnHelloOk:      config.OnHelloOk,
			OnConnectError: config.OnConnectError,
			OnClose:        config.OnClose,
		})
	}
}

func NewOpenClawGatewayConnection(
	opts OpenClawGatewayClientOptions,
) (*OpenClawGatewayConnection, error) {
	deviceIdentity := opts.DeviceIdentity
	if deviceIdentity == nil {
		loadedIdentity, err := LoadOrCreateDeviceIdentity()
		if err != nil {
			return nil, err
		}

		deviceIdentity = &loadedIdentity
	}

	connection := &OpenClawGatewayConnection{
		opts:           resolveOpenClawGatewayClientOptions(opts),
		pending:        make(map[string]*PendingRequest),
		backoffMs:      openClawGatewayInitialBackoff,
		maxReconnects:  openClawGatewayMaxReconnects,
		tickIntervalMs: openClawGatewayDefaultTickInterval,
		deviceIdentity: *deviceIdentity,
	}

	return connection, nil
}

func resolveOpenClawGatewayClientOptions(
	opts OpenClawGatewayClientOptions,
) openClawGatewayResolvedClientOptions {
	clientName := string(GATEWAY_CLIENT_IDS.GATEWAY_CLIENT)
	if value := stringValue(opts.ClientName); value != "" {
		clientName = value
	}

	clientVersion := "1.0.0"
	if value := stringValue(opts.ClientVersion); value != "" {
		clientVersion = value
	}

	platform := openClawGatewayPlatform()
	if value := stringValue(opts.Platform); value != "" {
		platform = value
	}

	mode := GATEWAY_CLIENT_MODES.BACKEND
	if opts.Mode != nil {
		mode = *opts.Mode
	}

	role := "operator"
	if value := stringValue(opts.Role); value != "" {
		role = value
	}

	scopes := cloneStringSlice(opts.Scopes)
	if scopes == nil {
		scopes = []string{"operator.admin"}
	}

	minProtocol := OPENCLAW_PROTOCOL_VERSION
	if opts.MinProtocol != nil {
		minProtocol = *opts.MinProtocol
	}

	maxProtocol := OPENCLAW_PROTOCOL_VERSION
	if opts.MaxProtocol != nil {
		maxProtocol = *opts.MaxProtocol
	}

	rejectUnauthorized := true
	if opts.RejectUnauthorized != nil {
		rejectUnauthorized = *opts.RejectUnauthorized
	}

	url := openClawGatewayDefaultURL
	if value := stringValue(opts.URL); value != "" {
		url = value
	}

	return openClawGatewayResolvedClientOptions{
		URL:                 url,
		Token:               nonEmptyStringPtr(opts.Token),
		Password:            nonEmptyStringPtr(opts.Password),
		InstanceID:          cloneStringPtr(opts.InstanceID),
		ClientName:          clientName,
		ClientDisplayName:   cloneStringPtr(opts.ClientDisplayName),
		ClientVersion:       clientVersion,
		Platform:            platform,
		Mode:                mode,
		Role:                role,
		Scopes:              scopes,
		MinProtocol:         minProtocol,
		MaxProtocol:         maxProtocol,
		RejectUnauthorized:  rejectUnauthorized,
		DeviceIdentity:      opts.DeviceIdentity,
		DeviceToken:         nonEmptyStringPtr(opts.DeviceToken),
		OnDeviceTokenIssued: opts.OnDeviceTokenIssued,
		OnEvent:             opts.OnEvent,
		OnHelloOk:           opts.OnHelloOk,
		OnConnectError:      opts.OnConnectError,
		OnClose:             opts.OnClose,
	}
}

// Start begins connecting to the Gateway.
func (connection *OpenClawGatewayConnection) Start() {
	if connection == nil {
		return
	}

	connection.mu.Lock()
	if connection.closed {
		connection.mu.Unlock()
		return
	}

	url := NormalizeWsURL(connection.opts.URL)
	rejectUnauthorized := connection.opts.RejectUnauthorized
	connection.mu.Unlock()

	if openClawGatewayNewWebSocket == nil {
		err := openClawGatewayTODO("wire WebSocket runtime implementation")
		connection.emitConnectError(err)
		return
	}

	ws, err := openClawGatewayNewWebSocket(url, openClawGatewayWebSocketOptions{
		MaxPayload:         openClawGatewayMaxPayloadBytes,
		RejectUnauthorized: rejectUnauthorized,
	})
	if err != nil {
		connection.emitConnectError(err)
		return
	}

	connection.mu.Lock()
	if connection.closed {
		connection.mu.Unlock()
		_ = ws.Close(1000, "client stopped")
		return
	}

	connection.ws = ws
	connection.mu.Unlock()

	ws.OnOpen(func() {
		connection.queueConnect()
	})

	ws.OnMessage(func(data any) {
		connection.handleMessage(connection.rawDataToString(data))
	})

	ws.OnClose(func(code int, reason any) {
		reasonText := connection.rawDataToString(reason)

		connection.mu.Lock()
		connection.ws = nil
		connection.isConnected = false
		connection.mu.Unlock()

		connection.flushPendingErrors(fmt.Errorf("Gateway closed (%d): %s", code, reasonText))
		connection.scheduleReconnect()

		if connection.opts.OnClose != nil {
			connection.opts.OnClose(code, reasonText)
		}
	})

	ws.OnError(func(err error) {
		log.Printf("[OpenClawGateway] WebSocket error: %v", err)

		connection.mu.Lock()
		connectSent := connection.connectSent
		connection.mu.Unlock()

		if !connectSent {
			connection.emitConnectError(err)
		}
	})
}

// Stop closes the Gateway connection and clears local state.
func (connection *OpenClawGatewayConnection) Stop() {
	if connection == nil {
		return
	}

	connection.mu.Lock()
	connection.closed = true
	connection.stopTimersLocked()
	previousWS := connection.ws
	connection.ws = nil
	connection.isConnected = false
	connection.sessionKey = nil
	connection.mu.Unlock()

	if previousWS != nil {
		_ = previousWS.Close(1000, "client stopped")
	}

	connection.flushPendingErrors(fmt.Errorf("Gateway client stopped"))
}

func (connection *OpenClawGatewayConnection) request(
	method string,
	params any,
	opts *openClawGatewayRequestOptions,
) (json.RawMessage, error) {
	if connection == nil {
		return nil, fmt.Errorf("Gateway not connected")
	}

	connection.mu.Lock()
	ws := connection.ws
	if ws == nil || ws.ReadyState() != openClawGatewayWebSocketOpen {
		connection.mu.Unlock()
		return nil, fmt.Errorf("Gateway not connected")
	}

	id := openClawGatewayRandomUUID()
	expectFinal := opts != nil && opts.expectFinal
	pending := &PendingRequest{
		ch:          make(chan openClawGatewayPendingResult, 1),
		expectFinal: expectFinal,
	}
	connection.pending[id] = pending
	connection.mu.Unlock()

	var paramsRaw json.RawMessage
	if params != nil {
		encodedParams, err := json.Marshal(params)
		if err != nil {
			connection.deletePending(id)
			return nil, err
		}
		paramsRaw = encodedParams
	}

	frame := RequestFrame{
		Type:   "req",
		ID:     id,
		Method: method,
		Params: paramsRaw,
	}

	encodedFrame, err := json.Marshal(frame)
	if err != nil {
		connection.deletePending(id)
		return nil, err
	}

	if err := ws.SendText(string(encodedFrame)); err != nil {
		connection.deletePending(id)
		return nil, err
	}

	result := <-pending.ch
	return result.payload, result.err
}

func openClawGatewayRequestValue[T any](
	connection *OpenClawGatewayConnection,
	method string,
	params any,
	opts *openClawGatewayRequestOptions,
) (T, error) {
	var zero T

	payload, err := connection.request(method, params, opts)
	if err != nil {
		return zero, err
	}

	if len(strings.TrimSpace(string(payload))) == 0 || strings.TrimSpace(string(payload)) == "null" {
		return zero, nil
	}

	var value T
	if err := json.Unmarshal(payload, &value); err != nil {
		return zero, err
	}

	return value, nil
}

// ChatSend sends a chat message.
func (connection *OpenClawGatewayConnection) ChatSend(params ChatSendParams) error {
	if params.IdempotencyKey == "" {
		params.IdempotencyKey = openClawGatewayRandomUUID()
	}

	_, err := connection.request("chat.send", params, nil)
	return err
}

func (connection *OpenClawGatewayConnection) chatAbort(params ChatAbortParams) (any, error) {
	return openClawGatewayRequestValue[any](connection, "chat.abort", params, nil)
}

// ChatHistory fetches chat history.
func (connection *OpenClawGatewayConnection) ChatHistory(sessionKey string, limit int) (any, error) {
	requestParams := ChatHistoryParams{
		SessionKey: sessionKey,
	}
	if limit > 0 {
		requestParams.Limit = &limit
	}

	return openClawGatewayRequestValue[any](connection, "chat.history", requestParams, nil)
}

// SessionsResolve resolves or creates a session and stores the canonical key.
func (connection *OpenClawGatewayConnection) SessionsResolve(
	params SessionsResolveParams,
) (any, error) {
	result, err := openClawGatewayRequestValue[map[string]any](connection, "sessions.resolve", params, nil)
	if err != nil {
		return nil, err
	}

	if key, ok := result["key"].(string); ok && key != "" {
		connection.SetSessionKey(key)
	}

	return result, nil
}

// SessionsReset resets or creates a session and stores the canonical key.
func (connection *OpenClawGatewayConnection) SessionsReset(
	params SessionsResetParams,
) (any, error) {
	result, err := openClawGatewayRequestValue[map[string]any](connection, "sessions.reset", params, nil)
	if err != nil {
		return nil, err
	}

	if key, ok := result["key"].(string); ok && key != "" {
		connection.SetSessionKey(key)
	}

	return result, nil
}

func (connection *OpenClawGatewayConnection) sessionsList(params *SessionsListParams) (any, error) {
	return openClawGatewayRequestValue[any](connection, "sessions.list", params, nil)
}

func (connection *OpenClawGatewayConnection) sendConnect() {
	if connection == nil {
		return
	}

	connection.mu.Lock()
	if connection.connectSent {
		connection.mu.Unlock()
		return
	}

	connection.connectSent = true
	if connection.connectTimer != nil {
		connection.connectTimer.Stop()
		connection.connectTimer = nil
	}

	nonce := cloneStringPtr(connection.connectNonce)
	role := connection.opts.Role
	scopes := cloneStringSlice(connection.opts.Scopes)
	signedAtMs := time.Now().UnixMilli()
	isExternalIdentity := connection.opts.DeviceIdentity != nil
	connection.mu.Unlock()

	storedToken := connection.resolveStoredToken(isExternalIdentity, role)
	authToken := firstNonEmptyStringPtr(storedToken, connection.opts.Token)
	canFallbackToShared := nonEmptyString(storedToken) && nonEmptyString(connection.opts.Token)

	var auth *ConnectAuth
	if authToken != nil || nonEmptyString(connection.opts.Password) {
		auth = &ConnectAuth{
			Token:    cloneStringPtr(authToken),
			Password: cloneStringPtr(connection.opts.Password),
		}
	}

	payload := BuildDeviceAuthPayload(DeviceAuthPayloadParams{
		DeviceID:   connection.deviceIdentity.DeviceID,
		ClientID:   connection.opts.ClientName,
		ClientMode: string(connection.opts.Mode),
		Role:       role,
		Scopes:     scopes,
		SignedAtMs: signedAtMs,
		Token:      cloneStringPtr(authToken),
		Nonce:      cloneStringPtr(nonce),
	})

	signature, err := SignDevicePayload(connection.deviceIdentity.PrivateKeyPEM, payload)
	if err != nil {
		connection.handleConnectFailure(err, canFallbackToShared, isExternalIdentity, role)
		return
	}

	publicKey, err := PublicKeyRawBase64URLFromPEM(connection.deviceIdentity.PublicKeyPEM)
	if err != nil {
		connection.handleConnectFailure(err, canFallbackToShared, isExternalIdentity, role)
		return
	}

	clientDisplayName := cloneStringPtr(connection.opts.ClientDisplayName)
	if clientDisplayName == nil {
		clientDisplayName = stringPtr("AionUI")
	}

	params := ConnectParams{
		MinProtocol: connection.opts.MinProtocol,
		MaxProtocol: connection.opts.MaxProtocol,
		Client: ConnectClient{
			ID:          connection.opts.ClientName,
			DisplayName: clientDisplayName,
			Version:     connection.opts.ClientVersion,
			Platform:    connection.opts.Platform,
			Mode:        string(connection.opts.Mode),
			InstanceID:  cloneStringPtr(connection.opts.InstanceID),
		},
		Caps:   []string{"tool-events"},
		Role:   stringPtr(role),
		Scopes: scopes,
		Auth:   auth,
		Device: &ConnectDevice{
			ID:        connection.deviceIdentity.DeviceID,
			PublicKey: publicKey,
			Signature: signature,
			SignedAt:  signedAtMs,
			Nonce:     cloneStringPtr(nonce),
		},
	}

	go func() {
		helloOk, err := openClawGatewayRequestValue[HelloOk](connection, "connect", params, nil)
		if err != nil {
			connection.handleConnectFailure(err, canFallbackToShared, isExternalIdentity, role)
			return
		}

		connection.handleConnectSuccess(helloOk, role)
	}()
}

func (connection *OpenClawGatewayConnection) handleConnectSuccess(helloOk HelloOk, role string) {
	authInfo := helloOk.Auth
	if authInfo != nil && authInfo.DeviceToken != "" {
		if connection.opts.OnDeviceTokenIssued != nil {
			connection.opts.OnDeviceTokenIssued(authInfo.DeviceToken)
		} else {
			authRole := role
			if strings.TrimSpace(authInfo.Role) != "" {
				authRole = authInfo.Role
			}
			StoreDeviceAuthToken(
				connection.deviceIdentity.DeviceID,
				authRole,
				authInfo.DeviceToken,
				authInfo.Scopes,
			)
		}
	}

	now := time.Now()

	connection.mu.Lock()
	connection.isConnected = true
	connection.helloOk = &helloOk
	connection.backoffMs = openClawGatewayInitialBackoff
	connection.reconnectAttempts = 0
	if helloOk.Policy.TickIntervalMs > 0 {
		connection.tickIntervalMs = time.Duration(helloOk.Policy.TickIntervalMs) * time.Millisecond
	} else {
		connection.tickIntervalMs = openClawGatewayDefaultTickInterval
	}
	connection.lastTick = &now
	connection.mu.Unlock()

	connection.startTickWatch()

	if connection.opts.OnHelloOk != nil {
		connection.opts.OnHelloOk(helloOk)
	}
}

func (connection *OpenClawGatewayConnection) handleConnectFailure(
	err error,
	canFallbackToShared bool,
	isExternalIdentity bool,
	role string,
) {
	if openClawGatewayIsPairingRequired(err) {
		log.Printf("[OpenClawGateway] Pairing required, awaiting approval")
	} else {
		log.Printf("[OpenClawGateway] Connect failed: %v", err)
	}

	if canFallbackToShared && !isExternalIdentity {
		ClearDeviceAuthToken(connection.deviceIdentity.DeviceID, role)
	}

	connection.emitConnectError(err)

	connection.mu.Lock()
	ws := connection.ws
	connection.mu.Unlock()

	if ws != nil {
		_ = ws.Close(1008, "connect failed")
	}
}

func (connection *OpenClawGatewayConnection) handleMessage(raw string) {
	type envelope struct {
		Type string `json:"type"`
	}

	var message envelope
	if err := json.Unmarshal([]byte(raw), &message); err != nil {
		log.Printf("[OpenClawGateway] Parse error: %v", err)
		return
	}

	switch message.Type {
	case "event":
		var evt EventFrame
		if err := json.Unmarshal([]byte(raw), &evt); err != nil {
			log.Printf("[OpenClawGateway] Parse error: %v", err)
			return
		}

		if evt.Event == "connect.challenge" {
			var payload struct {
				Nonce *string `json:"nonce,omitempty"`
			}
			_ = json.Unmarshal(evt.Payload, &payload)
			if payload.Nonce != nil && strings.TrimSpace(*payload.Nonce) != "" {
				connection.mu.Lock()
				connection.connectNonce = cloneStringPtr(payload.Nonce)
				connection.mu.Unlock()
				connection.sendConnect()
			}
			return
		}

		if evt.Seq != nil {
			connection.mu.Lock()
			if connection.lastSeq != nil && *evt.Seq > *connection.lastSeq+1 {
				log.Printf(
					"[OpenClawGateway] Event gap: expected %d, got %d",
					*connection.lastSeq+1,
					*evt.Seq,
				)
			}
			seq := *evt.Seq
			connection.lastSeq = &seq
			connection.mu.Unlock()
		}

		if evt.Event == "tick" {
			now := time.Now()
			connection.mu.Lock()
			connection.lastTick = &now
			connection.mu.Unlock()
		}

		if connection.opts.OnEvent != nil {
			connection.opts.OnEvent(evt)
		}
	case "res":
		var res ResponseFrame
		if err := json.Unmarshal([]byte(raw), &res); err != nil {
			log.Printf("[OpenClawGateway] Parse error: %v", err)
			return
		}

		connection.mu.Lock()
		pending := connection.pending[res.ID]
		if pending == nil {
			connection.mu.Unlock()
			return
		}

		if pending.expectFinal && openClawGatewayIsAcceptedAck(res.Payload) {
			connection.mu.Unlock()
			return
		}

		delete(connection.pending, res.ID)
		connection.mu.Unlock()

		if res.OK {
			openClawGatewayDeliverPending(pending, openClawGatewayPendingResult{
				payload: res.Payload,
			})
			return
		}

		openClawGatewayDeliverPending(pending, openClawGatewayPendingResult{
			err: &openClawGatewayResponseError{
				Code:    openClawGatewayErrorCode(res.Error),
				Message: openClawGatewayErrorMessage(res.Error),
				Details: openClawGatewayErrorDetails(res.Error),
			},
		})
	default:
		log.Printf("[OpenClawGateway] Unhandled message type: %s %s", message.Type, raw)
	}
}

func (connection *OpenClawGatewayConnection) queueConnect() {
	if connection == nil {
		return
	}

	connection.mu.Lock()
	connection.connectNonce = nil
	connection.connectSent = false
	if connection.connectTimer != nil {
		connection.connectTimer.Stop()
	}
	connection.connectTimer = time.AfterFunc(openClawGatewayConnectDelay, func() {
		connection.sendConnect()
	})
	connection.mu.Unlock()
}

func (connection *OpenClawGatewayConnection) scheduleReconnect() {
	if connection == nil {
		return
	}

	connection.mu.Lock()
	if connection.closed {
		connection.mu.Unlock()
		return
	}

	connection.reconnectAttempts++
	if connection.reconnectAttempts > connection.maxReconnects {
		maxReconnects := connection.maxReconnects
		connection.mu.Unlock()

		err := fmt.Errorf("Max reconnect attempts (%d) reached", maxReconnects)
		log.Printf("[OpenClawGateway] %v, giving up", err)
		connection.emitConnectError(err)
		return
	}

	connection.stopTickWatchLocked()
	delay := connection.backoffMs
	connection.backoffMs *= 2
	if connection.backoffMs > openClawGatewayMaxBackoff {
		connection.backoffMs = openClawGatewayMaxBackoff
	}

	if connection.reconnectTimer != nil {
		connection.reconnectTimer.Stop()
	}

	connection.reconnectTimer = time.AfterFunc(delay, func() {
		connection.mu.Lock()
		connection.reconnectTimer = nil
		connection.lastSeq = nil
		connection.mu.Unlock()
		connection.Start()
	})
	connection.mu.Unlock()
}

func (connection *OpenClawGatewayConnection) flushPendingErrors(err error) {
	if connection == nil {
		return
	}

	connection.mu.Lock()
	pending := connection.pending
	connection.pending = make(map[string]*PendingRequest)
	connection.mu.Unlock()

	for _, request := range pending {
		openClawGatewayDeliverPending(request, openClawGatewayPendingResult{err: err})
	}
}

func (connection *OpenClawGatewayConnection) startTickWatch() {
	if connection == nil {
		return
	}

	connection.mu.Lock()
	connection.stopTickWatchLocked()

	interval := connection.tickIntervalMs
	if interval < time.Second {
		interval = time.Second
	}

	stop := make(chan struct{})
	connection.tickStop = stop
	connection.mu.Unlock()

	go func(interval time.Duration, stop <-chan struct{}) {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				connection.mu.Lock()
				closed := connection.closed
				lastTick := connection.lastTick
				tickIntervalMs := connection.tickIntervalMs
				ws := connection.ws
				connection.mu.Unlock()

				if closed || lastTick == nil {
					continue
				}

				if time.Since(*lastTick) > tickIntervalMs*2 && ws != nil {
					log.Printf("[OpenClawGateway] Tick timeout, closing connection")
					_ = ws.Close(4000, "tick timeout")
				}
			case <-stop:
				return
			}
		}
	}(interval, stop)
}

func (connection *OpenClawGatewayConnection) rawDataToString(data any) string {
	switch value := data.(type) {
	case string:
		return value
	case []byte:
		return string(value)
	case [][]byte:
		var builder strings.Builder
		for _, entry := range value {
			builder.Write(entry)
		}
		return builder.String()
	default:
		return fmt.Sprint(data)
	}
}

// IsConnected reports whether the Gateway handshake completed.
func (connection *OpenClawGatewayConnection) IsConnected() bool {
	if connection == nil {
		return false
	}

	connection.mu.Lock()
	defer connection.mu.Unlock()
	return connection.isConnected
}

// HelloOk returns the last hello-ok payload.
func (connection *OpenClawGatewayConnection) HelloOk() *HelloOk {
	if connection == nil {
		return nil
	}

	connection.mu.Lock()
	defer connection.mu.Unlock()

	if connection.helloOk == nil {
		return nil
	}

	value := *connection.helloOk
	return &value
}

// SessionKey returns the current canonical session key.
func (connection *OpenClawGatewayConnection) SessionKey() *string {
	if connection == nil {
		return nil
	}

	connection.mu.Lock()
	defer connection.mu.Unlock()
	return cloneStringPtr(connection.sessionKey)
}

// SetSessionKey updates the current canonical session key.
func (connection *OpenClawGatewayConnection) SetSessionKey(key string) {
	if connection == nil {
		return
	}

	connection.mu.Lock()
	defer connection.mu.Unlock()
	connection.sessionKey = stringPtr(key)
}

// NormalizeWsURL prepends ws:// when the URL has no WebSocket protocol.
func NormalizeWsURL(raw string) string {
	if matched, _ := regexp.MatchString(`(?i)^wss?://`, raw); matched {
		return raw
	}

	return "ws://" + raw
}

// DescribeGatewayCloseCode returns the known close code hint if available.
func DescribeGatewayCloseCode(code int) *string {
	if hint, ok := openClawGatewayCloseCodeHints[code]; ok {
		return &hint
	}

	return nil
}

func (connection *OpenClawGatewayConnection) resolveStoredToken(
	isExternalIdentity bool,
	role string,
) *string {
	if isExternalIdentity {
		return cloneStringPtr(connection.opts.DeviceToken)
	}

	entry := LoadDeviceAuthToken(connection.deviceIdentity.DeviceID, role)
	if entry == nil || strings.TrimSpace(entry.Token) == "" {
		return nil
	}

	return stringPtr(entry.Token)
}

func (connection *OpenClawGatewayConnection) emitConnectError(err error) {
	if connection != nil && connection.opts.OnConnectError != nil {
		connection.opts.OnConnectError(err)
	}
}

func (connection *OpenClawGatewayConnection) deletePending(id string) {
	if connection == nil {
		return
	}

	connection.mu.Lock()
	delete(connection.pending, id)
	connection.mu.Unlock()
}

func (connection *OpenClawGatewayConnection) stopTimersLocked() {
	if connection.connectTimer != nil {
		connection.connectTimer.Stop()
		connection.connectTimer = nil
	}
	if connection.reconnectTimer != nil {
		connection.reconnectTimer.Stop()
		connection.reconnectTimer = nil
	}
	connection.stopTickWatchLocked()
}

func (connection *OpenClawGatewayConnection) stopTickWatchLocked() {
	if connection.tickStop != nil {
		close(connection.tickStop)
		connection.tickStop = nil
	}
}

func openClawGatewayDeliverPending(
	pending *PendingRequest,
	result openClawGatewayPendingResult,
) {
	if pending == nil {
		return
	}

	select {
	case pending.ch <- result:
	default:
	}
}

func openClawGatewayIsAcceptedAck(payload json.RawMessage) bool {
	var statusPayload struct {
		Status *string `json:"status,omitempty"`
	}

	if err := json.Unmarshal(payload, &statusPayload); err != nil {
		return false
	}

	return statusPayload.Status != nil && *statusPayload.Status == "accepted"
}

func openClawGatewayErrorCode(errShape *ErrorShape) string {
	if errShape == nil {
		return ""
	}

	return errShape.Code
}

func openClawGatewayErrorMessage(errShape *ErrorShape) string {
	if errShape == nil || strings.TrimSpace(errShape.Message) == "" {
		return "Unknown error"
	}

	return errShape.Message
}

func openClawGatewayErrorDetails(errShape *ErrorShape) json.RawMessage {
	if errShape == nil || errShape.Details == nil {
		return nil
	}

	copied := make(json.RawMessage, len(errShape.Details))
	copy(copied, errShape.Details)
	return copied
}

func openClawGatewayIsPairingRequired(err error) bool {
	if responseError, ok := err.(*openClawGatewayResponseError); ok {
		if responseError.Code == "PAIRING_REQUIRED" {
			return true
		}

		var details struct {
			Code *string `json:"code,omitempty"`
		}
		if json.Unmarshal(responseError.Details, &details) == nil &&
			details.Code != nil &&
			*details.Code == "PAIRING_REQUIRED" {
			return true
		}
	}

	return err != nil && openClawGatewayPairingRequiredPattern.MatchString(err.Error())
}

func openClawGatewayPlatform() string {
	switch runtime.GOOS {
	case "windows":
		return "win32"
	default:
		return runtime.GOOS
	}
}

func openClawGatewayRandomUUID() string {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}

	buffer[6] = (buffer[6] & 0x0f) | 0x40
	buffer[8] = (buffer[8] & 0x3f) | 0x80

	return fmt.Sprintf(
		"%s-%s-%s-%s-%s",
		hex.EncodeToString(buffer[0:4]),
		hex.EncodeToString(buffer[4:6]),
		hex.EncodeToString(buffer[6:8]),
		hex.EncodeToString(buffer[8:10]),
		hex.EncodeToString(buffer[10:16]),
	)
}

func cloneStringSlice(value []string) []string {
	if value == nil {
		return nil
	}

	cloned := make([]string, len(value))
	copy(cloned, value)
	return cloned
}

func cloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func nonEmptyStringPtr(value *string) *string {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}

	cloned := *value
	return &cloned
}

func nonEmptyString(value *string) bool {
	return value != nil && strings.TrimSpace(*value) != ""
}

func firstNonEmptyStringPtr(values ...*string) *string {
	for _, value := range values {
		if nonEmptyString(value) {
			return cloneStringPtr(value)
		}
	}

	return nil
}

func openClawGatewayTODO(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
