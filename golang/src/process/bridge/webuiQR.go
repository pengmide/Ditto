/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	authrepository "ditto-golang/src/process/webserver/auth/repository"
	authservice "ditto-golang/src/process/webserver/auth/service"
)

const webuiQRTokenExpiry = 5 * time.Minute

var (
	webuiQRTokenStoreMu sync.RWMutex
	webuiQRTokenStore   = map[string]webuiQRTokenData{}

	webuiQRPrivate172Pattern = regexp.MustCompile(`^172\.(1[6-9]|2[0-9]|3[0-1])\.`)
)

type webuiQRTokenData struct {
	ExpiresAt      int64
	Used           bool
	AllowLocalOnly bool
}

type WebuiQRGenerateResult struct {
	QRURL     string `json:"qrUrl"`
	ExpiresAt int64  `json:"expiresAt"`
}

type WebuiQRVerifyResult struct {
	Success bool                     `json:"success"`
	Data    *WebuiQRVerifyResultData `json:"data,omitempty"`
	Msg     *string                  `json:"msg,omitempty"`
}

type WebuiQRVerifyResultData struct {
	SessionToken string `json:"sessionToken"`
	Username     string `json:"username"`
}

// GenerateQRLoginURLDirect mirrors generateQRLoginUrlDirect() from
// src/process/bridge/webuiQR.ts.
func GenerateQRLoginURLDirect(port int, allowRemote bool) WebuiQRGenerateResult {
	webuiQRCleanupExpiredTokens()

	token := webuiQRGenerateToken()
	expiresAt := time.Now().Add(webuiQRTokenExpiry).UnixMilli()
	allowLocalOnly := !allowRemote

	webuiQRTokenStoreMu.Lock()
	webuiQRTokenStore[token] = webuiQRTokenData{
		ExpiresAt:      expiresAt,
		Used:           false,
		AllowLocalOnly: allowLocalOnly,
	}
	webuiQRTokenStoreMu.Unlock()

	host := "localhost"
	if allowRemote {
		// TODO(refactor-go): Replace this localhost fallback with the direct Go
		// mirror of process/bridge/services/WebuiService.getLanIP() once
		// golang/src/process/bridge/services/WebuiService.go exports it.
	}

	qrURL := fmt.Sprintf("http://%s:%d/qr-login?token=%s", host, port, url.QueryEscape(token))

	return WebuiQRGenerateResult{
		QRURL:     qrURL,
		ExpiresAt: expiresAt,
	}
}

// VerifyQRTokenDirect mirrors verifyQRTokenDirect() from
// src/process/bridge/webuiQR.ts.
func VerifyQRTokenDirect(qrToken string, clientIP *string) (result WebuiQRVerifyResult) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[WebUI QR] Verify QR token error: %v", recovered)
			result = webuiQRFailure(webuiQRRecoverMessage(recovered))
		}
	}()

	webuiQRTokenStoreMu.Lock()
	tokenData, exists := webuiQRTokenStore[qrToken]
	if !exists {
		webuiQRTokenStoreMu.Unlock()
		return webuiQRFailure("Invalid or expired QR token")
	}

	if time.Now().UnixMilli() > tokenData.ExpiresAt {
		delete(webuiQRTokenStore, qrToken)
		webuiQRTokenStoreMu.Unlock()
		return webuiQRFailure("QR token has expired")
	}

	if tokenData.Used {
		delete(webuiQRTokenStore, qrToken)
		webuiQRTokenStoreMu.Unlock()
		return webuiQRFailure("QR token has already been used")
	}

	if tokenData.AllowLocalOnly && clientIP != nil && *clientIP != "" && !webuiQRIsLocalIP(*clientIP) {
		webuiQRTokenStoreMu.Unlock()
		log.Printf("[WebUI QR] QR token rejected: non-local IP %s attempted to use local-only token", *clientIP)
		return webuiQRFailure("QR login is only allowed from local network")
	}

	tokenData.Used = true
	webuiQRTokenStore[qrToken] = tokenData
	webuiQRTokenStoreMu.Unlock()

	adminUser, err := authrepository.UserRepository.GetSystemUser()
	if err != nil {
		log.Printf("[WebUI QR] Verify QR token error: %v", err)
		return webuiQRFailure(err.Error())
	}

	if adminUser == nil {
		return webuiQRFailure("WebUI user not found")
	}

	sessionToken := authservice.AuthService.GenerateToken(adminUser)

	if err := authrepository.UserRepository.UpdateLastLogin(adminUser.ID); err != nil {
		log.Printf("[WebUI QR] Verify QR token error: %v", err)
		return webuiQRFailure(err.Error())
	}

	webuiQRDeleteToken(qrToken)

	return WebuiQRVerifyResult{
		Success: true,
		Data: &WebuiQRVerifyResultData{
			SessionToken: sessionToken,
			Username:     adminUser.Username,
		},
	}
}

func webuiQRCleanupExpiredTokens() {
	now := time.Now().UnixMilli()

	webuiQRTokenStoreMu.Lock()
	for token, data := range webuiQRTokenStore {
		if data.ExpiresAt < now || data.Used {
			delete(webuiQRTokenStore, token)
		}
	}
	webuiQRTokenStoreMu.Unlock()
}

func webuiQRIsLocalIP(ip string) bool {
	if ip == "" {
		return false
	}

	cleanIP := strings.TrimPrefix(ip, "::ffff:")
	if cleanIP == "127.0.0.1" || cleanIP == "localhost" || cleanIP == "::1" {
		return true
	}

	if strings.HasPrefix(cleanIP, "10.") {
		return true
	}

	if webuiQRPrivate172Pattern.MatchString(cleanIP) {
		return true
	}

	if strings.HasPrefix(cleanIP, "192.168.") {
		return true
	}

	if strings.HasPrefix(cleanIP, "169.254.") {
		return true
	}

	return false
}

func webuiQRGenerateToken() string {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		panic(fmt.Errorf("webuiQR: failed to generate random token: %w", err))
	}

	return hex.EncodeToString(buffer)
}

func webuiQRDeleteToken(qrToken string) {
	webuiQRTokenStoreMu.Lock()
	delete(webuiQRTokenStore, qrToken)
	webuiQRTokenStoreMu.Unlock()
}

func webuiQRFailure(message string) WebuiQRVerifyResult {
	return WebuiQRVerifyResult{
		Success: false,
		Msg:     webuiQRStringPointer(message),
	}
}

func webuiQRStringPointer(value string) *string {
	return &value
}

func webuiQRRecoverMessage(recovered any) string {
	if err, ok := recovered.(error); ok && err != nil {
		return err.Error()
	}

	if text, ok := recovered.(string); ok && text != "" {
		return text
	}

	return "Failed to verify QR token"
}
