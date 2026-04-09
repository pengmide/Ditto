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
	"sort"
	"strings"
	"sync"
	"time"
)

// IflowMcpAgent mirrors src/process/services/mcpServices/agents/IflowMcpAgent.ts.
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
// TODO(refactor-go): Wire iflowMcpAgentTestMcpConnection to the canonical MCP
// connection test implementation once the shared MCP service / protocol layer
// is migrated beyond empty placeholders.

const (
	iflowMcpAgentBackend          = "iflow"
	iflowMcpAgentDefaultTimeoutMs = int64(30000)
	iflowMcpAgentAddTimeoutMs     = int64(10000)
	iflowMcpAgentRemoveTimeoutMs  = int64(5000)
)

var (
	iflowMcpListANSIRegexp        = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	iflowMcpListBracketANSIRegexp = regexp.MustCompile(`\[[0-9;]*m`)
	iflowMcpListLineRegexp        = regexp.MustCompile(`[✓✗]\s+([^:]+):\s+(.+?)\s+\(([^)]+)\)\s*-\s*(Connected|Disconnected|已连接|已断开)`)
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
	iflowMcpAgentGetEnhancedEnv    func() map[string]string
	iflowMcpAgentSafeExec          func(string, SafeExecOptions) (ExecResult, error)
	iflowMcpAgentTestMcpConnection func(IMcpServerTransport) (McpConnectionTestResult, error)
)

// IflowMcpAgent mirrors the TS IflowMcpAgent class.
type IflowMcpAgent struct {
	mu      sync.Mutex
	backend string
	timeout int64
}

type iflowDetectedOriginalJSON struct {
	McpServers map[string]iflowDetectedOriginalServer `json:"mcpServers"`
}

type iflowDetectedOriginalServer struct {
	Command     string            `json:"command,omitempty"`
	Args        []string          `json:"args,omitempty"`
	URL         string            `json:"url,omitempty"`
	Type        McpTransportType  `json:"type,omitempty"`
	Description string            `json:"description"`
	Env         map[string]string `json:"env,omitempty"`
}

// NewIflowMcpAgent mirrors new IflowMcpAgent().
func NewIflowMcpAgent() *IflowMcpAgent {
	return &IflowMcpAgent{
		backend: iflowMcpAgentBackend,
		timeout: iflowMcpAgentDefaultTimeoutMs,
	}
}

// GetSupportedTransports mirrors getSupportedTransports().
func (a *IflowMcpAgent) GetSupportedTransports() []string {
	return []string{"stdio", "sse", "http", "streamable_http"}
}

// GetBackendType mirrors getBackendType().
func (a *IflowMcpAgent) GetBackendType() string {
	return a.backend
}

// TestMcpConnection keeps only the direct call edge to the shared MCP
// connection-test runtime.
func (a *IflowMcpAgent) TestMcpConnection(serverOrTransport any) (McpConnectionTestResult, error) {
	transport, err := iflowExtractTransport(serverOrTransport)
	if err != nil {
		result := McpConnectionTestResult{
			Success: false,
			Error:   iflowStringPtr(err.Error()),
		}
		return result, err
	}

	if iflowMcpAgentTestMcpConnection == nil {
		todoErr := iflowTodo(
			"wire process/services/mcpServices/McpProtocol.testMcpConnection() into iflowMcpAgentTestMcpConnection",
		)
		result := McpConnectionTestResult{
			Success: false,
			Error:   iflowStringPtr(todoErr.Error()),
		}
		return result, todoErr
	}

	return iflowMcpAgentTestMcpConnection(transport)
}

