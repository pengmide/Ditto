/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package openclaw

import "encoding/json"

// OpenClaw Gateway Protocol Types
//
// Based on OpenClaw Gateway WebSocket protocol v3.
// Reference: https://github.com/openclaw/openclaw/tree/main/src/gateway/protocol

// ========== Protocol Version ==========

const OPENCLAW_PROTOCOL_VERSION = 3

// ========== Base Frame Types ==========

type RequestFrame struct {
	Type   string          `json:"type"`
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type ResponseFrame struct {
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	OK      bool            `json:"ok"`
	Payload json.RawMessage `json:"payload,omitempty"`
	Error   *ErrorShape     `json:"error,omitempty"`
}

type EventFrame struct {
	Type         string          `json:"type"`
	Event        string          `json:"event"`
	Payload      json.RawMessage `json:"payload,omitempty"`
	Seq          *int            `json:"seq,omitempty"`
	StateVersion *StateVersion   `json:"stateVersion,omitempty"`
}

// ========== Error Types ==========

type ErrorShape struct {
	Code         string          `json:"code"`
	Message      string          `json:"message"`
	Details      json.RawMessage `json:"details,omitempty"`
	Retryable    *bool           `json:"retryable,omitempty"`
	RetryAfterMs *int64          `json:"retryAfterMs,omitempty"`
}

// ========== State Types ==========

type StateVersion struct {
	Snapshot int `json:"snapshot"`
	Presence int `json:"presence"`
}

// ========== Connect Flow Types ==========

type ConnectClient struct {
	ID          string  `json:"id"`
	DisplayName *string `json:"displayName,omitempty"`
	Version     string  `json:"version"`
	Platform    string  `json:"platform"`
	Mode        string  `json:"mode"`
	InstanceID  *string `json:"instanceId,omitempty"`
}

type ConnectDevice struct {
	ID        string  `json:"id"`
	PublicKey string  `json:"publicKey"`
	Signature string  `json:"signature"`
	SignedAt  int64   `json:"signedAt"`
	Nonce     *string `json:"nonce,omitempty"`
}

type ConnectAuth struct {
	Token    *string `json:"token,omitempty"`
	Password *string `json:"password,omitempty"`
}

type ConnectParams struct {
	MinProtocol int             `json:"minProtocol"`
	MaxProtocol int             `json:"maxProtocol"`
	Client      ConnectClient   `json:"client"`
	Caps        []string        `json:"caps,omitempty"`
	Commands    []string        `json:"commands,omitempty"`
	Permissions map[string]bool `json:"permissions,omitempty"`
	PathEnv     *string         `json:"pathEnv,omitempty"`
	Role        *string         `json:"role,omitempty"`
	Scopes      []string        `json:"scopes,omitempty"`
	Device      *ConnectDevice  `json:"device,omitempty"`
	Auth        *ConnectAuth    `json:"auth,omitempty"`
}

type HelloServer struct {
	Version string  `json:"version"`
	Commit  *string `json:"commit,omitempty"`
	Host    *string `json:"host,omitempty"`
	ConnID  string  `json:"connId"`
}

type HelloFeatures struct {
	Methods []string `json:"methods"`
	Events  []string `json:"events"`
}

type HelloAuth struct {
	DeviceToken string   `json:"deviceToken"`
	Role        string   `json:"role"`
	Scopes      []string `json:"scopes"`
	IssuedAtMs  *int64   `json:"issuedAtMs,omitempty"`
}

type HelloPolicy struct {
	MaxPayload       int `json:"maxPayload"`
	MaxBufferedBytes int `json:"maxBufferedBytes"`
	TickIntervalMs   int `json:"tickIntervalMs"`
}

type HelloOk struct {
	Type          string        `json:"type"`
	Protocol      int           `json:"protocol"`
	Server        HelloServer   `json:"server"`
	Features      HelloFeatures `json:"features"`
	Snapshot      Snapshot      `json:"snapshot"`
	CanvasHostURL *string       `json:"canvasHostUrl,omitempty"`
	Auth          *HelloAuth    `json:"auth,omitempty"`
	Policy        HelloPolicy   `json:"policy"`
}

type Snapshot struct {
	Presence     []PresenceEntry `json:"presence"`
	StateVersion StateVersion    `json:"stateVersion"`
}

type PresenceEntry struct {
	ConnID      string   `json:"connId"`
	ClientID    string   `json:"clientId"`
	DisplayName *string  `json:"displayName,omitempty"`
	Role        string   `json:"role"`
	Scopes      []string `json:"scopes"`
	Mode        string   `json:"mode"`
	Caps        []string `json:"caps"`
}

// ========== Chat Types ==========

type ChatSendParams struct {
	SessionKey     string            `json:"sessionKey"`
	Message        string            `json:"message"`
	Thinking       *string           `json:"thinking,omitempty"`
	Deliver        *bool             `json:"deliver,omitempty"`
	Attachments    []json.RawMessage `json:"attachments,omitempty"`
	TimeoutMs      *int64            `json:"timeoutMs,omitempty"`
	IdempotencyKey string            `json:"idempotencyKey"`
}

type ChatAbortParams struct {
	SessionKey string  `json:"sessionKey"`
	RunID      *string `json:"runId,omitempty"`
}

type ChatHistoryParams struct {
	SessionKey string `json:"sessionKey"`
	Limit      *int   `json:"limit,omitempty"`
}

type ChatEvent struct {
	RunID        string          `json:"runId"`
	SessionKey   string          `json:"sessionKey"`
	Seq          int             `json:"seq"`
	State        string          `json:"state"`
	Message      json.RawMessage `json:"message,omitempty"`
	ErrorMessage *string         `json:"errorMessage,omitempty"`
	Usage        json.RawMessage `json:"usage,omitempty"`
	StopReason   *string         `json:"stopReason,omitempty"`
}

// ========== Agent Types ==========

type AgentEvent struct {
	RunID  string                     `json:"runId"`
	Seq    int                        `json:"seq"`
	Stream string                     `json:"stream"`
	TS     int64                      `json:"ts"`
	Data   map[string]json.RawMessage `json:"data"`
}

// ========== Session Types ==========

type SessionsResolveParams struct {
	Key            *string `json:"key,omitempty"`
	SessionID      *string `json:"sessionId,omitempty"`
	Label          *string `json:"label,omitempty"`
	AgentID        *string `json:"agentId,omitempty"`
	SpawnedBy      *string `json:"spawnedBy,omitempty"`
	IncludeGlobal  *bool   `json:"includeGlobal,omitempty"`
	IncludeUnknown *bool   `json:"includeUnknown,omitempty"`
}

type SessionsListParams struct {
	Limit                *int    `json:"limit,omitempty"`
	ActiveMinutes        *int    `json:"activeMinutes,omitempty"`
	IncludeGlobal        *bool   `json:"includeGlobal,omitempty"`
	IncludeUnknown       *bool   `json:"includeUnknown,omitempty"`
	IncludeDerivedTitles *bool   `json:"includeDerivedTitles,omitempty"`
	IncludeLastMessage   *bool   `json:"includeLastMessage,omitempty"`
	Label                *string `json:"label,omitempty"`
	SpawnedBy            *string `json:"spawnedBy,omitempty"`
	AgentID              *string `json:"agentId,omitempty"`
	Search               *string `json:"search,omitempty"`
}

type SessionsResetParams struct {
	Key    string  `json:"key"`
	Reason *string `json:"reason,omitempty"`
}

// TODO(refactor-go): If patch calls need to distinguish omitted fields from
// explicit JSON null, replace these pointer fields with a tri-state wrapper.
type SessionsPatchParams struct {
	Key   string  `json:"key"`
	Label *string `json:"label,omitempty"`
	Model *string `json:"model,omitempty"`
}

// ========== Tick Event ==========

type TickEvent struct {
	TS int64 `json:"ts"`
}

// ========== Shutdown Event ==========

type ShutdownEvent struct {
	Reason            string `json:"reason"`
	RestartExpectedMs *int64 `json:"restartExpectedMs,omitempty"`
}

// ========== Gateway Client Modes ==========

type GatewayClientMode string

const (
	GatewayClientModeBackend  GatewayClientMode = "backend"
	GatewayClientModeFrontend GatewayClientMode = "frontend"
	GatewayClientModeProbe    GatewayClientMode = "probe"
)

type gatewayClientModes struct {
	BACKEND  GatewayClientMode
	FRONTEND GatewayClientMode
	PROBE    GatewayClientMode
}

var GATEWAY_CLIENT_MODES = gatewayClientModes{
	BACKEND:  GatewayClientModeBackend,
	FRONTEND: GatewayClientModeFrontend,
	PROBE:    GatewayClientModeProbe,
}

// ========== Gateway Client IDs (must match OpenClaw's allowed values) ==========

type GatewayClientID string
type GatewayClientId = GatewayClientID

const (
	GatewayClientIDWebchatUI   GatewayClientID = "webchat-ui"
	GatewayClientIDControlUI   GatewayClientID = "openclaw-control-ui"
	GatewayClientIDWebchat     GatewayClientID = "webchat"
	GatewayClientIDCLI         GatewayClientID = "cli"
	GatewayClientIDGateway     GatewayClientID = "gateway-client"
	GatewayClientIDMacOSApp    GatewayClientID = "openclaw-macos"
	GatewayClientIDIOSApp      GatewayClientID = "openclaw-ios"
	GatewayClientIDAndroidApp  GatewayClientID = "openclaw-android"
	GatewayClientIDNodeHost    GatewayClientID = "node-host"
	GatewayClientIDTest        GatewayClientID = "test"
	GatewayClientIDFingerprint GatewayClientID = "fingerprint"
	GatewayClientIDProbe       GatewayClientID = "openclaw-probe"
)

type gatewayClientIDs struct {
	WEBCHAT_UI     GatewayClientID
	CONTROL_UI     GatewayClientID
	WEBCHAT        GatewayClientID
	CLI            GatewayClientID
	GATEWAY_CLIENT GatewayClientID
	MACOS_APP      GatewayClientID
	IOS_APP        GatewayClientID
	ANDROID_APP    GatewayClientID
	NODE_HOST      GatewayClientID
	TEST           GatewayClientID
	FINGERPRINT    GatewayClientID
	PROBE          GatewayClientID
}

var GATEWAY_CLIENT_IDS = gatewayClientIDs{
	WEBCHAT_UI:     GatewayClientIDWebchatUI,
	CONTROL_UI:     GatewayClientIDControlUI,
	WEBCHAT:        GatewayClientIDWebchat,
	CLI:            GatewayClientIDCLI,
	GATEWAY_CLIENT: GatewayClientIDGateway,
	MACOS_APP:      GatewayClientIDMacOSApp,
	IOS_APP:        GatewayClientIDIOSApp,
	ANDROID_APP:    GatewayClientIDAndroidApp,
	NODE_HOST:      GatewayClientIDNodeHost,
	TEST:           GatewayClientIDTest,
	FINGERPRINT:    GatewayClientIDFingerprint,
	PROBE:          GatewayClientIDProbe,
}

// Backward compatible alias
var GATEWAY_CLIENT_NAMES = GATEWAY_CLIENT_IDS
