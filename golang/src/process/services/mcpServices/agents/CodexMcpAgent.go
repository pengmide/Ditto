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
	"sort"
	"strings"
	"sync"
	"time"
)

// CodexMcpAgent mirrors src/process/services/mcpServices/agents/CodexMcpAgent.ts.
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
// TODO(refactor-go): Wire codexMcpAgentTestMcpConnection to the canonical MCP
// connection test implementation once the shared MCP service / protocol layer
// is migrated beyond empty placeholders.

const (
	codexMcpAgentBackend             = "codex"
	codexMcpAgentDefaultTimeoutMs    = int64(30000)
	codexMcpAgentCommandTimeoutMs    = int64(5000)
	codexBuiltinImageGenID           = "builtin-image-gen"
	codexBuiltinImageGenName         = "aionui-image-generation"
	codexBuiltinImageGenScriptMarker = "builtin-mcp-image-gen.js"
)

var (
	codexBuiltinImageGenLegacyNames = []string{
		"AionUi Image Generation",
		codexBuiltinImageGenID,
	}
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

type SafeExecError struct {
	Message string `json:"message"`
	Stdout  string `json:"stdout,omitempty"`
	Stderr  string `json:"stderr,omitempty"`
}

func (err *SafeExecError) Error() string {
	if err == nil {
		return ""
	}
	if err.Message != "" {
		return err.Message
	}
	return "safe exec failed"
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

type codexMcpListEntry struct {
	Name      string                 `json:"name"`
	Enabled   *bool                  `json:"enabled,omitempty"`
	Transport *codexMcpListTransport `json:"transport,omitempty"`
}

type codexMcpListTransport struct {
	Type    string                     `json:"type,omitempty"`
	Command string                     `json:"command,omitempty"`
	Args    []string                   `json:"args,omitempty"`
	Env     map[string]any             `json:"env,omitempty"`
	EnvVars []codexMcpListTransportEnv `json:"env_vars,omitempty"`
	URL     string                     `json:"url,omitempty"`
}

type codexMcpListTransportEnv struct {
	Name  string `json:"name,omitempty"`
	Value string `json:"value,omitempty"`
}

var (
	codexMcpAgentGetEnhancedEnv    func() map[string]string
	codexMcpAgentSafeExecFile      func(string, []string, SafeExecOptions) (ExecResult, error)
	codexMcpAgentTestMcpConnection func(IMcpServerTransport) (McpConnectionTestResult, error)
)

// CodexMcpAgent mirrors the TS CodexMcpAgent class.
type CodexMcpAgent struct {
	mu      sync.Mutex
	backend string
	timeout int64
}

// NewCodexMcpAgent mirrors new CodexMcpAgent().
func NewCodexMcpAgent() *CodexMcpAgent {
	return &CodexMcpAgent{
		backend: codexMcpAgentBackend,
		timeout: codexMcpAgentDefaultTimeoutMs,
	}
}

// NormalizeCodexEnv mirrors normalizeCodexEnv().
func NormalizeCodexEnv(entry *codexMcpListTransport) map[string]string {
	if entry != nil && len(entry.Env) > 0 {
		env := map[string]string{}
		for key, value := range entry.Env {
			stringValue, ok := value.(string)
			if !ok {
				continue
			}
			env[key] = stringValue
		}
		return env
	}

	if entry != nil && len(entry.EnvVars) > 0 {
		env := map[string]string{}
		for _, item := range entry.EnvVars {
			if item.Name == "" || item.Value == "" {
				continue
			}
			env[item.Name] = item.Value
		}
		return env
	}

	return map[string]string{}
}

// ParseCodexMcpListOutput mirrors parseCodexMcpListOutput().
func ParseCodexMcpListOutput(result string) []IMcpServer {
	var parsed []codexMcpListEntry
	if err := json.Unmarshal([]byte(result), &parsed); err != nil {
		return []IMcpServer{}
	}

	mcpServers := make([]IMcpServer, 0)
	for _, entry := range parsed {
		if entry.Name == "" || entry.Transport == nil || entry.Transport.Type == "" {
			continue
		}

		displayName := entry.Name
		if codexIsBuiltinImageGenName(entry.Name) || codexIsBuiltinImageGenTransport(entry.Transport) {
			displayName = codexBuiltinImageGenName
		}

		env := NormalizeCodexEnv(entry.Transport)
		transportType := entry.Transport.Type
		var transport IMcpServerTransport

		switch transportType {
		case string(McpTransportTypeStdio):
			if entry.Transport.Command == "" {
				continue
			}
			transport = IMcpServerTransportStdio{
				Type:    McpTransportTypeStdio,
				Command: entry.Transport.Command,
				Args:    codexCopyStringSlice(entry.Transport.Args),
				Env:     env,
			}
		case string(McpTransportTypeHTTP), string(McpTransportTypeStreamableHTTP):
			if entry.Transport.URL == "" {
				continue
			}
			transport = IMcpServerTransportHTTP{
				Type: McpTransportTypeHTTP,
				URL:  entry.Transport.URL,
			}
		case string(McpTransportTypeSSE):
			if entry.Transport.URL == "" {
				continue
			}
			transport = IMcpServerTransportSSE{
				Type: McpTransportTypeSSE,
				URL:  entry.Transport.URL,
			}
		default:
			continue
		}

		enabled := true
		if entry.Enabled != nil {
			enabled = *entry.Enabled
		}

		status := McpServerStatusConnected
		description := ""
		now := time.Now().UnixMilli()
		originalJSONBytes, err := json.MarshalIndent(map[string]any{
			"mcpServers": map[string]any{
				displayName: transport,
			},
		}, "", "  ")
		if err != nil {
			originalJSONBytes = []byte("{}")
		}

		mcpServers = append(mcpServers, IMcpServer{
			ID:           fmt.Sprintf("codex_%s", entry.Name),
			Name:         displayName,
			Transport:    transport,
			Tools:        []IMcpTool{},
			Enabled:      enabled,
			Status:       &status,
			CreatedAt:    now,
			UpdatedAt:    now,
			Description:  &description,
			OriginalJSON: string(originalJSONBytes),
		})
	}

	return mcpServers
}

// BuildCodexAddArgs mirrors buildCodexAddArgs().
func BuildCodexAddArgs(server IMcpServer) []string {
	if stdioTransport, ok := codexAsStdioTransport(server.Transport); ok {
		args := []string{"mcp", "add", server.Name}
		for _, key := range codexSortedKeys(stdioTransport.Env) {
			args = append(args, "--env", fmt.Sprintf("%s=%s", key, stdioTransport.Env[key]))
		}
		args = append(args, "--", stdioTransport.Command)
		args = append(args, stdioTransport.Args...)
		return args
	}

	if httpTransport, ok := codexAsHTTPTransport(server.Transport); ok {
		return []string{"mcp", "add", server.Name, "--url", httpTransport.URL}
	}

	if streamableTransport, ok := codexAsStreamableHTTPTransport(server.Transport); ok {
		return []string{"mcp", "add", server.Name, "--url", streamableTransport.URL}
	}

	return nil
}

// GetSupportedTransports mirrors getSupportedTransports().
func (a *CodexMcpAgent) GetSupportedTransports() []string {
	return []string{"stdio", "http", "streamable_http"}
}

// GetBackendType mirrors getBackendType().
func (a *CodexMcpAgent) GetBackendType() string {
	return a.backend
}

// TestMcpConnection keeps only the direct call edge to the shared MCP
// connection-test runtime.
func (a *CodexMcpAgent) TestMcpConnection(serverOrTransport any) (McpConnectionTestResult, error) {
	transport, err := codexExtractTransport(serverOrTransport)
	if err != nil {
		result := McpConnectionTestResult{
			Success: false,
			Error:   codexStringPtr(err.Error()),
		}
		return result, err
	}

	if codexMcpAgentTestMcpConnection == nil {
		todoErr := codexTodo(
			"wire process/services/mcpServices/McpProtocol.testMcpConnection() into codexMcpAgentTestMcpConnection",
		)
		result := McpConnectionTestResult{
			Success: false,
			Error:   codexStringPtr(todoErr.Error()),
		}
		return result, todoErr
	}

	return codexMcpAgentTestMcpConnection(transport)
}

// DetectMcpServers mirrors detectMcpServers().
func (a *CodexMcpAgent) DetectMcpServers(cliPath ...string) []IMcpServer {
	_ = cliPath

	a.mu.Lock()
	defer a.mu.Unlock()

	options := codexGetExecEnv()
	options.Timeout = a.timeout

	result, err := codexSafeExecFile("codex", []string{"mcp", "list", "--json"}, options)
	if err != nil {
		log.Printf("[CodexMcpAgent] Failed to get Codex MCP config: %v", err)
		return []IMcpServer{}
	}

	if strings.TrimSpace(result.Stdout) == "" {
		return []IMcpServer{}
	}

	mcpServers := ParseCodexMcpListOutput(result.Stdout)

	for index := range mcpServers {
		testResult, testErr := a.TestMcpConnection(mcpServers[index].Transport)
		if testErr != nil {
			log.Printf("[CodexMcpAgent] Failed to get tools for %s: %v", mcpServers[index].Name, testErr)
			status := McpServerStatusDisconnected
			mcpServers[index].Status = &status
			continue
		}

		if len(testResult.Tools) > 0 {
			mcpServers[index].Tools = append([]IMcpTool{}, testResult.Tools...)
		} else {
			mcpServers[index].Tools = []IMcpTool{}
		}

		status := McpServerStatusDisconnected
		if testResult.Success {
			status = McpServerStatusConnected
		}
		mcpServers[index].Status = &status
	}

	log.Printf("[CodexMcpAgent] Detection complete: found %d server(s)", len(mcpServers))
	return mcpServers
}

// InstallMcpServers mirrors installMcpServers().
func (a *CodexMcpAgent) InstallMcpServers(mcpServers []IMcpServer) (result McpOperationResult) {
	a.mu.Lock()
	defer a.mu.Unlock()

	result = McpOperationResult{Success: true}

	defer func() {
		if recovered := recover(); recovered != nil {
			result = codexFailureResult(fmt.Sprint(recovered))
		}
	}()

	options := codexGetExecEnv()
	options.Timeout = codexMcpAgentCommandTimeoutMs

	for _, server := range mcpServers {
		args := BuildCodexAddArgs(server)
		if args == nil {
			transportType := codexTransportType(server.Transport)
			log.Printf(
				"Skipping %s: Codex CLI does not support %s transport type",
				server.Name,
				transportType,
			)
			continue
		}

		if remoteTransport, ok := codexAsRemoteTransport(server.Transport); ok && len(remoteTransport.Headers) > 0 {
			for key := range remoteTransport.Headers {
				if strings.EqualFold(key, "authorization") {
					log.Printf(
						"[CodexMcpAgent] %s: Codex CLI uses --bearer-token-env-var for auth, manual header not supported",
						server.Name,
					)
					break
				}
			}
		}

		if _, err := codexSafeExecFile("codex", args, options); err != nil {
			log.Printf("Failed to add MCP %s to Codex: %v", server.Name, err)
			continue
		}

		log.Printf("[CodexMcpAgent] Added MCP server: %s", server.Name)
	}

	return result
}

// RemoveMcpServer mirrors removeMcpServer().
func (a *CodexMcpAgent) RemoveMcpServer(mcpServerName string) (result McpOperationResult) {
	a.mu.Lock()
	defer a.mu.Unlock()

	result = McpOperationResult{Success: true}

	defer func() {
		if recovered := recover(); recovered != nil {
			result = codexFailureResult(fmt.Sprint(recovered))
		}
	}()

	candidateNames := []string{mcpServerName}
	if codexIsBuiltinImageGenName(mcpServerName) {
		candidateNames = codexDedupeStrings(
			append([]string{mcpServerName, codexBuiltinImageGenName}, codexBuiltinImageGenLegacyNames...),
		)
	}

	options := codexGetExecEnv()
	options.Timeout = codexMcpAgentCommandTimeoutMs

	for _, candidateName := range candidateNames {
		execResult, err := codexSafeExecFile("codex", []string{"mcp", "remove", candidateName}, options)
		if err == nil {
			switch {
			case strings.Contains(execResult.Stdout, "removed"), strings.Contains(execResult.Stdout, "Removed"):
				log.Printf("[CodexMcpAgent] Removed MCP server: %s", candidateName)
				return result
			case strings.Contains(execResult.Stdout, "not found"), strings.Contains(execResult.Stdout, "No such server"):
				continue
			default:
				return result
			}
		}

		errorText := codexCommandErrorText(err)
		if strings.Contains(errorText, "not found") ||
			strings.Contains(errorText, "does not exist") ||
			strings.Contains(errorText, "No MCP server named") {
			continue
		}

		return codexFailureResult(codexErrorText(err))
	}

	log.Printf("[CodexMcpAgent] MCP server '%s' not found, nothing to remove", mcpServerName)
	return result
}

func codexAsHTTPTransport(transport IMcpServerTransport) (IMcpServerTransportHTTP, bool) {
	switch typed := transport.(type) {
	case IMcpServerTransportHTTP:
		return IMcpServerTransportHTTP{
			Type:    typed.Type,
			URL:     typed.URL,
			Headers: codexCopyStringMap(typed.Headers),
		}, true
	case *IMcpServerTransportHTTP:
		if typed == nil {
			return IMcpServerTransportHTTP{}, false
		}
		return IMcpServerTransportHTTP{
			Type:    typed.Type,
			URL:     typed.URL,
			Headers: codexCopyStringMap(typed.Headers),
		}, true
	default:
		return IMcpServerTransportHTTP{}, false
	}
}

func codexAsRemoteTransport(transport IMcpServerTransport) (IMcpServerTransportHTTP, bool) {
	if httpTransport, ok := codexAsHTTPTransport(transport); ok {
		return httpTransport, true
	}
	if streamableTransport, ok := codexAsStreamableHTTPTransport(transport); ok {
		return IMcpServerTransportHTTP{
			Type:    McpTransportTypeHTTP,
			URL:     streamableTransport.URL,
			Headers: codexCopyStringMap(streamableTransport.Headers),
		}, true
	}
	return IMcpServerTransportHTTP{}, false
}

func codexAsStdioTransport(transport IMcpServerTransport) (IMcpServerTransportStdio, bool) {
	switch typed := transport.(type) {
	case IMcpServerTransportStdio:
		return IMcpServerTransportStdio{
			Type:    typed.Type,
			Command: typed.Command,
			Args:    codexCopyStringSlice(typed.Args),
			Env:     codexCopyStringMap(typed.Env),
		}, true
	case *IMcpServerTransportStdio:
		if typed == nil {
			return IMcpServerTransportStdio{}, false
		}
		return IMcpServerTransportStdio{
			Type:    typed.Type,
			Command: typed.Command,
			Args:    codexCopyStringSlice(typed.Args),
			Env:     codexCopyStringMap(typed.Env),
		}, true
	default:
		return IMcpServerTransportStdio{}, false
	}
}

func codexAsStreamableHTTPTransport(transport IMcpServerTransport) (IMcpServerTransportStreamableHTTP, bool) {
	switch typed := transport.(type) {
	case IMcpServerTransportStreamableHTTP:
		return IMcpServerTransportStreamableHTTP{
			Type:    typed.Type,
			URL:     typed.URL,
			Headers: codexCopyStringMap(typed.Headers),
		}, true
	case *IMcpServerTransportStreamableHTTP:
		if typed == nil {
			return IMcpServerTransportStreamableHTTP{}, false
		}
		return IMcpServerTransportStreamableHTTP{
			Type:    typed.Type,
			URL:     typed.URL,
			Headers: codexCopyStringMap(typed.Headers),
		}, true
	default:
		return IMcpServerTransportStreamableHTTP{}, false
	}
}

func codexCommandErrorText(err error) string {
	if err == nil {
		return ""
	}

	parts := []string{codexErrorText(err)}

	switch typed := err.(type) {
	case *SafeExecError:
		parts = append(parts, typed.Stdout, typed.Stderr)
	}

	return strings.Join(parts, "\n")
}

func codexCopyStringMap(source map[string]string) map[string]string {
	if len(source) == 0 {
		return map[string]string{}
	}

	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func codexCopyStringSlice(source []string) []string {
	if len(source) == 0 {
		return []string{}
	}

	result := make([]string, len(source))
	copy(result, source)
	return result
}

func codexDedupeStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}

	seen := map[string]struct{}{}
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

func codexErrorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func codexExtractTransport(serverOrTransport any) (IMcpServerTransport, error) {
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

func codexFailureResult(message string) McpOperationResult {
	return McpOperationResult{
		Success: false,
		Error:   codexStringPtr(message),
	}
}

func codexGetExecEnv() SafeExecOptions {
	env := map[string]string{}
	if codexMcpAgentGetEnhancedEnv != nil {
		env = codexMcpAgentGetEnhancedEnv()
	}

	env = codexCopyStringMap(env)
	env["NODE_OPTIONS"] = ""
	env["TERM"] = "dumb"
	env["NO_COLOR"] = "1"

	return SafeExecOptions{Env: env}
}

func codexIsBuiltinImageGenName(name string) bool {
	if name == "" {
		return false
	}
	if name == codexBuiltinImageGenName {
		return true
	}
	for _, legacyName := range codexBuiltinImageGenLegacyNames {
		if name == legacyName {
			return true
		}
	}
	return false
}

func codexIsBuiltinImageGenTransport(transport *codexMcpListTransport) bool {
	if transport == nil || transport.Type != string(McpTransportTypeStdio) || transport.Command != "node" {
		return false
	}
	for _, arg := range transport.Args {
		if strings.Contains(arg, codexBuiltinImageGenScriptMarker) {
			return true
		}
	}
	return false
}

func codexSafeExecFile(command string, args []string, options SafeExecOptions) (ExecResult, error) {
	if codexMcpAgentSafeExecFile == nil {
		return ExecResult{}, codexTodo(
			"wire process/utils/safeExec.go into codexMcpAgentSafeExecFile",
		)
	}
	return codexMcpAgentSafeExecFile(command, args, options)
}

func codexSortedKeys(values map[string]string) []string {
	if len(values) == 0 {
		return []string{}
	}

	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func codexStringPtr(value string) *string {
	return &value
}

func codexTodo(message string) error {
	return fmt.Errorf("TODO(refactor-go): %s", message)
}

func codexTransportType(transport IMcpServerTransport) string {
	switch typed := transport.(type) {
	case IMcpServerTransportStdio:
		return string(typed.Type)
	case *IMcpServerTransportStdio:
		if typed == nil {
			return ""
		}
		return string(typed.Type)
	case IMcpServerTransportSSE:
		return string(typed.Type)
	case *IMcpServerTransportSSE:
		if typed == nil {
			return ""
		}
		return string(typed.Type)
	case IMcpServerTransportHTTP:
		return string(typed.Type)
	case *IMcpServerTransportHTTP:
		if typed == nil {
			return ""
		}
		return string(typed.Type)
	case IMcpServerTransportStreamableHTTP:
		return string(typed.Type)
	case *IMcpServerTransportStreamableHTTP:
		if typed == nil {
			return ""
		}
		return string(typed.Type)
	default:
		return ""
	}
}
