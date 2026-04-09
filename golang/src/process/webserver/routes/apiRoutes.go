/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package routes

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	commonconfig "ditto-golang/src/common/config"
	processutils "ditto-golang/src/process/utils"
)

// TODO(refactor-go): Replace the runtime abstractions below with the concrete
// Go mirrors of the following files once they are migrated:
// - src/process/services/database/export.ts
// - src/process/extensions/ExtensionRegistry.ts
// - src/process/bridge/services/SpeechToTextService.ts
// - src/process/bridge/pptPreviewBridge.ts
// - src/process/bridge/officeWatchBridge.ts
// - src/process/webserver/auth/middleware/TokenMiddleware.ts
// - src/process/webserver/middleware/security.ts
// - src/process/webserver/directoryApi.ts
// - src/process/webserver/routes/weixinLoginRoutes.ts
// - express/multer runtime in golang/src/process/webserver/types/express.go
//
// This file intentionally mirrors the TS control flow and keeps only the
// direct dependency edges. Missing external behavior is wired through the
// runtime registration point below instead of being shimmed locally here.

const (
	apiRoutesMaxUploadSize         = int64(30 * 1024 * 1024)
	apiRoutesUploadLimitCode       = "LIMIT_FILE_SIZE"
	apiRoutesUploadFieldFile       = "file"
	apiRoutesUploadFieldAudio      = "audio"
	apiRoutesDefaultMimeType       = "application/octet-stream"
	apiRoutesUploadConfigKey       = "upload.saveToWorkspace"
	apiRoutesUploadsDirName        = "uploads"
	apiRoutesTempDirName           = "temp"
	apiRoutesTokenResponseTypeJSON = "json"
	apiRoutesProxyTimeout          = 30 * time.Second
)

var apiRoutesExtensionNamespacePattern = regexp.MustCompile(`(?i)^/ext-[a-z0-9-]+(?:/|$)`)

// APIRoutesNextFunction mirrors Express next(err?) callbacks used by this file.
type APIRoutesNextFunction func(error)

// APIRoutesRequestHandler mirrors the Express request handler shape used here.
type APIRoutesRequestHandler func(APIRoutesRequest, APIRoutesResponse, APIRoutesNextFunction)

// APIRoutesApp mirrors the minimal app/router surface consumed by this file.
type APIRoutesApp interface {
	Use(args ...any)
	Get(path string, handlers ...APIRoutesRequestHandler)
	Post(path string, handlers ...APIRoutesRequestHandler)
}

// APIRoutesRequest mirrors the minimal request surface consumed by this file.
type APIRoutesRequest interface {
	Path() string
	URL() string
	RawQuery() string
	Method() string
	QueryValue(name string) string
	Param(name string) string
	HeaderMap() http.Header
	BodyValue(name string) any
	UploadedFile() *APIRoutesUploadedFile
	BodyReader() io.Reader
}

// APIRoutesResponse mirrors the minimal response surface consumed by this file.
type APIRoutesResponse interface {
	SetHeader(name string, value string)
	RemoveHeader(name string)
	Status(code int) APIRoutesResponse
	JSON(payload any)
	Send(payload string)
	SendFile(filePath string, callback func(error))
	WriteHead(statusCode int, headers http.Header)
	EndString(body string)
	EndBytes(body []byte)
	StreamFrom(reader io.Reader) error
	HeadersSent() bool
	Destroy()
}

// APIRoutesUploadedFile mirrors req.file fields consumed by this file.
type APIRoutesUploadedFile struct {
	OriginalName string `json:"originalName"`
	Buffer       []byte `json:"buffer"`
	Size         int64  `json:"size"`
	MimeType     string `json:"mimeType"`
}

// APIRoutesValidateTokenOptions mirrors TokenMiddleware.validateToken options.
type APIRoutesValidateTokenOptions struct {
	ResponseType string `json:"responseType,omitempty"`
}

// APIRoutesTranscriptionInput mirrors SpeechToTextService.transcribe input.
type APIRoutesTranscriptionInput struct {
	AudioBuffer  []byte  `json:"audioBuffer"`
	FileName     string  `json:"fileName"`
	LanguageHint *string `json:"languageHint,omitempty"`
	MimeType     string  `json:"mimeType"`
}

// APIRoutesConversationExtra mirrors the nested extra.workspace shape consumed
// by resolveUploadWorkspace().
type APIRoutesConversationExtra struct {
	Workspace *string `json:"workspace,omitempty"`
}

// APIRoutesConversationRecord mirrors the DB row shape consumed here.
type APIRoutesConversationRecord struct {
	Extra *APIRoutesConversationExtra `json:"extra,omitempty"`
}

