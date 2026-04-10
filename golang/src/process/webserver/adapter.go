/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package webserver

import (
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	gorillawebsocket "github.com/gorilla/websocket"

	"ditto-golang/src/common/adapter"
	commontypes "ditto-golang/src/common/types"
	processbridge "ditto-golang/src/process/bridge"
	processbridgeservices "ditto-golang/src/process/bridge/services"
	processextensions "ditto-golang/src/process/extensions"
	processdatabase "ditto-golang/src/process/services/database"
	authmiddleware "ditto-golang/src/process/webserver/auth/middleware"
	authrepository "ditto-golang/src/process/webserver/auth/repository"
	authservice "ditto-golang/src/process/webserver/auth/service"
	webmiddleware "ditto-golang/src/process/webserver/middleware"
	"ditto-golang/src/process/webserver/routes"
	webtypes "ditto-golang/src/process/webserver/types"
	processwebsocket "ditto-golang/src/process/webserver/websocket"
)

// TODO(refactor-go): Replace the runtime abstractions below with the concrete
// Go mirrors of the following files once they are migrated:
// - src/common/adapter/registry.ts (registerWebSocketBroadcaster, getBridgeEmitter)
// - src/process/webserver/websocket/WebSocketManager.ts (WebSocketManager class)
//
// This file intentionally mirrors the TS control flow and keeps only the
// direct dependency edges. Missing external behavior is wired through the
// runtime registration point below instead of being shimmed locally here.

// unregisterBroadcaster stores the unregister function for cleanup when server stops.
var unregisterBroadcaster adapter.Unregister

// wsManagerInstance is the module-level reference so cleanupWebAdapter can destroy
// the heartbeat timer, which would otherwise keep the event loop alive after shutdown.
var wsManagerInstance *processwebsocket.WebSocketManager

// WebSocketUpgrader mirrors the WebSocketServer/upgrader type from the TS source.
// TODO(refactor-go): This should be provided by the actual WebSocket implementation.
type WebSocketUpgrader interface {
	// Upgrade upgrades an HTTP connection to WebSocket
	Upgrade(w http.ResponseWriter, r *http.Request, responseHeader http.Header) (processwebsocket.WebSocketConn, error)
}

type webSocketManagerProvider interface {
	Manager() *processwebsocket.WebSocketManager
}

type standaloneWebSocketServer struct {
	upgrader gorillawebsocket.Upgrader
	manager  *processwebsocket.WebSocketManager
}

func init() {
	routes.RegisterAPIRoutesRuntime(routes.APIRoutesRuntime{
		APIRateLimiter: apiRoutesWrapWebtypesMiddleware(webmiddleware.APIRateLimiter.Handler),
		DirectoryAPI:   newDirectoryAPIHandler("/api/directory"),
		ValidateToken: func(options *routes.APIRoutesValidateTokenOptions) routes.APIRoutesRequestHandler {
			validateOptions := &authmiddleware.ValidateTokenOptions{}
			if options != nil {
				validateOptions.ResponseType = options.ResponseType
			}

			return apiRoutesWrapWebtypesMiddleware(
				authmiddleware.TokenMiddleware.ValidateToken(validateOptions),
			)
		},
		UploadSingle: createAPIRoutesUploadSingleMiddleware,
		GetDatabase: func() (routes.APIRoutesDatabase, error) {
			database, err := processdatabase.GetDatabase()
			if err != nil {
				return nil, err
			}

			return apiRoutesDatabaseAdapter{database: database}, nil
		},
		GetExtensionRegistry: func() routes.APIRoutesExtensionRegistry {
			return apiRoutesExtensionRegistryAdapter{registry: processextensions.GetInstance()}
		},
		LoadRouteModule: func(routeEntry string) (any, error) {
			return nil, fmt.Errorf(
				"TODO(refactor-go): extension route module loader not wired for %s",
				routeEntry,
			)
		},
		SpeechToTextTranscribe: func(input routes.APIRoutesTranscriptionInput) (any, error) {
			return processbridgeservices.Transcribe(adapter.SpeechToTextRequest{
				AudioBuffer:  commontypes.SpeechToTextByteBuffer(append([]byte(nil), input.AudioBuffer...)),
				FileName:     input.FileName,
				LanguageHint: input.LanguageHint,
				MimeType:     input.MimeType,
			})
		},
		IsActivePreviewPort:     processbridge.IsActivePreviewPort,
		IsActiveOfficeWatchPort: processbridge.IsActiveOfficeWatchPort,
		RegisterWeixinLoginRoutes: func(
			app routes.APIRoutesApp,
			validateApiAccess routes.APIRoutesRequestHandler,
		) {
			routes.RegisterWeixinLoginRoutes(
				apiRoutesWeixinAppAdapter{app: app},
				apiRoutesWrapWeixinValidateHandler(validateApiAccess),
			)
		},
	})

	RegisterWebServerRuntime(WebServerRuntime{
		SetupBasicMiddleware: func(app *webServerApp) {
			SetupBasicMiddleware(expressAppAdapter{app: app})
		},
		SetupCors: func(app *webServerApp, port int, allowRemote bool) {
			SetupCors(expressAppAdapter{app: app}, port, allowRemote)
		},
		RegisterAuthRoutes: func(app *webServerApp) {
			routes.RegisterAuthRoutes(authRoutesAppAdapter{app: app})
		},
		RegisterApiRoutes: func(app *webServerApp) {
			routes.RegisterApiRoutes(apiRoutesAppAdapter{app: app})
		},
		RegisterStaticRoutes: func(app *webServerApp) {
			routes.RegisterStaticRoutes(staticRoutesAppAdapter{app: app})
		},
		SetupErrorHandler: func(app *webServerApp) {
			SetupErrorHandler(expressAppAdapter{app: app})
		},
		NewWebSocketServer: func(server *http.Server) WebSocketServerLike {
			return newStandaloneWebSocketServer(server)
		},
		InitWebAdapter: func(wss WebSocketServerLike) {
			upgrader, ok := wss.(processwebsocket.WebSocketUpgrader)
			if !ok {
				return
			}

			InitWebAdapter(upgrader)
		},
		GenerateQRLoginURLDirect: func(port int, allowRemote bool) webServerQRLoginURL {
			result := processbridge.GenerateQRLoginURLDirect(port, allowRemote)
			return webServerQRLoginURL{QRURL: result.QRURL}
		},
		GetSystemUser: func() (*webServerAuthUser, error) {
			user, err := authrepository.UserRepository.GetSystemUser()
			return mapWebServerAuthUser(user), err
		},
		FindByUsername: func(username string) *webServerAuthUser {
			return mapWebServerAuthUser(authrepository.UserRepository.FindByUsername(username))
		},
		GenerateRandomPassword: authservice.GenerateRandomPassword,
		HashPassword:           authservice.HashPassword,
		UpdatePassword: func(userID string, passwordHash string) error {
			return authrepository.UserRepository.UpdatePassword(userID, passwordHash)
		},
		SetSystemUserCredentials: func(username string, passwordHash string) error {
			return authrepository.UserRepository.SetSystemUserCredentials(username, passwordHash)
		},
		CreateUser: func(username string, passwordHash string) (*webServerAuthUser, error) {
			user, err := authrepository.UserRepository.CreateUser(username, passwordHash)
			return mapWebServerAuthUser(user), err
		},
	})
}

