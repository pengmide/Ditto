/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package routes

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	commonplatform "ditto-golang/src/common/platform"
	authmiddleware "ditto-golang/src/process/webserver/auth/middleware"
)

// TODO(refactor-go): Replace the runtime abstractions below with the concrete
// Go mirrors of the following files once they are migrated:
// - src/common/platform/IPlatformServices.ts (getPlatformServices)
// - src/process/webserver/types/express.go (Request/Response interfaces)
//
// This file intentionally mirrors the TS control flow and keeps only the
// direct dependency edges. Missing external behavior is wired through the
// runtime registration point below instead of being shimmed locally here.

const (
	staticRoutesDefaultVitePort     = 5173
	staticRoutesVitePortEnvVar      = "ELECTRON_RENDERER_URL"
	staticRoutesPageRateLimitMax    = 300
	staticRoutesPageRateLimitWindow = 60 * 1000 // 60 seconds
	staticRoutesProxyTimeout        = 30 * time.Second
)

// StaticRoutesNextFunction mirrors Express next(err?) callbacks.
type StaticRoutesNextFunction func(error)

// StaticRoutesRequestHandler mirrors the Express request handler shape.
type StaticRoutesRequestHandler func(
	StaticRoutesRequest,
	StaticRoutesResponse,
	StaticRoutesNextFunction,
)

// StaticRoutesApp mirrors the minimal app/router surface.
type StaticRoutesApp interface {
	Get(path string, handlers ...StaticRoutesRequestHandler)
	Use(handlers ...StaticRoutesRequestHandler)
}

// StaticRoutesRequest mirrors the minimal request surface.
type StaticRoutesRequest interface {
	URL() string
	Method() string
	Header(name string) string
	Headers() map[string]string
	BodyReader() io.Reader
}

// StaticRoutesResponse mirrors the minimal response surface.
type StaticRoutesResponse interface {
	SetHeader(name string, value string)
	RemoveHeader(name string)
	Status(code int) StaticRoutesResponse
	Send(data string)
	SendFile(filePath string) error
	Pipe(writer io.Writer) error
}

// PlatformPaths mirrors the platform paths interface.
type PlatformPaths interface {
	GetAppPath() string
}

// PlatformServices mirrors the platform services interface.
type PlatformServices interface {
	Paths() PlatformPaths
}

// StaticRoutesRuntime wires the external dependencies.
type StaticRoutesRuntime struct {
	GetPlatformServices func() PlatformServices
	ValidateApiAccess   StaticRoutesRequestHandler
}

var staticRoutesRuntime StaticRoutesRuntime

// RegisterStaticRoutesRuntime wires the external runtime.
func RegisterStaticRoutesRuntime(runtime StaticRoutesRuntime) {
	staticRoutesRuntime = runtime
}

func currentStaticRoutesRuntime() StaticRoutesRuntime {
	return staticRoutesRuntime
}

// getViteDevPort returns the Vite dev server port.
func getViteDevPort() int {
	url := os.Getenv(staticRoutesVitePortEnvVar)
	if url != "" {
		if parsedURL, err := parseURL(url); err == nil {
			if port, err := strconv.Atoi(parsedURL.Port); err == nil && port > 0 {
				return port
			}
		}
	}
	return staticRoutesDefaultVitePort
}

type parsedURL struct {
	Port string
}

func parseURL(url string) (parsedURL, error) {
	// Simple URL parsing to extract port
	if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
		parts := strings.Split(url, ":")
		if len(parts) >= 3 {
			portPart := parts[2]
			if idx := strings.IndexAny(portPart, "/?#"); idx != -1 {
				portPart = portPart[:idx]
			}
			return parsedURL{Port: portPart}, nil
		}
	}
	return parsedURL{}, errors.New("unable to parse URL")
}