// APIRoutesConversationQueryResult mirrors getConversation()'s result shape.
type APIRoutesConversationQueryResult struct {
	Success bool                         `json:"success"`
	Data    *APIRoutesConversationRecord `json:"data,omitempty"`
	Error   *string                      `json:"error,omitempty"`
}

// APIRoutesDatabase wires the DB methods consumed by this file.
type APIRoutesDatabase interface {
	GetConversation(conversationID string) APIRoutesConversationQueryResult
}

// APIRoutesWebUIRoute mirrors extension-contributed API route metadata.
type APIRoutesWebUIRoute struct {
	Path       string `json:"path"`
	EntryPoint string `json:"entryPoint"`
	Auth       *bool  `json:"auth,omitempty"`
}

// APIRoutesStaticAsset mirrors extension-contributed static asset metadata.
type APIRoutesStaticAsset struct {
	URLPrefix string `json:"urlPrefix"`
	Directory string `json:"directory"`
}

// APIRoutesWebUIConfig mirrors the extension WebUI contribution shape used
// by this file.
type APIRoutesWebUIConfig struct {
	APIRoutes    []APIRoutesWebUIRoute  `json:"apiRoutes,omitempty"`
	StaticAssets []APIRoutesStaticAsset `json:"staticAssets,omitempty"`
}

// APIRoutesWebUIContribution mirrors ExtensionRegistry WebUI contributions.
type APIRoutesWebUIContribution struct {
	ExtensionName string               `json:"extensionName"`
	Directory     string               `json:"directory"`
	Config        APIRoutesWebUIConfig `json:"config"`
}

// APIRoutesLoadedExtension mirrors the loaded extension roots used by
// /api/ext-asset.
type APIRoutesLoadedExtension struct {
	Directory string `json:"directory"`
}

// APIRoutesExtensionRegistry wires the extension registry methods consumed
// by this file.
type APIRoutesExtensionRegistry interface {
	GetWebUIContributions() []APIRoutesWebUIContribution
	GetLoadedExtensions() []APIRoutesLoadedExtension
}

// APIRoutesRuntime wires the external dependencies consumed by this file.
type APIRoutesRuntime struct {
	APIRateLimiter            APIRoutesRequestHandler
	DirectoryAPI              APIRoutesRequestHandler
	ValidateToken             func(options *APIRoutesValidateTokenOptions) APIRoutesRequestHandler
	UploadSingle              func(field string, maxFileSize int64) APIRoutesRequestHandler
	GetDatabase               func() (APIRoutesDatabase, error)
	GetExtensionRegistry      func() APIRoutesExtensionRegistry
	LoadRouteModule           func(routeEntry string) (any, error)
	SpeechToTextTranscribe    func(input APIRoutesTranscriptionInput) (any, error)
	IsActivePreviewPort       func(port int) bool
	IsActiveOfficeWatchPort   func(port int) bool
	RegisterWeixinLoginRoutes func(app APIRoutesApp, validateApiAccess APIRoutesRequestHandler)
}

type apiRoutesAsyncRequestHandler func(APIRoutesRequest, APIRoutesResponse, APIRoutesNextFunction) error

type matchedAPIRoute struct {
	ExtensionName string
	RoutePath     string
	RouteEntry    string
	Auth          bool
}

type matchedStaticAsset struct {
	ExtensionName string
	FilePath      string
}

type apiRoutesCodedError interface {
	error
	Code() string
}

var (
	apiRoutesRuntimeMu sync.RWMutex
	apiRoutesRuntime   APIRoutesRuntime
)

// RegisterAPIRoutesRuntime wires the external runtime used by this file.
func RegisterAPIRoutesRuntime(runtime APIRoutesRuntime) {
	apiRoutesRuntimeMu.Lock()
	apiRoutesRuntime = runtime
	apiRoutesRuntimeMu.Unlock()
}

func currentAPIRoutesRuntime() APIRoutesRuntime {
	apiRoutesRuntimeMu.RLock()
	defer apiRoutesRuntimeMu.RUnlock()

	return apiRoutesRuntime
}

func currentAPIRoutesDatabase() (APIRoutesDatabase, error) {
	runtime := currentAPIRoutesRuntime()
	if runtime.GetDatabase == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire process/services/database/export.getDatabase runtime for apiRoutes",
		)
	}

	return runtime.GetDatabase()
}

func currentAPIRoutesExtensionRegistry() (APIRoutesExtensionRegistry, error) {
	runtime := currentAPIRoutesRuntime()
	if runtime.GetExtensionRegistry == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire process/extensions.ExtensionRegistry.getInstance() for apiRoutes",
		)
	}

	registry := runtime.GetExtensionRegistry()
	if registry == nil {
		return nil, errors.New(
			"TODO(refactor-go): process/extensions.ExtensionRegistry.getInstance() returned <nil> for apiRoutes",
		)
	}

	return registry, nil
}

