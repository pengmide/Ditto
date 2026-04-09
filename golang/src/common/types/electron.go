/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package types

type WebUIStatus struct {
	Running         bool    `json:"running"`
	Port            int     `json:"port"`
	AllowRemote     bool    `json:"allowRemote"`
	LocalURL        string  `json:"localUrl"`
	NetworkURL      *string `json:"networkUrl,omitempty"`
	LANIP           *string `json:"lanIP,omitempty"`
	AdminUsername   string  `json:"adminUsername"`
	InitialPassword *string `json:"initialPassword,omitempty"`
}

type WebUIResetPasswordResult struct {
	Success     bool    `json:"success"`
	NewPassword *string `json:"newPassword,omitempty"`
	Msg         *string `json:"msg,omitempty"`
}

type WebUIGetStatusResult struct {
	Success bool         `json:"success"`
	Data    *WebUIStatus `json:"data,omitempty"`
	Msg     *string      `json:"msg,omitempty"`
}

type WebUIChangePasswordResult struct {
	Success bool    `json:"success"`
	Msg     *string `json:"msg,omitempty"`
}

type WebUIChangeUsernameData struct {
	Username string `json:"username"`
}

type WebUIChangeUsernameResult struct {
	Success bool                     `json:"success"`
	Data    *WebUIChangeUsernameData `json:"data,omitempty"`
	Msg     *string                  `json:"msg,omitempty"`
}

type WebUIGenerateQRTokenData struct {
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expiresAt"`
	QRURL     string `json:"qrUrl"`
}

type WebUIGenerateQRTokenResult struct {
	Success bool                      `json:"success"`
	Data    *WebUIGenerateQRTokenData `json:"data,omitempty"`
	Msg     *string                   `json:"msg,omitempty"`
}

type WeixinLoginStartResult struct {
	AccountID string `json:"accountId"`
	BotToken  string `json:"botToken"`
}

type WeixinLoginQRData struct {
	QRCodeURL string `json:"qrcodeUrl"`
}

type WeixinLoginDoneData struct {
	AccountID string `json:"accountId"`
}

type ElectronEvent struct {
	Value string `json:"value"`
}

// ElectronBridgeAPI mirrors the TS bridge object shape.
// Browser-only globals such as Window and File do not have runtime Go
// equivalents, so getPathForFile accepts any as a placeholder.
type ElectronBridgeAPI struct {
	Emit                 func(name string, data any) any
	On                   func(callback func(event ElectronEvent))
	GetPathForFile       func(file any) string
	WebUIResetPassword   func() WebUIResetPasswordResult
	WebUIGetStatus       func() WebUIGetStatusResult
	WebUIChangePassword  func(newPassword string) WebUIChangePasswordResult
	WebUIChangeUsername  func(newUsername string) WebUIChangeUsernameResult
	WebUIGenerateQRToken func() WebUIGenerateQRTokenResult
	WeixinLoginStart     func() WeixinLoginStartResult
	WeixinLoginOnQR      func(callback func(data WeixinLoginQRData)) func()
	WeixinLoginOnScanned func(callback func()) func()
	WeixinLoginOnDone    func(callback func(data WeixinLoginDoneData)) func()
}