type expressAppAdapter struct {
	app *webServerApp
}

func (adapter expressAppAdapter) Use(handlers ...webtypes.RequestHandler) {
	for _, handler := range handlers {
		adapter.app.registerLayer("", "", true, adaptExpressHandler(handler))
	}
}

func (adapter expressAppAdapter) Get(path string, handlers ...webtypes.RequestHandler) {
	adapter.registerMethod(http.MethodGet, path, false, handlers...)
}

func (adapter expressAppAdapter) Post(path string, handlers ...webtypes.RequestHandler) {
	adapter.registerMethod(http.MethodPost, path, false, handlers...)
}

func (adapter expressAppAdapter) Put(path string, handlers ...webtypes.RequestHandler) {
	adapter.registerMethod(http.MethodPut, path, false, handlers...)
}

func (adapter expressAppAdapter) Delete(path string, handlers ...webtypes.RequestHandler) {
	adapter.registerMethod(http.MethodDelete, path, false, handlers...)
}

func (adapter expressAppAdapter) Patch(path string, handlers ...webtypes.RequestHandler) {
	adapter.registerMethod(http.MethodPatch, path, false, handlers...)
}

func (adapter expressAppAdapter) registerMethod(
	method string,
	path string,
	prefix bool,
	handlers ...webtypes.RequestHandler,
) {
	for _, handler := range handlers {
		adapter.app.registerLayer(method, path, prefix, adaptExpressHandler(handler))
	}
}

func adaptExpressHandler(handler webtypes.RequestHandler) webServerLayerHandler {
	return func(request *webServerRequest, response *webServerResponse, next func(error)) {
		handler(
			expressRequestAdapter{request: request},
			expressResponseAdapter{response: response},
			func(err error) {
				next(err)
			},
		)
	}
}

type expressRequestAdapter struct {
	request *webServerRequest
}

func (adapter expressRequestAdapter) Path() string                { return adapter.request.Path() }
func (adapter expressRequestAdapter) URL() string                 { return adapter.request.URL() }
func (adapter expressRequestAdapter) Method() string              { return adapter.request.Method() }
func (adapter expressRequestAdapter) Header(name string) string   { return adapter.request.Header(name) }
func (adapter expressRequestAdapter) HeaderMap() http.Header      { return adapter.request.HeaderMap() }
func (adapter expressRequestAdapter) Body() any                   { return adapter.request.Body() }
func (adapter expressRequestAdapter) BodyReader() io.Reader       { return adapter.request.BodyReader() }
func (adapter expressRequestAdapter) IP() string                  { return adapter.request.IP() }
func (adapter expressRequestAdapter) RemoteAddress() string       { return adapter.request.RemoteAddress() }
func (adapter expressRequestAdapter) User() *webtypes.RequestUser { return adapter.request.User() }
func (adapter expressRequestAdapter) SetUser(user webtypes.RequestUser) {
	adapter.request.SetUser(user)
}
func (adapter expressRequestAdapter) UserID() *string            { return adapter.request.UserID() }
func (adapter expressRequestAdapter) Cookies() map[string]string { return adapter.request.Cookies() }
func (adapter expressRequestAdapter) Cookie(name string) string  { return adapter.request.Cookie(name) }
func (adapter expressRequestAdapter) CSRFToken() *string         { return adapter.request.CSRFToken() }
func (adapter expressRequestAdapter) On(event string, callback func()) {
	adapter.request.On(event, callback)
}

