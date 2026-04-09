/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package mcpServices

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

// TODO(refactor-go): Replace the file-local placeholders in this file with the
// direct Go mirrors of:
// - common/config/storage.go
// - common/types/acpTypes.go
// - common/platform.getPlatformServices()
// - @modelcontextprotocol/sdk/client/index.js
// - @modelcontextprotocol/sdk/client/sse.js
// - @modelcontextprotocol/sdk/client/stdio.js
// - @modelcontextprotocol/sdk/client/streamableHttp.js
//
// Shared MCP config and shell utility packages currently pull empty
// placeholder files into the compile path, so this file keeps temporary local
// mirrors and TODO direct-call hooks for those dependencies.

const (
	mcpProtocolDefaultTimeoutMs = int64(30000)
	mcpProtocolJSONRPCVersion   = "2.0"
)

/**
 * MCP源类型 - 包括所有ACP后端和AionUi内置
 */
type McpSource string

const (
	McpSourceClaude    McpSource = "claude"
	McpSourceGemini    McpSource = "gemini"
	McpSourceQwen      McpSource = "qwen"
	McpSourceIflow     McpSource = "iflow"
	McpSourceCodex     McpSource = "codex"
	McpSourceCodebuddy McpSource = "codebuddy"
	McpSourceAionrs    McpSource = "aionrs"
	McpSourceAionui    McpSource = "aionui"
)

type McpTransportType string

const (
	McpTransportTypeStdio          McpTransportType = "stdio"
	McpTransportTypeSSE            McpTransportType = "sse"
	McpTransportTypeHTTP           McpTransportType = "http"
	McpTransportTypeStreamableHTTP McpTransportType = "streamable_http"
)

type IMcpServerTransport interface {
	isIMcpServerTransport()
}

