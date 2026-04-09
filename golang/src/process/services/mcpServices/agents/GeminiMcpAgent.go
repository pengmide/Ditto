/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package agents

import (
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"
)

// GeminiMcpAgent mirrors src/process/services/mcpServices/agents/GeminiMcpAgent.ts.
//
// TODO(refactor-go): Replace the file-local protocol placeholders below with
// the shared Go mirror of src/process/services/mcpServices/McpProtocol.ts once
// golang/src/process/services/mcpServices/McpProtocol.go exposes stable types
// and the common AbstractMcpAgent equivalent.
//
// TODO(refactor-go): Replace the file-local config / transport / exec
// placeholders below with direct imports from:
// - golang/src/common/config/storage.go
// - golang/src/process/utils/shellEnv.go
// - golang/src/process/utils/safeExec.go
// once those packages stop pulling unresolved empty placeholder files into this
// file's compile path.
//
// TODO(refactor-go): Wire geminiMcpAgentTestMcpConnection to the canonical MCP
// connection test implementation once the shared MCP service / protocol layer
// is migrated beyond empty placeholders.

const (
	geminiMcpAgentBackend          = "gemini"
	geminiMcpAgentDefaultTimeoutMs = int64(30000)
	geminiMcpAgentCommandTimeoutMs = int64(5000)
	geminiMcpAgentMaxRetries       = 3
	geminiMcpAgentRetryDelay       = 500 * time.Millisecond
)

var (
	geminiMcpListANSIRegexp        = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	geminiMcpListBracketANSIRegexp = regexp.MustCompile(`\[[0-9;]*m`)
	geminiMcpListLineRegexp        = regexp.MustCompile(`[✓✗]\s+([^:]+):\s+(.+?)\s+\(([^)]+)\)\s*-\s*(Connected|Disconnected)`)
	geminiMcpListMarkerRegexp      = regexp.MustCompile(`[✓✗]\s+[^:]+:`)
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

type McpServerStatus string

const (
	McpServerStatusConnected    McpServerStatus = "connected"
	McpServerStatusDisconnected McpServerStatus = "disconnected"
)

type IMcpTool struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
}

type IMcpServer struct {
	ID           string              `json:"id"`
	Name         string              `json:"name"`
	Transport    IMcpServerTransport `json:"transport"`
	Tools        []IMcpTool          `json:"tools,omitempty"`
	Enabled      bool                `json:"enabled"`
	Status       *McpServerStatus    `json:"status,omitempty"`
	CreatedAt    int64               `json:"createdAt"`
	UpdatedAt    int64               `json:"updatedAt"`
	Description  *string             `json:"description,omitempty"`
	OriginalJSON string              `json:"originalJson"`
}

type ExecResult struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
}