type expressResponseAdapter struct {
	response *webServerResponse
}

func (adapter expressResponseAdapter) SetHeader(name string, value string) {
	adapter.response.SetHeader(name, value)
}
func (adapter expressResponseAdapter) RemoveHeader(name string) { adapter.response.RemoveHeader(name) }
func (adapter expressResponseAdapter) Header(name string) string {
	return adapter.response.HeaderValue(name)
}
func (adapter expressResponseAdapter) Status(code int) webtypes.Response {
	adapter.response.Status(code)
	return adapter
}
func (adapter expressResponseAdapter) StatusCode() int     { return adapter.response.StatusCode() }
func (adapter expressResponseAdapter) JSON(payload any)    { adapter.response.JSON(payload) }
func (adapter expressResponseAdapter) Send(payload string) { adapter.response.Send(payload) }
func (adapter expressResponseAdapter) SendStatus(code int) { adapter.response.SendStatus(code) }
func (adapter expressResponseAdapter) SendFile(filePath string, callback func(error)) {
	adapter.response.SendFile(filePath, callback)
}
func (adapter expressResponseAdapter) Write(data string) error {
	return adapter.response.WriteString(data)
}
func (adapter expressResponseAdapter) WriteHead(statusCode int, headers http.Header) {
	adapter.response.WriteHead(statusCode, headers)
}
func (adapter expressResponseAdapter) End()                  { adapter.response.End() }
func (adapter expressResponseAdapter) EndString(body string) { adapter.response.EndString(body) }
func (adapter expressResponseAdapter) EndBytes(body []byte)  { adapter.response.EndBytes(body) }
func (adapter expressResponseAdapter) StreamFrom(reader io.Reader) error {
	return adapter.response.StreamFrom(reader)
}
func (adapter expressResponseAdapter) Pipe(writer io.Writer) error { return nil }
func (adapter expressResponseAdapter) HeadersSent() bool           { return adapter.response.HeadersSent() }
func (adapter expressResponseAdapter) Destroy()                    { adapter.response.Destroy() }
func (adapter expressResponseAdapter) On(event string, callback func()) {
	adapter.response.On(event, callback)
}
func (adapter expressResponseAdapter) Locals() map[string]any { return adapter.response.Locals() }

type apiRoutesAppAdapter struct {
	app *webServerApp
}

func (adapter apiRoutesAppAdapter) Use(args ...any) {
	path, handlers := apiRoutesParseUseArgs(args)
	for _, handler := range handlers {
		adapter.app.registerLayer("", path, true, adaptAPIRoutesHandler(handler))
	}
}

func (adapter apiRoutesAppAdapter) Get(path string, handlers ...routes.APIRoutesRequestHandler) {
	adapter.registerMethod(http.MethodGet, path, false, handlers...)
}

func (adapter apiRoutesAppAdapter) Post(path string, handlers ...routes.APIRoutesRequestHandler) {
	adapter.registerMethod(http.MethodPost, path, false, handlers...)
}

func (adapter apiRoutesAppAdapter) registerMethod(
	method string,
	path string,
	prefix bool,
	handlers ...routes.APIRoutesRequestHandler,
) {
	for _, handler := range handlers {
		adapter.app.registerLayer(method, path, prefix, adaptAPIRoutesHandler(handler))
	}
}

func apiRoutesParseUseArgs(args []any) (string, []routes.APIRoutesRequestHandler) {
	if len(args) == 0 {
		return "", nil
	}

	path := ""
	startIndex := 0
	if maybePath, ok := args[0].(string); ok {
		path = maybePath
		startIndex = 1
	}

	handlers := make([]routes.APIRoutesRequestHandler, 0, len(args)-startIndex)
	for _, arg := range args[startIndex:] {
		switch handler := arg.(type) {
		case routes.APIRoutesRequestHandler:
			handlers = append(handlers, handler)
		case func(routes.APIRoutesRequest, routes.APIRoutesResponse, routes.APIRoutesNextFunction):
			handlers = append(handlers, routes.APIRoutesRequestHandler(handler))
		default:
			panic(fmt.Sprintf("apiRoutesAppAdapter.Use expected APIRoutesRequestHandler, got %T", arg))
		}
	}

	return path, handlers
}

func adaptAPIRoutesHandler(handler routes.APIRoutesRequestHandler) webServerLayerHandler {
	return func(request *webServerRequest, response *webServerResponse, next func(error)) {
		handler(
			apiRoutesRequestAdapter{request: request},
			apiRoutesResponseAdapter{response: response},
			func(err error) {
				next(err)
			},
		)
	}
}

type apiRoutesRequestAdapter struct {
	request *webServerRequest
}

