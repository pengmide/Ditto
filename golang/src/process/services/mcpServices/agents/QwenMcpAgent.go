/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// QwenMcpAgent mirrors src/process/services/mcpServices/agents/QwenMcpAgent.ts.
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
// TODO(refactor-go): Wire qwenMcpAgentTestMcpConnection to the canonical MCP
// connection test implementation once the shared MCP service / protocol layer
// is migrated beyond empty placeholders.

const (
	qwenMcpAgentBackend          = "qwen"
	qwenMcpAgentDefaultTimeoutMs = int64(30000)
	qwenMcpAgentInstallTimeoutMs = int64(5000)
)

var (
	qwenMcpListANSIRegexp = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	qwenMcpListLineRegexp = regexp.MustCompile(`[✓✗]\s+([^:]+):\s+(.+?)\s+\(([^)]+)\)\s*-\s*(Connected|Disconnected)`)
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
	qwenMcpAgentGetEnhancedEnv    func() map[string]string
	qwenMcpAgentSafeExec          func(string, SafeExecOptions) (ExecResult, error)
	qwenMcpAgentTestMcpConnection func(IMcpServerTransport) (McpConnectionTestResult, error)
)

// QwenMcpAgent mirrors the TS QwenMcpAgent class.
type QwenMcpAgent struct {
	mu      sync.Mutex
	backend string
	timeout int64
}

// NewQwenMcpAgent mirrors new QwenMcpAgent().
func NewQwenMcpAgent() *QwenMcpAgent {
	return &QwenMcpAgent{
		backend: qwenMcpAgentBackend,
		timeout: qwenMcpAgentDefaultTimeoutMs,
	}
}

// GetSupportedTransports mirrors getSupportedTransports().
func (a *QwenMcpAgent) GetSupportedTransports() []string {
	return []string{"stdio", "sse", "http"}
}

// GetBackendType mirrors getBackendType().
func (a *QwenMcpAgent) GetBackendType() string {
	return a.backend
}

// TestMcpConnection keeps only the direct call edge to the shared MCP
// connection-test runtime.
func (a *QwenMcpAgent) TestMcpConnection(serverOrTransport any) (McpConnectionTestResult, error) {
	transport, err := qwenExtractTransport(serverOrTransport)
	if err != nil {
		result := McpConnectionTestResult{
			Success: false,
			Error:   qwenStringPtr(err.Error()),
		}
		return result, err
	}

	if qwenMcpAgentTestMcpConnection == nil {
		todoErr := qwenTodo(
			"wire process/services/mcpServices/McpProtocol.testMcpConnection() into qwenMcpAgentTestMcpConnection",
		)
		result := McpConnectionTestResult{
			Success: false,
			Error:   qwenStringPtr(todoErr.Error()),
		}
		return result, todoErr
	}

	return qwenMcpAgentTestMcpConnection(transport)
}