func loadRouteModule(routeEntry string) (any, error) {
	runtime := currentAPIRoutesRuntime()
	if runtime.LoadRouteModule == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire extension route module loader for apiRoutes",
		)
	}

	return runtime.LoadRouteModule(routeEntry)
}

func transcribeSpeech(input APIRoutesTranscriptionInput) (any, error) {
	runtime := currentAPIRoutesRuntime()
	if runtime.SpeechToTextTranscribe == nil {
		return nil, errors.New(
			"TODO(refactor-go): wire process/bridge/services/SpeechToTextService.transcribe for apiRoutes",
		)
	}

	return runtime.SpeechToTextTranscribe(input)
}

// decodeMulterFileName mirrors decodeMulterFileName(raw) from the TS source.
func decodeMulterFileName(raw string) string {
	decoded := make([]byte, 0, len(raw))
	for _, character := range raw {
		if character > 255 {
			return raw
		}
		decoded = append(decoded, byte(character))
	}

	return string(decoded)
}

func sanitizeFileName(fileName string) string {
	decoded := decodeMulterFileName(fileName)
	baseName := filepath.Base(decoded)
	safeName := strings.Map(func(character rune) rune {
		switch character {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			return '_'
		default:
			return character
		}
	}, baseName)

	if safeName == "" || safeName == "." || safeName == ".." {
		return fmt.Sprintf("file_%d", time.Now().UnixMilli())
	}

	return safeName
}

func normalizeMountPath(input string) string {
	if strings.TrimSpace(input) == "" {
		return "/"
	}

	if strings.HasPrefix(input, "/") {
		return input
	}

	return "/" + input
}

func resolveFileSystemPath(targetPath string) string {
	absolutePath, err := filepath.Abs(targetPath)
	if err != nil {
		return filepath.Clean(targetPath)
	}

	return absolutePath
}

func resolveAgainstRoot(rootPath string, targetPath string) string {
	if filepath.IsAbs(targetPath) {
		return resolveFileSystemPath(targetPath)
	}

	return resolveFileSystemPath(filepath.Join(rootPath, targetPath))
}

func isPathInsideRoot(targetPath string, rootPath string) bool {
	normalizedTarget := resolveFileSystemPath(targetPath)
	normalizedRoot := resolveFileSystemPath(rootPath)

	return normalizedTarget == normalizedRoot ||
		strings.HasPrefix(normalizedTarget, normalizedRoot+string(os.PathSeparator))
}

// ResolveUploadWorkspace mirrors resolveUploadWorkspace(conversationId,
// requestedWorkspace?) from the TS source.
func ResolveUploadWorkspace(conversationID string, requestedWorkspace ...string) (string, error) {
	if conversationID == "" {
		return "", errors.New("Missing conversation id")
	}

	db, err := currentAPIRoutesDatabase()
	if err != nil {
		return "", err
	}

	result := db.GetConversation(conversationID)
	conversationWorkspace := ""
	if result.Data != nil && result.Data.Extra != nil && result.Data.Extra.Workspace != nil {
		conversationWorkspace = *result.Data.Extra.Workspace
	}

	if !result.Success || conversationWorkspace == "" {
		return "", errors.New("Conversation workspace not found")
	}

	resolvedConversationWorkspace := resolveFileSystemPath(conversationWorkspace)
	requested := ""
	if len(requestedWorkspace) > 0 {
		requested = requestedWorkspace[0]
	}

	if requested != "" && resolveFileSystemPath(requested) != resolvedConversationWorkspace {
		return "", errors.New("Workspace mismatch")
	}

	return resolvedConversationWorkspace, nil
}

func getTempUploadDir() (string, error) {
	systemDir := processutils.GetSystemDir()
	tempDir := filepath.Join(systemDir.CacheDir, apiRoutesTempDirName)
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		return "", err
	}

	return tempDir, nil
}

func resolveRouteHandler(moduleExports any) any {
	switch typedModule := moduleExports.(type) {
	case APIRoutesRequestHandler:
		return typedModule
	case apiRoutesAsyncRequestHandler:
		return typedModule
	case map[string]any:
		return resolveRouteHandler(typedModule["default"])
	case map[string]APIRoutesRequestHandler:
		if maybeDefault, ok := typedModule["default"]; ok {
			return maybeDefault
		}
	case map[string]apiRoutesAsyncRequestHandler:
		if maybeDefault, ok := typedModule["default"]; ok {
			return maybeDefault
		}
	}

	return nil
}