func (adapter apiRoutesRequestAdapter) Path() string     { return adapter.request.Path() }
func (adapter apiRoutesRequestAdapter) URL() string      { return adapter.request.URL() }
func (adapter apiRoutesRequestAdapter) RawQuery() string { return adapter.request.RawQuery() }
func (adapter apiRoutesRequestAdapter) Method() string   { return adapter.request.Method() }
func (adapter apiRoutesRequestAdapter) QueryValue(name string) string {
	return adapter.request.QueryValue(name)
}
func (adapter apiRoutesRequestAdapter) Param(name string) string { return adapter.request.Param(name) }
func (adapter apiRoutesRequestAdapter) HeaderMap() http.Header   { return adapter.request.HeaderMap() }
func (adapter apiRoutesRequestAdapter) BodyValue(name string) any {
	return adapter.request.BodyValue(name)
}
func (adapter apiRoutesRequestAdapter) UploadedFile() *routes.APIRoutesUploadedFile {
	uploadedFile, ok := adapter.request.UploadedFile().(*routes.APIRoutesUploadedFile)
	if !ok {
		return nil
	}

	return uploadedFile
}
func (adapter apiRoutesRequestAdapter) BodyReader() io.Reader { return adapter.request.BodyReader() }
func (adapter apiRoutesRequestAdapter) WebtypesRequest() webtypes.Request {
	return expressRequestAdapter{request: adapter.request}
}
func (adapter apiRoutesRequestAdapter) rawRequest() *webServerRequest { return adapter.request }

type apiRoutesResponseAdapter struct {
	response *webServerResponse
}

func (adapter apiRoutesResponseAdapter) SetHeader(name string, value string) {
	adapter.response.SetHeader(name, value)
}
func (adapter apiRoutesResponseAdapter) RemoveHeader(name string) {
	adapter.response.RemoveHeader(name)
}
func (adapter apiRoutesResponseAdapter) Status(code int) routes.APIRoutesResponse {
	adapter.response.Status(code)
	return adapter
}
func (adapter apiRoutesResponseAdapter) JSON(payload any) { adapter.response.JSON(payload) }
func (adapter apiRoutesResponseAdapter) Send(payload string) {
	adapter.response.Send(payload)
}
func (adapter apiRoutesResponseAdapter) SendFile(filePath string, callback func(error)) {
	adapter.response.SendFile(filePath, callback)
}
func (adapter apiRoutesResponseAdapter) WriteHead(statusCode int, headers http.Header) {
	adapter.response.WriteHead(statusCode, headers)
}
func (adapter apiRoutesResponseAdapter) EndString(body string) { adapter.response.EndString(body) }
func (adapter apiRoutesResponseAdapter) EndBytes(body []byte)  { adapter.response.EndBytes(body) }
func (adapter apiRoutesResponseAdapter) StreamFrom(reader io.Reader) error {
	return adapter.response.StreamFrom(reader)
}
func (adapter apiRoutesResponseAdapter) HeadersSent() bool { return adapter.response.HeadersSent() }
func (adapter apiRoutesResponseAdapter) Destroy()          { adapter.response.Destroy() }
func (adapter apiRoutesResponseAdapter) WebtypesResponse() webtypes.Response {
	return expressResponseAdapter{response: adapter.response}
}

func apiRoutesWrapWebtypesMiddleware(
	handler webtypes.RequestHandler,
) routes.APIRoutesRequestHandler {
	return func(
		req routes.APIRoutesRequest,
		res routes.APIRoutesResponse,
		next routes.APIRoutesNextFunction,
	) {
		requestProvider, requestOK := req.(interface {
			WebtypesRequest() webtypes.Request
		})
		responseProvider, responseOK := res.(interface {
			WebtypesResponse() webtypes.Response
		})
		if !requestOK || !responseOK {
			next(nil)
			return
		}

		handler(
			requestProvider.WebtypesRequest(),
			responseProvider.WebtypesResponse(),
			func(err error) {
				next(err)
			},
		)
	}
}

type apiRoutesUploadError struct {
	message string
	code    string
}

func (err apiRoutesUploadError) Error() string {
	return err.message
}

func (err apiRoutesUploadError) Code() string {
	return err.code
}

func createAPIRoutesUploadSingleMiddleware(
	field string,
	maxFileSize int64,
) routes.APIRoutesRequestHandler {
	return func(
		req routes.APIRoutesRequest,
		_ routes.APIRoutesResponse,
		next routes.APIRoutesNextFunction,
	) {
		requestProvider, ok := req.(interface {
			rawRequest() *webServerRequest
		})
		if !ok {
			next(errors.New("apiRoutes upload middleware requires webServerRequest"))
			return
		}

		if err := parseAPIRoutesSingleUpload(requestProvider.rawRequest(), field, maxFileSize); err != nil {
			next(err)
			return
		}

		next(nil)
	}
}