// DetectMcpServers mirrors detectMcpServers().
func (a *QwenMcpAgent) DetectMcpServers(cliPath ...string) []IMcpServer {
	_ = cliPath

	a.mu.Lock()
	defer a.mu.Unlock()

	options := qwenGetExecEnv()
	options.Timeout = a.timeout

	result, err := qwenSafeExec("qwen mcp list", options)
	if err != nil {
		log.Printf("[QwenMcpAgent] Failed to get Qwen Code MCP config: %v", err)
		return []IMcpServer{}
	}

	trimmedOutput := strings.TrimSpace(result.Stdout)
	if trimmedOutput == "" || trimmedOutput == "No MCP servers configured." {
		log.Printf("[QwenMcpAgent] No MCP servers configured")
		return []IMcpServer{}
	}

	mcpServers := make([]IMcpServer, 0)
	for _, line := range strings.Split(result.Stdout, "\n") {
		cleanLine := qwenCleanListLine(line)
		matches := qwenMcpListLineRegexp.FindStringSubmatch(cleanLine)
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

		var transportObj IMcpServerTransport
		var originalJSON string
		switch McpTransportType(transportText) {
		case McpTransportTypeStdio:
			transportObj = IMcpServerTransportStdio{
				Type:    McpTransportTypeStdio,
				Command: commandParts[0],
				Args:    qwenCopyStringSlice(commandParts[1:]),
				Env:     map[string]string{},
			}
			originalJSON = qwenBuildDetectedOriginalJSON(
				name,
				McpTransportTypeStdio,
				commandParts[0],
				commandParts[1:],
				"",
			)
		case McpTransportTypeSSE:
			transportObj = IMcpServerTransportSSE{
				Type: McpTransportTypeSSE,
				URL:  commandStr,
			}
			originalJSON = qwenBuildDetectedOriginalJSON(name, McpTransportTypeSSE, "", nil, commandStr)
		case McpTransportTypeHTTP:
			transportObj = IMcpServerTransportHTTP{
				Type: McpTransportTypeHTTP,
				URL:  commandStr,
			}
			originalJSON = qwenBuildDetectedOriginalJSON(name, McpTransportTypeHTTP, "", nil, commandStr)
		default:
			continue
		}

		tools := make([]IMcpTool, 0)
		if statusText == "Connected" {
			testResult, testErr := a.TestMcpConnection(transportObj)
			if testErr != nil {
				log.Printf("[QwenMcpAgent] Failed to get tools for %s: %v", name, testErr)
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
			ID:           fmt.Sprintf("qwen_%s", name),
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

	log.Printf("[QwenMcpAgent] Detection complete: found %d server(s)", len(mcpServers))
	return mcpServers
}

// InstallMcpServers mirrors installMcpServers().
func (a *QwenMcpAgent) InstallMcpServers(mcpServers []IMcpServer) (result McpOperationResult) {
	a.mu.Lock()
	defer a.mu.Unlock()

	result = McpOperationResult{Success: true}

	defer func() {
		if recovered := recover(); recovered != nil {
			result = qwenFailureResult(fmt.Sprint(recovered))
		}
	}()

	options := qwenGetExecEnv()
	options.Timeout = qwenMcpAgentInstallTimeoutMs

	for _, server := range mcpServers {
		if stdioTransport, ok := qwenAsStdioTransport(server.Transport); ok {
			command := fmt.Sprintf(
				"qwen mcp add %s %s",
				qwenShellQuote(server.Name),
				qwenShellQuote(stdioTransport.Command),
			)
			for _, arg := range stdioTransport.Args {
				command += " " + qwenShellQuote(arg)
			}

			for key, value := range stdioTransport.Env {
				command += fmt.Sprintf(" --env %s", qwenShellQuote(fmt.Sprintf("%s=%s", key, value)))
			}

			command += " -s user"

			if _, err := qwenSafeExec(command, options); err != nil {
				log.Printf("Failed to add MCP %s to Qwen Code: %v", server.Name, err)
			}
			continue
		}

		transportFlag, url, headers, ok := qwenAsRemoteTransport(server.Transport)
		if !ok {
			continue
		}

		command := fmt.Sprintf(
			"qwen mcp add %s %s --transport %s",
			qwenShellQuote(server.Name),
			qwenShellQuote(url),
			transportFlag,
		)
		for key, value := range headers {
			command += fmt.Sprintf(" --header %s", qwenShellQuote(fmt.Sprintf("%s: %s", key, value)))
		}
		command += " -s user"

		if _, err := qwenSafeExec(command, options); err != nil {
			log.Printf("Failed to add MCP %s to Qwen Code: %v", server.Name, err)
		}
	}

	return result
}

// RemoveMcpServer mirrors removeMcpServer().
func (a *QwenMcpAgent) RemoveMcpServer(mcpServerName string) (result McpOperationResult) {
	a.mu.Lock()
	defer a.mu.Unlock()

	result = McpOperationResult{Success: true}

	defer func() {
		if recovered := recover(); recovered != nil {
			result = qwenFailureResult(fmt.Sprint(recovered))
		}
	}()

	options := qwenGetExecEnv()
	options.Timeout = qwenMcpAgentInstallTimeoutMs

	removeCommand := fmt.Sprintf("qwen mcp remove %s -s user", qwenShellQuote(mcpServerName))
	userResult, userErr := qwenSafeExec(removeCommand, options)
	if userErr == nil {
		switch {
		case strings.Contains(userResult.Stdout, "removed from user settings"):
			return result
		case strings.Contains(userResult.Stdout, "not found in user"):
			userErr = errors.New("server not found in user settings")
		default:
			return result
		}
	}

	removeCommand = fmt.Sprintf("qwen mcp remove %s -s project", qwenShellQuote(mcpServerName))
	projectResult, projectErr := qwenSafeExec(removeCommand, options)
	if projectErr == nil {
		switch {
		case strings.Contains(projectResult.Stdout, "removed from project settings"):
			return result
		case strings.Contains(projectResult.Stdout, "not found in project"):
			projectErr = fmt.Errorf("server not found in project settings: %w", userErr)
		default:
			return result
		}
	}

	if projectErr != nil {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			log.Printf("[QwenMcpAgent] Failed to resolve home directory for config fallback: %v", err)
			return result
		}

		configPath := filepath.Join(homeDir, ".qwen", "client_config.json")
		if _, err := os.Stat(configPath); err != nil {
			if os.IsNotExist(err) {
				return result
			}

			log.Printf("[QwenMcpAgent] Failed to stat config file %s: %v", configPath, err)
			return result
		}

		configBytes, err := os.ReadFile(configPath)
		if err != nil {
			log.Printf("[QwenMcpAgent] Failed to update config file %s: %v", configPath, err)
			return result
		}

		var config map[string]any
		if err := json.Unmarshal(configBytes, &config); err != nil {
			log.Printf("[QwenMcpAgent] Failed to update config file %s: %v", configPath, err)
			return result
		}

		mcpServersValue, ok := config["mcpServers"]
		if !ok {
			return result
		}

		mcpServersMap, ok := mcpServersValue.(map[string]any)
		if !ok {
			return result
		}

		if _, exists := mcpServersMap[mcpServerName]; exists {
			delete(mcpServersMap, mcpServerName)
			config["mcpServers"] = mcpServersMap

			updatedBytes, err := json.MarshalIndent(config, "", "  ")
			if err != nil {
				log.Printf("[QwenMcpAgent] Failed to update config file %s: %v", configPath, err)
				return result
			}

			if err := os.WriteFile(configPath, updatedBytes, 0o644); err != nil {
				log.Printf("[QwenMcpAgent] Failed to update config file %s: %v", configPath, err)
				return result
			}
		}
	}

	return result
}

func qwenGetExecEnv() SafeExecOptions {
	env := map[string]string{}
	if qwenMcpAgentGetEnhancedEnv != nil {
		env = qwenMcpAgentGetEnhancedEnv()
	}
	if env == nil {
		env = map[string]string{}
	}

	env["NODE_OPTIONS"] = ""
	env["TERM"] = "dumb"
	env["NO_COLOR"] = "1"

	return SafeExecOptions{Env: env}
}

func qwenAsStdioTransport(transport IMcpServerTransport) (IMcpServerTransportStdio, bool) {
	switch typed := transport.(type) {
	case IMcpServerTransportStdio:
		return IMcpServerTransportStdio{
			Type:    typed.Type,
			Command: typed.Command,
			Args:    qwenCopyStringSlice(typed.Args),
			Env:     qwenCopyStringMap(typed.Env),
		}, true
	case *IMcpServerTransportStdio:
		if typed == nil {
			return IMcpServerTransportStdio{}, false
		}
		return IMcpServerTransportStdio{
			Type:    typed.Type,
			Command: typed.Command,
			Args:    qwenCopyStringSlice(typed.Args),
			Env:     qwenCopyStringMap(typed.Env),
		}, true
	default:
		return IMcpServerTransportStdio{}, false
	}
}

func qwenAsRemoteTransport(transport IMcpServerTransport) (string, string, map[string]string, bool) {
	switch typed := transport.(type) {
	case IMcpServerTransportSSE:
		return "sse", typed.URL, qwenCopyStringMap(typed.Headers), true
	case *IMcpServerTransportSSE:
		if typed == nil {
			return "", "", nil, false
		}
		return "sse", typed.URL, qwenCopyStringMap(typed.Headers), true
	case IMcpServerTransportHTTP:
		return "http", typed.URL, qwenCopyStringMap(typed.Headers), true
	case *IMcpServerTransportHTTP:
		if typed == nil {
			return "", "", nil, false
		}
		return "http", typed.URL, qwenCopyStringMap(typed.Headers), true
	case IMcpServerTransportStreamableHTTP:
		return "http", typed.URL, qwenCopyStringMap(typed.Headers), true
	case *IMcpServerTransportStreamableHTTP:
		if typed == nil {
			return "", "", nil, false
		}
		return "http", typed.URL, qwenCopyStringMap(typed.Headers), true
	default:
		return "", "", nil, false
	}
}

func qwenExtractTransport(serverOrTransport any) (IMcpServerTransport, error) {
	switch typed := serverOrTransport.(type) {
	case IMcpServer:
		if typed.Transport == nil {
			return nil, errors.New("missing MCP transport")
		}
		return typed.Transport, nil
	case *IMcpServer:
		if typed == nil || typed.Transport == nil {
			return nil, errors.New("missing MCP transport")
		}
		return typed.Transport, nil
	case IMcpServerTransport:
		if typed == nil {
			return nil, errors.New("missing MCP transport")
		}
		return typed, nil
	default:
		return nil, fmt.Errorf("unsupported MCP transport payload: %T", serverOrTransport)
	}
}

func qwenBuildDetectedOriginalJSON(
	name string,
	transportType McpTransportType,
	command string,
	args []string,
	url string,
) string {
	serverConfig := map[string]any{
		"description": "Detected from Qwen CLI",
	}

	if transportType == McpTransportTypeStdio {
		serverConfig["command"] = command
		serverConfig["args"] = qwenCopyStringSlice(args)
	} else {
		serverConfig["url"] = url
		serverConfig["type"] = transportType
	}

	payload := map[string]any{
		"mcpServers": map[string]any{
			name: serverConfig,
		},
	}

	jsonBytes, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		log.Printf("[QwenMcpAgent] Failed to marshal detected original JSON for %s: %v", name, err)
		return ""
	}

	return string(jsonBytes)
}

func qwenCleanListLine(line string) string {
	return strings.TrimSpace(qwenMcpListANSIRegexp.ReplaceAllString(line, ""))
}

func qwenCopyStringMap(input map[string]string) map[string]string {
	if len(input) == 0 {
		return map[string]string{}
	}

	copied := make(map[string]string, len(input))
	for key, value := range input {
		copied[key] = value
	}

	return copied
}

func qwenCopyStringSlice(input []string) []string {
	if len(input) == 0 {
		return []string{}
	}

	copied := make([]string, len(input))
	copy(copied, input)
	return copied
}

func qwenFailureResult(message string) McpOperationResult {
	return McpOperationResult{
		Success: false,
		Error:   qwenStringPtr(message),
	}
}

func qwenSafeExec(command string, options SafeExecOptions) (ExecResult, error) {
	if qwenMcpAgentSafeExec == nil {
		return ExecResult{}, qwenTodo("wire process/utils.SafeExec() into qwenMcpAgentSafeExec")
	}

	return qwenMcpAgentSafeExec(command, options)
}

func qwenShellQuote(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + replacer.Replace(value) + `"`
}

func qwenStringPtr(value string) *string {
	return &value
}

func qwenTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