func wrapRouteHandler(handler any) APIRoutesRequestHandler {
	return func(req APIRoutesRequest, res APIRoutesResponse, next APIRoutesNextFunction) {
		defer func() {
			if recovered := recover(); recovered != nil {
				next(fmt.Errorf("extension API route panic: %v", recovered))
			}
		}()

		switch typedHandler := handler.(type) {
		case APIRoutesRequestHandler:
			typedHandler(req, res, next)
		case apiRoutesAsyncRequestHandler:
			if err := typedHandler(req, res, next); err != nil {
				next(err)
			}
		default:
			next(errors.New("Invalid extension API route handler"))
		}
	}
}

func runMiddlewareStack(
	req APIRoutesRequest,
	res APIRoutesResponse,
	next APIRoutesNextFunction,
	stack []APIRoutesRequestHandler,
) {
	index := 0

	var dispatch func(error)
	dispatch = func(err error) {
		if err != nil {
			next(err)
			return
		}

		current := APIRoutesRequestHandler(nil)
		if index < len(stack) {
			current = stack[index]
			index++
		}

		if current == nil {
			return
		}

		defer func() {
			if recovered := recover(); recovered != nil {
				dispatch(fmt.Errorf("middleware panic: %v", recovered))
			}
		}()

		current(req, res, dispatch)
	}

	dispatch(nil)
}

func resolveMatchedAPIRoute(requestPath string) (*matchedAPIRoute, error) {
	registry, err := currentAPIRoutesExtensionRegistry()
	if err != nil {
		return nil, err
	}

	contributions := registry.GetWebUIContributions()
	for _, contribution := range contributions {
		extensionRoot := resolveFileSystemPath(contribution.Directory)

		for _, route := range contribution.Config.APIRoutes {
			routePath := normalizeMountPath(route.Path)
			if routePath != requestPath {
				continue
			}

			routeEntry := resolveAgainstRoot(extensionRoot, route.EntryPoint)
			if !isPathInsideRoot(routeEntry, extensionRoot) {
				continue
			}

			authEnabled := true
			if route.Auth != nil && !*route.Auth {
				authEnabled = false
			}

			return &matchedAPIRoute{
				ExtensionName: contribution.ExtensionName,
				RoutePath:     routePath,
				RouteEntry:    routeEntry,
				Auth:          authEnabled,
			}, nil
		}
	}

	return nil, nil
}

func resolveMatchedStaticAsset(requestPath string) (*matchedStaticAsset, error) {
	registry, err := currentAPIRoutesExtensionRegistry()
	if err != nil {
		return nil, err
	}

	contributions := registry.GetWebUIContributions()
	for _, contribution := range contributions {
		extensionRoot := resolveFileSystemPath(contribution.Directory)

		for _, asset := range contribution.Config.StaticAssets {
			urlPrefix := normalizeMountPath(asset.URLPrefix)
			if requestPath != urlPrefix && !strings.HasPrefix(requestPath, urlPrefix+"/") {
				continue
			}

			staticRoot := resolveAgainstRoot(extensionRoot, asset.Directory)
			if !isPathInsideRoot(staticRoot, extensionRoot) {
				continue
			}

			relativePart := strings.TrimPrefix(requestPath, urlPrefix)
			if relativePart == "" || relativePart == "/" {
				continue
			}

			filePath := resolveFileSystemPath(filepath.Join(staticRoot, filepath.FromSlash("."+relativePart)))
			if !isPathInsideRoot(filePath, staticRoot) {
				continue
			}

			fileInfo, statErr := os.Stat(filePath)
			if statErr != nil || fileInfo.IsDir() {
				continue
			}

			return &matchedStaticAsset{
				ExtensionName: contribution.ExtensionName,
				FilePath:      filePath,
			}, nil
		}
	}

	return nil, nil
}

