/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package mcpServices

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"runtime"
	"sync"
	"time"
)

// TODO(refactor-go): Replace the file-local placeholders below with direct
// imports from:
// - golang/src/common/config/storage.go
// - golang/src/process/services/mcpServices/McpProtocol.go
// once those files expose stable shared Go types.

type AcpBackend string

type McpSource string

const (
	McpSourceClaude    McpSource = "claude"
	McpSourceCodebuddy McpSource = "codebuddy"
	McpSourceQwen      McpSource = "qwen"
	McpSourceIflow     McpSource = "iflow"
	McpSourceGemini    McpSource = "gemini"
	McpSourceAionui    McpSource = "aionui"
	McpSourceCodex     McpSource = "codex"
	McpSourceAionrs    McpSource = "aionrs"
)

type IMcpTool struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	InputSchema any     `json:"inputSchema,omitempty"`
}

type IMcpServer struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Description   *string    `json:"description,omitempty"`
	Enabled       bool       `json:"enabled"`
	Transport     any        `json:"transport"`
	Tools         []IMcpTool `json:"tools,omitempty"`
	Status        *string    `json:"status,omitempty"`
	LastConnected *int64     `json:"lastConnected,omitempty"`
	CreatedAt     int64      `json:"createdAt"`
	UpdatedAt     int64      `json:"updatedAt"`
	OriginalJSON  string     `json:"originalJson"`
	Builtin       *bool      `json:"builtin,omitempty"`
}

type McpConnectionTestResult struct {
	Success         bool       `json:"success"`
	Tools           []IMcpTool `json:"tools,omitempty"`
	Error           *string    `json:"error,omitempty"`
	NeedsAuth       *bool      `json:"needsAuth,omitempty"`
	AuthMethod      *string    `json:"authMethod,omitempty"`
	WWWAuthenticate *string    `json:"wwwAuthenticate,omitempty"`
}

