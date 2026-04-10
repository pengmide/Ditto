/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package webserver

import (
	"bytes"
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	webconfig "ditto-golang/src/process/webserver/config"
	webtypes "ditto-golang/src/process/webserver/types"
)

// This file mirrors src/process/webserver/index.ts.
//
// TODO(refactor-go): Replace the file-local runtime registration points below
// with direct Go mirrors of:
// - src/process/webserver/config/constants.ts
// - src/process/webserver/adapter.ts
// - src/process/webserver/setup.ts
// - src/process/webserver/routes/*.ts
// - src/process/webserver/auth/service/AuthService.ts
// - src/process/webserver/auth/repository/UserRepository.ts
// - src/process/bridge/webuiQR.ts
// - qrcode-terminal runtime
//
// This file intentionally keeps only the entry-point control flow and the
// direct dependency edges. Missing external behavior is registered from
// outside rather than shimmed across other files in this package.

const (
	webServerDefaultHost          = "127.0.0.1"
	webServerRemoteHost           = "0.0.0.0"
	webServerDefaultPort          = 3000
	webServerPortRetrySpan        = 10
	webServerDefaultAdminUsername = "admin"
	webServerDefaultAdminPassword = "ab123456"
	webServerCurlCommand          = "curl -s --max-time 2 ifconfig.me || curl -s --max-time 2 api.ipify.org"
)

var webServerIPv4Pattern = regexp.MustCompile(`^(\d{1,3}\.){3}\d{1,3}$`)

// DEFAULT_ADMIN_USERNAME mirrors AUTH_CONFIG.DEFAULT_USER.USERNAME.
const DEFAULT_ADMIN_USERNAME = webServerDefaultAdminUsername

// Store default password in memory for display.
var initialAdminPassword *string

type QRCodeTerminal interface {
	Generate(text string, small bool) (string, error)
}

type webServerQRLoginURL struct {
	QRURL string `json:"qrUrl"`
}

type webServerAuthUser struct {
	ID           string  `json:"id"`
	Username     string  `json:"username"`
	PasswordHash string  `json:"password_hash"`
	LastLogin    *int64  `json:"last_login,omitempty"`
	JWTSecret    *string `json:"jwt_secret,omitempty"`
}

type webServerInitialCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type webServerServerConfig struct {
	mu          sync.RWMutex
	host        string
	port        int
	allowRemote bool
}

func (config *webServerServerConfig) SetServerConfig(port int, allowRemote bool) {
	if config == nil {
		return
	}

	config.mu.Lock()
	config.port = port
	config.allowRemote = allowRemote
	if allowRemote {
		config.host = webServerRemoteHost
	} else {
		config.host = webServerDefaultHost
	}
	config.mu.Unlock()
}

func (config *webServerServerConfig) DefaultPort() int {
	return webServerDefaultPort
}

func (config *webServerServerConfig) RemoteHost() string {
	return webServerRemoteHost
}

func (config *webServerServerConfig) DefaultHost() string {
	return webServerDefaultHost
}

var runtimeServerConfig = &webServerServerConfig{
	host:        webServerDefaultHost,
	port:        webServerDefaultPort,
	allowRemote: false,
}

type webServerLayerHandler func(*webServerRequest, *webServerResponse, func(error))

type webServerLayer struct {
	method  string
	pattern string
	prefix  bool
	handler webServerLayerHandler
}

type webServerPathMatch struct {
	params      map[string]string
	matched     bool
	mountedPath string
}

type webServerApp struct {
	layers           []webServerLayer
	webSocketHandler http.Handler
}

func newWebServerApp() *webServerApp {
	return &webServerApp{
		layers:           make([]webServerLayer, 0),
		webSocketHandler: nil,
	}
}

func (app *webServerApp) Get(path string, handler http.HandlerFunc) {
	app.registerHTTPRoute(http.MethodGet, path, handler)
}

func (app *webServerApp) Post(path string, handler http.HandlerFunc) {
	app.registerHTTPRoute(http.MethodPost, path, handler)
}

func (app *webServerApp) registerLayer(
	method string,
	pattern string,
	prefix bool,
	handler webServerLayerHandler,
) {
	if app == nil || handler == nil {
		return
	}

	app.layers = append(app.layers, webServerLayer{
		method:  method,
		pattern: pattern,
		prefix:  prefix,
		handler: handler,
	})
}

func (app *webServerApp) registerHTTPRoute(method string, path string, handler http.HandlerFunc) {
	if app == nil || handler == nil {
		return
	}

	app.registerLayer(method, path, false, func(request *webServerRequest, response *webServerResponse, _ func(error)) {
		handler(response, request.raw)
	})
}