func (a *IflowMcpAgent) detectMcpServersInternal(cliPath ...string) []IMcpServer {
	_ = cliPath

	options := iflowGetExecEnv()
	options.Timeout = a.timeout

	result, err := iflowSafeExec("iflow mcp list", options)
	if err != nil {
		log.Printf("[IflowMcpAgent] Failed to get iFlow CLI MCP config: %v", err)
		return []IMcpServer{}
	}

	trimmedOutput := strings.TrimSpace(result.Stdout)
	if trimmedOutput == "" || trimmedOutput == "No MCP servers configured." {
		return []IMcpServer{}
	}

	mcpServers := make([]IMcpServer, 0)
	for _, line := range strings.Split(result.Stdout, "\n") {
		cleanLine := iflowCleanListLine(line)
		matches := iflowMcpListLineRegexp.FindStringSubmatch(cleanLine)
		if len(matches) != 5 {
			continue
		}

		name := strings.TrimSpace(matches[1])
		commandStr := strings.TrimSpace(matches[2])
		transportText := strings.TrimSpace(matches[3])
		statusRaw := strings.TrimSpace(matches[4])
		if name == "" || commandStr == "" {
			continue
		}

		commandParts := strings.Fields(commandStr)
		if len(commandParts) == 0 {
			continue
		}

		transportObj, originalJSON, ok := iflowBuildDetectedTransport(commandStr, transportText, name, commandParts)
		if !ok {
			continue
		}

		normalizedStatus := iflowNormalizeStatusText(statusRaw)
		tools := make([]IMcpTool, 0)
		if normalizedStatus == "Connected" {
			testResult, testErr := a.TestMcpConnection(transportObj)
			if testErr != nil {
				log.Printf("[IflowMcpAgent] Failed to get tools for %s: %v", name, testErr)
			} else if len(testResult.Tools) > 0 {
				tools = append(tools, testResult.Tools...)
			}
		}

		status := McpServerStatusDisconnected
		if normalizedStatus == "Connected" {
			status = McpServerStatusConnected
		}

		now := time.Now().UnixMilli()
		description := ""
		statusCopy := status
		mcpServers = append(mcpServers, IMcpServer{
			ID:           fmt.Sprintf("iflow_%s", name),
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

	log.Printf("[IflowMcpAgent] Detection complete: found %d server(s)", len(mcpServers))
	return mcpServers
}

// DetectMcpServers mirrors detectMcpServers().
func (a *IflowMcpAgent) DetectMcpServers(cliPath ...string) []IMcpServer {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.detectMcpServersInternal(cliPath...)
}

// InstallMcpServers mirrors installMcpServers().
func (a *IflowMcpAgent) InstallMcpServers(mcpServers []IMcpServer) (result McpOperationResult) {
	a.mu.Lock()
	defer a.mu.Unlock()

	result = McpOperationResult{Success: true}

	defer func() {
		if recovered := recover(); recovered != nil {
			result = iflowFailureResult(fmt.Sprint(recovered))
		}
	}()

	existingServers := a.detectMcpServersInternal()
	existingServerNames := make(map[string]struct{}, len(existingServers))
	for _, server := range existingServers {
		existingServerNames[server.Name] = struct{}{}
	}

	options := iflowGetExecEnv()
	options.Timeout = iflowMcpAgentAddTimeoutMs

	for _, server := range mcpServers {
		if !server.Enabled {
			continue
		}
		if _, exists := existingServerNames[server.Name]; exists {
			continue
		}

		if stdioTransport, ok := iflowAsStdioTransport(server.Transport); ok {
			addCommand := fmt.Sprintf(
				"iflow mcp add %s %s",
				iflowDoubleQuote(server.Name),
				iflowDoubleQuote(stdioTransport.Command),
			)
			for _, arg := range stdioTransport.Args {
				addCommand += " " + iflowDoubleQuote(arg)
			}
			addCommand += " --transport stdio"

			for _, key := range iflowSortedKeys(stdioTransport.Env) {
				addCommand += fmt.Sprintf(
					" --env %s",
					iflowDoubleQuote(fmt.Sprintf("%s=%s", key, stdioTransport.Env[key])),
				)
			}

			if server.Description != nil && *server.Description != "" {
				addCommand += " --description " + iflowDoubleQuote(*server.Description)
			}

			addCommand += " -s user"

			if _, err := iflowSafeExec(addCommand, options); err != nil {
				log.Printf("Failed to add MCP server %s to iFlow: %v", server.Name, err)
			}
			continue
		}

		transportFlag, url, headers, ok := iflowAsRemoteTransport(server.Transport)
		if !ok {
			continue
		}

		addCommand := fmt.Sprintf(
			"iflow mcp add %s %s --transport %s",
			iflowDoubleQuote(server.Name),
			iflowDoubleQuote(url),
			transportFlag,
		)
		for _, key := range iflowSortedKeys(headers) {
			addCommand += fmt.Sprintf(
				" -H %s",
				iflowDoubleQuote(fmt.Sprintf("%s: %s", key, headers[key])),
			)
		}

		if server.Description != nil && *server.Description != "" {
			addCommand += " --description " + iflowDoubleQuote(*server.Description)
		}

		addCommand += " -s user"

		if _, err := iflowSafeExec(addCommand, options); err != nil {
			log.Printf("Failed to add MCP server %s to iFlow: %v", server.Name, err)
		}
	}

	return result
}

// RemoveMcpServer mirrors removeMcpServer().
func (a *IflowMcpAgent) RemoveMcpServer(mcpServerName string) (result McpOperationResult) {
	a.mu.Lock()
	defer a.mu.Unlock()

	result = McpOperationResult{Success: true}

	defer func() {
		if recovered := recover(); recovered != nil {
			result = iflowFailureResult(fmt.Sprint(recovered))
		}
	}()

	options := iflowGetExecEnv()
	options.Timeout = iflowMcpAgentRemoveTimeoutMs

	removeCommand := fmt.Sprintf("iflow mcp remove %s -s user", iflowDoubleQuote(mcpServerName))
	_, userErr := iflowSafeExec(removeCommand, options)
	if userErr == nil {
		return result
	}

	removeCommand = fmt.Sprintf("iflow mcp remove %s -s project", iflowDoubleQuote(mcpServerName))
	projectResult, projectErr := iflowSafeExec(removeCommand, options)
	if projectErr == nil {
		if strings.Contains(projectResult.Stdout, "not found") {
			projectErr = fmt.Errorf("server not found in project settings: %w", userErr)
		} else {
			return result
		}
	}

	if userErr != nil {
		userMessage := iflowErrorText(userErr)
		if strings.Contains(userMessage, "not found") || strings.Contains(userMessage, "does not exist") {
			return result
		}
		return iflowFailureResult(userMessage)
	}

	if projectErr != nil {
		return iflowFailureResult(iflowErrorText(projectErr))
	}

	return result
}

func iflowAsRemoteTransport(
	transport IMcpServerTransport,
) (transportFlag string, url string, headers map[string]string, ok bool) {
	switch typed := transport.(type) {
	case IMcpServerTransportSSE:
		return "sse", typed.URL, iflowCopyStringMap(typed.Headers), true
	case *IMcpServerTransportSSE:
		if typed == nil {
			return "", "", nil, false
		}
		return "sse", typed.URL, iflowCopyStringMap(typed.Headers), true
	case IMcpServerTransportHTTP:
		return "http", typed.URL, iflowCopyStringMap(typed.Headers), true
	case *IMcpServerTransportHTTP:
		if typed == nil {
			return "", "", nil, false
		}
		return "http", typed.URL, iflowCopyStringMap(typed.Headers), true
	case IMcpServerTransportStreamableHTTP:
		return "http", typed.URL, iflowCopyStringMap(typed.Headers), true
	case *IMcpServerTransportStreamableHTTP:
		if typed == nil {
			return "", "", nil, false
		}
		return "http", typed.URL, iflowCopyStringMap(typed.Headers), true
	default:
		return "", "", nil, false
	}
}

func iflowAsStdioTransport(
	transport IMcpServerTransport,
) (IMcpServerTransportStdio, bool) {
	switch typed := transport.(type) {
	case IMcpServerTransportStdio:
		return IMcpServerTransportStdio{
			Type:    typed.Type,
			Command: typed.Command,
			Args:    iflowCopyStringSlice(typed.Args),
			Env:     iflowCopyStringMap(typed.Env),
		}, true
	case *IMcpServerTransportStdio:
		if typed == nil {
			return IMcpServerTransportStdio{}, false
		}
		return IMcpServerTransportStdio{
			Type:    typed.Type,
			Command: typed.Command,
			Args:    iflowCopyStringSlice(typed.Args),
			Env:     iflowCopyStringMap(typed.Env),
		}, true
	default:
		return IMcpServerTransportStdio{}, false
	}
}

func iflowBuildDetectedTransport(
	commandStr string,
	transportText string,
	name string,
	commandParts []string,
) (IMcpServerTransport, string, bool) {
	if transportText == string(McpTransportTypeStdio) {
		transportObj := IMcpServerTransportStdio{
			Type:    McpTransportTypeStdio,
			Command: commandParts[0],
			Args:    iflowCopyStringSlice(commandParts[1:]),
			Env:     map[string]string{},
		}
		return transportObj, iflowBuildDetectedOriginalJSON(
			name,
			McpTransportTypeStdio,
			commandParts[0],
			commandParts[1:],
			"",
		), true
	}

	if transportText == string(McpTransportTypeSSE) {
		transportObj := IMcpServerTransportSSE{
			Type: McpTransportTypeSSE,
			URL:  commandStr,
		}
		return transportObj, iflowBuildDetectedOriginalJSON(
			name,
			McpTransportTypeSSE,
			"",
			nil,
			commandStr,
		), true
	}

	transportObj := IMcpServerTransportHTTP{
		Type: McpTransportTypeHTTP,
		URL:  commandStr,
	}
	return transportObj, iflowBuildDetectedOriginalJSON(
		name,
		McpTransportType(transportText),
		"",
		nil,
		commandStr,
	), true
}

func iflowBuildDetectedOriginalJSON(
	name string,
	transportType McpTransportType,
	command string,
	args []string,
	url string,
) string {
	server := iflowDetectedOriginalServer{
		Description: "Detected from iFlow CLI",
	}
	if transportType == McpTransportTypeStdio {
		server.Command = command
		server.Args = iflowCopyStringSlice(args)
	} else {
		server.URL = url
		server.Type = transportType
	}

	payload, err := json.MarshalIndent(
		iflowDetectedOriginalJSON{
			McpServers: map[string]iflowDetectedOriginalServer{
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

func iflowCleanListLine(line string) string {
	line = iflowMcpListANSIRegexp.ReplaceAllString(line, "")
	line = iflowMcpListBracketANSIRegexp.ReplaceAllString(line, "")
	return strings.TrimSpace(line)
}

func iflowCopyStringMap(source map[string]string) map[string]string {
	if len(source) == 0 {
		return map[string]string{}
	}

	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func iflowCopyStringSlice(source []string) []string {
	if len(source) == 0 {
		return []string{}
	}
	result := make([]string, len(source))
	copy(result, source)
	return result
}

func iflowDoubleQuote(value string) string {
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

func iflowErrorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func iflowExtractTransport(serverOrTransport any) (IMcpServerTransport, error) {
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

func iflowFailureResult(message string) McpOperationResult {
	return McpOperationResult{
		Success: false,
		Error:   iflowStringPtr(message),
	}
}

func iflowGetExecEnv() SafeExecOptions {
	env := map[string]string{}
	if iflowMcpAgentGetEnhancedEnv != nil {
		env = iflowMcpAgentGetEnhancedEnv()
	}

	env = iflowCopyStringMap(env)
	env["NODE_OPTIONS"] = ""
	env["TERM"] = "dumb"
	env["NO_COLOR"] = "1"

	return SafeExecOptions{Env: env}
}

func iflowNormalizeStatusText(status string) string {
	switch status {
	case "已连接":
		return "Connected"
	case "已断开":
		return "Disconnected"
	default:
		return status
	}
}

func iflowSafeExec(command string, options SafeExecOptions) (ExecResult, error) {
	if iflowMcpAgentSafeExec == nil {
		return ExecResult{}, iflowTodo(
			"wire process/utils/safeExec.go into iflowMcpAgentSafeExec",
		)
	}
	return iflowMcpAgentSafeExec(command, options)
}

func iflowSortedKeys(values map[string]string) []string {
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

func iflowStringPtr(value string) *string {
	return &value
}

func iflowTodo(message string) error {
	return fmt.Errorf("TODO(refactor-go): %s", message)
}
