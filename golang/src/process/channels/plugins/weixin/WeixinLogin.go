/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package weixin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	DEFAULT_BASE_URL   = "https://ilinkai.weixin.qq.com"
	BOT_TYPE           = "3"
	POLL_TIMEOUT_MS    = int64(35_000)
	REQUEST_TIMEOUT_MS = int64(15_000)
	MAX_QR_RETRIES     = 3
)

var errWeixinLoginAborted = errors.New("Aborted")

// TODO(refactor-go): The result shape in this file mirrors the TS source:
// { accountId, botToken, baseUrl }. The existing placeholder in
// golang/src/process/webserver/routes/weixinLoginRoutes.go currently uses a
// different payload shape and should be aligned there later instead of adding a
// local shim here.

// LoginCallbacks mirrors src/process/channels/plugins/weixin/WeixinLogin.ts
// LoginCallbacks.
type LoginCallbacks struct {
	// OnQR receives the page/image URL from the API and the raw QR code ticket.
	OnQR func(qrcodeURL string, qrcodeData string)
	// OnScanned is called when the QR code has been scanned.
	OnScanned func()
	// OnDone is called when login completes successfully.
	OnDone func(result LoginDoneResult)
	// OnError is called on unexpected errors.
	OnError func(err error)
}

// LoginHandle mirrors src/process/channels/plugins/weixin/WeixinLogin.ts
// LoginHandle.
type LoginHandle struct {
	Abort func()
}

// LoginDoneResult mirrors the successful onDone payload from the TS source.
type LoginDoneResult struct {
	AccountID string `json:"accountId"`
	BotToken  string `json:"botToken"`
	BaseURL   string `json:"baseUrl"`
}

type weixinLoginQRCodeResult struct {
	QRCode           string `json:"qrcode"`
	QRCodeImgContent string `json:"qrcode_img_content"`
}

type weixinLoginPollStatusResponse struct {
	Status      string `json:"status"`
	BotToken    string `json:"bot_token"`
	BaseURL     string `json:"baseurl"`
	ILinkBotID  string `json:"ilink_bot_id"`
	ILinkUserID string `json:"ilink_user_id"`
}

type weixinLoginPollResultKind string

const (
	weixinLoginPollResultExpired weixinLoginPollResultKind = "expired"
	weixinLoginPollResultAborted weixinLoginPollResultKind = "aborted"
	weixinLoginPollResultDone    weixinLoginPollResultKind = "done"
)

type weixinLoginPollResult struct {
	Kind   weixinLoginPollResultKind
	Result *LoginDoneResult
}

// StartLogin starts the WeChat QR-code login flow. It calls two WeChat iLink
// Bot API endpoints directly.
func StartLogin(callbacks LoginCallbacks) LoginHandle {
	ctx, cancel := context.WithCancel(context.Background())

	go func() {
		err := runLoginFlow(callbacks, ctx)
		if err == nil || errors.Is(err, errWeixinLoginAborted) || ctx.Err() != nil {
			return
		}

		if callbacks.OnError != nil {
			callbacks.OnError(err)
		}
	}()

	return LoginHandle{
		Abort: cancel,
	}
}

func runLoginFlow(callbacks LoginCallbacks, ctx context.Context) error {
	qrRetries := 0

	for qrRetries < MAX_QR_RETRIES {
		if ctx.Err() != nil {
			return nil
		}

		qrResult, err := get[weixinLoginQRCodeResult](
			DEFAULT_BASE_URL,
			fmt.Sprintf("ilink/bot/get_bot_qrcode?bot_type=%s", url.QueryEscape(BOT_TYPE)),
			ctx,
			REQUEST_TIMEOUT_MS,
		)
		if err != nil {
			return err
		}

		if qrResult.QRCodeImgContent == "" || qrResult.QRCode == "" {
			payload, marshalErr := json.Marshal(qrResult)
			if marshalErr != nil {
				payload = []byte("{}")
			}

			return fmt.Errorf("Invalid QR code response: %s", string(payload))
		}

		if callbacks.OnQR != nil {
			callbacks.OnQR(qrResult.QRCodeImgContent, qrResult.QRCode)
		}

		pollResult, err := pollQRStatus(qrResult.QRCode, callbacks, ctx)
		if err != nil {
			return err
		}

		if pollResult.Kind == weixinLoginPollResultExpired {
			qrRetries++
			continue
		}

		if pollResult.Kind == weixinLoginPollResultAborted {
			return nil
		}

		if pollResult.Result != nil && callbacks.OnDone != nil {
			callbacks.OnDone(*pollResult.Result)
		}

		return nil
	}

	if callbacks.OnError != nil {
		callbacks.OnError(errors.New("QR code expired too many times"))
	}

	return nil
}