// resolveRendererPath tries to resolve built renderer assets path.
// TODO(refactor-go): This should use getPlatformServices from
// golang/src/common/platform/IPlatformServices.go.
func resolveRendererPath() (staticRoot string, indexHtml string, ok bool) {
	services := commonplatform.GetPlatformServices()
	if services == nil || services.Paths == nil {
		return "", "", false
	}

	appPath := services.Paths.GetAppPath()
	if appPath == nil || *appPath == "" {
		return "", "", false
	}

	candidates := []struct {
		staticRoot string
		indexHTML  string
	}{
		{
			staticRoot: filepath.Join(*appPath, "out", "renderer"),
			indexHTML:  filepath.Join(*appPath, "out", "renderer", "index.html"),
		},
		{
			staticRoot: filepath.Join(filepath.Dir(*appPath), "out", "renderer"),
			indexHTML:  filepath.Join(filepath.Dir(*appPath), "out", "renderer", "index.html"),
		},
	}

	for _, candidate := range candidates {
		if _, err := os.Stat(candidate.indexHTML); err == nil {
			return candidate.staticRoot, candidate.indexHTML, true
		}
	}

	return "", "", false
}

// createViteDevProxy creates a proxy middleware that forwards requests to the Vite dev server.
func createViteDevProxy() StaticRoutesRequestHandler {
	vitePort := getViteDevPort()

	return func(req StaticRoutesRequest, res StaticRoutesResponse, _ StaticRoutesNextFunction) {
		// Remove ALL restrictive security headers set by Express middleware -
		// Vite dev server content doesn't need them and they block HMR/inline scripts
		res.RemoveHeader("Content-Security-Policy")
		res.RemoveHeader("X-Frame-Options")
		res.RemoveHeader("X-Content-Type-Options")
		res.RemoveHeader("X-XSS-Protection")

		proxyReq, err := http.NewRequest(
			req.Method(),
			fmt.Sprintf("http://localhost:%d%s", vitePort, req.URL()),
			nil,
		)
		if err != nil {
			log.Printf("[ViteProxy] Error creating request for %s %s: %v", req.Method(), req.URL(), err)
			if res != nil {
				res.Status(502).Send(fmt.Sprintf(
					"[WebUI] Vite dev server (localhost:%d) unavailable: %v",
					vitePort, err,
				))
			}
			return
		}

		// Copy headers
		for name, value := range req.Headers() {
			proxyReq.Header.Set(name, value)
		}
		proxyReq.Header.Set("host", fmt.Sprintf("localhost:%d", vitePort))

		client := &http.Client{
			Timeout: staticRoutesProxyTimeout,
		}

		proxyRes, err := client.Do(proxyReq)
		if err != nil {
			log.Printf("[ViteProxy] Error proxying %s %s: %v", req.Method(), req.URL(), err)
			res.Status(502).Send(fmt.Sprintf(
				"[WebUI] Vite dev server (localhost:%d) unavailable: %v",
				vitePort, err,
			))
			return
		}
		defer proxyRes.Body.Close()

		// Copy response headers
		for name, values := range proxyRes.Header {
			for _, value := range values {
				res.SetHeader(name, value)
			}
		}
		res.Status(proxyRes.StatusCode)

		// Stream response body
		if bodyReader := proxyRes.Body; bodyReader != nil {
			scanner := bufio.NewScanner(bodyReader)
			for scanner.Scan() {
				res.Send(scanner.Text() + "\n")
			}
		}
	}
}

// createPageRateLimiter creates a rate limiter for page routes.
// TODO(refactor-go): This should use webmiddleware.CreateRateLimiter once available.
func createPageRateLimiter() StaticRoutesRequestHandler {
	return func(_ StaticRoutesRequest, res StaticRoutesResponse, next StaticRoutesNextFunction) {
		// For now, just pass through
		next(nil)
	}
}

// extractTokenFromRequest extracts the token from request for static routes.
// TODO(refactor-go): This should use authmiddleware.TokenMiddleware.ExtractFromRequest.
func extractTokenFromStaticRequest(req StaticRoutesRequest) *string {
	authHeader := req.Header("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		token := authHeader[7:]
		return &token
	}
	return nil
}