func parseAPIRoutesSingleUpload(
	request *webServerRequest,
	field string,
	maxFileSize int64,
) error {
	if request == nil || request.raw == nil {
		return errors.New("request is unavailable")
	}

	request.setUploadedFile(nil)

	if err := request.raw.ParseMultipartForm(maxFileSize); err != nil {
		if errors.Is(err, multipart.ErrMessageTooLarge) ||
			strings.Contains(strings.ToLower(err.Error()), "too large") {
			return apiRoutesUploadError{
				message: err.Error(),
				code:    "LIMIT_FILE_SIZE",
			}
		}

		return err
	}

	if request.raw.MultipartForm != nil {
		defer request.raw.MultipartForm.RemoveAll()
	}

	parsedBody := make(map[string]any)
	if request.raw.MultipartForm != nil {
		for key, values := range request.raw.MultipartForm.Value {
			if len(values) == 0 {
				parsedBody[key] = ""
				continue
			}

			parsedBody[key] = values[len(values)-1]
		}
	}
	request.setParsedBody(parsedBody)

	if request.raw.MultipartForm == nil {
		return nil
	}

	files := request.raw.MultipartForm.File[field]
	if len(files) == 0 || files[0] == nil {
		return nil
	}

	fileHeader := files[0]
	if fileHeader.Size > maxFileSize {
		return apiRoutesUploadError{
			message: "uploaded file exceeds size limit",
			code:    "LIMIT_FILE_SIZE",
		}
	}

	file, err := fileHeader.Open()
	if err != nil {
		return err
	}
	defer file.Close()

	buffer, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	if int64(len(buffer)) > maxFileSize {
		return apiRoutesUploadError{
			message: "uploaded file exceeds size limit",
			code:    "LIMIT_FILE_SIZE",
		}
	}

	request.setUploadedFile(&routes.APIRoutesUploadedFile{
		OriginalName: fileHeader.Filename,
		Buffer:       buffer,
		Size:         int64(len(buffer)),
		MimeType:     fileHeader.Header.Get("Content-Type"),
	})

	return nil
}

type apiRoutesDatabaseAdapter struct {
	database *processdatabase.AionUIDatabase
}

func (adapter apiRoutesDatabaseAdapter) GetConversation(
	conversationID string,
) routes.APIRoutesConversationQueryResult {
	if adapter.database == nil {
		message := "database is unavailable"
		return routes.APIRoutesConversationQueryResult{
			Success: false,
			Error:   &message,
		}
	}

	result := adapter.database.GetConversation(conversationID)
	return routes.APIRoutesConversationQueryResult{
		Success: result.Success,
		Data:    mapAPIRoutesConversationRecord(result.Data),
		Error:   result.Error,
	}
}

func mapAPIRoutesConversationRecord(
	conversation *processdatabase.TChatConversation,
) *routes.APIRoutesConversationRecord {
	if conversation == nil {
		return nil
	}

	record := &routes.APIRoutesConversationRecord{}
	extraValue, ok := (*conversation)["extra"]
	if !ok {
		return record
	}

	extraMap, ok := extraValue.(map[string]any)
	if !ok {
		return record
	}

	workspaceValue, ok := extraMap["workspace"].(string)
	if !ok || strings.TrimSpace(workspaceValue) == "" {
		return record
	}

	record.Extra = &routes.APIRoutesConversationExtra{
		Workspace: cloneStringPointer(workspaceValue),
	}
	return record
}

type apiRoutesExtensionRegistryAdapter struct {
	registry *processextensions.ExtensionRegistry
}

func (adapter apiRoutesExtensionRegistryAdapter) GetWebUIContributions() []routes.APIRoutesWebUIContribution {
	if adapter.registry == nil {
		return nil
	}

	contributions := adapter.registry.GetWebUIContributions()
	result := make([]routes.APIRoutesWebUIContribution, 0, len(contributions))
	for _, contribution := range contributions {
		result = append(result, routes.APIRoutesWebUIContribution{
			ExtensionName: contribution.ExtensionName,
			Directory:     contribution.Directory,
			Config: routes.APIRoutesWebUIConfig{
				APIRoutes:    mapAPIRoutesWebUIRoutes(contribution.Config.APIRoutes),
				StaticAssets: mapAPIRoutesStaticAssets(contribution.Config.StaticAssets),
			},
		})
	}

	return result
}

func (adapter apiRoutesExtensionRegistryAdapter) GetLoadedExtensions() []routes.APIRoutesLoadedExtension {
	if adapter.registry == nil {
		return nil
	}

	loadedExtensions := adapter.registry.GetLoadedExtensions()
	result := make([]routes.APIRoutesLoadedExtension, 0, len(loadedExtensions))
	for _, loadedExtension := range loadedExtensions {
		result = append(result, routes.APIRoutesLoadedExtension{
			Directory: loadedExtension.Directory,
		})
	}

	return result
}

func mapAPIRoutesWebUIRoutes(
	apiRoutes []processextensions.ExtApiRoute,
) []routes.APIRoutesWebUIRoute {
	result := make([]routes.APIRoutesWebUIRoute, 0, len(apiRoutes))
	for _, apiRoute := range apiRoutes {
		result = append(result, routes.APIRoutesWebUIRoute{
			Path:       apiRoute.Path,
			EntryPoint: apiRoute.EntryPoint,
			Auth:       cloneBoolPointer(apiRoute.Auth),
		})
	}

	return result
}

func mapAPIRoutesStaticAssets(
	staticAssets []processextensions.ExtStaticAsset,
) []routes.APIRoutesStaticAsset {
	result := make([]routes.APIRoutesStaticAsset, 0, len(staticAssets))
	for _, staticAsset := range staticAssets {
		result = append(result, routes.APIRoutesStaticAsset{
			URLPrefix: staticAsset.URLPrefix,
			Directory: staticAsset.Directory,
		})
	}

	return result
}

func cloneBoolPointer(value *bool) *bool {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}

func cloneStringPointer(value string) *string {
	cloned := value
	return &cloned
}