type IMcpServerTransportStdio struct {
	Type    McpTransportType  `json:"type"`
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

type IMcpServerTransportSSE struct {
	Type    McpTransportType  `json:"type"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
}

type IMcpServerTransportHTTP struct {
	Type    McpTransportType  `json:"type"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
}

type IMcpServerTransportStreamableHTTP struct {
	Type    McpTransportType  `json:"type"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
}

func (IMcpServerTransportStdio) isIMcpServerTransport()          {}
func (IMcpServerTransportSSE) isIMcpServerTransport()            {}
func (IMcpServerTransportHTTP) isIMcpServerTransport()           {}
func (IMcpServerTransportStreamableHTTP) isIMcpServerTransport() {}

type IMcpTool struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	InputSchema any     `json:"inputSchema,omitempty"`
}

type IMcpServer struct {
	ID            string              `json:"id"`
	Name          string              `json:"name"`
	Description   *string             `json:"description,omitempty"`
	Enabled       bool                `json:"enabled"`
	Transport     IMcpServerTransport `json:"transport"`
	Tools         []IMcpTool          `json:"tools,omitempty"`
	Status        *string             `json:"status,omitempty"`
	LastConnected *int64              `json:"lastConnected,omitempty"`
	CreatedAt     int64               `json:"createdAt"`
	UpdatedAt     int64               `json:"updatedAt"`
	OriginalJSON  string              `json:"originalJson"`
	Builtin       *bool               `json:"builtin,omitempty"`
}

/**
 * MCP操作结果接口
 */
type McpOperationResult struct {
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

/**
 * MCP连接测试结果接口
 */
type McpConnectionTestResult struct {
	Success         bool       `json:"success"`
	Tools           []IMcpTool `json:"tools,omitempty"`
	Error           *string    `json:"error,omitempty"`
	NeedsAuth       *bool      `json:"needsAuth,omitempty"`
	AuthMethod      *string    `json:"authMethod,omitempty"`
	WWWAuthenticate *string    `json:"wwwAuthenticate,omitempty"`
}

/**
 * MCP检测结果接口
 */
type DetectedMcpServer struct {
	Source  McpSource    `json:"source"`
	Servers []IMcpServer `json:"servers"`
}

/**
 * MCP同步结果接口
 */
type McpSyncAgentResult struct {
	Agent   string  `json:"agent"`
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

type McpSyncResult struct {
	Success bool                 `json:"success"`
	Results []McpSyncAgentResult `json:"results"`
}

/**
 * MCP协议接口 - 定义MCP操作的标准协议
 */
type IMcpProtocol interface {
	DetectMcpServers(cliPath ...string) []IMcpServer
	InstallMcpServers(mcpServers []IMcpServer) McpOperationResult
	RemoveMcpServer(mcpServerName string) McpOperationResult
	TestMcpConnection(serverOrTransport any) (McpConnectionTestResult, error)
	GetSupportedTransports() []string
	GetBackendType() McpSource
}

/**
 * MCP协议抽象基类
 */
type AbstractMcpAgent struct {
	backend McpSource
	timeout int64

	operationMu sync.Mutex
}

func NewAbstractMcpAgent(backend McpSource, timeout ...int64) *AbstractMcpAgent {
	resolvedTimeout := mcpProtocolDefaultTimeoutMs
	if len(timeout) > 0 && timeout[0] > 0 {
		resolvedTimeout = timeout[0]
	}

	return &AbstractMcpAgent{
		backend: backend,
		timeout: resolvedTimeout,
	}
}

// AbstractMcpAgentWithLock mirrors the serialized operation queue used by the
// TS abstract base class.
func AbstractMcpAgentWithLock[T any](agent *AbstractMcpAgent, operation func() T) T {
	if agent == nil {
		return operation()
	}

	agent.operationMu.Lock()
	defer agent.operationMu.Unlock()
	return operation()
}

func (a *AbstractMcpAgent) GetBackendType() McpSource {
	if a == nil {
		return ""
	}

	return a.backend
}

/**
 * 测试MCP服务器连接的通用实现
 * @param serverOrTransport 完整的服务器配置或仅传输配置
 */
func (a *AbstractMcpAgent) TestMcpConnection(serverOrTransport any) (McpConnectionTestResult, error) {
	transport, err := mcpProtocolExtractTransport(serverOrTransport)
	if err != nil {
		return mcpProtocolFailureResult(err.Error()), err
	}

	switch typed := transport.(type) {
	case IMcpServerTransportStdio:
		return a.testStdioConnection(typed, 0)
	case *IMcpServerTransportStdio:
		if typed == nil {
			nilErr := errors.New("Unsupported transport type")
			return mcpProtocolFailureResult(nilErr.Error()), nilErr
		}
		return a.testStdioConnection(*typed, 0)
	case IMcpServerTransportSSE:
		return a.testSseConnection(typed)
	case *IMcpServerTransportSSE:
		if typed == nil {
			nilErr := errors.New("Unsupported transport type")
			return mcpProtocolFailureResult(nilErr.Error()), nilErr
		}
		return a.testSseConnection(*typed)
	case IMcpServerTransportHTTP:
		return a.testHttpConnection(typed)
	case *IMcpServerTransportHTTP:
		if typed == nil {
			nilErr := errors.New("Unsupported transport type")
			return mcpProtocolFailureResult(nilErr.Error()), nilErr
		}
		return a.testHttpConnection(*typed)
	case IMcpServerTransportStreamableHTTP:
		return a.testStreamableHttpConnection(typed)
	case *IMcpServerTransportStreamableHTTP:
		if typed == nil {
			nilErr := errors.New("Unsupported transport type")
			return mcpProtocolFailureResult(nilErr.Error()), nilErr
		}
		return a.testStreamableHttpConnection(*typed)
	default:
		unsupportedErr := errors.New("Unsupported transport type")
		return mcpProtocolFailureResult(unsupportedErr.Error()), unsupportedErr
	}
}

/**
 * 测试Stdio连接的通用实现
 * 使用 MCP SDK 进行正确的协议通信
 */
func (a *AbstractMcpAgent) testStdioConnection(
	transport IMcpServerTransportStdio,
	retryCount int,
) (McpConnectionTestResult, error) {
	clientInfo, err := mcpProtocolClientInfo()
	if err != nil {
		return mcpProtocolFailureResult(err.Error()), err
	}

	enhancedEnv, err := mcpProtocolGetEnhancedEnv(transport.Env)
	if err != nil {
		return mcpProtocolFailureResult(err.Error()), err
	}
	enhancedEnv["TERM"] = "dumb"
	enhancedEnv["NO_COLOR"] = "1"

	command := transport.Command
	if command == "npx" {
		command, err = mcpProtocolResolveNpxPath(enhancedEnv)
		if err != nil {
			return mcpProtocolFailureResult(err.Error()), err
		}
	}

	tools, connectErr := mcpProtocolConnectStdioAndListTools(
		command,
		transport.Args,
		enhancedEnv,
		clientInfo.Name,
		clientInfo.Version,
	)
	if connectErr == nil {
		return McpConnectionTestResult{
			Success: true,
			Tools:   tools,
		}, nil
	}

	errorMessage := connectErr.Error()
	errorCode := mcpProtocolErrorCode(connectErr)

	if errorCode == "ENOENT" ||
		strings.Contains(errorMessage, "ENOENT") ||
		strings.Contains(errorMessage, "spawn") ||
		strings.Contains(errorMessage, "not found") {
		commandName := transport.Command
		isNpx := commandName == "npx" ||
			strings.HasSuffix(commandName, "/npx") ||
			strings.HasSuffix(commandName, `\npx`) ||
			strings.HasSuffix(commandName, "npx.cmd")

		if isNpx {
			message := "npx command not found. Please install Node.js (v18+) from https://nodejs.org and restart the app."
			return mcpProtocolFailureResult(message), connectErr
		}

		message := fmt.Sprintf(
			"Command %q not found. Please ensure it is installed and available in your PATH.",
			commandName,
		)
		return mcpProtocolFailureResult(message), connectErr
	}

	if errorCode == "EACCES" ||
		strings.Contains(errorMessage, "EACCES") ||
		strings.Contains(strings.ToLower(errorMessage), "permission denied") {
		message := fmt.Sprintf(
			"Permission denied when running %q. Please check file permissions or try reinstalling Node.js.",
			transport.Command,
		)
		return mcpProtocolFailureResult(message), connectErr
	}

	if strings.Contains(errorMessage, "ENOTEMPTY") && retryCount < 1 {
		if cleanupErr := mcpProtocolCleanupNpxCache(); cleanupErr == nil {
			return a.testStdioConnection(transport, retryCount+1)
		}

		message := "npm cache corruption detected. Auto-cleanup failed, please manually run: npm cache clean --force"
		return mcpProtocolFailureResult(message), connectErr
	}

	if strings.Contains(strings.ToLower(errorMessage), "timeout") ||
		strings.Contains(errorMessage, "ETIMEDOUT") {
		message := fmt.Sprintf(
			"Connection timed out. The MCP server %q may be taking too long to start. Check network and try again.",
			transport.Command,
		)
		return mcpProtocolFailureResult(message), connectErr
	}

	return mcpProtocolFailureResult(errorMessage), connectErr
}

/**
 * 测试SSE连接的通用实现
 * 使用 MCP SDK 进行正确的协议通信
 */
func (a *AbstractMcpAgent) testSseConnection(
	transport IMcpServerTransportSSE,
) (McpConnectionTestResult, error) {
	request, err := mcpProtocolNewRequest(http.MethodGet, transport.URL, nil, transport.Headers)
	if err != nil {
		return mcpProtocolFailureResult(err.Error()), err
	}

	response, err := a.httpClient().Do(request)
	if err != nil {
		errorMessage := err.Error()
		if strings.Contains(strings.ToLower(errorMessage), "401") ||
			strings.Contains(strings.ToLower(errorMessage), "unauthorized") {
			return McpConnectionTestResult{
				Success:   false,
				NeedsAuth: mcpProtocolBoolPtr(true),
				Error:     mcpProtocolStringPtr("Authentication required"),
			}, err
		}

		return mcpProtocolFailureResult(errorMessage), err
	}
	defer mcpProtocolCloseBody(response)

	if response.StatusCode == http.StatusUnauthorized {
		wwwAuthenticate := response.Header.Get("WWW-Authenticate")
		if wwwAuthenticate != "" {
			authMethod := mcpProtocolAuthMethod(wwwAuthenticate)
			return McpConnectionTestResult{
				Success:         false,
				NeedsAuth:       mcpProtocolBoolPtr(true),
				AuthMethod:      &authMethod,
				WWWAuthenticate: &wwwAuthenticate,
				Error:           mcpProtocolStringPtr("Authentication required"),
			}, nil
		}
	}

	clientInfo, err := mcpProtocolClientInfo()
	if err != nil {
		return mcpProtocolFailureResult(err.Error()), err
	}

	tools, connectErr := mcpProtocolConnectSSEAndListTools(
		transport.URL,
		transport.Headers,
		clientInfo.Name,
		clientInfo.Version,
	)
	if connectErr != nil {
		errorMessage := connectErr.Error()
		if strings.Contains(strings.ToLower(errorMessage), "401") ||
			strings.Contains(strings.ToLower(errorMessage), "unauthorized") {
			return McpConnectionTestResult{
				Success:   false,
				NeedsAuth: mcpProtocolBoolPtr(true),
				Error:     mcpProtocolStringPtr("Authentication required"),
			}, connectErr
		}

		return mcpProtocolFailureResult(errorMessage), connectErr
	}

	return McpConnectionTestResult{
		Success: true,
		Tools:   tools,
	}, nil
}

/**
 * 测试HTTP连接的通用实现
 * MCP Streamable HTTP servers may respond with JSON or SSE (text/event-stream).
 * Try raw JSON-RPC first; if the response is SSE, fall back to StreamableHTTPClientTransport.
 */
func (a *AbstractMcpAgent) testHttpConnection(
	transport IMcpServerTransportHTTP,
) (McpConnectionTestResult, error) {
	clientInfo, err := mcpProtocolClientInfo()
	if err != nil {
		return mcpProtocolFailureResult(err.Error()), err
	}

	initializePayload := map[string]any{
		"jsonrpc": mcpProtocolJSONRPCVersion,
		"method":  "initialize",
		"id":      1,
		"params": map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities": map[string]any{
				"tools": map[string]any{},
			},
			"clientInfo": map[string]any{
				"name":    clientInfo.Name,
				"version": clientInfo.Version,
			},
		},
	}

	initializeBody, err := json.Marshal(initializePayload)
	if err != nil {
		return mcpProtocolFailureResult(err.Error()), err
	}

	initializeRequestHeaders := mcpProtocolCloneHeaders(transport.Headers)
	initializeRequestHeaders["Content-Type"] = "application/json"
	initializeRequestHeaders["Accept"] = "application/json, text/event-stream"

	initializeRequest, err := mcpProtocolNewRequest(
		http.MethodPost,
		transport.URL,
		initializeBody,
		initializeRequestHeaders,
	)
	if err != nil {
		return mcpProtocolFailureResult(err.Error()), err
	}

	initializeResponse, err := a.httpClient().Do(initializeRequest)
	if err != nil {
		return mcpProtocolFailureResult(err.Error()), err
	}
	defer mcpProtocolCloseBody(initializeResponse)

	if initializeResponse.StatusCode == http.StatusUnauthorized {
		wwwAuthenticate := initializeResponse.Header.Get("WWW-Authenticate")
		if wwwAuthenticate != "" {
			authMethod := mcpProtocolAuthMethod(wwwAuthenticate)
			return McpConnectionTestResult{
				Success:         false,
				NeedsAuth:       mcpProtocolBoolPtr(true),
				AuthMethod:      &authMethod,
				WWWAuthenticate: &wwwAuthenticate,
				Error:           mcpProtocolStringPtr("Authentication required"),
			}, nil
		}
	}

	if initializeResponse.StatusCode < 200 || initializeResponse.StatusCode >= 300 {
		errorText := fmt.Sprintf(
			"HTTP %d: %s",
			initializeResponse.StatusCode,
			http.StatusText(initializeResponse.StatusCode),
		)
		return mcpProtocolFailureResult(errorText), nil
	}

	contentType := initializeResponse.Header.Get("Content-Type")
	if strings.Contains(contentType, "text/event-stream") {
		return a.testStreamableHttpConnection(IMcpServerTransportStreamableHTTP{
			Type:    McpTransportTypeStreamableHTTP,
			URL:     transport.URL,
			Headers: transport.Headers,
		})
	}

	var initializeResult mcpProtocolJSONRPCResponse
	if err := json.NewDecoder(initializeResponse.Body).Decode(&initializeResult); err != nil {
		return mcpProtocolFailureResult(err.Error()), err
	}

	if initializeResult.Error != nil {
		errorText := mcpProtocolJSONRPCErrorMessage(initializeResult.Error, "Initialize failed")
		return mcpProtocolFailureResult(errorText), nil
	}

	toolsListPayload := map[string]any{
		"jsonrpc": mcpProtocolJSONRPCVersion,
		"method":  "tools/list",
		"id":      2,
		"params":  map[string]any{},
	}

	toolsListBody, err := json.Marshal(toolsListPayload)
	if err != nil {
		return mcpProtocolFailureResult(err.Error()), err
	}

	toolsRequestHeaders := mcpProtocolCloneHeaders(transport.Headers)
	toolsRequestHeaders["Content-Type"] = "application/json"

	toolsRequest, err := mcpProtocolNewRequest(http.MethodPost, transport.URL, toolsListBody, toolsRequestHeaders)
	if err != nil {
		return mcpProtocolFailureResult(err.Error()), err
	}

	toolsResponse, err := a.httpClient().Do(toolsRequest)
	if err != nil {
		return mcpProtocolFailureResult(err.Error()), err
	}
	defer mcpProtocolCloseBody(toolsResponse)

	if toolsResponse.StatusCode < 200 || toolsResponse.StatusCode >= 300 {
		errorText := fmt.Sprintf("Could not fetch tools: HTTP %d", toolsResponse.StatusCode)
		return McpConnectionTestResult{
			Success: true,
			Tools:   []IMcpTool{},
			Error:   &errorText,
		}, nil
	}

	var toolsResult mcpProtocolToolsListResponse
	if err := json.NewDecoder(toolsResponse.Body).Decode(&toolsResult); err != nil {
		return mcpProtocolFailureResult(err.Error()), err
	}

	if toolsResult.Error != nil {
		errorText := mcpProtocolJSONRPCErrorMessage(toolsResult.Error, "Tools list failed")
		return McpConnectionTestResult{
			Success: true,
			Tools:   []IMcpTool{},
			Error:   &errorText,
		}, nil
	}

	return McpConnectionTestResult{
		Success: true,
		Tools:   mcpProtocolMapTools(toolsResult.Result.Tools),
	}, nil
}

/**
 * 测试Streamable HTTP连接的通用实现
 * 使用 MCP SDK 进行正确的协议通信
 */
func (a *AbstractMcpAgent) testStreamableHttpConnection(
	transport IMcpServerTransportStreamableHTTP,
) (McpConnectionTestResult, error) {
	clientInfo, err := mcpProtocolClientInfo()
	if err != nil {
		return mcpProtocolFailureResult(err.Error()), err
	}

	tools, connectErr := mcpProtocolConnectStreamableHTTPAndListTools(
		transport.URL,
		transport.Headers,
		clientInfo.Name,
		clientInfo.Version,
	)
	if connectErr != nil {
		return mcpProtocolFailureResult(connectErr.Error()), connectErr
	}

	return McpConnectionTestResult{
		Success: true,
		Tools:   tools,
	}, nil
}

func (a *AbstractMcpAgent) httpClient() *http.Client {
	timeoutMs := mcpProtocolDefaultTimeoutMs
	if a != nil && a.timeout > 0 {
		timeoutMs = a.timeout
	}

	return &http.Client{
		Timeout: time.Duration(timeoutMs) * time.Millisecond,
	}
}

type mcpProtocolClientRuntimeInfo struct {
	Name    string
	Version string
}

type mcpProtocolJSONRPCError struct {
	Message string `json:"message"`
}

type mcpProtocolJSONRPCResponse struct {
	Error *mcpProtocolJSONRPCError `json:"error,omitempty"`
}

type mcpProtocolTool struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
}

type mcpProtocolToolsListResponse struct {
	Result struct {
		Tools []mcpProtocolTool `json:"tools"`
	} `json:"result"`
	Error *mcpProtocolJSONRPCError `json:"error,omitempty"`
}

func mcpProtocolExtractTransport(serverOrTransport any) (IMcpServerTransport, error) {
	switch typed := serverOrTransport.(type) {
	case IMcpServer:
		return typed.Transport, nil
	case *IMcpServer:
		if typed == nil {
			return nil, errors.New("Unsupported transport type")
		}
		return typed.Transport, nil
	case IMcpServerTransport:
		return typed, nil
	default:
		return nil, errors.New("Unsupported transport type")
	}
}

func mcpProtocolFailureResult(message string) McpConnectionTestResult {
	return McpConnectionTestResult{
		Success: false,
		Error:   mcpProtocolStringPtr(message),
	}
}

func mcpProtocolMapTools(tools []mcpProtocolTool) []IMcpTool {
	result := make([]IMcpTool, 0, len(tools))
	for _, tool := range tools {
		result = append(result, IMcpTool{
			Name:        tool.Name,
			Description: tool.Description,
		})
	}
	return result
}

func mcpProtocolNewRequest(
	method string,
	url string,
	body []byte,
	headers map[string]string,
) (*http.Request, error) {
	var requestBody *bytes.Reader
	if body == nil {
		requestBody = bytes.NewReader([]byte{})
	} else {
		requestBody = bytes.NewReader(body)
	}

	request, err := http.NewRequest(method, url, requestBody)
	if err != nil {
		return nil, err
	}

	for key, value := range headers {
		request.Header.Set(key, value)
	}

	return request, nil
}

func mcpProtocolCloseBody(response *http.Response) {
	if response == nil || response.Body == nil {
		return
	}

	if err := response.Body.Close(); err != nil {
		log.Printf("[McpProtocol] Failed to close HTTP response body: %v", err)
	}
}

func mcpProtocolJSONRPCErrorMessage(errPayload *mcpProtocolJSONRPCError, fallback string) string {
	if errPayload == nil || errPayload.Message == "" {
		return fallback
	}

	return errPayload.Message
}

func mcpProtocolAuthMethod(wwwAuthenticate string) string {
	if strings.Contains(strings.ToLower(wwwAuthenticate), "bearer") {
		return "oauth"
	}

	return "basic"
}

func mcpProtocolClientInfo() (mcpProtocolClientRuntimeInfo, error) {
	// TODO(refactor-go): Replace the placeholder below with the direct call:
	// services := platform.GetPlatformServices()
	// return mcpProtocolClientRuntimeInfo{
	//   Name: services.Paths.GetName(),
	//   Version: services.Paths.GetVersion(),
	// }, nil
	return mcpProtocolClientRuntimeInfo{}, mcpProtocolTodo(
		"wire common/platform.GetPlatformServices().Paths.GetName()/GetVersion() in process/services/mcpServices/McpProtocol.go",
	)
}

func mcpProtocolConnectStdioAndListTools(
	command string,
	args []string,
	env map[string]string,
	clientName string,
	clientVersion string,
) ([]IMcpTool, error) {
	_, _, _, _, _ = command, args, env, clientName, clientVersion

	// TODO(refactor-go): Replace the placeholder below with the direct MCP SDK
	// stdio client connection and listTools() call.
	return nil, mcpProtocolTodo(
		"wire @modelcontextprotocol/sdk stdio client connect/listTools in process/services/mcpServices/McpProtocol.go",
	)
}

func mcpProtocolConnectSSEAndListTools(
	url string,
	headers map[string]string,
	clientName string,
	clientVersion string,
) ([]IMcpTool, error) {
	_, _, _, _ = url, headers, clientName, clientVersion

	// TODO(refactor-go): Replace the placeholder below with the direct MCP SDK
	// SSE client connection and listTools() call.
	return nil, mcpProtocolTodo(
		"wire @modelcontextprotocol/sdk SSE client connect/listTools in process/services/mcpServices/McpProtocol.go",
	)
}

func mcpProtocolConnectStreamableHTTPAndListTools(
	url string,
	headers map[string]string,
	clientName string,
	clientVersion string,
) ([]IMcpTool, error) {
	_, _, _, _ = url, headers, clientName, clientVersion

	// TODO(refactor-go): Replace the placeholder below with the direct MCP SDK
	// Streamable HTTP client connection and listTools() call.
	return nil, mcpProtocolTodo(
		"wire @modelcontextprotocol/sdk StreamableHTTP client connect/listTools in process/services/mcpServices/McpProtocol.go",
	)
}

func mcpProtocolGetEnhancedEnv(customEnv map[string]string) (map[string]string, error) {
	_ = customEnv

	// TODO(refactor-go): Replace the placeholder below with the direct call:
	// return processutils.GetEnhancedEnv(customEnv), nil
	return nil, mcpProtocolTodo(
		"wire process/utils.GetEnhancedEnv() in process/services/mcpServices/McpProtocol.go",
	)
}

func mcpProtocolResolveNpxPath(env map[string]string) (string, error) {
	_ = env

	// TODO(refactor-go): Replace the placeholder below with the direct call:
	// return processutils.ResolveNpxPath(env), nil
	return "", mcpProtocolTodo(
		"wire process/utils.ResolveNpxPath() in process/services/mcpServices/McpProtocol.go",
	)
}

func mcpProtocolCleanupNpxCache() error {
	// TODO(refactor-go): Replace the placeholder below with the direct calls:
	// _, err := processutils.SafeExec(\"npm cache clean --force\")
	// if err != nil { return err }
	// return os.RemoveAll(processutils.GetNpxCacheDir())
	return mcpProtocolTodo(
		"wire process/utils.SafeExec() and process/utils.GetNpxCacheDir() in process/services/mcpServices/McpProtocol.go",
	)
}

func mcpProtocolErrorCode(err error) string {
	if err == nil {
		return ""
	}

	message := err.Error()
	switch {
	case strings.Contains(message, "ENOENT"):
		return "ENOENT"
	case strings.Contains(message, "EACCES"):
		return "EACCES"
	case strings.Contains(message, "ENOTEMPTY"):
		return "ENOTEMPTY"
	case strings.Contains(message, "ETIMEDOUT"):
		return "ETIMEDOUT"
	default:
		return ""
	}
}

func mcpProtocolCloneHeaders(headers map[string]string) map[string]string {
	if headers == nil {
		return map[string]string{}
	}

	cloned := make(map[string]string, len(headers))
	for key, value := range headers {
		cloned[key] = value
	}

	return cloned
}

func mcpProtocolStringPtr(value string) *string {
	return &value
}

func mcpProtocolBoolPtr(value bool) *bool {
	return &value
}

func mcpProtocolTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
