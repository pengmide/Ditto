/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// AionrsMcpAgent mirrors src/process/services/mcpServices/agents/AionrsMcpAgent.ts.
//
// TODO(refactor-go): Replace the file-local protocol placeholders below with
// the shared Go mirror of src/process/services/mcpServices/McpProtocol.ts once
// golang/src/process/services/mcpServices/McpProtocol.go exposes stable types
// and the common AbstractMcpAgent equivalent.
//
// TODO(refactor-go): Replace the file-local getEnhancedEnv / TOML parser
// injection points below with direct imports from:
// - golang/src/process/utils/shellEnv.go
// - the Go mirror of smol-toml parse/stringify
// once those packages are implemented without pulling unresolved placeholders
// into this file's compile path.

const (
	aionrsMcpAgentBackend             = "aionrs"
	aionrsMcpAgentDefaultTimeoutMs    = int64(30000)
	aionrsConfigPathCommandTimeout    = 3000 * time.Millisecond
	aionrsTransportStreamableHTTPTOML = "streamable-http"
)

var cachedConfigPath string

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

type AionrsTransportType string

const (
	AionrsTransportTypeStdio          AionrsTransportType = "stdio"
	AionrsTransportTypeSSE            AionrsTransportType = "sse"
	AionrsTransportTypeStreamableHTTP AionrsTransportType = aionrsTransportStreamableHTTPTOML
)

type AionrsServerConfig struct {
	Transport AionrsTransportType `json:"transport"`
	Command   string              `json:"command,omitempty"`
	Args      []string            `json:"args,omitempty"`
	Env       map[string]string   `json:"env,omitempty"`
	URL       string              `json:"url,omitempty"`
	Headers   map[string]string   `json:"headers,omitempty"`
}

type aionrsConfigFile struct {
	Raw     map[string]any
	Servers map[string]AionrsServerConfig
}

var (
	aionrsGetEnhancedEnv func() map[string]string
	aionrsTomlParse      func(string) (map[string]any, error)
	aionrsTomlStringify  func(map[string]any) (string, error)
)

// AionrsMcpAgent mirrors the TS AionrsMcpAgent class.
type AionrsMcpAgent struct {
	mu              sync.Mutex
	backend         string
	timeout         int64
	resolvedCliPath string
}

// NewAionrsMcpAgent mirrors new AionrsMcpAgent().
func NewAionrsMcpAgent() *AionrsMcpAgent {
	return &AionrsMcpAgent{
		backend: aionrsMcpAgentBackend,
		timeout: aionrsMcpAgentDefaultTimeoutMs,
	}
}

// GetSupportedTransports mirrors getSupportedTransports().
func (a *AionrsMcpAgent) GetSupportedTransports() []string {
	return []string{"stdio", "sse", "streamable_http"}
}

// GetBackendType mirrors getBackendType().
func (a *AionrsMcpAgent) GetBackendType() string {
	return a.backend
}

func getAionrsConfigPath(cliPath string) (string, error) {
	if cachedConfigPath != "" {
		return cachedConfigPath, nil
	}

	command := cliPath
	if command == "" {
		command = "aionrs"
	}

	env, err := aionrsEnhancedEnv()
	if err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), aionrsConfigPathCommandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, command, "--config-path")
	cmd.Env = aionrsEnvList(env)
	output, err := cmd.Output()
	if err != nil {
		return "", err
	}

	cachedConfigPath = aionrsTrimSpace(string(output))
	return cachedConfigPath, nil
}

func toAionUiTransportType(aionrsType AionrsTransportType) McpTransportType {
	if aionrsType == AionrsTransportTypeStreamableHTTP {
		return McpTransportTypeStreamableHTTP
	}
	return McpTransportType(aionrsType)
}

func toAionrsTransportType(transportType McpTransportType) AionrsTransportType {
	if transportType == McpTransportTypeStreamableHTTP || transportType == McpTransportTypeHTTP {
		return AionrsTransportTypeStreamableHTTP
	}
	return AionrsTransportType(transportType)
}