type directoryAPIHandlerRoute struct {
	method   string
	path     string
	handlers []DirectoryAPIHandler
}

type directoryAPIHandlerApp struct {
	mountPath string
	routes    []directoryAPIHandlerRoute
}

func newDirectoryAPIHandler(mountPath string) routes.APIRoutesRequestHandler {
	app := &directoryAPIHandlerApp{
		mountPath: mountPath,
		routes:    make([]directoryAPIHandlerRoute, 0),
	}
	RegisterDirectoryAPI(app)
	return app.handle
}

func (app *directoryAPIHandlerApp) Get(path string, handlers ...DirectoryAPIHandler) {
	app.register(http.MethodGet, path, handlers...)
}

func (app *directoryAPIHandlerApp) Post(path string, handlers ...DirectoryAPIHandler) {
	app.register(http.MethodPost, path, handlers...)
}

func (app *directoryAPIHandlerApp) register(
	method string,
	path string,
	handlers ...DirectoryAPIHandler,
) {
	if app == nil {
		return
	}

	relativePath := webServerTrimMountPath(path, app.mountPath)
	app.routes = append(app.routes, directoryAPIHandlerRoute{
		method:   method,
		path:     relativePath,
		handlers: handlers,
	})
}

func (app *directoryAPIHandlerApp) handle(
	req routes.APIRoutesRequest,
	res routes.APIRoutesResponse,
	next routes.APIRoutesNextFunction,
) {
	if app == nil {
		next(nil)
		return
	}

	for _, route := range app.routes {
		if route.method != "" && route.method != req.Method() {
			continue
		}

		match := webServerMatchPath(route.path, req.Path(), false)
		if !match.matched {
			continue
		}

		index := 0
		var dispatch func(error)
		dispatch = func(err error) {
			if err != nil {
				next(err)
				return
			}
			if index >= len(route.handlers) {
				return
			}

			handler := route.handlers[index]
			index++
			handler(
				directoryAPIRequestAdapter{request: req},
				directoryAPIResponseAdapter{response: res},
				dispatch,
			)
		}

		dispatch(nil)
		return
	}

	next(nil)
}

func webServerTrimMountPath(path string, mountPath string) string {
	normalizedPath := webServerNormalizeMountedPath(path)
	normalizedMountPath := webServerNormalizeMountedPath(mountPath)
	if normalizedMountPath == "/" {
		return normalizedPath
	}

	if normalizedPath == normalizedMountPath {
		return "/"
	}

	prefix := normalizedMountPath + "/"
	if strings.HasPrefix(normalizedPath, prefix) {
		return webServerNormalizeMountedPath(strings.TrimPrefix(normalizedPath, normalizedMountPath))
	}

	return normalizedPath
}

type directoryAPIRequestAdapter struct {
	request routes.APIRoutesRequest
}

func (adapter directoryAPIRequestAdapter) QueryValue(name string) string {
	return adapter.request.QueryValue(name)
}

func (adapter directoryAPIRequestAdapter) BodyValue(name string) any {
	return adapter.request.BodyValue(name)
}

type directoryAPIResponseAdapter struct {
	response routes.APIRoutesResponse
}

func (adapter directoryAPIResponseAdapter) Status(code int) DirectoryAPIResponse {
	adapter.response.Status(code)
	return adapter
}

func (adapter directoryAPIResponseAdapter) JSON(payload any) {
	adapter.response.JSON(payload)
}

type apiRoutesWeixinAppAdapter struct {
	app routes.APIRoutesApp
}

func (adapter apiRoutesWeixinAppAdapter) Get(
	path string,
	handlers ...routes.WeixinLoginRoutesRequestHandler,
) {
	adaptedHandlers := make([]routes.APIRoutesRequestHandler, 0, len(handlers))
	for _, handler := range handlers {
		currentHandler := handler
		adaptedHandlers = append(adaptedHandlers, func(
			req routes.APIRoutesRequest,
			res routes.APIRoutesResponse,
			next routes.APIRoutesNextFunction,
		) {
			currentHandler(
				apiRoutesWeixinRequestAdapter{request: req},
				apiRoutesWeixinResponseAdapter{response: res},
				func(err error) {
					next(err)
				},
			)
		})
	}

	adapter.app.Get(path, adaptedHandlers...)
}

func apiRoutesWrapWeixinValidateHandler(
	handler routes.APIRoutesRequestHandler,
) routes.WeixinLoginRoutesRequestHandler {
	return func(
		req routes.WeixinLoginRoutesRequest,
		res routes.WeixinLoginRoutesResponse,
		next routes.WeixinLoginRoutesNextFunction,
	) {
		requestProvider, requestOK := req.(interface {
			APIRoutesRequest() routes.APIRoutesRequest
		})
		responseProvider, responseOK := res.(interface {
			APIRoutesResponse() routes.APIRoutesResponse
		})
		if !requestOK || !responseOK {
			next(nil)
			return
		}

		handler(
			requestProvider.APIRoutesRequest(),
			responseProvider.APIRoutesResponse(),
			func(err error) {
				next(err)
			},
		)
	}
}

type apiRoutesWeixinRequestAdapter struct {
	request routes.APIRoutesRequest
}

