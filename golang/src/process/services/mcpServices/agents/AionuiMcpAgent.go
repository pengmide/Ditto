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
	"strings"
	"sync"
	"time"
)

// AionuiMcpAgent mirrors src/process/services/mcpServices/agents/AionuiMcpAgent.ts.
//
// TODO(refactor-go): Replace the file-local protocol placeholders below with
// the shared Go mirror of src/process/services/mcpServices/McpProtocol.ts once
// golang/src/process/services/mcpServices/McpProtocol.go exposes stable types
// and the common AbstractMcpAgent equivalent.
//
// TODO(refactor-go): Replace the file-local ProcessConfig injection points
// below with direct calls into golang/src/process/utils/initStorage.go once the
// mirrored ProcessConfig API is ready for import without pulling unresolved
// placeholders into this file's compile path.

const (
	aionuiMcpAgentBackend          = "aionui"
	aionuiMcpAgentDefaultTimeoutMs = int64(30000)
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

type aionuiRawMcpServer struct {
	ID           string             `json:"id"`
	Name         string             `json:"name"`
	Transport    aionuiRawTransport `json:"transport"`
	Tools        []IMcpTool         `json:"tools,omitempty"`
	Enabled      bool               `json:"enabled"`
	Status       string             `json:"status,omitempty"`
	CreatedAt    int64              `json:"createdAt"`
	UpdatedAt    int64              `json:"updatedAt"`
	Description  string             `json:"description,omitempty"`
	OriginalJSON string             `json:"originalJson"`
}

type aionuiRawTransport struct {
	Type    string            `json:"type"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

var (
	aionuiMcpAgentProcessConfigGet func(string) (any, error)
	aionuiMcpAgentProcessConfigSet func(string, any) (any, error)
)

// AionuiMcpAgent mirrors the TS AionuiMcpAgent class.
type AionuiMcpAgent struct {
	mu      sync.Mutex
	backend string
	timeout int64
}

// NewAionuiMcpAgent mirrors new AionuiMcpAgent().
func NewAionuiMcpAgent() *AionuiMcpAgent {
	return &AionuiMcpAgent{
		backend: aionuiMcpAgentBackend,
		timeout: aionuiMcpAgentDefaultTimeoutMs,
	}
}

// GetSupportedTransports mirrors getSupportedTransports().
func (a *AionuiMcpAgent) GetSupportedTransports() []string {
	return []string{"stdio", "sse", "http", "streamable_http"}
}

// GetBackendType mirrors the backend identifier passed to super().
func (a *AionuiMcpAgent) GetBackendType() string {
	return a.backend
}

// DetectMcpServers mirrors detectMcpServers().
func (a *AionuiMcpAgent) DetectMcpServers(cliPath ...string) []IMcpServer {
	_ = cliPath

	a.mu.Lock()
	defer a.mu.Unlock()

	rawConfig, err := aionuiProcessConfigGet("mcp.config")
	if err != nil {
		log.Printf("[AionuiMcpAgent] Failed to detect MCP servers: %v", err)
		return []IMcpServer{}
	}

	mcpConfig := aionuiDecodeMcpServers(rawConfig)
	if len(mcpConfig) == 0 {
		return []IMcpServer{}
	}

	supportedTypes := a.GetSupportedTransports()
	filtered := make([]IMcpServer, 0, len(mcpConfig))
	for _, server := range mcpConfig {
		if aionuiContainsString(supportedTypes, aionuiTransportType(server.Transport)) {
			filtered = append(filtered, aionuiCloneMcpServer(server))
		}
	}

	return filtered
}

// InstallMcpServers mirrors installMcpServers().
func (a *AionuiMcpAgent) InstallMcpServers(mcpServers []IMcpServer) (result McpOperationResult) {
	a.mu.Lock()
	defer a.mu.Unlock()

	currentConfig, err := aionuiProcessConfigGet("mcp.config")
	if err != nil {
		log.Printf("[AionuiMcpAgent] Failed to install MCP servers: %v", err)
		return aionuiFailureResult(aionuiErrorText(err))
	}

	existingServers := aionuiDecodeMcpServers(currentConfig)
	mergedServers := make([]IMcpServer, 0, len(existingServers)+len(mcpServers))
	nameIndex := make(map[string]int, len(existingServers))

	for _, server := range existingServers {
		cloned := aionuiCloneMcpServer(server)
		nameIndex[cloned.Name] = len(mergedServers)
		mergedServers = append(mergedServers, cloned)
	}

	supportedTypes := a.GetSupportedTransports()
	now := time.Now().UnixMilli()
	for _, server := range mcpServers {
		transportType := aionuiTransportType(server.Transport)
		if !aionuiContainsString(supportedTypes, transportType) {
			log.Printf("[AionuiMcpAgent] Skipping %s: unsupported transport type %s", server.Name, transportType)
			continue
		}

		updatedServer := aionuiCloneMcpServer(server)
		updatedServer.UpdatedAt = now

		if index, exists := nameIndex[updatedServer.Name]; exists {
			mergedServers[index] = updatedServer
			continue
		}

		nameIndex[updatedServer.Name] = len(mergedServers)
		mergedServers = append(mergedServers, updatedServer)
	}

	if _, err := aionuiProcessConfigSet("mcp.config", mergedServers); err != nil {
		log.Printf("[AionuiMcpAgent] Failed to install MCP servers: %v", err)
		return aionuiFailureResult(aionuiErrorText(err))
	}

	log.Printf("[AionuiMcpAgent] Installed MCP servers: %s", aionuiJoinServerNames(mcpServers))
	return McpOperationResult{Success: true}
}

// RemoveMcpServer mirrors removeMcpServer().
func (a *AionuiMcpAgent) RemoveMcpServer(mcpServerName string) McpOperationResult {
	log.Printf("[AionuiMcpAgent] Skip removing '%s' - config managed by renderer", mcpServerName)
	return McpOperationResult{Success: true}
}

func aionuiCloneMcpServer(server IMcpServer) IMcpServer {
	cloned := IMcpServer{
		ID:           server.ID,
		Name:         server.Name,
		Transport:    aionuiCloneTransport(server.Transport),
		Tools:        aionuiCopyTools(server.Tools),
		Enabled:      server.Enabled,
		CreatedAt:    server.CreatedAt,
		UpdatedAt:    server.UpdatedAt,
		OriginalJSON: server.OriginalJSON,
	}
	if server.Status != nil {
		status := *server.Status
		cloned.Status = &status
	}
	if server.Description != nil {
		description := *server.Description
		cloned.Description = &description
	}
	return cloned
}

func aionuiCloneTransport(transport IMcpServerTransport) IMcpServerTransport {
	switch typed := transport.(type) {
	case IMcpServerTransportStdio:
		return IMcpServerTransportStdio{
			Type:    typed.Type,
			Command: typed.Command,
			Args:    aionuiCopyStringSlice(typed.Args),
			Env:     aionuiCopyStringMap(typed.Env),
		}
	case *IMcpServerTransportStdio:
		if typed == nil {
			return nil
		}
		return IMcpServerTransportStdio{
			Type:    typed.Type,
			Command: typed.Command,
			Args:    aionuiCopyStringSlice(typed.Args),
			Env:     aionuiCopyStringMap(typed.Env),
		}
	case IMcpServerTransportSSE:
		return IMcpServerTransportSSE{
			Type:    typed.Type,
			URL:     typed.URL,
			Headers: aionuiCopyStringMap(typed.Headers),
		}
	case *IMcpServerTransportSSE:
		if typed == nil {
			return nil
		}
		return IMcpServerTransportSSE{
			Type:    typed.Type,
			URL:     typed.URL,
			Headers: aionuiCopyStringMap(typed.Headers),
		}
	case IMcpServerTransportHTTP:
		return IMcpServerTransportHTTP{
			Type:    typed.Type,
			URL:     typed.URL,
			Headers: aionuiCopyStringMap(typed.Headers),
		}
	case *IMcpServerTransportHTTP:
		if typed == nil {
			return nil
		}
		return IMcpServerTransportHTTP{
			Type:    typed.Type,
			URL:     typed.URL,
			Headers: aionuiCopyStringMap(typed.Headers),
		}
	case IMcpServerTransportStreamableHTTP:
		return IMcpServerTransportStreamableHTTP{
			Type:    typed.Type,
			URL:     typed.URL,
			Headers: aionuiCopyStringMap(typed.Headers),
		}
	case *IMcpServerTransportStreamableHTTP:
		if typed == nil {
			return nil
		}
		return IMcpServerTransportStreamableHTTP{
			Type:    typed.Type,
			URL:     typed.URL,
			Headers: aionuiCopyStringMap(typed.Headers),
		}
	default:
		return nil
	}
}

func aionuiContainsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func aionuiCopyStringMap(source map[string]string) map[string]string {
	if len(source) == 0 {
		return map[string]string{}
	}
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func aionuiCopyStringSlice(source []string) []string {
	if len(source) == 0 {
		return []string{}
	}
	result := make([]string, len(source))
	copy(result, source)
	return result
}

func aionuiCopyTools(source []IMcpTool) []IMcpTool {
	if len(source) == 0 {
		return []IMcpTool{}
	}
	result := make([]IMcpTool, 0, len(source))
	for _, tool := range source {
		cloned := IMcpTool{Name: tool.Name}
		if tool.Description != nil {
			description := *tool.Description
			cloned.Description = &description
		}
		result = append(result, cloned)
	}
	return result
}

func aionuiDecodeMcpServers(raw any) []IMcpServer {
	if raw == nil {
		return []IMcpServer{}
	}

	switch typed := raw.(type) {
	case []IMcpServer:
		result := make([]IMcpServer, 0, len(typed))
		for _, server := range typed {
			result = append(result, aionuiCloneMcpServer(server))
		}
		return result
	case []*IMcpServer:
		result := make([]IMcpServer, 0, len(typed))
		for _, server := range typed {
			if server == nil {
				continue
			}
			result = append(result, aionuiCloneMcpServer(*server))
		}
		return result
	}

	payload, err := json.Marshal(raw)
	if err != nil {
		return []IMcpServer{}
	}

	var decoded []aionuiRawMcpServer
	if err := json.Unmarshal(payload, &decoded); err != nil {
		return []IMcpServer{}
	}

	result := make([]IMcpServer, 0, len(decoded))
	for _, rawServer := range decoded {
		transport, ok := aionuiDecodeTransport(rawServer.Transport)
		if !ok {
			continue
		}

		server := IMcpServer{
			ID:           rawServer.ID,
			Name:         rawServer.Name,
			Transport:    transport,
			Tools:        aionuiCopyTools(rawServer.Tools),
			Enabled:      rawServer.Enabled,
			CreatedAt:    rawServer.CreatedAt,
			UpdatedAt:    rawServer.UpdatedAt,
			OriginalJSON: rawServer.OriginalJSON,
		}
		if rawServer.Status != "" {
			status := McpServerStatus(rawServer.Status)
			server.Status = &status
		}
		if rawServer.Description != "" {
			description := rawServer.Description
			server.Description = &description
		}
		result = append(result, server)
	}

	return result
}

func aionuiDecodeTransport(raw aionuiRawTransport) (IMcpServerTransport, bool) {
	switch raw.Type {
	case string(McpTransportTypeStdio):
		return IMcpServerTransportStdio{
			Type:    McpTransportTypeStdio,
			Command: raw.Command,
			Args:    aionuiCopyStringSlice(raw.Args),
			Env:     aionuiCopyStringMap(raw.Env),
		}, true
	case string(McpTransportTypeSSE):
		return IMcpServerTransportSSE{
			Type:    McpTransportTypeSSE,
			URL:     raw.URL,
			Headers: aionuiCopyStringMap(raw.Headers),
		}, true
	case string(McpTransportTypeHTTP):
		return IMcpServerTransportHTTP{
			Type:    McpTransportTypeHTTP,
			URL:     raw.URL,
			Headers: aionuiCopyStringMap(raw.Headers),
		}, true
	case string(McpTransportTypeStreamableHTTP):
		return IMcpServerTransportStreamableHTTP{
			Type:    McpTransportTypeStreamableHTTP,
			URL:     raw.URL,
			Headers: aionuiCopyStringMap(raw.Headers),
		}, true
	default:
		return nil, false
	}
}

func aionuiErrorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func aionuiFailureResult(message string) McpOperationResult {
	return McpOperationResult{
		Success: false,
		Error:   aionuiStringPtr(message),
	}
}

func aionuiJoinServerNames(servers []IMcpServer) string {
	names := make([]string, 0, len(servers))
	for _, server := range servers {
		names = append(names, server.Name)
	}
	return strings.Join(names, ", ")
}

func aionuiProcessConfigGet(key string) (any, error) {
	if aionuiMcpAgentProcessConfigGet == nil {
		return nil, aionuiTodo(fmt.Sprintf("wire ProcessConfig.Get(%q)", key))
	}
	return aionuiMcpAgentProcessConfigGet(key)
}

func aionuiProcessConfigSet(key string, value any) (any, error) {
	if aionuiMcpAgentProcessConfigSet == nil {
		return nil, aionuiTodo(fmt.Sprintf("wire ProcessConfig.Set(%q)", key))
	}
	return aionuiMcpAgentProcessConfigSet(key, value)
}

func aionuiStringPtr(value string) *string {
	return &value
}

func aionuiTodo(message string) error {
	return fmt.Errorf("TODO(refactor-go): %s", message)
}

func aionuiTransportType(transport IMcpServerTransport) string {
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
