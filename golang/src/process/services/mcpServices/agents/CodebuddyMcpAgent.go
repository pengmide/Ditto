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
	"os"
	"path/filepath"
	"sync"
	"time"
)

// CodebuddyMcpAgent mirrors src/process/services/mcpServices/agents/CodebuddyMcpAgent.ts.
//
// TODO(refactor-go): Replace the file-local protocol placeholders below with
// the shared Go mirror of src/process/services/mcpServices/McpProtocol.ts once
// golang/src/process/services/mcpServices/McpProtocol.go exposes stable types
// and the common AbstractMcpAgent equivalent.
//
// TODO(refactor-go): Replace the file-local exec placeholder below with a
// direct import from golang/src/process/utils/safeExec.go once that package
// stops pulling unresolved empty placeholder files into this file's compile
// path.
//
// TODO(refactor-go): Wire codebuddyMcpAgentTestMcpConnection to the canonical
// MCP connection test implementation once the shared MCP service / protocol
// layer is migrated beyond empty placeholders.

const (
	codebuddyMcpAgentBackend          = "codebuddy"
	codebuddyMcpAgentDefaultTimeoutMs = int64(30000)
	codebuddyMcpAgentCommandTimeoutMs = int64(5000)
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

type CodebuddyMcpEntry struct {
	Command       string                    `json:"command,omitempty"`
	Args          []string                  `json:"args,omitempty"`
	Env           map[string]string         `json:"env,omitempty"`
	Type          string                    `json:"type,omitempty"`
	URL           string                    `json:"url,omitempty"`
	TransportType string                    `json:"transportType,omitempty"`
	Headers       map[string]string         `json:"headers,omitempty"`
	Timeout       *int                      `json:"timeout,omitempty"`
	Transport     *codebuddyNestedTransport `json:"transport,omitempty"`
	Disabled      bool                      `json:"disabled,omitempty"`
}

type codebuddyNestedTransport struct {
	Type    string            `json:"type,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

type codebuddyMcpConfig struct {
	McpServers map[string]CodebuddyMcpEntry `json:"mcpServers"`
}

var (
	codebuddyMcpAgentSafeExecFile      func(string, []string, SafeExecOptions) (ExecResult, error)
	codebuddyMcpAgentTestMcpConnection func(IMcpServerTransport) (McpConnectionTestResult, error)
)

// CodebuddyMcpAgent mirrors the TS CodebuddyMcpAgent class.
type CodebuddyMcpAgent struct {
	mu      sync.Mutex
	backend string
	timeout int64
}

// NewCodebuddyMcpAgent mirrors new CodebuddyMcpAgent().
func NewCodebuddyMcpAgent() *CodebuddyMcpAgent {
	return &CodebuddyMcpAgent{
		backend: codebuddyMcpAgentBackend,
		timeout: codebuddyMcpAgentDefaultTimeoutMs,
	}
}

// GetSupportedTransports mirrors getSupportedTransports().
func (a *CodebuddyMcpAgent) GetSupportedTransports() []string {
	return []string{"stdio", "streamable_http", "sse"}
}

// GetBackendType mirrors getBackendType().
func (a *CodebuddyMcpAgent) GetBackendType() string {
	return a.backend
}

// TestMcpConnection keeps only the direct call edge to the shared MCP
// connection-test runtime.
func (a *CodebuddyMcpAgent) TestMcpConnection(serverOrTransport any) (McpConnectionTestResult, error) {
	transport, err := codebuddyExtractTransport(serverOrTransport)
	if err != nil {
		result := McpConnectionTestResult{
			Success: false,
			Error:   codebuddyStringPtr(err.Error()),
		}
		return result, err
	}

	if codebuddyMcpAgentTestMcpConnection == nil {
		todoErr := codebuddyTodo(
			"wire process/services/mcpServices/McpProtocol.testMcpConnection() into codebuddyMcpAgentTestMcpConnection",
		)
		result := McpConnectionTestResult{
			Success: false,
			Error:   codebuddyStringPtr(todoErr.Error()),
		}
		return result, todoErr
	}

	return codebuddyMcpAgentTestMcpConnection(transport)
}

func (a *CodebuddyMcpAgent) getMcpConfigPath() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join("", ".codebuddy", "mcp.json")
	}
	return filepath.Join(homeDir, ".codebuddy", "mcp.json")
}

func (a *CodebuddyMcpAgent) readMcpConfig() map[string]CodebuddyMcpEntry {
	configPath := a.getMcpConfigPath()
	if _, err := os.Stat(configPath); err != nil {
		return nil
	}

	content, err := os.ReadFile(configPath)
	if err != nil {
		return nil
	}

	var parsed codebuddyMcpConfig
	if err := json.Unmarshal(content, &parsed); err != nil {
		return nil
	}

	if parsed.McpServers == nil {
		return nil
	}

	return parsed.McpServers
}

func (a *CodebuddyMcpAgent) resolveTransportType(entry CodebuddyMcpEntry) string {
	raw := entry.TransportType
	if raw == "" && entry.Transport != nil {
		raw = entry.Transport.Type
	}
	if raw == "" {
		raw = entry.Type
	}
	if raw != "" {
		return a.normalizeTransportType(raw)
	}
	if entry.URL != "" && entry.Command == "" {
		return "streamable_http"
	}
	return "stdio"
}

func (a *CodebuddyMcpAgent) normalizeTransportType(transportType string) string {
	if transportType == "streamable-http" {
		return "streamable_http"
	}
	return transportType
}

// DetectMcpServers mirrors detectMcpServers().
func (a *CodebuddyMcpAgent) DetectMcpServers(cliPath ...string) []IMcpServer {
	_ = cliPath

	a.mu.Lock()
	defer a.mu.Unlock()

	mcpServersConfig := a.readMcpConfig()
	if mcpServersConfig == nil {
		return []IMcpServer{}
	}

	mcpServers := make([]IMcpServer, 0, len(mcpServersConfig))

	for name, entry := range mcpServersConfig {
		isDisabled := entry.Disabled
		transportType := a.resolveTransportType(entry)

		var transportObj IMcpServerTransport
		if transportType == string(McpTransportTypeStdio) {
			transportObj = IMcpServerTransportStdio{
				Type:    McpTransportTypeStdio,
				Command: entry.Command,
				Args:    codebuddyCopyStringSlice(entry.Args),
				Env:     codebuddyCopyStringMap(entry.Env),
			}
		} else {
			headers := codebuddyCopyStringMap(entry.Headers)
			if len(headers) == 0 && entry.Transport != nil {
				headers = codebuddyCopyStringMap(entry.Transport.Headers)
			}

			switch transportType {
			case string(McpTransportTypeSSE):
				transportObj = IMcpServerTransportSSE{
					Type:    McpTransportTypeSSE,
					URL:     entry.URL,
					Headers: headers,
				}
			case string(McpTransportTypeHTTP):
				transportObj = IMcpServerTransportHTTP{
					Type:    McpTransportTypeHTTP,
					URL:     entry.URL,
					Headers: headers,
				}
			default:
				transportObj = IMcpServerTransportStreamableHTTP{
					Type:    McpTransportTypeStreamableHTTP,
					URL:     entry.URL,
					Headers: headers,
				}
			}
		}

		tools := []IMcpTool{}
		if !isDisabled {
			testResult, err := a.TestMcpConnection(transportObj)
			if err != nil {
				log.Printf("[CodebuddyMcpAgent] Failed to get tools for %s: %v", name, err)
			} else if len(testResult.Tools) > 0 {
				tools = append(tools, testResult.Tools...)
			}
		}

		status := McpServerStatusConnected
		if isDisabled {
			status = McpServerStatusDisconnected
		}

		description := ""
		now := time.Now().UnixMilli()
		originalJSONBytes, err := json.MarshalIndent(map[string]any{
			"mcpServers": map[string]CodebuddyMcpEntry{
				name: entry,
			},
		}, "", "  ")
		if err != nil {
			originalJSONBytes = []byte("{}")
		}

		statusCopy := status
		mcpServers = append(mcpServers, IMcpServer{
			ID:           fmt.Sprintf("codebuddy_%s", name),
			Name:         name,
			Transport:    transportObj,
			Tools:        tools,
			Enabled:      !isDisabled,
			Status:       &statusCopy,
			CreatedAt:    now,
			UpdatedAt:    now,
			Description:  &description,
			OriginalJSON: string(originalJSONBytes),
		})
	}

	log.Printf("[CodebuddyMcpAgent] Detection complete: found %d server(s)", len(mcpServers))
	return mcpServers
}

// InstallMcpServers mirrors installMcpServers().
func (a *CodebuddyMcpAgent) InstallMcpServers(mcpServers []IMcpServer) (result McpOperationResult) {
	a.mu.Lock()
	defer a.mu.Unlock()

	result = McpOperationResult{Success: true}

	defer func() {
		if recovered := recover(); recovered != nil {
			result = codebuddyFailureResult(fmt.Sprint(recovered))
		}
	}()

	options := codebuddyExecEnv()
	options.Timeout = codebuddyMcpAgentCommandTimeoutMs

	for _, server := range mcpServers {
		if stdioTransport, ok := codebuddyAsStdioTransport(server.Transport); ok {
			args := []string{"mcp", "add", "-s", "user", server.Name, stdioTransport.Command}

			if len(stdioTransport.Args) > 0 || len(stdioTransport.Env) > 0 {
				args = append(args, "--")
				if len(stdioTransport.Args) > 0 {
					args = append(args, stdioTransport.Args...)
				}
			}

			for _, key := range codebuddySortedKeys(stdioTransport.Env) {
				args = append(args, "-e", fmt.Sprintf("%s=%s", key, stdioTransport.Env[key]))
			}

			if _, err := codebuddySafeExecFile("codebuddy", args, options); err != nil {
				log.Printf("Failed to add MCP %s to CodeBuddy: %v", server.Name, err)
			} else {
				log.Printf("[CodebuddyMcpAgent] Added MCP server: %s", server.Name)
			}
			continue
		}

		remoteConfig, ok := codebuddyBuildRemoteConfig(server.Transport)
		if !ok {
			continue
		}

		jsonBytes, err := json.Marshal(remoteConfig)
		if err != nil {
			log.Printf("Failed to add MCP %s to CodeBuddy: %v", server.Name, err)
			continue
		}

		if _, err := codebuddySafeExecFile(
			"codebuddy",
			[]string{"mcp", "add-json", "-s", "user", server.Name, string(jsonBytes)},
			options,
		); err != nil {
			log.Printf("Failed to add MCP %s to CodeBuddy: %v", server.Name, err)
		} else {
			log.Printf("[CodebuddyMcpAgent] Added MCP server: %s", server.Name)
		}
	}

	return result
}

// RemoveMcpServer mirrors removeMcpServer().
func (a *CodebuddyMcpAgent) RemoveMcpServer(mcpServerName string) (result McpOperationResult) {
	a.mu.Lock()
	defer a.mu.Unlock()

	result = McpOperationResult{Success: true}

	defer func() {
		if recovered := recover(); recovered != nil {
			result = codebuddyFailureResult(fmt.Sprint(recovered))
		}
	}()

	options := codebuddyExecEnv()
	options.Timeout = codebuddyMcpAgentCommandTimeoutMs

	scopes := []string{"user", "local", "project"}
	for _, scope := range scopes {
		execResult, err := codebuddySafeExecFile(
			"codebuddy",
			[]string{"mcp", "remove", "-s", scope, mcpServerName},
			options,
		)
		if err == nil {
			if execResult.Stdout != "" && codebuddyStringContains(execResult.Stdout, "removed") {
				log.Printf("[CodebuddyMcpAgent] Removed MCP server from %s scope: %s", scope, mcpServerName)
				return result
			}
			continue
		}

		errorMessage := codebuddyErrorText(err)
		if codebuddyStringContains(errorMessage, "not found") || codebuddyStringContains(errorMessage, "does not exist") {
			continue
		}

		log.Printf("[CodebuddyMcpAgent] Failed to remove from %s scope: %s", scope, errorMessage)
	}

	log.Printf("[CodebuddyMcpAgent] MCP server %s not found in any scope (may already be removed)", mcpServerName)
	return result
}

func codebuddyAsStdioTransport(transport IMcpServerTransport) (IMcpServerTransportStdio, bool) {
	switch typed := transport.(type) {
	case IMcpServerTransportStdio:
		return IMcpServerTransportStdio{
			Type:    typed.Type,
			Command: typed.Command,
			Args:    codebuddyCopyStringSlice(typed.Args),
			Env:     codebuddyCopyStringMap(typed.Env),
		}, true
	case *IMcpServerTransportStdio:
		if typed == nil {
			return IMcpServerTransportStdio{}, false
		}
		return IMcpServerTransportStdio{
			Type:    typed.Type,
			Command: typed.Command,
			Args:    codebuddyCopyStringSlice(typed.Args),
			Env:     codebuddyCopyStringMap(typed.Env),
		}, true
	default:
		return IMcpServerTransportStdio{}, false
	}
}

func codebuddyBuildRemoteConfig(transport IMcpServerTransport) (map[string]any, bool) {
	switch typed := transport.(type) {
	case IMcpServerTransportSSE:
		return codebuddyRemoteConfig("sse", typed.URL, typed.Headers), true
	case *IMcpServerTransportSSE:
		if typed == nil {
			return nil, false
		}
		return codebuddyRemoteConfig("sse", typed.URL, typed.Headers), true
	case IMcpServerTransportStreamableHTTP:
		return codebuddyRemoteConfig("streamable-http", typed.URL, typed.Headers), true
	case *IMcpServerTransportStreamableHTTP:
		if typed == nil {
			return nil, false
		}
		return codebuddyRemoteConfig("streamable-http", typed.URL, typed.Headers), true
	case IMcpServerTransportHTTP:
		return codebuddyRemoteConfig("streamable-http", typed.URL, typed.Headers), true
	case *IMcpServerTransportHTTP:
		if typed == nil {
			return nil, false
		}
		return codebuddyRemoteConfig("streamable-http", typed.URL, typed.Headers), true
	default:
		return nil, false
	}
}

func codebuddyCopyStringMap(source map[string]string) map[string]string {
	if len(source) == 0 {
		return map[string]string{}
	}
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func codebuddyCopyStringSlice(source []string) []string {
	if len(source) == 0 {
		return []string{}
	}
	result := make([]string, len(source))
	copy(result, source)
	return result
}

func codebuddyErrorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func codebuddyExecEnv() SafeExecOptions {
	env := map[string]string{}
	for _, entry := range os.Environ() {
		parts := []rune(entry)
		sep := -1
		for index, char := range parts {
			if char == '=' {
				sep = index
				break
			}
		}
		if sep <= 0 {
			continue
		}
		key := string(parts[:sep])
		value := string(parts[sep+1:])
		env[key] = value
	}
	env["NODE_OPTIONS"] = ""
	env["TERM"] = "dumb"
	env["NO_COLOR"] = "1"
	return SafeExecOptions{Env: env}
}

func codebuddyExtractTransport(serverOrTransport any) (IMcpServerTransport, error) {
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

func codebuddyFailureResult(message string) McpOperationResult {
	return McpOperationResult{
		Success: false,
		Error:   codebuddyStringPtr(message),
	}
}

func codebuddyRemoteConfig(transportType string, url string, headers map[string]string) map[string]any {
	config := map[string]any{
		"url":           url,
		"transportType": transportType,
	}
	if len(headers) > 0 {
		config["headers"] = codebuddyCopyStringMap(headers)
	}
	return config
}

func codebuddySafeExecFile(command string, args []string, options SafeExecOptions) (ExecResult, error) {
	if codebuddyMcpAgentSafeExecFile == nil {
		return ExecResult{}, codebuddyTodo("wire process/utils/safeExec.go into codebuddyMcpAgentSafeExecFile")
	}
	return codebuddyMcpAgentSafeExecFile(command, args, options)
}

func codebuddySortedKeys(values map[string]string) []string {
	if len(values) == 0 {
		return []string{}
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	return keys
}

func codebuddyStringContains(value string, target string) bool {
	return value != "" && len(target) > 0 && stringContains(value, target)
}

func codebuddyStringPtr(value string) *string {
	return &value
}

func codebuddyTodo(message string) error {
	return fmt.Errorf("TODO(refactor-go): %s", message)
}

func stringContains(value string, target string) bool {
	return len(value) >= len(target) && (value == target || len(target) == 0 || containsAtAnyOffset(value, target))
}

func containsAtAnyOffset(value string, target string) bool {
	for i := 0; i+len(target) <= len(value); i++ {
		if value[i:i+len(target)] == target {
			return true
		}
	}
	return false
}