func (adapter apiRoutesWeixinRequestAdapter) On(event string, callback func()) {
	requestProvider, ok := adapter.request.(interface {
		WebtypesRequest() webtypes.Request
	})
	if !ok {
		return
	}

	requestProvider.WebtypesRequest().On(event, callback)
}

func (adapter apiRoutesWeixinRequestAdapter) APIRoutesRequest() routes.APIRoutesRequest {
	return adapter.request
}

type apiRoutesWeixinResponseAdapter struct {
	response routes.APIRoutesResponse
}

func (adapter apiRoutesWeixinResponseAdapter) SetHeader(name string, value string) {
	adapter.response.SetHeader(name, value)
}

func (adapter apiRoutesWeixinResponseAdapter) Write(data string) error {
	responseProvider, ok := adapter.response.(interface {
		WebtypesResponse() webtypes.Response
	})
	if !ok {
		return nil
	}

	return responseProvider.WebtypesResponse().Write(data)
}

func (adapter apiRoutesWeixinResponseAdapter) End() {
	responseProvider, ok := adapter.response.(interface {
		WebtypesResponse() webtypes.Response
	})
	if !ok {
		return
	}

	responseProvider.WebtypesResponse().End()
}

func (adapter apiRoutesWeixinResponseAdapter) Status(code int) routes.WeixinLoginRoutesResponse {
	adapter.response.Status(code)
	return adapter
}

func (adapter apiRoutesWeixinResponseAdapter) Send(data string) {
	adapter.response.Send(data)
}

func (adapter apiRoutesWeixinResponseAdapter) APIRoutesResponse() routes.APIRoutesResponse {
	return adapter.response
}

type authRoutesAppAdapter struct {
	app *webServerApp
}

func (adapter authRoutesAppAdapter) Get(path string, handlers ...routes.AuthRoutesRequestHandler) {
	adapter.registerMethod(http.MethodGet, path, handlers...)
}

func (adapter authRoutesAppAdapter) Post(path string, handlers ...routes.AuthRoutesRequestHandler) {
	adapter.registerMethod(http.MethodPost, path, handlers...)
}

func (adapter authRoutesAppAdapter) registerMethod(
	method string,
	path string,
	handlers ...routes.AuthRoutesRequestHandler,
) {
	for _, handler := range handlers {
		adapter.app.registerLayer(method, path, false, func(request *webServerRequest, response *webServerResponse, next func(error)) {
			handler(
				authRoutesRequestAdapter{request: request},
				authRoutesResponseAdapter{response: response},
				func(err error) {
					next(err)
				},
			)
		})
	}
}

type authRoutesRequestAdapter struct {
	request *webServerRequest
}

func (adapter authRoutesRequestAdapter) Body() any       { return adapter.request.Body() }
func (adapter authRoutesRequestAdapter) UserID() *string { return adapter.request.UserID() }
func (adapter authRoutesRequestAdapter) IP() string      { return adapter.request.IP() }
func (adapter authRoutesRequestAdapter) RemoteAddress() string {
	return adapter.request.RemoteAddress()
}
func (adapter authRoutesRequestAdapter) WebtypesRequest() webtypes.Request {
	return expressRequestAdapter{request: adapter.request}
}

type authRoutesResponseAdapter struct {
	response *webServerResponse
}

func (adapter authRoutesResponseAdapter) Status(code int) routes.AuthRoutesResponse {
	adapter.response.Status(code)
	return adapter
}

func (adapter authRoutesResponseAdapter) JSON(payload any)    { adapter.response.JSON(payload) }
func (adapter authRoutesResponseAdapter) Send(payload string) { adapter.response.Send(payload) }
func (adapter authRoutesResponseAdapter) SetCookie(name string, value string, options routes.CookieOptions) {
	cookie := &http.Cookie{
		Name:     name,
		Value:    value,
		HttpOnly: options.HTTPOnly,
		Secure:   options.Secure,
		SameSite: webServerSameSiteMode(options.SameSite),
		Path:     "/",
	}

	if options.MaxAge > 0 {
		cookie.MaxAge = int(options.MaxAge / 1000)
	}

	http.SetCookie(adapter.response, cookie)
}

func (adapter authRoutesResponseAdapter) ClearCookie(name string) {
	http.SetCookie(adapter.response, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
	})
}

func (adapter authRoutesResponseAdapter) WebtypesResponse() webtypes.Response {
	return expressResponseAdapter{response: adapter.response}
}

type staticRoutesAppAdapter struct {
	app *webServerApp
}

func (adapter staticRoutesAppAdapter) Get(path string, handlers ...routes.StaticRoutesRequestHandler) {
	for _, handler := range handlers {
		adapter.app.registerLayer(http.MethodGet, path, false, func(request *webServerRequest, response *webServerResponse, next func(error)) {
			handler(
				staticRoutesRequestAdapter{request: request},
				staticRoutesResponseAdapter{response: response},
				func(err error) {
					next(err)
				},
			)
		})
	}
}

func (adapter staticRoutesAppAdapter) Use(handlers ...routes.StaticRoutesRequestHandler) {
	for _, handler := range handlers {
		adapter.app.registerLayer("", "", true, func(request *webServerRequest, response *webServerResponse, next func(error)) {
			handler(
				staticRoutesRequestAdapter{request: request},
				staticRoutesResponseAdapter{response: response},
				func(err error) {
					next(err)
				},
			)
		})
	}
}