type SafeExecOptions struct {
	Timeout int64             `json:"timeout,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// McpOperationResult mirrors the result shape from McpProtocol.ts.
type McpOperationResult struct {
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

// McpConnectionTestResult mirrors the result shape from McpProtocol.ts.
type McpConnectionTestResult struct {
	Success         bool       `json:"success"`
	Tools           []IMcpTool `json:"tools,omitempty"`
	Error           *string    `json:"error,omitempty"`
	NeedsAuth       *bool      `json:"needsAuth,omitempty"`
	AuthMethod      *string    `json:"authMethod,omitempty"`
	WWWAuthenticate *string    `json:"wwwAuthenticate,omitempty"`
}

var (
	geminiMcpAgentGetEnhancedEnv    func() map[string]string
	geminiMcpAgentSafeExec          func(string, SafeExecOptions) (ExecResult, error)
	geminiMcpAgentTestMcpConnection func(IMcpServerTransport) (McpConnectionTestResult, error)
)

// GeminiMcpAgent mirrors the TS GeminiMcpAgent class.
type GeminiMcpAgent struct {
	mu      sync.Mutex
	backend string
	timeout int64
}

type geminiDetectedOriginalJSON struct {
	McpServers map[string]geminiDetectedOriginalServer `json:"mcpServers"`
}

type geminiDetectedOriginalServer struct {
	Command     string           `json:"command,omitempty"`
	Args        []string         `json:"args,omitempty"`
	URL         string           `json:"url,omitempty"`
	Type        McpTransportType `json:"type,omitempty"`
	Description string           `json:"description"`
}

// NewGeminiMcpAgent mirrors new GeminiMcpAgent().
func NewGeminiMcpAgent() *GeminiMcpAgent {
	return &GeminiMcpAgent{
		backend: geminiMcpAgentBackend,
		timeout: geminiMcpAgentDefaultTimeoutMs,
	}
}

// GetSupportedTransports mirrors getSupportedTransports().
func (a *GeminiMcpAgent) GetSupportedTransports() []string {
	return []string{"stdio", "sse", "http", "streamable_http"}
}

// GetBackendType mirrors getBackendType().
func (a *GeminiMcpAgent) GetBackendType() string {
	return a.backend
}

// TestMcpConnection keeps only the direct call edge to the shared MCP
// connection-test runtime.
func (a *GeminiMcpAgent) TestMcpConnection(serverOrTransport any) (McpConnectionTestResult, error) {
	transport, err := geminiExtractTransport(serverOrTransport)
	if err != nil {
		result := McpConnectionTestResult{
			Success: false,
			Error:   geminiStringPtr(err.Error()),
		}
		return result, err
	}

	if geminiMcpAgentTestMcpConnection == nil {
		todoErr := geminiTodo(
			"wire process/services/mcpServices/McpProtocol.testMcpConnection() into geminiMcpAgentTestMcpConnection",
		)
		result := McpConnectionTestResult{
			Success: false,
			Error:   geminiStringPtr(todoErr.Error()),
		}
		return result, todoErr
	}

	return geminiMcpAgentTestMcpConnection(transport)
}

// DetectMcpServers mirrors detectMcpServers().
func (a *GeminiMcpAgent) DetectMcpServers(cliPath ...string) []IMcpServer {
	_ = cliPath

	a.mu.Lock()
	defer a.mu.Unlock()

	var lastErr error

	for attempt := 1; attempt <= geminiMcpAgentMaxRetries; attempt++ {
		if attempt == 1 {
			log.Printf("[GeminiMcpAgent] Starting MCP detection...")
		} else {
			log.Printf("[GeminiMcpAgent] Retrying detection (attempt %d/%d)...", attempt, geminiMcpAgentMaxRetries)
			time.Sleep(geminiMcpAgentRetryDelay)
		}

		mcpServers, err := a.detectMcpServersOnce()
		if err == nil {
			return mcpServers
		}

		lastErr = err
		log.Printf("[GeminiMcpAgent] Detection attempt %d failed: %s", attempt, err.Error())
	}

	log.Printf("[GeminiMcpAgent] All detection attempts failed. Last error: %v", lastErr)
	return []IMcpServer{}
}

func (a *GeminiMcpAgent) detectMcpServersOnce() ([]IMcpServer, error) {
	options := geminiGetExecEnv()
	options.Timeout = a.timeout

	result, err := geminiSafeExec("gemini mcp list", options)
	if err != nil {
		return nil, err
	}

	if strings.Contains(result.Stdout, "No MCP servers configured") || strings.TrimSpace(result.Stdout) == "" {
		log.Printf("[GeminiMcpAgent] No MCP servers configured")
		return []IMcpServer{}, nil
	}

	lines := strings.Split(result.Stdout, "\n")
	mcpServers := make([]IMcpServer, 0)

	for _, line := range lines {
		cleanLine := geminiCleanListLine(line)
		matches := geminiMcpListLineRegexp.FindStringSubmatch(cleanLine)
		if len(matches) != 5 {
			continue
		}

		name := strings.TrimSpace(matches[1])
		commandStr := strings.TrimSpace(matches[2])
		transportText := strings.TrimSpace(matches[3])
		statusText := strings.TrimSpace(matches[4])
		if name == "" || commandStr == "" {
			continue
		}

		commandParts := strings.Fields(commandStr)
		if len(commandParts) == 0 {
			continue
		}

		transportObj, originalJSON, ok := geminiBuildDetectedTransport(commandStr, transportText, name, commandParts)
		if !ok {
			continue
		}

		tools := make([]IMcpTool, 0)
		if statusText == "Connected" {
			testResult, testErr := a.TestMcpConnection(transportObj)
			if testErr != nil {
				log.Printf("[GeminiMcpAgent] Failed to get tools for %s: %v", name, testErr)
			} else if len(testResult.Tools) > 0 {
				tools = append(tools, testResult.Tools...)
			}
		}

		status := McpServerStatusDisconnected
		if statusText == "Connected" {
			status = McpServerStatusConnected
		}

		now := time.Now().UnixMilli()
		description := ""
		statusCopy := status
		mcpServers = append(mcpServers, IMcpServer{
			ID:           fmt.Sprintf("gemini_%s", name),
			Name:         name,
			Transport:    transportObj,
			Tools:        tools,
			Enabled:      true,
			Status:       &statusCopy,
			CreatedAt:    now,
			UpdatedAt:    now,
			Description:  &description,
			OriginalJSON: originalJSON,
		})
	}

	log.Printf("[GeminiMcpAgent] Detection complete: found %d server(s)", len(mcpServers))

	hasConfigHeader := strings.Contains(result.Stdout, "Configured MCP servers:")
	hasServerLines := false
	for _, line := range lines {
		if geminiMcpListMarkerRegexp.MatchString(line) {
			hasServerLines = true
			break
		}
	}
	if hasConfigHeader && hasServerLines && len(mcpServers) == 0 {
		return nil, fmt.Errorf("output appears truncated: found server markers but parsed 0 servers")
	}

	return mcpServers, nil
}

// InstallMcpServers mirrors installMcpServers().
func (a *GeminiMcpAgent) InstallMcpServers(mcpServers []IMcpServer) (result McpOperationResult) {
	a.mu.Lock()
	defer a.mu.Unlock()

	result = McpOperationResult{Success: true}

	defer func() {
		if recovered := recover(); recovered != nil {
			result = geminiFailureResult(fmt.Sprint(recovered))
		}
	}()

	options := geminiGetExecEnv()
	options.Timeout = geminiMcpAgentCommandTimeoutMs

	for _, server := range mcpServers {
		if stdioTransport, ok := geminiAsStdioTransport(server.Transport); ok {
			command := fmt.Sprintf(
				"gemini mcp add %s %s",
				geminiDoubleQuote(server.Name),
				geminiDoubleQuote(stdioTransport.Command),
			)
			if len(stdioTransport.Args) > 0 {
				quotedArgs := make([]string, 0, len(stdioTransport.Args))
				for _, arg := range stdioTransport.Args {
					quotedArgs = append(quotedArgs, geminiDoubleQuote(arg))
				}
				command += " " + strings.Join(quotedArgs, " ")
			}
			command += " -s user"

			if _, err := geminiSafeExec(command, options); err != nil {
				log.Printf("Failed to add MCP %s to Gemini: %v", server.Name, err)
			} else {
				log.Printf("[GeminiMcpAgent] Added MCP server: %s", server.Name)
			}
			continue
		}

		transportFlag, url, ok := geminiAsRemoteTransport(server.Transport)
		if !ok {
			continue
		}

		command := fmt.Sprintf(
			"gemini mcp add %s %s --transport %s -s user",
			geminiDoubleQuote(server.Name),
			geminiDoubleQuote(url),
			transportFlag,
		)

		if _, err := geminiSafeExec(command, options); err != nil {
			log.Printf("Failed to add MCP %s to Gemini: %v", server.Name, err)
		} else {
			log.Printf("[GeminiMcpAgent] Added MCP server: %s", server.Name)
		}
	}

	return result
}

// RemoveMcpServer mirrors removeMcpServer().
func (a *GeminiMcpAgent) RemoveMcpServer(mcpServerName string) (result McpOperationResult) {
	a.mu.Lock()
	defer a.mu.Unlock()

	result = McpOperationResult{Success: true}

	defer func() {
		if recovered := recover(); recovered != nil {
			result = geminiFailureResult(fmt.Sprint(recovered))
		}
	}()

	options := geminiGetExecEnv()
	options.Timeout = geminiMcpAgentCommandTimeoutMs

	removeCommand := fmt.Sprintf("gemini mcp remove %s -s user", geminiDoubleQuote(mcpServerName))
	userResult, userErr := geminiSafeExec(removeCommand, options)
	if userErr == nil {
		switch {
		case strings.Contains(userResult.Stdout, "removed"):
			log.Printf("[GeminiMcpAgent] Removed MCP server: %s", mcpServerName)
			return result
		case strings.Contains(userResult.Stdout, "not found"):
			userErr = fmt.Errorf("Server not found in user scope")
		default:
			return result
		}
	}

	removeCommand = fmt.Sprintf("gemini mcp remove %s -s project", geminiDoubleQuote(mcpServerName))
	projectResult, projectErr := geminiSafeExec(removeCommand, options)
	if projectErr == nil {
		if strings.Contains(projectResult.Stdout, "removed") {
			log.Printf("[GeminiMcpAgent] Removed MCP server from project: %s", mcpServerName)
		}
		return result
	}

	if userErr != nil && strings.Contains(geminiErrorText(userErr), "not found") {
		return result
	}

	if userErr != nil {
		return geminiFailureResult(geminiErrorText(userErr))
	}

	return geminiFailureResult(geminiErrorText(projectErr))
}

func geminiAsRemoteTransport(transport IMcpServerTransport) (transportFlag string, url string, ok bool) {
	switch typed := transport.(type) {
	case IMcpServerTransportSSE:
		return "sse", typed.URL, true
	case *IMcpServerTransportSSE:
		if typed == nil {
			return "", "", false
		}
		return "sse", typed.URL, true
	case IMcpServerTransportHTTP:
		return "http", typed.URL, true
	case *IMcpServerTransportHTTP:
		if typed == nil {
			return "", "", false
		}
		return "http", typed.URL, true
	case IMcpServerTransportStreamableHTTP:
		return "http", typed.URL, true
	case *IMcpServerTransportStreamableHTTP:
		if typed == nil {
			return "", "", false
		}
		return "http", typed.URL, true
	default:
		return "", "", false
	}
}

func geminiAsStdioTransport(transport IMcpServerTransport) (IMcpServerTransportStdio, bool) {
	switch typed := transport.(type) {
	case IMcpServerTransportStdio:
		return IMcpServerTransportStdio{
			Type:    typed.Type,
			Command: typed.Command,
			Args:    geminiCopyStringSlice(typed.Args),
			Env:     geminiCopyStringMap(typed.Env),
		}, true
	case *IMcpServerTransportStdio:
		if typed == nil {
			return IMcpServerTransportStdio{}, false
		}
		return IMcpServerTransportStdio{
			Type:    typed.Type,
			Command: typed.Command,
			Args:    geminiCopyStringSlice(typed.Args),
			Env:     geminiCopyStringMap(typed.Env),
		}, true
	default:
		return IMcpServerTransportStdio{}, false
	}
}

func geminiBuildDetectedOriginalJSON(
	name string,
	transportType McpTransportType,
	command string,
	args []string,
	url string,
) string {
	server := geminiDetectedOriginalServer{
		Description: "Detected from Google Gemini CLI",
	}
	if transportType == McpTransportTypeStdio {
		server.Command = command
		server.Args = geminiCopyStringSlice(args)
	} else {
		server.URL = url
		server.Type = transportType
	}

	payload, err := json.MarshalIndent(
		geminiDetectedOriginalJSON{
			McpServers: map[string]geminiDetectedOriginalServer{
				name: server,
			},
		},
		"",
		"  ",
	)
	if err != nil {
		return ""
	}

	return string(payload)
}

func geminiBuildDetectedTransport(
	commandStr string,
	transportText string,
	name string,
	commandParts []string,
) (IMcpServerTransport, string, bool) {
	switch McpTransportType(transportText) {
	case McpTransportTypeStdio:
		transportObj := IMcpServerTransportStdio{
			Type:    McpTransportTypeStdio,
			Command: commandParts[0],
			Args:    geminiCopyStringSlice(commandParts[1:]),
			Env:     map[string]string{},
		}
		return transportObj, geminiBuildDetectedOriginalJSON(
			name,
			McpTransportTypeStdio,
			commandParts[0],
			commandParts[1:],
			"",
		), true
	case McpTransportTypeSSE:
		transportObj := IMcpServerTransportSSE{
			Type: McpTransportTypeSSE,
			URL:  commandStr,
		}
		return transportObj, geminiBuildDetectedOriginalJSON(
			name,
			McpTransportTypeSSE,
			"",
			nil,
			commandStr,
		), true
	case McpTransportTypeHTTP:
		transportObj := IMcpServerTransportHTTP{
			Type: McpTransportTypeHTTP,
			URL:  commandStr,
		}
		return transportObj, geminiBuildDetectedOriginalJSON(
			name,
			McpTransportTypeHTTP,
			"",
			nil,
			commandStr,
		), true
	default:
		return nil, "", false
	}
}

func geminiCleanListLine(line string) string {
	line = geminiMcpListANSIRegexp.ReplaceAllString(line, "")
	line = geminiMcpListBracketANSIRegexp.ReplaceAllString(line, "")
	return strings.TrimSpace(line)
}

func geminiCopyStringMap(source map[string]string) map[string]string {
	if len(source) == 0 {
		return map[string]string{}
	}

	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func geminiCopyStringSlice(source []string) []string {
	if len(source) == 0 {
		return []string{}
	}
	result := make([]string, len(source))
	copy(result, source)
	return result
}

func geminiDoubleQuote(value string) string {
	replacer := strings.NewReplacer(
		`\\`, `\\\\`,
		`"`, `\"`,
		"$", `\$`,
		"`", "\\`",
		"\n", `\n`,
		"\r", `\r`,
	)
	return `"` + replacer.Replace(value) + `"`
}

func geminiErrorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func geminiExtractTransport(serverOrTransport any) (IMcpServerTransport, error) {
	switch typed := serverOrTransport.(type) {
	case IMcpServer:
		if typed.Transport == nil {
			return nil, fmt.Errorf("MCP server %q has no transport", typed.Name)
		}
		return typed.Transport, nil
	case *IMcpServer:
		if typed == nil || typed.Transport == nil {
			return nil, fmt.Errorf("MCP server has no transport")
		}
		return typed.Transport, nil
	case IMcpServerTransport:
		if typed == nil {
			return nil, fmt.Errorf("MCP transport is nil")
		}
		return typed, nil
	default:
		return nil, fmt.Errorf("unsupported MCP connection input type %T", serverOrTransport)
	}
}

func geminiFailureResult(message string) McpOperationResult {
	return McpOperationResult{
		Success: false,
		Error:   geminiStringPtr(message),
	}
}

func geminiGetExecEnv() SafeExecOptions {
	env := map[string]string{}
	if geminiMcpAgentGetEnhancedEnv != nil {
		env = geminiMcpAgentGetEnhancedEnv()
	}

	env = geminiCopyStringMap(env)
	env["NODE_OPTIONS"] = ""
	env["TERM"] = "dumb"
	env["NO_COLOR"] = "1"

	return SafeExecOptions{Env: env}
}

func geminiSafeExec(command string, options SafeExecOptions) (ExecResult, error) {
	if geminiMcpAgentSafeExec == nil {
		return ExecResult{}, geminiTodo(
			"wire process/utils/safeExec.go into geminiMcpAgentSafeExec",
		)
	}
	return geminiMcpAgentSafeExec(command, options)
}

func geminiStringPtr(value string) *string {
	return &value
}

func geminiTodo(message string) error {
	return fmt.Errorf("TODO(refactor-go): %s", message)
}