func registerExtensionWebuiRoutes(
	app APIRoutesApp,
	apiRateLimiter APIRoutesRequestHandler,
	validateApiAccess APIRoutesRequestHandler,
) {
	app.Use(func(req APIRoutesRequest, res APIRoutesResponse, next APIRoutesNextFunction) {
		requestPath := normalizeMountPath(req.Path())

		staticMatch, err := resolveMatchedStaticAsset(requestPath)
		if err != nil {
			next(err)
			return
		}

		if staticMatch != nil {
			stack := []APIRoutesRequestHandler{
				apiRateLimiter,
				func(_ APIRoutesRequest, response APIRoutesResponse, middlewareNext APIRoutesNextFunction) {
					response.SetHeader("Cache-Control", "public, max-age=3600")
					middlewareNext(nil)
				},
				func(_ APIRoutesRequest, response APIRoutesResponse, middlewareNext APIRoutesNextFunction) {
					response.SendFile(staticMatch.FilePath, func(sendErr error) {
						if sendErr != nil {
							middlewareNext(sendErr)
						}
					})
				},
			}
			runMiddlewareStack(req, res, next, stack)
			return
		}

		routeMatch, err := resolveMatchedAPIRoute(requestPath)
		if err != nil {
			next(err)
			return
		}

		if routeMatch == nil {
			if apiRoutesExtensionNamespacePattern.MatchString(requestPath) {
				res.Status(404).JSON(map[string]any{
					"message": "Extension route not found",
				})
				return
			}

			next(nil)
			return
		}

		routeModule, loadErr := loadRouteModule(routeMatch.RouteEntry)
		if loadErr != nil {
			log.Printf(
				"[WebUI] Failed to load API route module: %s (%s): %v",
				routeMatch.RouteEntry,
				routeMatch.ExtensionName,
				loadErr,
			)
			res.Status(500).JSON(map[string]any{
				"message": "Failed to load extension API route",
			})
			return
		}

		handler := resolveRouteHandler(routeModule)
		if handler == nil {
			log.Printf(
				"[WebUI] API route has no function export: %s (%s)",
				routeMatch.RouteEntry,
				routeMatch.ExtensionName,
			)
			res.Status(500).JSON(map[string]any{
				"message": "Invalid extension API route handler",
			})
			return
		}

		stack := []APIRoutesRequestHandler{apiRateLimiter}
		if routeMatch.Auth {
			stack = append(stack, validateApiAccess)
		}
		stack = append(stack, wrapRouteHandler(handler))
		runMiddlewareStack(req, res, next, stack)
	})
}

func createSingleUploadMiddleware(field string) APIRoutesRequestHandler {
	return func(req APIRoutesRequest, res APIRoutesResponse, next APIRoutesNextFunction) {
		runtime := currentAPIRoutesRuntime()
		if runtime.UploadSingle == nil {
			next(errors.New(
				"TODO(refactor-go): wire multipart upload runtime for apiRoutes",
			))
			return
		}

		runtime.UploadSingle(field, apiRoutesMaxUploadSize)(req, res, func(err error) {
			if apiRoutesErrorCode(err) == apiRoutesUploadLimitCode {
				res.Status(413).JSON(map[string]any{
					"success": false,
					"msg":     fmt.Sprintf("File too large (max %dMB)", apiRoutesMaxUploadSize/1024/1024),
				})
				return
			}

			if err != nil {
				next(err)
				return
			}

			next(nil)
		})
	}
}