type staticRoutesRequestAdapter struct {
	request *webServerRequest
}

func (adapter staticRoutesRequestAdapter) URL() string    { return adapter.request.URL() }
func (adapter staticRoutesRequestAdapter) Method() string { return adapter.request.Method() }
func (adapter staticRoutesRequestAdapter) Header(name string) string {
	return adapter.request.Header(name)
}
func (adapter staticRoutesRequestAdapter) Headers() map[string]string {
	return adapter.request.Headers()
}
func (adapter staticRoutesRequestAdapter) BodyReader() io.Reader { return adapter.request.BodyReader() }

type staticRoutesResponseAdapter struct {
	response *webServerResponse
}

func (adapter staticRoutesResponseAdapter) SetHeader(name string, value string) {
	adapter.response.SetHeader(name, value)
}

func (adapter staticRoutesResponseAdapter) RemoveHeader(name string) {
	adapter.response.RemoveHeader(name)
}

func (adapter staticRoutesResponseAdapter) Status(code int) routes.StaticRoutesResponse {
	adapter.response.Status(code)
	return adapter
}

func (adapter staticRoutesResponseAdapter) Send(data string) { adapter.response.Send(data) }

func (adapter staticRoutesResponseAdapter) SendFile(filePath string) error {
	var sendErr error
	adapter.response.SendFile(filePath, func(err error) {
		sendErr = err
	})
	return sendErr
}

func (adapter staticRoutesResponseAdapter) Pipe(writer io.Writer) error { return nil }

func mapWebServerAuthUser(user *authrepository.AuthUser) *webServerAuthUser {
	if user == nil {
		return nil
	}

	return &webServerAuthUser{
		ID:           user.ID,
		Username:     user.Username,
		PasswordHash: user.PasswordHash,
		LastLogin:    user.LastLogin,
		JWTSecret:    user.JWTSecret,
	}
}

func newStandaloneWebSocketServer(server *http.Server) WebSocketServerLike {
	wsServer := &standaloneWebSocketServer{
		upgrader: gorillawebsocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 1024,
			CheckOrigin: func(_ *http.Request) bool {
				return true
			},
		},
	}
	wsServer.manager = processwebsocket.NewWebSocketManager(wsServer)
	wsServer.manager.Initialize()

	if app, ok := server.Handler.(*webServerApp); ok {
		app.setWebSocketHandler(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			conn, err := wsServer.Upgrade(writer, request, nil)
			if err != nil {
				log.Printf("[webserver] WebSocket upgrade failed: %v", err)
				return
			}

			wsServer.manager.HandleConnection(conn, request)
		}))
	}

	return wsServer
}

func (server *standaloneWebSocketServer) Upgrade(
	writer http.ResponseWriter,
	request *http.Request,
	responseHeader http.Header,
) (processwebsocket.WebSocketConn, error) {
	if server == nil {
		return nil, http.ErrServerClosed
	}

	return server.upgrader.Upgrade(writer, request, responseHeader)
}

func (server *standaloneWebSocketServer) Close() error {
	return nil
}

func (server *standaloneWebSocketServer) Manager() *processwebsocket.WebSocketManager {
	if server == nil {
		return nil
	}

	return server.manager
}

// InitWebAdapter initializes the Web adapter - establishing bridge communication
// between WebSocket and platform bridge.
//
// 注意：不再调用 bridge.adapter()，而是注册到主适配器
// Note: No longer calling bridge.adapter(), instead registering with main adapter
// 这样可以避免覆盖 Electron IPC 适配器
// This avoids overwriting the Electron IPC adapter
func InitWebAdapter(upgrader processwebsocket.WebSocketUpgrader) {
	var wsManager *processwebsocket.WebSocketManager
	if provider, ok := upgrader.(webSocketManagerProvider); ok {
		wsManager = provider.Manager()
	}
	if wsManager == nil {
		wsManager = processwebsocket.NewWebSocketManager(upgrader)
		wsManager.Initialize()
	}

	wsManagerInstance = wsManager

	// 注册 WebSocket 广播函数到主适配器
	// Register WebSocket broadcast function to main adapter
	unregisterBroadcaster = adapter.RegisterWebSocketBroadcaster(func(name string, data any) {
		wsManager.Broadcast(name, data)
	})

	// 设置 WebSocket 消息处理器，将消息转发到 bridge emitter
	// Setup WebSocket message handler to forward messages to bridge emitter
	wsManager.SetupConnectionHandler(func(name string, data any, _ws processwebsocket.WebSocketConn) {
		emitter := adapter.GetBridgeEmitter()
		if emitter != nil {
			emitter.Emit(name, data)
		} else {
			log.Printf("[adapter] Bridge emitter not set, message dropped: %s", name)
		}
	})
}

// CleanupWebAdapter cleans up the Web adapter (called when server stops).
func CleanupWebAdapter() {
	if unregisterBroadcaster != nil {
		unregisterBroadcaster()
		unregisterBroadcaster = nil
	}

	// Destroy the WebSocket manager to clear the heartbeat setInterval,
	// which would otherwise keep the event loop alive after shutdown.
	if wsManagerInstance != nil {
		wsManagerInstance.Destroy()
		wsManagerInstance = nil
	}
}