func toMcpServer(name string, config AionrsServerConfig) IMcpServer {
	transportType := toAionUiTransportType(config.Transport)
	now := time.Now().UnixMilli()

	var transport IMcpServerTransport
	if transportType == McpTransportTypeStdio {
		transport = IMcpServerTransportStdio{
			Type:    McpTransportTypeStdio,
			Command: config.Command,
			Args:    aionrsCopyStringSlice(config.Args),
			Env:     aionrsCopyStringMap(config.Env),
		}
	} else {
		switch transportType {
		case McpTransportTypeSSE:
			transport = IMcpServerTransportSSE{
				Type:    McpTransportTypeSSE,
				URL:     config.URL,
				Headers: aionrsCopyStringMap(config.Headers),
			}
		case McpTransportTypeHTTP:
			transport = IMcpServerTransportHTTP{
				Type:    McpTransportTypeHTTP,
				URL:     config.URL,
				Headers: aionrsCopyStringMap(config.Headers),
			}
		default:
			transport = IMcpServerTransportStreamableHTTP{
				Type:    McpTransportTypeStreamableHTTP,
				URL:     config.URL,
				Headers: aionrsCopyStringMap(config.Headers),
			}
		}
	}

	status := McpServerStatusDisconnected
	description := ""
	originalJSON, err := json.MarshalIndent(map[string]any{
		"mcpServers": map[string]AionrsServerConfig{
			name: config,
		},
	}, "", "  ")
	if err != nil {
		originalJSON = []byte("{}")
	}

	return IMcpServer{
		ID:           fmt.Sprintf("aionrs_%s", name),
		Name:         name,
		Transport:    transport,
		Tools:        []IMcpTool{},
		Enabled:      true,
		Status:       &status,
		CreatedAt:    now,
		UpdatedAt:    now,
		Description:  &description,
		OriginalJSON: string(originalJSON),
	}
}

func toAionrsConfig(server IMcpServer) AionrsServerConfig {
	aionrsType := toAionrsTransportType(aionrsTransportType(server.Transport))

	if stdioTransport, ok := aionrsAsStdioTransport(server.Transport); ok {
		config := AionrsServerConfig{
			Transport: aionrsType,
			Command:   stdioTransport.Command,
		}
		if len(stdioTransport.Args) > 0 {
			config.Args = aionrsCopyStringSlice(stdioTransport.Args)
		}
		if len(stdioTransport.Env) > 0 {
			config.Env = aionrsCopyStringMap(stdioTransport.Env)
		}
		return config
	}

	url, headers := aionrsRemoteTransportFields(server.Transport)
	config := AionrsServerConfig{
		Transport: aionrsType,
		URL:       url,
	}
	if len(headers) > 0 {
		config.Headers = headers
	}
	return config
}

func (a *AionrsMcpAgent) readConfig(cliPath ...string) (aionrsConfigFile, error) {
	resolvedCliPath := ""
	if len(cliPath) > 0 {
		resolvedCliPath = cliPath[0]
	}

	configPath, err := getAionrsConfigPath(resolvedCliPath)
	if err != nil {
		return aionrsConfigFile{}, err
	}

	content, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return aionrsConfigFile{
				Raw:     map[string]any{},
				Servers: map[string]AionrsServerConfig{},
			}, nil
		}
		return aionrsConfigFile{}, err
	}

	raw, err := aionrsParseToml(string(content))
	if err != nil {
		return aionrsConfigFile{}, err
	}

	return aionrsConfigFile{
		Raw:     aionrsCopyAnyMap(raw),
		Servers: aionrsDecodeServers(raw),
	}, nil
}

