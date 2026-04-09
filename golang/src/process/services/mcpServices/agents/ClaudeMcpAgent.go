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
	"regexp"
	"strings"
	"sync"
	"time"
)

// ClaudeMcpAgent mirrors src/process/services/mcpServices/agents/ClaudeMcpAgent.ts.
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
// TODO(refactor-go): Replace the builtin image generation constants / helpers
// below with direct imports from the Go mirror of
// src/process/resources/builtinMcp/constants.ts once that package exists.
//
// TODO(refactor-go): Wire claudeMcpAgentTestMcpConnection to the canonical MCP
// connection test implementation once the shared MCP service / protocol layer
// is migrated beyond empty placeholders.

const (
	claudeMcpAgentBackend             = "claude"
	claudeMcpAgentDefaultTimeoutMs    = int64(30000)
	claudeMcpAgentInstallTimeoutMs    = int64(5000)
	claudeBuiltinImageGenID           = "builtin-image-gen"
	claudeBuiltinImageGenName         = "aionui-image-generation"
	claudeBuiltinImageGenScriptMarker = "builtin-mcp-image-gen.js"
)

var (
	claudeBuiltinImageGenLegacyNames = []string{
		"AionUi Image Generation",
		claudeBuiltinImageGenID,
	}
	claudeMcpListANSIRegexp        = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	claudeMcpListBracketANSIRegexp = regexp.MustCompile(`\[[0-9;]*m`)
	claudeMcpListLineRegexp        = regexp.MustCompile(`^([^:]+):\s+(.+?)\s*-\s*[✓✗]\s*(.+)$`)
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
	McpServerStatusError        McpServerStatus = "error"
	McpServerStatusTesting      McpServerStatus = "testing"
)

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
	Status        *McpServerStatus    `json:"status,omitempty"`
	LastConnected *int64              `json:"lastConnected,omitempty"`
	CreatedAt     int64               `json:"createdAt"`
	UpdatedAt     int64               `json:"updatedAt"`
	OriginalJSON  string              `json:"originalJson"`
	Builtin       *bool               `json:"builtin,omitempty"`
}

type ExecResult struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
}

