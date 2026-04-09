/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package channelutils

import (
	"encoding/base64"
	"log"
	"strings"

	channels "ditto-golang/src/process/channels"
)

// IsEncryptionAvailable checks if encryption is available.
// Database credential storage always supports the lightweight Base64 scheme.
func IsEncryptionAvailable() bool {
	return true
}

// EncryptString encodes a string value for storage.
func EncryptString(plaintext string) string {
	if plaintext == "" {
		return ""
	}

	encoded := base64.StdEncoding.EncodeToString([]byte(plaintext))
	if encoded == "" && plaintext != "" {
		log.Printf("[CredentialStorage] Encoding failed: empty base64 result")
		return "plain:" + plaintext
	}

	return "b64:" + encoded
}

// DecryptString decodes a previously encoded string.
func DecryptString(encoded string) string {
	if encoded == "" {
		return ""
	}

	if strings.HasPrefix(encoded, "plain:") {
		return encoded[6:]
	}

	if strings.HasPrefix(encoded, "b64:") {
		decoded, err := base64.StdEncoding.DecodeString(encoded[4:])
		if err != nil {
			log.Printf("[CredentialStorage] Decoding failed: %v", err)
			return ""
		}

		return string(decoded)
	}

	if strings.HasPrefix(encoded, "enc:") {
		log.Printf("[CredentialStorage] Found legacy enc: format, attempting base64 decode")

		decoded, err := base64.StdEncoding.DecodeString(encoded[4:])
		if err != nil {
			log.Printf("[CredentialStorage] Cannot decode legacy enc: format")
			return ""
		}

		return string(decoded)
	}

	log.Printf("[CredentialStorage] Found legacy unencoded value, returning as-is")
	return encoded
}

// EncryptCredentials encodes the sensitive fields in a credentials object.
// Only the token field is encoded to match the TypeScript implementation.
func EncryptCredentials(credentials *channels.PluginCredentials) *channels.PluginCredentials {
	if credentials == nil {
		return nil
	}

	cloned := clonePluginCredentials(credentials)
	if cloned.Token != nil && *cloned.Token != "" {
		encryptedToken := EncryptString(*cloned.Token)
		cloned.Token = &encryptedToken
	}

	return cloned
}

// DecryptCredentials decodes the sensitive fields in a credentials object.
func DecryptCredentials(credentials *channels.PluginCredentials) *channels.PluginCredentials {
	if credentials == nil {
		return nil
	}

	cloned := clonePluginCredentials(credentials)
	if cloned.Token != nil && *cloned.Token != "" {
		decryptedToken := DecryptString(*cloned.Token)
		cloned.Token = &decryptedToken
	}

	return cloned
}

func clonePluginCredentials(credentials *channels.PluginCredentials) *channels.PluginCredentials {
	if credentials == nil {
		return nil
	}

	cloned := *credentials
	cloned.Token = cloneStringPtr(credentials.Token)
	cloned.AppID = cloneStringPtr(credentials.AppID)
	cloned.AppSecret = cloneStringPtr(credentials.AppSecret)
	cloned.EncryptKey = cloneStringPtr(credentials.EncryptKey)
	cloned.VerificationToken = cloneStringPtr(credentials.VerificationToken)
	cloned.ClientID = cloneStringPtr(credentials.ClientID)
	cloned.ClientSecret = cloneStringPtr(credentials.ClientSecret)
	cloned.AccountID = cloneStringPtr(credentials.AccountID)
	cloned.BotToken = cloneStringPtr(credentials.BotToken)

	if credentials.Extra != nil {
		cloned.Extra = make(map[string]channels.PrimitiveValue, len(credentials.Extra))
		for key, value := range credentials.Extra {
			cloned.Extra[key] = value
		}
	}

	return &cloned
}

func cloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}