func pollQRStatus(qrcode string, callbacks LoginCallbacks, ctx context.Context) (weixinLoginPollResult, error) {
	for ctx.Err() == nil {
		result, err := get[weixinLoginPollStatusResponse](
			DEFAULT_BASE_URL,
			fmt.Sprintf("ilink/bot/get_qrcode_status?qrcode=%s", url.QueryEscape(qrcode)),
			ctx,
			POLL_TIMEOUT_MS,
		)
		if err != nil {
			if errors.Is(err, errWeixinLoginAborted) {
				return weixinLoginPollResult{Kind: weixinLoginPollResultAborted}, nil
			}
			if strings.HasPrefix(err.Error(), "Timeout:") {
				continue
			}

			return weixinLoginPollResult{}, err
		}

		switch result.Status {
		case "wait":
		case "scaned":
			if callbacks.OnScanned != nil {
				callbacks.OnScanned()
			}
		case "expired":
			return weixinLoginPollResult{Kind: weixinLoginPollResultExpired}, nil
		case "confirmed":
			if result.BotToken == "" || result.ILinkBotID == "" {
				return weixinLoginPollResult{}, errors.New("Missing bot_token or ilink_bot_id in confirmed response")
			}

			baseURL := result.BaseURL
			if baseURL == "" {
				baseURL = DEFAULT_BASE_URL
			}

			return weixinLoginPollResult{
				Kind: weixinLoginPollResultDone,
				Result: &LoginDoneResult{
					AccountID: result.ILinkBotID,
					BotToken:  result.BotToken,
					BaseURL:   baseURL,
				},
			}, nil
		}
	}

	return weixinLoginPollResult{Kind: weixinLoginPollResultAborted}, nil
}

func get[T any](baseURL string, pathWithQuery string, ctx context.Context, timeoutMs int64) (T, error) {
	var zero T

	if ctx.Err() != nil {
		return zero, errWeixinLoginAborted
	}

	base := baseURL
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}

	baseParsed, err := url.Parse(base)
	if err != nil {
		return zero, err
	}

	pathParsed, err := url.Parse(pathWithQuery)
	if err != nil {
		return zero, err
	}

	requestURL := baseParsed.ResolveReference(pathParsed)

	requestCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, requestURL.String(), nil)
	if err != nil {
		return zero, err
	}

	req.Header.Set("iLink-App-ClientVersion", "1")

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		switch {
		case errors.Is(ctx.Err(), context.Canceled):
			return zero, errWeixinLoginAborted
		case errors.Is(requestCtx.Err(), context.DeadlineExceeded):
			return zero, fmt.Errorf("Timeout: %s", pathWithQuery)
		case errors.Is(requestCtx.Err(), context.Canceled):
			return zero, errWeixinLoginAborted
		default:
			return zero, err
		}
	}
	defer res.Body.Close()

	rawBody, err := io.ReadAll(res.Body)
	if err != nil {
		return zero, err
	}

	raw := string(rawBody)

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return zero, fmt.Errorf("HTTP %d from %s: %s", res.StatusCode, pathWithQuery, raw)
	}

	var parsed T
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return zero, fmt.Errorf("Invalid JSON response from %s: %s", pathWithQuery, raw)
	}

	return parsed, nil
}