func (a *AionrsMcpAgent) writeConfig(config aionrsConfigFile) error {
	configPath, err := getAionrsConfigPath(a.resolvedCliPath)
	if err != nil {
		return err
	}

	raw := aionrsCopyAnyMap(config.Raw)
	if raw == nil {
		raw = map[string]any{}
	}

	mcpSection := aionrsAsAnyMap(raw["mcp"])
	if mcpSection == nil {
		mcpSection = map[string]any{}
	} else {
		mcpSection = aionrsCopyAnyMap(mcpSection)
	}

	serversSection := map[string]any{}
	for name, server := range config.Servers {
		serversSection[name] = aionrsEncodeServer(server)
	}
	mcpSection["servers"] = serversSection
	raw["mcp"] = mcpSection

	content, err := aionrsStringifyToml(raw)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(configPath, []byte(content), 0o644)
}

// DetectMcpServers mirrors detectMcpServers().
func (a *AionrsMcpAgent) DetectMcpServers(cliPath ...string) []IMcpServer {
	a.mu.Lock()
	defer a.mu.Unlock()

	resolvedCliPath := ""
	if len(cliPath) > 0 {
		resolvedCliPath = cliPath[0]
	}
	a.resolvedCliPath = resolvedCliPath

	config, err := a.readConfig(resolvedCliPath)
	if err != nil {
		log.Printf("[AionrsMcpAgent] Failed to detect MCP servers: %v", err)
		return []IMcpServer{}
	}

	if len(config.Servers) == 0 {
		return []IMcpServer{}
	}

	mcpServers := make([]IMcpServer, 0, len(config.Servers))
	for name, serverConfig := range config.Servers {
		mcpServers = append(mcpServers, toMcpServer(name, serverConfig))
	}

	log.Printf("[AionrsMcpAgent] Detection complete: found %d server(s)", len(mcpServers))
	return mcpServers
}

// InstallMcpServers mirrors installMcpServers().
func (a *AionrsMcpAgent) InstallMcpServers(mcpServers []IMcpServer) (result McpOperationResult) {
	a.mu.Lock()
	defer a.mu.Unlock()

	config, err := a.readConfig()
	if err != nil {
		return aionrsFailureResult(aionrsErrorText(err))
	}
	if config.Raw == nil {
		config.Raw = map[string]any{}
	}
	if config.Servers == nil {
		config.Servers = map[string]AionrsServerConfig{}
	}

	supportedTypes := a.GetSupportedTransports()
	for _, server := range mcpServers {
		transportType := aionrsTransportType(server.Transport)
		if !aionrsContainsString(supportedTypes, string(transportType)) {
			log.Printf("[AionrsMcpAgent] Skipping %s: unsupported transport %s", server.Name, transportType)
			continue
		}
		config.Servers[server.Name] = toAionrsConfig(server)
		log.Printf("[AionrsMcpAgent] Added MCP server: %s", server.Name)
	}

	if err := a.writeConfig(config); err != nil {
		return aionrsFailureResult(aionrsErrorText(err))
	}

	return McpOperationResult{Success: true}
}

// RemoveMcpServer mirrors removeMcpServer().
func (a *AionrsMcpAgent) RemoveMcpServer(mcpServerName string) (result McpOperationResult) {
	a.mu.Lock()
	defer a.mu.Unlock()

	config, err := a.readConfig()
	if err != nil {
		return aionrsFailureResult(aionrsErrorText(err))
	}

	if len(config.Servers) == 0 {
		log.Printf("[AionrsMcpAgent] MCP server %s not found (may already be removed)", mcpServerName)
		return McpOperationResult{Success: true}
	}

	if _, exists := config.Servers[mcpServerName]; !exists {
		log.Printf("[AionrsMcpAgent] MCP server %s not found (may already be removed)", mcpServerName)
		return McpOperationResult{Success: true}
	}

	delete(config.Servers, mcpServerName)
	if err := a.writeConfig(config); err != nil {
		return aionrsFailureResult(aionrsErrorText(err))
	}

	log.Printf("[AionrsMcpAgent] Removed MCP server: %s", mcpServerName)
	return McpOperationResult{Success: true}
}