func (app *webServerApp) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	if app == nil {
		http.NotFound(writer, request)
		return
	}

	if app.webSocketHandler != nil && webServerIsWebSocketUpgrade(request) {
		app.webSocketHandler.ServeHTTP(writer, request)
		return
	}

	webRequest := newWebServerRequest(request)
	webResponse := newWebServerResponse(writer, webRequest)
	defer webResponse.finalize()

	index := 0
	var dispatch func(error)
	dispatch = func(err error) {
		if webResponse.finished {
			return
		}

		if err != nil {
			log.Printf("[webserver] request handler error: %v", err)
			if !webResponse.HeadersSent() {
				webResponse.Header().Set("Content-Type", "application/json; charset=utf-8")
				webResponse.Status(http.StatusInternalServerError)
				webResponse.EndString(`{"success":false,"error":"Internal Server Error"}`)
			}
			return
		}

		for index < len(app.layers) {
			layer := app.layers[index]
			index++

			if layer.method != "" && layer.method != request.Method {
				continue
			}

			match := webServerMatchPath(layer.pattern, webRequest.Path(), layer.prefix)
			if !match.matched {
				continue
			}

			previousParams := webRequest.cloneParams()
			previousPathState := webRequest.clonePathState()
			webRequest.mergeParams(match.params)
			if layer.prefix {
				webRequest.setMountedPath(match.mountedPath)
			}
			layer.handler(webRequest, webResponse, func(nextErr error) {
				webRequest.setParams(previousParams)
				webRequest.setPathState(previousPathState)
				dispatch(nextErr)
			})
			return
		}

		if !webResponse.HeadersSent() && !webResponse.finished {
			http.NotFound(webResponse, request)
		}
	}

	dispatch(nil)
}

func (app *webServerApp) setWebSocketHandler(handler http.Handler) {
	if app == nil {
		return
	}

	app.webSocketHandler = handler
}

type webServerRequest struct {
	raw              *http.Request
	params           map[string]string
	pathOverridden   bool
	pathOverride     string
	urlOverride      string
	bodyMu           sync.Mutex
	rawBody          []byte
	rawBodyLoaded    bool
	parsedBody       any
	parsedBodyLoaded bool
	uploadedFile     any
	cookies          map[string]string
	cookiesLoaded    bool
	user             *webtypes.RequestUser
	csrfToken        *string
	closeMu          sync.Mutex
	closeCallbacks   []func()
	closeWatchOnce   sync.Once
}

func newWebServerRequest(raw *http.Request) *webServerRequest {
	return &webServerRequest{
		raw:            raw,
		params:         make(map[string]string),
		closeCallbacks: make([]func(), 0),
	}
}

func (request *webServerRequest) Path() string {
	if request == nil {
		return "/"
	}

	if request.pathOverridden {
		if strings.TrimSpace(request.pathOverride) == "" {
			return "/"
		}
		return request.pathOverride
	}

	if request.raw == nil || request.raw.URL == nil {
		return "/"
	}

	if request.raw.URL.Path == "" {
		return "/"
	}

	return request.raw.URL.Path
}

func (request *webServerRequest) URL() string {
	if request == nil {
		return "/"
	}

	if request.pathOverridden {
		if strings.TrimSpace(request.urlOverride) == "" {
			return request.Path()
		}
		return request.urlOverride
	}

	if request.raw == nil || request.raw.URL == nil {
		return "/"
	}

	if uri := request.raw.URL.RequestURI(); uri != "" {
		return uri
	}

	return request.Path()
}

func (request *webServerRequest) RawQuery() string {
	if request == nil || request.raw == nil || request.raw.URL == nil {
		return ""
	}

	return request.raw.URL.RawQuery
}

func (request *webServerRequest) Method() string {
	if request == nil || request.raw == nil {
		return ""
	}

	return request.raw.Method
}

func (request *webServerRequest) Header(name string) string {
	if request == nil || request.raw == nil {
		return ""
	}

	return request.raw.Header.Get(name)
}

func (request *webServerRequest) Headers() map[string]string {
	if request == nil || request.raw == nil {
		return map[string]string{}
	}

	headers := make(map[string]string, len(request.raw.Header))
	for key, values := range request.raw.Header {
		if len(values) == 0 {
			headers[key] = ""
			continue
		}
		headers[key] = values[0]
	}

	return headers
}

func (request *webServerRequest) HeaderMap() http.Header {
	if request == nil || request.raw == nil {
		return http.Header{}
	}

	return request.raw.Header
}

func (request *webServerRequest) Body() any {
	request.bodyMu.Lock()
	defer request.bodyMu.Unlock()

	if request.parsedBodyLoaded {
		return request.parsedBody
	}

	rawBody := request.ensureRawBodyLocked()
	contentType := strings.ToLower(request.Header("Content-Type"))

	switch {
	case len(rawBody) == 0:
		request.parsedBody = nil
	case strings.Contains(contentType, "application/json"):
		var parsed any
		if err := json.Unmarshal(rawBody, &parsed); err == nil {
			request.parsedBody = parsed
		} else {
			request.parsedBody = map[string]any{}
		}
	case strings.Contains(contentType, "application/x-www-form-urlencoded"):
		request.parsedBody = webServerParseFormEncodedBody(rawBody)
	default:
		var parsed any
		if err := json.Unmarshal(rawBody, &parsed); err == nil {
			request.parsedBody = parsed
		} else {
			request.parsedBody = string(rawBody)
		}
	}

	request.parsedBodyLoaded = true
	return request.parsedBody
}

func (request *webServerRequest) BodyValue(name string) any {
	body, ok := request.Body().(map[string]any)
	if !ok {
		return nil
	}

	return body[name]
}