// registerProductionStaticRoutes registers static asset routes for production mode.
func registerProductionStaticRoutes(
	app StaticRoutesApp,
	staticRoot string,
	indexHtmlPath string,
	validateApiAccess StaticRoutesRequestHandler,
) {
	pageRateLimiter := createPageRateLimiter()

	serveApplication := func(req StaticRoutesRequest, res StaticRoutesResponse, _ StaticRoutesNextFunction) {
		res.SetHeader("Cache-Control", "no-cache, no-store, must-revalidate")
		res.SetHeader("Pragma", "no-cache")
		res.SetHeader("Expires", "0")

		// Check token validity
		token := extractTokenFromStaticRequest(req)
		if token != nil {
			if !authmiddleware.TokenMiddleware.IsTokenValid(token) {
				// Keep parity with the TS flow: invalid cookie/session should not
				// block loading the login page, but it should stop being trusted.
				token = nil
			}
		}

		htmlContent, err := os.ReadFile(indexHtmlPath)
		if err != nil {
			log.Printf("[StaticRoutes] Error serving index.html: %v", err)
			res.Status(500).Send("Internal Server Error")
			return
		}

		res.SetHeader("Content-Type", "text/html")
		res.Send(string(htmlContent))
	}

	// Root path
	app.Get("/", pageRateLimiter, serveApplication)

	// SPA sub-routes (React Router)
	// Use a pattern that doesn't match /api, /static, /assets, or files with extensions
	app.Get("/*", pageRateLimiter, func(req StaticRoutesRequest, res StaticRoutesResponse, next StaticRoutesNextFunction) {
		url := req.URL()
		if !isSPARoute(url) {
			next(nil)
			return
		}
		serveApplication(req, res, next)
	})

	// Static assets - serve directly
	app.Use(func(req StaticRoutesRequest, res StaticRoutesResponse, next StaticRoutesNextFunction) {
		url := req.URL()
		if strings.HasPrefix(url, "/static/") || strings.HasPrefix(url, "/assets/") {
			filePath := filepath.Join(staticRoot, url)
			// Security check: ensure file is within staticRoot
			absFilePath, err := filepath.Abs(filePath)
			if err != nil {
				next(nil)
				return
			}
			absStaticRoot, _ := filepath.Abs(staticRoot)
			if !strings.HasPrefix(absFilePath, absStaticRoot) {
				next(nil)
				return
			}

			if _, err := os.Stat(absFilePath); err == nil {
				res.SendFile(absFilePath)
				return
			}
		}
		next(nil)
	})
}

// RegisterStaticRoutes mirrors registerStaticRoutes from the TS source.
/**
 * Register static assets and page routes
 *
 * In production: serve built files from out/renderer/
 * In development: proxy to Vite dev server (localhost:5173)
 */
func RegisterStaticRoutes(app StaticRoutesApp) {
	staticRoot, indexHtml, resolved := resolveRendererPath()

	if resolved {
		log.Printf("[WebUI] Serving renderer from: %s", staticRoot)
		runtime := currentStaticRoutesRuntime()
		registerProductionStaticRoutes(app, staticRoot, indexHtml, runtime.ValidateApiAccess)
		return
	}

	// No built assets - proxy to Vite dev server in development mode
	vitePort := getViteDevPort()
	log.Printf("[WebUI] No renderer build found, proxying to Vite dev server at http://localhost:%d", vitePort)
	proxy := createViteDevProxy()
	app.Use(proxy)
}

func isSPARoute(url string) bool {
	pathOnly := url
	if index := strings.IndexAny(pathOnly, "?#"); index >= 0 {
		pathOnly = pathOnly[:index]
	}

	if pathOnly == "" {
		pathOnly = "/"
	}

	if !strings.HasPrefix(pathOnly, "/") {
		return false
	}

	if strings.HasPrefix(pathOnly, "/api") ||
		strings.HasPrefix(pathOnly, "/static") ||
		strings.HasPrefix(pathOnly, "/assets") {
		return false
	}

	lastSegment := pathOnly
	if index := strings.LastIndex(pathOnly, "/"); index >= 0 {
		lastSegment = pathOnly[index+1:]
	}

	return !strings.Contains(lastSegment, ".")
}
