/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package openclaw

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Device Identity for OpenClaw Gateway Authentication
//
// Based on OpenClaw's device-identity implementation.
// Uses Ed25519 key pairs for device authentication.

const deviceIdentityVersion = 1

var (
	defaultDeviceIdentityDir  = filepath.Join(resolveDefaultDeviceIdentityHomeDir(), ".openclaw", "identity")
	defaultDeviceIdentityFile = filepath.Join(defaultDeviceIdentityDir, "device.json")
	ed25519SPKIPrefix         = []byte{0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x70, 0x03, 0x21, 0x00}
)

// DeviceIdentity stores the generated device keypair and derived device ID.
type DeviceIdentity struct {
	DeviceID      string `json:"deviceId"`
	PublicKeyPEM  string `json:"publicKeyPem"`
	PrivateKeyPEM string `json:"privateKeyPem"`
}

type storedIdentity struct {
	Version       *int    `json:"version"`
	DeviceID      *string `json:"deviceId"`
	PublicKeyPEM  *string `json:"publicKeyPem"`
	PrivateKeyPEM *string `json:"privateKeyPem"`
	CreatedAtMs   *int64  `json:"createdAtMs,omitempty"`
}

// DeviceAuthPayloadParams contains the fields used to build the device auth payload.
type DeviceAuthPayloadParams struct {
	DeviceID   string   `json:"deviceId"`
	ClientID   string   `json:"clientId"`
	ClientMode string   `json:"clientMode"`
	Role       string   `json:"role"`
	Scopes     []string `json:"scopes"`
	SignedAtMs int64    `json:"signedAtMs"`
	Token      *string  `json:"token,omitempty"`
	Nonce      *string  `json:"nonce,omitempty"`
	Version    *string  `json:"version,omitempty"`
}

func resolveDefaultDeviceIdentityHomeDir() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	return homeDir
}

func base64URLEncode(value []byte) string {
	return base64.RawURLEncoding.EncodeToString(value)
}

func deviceIdentityIntPtr(value int) *int {
	return &value
}

func stringPtr(value string) *string {
	return &value
}

func int64Ptr(value int64) *int64 {
	return &value
}

func derivePublicKeyRaw(publicKeyPEM string) ([]byte, error) {
	block, _ := pem.Decode([]byte(publicKeyPEM))
	if block == nil {
		return nil, errors.New("failed to decode public key PEM")
	}

	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}

	spki, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		return nil, err
	}

	if len(spki) == len(ed25519SPKIPrefix)+ed25519.PublicKeySize && bytes.Equal(spki[:len(ed25519SPKIPrefix)], ed25519SPKIPrefix) {
		raw := make([]byte, ed25519.PublicKeySize)
		copy(raw, spki[len(ed25519SPKIPrefix):])
		return raw, nil
	}

	return spki, nil
}

func fingerprintPublicKey(publicKeyPEM string) (string, error) {
	raw, err := derivePublicKeyRaw(publicKeyPEM)
	if err != nil {
		return "", err
	}

	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// GenerateIdentity generates a new Ed25519 device identity.
func GenerateIdentity() (DeviceIdentity, error) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return DeviceIdentity{}, err
	}

	publicKeyDER, err := x509.MarshalPKIXPublicKey(publicKey)
	if err != nil {
		return DeviceIdentity{}, err
	}

	privateKeyDER, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		return DeviceIdentity{}, err
	}

	publicKeyPEM := string(pem.EncodeToMemory(&pem.Block{
		Type:  "PUBLIC KEY",
		Bytes: publicKeyDER,
	}))
	privateKeyPEM := string(pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: privateKeyDER,
	}))

	deviceID, err := fingerprintPublicKey(publicKeyPEM)
	if err != nil {
		return DeviceIdentity{}, err
	}

	return DeviceIdentity{
		DeviceID:      deviceID,
		PublicKeyPEM:  publicKeyPEM,
		PrivateKeyPEM: privateKeyPEM,
	}, nil
}

func ensureDir(filePath string) error {
	return os.MkdirAll(filepath.Dir(filePath), 0o755)
}

func writeStoredIdentity(filePath string, stored storedIdentity) error {
	if err := ensureDir(filePath); err != nil {
		return err
	}

	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return err
	}

	if err := os.WriteFile(filePath, append(data, '\n'), 0o600); err != nil {
		return err
	}

	if err := os.Chmod(filePath, 0o600); err != nil {
		// best-effort
	}

	return nil
}