func (request *webServerRequest) BodyReader() io.Reader {
	request.bodyMu.Lock()
	defer request.bodyMu.Unlock()

	rawBody := request.ensureRawBodyLocked()
	return bytes.NewReader(rawBody)
}

func (request *webServerRequest) QueryValue(name string) string {
	if request == nil || request.raw == nil || request.raw.URL == nil {
		return ""
	}

	return request.raw.URL.Query().Get(name)
}

func (request *webServerRequest) Param(name string) string {
	if request == nil {
		return ""
	}

	return request.params[name]
}

func (request *webServerRequest) UploadedFile() any {
	if request == nil {
		return nil
	}

	request.bodyMu.Lock()
	defer request.bodyMu.Unlock()

	return request.uploadedFile
}

func (request *webServerRequest) IP() string {
	if request == nil || request.raw == nil {
		return ""
	}

	forwardedFor := request.raw.Header.Get("X-Forwarded-For")
	if forwardedFor != "" {
		parts := strings.Split(forwardedFor, ",")
		if len(parts) > 0 {
			return strings.TrimSpace(parts[0])
		}
	}

	realIP := strings.TrimSpace(request.raw.Header.Get("X-Real-IP"))
	if realIP != "" {
		return realIP
	}

	return request.RemoteAddress()
}

func (request *webServerRequest) RemoteAddress() string {
	if request == nil || request.raw == nil {
		return ""
	}

	host, _, err := net.SplitHostPort(strings.TrimSpace(request.raw.RemoteAddr))
	if err == nil && host != "" {
		return host
	}

	return strings.TrimSpace(request.raw.RemoteAddr)
}

func (request *webServerRequest) User() *webtypes.RequestUser {
	if request == nil || request.user == nil {
		return nil
	}

	clone := *request.user
	return &clone
}

func (request *webServerRequest) SetUser(user webtypes.RequestUser) {
	if request == nil {
		return
	}

	clone := user
	request.user = &clone
}

func (request *webServerRequest) UserID() *string {
	user := request.User()
	if user == nil || user.ID == "" {
		return nil
	}

	userID := user.ID
	return &userID
}

func (request *webServerRequest) Cookies() map[string]string {
	if request == nil {
		return map[string]string{}
	}

	request.bodyMu.Lock()
	defer request.bodyMu.Unlock()

	if request.cookiesLoaded {
		return webServerCloneStringMap(request.cookies)
	}

	request.cookies = make(map[string]string)
	if request.raw != nil {
		for _, cookie := range request.raw.Cookies() {
			request.cookies[cookie.Name] = cookie.Value
		}
	}
	request.cookiesLoaded = true

	return webServerCloneStringMap(request.cookies)
}

func (request *webServerRequest) Cookie(name string) string {
	if request == nil {
		return ""
	}

	request.bodyMu.Lock()
	defer request.bodyMu.Unlock()

	if !request.cookiesLoaded {
		request.cookies = make(map[string]string)
		if request.raw != nil {
			for _, cookie := range request.raw.Cookies() {
				request.cookies[cookie.Name] = cookie.Value
			}
		}
		request.cookiesLoaded = true
	}

	return request.cookies[name]
}

func (request *webServerRequest) CSRFToken() *string {
	if request == nil {
		return nil
	}

	if request.csrfToken != nil {
		token := *request.csrfToken
		return &token
	}

	if existing := strings.TrimSpace(request.Cookie(webconfig.CSRF_COOKIE_NAME)); existing != "" {
		request.csrfToken = &existing
		token := existing
		return &token
	}

	token := webServerGenerateCSRFToken()
	if token == "" {
		return nil
	}

	request.csrfToken = &token
	return &token
}

func (request *webServerRequest) On(event string, callback func()) {
	if request == nil || callback == nil {
		return
	}

	if event != "close" || request.raw == nil {
		return
	}

	request.closeMu.Lock()
	request.closeCallbacks = append(request.closeCallbacks, callback)
	request.closeMu.Unlock()

	request.closeWatchOnce.Do(func() {
		go func() {
			<-request.raw.Context().Done()
			request.closeMu.Lock()
			callbacks := append([]func(){}, request.closeCallbacks...)
			request.closeMu.Unlock()
			for _, handler := range callbacks {
				handler()
			}
		}()
	})
}

func (request *webServerRequest) mergeParams(params map[string]string) {
	if request == nil || len(params) == 0 {
		return
	}

	if request.params == nil {
		request.params = make(map[string]string)
	}

	for key, value := range params {
		request.params[key] = value
	}
}

func (request *webServerRequest) setParams(params map[string]string) {
	if request == nil {
		return
	}

	request.params = params
}

func (request *webServerRequest) cloneParams() map[string]string {
	if request == nil || len(request.params) == 0 {
		return make(map[string]string)
	}

	return webServerCloneStringMap(request.params)
}

type webServerPathState struct {
	pathOverridden bool
	pathOverride   string
	urlOverride    string
}

func (request *webServerRequest) clonePathState() webServerPathState {
	if request == nil {
		return webServerPathState{}
	}

	return webServerPathState{
		pathOverridden: request.pathOverridden,
		pathOverride:   request.pathOverride,
		urlOverride:    request.urlOverride,
	}
}

