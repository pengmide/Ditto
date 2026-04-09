/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package routes

import (
	"encoding/json"
	"fmt"

	webtypes "ditto-golang/src/process/webserver/types"
)

// TODO(refactor-go): Replace the runtime abstractions below with the concrete
// Go mirrors of the following files once they are migrated:
// - src/process/channels/plugins/weixin/WeixinLogin.ts (startLogin)
//
// This file intentionally mirrors the TS control flow and keeps only the
// direct dependency edges. Missing external behavior is wired through the
// runtime registration point below instead of being shimmed locally here.

// WeixinLoginRoutesNextFunction mirrors Express next(err?) callbacks.
type WeixinLoginRoutesNextFunction func(error)

// WeixinLoginRoutesRequestHandler mirrors the Express request handler shape.
type WeixinLoginRoutesRequestHandler func(
	WeixinLoginRoutesRequest,
	WeixinLoginRoutesResponse,
	WeixinLoginRoutesNextFunction,
)

// WeixinLoginRoutesApp mirrors the minimal app/router surface.
type WeixinRoutesApp interface {
	Get(path string, handlers ...WeixinLoginRoutesRequestHandler)
}

// WeixinLoginRoutesRequest mirrors the minimal request surface.
type WeixinLoginRoutesRequest interface {
	On(event string, callback func())
}

// WeixinLoginRoutesResponse mirrors the minimal response surface.
type WeixinLoginRoutesResponse interface {
	SetHeader(name string, value string)
	Write(data string) error
	End()
	Status(code int) WeixinLoginRoutesResponse
	Send(data string)
}

// WeixinLoginResult mirrors the result from WeChat login.
type WeixinLoginResult struct {
	Success  bool   `json:"success"`
	Username string `json:"username,omitempty"`
	Token    string `json:"token,omitempty"`
	Error    string `json:"error,omitempty"`
}

// WeixinLoginCallbacks mirrors the callbacks for login events.
type WeixinLoginCallbacks struct {
	OnQR      func(pageURL string, qrcodeData string)
	OnScanned func()
	OnDone    func(result WeixinLoginResult)
	OnError   func(err error)
}

// WeixinLoginHandle mirrors the handle returned by startLogin.
type WeixinLoginHandle struct {
	Abort func()
}

// WeixinLoginRuntime wires the external dependencies.
type WeixinLoginRuntime struct {
	StartLogin func(callbacks WeixinLoginCallbacks) WeixinLoginHandle
}

var weixinLoginRuntime WeixinLoginRuntime

// RegisterWeixinLoginRoutesRuntime wires the external runtime.
func RegisterWeixinLoginRoutesRuntime(runtime WeixinLoginRuntime) {
	weixinLoginRuntime = runtime
}

func currentWeixinLoginRuntime() WeixinLoginRuntime {
	return weixinLoginRuntime
}

// startLogin starts the WeChat login flow.
// TODO(refactor-go): This should be provided by
// golang/src/process/channels/plugins/weixin/WeixinLogin.go.
func startLogin(callbacks WeixinLoginCallbacks) WeixinLoginHandle {
	runtime := currentWeixinLoginRuntime()
	if runtime.StartLogin != nil {
		return runtime.StartLogin(callbacks)
	}
	// Return a no-op handle if not implemented
	return WeixinLoginHandle{
		Abort: func() {},
	}
}

// RegisterWeixinLoginRoutes mirrors registerWeixinLoginRoutes from the TS source.
/**
 * Register WeChat QR-code login SSE route for WebUI mode.
 *
 * GET /api/channel/weixin/login
 *   Opens an SSE stream and runs the WeChat iLink login flow.
 *   Emits events: qr | scanned | done | error
 *
 *   qr event: { qrcodeData: string } — the raw QR ticket to encode as QR image on the client.
 */
func RegisterWeixinLoginRoutes(app WeixinRoutesApp, validateApiAccess WeixinLoginRoutesRequestHandler) {
	app.Get("/api/channel/weixin/login",
		validateApiAccess,
		func(req WeixinLoginRoutesRequest, res WeixinLoginRoutesResponse, _ WeixinLoginRoutesNextFunction) {
			// Set SSE headers
			res.SetHeader("Content-Type", "text/event-stream")
			res.SetHeader("Cache-Control", "no-cache")
			res.SetHeader("Connection", "keep-alive")

			// send sends an SSE event
			send := func(event string, data any) {
				jsonData, err := json.Marshal(data)
				if err != nil {
					return
				}
				res.Write(fmt.Sprintf("event: %s\ndata: %s\n\n", event, string(jsonData)))
			}

			handle := startLogin(WeixinLoginCallbacks{
				OnQR: func(_pageURL string, qrcodeData string) {
					send("qr", map[string]any{
						"qrcodeData": qrcodeData,
					})
				},
				OnScanned: func() {
					send("scanned", map[string]any{})
				},
				OnDone: func(result WeixinLoginResult) {
					send("done", result)
					res.End()
				},
				OnError: func(err error) {
					send("error", map[string]any{
						"message": err.Error(),
					})
					res.End()
				},
			})

			// Abort login when client disconnects
			req.On("close", func() {
				handle.Abort()
			})
		},
	)
}