func tryLoadDeviceIdentity(filePath string) (DeviceIdentity, bool) {
	if _, err := os.Stat(filePath); err != nil {
		return DeviceIdentity{}, false
	}

	raw, err := os.ReadFile(filePath)
	if err != nil {
		return DeviceIdentity{}, false
	}

	var parsed storedIdentity
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return DeviceIdentity{}, false
	}

	if parsed.Version == nil || *parsed.Version != deviceIdentityVersion {
		return DeviceIdentity{}, false
	}

	if parsed.DeviceID == nil || parsed.PublicKeyPEM == nil || parsed.PrivateKeyPEM == nil {
		return DeviceIdentity{}, false
	}

	derivedID, err := fingerprintPublicKey(*parsed.PublicKeyPEM)
	if err != nil {
		return DeviceIdentity{}, false
	}

	if derivedID != "" && derivedID != *parsed.DeviceID {
		updated := storedIdentity{
			Version:       deviceIdentityIntPtr(deviceIdentityVersion),
			DeviceID:      stringPtr(derivedID),
			PublicKeyPEM:  parsed.PublicKeyPEM,
			PrivateKeyPEM: parsed.PrivateKeyPEM,
			CreatedAtMs:   parsed.CreatedAtMs,
		}
		if err := writeStoredIdentity(filePath, updated); err != nil {
			return DeviceIdentity{}, false
		}

		return DeviceIdentity{
			DeviceID:      derivedID,
			PublicKeyPEM:  *parsed.PublicKeyPEM,
			PrivateKeyPEM: *parsed.PrivateKeyPEM,
		}, true
	}

	return DeviceIdentity{
		DeviceID:      *parsed.DeviceID,
		PublicKeyPEM:  *parsed.PublicKeyPEM,
		PrivateKeyPEM: *parsed.PrivateKeyPEM,
	}, true
}

func resolveDeviceIdentityPath(filePath []string) string {
	if len(filePath) > 0 {
		return filePath[0]
	}

	return defaultDeviceIdentityFile
}

// LoadOrCreateDeviceIdentity loads an existing device identity or generates a new one.
func LoadOrCreateDeviceIdentity(filePath ...string) (DeviceIdentity, error) {
	resolvedFilePath := resolveDeviceIdentityPath(filePath)

	if identity, ok := tryLoadDeviceIdentity(resolvedFilePath); ok {
		return identity, nil
	}

	identity, err := GenerateIdentity()
	if err != nil {
		return DeviceIdentity{}, err
	}

	createdAtMs := time.Now().UnixMilli()
	stored := storedIdentity{
		Version:       deviceIdentityIntPtr(deviceIdentityVersion),
		DeviceID:      stringPtr(identity.DeviceID),
		PublicKeyPEM:  stringPtr(identity.PublicKeyPEM),
		PrivateKeyPEM: stringPtr(identity.PrivateKeyPEM),
		CreatedAtMs:   int64Ptr(createdAtMs),
	}

	if err := writeStoredIdentity(resolvedFilePath, stored); err != nil {
		return DeviceIdentity{}, err
	}

	return identity, nil
}

func parseEd25519PrivateKey(privateKeyPEM string) (ed25519.PrivateKey, error) {
	block, _ := pem.Decode([]byte(privateKeyPEM))
	if block == nil {
		return nil, errors.New("failed to decode private key PEM")
	}

	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}

	privateKey, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("private key is not ed25519")
	}

	return privateKey, nil
}

// SignDevicePayload signs a device authentication payload using Ed25519.
func SignDevicePayload(privateKeyPEM string, payload string) (string, error) {
	privateKey, err := parseEd25519PrivateKey(privateKeyPEM)
	if err != nil {
		return "", err
	}

	signature := ed25519.Sign(privateKey, []byte(payload))
	return base64URLEncode(signature), nil
}

// PublicKeyRawBase64URLFromPEM converts a PEM public key to raw base64url format.
func PublicKeyRawBase64URLFromPEM(publicKeyPEM string) (string, error) {
	raw, err := derivePublicKeyRaw(publicKeyPEM)
	if err != nil {
		return "", err
	}

	return base64URLEncode(raw), nil
}

// BuildDeviceAuthPayload builds the payload string for device authentication signing.
func BuildDeviceAuthPayload(params DeviceAuthPayloadParams) string {
	version := "v1"
	if params.Nonce != nil {
		version = "v2"
	}
	if params.Version != nil {
		version = *params.Version
	}

	token := ""
	if params.Token != nil {
		token = *params.Token
	}

	base := []string{
		version,
		params.DeviceID,
		params.ClientID,
		params.ClientMode,
		params.Role,
		strings.Join(params.Scopes, ","),
		strconv.FormatInt(params.SignedAtMs, 10),
		token,
	}

	if version == "v2" {
		nonce := ""
		if params.Nonce != nil {
			nonce = *params.Nonce
		}
		base = append(base, nonce)
	}

	return strings.Join(base, "|")
}