func (request *webServerRequest) setPathState(state webServerPathState) {
	if request == nil {
		return
	}

	request.pathOverridden = state.pathOverridden
	request.pathOverride = state.pathOverride
	request.urlOverride = state.urlOverride
}

func (request *webServerRequest) setMountedPath(path string) {
	if request == nil {
		return
	}

	normalizedPath := path
	if strings.TrimSpace(normalizedPath) == "" {
		normalizedPath = "/"
	}
	if !strings.HasPrefix(normalizedPath, "/") {
		normalizedPath = "/" + normalizedPath
	}

	request.pathOverridden = true
	request.pathOverride = normalizedPath
	request.urlOverride = normalizedPath
	if rawQuery := request.RawQuery(); rawQuery != "" {
		request.urlOverride += "?" + rawQuery
	}
}

func (request *webServerRequest) setParsedBody(parsedBody any) {
	if request == nil {
		return
	}

	request.bodyMu.Lock()
	defer request.bodyMu.Unlock()

	request.parsedBody = parsedBody
	request.parsedBodyLoaded = true
}

func (request *webServerRequest) setUploadedFile(uploadedFile any) {
	if request == nil {
		return
	}

	request.bodyMu.Lock()
	defer request.bodyMu.Unlock()

	request.uploadedFile = uploadedFile
}

func (request *webServerRequest) ensureRawBodyLocked() []byte {
	if request.rawBodyLoaded {
		return request.rawBody
	}

	request.rawBodyLoaded = true
	request.rawBody = []byte{}
	if request.raw == nil || request.raw.Body == nil {
		return request.rawBody
	}

	rawBody, err := io.ReadAll(request.raw.Body)
	if err == nil {
		request.rawBody = rawBody
	}

	_ = request.raw.Body.Close()
	request.raw.Body = io.NopCloser(bytes.NewReader(request.rawBody))
	return request.rawBody
}

type webServerResponse struct {
	writer          http.ResponseWriter
	request         *webServerRequest
	statusCode      int
	finished        bool
	headersSent     bool
	locals          map[string]any
	finishCallbacks []func()
	finishOnce      sync.Once
}

func newWebServerResponse(writer http.ResponseWriter, request *webServerRequest) *webServerResponse {
	return &webServerResponse{
		writer:          writer,
		request:         request,
		statusCode:      http.StatusOK,
		locals:          make(map[string]any),
		finishCallbacks: make([]func(), 0),
	}
}

func (response *webServerResponse) Header() http.Header {
	if response == nil || response.writer == nil {
		return http.Header{}
	}

	return response.writer.Header()
}

func (response *webServerResponse) WriteHeader(statusCode int) {
	if response == nil || response.writer == nil || response.headersSent {
		return
	}

	response.statusCode = statusCode
	response.ensureCSRFState()
	response.writer.WriteHeader(statusCode)
	response.headersSent = true
}

func (response *webServerResponse) Write(body []byte) (int, error) {
	if response == nil || response.writer == nil {
		return 0, io.ErrClosedPipe
	}

	if !response.headersSent {
		response.WriteHeader(response.statusCode)
	}

	written, err := response.writer.Write(body)
	if err == nil {
		if flusher, ok := response.writer.(http.Flusher); ok {
			flusher.Flush()
		}
	}
	return written, err
}

func (response *webServerResponse) Status(code int) *webServerResponse {
	if response == nil {
		return nil
	}

	response.statusCode = code
	return response
}

func (response *webServerResponse) StatusCode() int {
	if response == nil {
		return http.StatusOK
	}

	return response.statusCode
}

func (response *webServerResponse) SetHeader(name string, value string) {
	if response == nil || response.headersSent {
		return
	}

	response.Header().Set(name, value)
}

func (response *webServerResponse) RemoveHeader(name string) {
	if response == nil || response.headersSent {
		return
	}

	response.Header().Del(name)
}

func (response *webServerResponse) HeaderValue(name string) string {
	if response == nil {
		return ""
	}

	return response.Header().Get(name)
}

func (response *webServerResponse) JSON(payload any) {
	if response == nil {
		return
	}

	if response.Header().Get("Content-Type") == "" {
		response.Header().Set("Content-Type", "application/json; charset=utf-8")
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		response.Status(http.StatusInternalServerError)
		response.EndString(`{"success":false,"error":"Failed to encode JSON response"}`)
		return
	}

	response.EndBytes(encoded)
}

func (response *webServerResponse) Send(payload string) {
	if response == nil {
		return
	}

	if response.Header().Get("Content-Type") == "" {
		if strings.HasPrefix(strings.TrimSpace(payload), "<!doctype html") ||
			strings.HasPrefix(strings.TrimSpace(payload), "<html") {
			response.Header().Set("Content-Type", "text/html; charset=utf-8")
		} else {
			response.Header().Set("Content-Type", "text/plain; charset=utf-8")
		}
	}

	response.EndString(payload)
}

func (response *webServerResponse) SendStatus(code int) {
	if response == nil {
		return
	}

	response.Status(code)
	response.EndString(http.StatusText(code))
}