type McpOperationResult struct {
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

type DetectedMcpServer struct {
	Source  McpSource    `json:"source"`
	Servers []IMcpServer `json:"servers"`
}

type McpSyncAgentResult struct {
	Agent   string  `json:"agent"`
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

type McpSyncResult struct {
	Success bool                 `json:"success"`
	Results []McpSyncAgentResult `json:"results"`
}

type AgentConfig struct {
	Backend AcpBackend `json:"backend"`
	Name    string     `json:"name"`
	CliPath *string    `json:"cliPath,omitempty"`
}

// IMcpProtocol mirrors the protocol imported from McpProtocol.ts.
//
// TODO(refactor-go): Replace this placeholder with the real protocol from
// golang/src/process/services/mcpServices/McpProtocol.go.
type IMcpProtocol interface {
	DetectMcpServers(cliPath ...string) []IMcpServer
	GetSupportedTransports() []string
	TestMcpConnection(serverOrTransport any) (McpConnectionTestResult, error)
	InstallMcpServers(mcpServers []IMcpServer) McpOperationResult
	RemoveMcpServer(mcpServerName string) McpOperationResult
}

type detectionTarget struct {
	AgentInstance IMcpProtocol
	Source        McpSource
}

var mcpServiceAgentOrder = []McpSource{
	McpSourceClaude,
	McpSourceCodebuddy,
	McpSourceQwen,
	McpSourceIflow,
	McpSourceGemini,
	McpSourceAionui,
	McpSourceCodex,
	McpSourceAionrs,
}

/**
 * MCP服务 - 负责协调各个Agent的MCP操作协议
 * 新架构：只定义协议，具体实现由各个Agent类完成
 *
 * Agent 类型说明：
 * - AcpBackend ('claude', 'qwen', 'iflow', 'gemini', 'codex'等): 支持的 ACP 后端
 * - 'aionui': @office-ai/aioncli-core (AionUi 本地管理的 Gemini 实现)
 */
type McpService struct {
	agents map[McpSource]IMcpProtocol

	/**
	 * Service-level operation lock to serialize heavy MCP operations.
	 * Prevents concurrent getAgentMcpConfigs / syncMcpToAgents / removeMcpFromAgents
	 * which would otherwise spawn dozens of child processes simultaneously,
	 * causing resource exhaustion and potential system freezes.
	 */
	operationLock sync.Mutex
}

func NewMcpService() *McpService {
	service := &McpService{
		agents: map[McpSource]IMcpProtocol{},
	}

	// TODO(refactor-go): Wire direct constructors once the external packages
	// expose compatible shared protocol types:
	// service.agents[McpSourceClaude] = agents.NewClaudeMcpAgent()
	// service.agents[McpSourceCodebuddy] = agents.NewCodebuddyMcpAgent()
	// service.agents[McpSourceQwen] = agents.NewQwenMcpAgent()
	// service.agents[McpSourceIflow] = agents.NewIflowMcpAgent()
	// service.agents[McpSourceGemini] = agents.NewGeminiMcpAgent()
	// service.agents[McpSourceAionui] = agents.NewAionuiMcpAgent()
	// service.agents[McpSourceCodex] = agents.NewCodexMcpAgent()
	// service.agents[McpSourceAionrs] = agents.NewAionrsMcpAgent()

	return service
}

func (s *McpService) isCliAvailable(cliCommand string) bool {
	isWindows := runtime.GOOS == "windows"
	whichCommand := "which"
	if isWindows {
		whichCommand = "where"
	}

	if mcpServiceRunCLIProbe(whichCommand, cliCommand) {
		return true
	}

	if !isWindows {
		return false
	}

	return mcpServiceRunCLIProbe(
		"powershell",
		"-NoProfile",
		"-NonInteractive",
		"-Command",
		fmt.Sprintf("Get-Command -All %s | Select-Object -First 1 | Out-Null", cliCommand),
	)
}

func (s *McpService) getAgent(backend McpSource) IMcpProtocol {
	return s.agents[backend]
}

func (s *McpService) getAgentForConfig(agent AgentConfig) IMcpProtocol {
	if agent.Backend == AcpBackend(McpSourceGemini) && agent.CliPath == nil {
		return s.agents[McpSourceAionui]
	}

	return s.agents[McpSource(agent.Backend)]
}

func (s *McpService) addNativeGeminiIfNeeded(agents []AgentConfig) []AgentConfig {
	hasNativeGemini := false
	for _, agent := range agents {
		if agent.Backend == AcpBackend(McpSourceGemini) && agent.CliPath != nil && *agent.CliPath == "gemini" {
			hasNativeGemini = true
			break
		}
	}

	if hasNativeGemini {
		return agents
	}

	if !s.isCliAvailable("gemini") {
		return agents
	}

	nativeCliPath := "gemini"
	allAgents := append([]AgentConfig{}, agents...)
	allAgents = append(allAgents, AgentConfig{
		Backend: AcpBackend(McpSourceGemini),
		Name:    "Google Gemini CLI",
		CliPath: &nativeCliPath,
	})

	log.Printf("[McpService] Added native Gemini CLI to agent list")
	return allAgents
}

func (s *McpService) getDetectionTarget(agent AgentConfig) detectionTarget {
	agentInstance := s.getAgentForConfig(agent)
	source := McpSource(agent.Backend)
	if agent.Backend == AcpBackend(McpSourceGemini) && agent.CliPath == nil {
		source = McpSourceGemini
	}

	return detectionTarget{
		AgentInstance: agentInstance,
		Source:        source,
	}
}

func (s *McpService) mergeDetectedServers(results []DetectedMcpServer) []DetectedMcpServer {
	merged := make(map[McpSource]map[string]IMcpServer, len(results))
	sourceOrder := make([]McpSource, 0, len(results))
	serverOrderBySource := make(map[McpSource][]string, len(results))

	for _, result := range results {
		serversByName, exists := merged[result.Source]
		if !exists {
			serversByName = map[string]IMcpServer{}
			merged[result.Source] = serversByName
			sourceOrder = append(sourceOrder, result.Source)
		}

		for _, server := range result.Servers {
			if _, exists := serversByName[server.Name]; exists {
				continue
			}

			serversByName[server.Name] = server
			serverOrderBySource[result.Source] = append(serverOrderBySource[result.Source], server.Name)
		}
	}

	mergedResults := make([]DetectedMcpServer, 0, len(sourceOrder))
	for _, source := range sourceOrder {
		serverNames := serverOrderBySource[source]
		servers := make([]IMcpServer, 0, len(serverNames))
		for _, serverName := range serverNames {
			servers = append(servers, merged[source][serverName])
		}

		mergedResults = append(mergedResults, DetectedMcpServer{
			Source:  source,
			Servers: servers,
		})
	}

	return mergedResults
}

func (s *McpService) GetAgentMcpConfigs(agents []AgentConfig) []DetectedMcpServer {
	return mcpServiceWithLock(s, func() []DetectedMcpServer {
		allAgentsToCheck := s.addNativeGeminiIfNeeded(agents)

		results := make([]DetectedMcpServer, len(allAgentsToCheck))
		included := make([]bool, len(allAgentsToCheck))
		var resultsMu sync.Mutex
		var waitGroup sync.WaitGroup

		for index, agent := range allAgentsToCheck {
			index := index
			agent := agent
			waitGroup.Add(1)

			go func() {
				defer waitGroup.Done()
				defer func() {
					if recovered := recover(); recovered != nil {
						log.Printf("[McpService] Failed to detect MCP servers for %s: %v", agent.Backend, recovered)
					}
				}()

				target := s.getDetectionTarget(agent)
				if target.AgentInstance == nil {
					log.Printf("[McpService] No agent instance for backend: %s", agent.Backend)
					return
				}

				servers := target.AgentInstance.DetectMcpServers(mcpServiceCliPathArg(agent.CliPath)...)
				log.Printf(
					"[McpService] Detected %d MCP servers for %s (cliPath: %s)",
					len(servers),
					agent.Backend,
					mcpServiceCliPathLabel(agent.CliPath),
				)

				if len(servers) == 0 {
					return
				}

				resultsMu.Lock()
				results[index] = DetectedMcpServer{
					Source:  target.Source,
					Servers: servers,
				}
				included[index] = true
				resultsMu.Unlock()
			}()
		}

		waitGroup.Wait()

		filtered := make([]DetectedMcpServer, 0, len(results))
		for index, result := range results {
			if included[index] {
				filtered = append(filtered, result)
			}
		}

		return s.mergeDetectedServers(filtered)
	})
}

func (s *McpService) GetSupportedTransportsForAgent(agent struct {
	Backend string
	CliPath *string
}) []string {
	agentInstance := s.getAgentForConfig(AgentConfig{
		Backend: AcpBackend(agent.Backend),
		CliPath: agent.CliPath,
	})
	if agentInstance == nil {
		return []string{}
	}

	return agentInstance.GetSupportedTransports()
}

func (s *McpService) TestMcpConnection(server IMcpServer) McpConnectionTestResult {
	for _, source := range mcpServiceAgentOrder {
		firstAgent := s.getAgent(source)
		if firstAgent == nil {
			continue
		}

		result, err := firstAgent.TestMcpConnection(server)
		if err != nil {
			errorText := err.Error()
			return McpConnectionTestResult{
				Success: false,
				Error:   &errorText,
			}
		}

		return result
	}

	errorText := "No agent available for connection testing"
	return McpConnectionTestResult{
		Success: false,
		Error:   &errorText,
	}
}

func (s *McpService) SyncMcpToAgents(mcpServers []IMcpServer, agents []AgentConfig) McpSyncResult {
	enabledServers := make([]IMcpServer, 0, len(mcpServers))
	for _, server := range mcpServers {
		if server.Enabled {
			enabledServers = append(enabledServers, server)
		}
	}

	if len(enabledServers) == 0 {
		return McpSyncResult{
			Success: true,
			Results: []McpSyncAgentResult{},
		}
	}

	return mcpServiceWithLock(s, func() McpSyncResult {
		allAgents := s.addNativeGeminiIfNeeded(agents)
		results := make([]McpSyncAgentResult, len(allAgents))
		var waitGroup sync.WaitGroup

		for index, agent := range allAgents {
			index := index
			agent := agent
			waitGroup.Add(1)

			go func() {
				defer waitGroup.Done()
				defer func() {
					if recovered := recover(); recovered != nil {
						errorText := mcpServiceRecoveredError(recovered)
						results[index] = McpSyncAgentResult{
							Agent:   agent.Name,
							Success: false,
							Error:   &errorText,
						}
					}
				}()

				agentInstance := s.getAgentForConfig(agent)
				if agentInstance == nil {
					log.Printf("[McpService] Skipping MCP sync for unsupported backend: %s", agent.Backend)
					results[index] = McpSyncAgentResult{
						Agent:   agent.Name,
						Success: true,
					}
					return
				}

				result := agentInstance.InstallMcpServers(enabledServers)
				results[index] = McpSyncAgentResult{
					Agent:   agent.Name,
					Success: result.Success,
					Error:   result.Error,
				}
			}()
		}

		waitGroup.Wait()

		allSuccess := true
		for _, result := range results {
			if !result.Success {
				allSuccess = false
				break
			}
		}

		return McpSyncResult{
			Success: allSuccess,
			Results: results,
		}
	})
}

func (s *McpService) RemoveMcpFromAgents(mcpServerName string, agents []AgentConfig) McpSyncResult {
	return mcpServiceWithLock(s, func() McpSyncResult {
		allAgents := s.addNativeGeminiIfNeeded(agents)
		results := make([]McpSyncAgentResult, len(allAgents))
		var waitGroup sync.WaitGroup

		for index, agent := range allAgents {
			index := index
			agent := agent
			waitGroup.Add(1)

			go func() {
				defer waitGroup.Done()
				defer func() {
					if recovered := recover(); recovered != nil {
						errorText := mcpServiceRecoveredError(recovered)
						results[index] = McpSyncAgentResult{
							Agent:   mcpServiceBackendAgentName(agent),
							Success: false,
							Error:   &errorText,
						}
					}
				}()

				agentInstance := s.getAgentForConfig(agent)
				if agentInstance == nil {
					log.Printf("[McpService] Skipping MCP removal for unsupported backend: %s", agent.Backend)
					results[index] = McpSyncAgentResult{
						Agent:   mcpServiceBackendAgentName(agent),
						Success: true,
					}
					return
				}

				result := agentInstance.RemoveMcpServer(mcpServerName)
				results[index] = McpSyncAgentResult{
					Agent:   mcpServiceBackendAgentName(agent),
					Success: result.Success,
					Error:   result.Error,
				}
			}()
		}

		waitGroup.Wait()

		return McpSyncResult{
			Success: true,
			Results: results,
		}
	})
}

func mcpServiceRunCLIProbe(name string, args ...string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	command := exec.CommandContext(ctx, name, args...)
	if err := command.Run(); err != nil {
		return false
	}

	return true
}

func mcpServiceWithLock[T any](service *McpService, operation func() T) T {
	service.operationLock.Lock()
	defer service.operationLock.Unlock()
	return operation()
}

func mcpServiceCliPathArg(cliPath *string) []string {
	if cliPath == nil {
		return nil
	}

	return []string{*cliPath}
}

func mcpServiceCliPathLabel(cliPath *string) string {
	if cliPath == nil || *cliPath == "" {
		return "default"
	}

	return *cliPath
}

func mcpServiceRecoveredError(recovered any) string {
	if recovered == nil {
		return "unknown error"
	}

	if err, ok := recovered.(error); ok {
		return err.Error()
	}

	if text, ok := recovered.(string); ok {
		return text
	}

	return fmt.Sprint(recovered)
}

func mcpServiceBackendAgentName(agent AgentConfig) string {
	return string(agent.Backend) + ":" + agent.Name
}

// McpServiceInstance mirrors the exported TS singleton `mcpService`.
var McpServiceInstance = NewMcpService()