func aionrsAsAnyMap(value any) map[string]any {
	if value == nil {
		return nil
	}
	switch typed := value.(type) {
	case map[string]any:
		return typed
	case map[string]string:
		result := make(map[string]any, len(typed))
		for key, entry := range typed {
			result[key] = entry
		}
		return result
	default:
		return nil
	}
}

func aionrsAsStdioTransport(transport IMcpServerTransport) (IMcpServerTransportStdio, bool) {
	switch typed := transport.(type) {
	case IMcpServerTransportStdio:
		return IMcpServerTransportStdio{
			Type:    typed.Type,
			Command: typed.Command,
			Args:    aionrsCopyStringSlice(typed.Args),
			Env:     aionrsCopyStringMap(typed.Env),
		}, true
	case *IMcpServerTransportStdio:
		if typed == nil {
			return IMcpServerTransportStdio{}, false
		}
		return IMcpServerTransportStdio{
			Type:    typed.Type,
			Command: typed.Command,
			Args:    aionrsCopyStringSlice(typed.Args),
			Env:     aionrsCopyStringMap(typed.Env),
		}, true
	default:
		return IMcpServerTransportStdio{}, false
	}
}

func aionrsContainsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func aionrsCopyAnyMap(source map[string]any) map[string]any {
	if len(source) == 0 {
		return map[string]any{}
	}
	result := make(map[string]any, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func aionrsCopyStringMap(source map[string]string) map[string]string {
	if len(source) == 0 {
		return map[string]string{}
	}
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func aionrsCopyStringSlice(source []string) []string {
	if len(source) == 0 {
		return []string{}
	}
	result := make([]string, len(source))
	copy(result, source)
	return result
}

func aionrsDecodeServers(raw map[string]any) map[string]AionrsServerConfig {
	mcpSection := aionrsAsAnyMap(raw["mcp"])
	if mcpSection == nil {
		return map[string]AionrsServerConfig{}
	}

	serversSection := aionrsAsAnyMap(mcpSection["servers"])
	if serversSection == nil {
		return map[string]AionrsServerConfig{}
	}

	result := make(map[string]AionrsServerConfig, len(serversSection))
	for name, value := range serversSection {
		serverMap := aionrsAsAnyMap(value)
		if serverMap == nil {
			continue
		}

		config := AionrsServerConfig{
			Transport: AionrsTransportType(aionrsValueString(serverMap["transport"])),
			Command:   aionrsValueString(serverMap["command"]),
			Args:      aionrsValueStringSlice(serverMap["args"]),
			Env:       aionrsValueStringMap(serverMap["env"]),
			URL:       aionrsValueString(serverMap["url"]),
			Headers:   aionrsValueStringMap(serverMap["headers"]),
		}
		if config.Transport == "" {
			continue
		}
		result[name] = config
	}

	return result
}

func aionrsEncodeServer(server AionrsServerConfig) map[string]any {
	result := map[string]any{
		"transport": string(server.Transport),
	}
	if server.Command != "" {
		result["command"] = server.Command
	}
	if len(server.Args) > 0 {
		result["args"] = aionrsCopyStringSlice(server.Args)
	}
	if len(server.Env) > 0 {
		result["env"] = aionrsCopyStringMap(server.Env)
	}
	if server.URL != "" {
		result["url"] = server.URL
	}
	if len(server.Headers) > 0 {
		result["headers"] = aionrsCopyStringMap(server.Headers)
	}
	return result
}

func aionrsEnhancedEnv() (map[string]string, error) {
	if aionrsGetEnhancedEnv == nil {
		return nil, aionrsTodo("wire process/utils/shellEnv.getEnhancedEnv()")
	}
	return aionrsCopyStringMap(aionrsGetEnhancedEnv()), nil
}

func aionrsEnvList(env map[string]string) []string {
	if len(env) == 0 {
		return []string{}
	}
	result := make([]string, 0, len(env))
	for key, value := range env {
		result = append(result, fmt.Sprintf("%s=%s", key, value))
	}
	return result
}

func aionrsErrorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func aionrsFailureResult(message string) McpOperationResult {
	return McpOperationResult{
		Success: false,
		Error:   aionrsStringPtr(message),
	}
}

func aionrsParseToml(content string) (map[string]any, error) {
	if aionrsTomlParse == nil {
		return nil, aionrsTodo("wire smol-toml parse()")
	}
	return aionrsTomlParse(content)
}

func aionrsRemoteTransportFields(transport IMcpServerTransport) (string, map[string]string) {
	switch typed := transport.(type) {
	case IMcpServerTransportSSE:
		return typed.URL, aionrsCopyStringMap(typed.Headers)
	case *IMcpServerTransportSSE:
		if typed == nil {
			return "", map[string]string{}
		}
		return typed.URL, aionrsCopyStringMap(typed.Headers)
	case IMcpServerTransportHTTP:
		return typed.URL, aionrsCopyStringMap(typed.Headers)
	case *IMcpServerTransportHTTP:
		if typed == nil {
			return "", map[string]string{}
		}
		return typed.URL, aionrsCopyStringMap(typed.Headers)
	case IMcpServerTransportStreamableHTTP:
		return typed.URL, aionrsCopyStringMap(typed.Headers)
	case *IMcpServerTransportStreamableHTTP:
		if typed == nil {
			return "", map[string]string{}
		}
		return typed.URL, aionrsCopyStringMap(typed.Headers)
	default:
		return "", map[string]string{}
	}
}

func aionrsStringifyToml(value map[string]any) (string, error) {
	if aionrsTomlStringify == nil {
		return "", aionrsTodo("wire smol-toml stringify()")
	}
	return aionrsTomlStringify(value)
}

func aionrsStringPtr(value string) *string {
	return &value
}

func aionrsTodo(message string) error {
	return fmt.Errorf("TODO(refactor-go): %s", message)
}

func aionrsTransportType(transport IMcpServerTransport) McpTransportType {
	switch typed := transport.(type) {
	case IMcpServerTransportStdio:
		return typed.Type
	case *IMcpServerTransportStdio:
		if typed == nil {
			return ""
		}
		return typed.Type
	case IMcpServerTransportSSE:
		return typed.Type
	case *IMcpServerTransportSSE:
		if typed == nil {
			return ""
		}
		return typed.Type
	case IMcpServerTransportHTTP:
		return typed.Type
	case *IMcpServerTransportHTTP:
		if typed == nil {
			return ""
		}
		return typed.Type
	case IMcpServerTransportStreamableHTTP:
		return typed.Type
	case *IMcpServerTransportStreamableHTTP:
		if typed == nil {
			return ""
		}
		return typed.Type
	default:
		return ""
	}
}

func aionrsTrimSpace(value string) string {
	start := 0
	for start < len(value) && (value[start] == ' ' || value[start] == '\n' || value[start] == '\r' || value[start] == '\t') {
		start++
	}
	end := len(value)
	for end > start && (value[end-1] == ' ' || value[end-1] == '\n' || value[end-1] == '\r' || value[end-1] == '\t') {
		end--
	}
	return value[start:end]
}

func aionrsValueString(value any) string {
	if value == nil {
		return ""
	}
	if typed, ok := value.(string); ok {
		return typed
	}
	return ""
}

func aionrsValueStringMap(value any) map[string]string {
	raw := aionrsAsAnyMap(value)
	if raw == nil {
		return map[string]string{}
	}
	result := make(map[string]string, len(raw))
	for key, entry := range raw {
		if typed, ok := entry.(string); ok {
			result[key] = typed
		}
	}
	return result
}

func aionrsValueStringSlice(value any) []string {
	if value == nil {
		return []string{}
	}
	raw, ok := value.([]any)
	if !ok {
		if typed, ok := value.([]string); ok {
			return aionrsCopyStringSlice(typed)
		}
		return []string{}
	}
	result := make([]string, 0, len(raw))
	for _, entry := range raw {
		if typed, ok := entry.(string); ok {
			result = append(result, typed)
		}
	}
	return result
}