func (response *webServerResponse) SendFile(filePath string, callback func(error)) {
	if response == nil || response.request == nil || response.request.raw == nil {
		if callback != nil {
			callback(io.ErrClosedPipe)
		}
		return
	}

	if _, err := os.Stat(filePath); err != nil {
		if callback != nil {
			callback(err)
		}
		return
	}

	http.ServeFile(response, response.request.raw, filePath)
	if callback != nil {
		callback(nil)
	}
}

func (response *webServerResponse) WriteString(data string) error {
	_, err := response.Write([]byte(data))
	return err
}

func (response *webServerResponse) WriteHead(statusCode int, headers http.Header) {
	if response == nil {
		return
	}

	for key, values := range headers {
		response.Header().Del(key)
		for _, value := range values {
			response.Header().Add(key, value)
		}
	}

	response.WriteHeader(statusCode)
}

func (response *webServerResponse) End() {
	if response == nil || response.finished {
		return
	}

	if !response.headersSent {
		response.WriteHeader(response.statusCode)
	}

	response.finished = true
}

func (response *webServerResponse) EndString(body string) {
	if response == nil || response.finished {
		return
	}

	_, _ = response.Write([]byte(body))
	response.finished = true
}

func (response *webServerResponse) EndBytes(body []byte) {
	if response == nil || response.finished {
		return
	}

	_, _ = response.Write(body)
	response.finished = true
}

func (response *webServerResponse) StreamFrom(reader io.Reader) error {
	if response == nil {
		return io.ErrClosedPipe
	}

	if !response.headersSent {
		response.WriteHeader(response.statusCode)
	}

	_, err := io.Copy(response, reader)
	if err == nil {
		response.finished = true
	}
	return err
}

func (response *webServerResponse) HeadersSent() bool {
	if response == nil {
		return false
	}

	return response.headersSent
}

func (response *webServerResponse) Destroy() {
	if response == nil || response.finished {
		return
	}

	response.finished = true
	if hijacker, ok := response.writer.(http.Hijacker); ok {
		connection, _, err := hijacker.Hijack()
		if err == nil {
			_ = connection.Close()
		}
	}
}

func (response *webServerResponse) On(event string, callback func()) {
	if response == nil || callback == nil || event != "finish" {
		return
	}

	response.finishCallbacks = append(response.finishCallbacks, callback)
}

func (response *webServerResponse) Locals() map[string]any {
	if response == nil {
		return nil
	}

	return response.locals
}

func (response *webServerResponse) finalize() {
	if response == nil {
		return
	}

	response.finishOnce.Do(func() {
		if !response.finished {
			response.finished = true
		}
		for _, callback := range response.finishCallbacks {
			callback()
		}
	})
}

func (response *webServerResponse) ensureCSRFState() {
	if response == nil || response.headersSent || response.request == nil {
		return
	}

	token := response.request.CSRFToken()
	if token == nil || *token == "" {
		return
	}

	if response.Header().Get(webconfig.CSRF_HEADER_NAME) == "" {
		response.Header().Set(webconfig.CSRF_HEADER_NAME, *token)
	}

	if existing := response.request.Cookie(webconfig.CSRF_COOKIE_NAME); existing == *token {
		return
	}

	http.SetCookie(response, &http.Cookie{
		Name:     webconfig.CSRF_COOKIE_NAME,
		Value:    *token,
		Path:     webconfig.SECURITY_CONFIG.CSRF.COOKIE_OPTIONS.Path,
		HttpOnly: webconfig.SECURITY_CONFIG.CSRF.COOKIE_OPTIONS.HttpOnly,
		Secure:   webconfig.SECURITY_CONFIG.CSRF.COOKIE_OPTIONS.Secure,
		SameSite: webServerSameSiteMode(webconfig.SECURITY_CONFIG.CSRF.COOKIE_OPTIONS.SameSite),
	})
}

func webServerSameSiteMode(value string) http.SameSite {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "lax":
		return http.SameSiteLaxMode
	case "none":
		return http.SameSiteNoneMode
	case "strict":
		return http.SameSiteStrictMode
	default:
		return http.SameSiteDefaultMode
	}
}

func webServerGenerateCSRFToken() string {
	bytesValue := make([]byte, webconfig.SECURITY_CONFIG.CSRF.TOKEN_LENGTH/2)
	if _, err := crand.Read(bytesValue); err != nil {
		return ""
	}

	return hex.EncodeToString(bytesValue)
}

func webServerCloneStringMap(source map[string]string) map[string]string {
	if len(source) == 0 {
		return make(map[string]string)
	}

	clone := make(map[string]string, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}

func webServerParseFormEncodedBody(rawBody []byte) map[string]any {
	values := make(map[string]any)
	pairs := strings.Split(string(rawBody), "&")
	for _, pair := range pairs {
		if pair == "" {
			continue
		}
		name, value, found := strings.Cut(pair, "=")
		if !found {
			values[name] = ""
			continue
		}
		values[name] = value
	}
	return values
}

func webServerMatchPath(pattern string, actualPath string, prefix bool) webServerPathMatch {
	if pattern == "" {
		return webServerPathMatch{
			params:      map[string]string{},
			matched:     true,
			mountedPath: webServerNormalizeMountedPath(actualPath),
		}
	}

	patternParts := webServerSplitPath(pattern)
	actualParts := webServerSplitPath(actualPath)
	params := make(map[string]string)
	consumedParts := len(patternParts)

	for index := 0; index < len(patternParts); index++ {
		part := patternParts[index]

		if part == "*" {
			consumedParts = index
			return webServerPathMatch{
				params:      params,
				matched:     true,
				mountedPath: webServerBuildMountedPath(actualParts, consumedParts),
			}
		}

		if index >= len(actualParts) {
			return webServerPathMatch{matched: false}
		}

		if strings.HasPrefix(part, ":") {
			params[strings.TrimPrefix(part, ":")] = actualParts[index]
			continue
		}

		if part != actualParts[index] {
			return webServerPathMatch{matched: false}
		}
	}

	if !prefix && len(patternParts) != len(actualParts) {
		return webServerPathMatch{matched: false}
	}

	return webServerPathMatch{
		params:      params,
		matched:     true,
		mountedPath: webServerBuildMountedPath(actualParts, consumedParts),
	}
}

func webServerSplitPath(path string) []string {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		return []string{}
	}

	return strings.Split(trimmed, "/")
}