type SafeExecOptions struct {
	Timeout int64             `json:"timeout,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

type SafeExecError struct {
	Message string `json:"message"`
	Stdout  string `json:"stdout,omitempty"`
	Stderr  string `json:"stderr,omitempty"`
	Code    *int   `json:"code,omitempty"`
	Killed  bool   `json:"killed,omitempty"`
	Cause   error  `json:"-"`
}

func (err *SafeExecError) Error() string {
	if err == nil {
		return ""
	}
	if err.Message != "" {
		return err.Message
	}
	if err.Cause != nil {
		return err.Cause.Error()
	}
	return "safe exec failed"
}

func (err *SafeExecError) Unwrap() error {
	if err == nil {
		return nil
	}
	return err.Cause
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
	// Temporary injection points for the external runtime used by the TS source.
	claudeMcpAgentGetEnhancedEnv    func() map[string]string
	claudeMcpAgentSafeExec          func(string, SafeExecOptions) (ExecResult, error)
	claudeMcpAgentSafeExecFile      func(string, []string, SafeExecOptions) (ExecResult, error)
	claudeMcpAgentTestMcpConnection func(IMcpServerTransport) (McpConnectionTestResult, error)
)

// ClaudeMcpAgent mirrors the TS ClaudeMcpAgent class.
type ClaudeMcpAgent struct {
	mu      sync.Mutex
	backend string
	timeout int64
}

type claudeStdioJSONConfig struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}

type claudeDetectedOriginalJSON struct {
	McpServers map[string]claudeDetectedOriginalServer `json:"mcpServers"`
}

type claudeDetectedOriginalServer struct {
	Command     string   `json:"command"`
	Args        []string `json:"args"`
	Description string   `json:"description"`
}

// NewClaudeMcpAgent mirrors new ClaudeMcpAgent().
func NewClaudeMcpAgent() *ClaudeMcpAgent {
	return &ClaudeMcpAgent{
		backend: claudeMcpAgentBackend,
		timeout: claudeMcpAgentDefaultTimeoutMs,
	}
}

// getExecEnv mirrors the TS helper that ensures CLI discovery works from
// Finder / launchd style launches.
func getExecEnv() SafeExecOptions {
	env := map[string]string{}
	if claudeMcpAgentGetEnhancedEnv != nil {
		env = claudeMcpAgentGetEnhancedEnv()
	}
	if env == nil {
		env = map[string]string{}
	}

	env["NODE_OPTIONS"] = ""
	env["TERM"] = "dumb"
	env["NO_COLOR"] = "1"

	return SafeExecOptions{Env: env}
}

// BuildClaudeStdioJSONConfig mirrors buildClaudeStdioJsonConfig().
func BuildClaudeStdioJSONConfig(server IMcpServer) (string, error) {
	transport, ok := claudeAsStdioTransport(server.Transport)
	if !ok {
		return "", errors.New("Claude stdio JSON config requires a stdio transport")
	}

	payload, err := json.Marshal(claudeStdioJSONConfig{
		Command: transport.Command,
		Args:    claudeCopyStringSlice(transport.Args),
		Env:     claudeCopyStringMap(transport.Env),
	})
	if err != nil {
		return "", err
	}

	return string(payload), nil
}

// GetSupportedTransports mirrors getSupportedTransports().
func (a *ClaudeMcpAgent) GetSupportedTransports() []string {
	return []string{"stdio", "sse", "http", "streamable_http"}
}

// GetBackendType mirrors getBackendType().
func (a *ClaudeMcpAgent) GetBackendType() string {
	return a.backend
}

// TestMcpConnection keeps only the direct call edge to the shared MCP
// connection-test runtime.
func (a *ClaudeMcpAgent) TestMcpConnection(serverOrTransport any) (McpConnectionTestResult, error) {
	transport, err := claudeExtractTransport(serverOrTransport)
	if err != nil {
		result := McpConnectionTestResult{
			Success: false,
			Error:   claudeStringPtr(err.Error()),
		}
		return result, err
	}

	if claudeMcpAgentTestMcpConnection == nil {
		todoErr := claudeTodo(
			"wire process/services/mcpServices/McpProtocol.testMcpConnection() into claudeMcpAgentTestMcpConnection",
		)
		result := McpConnectionTestResult{
			Success: false,
			Error:   claudeStringPtr(todoErr.Error()),
		}
		return result, todoErr
	}

	return claudeMcpAgentTestMcpConnection(transport)
}

// DetectMcpServers mirrors detectMcpServers().
func (a *ClaudeMcpAgent) DetectMcpServers(cliPath ...string) []IMcpServer {
	_ = cliPath

	a.mu.Lock()
	defer a.mu.Unlock()

	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[ClaudeMcpAgent] Failed to detect MCP servers: %v", recovered)
		}
	}()

	options := getExecEnv()
	options.Timeout = a.timeout

	result, err := claudeSafeExec("claude mcp list", options)
	if err != nil {
		log.Printf("[ClaudeMcpAgent] Failed to detect MCP servers: %v", err)
		return []IMcpServer{}
	}

	if strings.Contains(result.Stdout, "No MCP servers configured") || strings.TrimSpace(result.Stdout) == "" {
		return []IMcpServer{}
	}

	mcpServers := make([]IMcpServer, 0)
	for _, line := range strings.Split(result.Stdout, "\n") {
		cleanLine := claudeCleanListLine(line)
		matches := claudeMcpListLineRegexp.FindStringSubmatch(cleanLine)
		if len(matches) != 4 {
			continue
		}

		name := strings.TrimSpace(matches[1])
		commandParts := strings.Fields(strings.TrimSpace(matches[2]))
		if len(commandParts) == 0 {
			continue
		}

		command := commandParts[0]
		args := commandParts[1:]
		statusText := matches[3]
		displayName := name
		if claudeIsBuiltinImageGenName(name) || claudeIsBuiltinImageGenTransport(command, args) {
			displayName = claudeBuiltinImageGenName
		}

		statusTextLower := strings.ToLower(statusText)
		isConnected := strings.Contains(statusTextLower, "connected") && !strings.Contains(statusTextLower, "disconnect")
		status := McpServerStatusDisconnected
		if isConnected {
			status = McpServerStatusConnected
		}

		transportObj := IMcpServerTransportStdio{
			Type:    McpTransportTypeStdio,
			Command: command,
			Args:    claudeCopyStringSlice(args),
			Env:     map[string]string{},
		}

		tools := make([]IMcpTool, 0)
		if isConnected {
			testResult, testErr := a.TestMcpConnection(transportObj)
			if testErr != nil {
				log.Printf("[ClaudeMcpAgent] Failed to get tools for %s: %v", name, testErr)
			} else if len(testResult.Tools) > 0 {
				tools = append(tools, testResult.Tools...)
			}
		}

		now := time.Now().UnixMilli()
		description := ""
		statusCopy := status
		mcpServers = append(mcpServers, IMcpServer{
			ID:           fmt.Sprintf("claude_%s", name),
			Name:         displayName,
			Transport:    transportObj,
			Tools:        tools,
			Enabled:      true,
			Status:       &statusCopy,
			CreatedAt:    now,
			UpdatedAt:    now,
			Description:  &description,
			OriginalJSON: claudeBuildDetectedOriginalJSON(displayName, command, args),
		})
	}

	log.Printf("[ClaudeMcpAgent] Detection complete: found %d server(s)", len(mcpServers))
	return mcpServers
}

// InstallMcpServers mirrors installMcpServers().
func (a *ClaudeMcpAgent) InstallMcpServers(mcpServers []IMcpServer) (result McpOperationResult) {
	a.mu.Lock()
	defer a.mu.Unlock()

	result = McpOperationResult{Success: true}

	defer func() {
		if recovered := recover(); recovered != nil {
			result = claudeFailureResult(fmt.Sprint(recovered))
		}
	}()

	options := getExecEnv()
	options.Timeout = claudeMcpAgentInstallTimeoutMs

	for _, server := range mcpServers {
		if stdioTransport, ok := claudeAsStdioTransport(server.Transport); ok {
			jsonConfig, err := BuildClaudeStdioJSONConfig(server)
			if err != nil {
				log.Printf("Failed to add MCP %s to Claude Code: %v", server.Name, err)
				continue
			}

			if _, err := claudeSafeExecFile(
				"claude",
				[]string{"mcp", "add-json", "-s", "user", server.Name, jsonConfig},
				options,
			); err != nil {
				log.Printf("Failed to add MCP %s to Claude Code: %v", server.Name, err)
				continue
			}

			log.Printf("[ClaudeMcpAgent] Added MCP server: %s", server.Name)
			_ = stdioTransport
			continue
		}

		transportFlag, url, headers, ok := claudeAsRemoteTransport(server.Transport)
		if !ok {
			continue
		}

		command := claudeBuildAddRemoteCommand(server.Name, transportFlag, url, headers)
		if _, err := claudeSafeExec(command, options); err != nil {
			log.Printf("Failed to add MCP %s to Claude Code: %v", server.Name, err)
			continue
		}

		log.Printf("[ClaudeMcpAgent] Added MCP server: %s", server.Name)
	}

	return result
}

// RemoveMcpServer mirrors removeMcpServer().
func (a *ClaudeMcpAgent) RemoveMcpServer(mcpServerName string) (result McpOperationResult) {
	a.mu.Lock()
	defer a.mu.Unlock()

	result = McpOperationResult{Success: true}

	defer func() {
		if recovered := recover(); recovered != nil {
			result = claudeFailureResult(fmt.Sprint(recovered))
		}
	}()

	scopes := []string{"user", "local", "project"}
	candidateNames := []string{mcpServerName}
	if claudeIsBuiltinImageGenName(mcpServerName) {
		candidateNames = claudeDedupeStrings(
			append([]string{mcpServerName, claudeBuiltinImageGenName}, claudeBuiltinImageGenLegacyNames...),
		)
	}

	options := getExecEnv()
	options.Timeout = claudeMcpAgentInstallTimeoutMs

	for _, scope := range scopes {
		for _, candidateName := range candidateNames {
			removeCommand := fmt.Sprintf(
				"claude mcp remove -s %s %s",
				scope,
				claudeShellQuote(candidateName),
			)

			execResult, err := claudeSafeExec(removeCommand, options)
			if err != nil {
				errorMessage := claudeErrorText(err)
				errorTextLower := strings.ToLower(errorMessage)
				if strings.Contains(errorTextLower, "not found") || strings.Contains(errorTextLower, "does not exist") {
					continue
				}

				log.Printf("[ClaudeMcpAgent] Failed to remove from %s scope: %s", scope, errorMessage)
				continue
			}

			if strings.Contains(execResult.Stdout, "removed") {
				log.Printf("[ClaudeMcpAgent] Removed MCP server from %s scope: %s", scope, candidateName)
				return result
			}
		}
	}

	log.Printf(
		"[ClaudeMcpAgent] MCP server %s not found in any scope (may already be removed)",
		mcpServerName,
	)
	return result
}

func claudeAsStdioTransport(
	transport IMcpServerTransport,
) (IMcpServerTransportStdio, bool) {
	switch typed := transport.(type) {
	case IMcpServerTransportStdio:
		return IMcpServerTransportStdio{
			Type:    typed.Type,
			Command: typed.Command,
			Args:    claudeCopyStringSlice(typed.Args),
			Env:     claudeCopyStringMap(typed.Env),
		}, true
	case *IMcpServerTransportStdio:
		if typed == nil {
			return IMcpServerTransportStdio{}, false
		}
		return IMcpServerTransportStdio{
			Type:    typed.Type,
			Command: typed.Command,
			Args:    claudeCopyStringSlice(typed.Args),
			Env:     claudeCopyStringMap(typed.Env),
		}, true
	default:
		return IMcpServerTransportStdio{}, false
	}
}

func claudeAsRemoteTransport(
	transport IMcpServerTransport,
) (string, string, map[string]string, bool) {
	switch typed := transport.(type) {
	case IMcpServerTransportSSE:
		return "sse", typed.URL, claudeCopyStringMap(typed.Headers), true
	case *IMcpServerTransportSSE:
		if typed == nil {
			return "", "", nil, false
		}
		return "sse", typed.URL, claudeCopyStringMap(typed.Headers), true
	case IMcpServerTransportHTTP:
		return "http", typed.URL, claudeCopyStringMap(typed.Headers), true
	case *IMcpServerTransportHTTP:
		if typed == nil {
			return "", "", nil, false
		}
		return "http", typed.URL, claudeCopyStringMap(typed.Headers), true
	case IMcpServerTransportStreamableHTTP:
		return "http", typed.URL, claudeCopyStringMap(typed.Headers), true
	case *IMcpServerTransportStreamableHTTP:
		if typed == nil {
			return "", "", nil, false
		}
		return "http", typed.URL, claudeCopyStringMap(typed.Headers), true
	default:
		return "", "", nil, false
	}
}

func claudeExtractTransport(serverOrTransport any) (IMcpServerTransport, error) {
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

func claudeBuildDetectedOriginalJSON(displayName string, command string, args []string) string {
	payload := claudeDetectedOriginalJSON{
		McpServers: map[string]claudeDetectedOriginalServer{
			displayName: {
				Command:     command,
				Args:        claudeCopyStringSlice(args),
				Description: "Detected from Claude CLI",
			},
		},
	}

	jsonBytes, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		log.Printf("[ClaudeMcpAgent] Failed to marshal detected original JSON for %s: %v", displayName, err)
		return ""
	}

	return string(jsonBytes)
}

func claudeBuildAddRemoteCommand(name string, transportFlag string, url string, headers map[string]string) string {
	command := fmt.Sprintf(
		"claude mcp add -s user --transport %s %s %s",
		transportFlag,
		claudeShellQuote(name),
		claudeShellQuote(url),
	)

	for key, value := range headers {
		command += fmt.Sprintf(" --header %s", claudeShellQuote(fmt.Sprintf("%s: %s", key, value)))
	}

	return command
}

func claudeCleanListLine(line string) string {
	withoutANSI := claudeMcpListANSIRegexp.ReplaceAllString(line, "")
	withoutBracketANSI := claudeMcpListBracketANSIRegexp.ReplaceAllString(withoutANSI, "")
	return strings.TrimSpace(withoutBracketANSI)
}

func claudeCopyStringMap(input map[string]string) map[string]string {
	if len(input) == 0 {
		return map[string]string{}
	}

	copied := make(map[string]string, len(input))
	for key, value := range input {
		copied[key] = value
	}

	return copied
}

func claudeCopyStringSlice(input []string) []string {
	if len(input) == 0 {
		return []string{}
	}

	copied := make([]string, len(input))
	copy(copied, input)
	return copied
}

func claudeDedupeStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}

	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			continue
		}

		seen[value] = struct{}{}
		result = append(result, value)
	}

	return result
}

func claudeErrorText(err error) string {
	if err == nil {
		return ""
	}

	parts := []string{err.Error()}
	var execErr *SafeExecError
	if errors.As(err, &execErr) {
		if execErr.Stdout != "" {
			parts = append(parts, execErr.Stdout)
		}
		if execErr.Stderr != "" {
			parts = append(parts, execErr.Stderr)
		}
	}

	return strings.Join(parts, "\n")
}

func claudeFailureResult(message string) McpOperationResult {
	return McpOperationResult{
		Success: false,
		Error:   claudeStringPtr(message),
	}
}

func claudeSafeExec(command string, options SafeExecOptions) (ExecResult, error) {
	if claudeMcpAgentSafeExec == nil {
		return ExecResult{}, claudeTodo("wire process/utils.SafeExec() into claudeMcpAgentSafeExec")
	}

	return claudeMcpAgentSafeExec(command, options)
}

func claudeSafeExecFile(file string, args []string, options SafeExecOptions) (ExecResult, error) {
	if claudeMcpAgentSafeExecFile == nil {
		return ExecResult{}, claudeTodo("wire process/utils.SafeExecFile() into claudeMcpAgentSafeExecFile")
	}

	return claudeMcpAgentSafeExecFile(file, args, options)
}

func claudeIsBuiltinImageGenName(name string) bool {
	if name == "" {
		return false
	}

	if name == claudeBuiltinImageGenName {
		return true
	}

	for _, candidate := range claudeBuiltinImageGenLegacyNames {
		if name == candidate {
			return true
		}
	}

	return false
}

func claudeIsBuiltinImageGenTransport(command string, args []string) bool {
	if command != "node" {
		return false
	}

	for _, arg := range args {
		if strings.Contains(arg, claudeBuiltinImageGenScriptMarker) {
			return true
		}
	}

	return false
}

func claudeShellQuote(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + replacer.Replace(value) + `"`
}

func claudeStringPtr(value string) *string {
	return &value
}

func claudeTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