func registerOfficecliWatchProxy(
	app APIRoutesApp,
	routePath string,
	apiRateLimiter APIRoutesRequestHandler,
	validateApiAccess APIRoutesRequestHandler,
	portValidator func(port int) bool,
	sessionLabel string,
) {
	if portValidator == nil {
		panic(
			"TODO(refactor-go): wire officecli watch port validator for apiRoutes",
		)
	}

	app.Use(routePath+"/:port", apiRateLimiter, validateApiAccess, func(
		req APIRoutesRequest,
		res APIRoutesResponse,
		_ APIRoutesNextFunction,
	) {
		port, err := strconv.Atoi(req.Param("port"))
		if err != nil || !portValidator(port) {
			res.Status(404).JSON(map[string]any{
				"message": fmt.Sprintf("%s session not found", sessionLabel),
			})
			return
		}

		subPath := req.Path()
		if subPath == "" {
			subPath = "/"
		}

		query := req.RawQuery()
		proxyPath := subPath
		if query != "" {
			proxyPath += "?" + query
		}

		hopByHop := map[string]bool{
			"connection":          true,
			"keep-alive":          true,
			"proxy-authenticate":  true,
			"proxy-authorization": true,
			"te":                  true,
			"trailer":             true,
			"transfer-encoding":   true,
			"upgrade":             true,
			"cookie":              true,
			"authorization":       true,
		}

		proxyHeaders := make(http.Header)
		proxyHeaders.Set("Host", fmt.Sprintf("127.0.0.1:%d", port))

		for key, values := range req.HeaderMap() {
			if hopByHop[strings.ToLower(key)] {
				continue
			}
			for _, value := range values {
				proxyHeaders.Add(key, value)
			}
		}

		bodyReader := req.BodyReader()
		if bodyReader == nil {
			bodyReader = http.NoBody
		}

		proxyReq, err := http.NewRequest(req.Method(), fmt.Sprintf("http://127.0.0.1:%d%s", port, proxyPath), bodyReader)
		if err != nil {
			if !res.HeadersSent() {
				res.Status(502).JSON(map[string]any{
					"message": fmt.Sprintf("%s proxy error", sessionLabel),
				})
			}
			return
		}

		proxyReq.Header = proxyHeaders

		client := &http.Client{
			Timeout: apiRoutesProxyTimeout,
		}

		proxyRes, err := client.Do(proxyReq)
		if err != nil {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				if !res.HeadersSent() {
					res.Status(504).JSON(map[string]any{
						"message": fmt.Sprintf("%s proxy timeout", sessionLabel),
					})
				}
				return
			}

			if !res.HeadersSent() {
				res.Status(502).JSON(map[string]any{
					"message": fmt.Sprintf("%s proxy error", sessionLabel),
				})
			}
			return
		}
		defer proxyRes.Body.Close()

		statusCode := proxyRes.StatusCode
		responseHeaders := make(http.Header)
		for key, values := range proxyRes.Header {
			if strings.EqualFold(key, "Location") {
				for _, value := range values {
					responseHeaders.Add(key, rewriteProxyLocation(value, routePath, port))
				}
				continue
			}

			for _, value := range values {
				responseHeaders.Add(key, value)
			}
		}

		responseHeaders.Set("X-Frame-Options", "SAMEORIGIN")

		contentType := strings.ToLower(responseHeaders.Get("Content-Type"))
		if strings.Contains(contentType, "text/html") {
			proxyBase := fmt.Sprintf("%s/%d", routePath, port)
			guardScript := fmt.Sprintf(`<script>
(function(b){
  function rw(u){if(!u)return u;var s=String(u);var m=/^https?:\/\/(?:localhost|127\.0\.0\.1)(:\d+)?(\/.*)?$/.exec(s);if(m){var p=m[2]||'/';if(!p.startsWith(b))return b+(p==='/'?'/':p);}if(s==='/'||(s[0]==='/'&&s[1]!=='/'&&!s.startsWith(b)))return b+(s==='/'?'/':s);return s;}
  var _a=location.assign.bind(location),_r=location.replace.bind(location);
  location.assign=function(u){_a(rw(u));};location.replace=function(u){_r(rw(u));};
  var _ps=history.pushState.bind(history),_rs=history.replaceState.bind(history);
  history.pushState=function(s,t,u){_ps(s,t,u?rw(u):u);};history.replaceState=function(s,t,u){_rs(s,t,u?rw(u):u);};
  try{Object.defineProperty(location,'href',{set:function(v){_a(rw(v));},configurable:true});}catch(e){}
  document.addEventListener('click',function(e){var t=e.target;while(t&&t.tagName!=='A')t=t.parentElement;if(t&&t.tagName==='A'){var h=t.getAttribute('href');if(h&&(h[0]==='/'&&h[1]!=='/'&&!h.startsWith(b))){e.preventDefault();_a(b+h);}}},true);
})('%s');
</script>`, proxyBase)

			rawHTML, readErr := io.ReadAll(proxyRes.Body)
			if readErr != nil {
				if !res.HeadersSent() {
					res.Status(502).EndString("")
				}
				return
			}

			html := string(rawHTML)
			headPattern := regexp.MustCompile(`(?i)(<head[^>]*>)`)
			if headPattern.MatchString(html) {
				html = headPattern.ReplaceAllString(html, "${1}"+guardScript)
			} else {
				html = guardScript + html
			}

			responseHeaders.Del("Content-Length")
			res.RemoveHeader("X-Frame-Options")
			res.WriteHead(statusCode, responseHeaders)
			res.EndString(html)
			return
		}

		res.RemoveHeader("X-Frame-Options")
		res.WriteHead(statusCode, responseHeaders)
		if streamErr := res.StreamFrom(proxyRes.Body); streamErr != nil {
			res.Destroy()
		}
	})
}

