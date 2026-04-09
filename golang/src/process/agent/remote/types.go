/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package remote

// RemoteAgentProtocol mirrors the protocol union declared in
// src/process/agent/remote/types.ts.
type RemoteAgentProtocol string

const (
	RemoteAgentProtocolOpenClaw RemoteAgentProtocol = "openclaw"
	RemoteAgentProtocolZeroClaw RemoteAgentProtocol = "zeroclaw"
	RemoteAgentProtocolACP      RemoteAgentProtocol = "acp"
)

// RemoteAgentAuthType mirrors the authentication union declared in
// src/process/agent/remote/types.ts.
type RemoteAgentAuthType string

const (
	RemoteAgentAuthTypeBearer   RemoteAgentAuthType = "bearer"
	RemoteAgentAuthTypePassword RemoteAgentAuthType = "password"
	RemoteAgentAuthTypeNone     RemoteAgentAuthType = "none"
)

// RemoteAgentStatus mirrors the cached connection status union declared in
// src/process/agent/remote/types.ts.
type RemoteAgentStatus string

const (
	RemoteAgentStatusUnknown   RemoteAgentStatus = "unknown"
	RemoteAgentStatusConnected RemoteAgentStatus = "connected"
	RemoteAgentStatusPending   RemoteAgentStatus = "pending"
	RemoteAgentStatusError     RemoteAgentStatus = "error"
)

// RemoteAgentConfig mirrors the remote agent DB-backed configuration object
// declared in src/process/agent/remote/types.ts.
type RemoteAgentConfig struct {
	ID        string              `json:"id"`
	Name      string              `json:"name"`
	Protocol  RemoteAgentProtocol `json:"protocol"`
	URL       string              `json:"url"`
	AuthType  RemoteAgentAuthType `json:"authType"`
	AuthToken *string             `json:"authToken,omitempty"`

	// Skip TLS certificate verification (for self-signed certificates).
	AllowInsecure *bool `json:"allowInsecure,omitempty"`

	Avatar      *string `json:"avatar,omitempty"`
	Description *string `json:"description,omitempty"`

	// Ed25519 public key SHA256 fingerprint (OpenClaw protocol only, per-agent).
	DeviceID *string `json:"deviceId,omitempty"`

	// Ed25519 public key PEM (OpenClaw protocol only).
	DevicePublicKey *string `json:"devicePublicKey,omitempty"`

	// Ed25519 private key PEM (OpenClaw protocol only).
	DevicePrivateKey *string `json:"devicePrivateKey,omitempty"`

	// Device token issued by Gateway after hello-ok (OpenClaw protocol only).
	DeviceToken *string `json:"deviceToken,omitempty"`

	Status          *RemoteAgentStatus `json:"status,omitempty"`
	LastConnectedAt *int64             `json:"lastConnectedAt,omitempty"`
	CreatedAt       int64              `json:"createdAt"`
	UpdatedAt       int64              `json:"updatedAt"`
}

// RemoteAgentInput mirrors the create/update parameter object declared in
// src/process/agent/remote/types.ts.
type RemoteAgentInput struct {
	Name      string              `json:"name"`
	Protocol  RemoteAgentProtocol `json:"protocol"`
	URL       string              `json:"url"`
	AuthType  RemoteAgentAuthType `json:"authType"`
	AuthToken *string             `json:"authToken,omitempty"`

	// Skip TLS certificate verification (for self-signed certificates).
	AllowInsecure *bool `json:"allowInsecure,omitempty"`

	Avatar      *string `json:"avatar,omitempty"`
	Description *string `json:"description,omitempty"`
}