func webServerBuildMountedPath(actualParts []string, consumedParts int) string {
	if consumedParts < 0 {
		consumedParts = 0
	}
	if consumedParts >= len(actualParts) {
		return "/"
	}

	return "/" + strings.Join(actualParts[consumedParts:], "/")
}

func webServerNormalizeMountedPath(path string) string {
	if strings.TrimSpace(path) == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		return "/" + path
	}
	return path
}

type WebSocketServerLike interface {
	Close() error
}

type webServerNoopWebSocketServer struct{}

func (webServerNoopWebSocketServer) Close() error {
	return nil
}

type WebServerInstance struct {
	Server      *http.Server
	WSS         WebSocketServerLike
	Port        int
	AllowRemote bool
}

func (instance *WebServerInstance) ActualPort() int {
	if instance == nil {
		return 0
	}

	return instance.Port
}

func (instance *WebServerInstance) WebSocketClients() []interface{ Terminate() } {
	if instance == nil {
		return nil
	}

	clientsProvider, ok := instance.WSS.(interface {
		Clients() []interface{ Terminate() }
	})
	if !ok {
		return nil
	}

	return clientsProvider.Clients()
}

func (instance *WebServerInstance) CloseWebSocket() {
	if instance == nil || instance.WSS == nil {
		return
	}

	_ = instance.WSS.Close()
}

func (instance *WebServerInstance) CloseHTTP(done func()) {
	if instance == nil || instance.Server == nil {
		if done != nil {
			done()
		}
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		if err := instance.Server.Shutdown(ctx); err != nil {
			log.Printf("[server] HTTP shutdown error: %v", err)
		}

		if done != nil {
			done()
		}
	}()
}

type WebServerRuntime struct {
	SetupBasicMiddleware     func(app *webServerApp)
	SetupCors                func(app *webServerApp, port int, allowRemote bool)
	RegisterAuthRoutes       func(app *webServerApp)
	RegisterApiRoutes        func(app *webServerApp)
	RegisterStaticRoutes     func(app *webServerApp)
	SetupErrorHandler        func(app *webServerApp)
	InitWebAdapter           func(wss WebSocketServerLike)
	NewWebSocketServer       func(server *http.Server) WebSocketServerLike
	GenerateQRLoginURLDirect func(port int, allowRemote bool) webServerQRLoginURL
	LoadQRCodeTerminal       func() QRCodeTerminal
	GetSystemUser            func() (*webServerAuthUser, error)
	FindByUsername           func(username string) *webServerAuthUser
	GenerateRandomPassword   func() string
	HashPassword             func(password string) string
	UpdatePassword           func(userID string, passwordHash string) error
	SetSystemUserCredentials func(username string, passwordHash string) error
	CreateUser               func(username string, passwordHash string) (*webServerAuthUser, error)
}

var (
	webServerRuntimeMu sync.RWMutex
	webServerRuntime   WebServerRuntime
)

func RegisterWebServerRuntime(runtime WebServerRuntime) {
	webServerRuntimeMu.Lock()
	webServerRuntime = runtime
	webServerRuntimeMu.Unlock()
}

func currentWebServerRuntime() WebServerRuntime {
	webServerRuntimeMu.RLock()
	defer webServerRuntimeMu.RUnlock()
	return webServerRuntime
}

func loadQRCodeTerminal() QRCodeTerminal {
	runtime := currentWebServerRuntime()
	if runtime.LoadQRCodeTerminal != nil {
		return runtime.LoadQRCodeTerminal()
	}

	// TODO(refactor-go): Wire qrcode-terminal runtime registration.
	return nil
}

func GetInitialAdminPassword() *string {
	if initialAdminPassword == nil {
		return nil
	}

	value := *initialAdminPassword
	return &value
}

func ClearInitialAdminPassword() {
	initialAdminPassword = nil
}

func getLanIP() *string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}

	for _, iface := range interfaces {
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}

		for _, address := range addresses {
			var ip net.IP
			switch value := address.(type) {
			case *net.IPNet:
				ip = value.IP
			case *net.IPAddr:
				ip = value.IP
			}

			if ip == nil || ip.IsLoopback() {
				continue
			}

			ipv4 := ip.To4()
			if ipv4 == nil {
				continue
			}

			result := ipv4.String()
			return &result
		}
	}

	return nil
}