// RegisterApiRoutes mirrors registerApiRoutes(app) from the TS source.
func RegisterApiRoutes(app APIRoutesApp) {
	runtime := currentAPIRoutesRuntime()
	if runtime.APIRateLimiter == nil {
		panic(
			"TODO(refactor-go): wire middleware/apiRateLimiter for apiRoutes",
		)
	}
	if runtime.ValidateToken == nil {
		panic(
			"TODO(refactor-go): wire TokenMiddleware.validateToken for apiRoutes",
		)
	}
	if runtime.DirectoryAPI == nil {
		panic(
			"TODO(refactor-go): wire directoryApi for apiRoutes",
		)
	}

	apiRateLimiter := runtime.APIRateLimiter
	validateAPIAccess := runtime.ValidateToken(&APIRoutesValidateTokenOptions{
		ResponseType: apiRoutesTokenResponseTypeJSON,
	})
	if validateAPIAccess == nil {
		panic(
			"TODO(refactor-go): TokenMiddleware.validateToken returned <nil> for apiRoutes",
		)
	}

	app.Use("/api/directory", apiRateLimiter, validateAPIAccess, runtime.DirectoryAPI)

	app.Post(
		"/api/upload",
		apiRateLimiter,
		validateAPIAccess,
		createSingleUploadMiddleware(apiRoutesUploadFieldFile),
		func(req APIRoutesRequest, res APIRoutesResponse, _ APIRoutesNextFunction) {
			file := req.UploadedFile()
			conversationID := apiRoutesBodyString(req.BodyValue("conversationId"))
			requestedWorkspace := apiRoutesBodyString(req.BodyValue("workspace"))

			if file == nil {
				res.Status(400).JSON(map[string]any{
					"success": false,
					"msg":     "Missing file",
				})
				return
			}

			saveToWorkspace := false
			if value, err := processutils.ProcessConfig.Get(apiRoutesUploadConfigKey); err == nil {
				saveToWorkspace = apiRoutesBoolValue(value)
			}

			uploadDir := ""
			if conversationID != "" && saveToWorkspace {
				workspace, err := ResolveUploadWorkspace(conversationID, requestedWorkspace)
				if err != nil {
					message := err.Error()
					statusCode := 403
					if message == "Conversation workspace not found" || message == "Missing conversation id" {
						statusCode = 400
					}

					res.Status(statusCode).JSON(map[string]any{
						"success": false,
						"msg":     message,
					})
					return
				}

				uploadDir = filepath.Join(workspace, apiRoutesUploadsDirName)
				if err := os.MkdirAll(uploadDir, 0o755); err != nil {
					log.Printf("[API] Upload file error: %v", err)
					res.Status(500).JSON(map[string]any{
						"success": false,
						"msg":     err.Error(),
					})
					return
				}
			} else {
				if requestedWorkspace != "" {
					res.Status(403).JSON(map[string]any{
						"success": false,
						"msg":     "Workspace uploads require conversation id",
					})
					return
				}

				tempDir, err := getTempUploadDir()
				if err != nil {
					log.Printf("[API] Upload file error: %v", err)
					res.Status(500).JSON(map[string]any{
						"success": false,
						"msg":     err.Error(),
					})
					return
				}
				uploadDir = tempDir
			}

			safeFileName := sanitizeFileName(file.OriginalName)
			targetPath := filepath.Join(uploadDir, safeFileName)

			if _, err := os.Stat(targetPath); err == nil {
				fileExt := filepath.Ext(safeFileName)
				fileName := strings.TrimSuffix(safeFileName, fileExt)
				targetPath = filepath.Join(
					uploadDir,
					fmt.Sprintf(
						"%s%s%d%s",
						fileName,
						commonconfig.AIONUITimestampSeparator,
						time.Now().UnixMilli(),
						fileExt,
					),
				)
			}

			if !isPathInsideRoot(targetPath, uploadDir) {
				res.Status(400).JSON(map[string]any{
					"success": false,
					"msg":     "Invalid file name",
				})
				return
			}

			if err := os.WriteFile(targetPath, file.Buffer, 0o644); err != nil {
				log.Printf("[API] Upload file error: %v", err)
				res.Status(500).JSON(map[string]any{
					"success": false,
					"msg":     err.Error(),
				})
				return
			}

			fileType := file.MimeType
			if strings.TrimSpace(fileType) == "" {
				fileType = apiRoutesDefaultMimeType
			}

			res.JSON(map[string]any{
				"success": true,
				"data": map[string]any{
					"path": targetPath,
					"name": filepath.Base(targetPath),
					"size": file.Size,
					"type": fileType,
				},
			})
		},
	)

	app.Post(
		"/api/stt",
		apiRateLimiter,
		validateAPIAccess,
		createSingleUploadMiddleware(apiRoutesUploadFieldAudio),
		func(req APIRoutesRequest, res APIRoutesResponse, _ APIRoutesNextFunction) {
			audio := req.UploadedFile()
			if audio == nil {
				res.Status(400).JSON(map[string]any{
					"success": false,
					"msg":     "Missing audio file",
				})
				return
			}

			languageHintValue := apiRoutesBodyString(req.BodyValue("languageHint"))
			var languageHint *string
			if languageHintValue != "" {
				languageHint = &languageHintValue
			}

			mimeType := apiRoutesBodyString(req.BodyValue("mimeType"))
			if strings.TrimSpace(mimeType) == "" {
				mimeType = audio.MimeType
			}
			if strings.TrimSpace(mimeType) == "" {
				mimeType = apiRoutesDefaultMimeType
			}

			originalName := audio.OriginalName
			if strings.TrimSpace(originalName) == "" {
				originalName = fmt.Sprintf("speech-%d.webm", time.Now().UnixMilli())
			}

			result, err := transcribeSpeech(APIRoutesTranscriptionInput{
				AudioBuffer:  append([]byte(nil), audio.Buffer...),
				FileName:     sanitizeFileName(originalName),
				LanguageHint: languageHint,
				MimeType:     mimeType,
			})
			if err != nil {
				log.Printf("[API] Speech-to-text error: %v", err)
				res.Status(500).JSON(map[string]any{
					"success": false,
					"msg":     err.Error(),
				})
				return
			}

			res.JSON(map[string]any{
				"success": true,
				"data":    result,
			})
		},
	)

	registerExtensionWebuiRoutes(app, apiRateLimiter, validateAPIAccess)

	app.Get("/api/ext-asset", apiRateLimiter, validateAPIAccess, func(
		req APIRoutesRequest,
		res APIRoutesResponse,
		_ APIRoutesNextFunction,
	) {
		rawPath := req.QueryValue("path")
		if rawPath == "" {
			res.Status(400).JSON(map[string]any{
				"message": "Missing path query parameter",
			})
			return
		}

		normalizedPath := resolveFileSystemPath(rawPath)

		registry, err := currentAPIRoutesExtensionRegistry()
		if err != nil {
			log.Printf("[API] Extension asset access error: %v", err)
			res.Status(500).JSON(map[string]any{
				"message": err.Error(),
			})
			return
		}

		var matchingRoot string
		for _, extension := range registry.GetLoadedExtensions() {
			root := resolveFileSystemPath(extension.Directory)
			if normalizedPath == root || strings.HasPrefix(normalizedPath, root+string(os.PathSeparator)) {
				matchingRoot = root
				break
			}
		}

		if matchingRoot == "" {
			res.Status(403).JSON(map[string]any{
				"message": "Access denied: path is outside extension directories",
			})
			return
		}

		relativePath, err := filepath.Rel(matchingRoot, normalizedPath)
		if err != nil || apiRoutesRelativeEscapesRoot(relativePath) {
			res.Status(403).JSON(map[string]any{
				"message": "Access denied: path is outside extension directories",
			})
			return
		}

		safePath := filepath.Join(matchingRoot, relativePath)
		fileInfo, statErr := os.Stat(safePath)
		if statErr != nil || fileInfo.IsDir() {
			res.Status(404).JSON(map[string]any{
				"message": "Asset not found",
			})
			return
		}

		res.SendFile(safePath, nil)
	})

	if runtime.IsActivePreviewPort == nil {
		panic(
			"TODO(refactor-go): wire process/bridge/pptPreviewBridge.isActivePreviewPort for apiRoutes",
		)
	}
	if runtime.IsActiveOfficeWatchPort == nil {
		panic(
			"TODO(refactor-go): wire process/bridge/officeWatchBridge.isActiveOfficeWatchPort for apiRoutes",
		)
	}
	if runtime.RegisterWeixinLoginRoutes == nil {
		panic(
			"TODO(refactor-go): wire registerWeixinLoginRoutes for apiRoutes",
		)
	}

	registerOfficecliWatchProxy(
		app,
		"/api/ppt-proxy",
		apiRateLimiter,
		validateAPIAccess,
		runtime.IsActivePreviewPort,
		"PPT preview",
	)

	registerOfficecliWatchProxy(
		app,
		"/api/office-watch-proxy",
		apiRateLimiter,
		validateAPIAccess,
		runtime.IsActiveOfficeWatchPort,
		"Office watch preview",
	)

	runtime.RegisterWeixinLoginRoutes(app, validateAPIAccess)

	app.Use("/api", apiRateLimiter, validateAPIAccess, func(
		_ APIRoutesRequest,
		res APIRoutesResponse,
		_ APIRoutesNextFunction,
	) {
		res.JSON(map[string]any{
			"message": "API endpoint - bridge integration working",
		})
	})
}

func apiRoutesBodyString(value any) string {
	typed, ok := value.(string)
	if !ok {
		return ""
	}

	return typed
}

func apiRoutesBoolValue(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "true")
	default:
		return false
	}
}

func apiRoutesErrorCode(err error) string {
	if err == nil {
		return ""
	}

	var coded apiRoutesCodedError
	if errors.As(err, &coded) && coded != nil {
		return coded.Code()
	}

	return ""
}

func apiRoutesRelativeEscapesRoot(relativePath string) bool {
	cleaned := filepath.Clean(relativePath)
	return cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(os.PathSeparator))
}

func rewriteProxyLocation(locationValue string, routePath string, port int) string {
	absoluteLocalhostPattern := regexp.MustCompile(
		fmt.Sprintf(`^https?://(?:localhost|127\.0\.0\.1):%d`, port),
	)

	rewritten := absoluteLocalhostPattern.ReplaceAllString(
		locationValue,
		fmt.Sprintf("%s/%d", routePath, port),
	)

	if rewritten == "/" || (strings.HasPrefix(rewritten, "/") && !strings.HasPrefix(rewritten, routePath)) {
		return fmt.Sprintf("%s/%d%s", routePath, port, rewritten)
	}

	return rewritten
}
