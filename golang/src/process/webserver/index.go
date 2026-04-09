/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package webserver

import (
	"context"
	"errors"
	"fmt"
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
	webServerCurlCommand          = "curl -s --max-time 2 ifconfig.me || curl -s --max-time 2 api.ipify.org"
)

var webServerIPv4Pattern = regexp.MustCompile(`^(\d{1,3}\.){3}\d{1,3}$`)

// DEFAULT_ADMIN_USERNAME mirrors AUTH_CONFIG.DEFAULT_USER.USERNAME.
const DEFAULT_ADMIN_USERNAME = webServerDefaultAdminUsername

// Store initial password in memory for first-time display only.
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

type webServerMiddleware func(http.Handler) http.Handler

type webServerApp struct {
	mux         *http.ServeMux
	middlewares []webServerMiddleware
}

func newWebServerApp() *webServerApp {
	return &webServerApp{
		mux:         http.NewServeMux(),
		middlewares: make([]webServerMiddleware, 0),
	}
}

func (app *webServerApp) Use(middlewares ...webServerMiddleware) {
	if app == nil {
		return
	}
	app.middlewares = append(app.middlewares, middlewares...)
}

func (app *webServerApp) Get(path string, handler http.HandlerFunc) {
	app.handle(http.MethodGet, path, handler)
}

func (app *webServerApp) Post(path string, handler http.HandlerFunc) {
	app.handle(http.MethodPost, path, handler)
}

func (app *webServerApp) handle(method string, path string, handler http.HandlerFunc) {
	if app == nil || handler == nil {
		return
	}

	finalHandler := http.Handler(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != method {
			http.NotFound(writer, request)
			return
		}
		handler(writer, request)
	}))

	for index := len(app.middlewares) - 1; index >= 0; index-- {
		finalHandler = app.middlewares[index](finalHandler)
	}

	app.mux.Handle(path, finalHandler)
}

func (app *webServerApp) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	if app == nil || app.mux == nil {
		http.NotFound(writer, request)
		return
	}
	app.mux.ServeHTTP(writer, request)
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
		runtime.GenerateRandomPassword == nil ||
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

	hasValidPassword := func(user *webServerAuthUser) bool {
		return user != nil && strings.TrimSpace(user.PasswordHash) != ""
	}

	if hasValidPassword(existingAdmin) {
		return nil, nil
	}

	password := runtime.GenerateRandomPassword()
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

func shouldRegisterBootstrapRoutes(runtime WebServerRuntime) bool {
	return runtime.RegisterAuthRoutes == nil &&
		runtime.RegisterApiRoutes == nil &&
		runtime.RegisterStaticRoutes == nil
}

func registerBootstrapRoutes(app *webServerApp) {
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

	if shouldRegisterBootstrapRoutes(runtime) {
		registerBootstrapRoutes(app)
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