func getPublicIP() *string {
	isLinuxHeadless := runtime.GOOS == "linux" && os.Getenv("DISPLAY") == ""
	if !isLinuxHeadless {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	command := exec.CommandContext(ctx, "sh", "-c", webServerCurlCommand)
	output, err := command.Output()
	if err != nil {
		return nil
	}

	publicIP := strings.TrimSpace(string(output))
	if publicIP != "" && webServerIPv4Pattern.MatchString(publicIP) {
		return &publicIP
	}

	return nil
}

func getServerIP() *string {
	if publicIP := getPublicIP(); publicIP != nil {
		return publicIP
	}
	return getLanIP()
}

func initializeDefaultAdmin() (*webServerInitialCredentials, error) {
	runtime := currentWebServerRuntime()
	if runtime.GetSystemUser == nil ||
		runtime.FindByUsername == nil ||
		runtime.HashPassword == nil ||
		runtime.UpdatePassword == nil ||
		runtime.SetSystemUserCredentials == nil ||
		runtime.CreateUser == nil {
		// TODO(refactor-go): Wire AuthService and UserRepository runtime.
		return nil, nil
	}

	username := DEFAULT_ADMIN_USERNAME

	systemUser, err := runtime.GetSystemUser()
	if err != nil {
		return nil, err
	}
	existingAdmin := runtime.FindByUsername(username)

	password := webServerDefaultAdminPassword
	hashedPassword := runtime.HashPassword(password)
	if strings.TrimSpace(hashedPassword) == "" {
		return nil, errors.New("failed to hash default admin password")
	}

	if existingAdmin != nil {
		if err := runtime.UpdatePassword(existingAdmin.ID, hashedPassword); err != nil {
			return nil, err
		}
		initialAdminPassword = &password
		return &webServerInitialCredentials{Username: username, Password: password}, nil
	}

	if systemUser != nil {
		if err := runtime.SetSystemUserCredentials(username, hashedPassword); err != nil {
			return nil, err
		}
		initialAdminPassword = &password
		return &webServerInitialCredentials{Username: username, Password: password}, nil
	}

	if _, err := runtime.CreateUser(username, hashedPassword); err != nil {
		return nil, err
	}

	initialAdminPassword = &password
	return &webServerInitialCredentials{Username: username, Password: password}, nil
}

func displayInitialCredentials(
	credentials webServerInitialCredentials,
	localURL string,
	allowRemote bool,
	networkURL *string,
) {
	portText := localURL[strings.LastIndex(localURL, ":")+1:]
	port, _ := strconv.Atoi(portText)

	qrURL := ""
	runtime := currentWebServerRuntime()
	if runtime.GenerateQRLoginURLDirect != nil {
		qrURL = runtime.GenerateQRLoginURLDirect(port, allowRemote).QRURL
	} else {
		// TODO(refactor-go): Wire generateQRLoginUrlDirect from bridge/webuiQR.
	}

	fmt.Println("\n" + strings.Repeat("=", 70))
	fmt.Println("🎉 AionUI Web Server Started Successfully! / AionUI Web 服务器启动成功！")
	fmt.Println(strings.Repeat("=", 70))
	fmt.Printf("\n📍 Local URL / 本地地址:    %s\n", localURL)

	if allowRemote && networkURL != nil && *networkURL != localURL {
		fmt.Printf("📍 Network URL / 网络地址:  %s\n", *networkURL)
	}

	fmt.Println("\n📱 Scan QR Code to Login (expires in 5 mins) / 扫描二维码登录 (5分钟内有效)")
	qrcode := loadQRCodeTerminal()
	if qrcode != nil && qrURL != "" {
		qrOutput, err := qrcode.Generate(qrURL, true)
		if err == nil && strings.TrimSpace(qrOutput) != "" {
			fmt.Println(qrOutput)
		} else {
			fmt.Println("QRCode output disabled: qrcode-terminal is not installed.")
		}
	} else {
		fmt.Println("QRCode output disabled: qrcode-terminal is not installed.")
	}
	fmt.Printf("   QR URL: %s\n", qrURL)

	fmt.Println("\n🔐 Or Use Initial Admin Credentials / 或使用初始管理员凭证:")
	fmt.Printf("   Username / 用户名: %s\n", credentials.Username)
	fmt.Printf("   Password / 密码:   %s\n", credentials.Password)
	fmt.Println("\n⚠️  Please change the password after first login!")
	fmt.Println("⚠️  请在首次登录后修改密码！")
	fmt.Println(strings.Repeat("=", 70) + "\n")
}

func shouldRegisterBootstrapIndex(runtime WebServerRuntime) bool {
	return runtime.RegisterStaticRoutes == nil
}

func registerBootstrapIndexRoute(app *webServerApp) {
	if app == nil {
		return
	}

	app.Get("/", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/html; charset=utf-8")
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write([]byte(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>AionUI Go Bootstrap</title>
</head>
<body>
  <main>
    <h1>AionUI Go bootstrap server is running</h1>
    <p>Standalone startup is wired. Bridge providers and WebUI routes are not enabled in this bootstrap stage.</p>
    <p>Health check: <a href="/healthz">/healthz</a></p>
  </main>
</body>
</html>`))
	})

}

func registerHealthRoute(app *webServerApp) {
	if app == nil {
		return
	}

	app.Get("/healthz", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json; charset=utf-8")
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write([]byte(`{"status":"ok","mode":"standalone-bootstrap"}`))
	})
}

func StartWebServerWithInstance(port int, allowRemote ...bool) (*WebServerInstance, error) {
	resolvedAllowRemote := false
	if len(allowRemote) > 0 {
		resolvedAllowRemote = allowRemote[0]
	}

	runtimeServerConfig.SetServerConfig(port, resolvedAllowRemote)

	app := newWebServerApp()
	server := &http.Server{
		Addr:              fmt.Sprintf("%s:%d", chooseServerHost(resolvedAllowRemote), port),
		Handler:           app,
		ReadHeaderTimeout: 5 * time.Second,
	}

	runtime := currentWebServerRuntime()
	wss := WebSocketServerLike(webServerNoopWebSocketServer{})
	if runtime.NewWebSocketServer != nil {
		wss = runtime.NewWebSocketServer(server)
	}

	registerHealthRoute(app)
	if shouldRegisterBootstrapIndex(runtime) {
		registerBootstrapIndexRoute(app)
	}

	initialCredentials, err := initializeDefaultAdmin()
	if err != nil {
		fmt.Println("❌ Failed to initialize default admin account:", err)
		fmt.Println("❌ 初始化默认管理员账户失败:", err)
		initialCredentials = nil
	}

	if runtime.SetupBasicMiddleware != nil {
		runtime.SetupBasicMiddleware(app)
	}
	if runtime.SetupCors != nil {
		runtime.SetupCors(app, port, resolvedAllowRemote)
	}
	if runtime.RegisterAuthRoutes != nil {
		runtime.RegisterAuthRoutes(app)
	}
	if runtime.RegisterApiRoutes != nil {
		runtime.RegisterApiRoutes(app)
	}
	if runtime.RegisterStaticRoutes != nil {
		runtime.RegisterStaticRoutes(app)
	}
	if runtime.SetupErrorHandler != nil {
		runtime.SetupErrorHandler(app)
	}

	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		if isAddressInUseError(err) {
			nextPort := port + 1
			maxPort := runtimeServerConfig.DefaultPort() + webServerPortRetrySpan
			if nextPort <= maxPort {
				fmt.Printf(
					"⚠️ Port %d is in use, trying %d... / 端口 %d 已被占用，尝试 %d...\n",
					port,
					nextPort,
					port,
					nextPort,
				)
				return StartWebServerWithInstance(nextPort, resolvedAllowRemote)
			}

			finalErr := fmt.Errorf(
				"ports %d-%d all in use",
				runtimeServerConfig.DefaultPort(),
				maxPort,
			)
			fmt.Printf(
				"❌ Ports %d-%d all in use / 端口全部被占用\n",
				runtimeServerConfig.DefaultPort(),
				maxPort,
			)
			return nil, finalErr
		}

		fmt.Println("❌ Server error / 服务器错误:", err)
		return nil, err
	}

	go func() {
		if serveErr := server.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			log.Printf("❌ Server error / 服务器错误: %v", serveErr)
		}
	}()

	localURL := fmt.Sprintf("http://localhost:%d", port)
	serverIP := getServerIP()
	displayURL := localURL
	if serverIP != nil {
		displayURL = fmt.Sprintf("http://%s:%d", *serverIP, port)
	}

	if initialCredentials != nil {
		displayInitialCredentials(*initialCredentials, localURL, resolvedAllowRemote, &displayURL)
	} else {
		if resolvedAllowRemote && serverIP != nil && *serverIP != "localhost" {
			fmt.Printf("\n   🚀 Local access / 本地访问: %s\n", localURL)
			fmt.Printf("   🚀 Network access / 网络访问: %s\n\n", displayURL)
		} else {
			fmt.Printf("\n   🚀 WebUI started / WebUI 已启动: %s\n\n", localURL)
		}
	}

	if runtime.InitWebAdapter != nil {
		runtime.InitWebAdapter(wss)
	}

	return &WebServerInstance{
		Server:      server,
		WSS:         wss,
		Port:        port,
		AllowRemote: resolvedAllowRemote,
	}, nil
}

func StartWebServer(port int, allowRemote ...bool) error {
	_, err := StartWebServerWithInstance(port, allowRemote...)
	return err
}

func chooseServerHost(allowRemote bool) string {
	if allowRemote {
		return runtimeServerConfig.RemoteHost()
	}
	return runtimeServerConfig.DefaultHost()
}

func isAddressInUseError(err error) bool {
	if err == nil {
		return false
	}

	if errors.Is(err, syscall.EADDRINUSE) {
		return true
	}

	var opError *net.OpError
	if errors.As(err, &opError) {
		return errors.Is(opError.Err, syscall.EADDRINUSE)
	}

	return false
}

func webServerIsWebSocketUpgrade(request *http.Request) bool {
	if request == nil {
		return false
	}

	return strings.EqualFold(request.Header.Get("Upgrade"), "websocket") &&
		strings.Contains(strings.ToLower(request.Header.Get("Connection")), "upgrade")
}
