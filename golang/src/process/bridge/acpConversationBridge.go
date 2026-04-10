/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"os"
	"strings"
	"time"

	"ditto-golang/src/common/adapter"
	"ditto-golang/src/common/types"
	"ditto-golang/src/process/agent/acp"
	"ditto-golang/src/process/task"
	"ditto-golang/src/process/utils"
)

type acpConversationWorkerTaskManager interface {
	GetTask(id string) task.IAgentManager
	GetOrBuildTask(id string, options *task.BuildConversationOptions) (task.IAgentManager, error)
}

func init() {
	utils.RegisterInitBridgeStandaloneAcpConversationBridge(func(workerTaskManager any) {
		typed, ok := workerTaskManager.(acpConversationWorkerTaskManager)
		if !ok || typed == nil {
			return
		}

		InitAcpConversationBridge(typed)
	})
}

// InitAcpConversationBridge initializes the ACP conversation bridge by registering
// all IPC providers. This mirrors src/process/bridge/acpConversationBridge.ts.
func InitAcpConversationBridge(workerTaskManager acpConversationWorkerTaskManager) {
	// Debug provider to check environment variables
	adapter.AcpConversation.CheckEnv.Provider(func(_ struct{}) (adapter.IAcpCheckEnvResponse, error) {
		geminiAPIKey := os.Getenv("GEMINI_API_KEY")
		googleCloudProject := os.Getenv("GOOGLE_CLOUD_PROJECT")
		nodeEnv := os.Getenv("NODE_ENV")

		env := make(map[string]string)
		env["GEMINI_API_KEY"] = ternary(geminiAPIKey != "", "[SET]", "[NOT SET]")
		env["GOOGLE_CLOUD_PROJECT"] = ternary(googleCloudProject != "", "[SET]", "[NOT SET]")
		env["NODE_ENV"] = ternary(nodeEnv != "", nodeEnv, "[NOT SET]")

		return adapter.IAcpCheckEnvResponse{
			Env: env,
		}, nil
	})

	// detectCliPath - kept for backward compatibility, uses new detector results
	adapter.AcpConversation.DetectCLIPath.Provider(func(req struct {
		Backend types.AcpBackend `json:"backend"`
	}) (adapter.IBridgeResponse[struct {
		Path *string `json:"path,omitempty"`
	}], error) {
		agents := acp.AcpDetectorInstance.GetDetectedAgents()

		var agent *acp.DetectedAgent
		for _, a := range agents {
			if a.Backend == req.Backend {
				agent = &a
				break
			}
		}

		if agent != nil && agent.CLIPath != "" {
			return adapter.IBridgeResponse[struct {
				Path *string `json:"path,omitempty"`
			}]{
				Success: true,
				Data: &struct {
					Path *string `json:"path,omitempty"`
				}{Path: &agent.CLIPath},
			}, nil
		}

		return adapter.IBridgeResponse[struct {
			Path *string `json:"path,omitempty"`
		}]{
			Success: false,
			Msg:     acpConversationStringPtr(string(req.Backend) + " CLI not found. Please install it and ensure it's accessible."),
		}, nil
	})

	// getAvailableAgents - new ACP detection interface based on global flag
	// Enrich with MCP transport support info so the frontend can show accurate counts
	adapter.AcpConversation.GetAvailableAgents.Provider(func(_ struct{}) (adapter.IBridgeResponse[[]adapter.IAcpAvailableAgent], error) {
		agents := acp.AcpDetectorInstance.GetDetectedAgents()

		enriched := make([]adapter.IAcpAvailableAgent, 0, len(agents)+1)
		for _, agent := range agents {
			supportedTransports := getSupportedTransportsForAgent(agent)
			enriched = append(enriched, detectedAgentToIAcpAvailableAgent(agent, supportedTransports))
		}

		// Detect aionrs binary (non-ACP, uses JSON Lines protocol)
		// Insert at front so Aion CLI appears before other agents (including Gemini)
		aionrs := detectAionrs()
		if aionrs.Available {
			aionrsAgent := acp.DetectedAgent{
				Backend: types.AcpBackendAionrs,
				Name:    "Aion CLI",
				CLIPath: aionrs.Path,
			}
			supportedTransports := getSupportedTransportsForAgent(aionrsAgent)
			enriched = append([]adapter.IAcpAvailableAgent{
				detectedAgentToIAcpAvailableAgent(aionrsAgent, supportedTransports),
			}, enriched...)
		}

		return adapter.IBridgeResponse[[]adapter.IAcpAvailableAgent]{
			Success: true,
			Data:    &enriched,
		}, nil
	})

	// refreshCustomAgents - called when custom agents config changes
	adapter.AcpConversation.RefreshCustomAgents.Provider(func(_ struct{}) (adapter.IBridgeResponse[struct{}], error) {
		acp.AcpDetectorInstance.RefreshCustomAgents()
		return adapter.IBridgeResponse[struct{}]{
			Success: true,
		}, nil
	})

	// testCustomAgent - validates CLI exists and ACP handshake works
	adapter.AcpConversation.TestCustomAgent.Provider(func(req adapter.IAcpTestCustomAgentRequest) (adapter.IBridgeResponse[adapter.IAcpTestCustomAgentData], error) {
		// TODO(refactor-go): Import testCustomAgentConnection function once implemented
		// For now, return not implemented
		_ = req
		return adapter.IBridgeResponse[adapter.IAcpTestCustomAgentData]{
			Success: false,
			Msg:     acpConversationStringPtr("TODO(refactor-go): testCustomAgentConnection not yet implemented"),
		}, nil
	})

	// checkAgentHealth - check agent health by sending a real test message
	adapter.AcpConversation.CheckAgentHealth.Provider(func(req struct {
		Backend types.AcpBackend `json:"backend"`
	}) (adapter.IBridgeResponse[adapter.IAcpCheckAgentHealthData], error) {
		startTime := time.Now()

		// Step 1: Check if CLI is installed
		agents := acp.AcpDetectorInstance.GetDetectedAgents()

		var agent *acp.DetectedAgent
		for _, a := range agents {
			if a.Backend == req.Backend {
				agent = &a
				break
			}
		}

		// Skip CLI check for claude/codebuddy (uses npx) and codex (has its own detection)
		if (agent == nil || agent.CLIPath == "") &&
			req.Backend != types.AcpBackendClaude &&
			req.Backend != types.AcpBackendCodeBuddy &&
			req.Backend != types.AcpBackendCodex {
			return adapter.IBridgeResponse[adapter.IAcpCheckAgentHealthData]{
				Success: false,
				Msg:     acpConversationStringPtr(string(req.Backend) + " CLI not found"),
				Data: &adapter.IAcpCheckAgentHealthData{
					Available: false,
					Error:     acpConversationStringPtr("CLI not installed"),
				},
			}, nil
		}

		tempDir := os.TempDir()

		// Step 2: For ACP-based agents (claude, codex, gemini, qwen, etc.)
		connection := acp.NewAcpConnection()

		// Connect to the agent
		var cliPath string
		if agent != nil {
			cliPath = agent.CLIPath
		}
		var acpArgs []string
		if agent != nil {
			acpArgs = agent.ACPArgs
		}

		err := connection.Connect(req.Backend, cliPath, tempDir, acpArgs, nil)
		if err != nil {
			return buildHealthCheckErrorResponse(req.Backend, err), nil
		}

		// Create a new session
		_, err = connection.NewSession(tempDir, nil)
		if err != nil {
			_ = connection.Disconnect()
			return buildHealthCheckErrorResponse(req.Backend, err), nil
		}

		// Send a minimal test message - just need to verify we can communicate
		_, err = connection.SendPrompt("hi")
		if err != nil {
			_ = connection.Disconnect()
			return buildHealthCheckErrorResponse(req.Backend, err), nil
		}

		// If we get here, the agent responded successfully
		latency := int(time.Since(startTime).Milliseconds())

		// Clean up
		_ = connection.Disconnect()

		return adapter.IBridgeResponse[adapter.IAcpCheckAgentHealthData]{
			Success: true,
			Data: &adapter.IAcpCheckAgentHealthData{
				Available: true,
				Latency:   &latency,
			},
		}, nil
	})

	// getMode - Get current session mode for ACP/Gemini agents
	adapter.AcpConversation.GetMode.Provider(func(req struct {
		ConversationID string `json:"conversationId"`
	}) (adapter.IBridgeResponse[adapter.IAcpGetModeData], error) {
		taskValue := workerTaskManager.GetTask(req.ConversationID)
		if taskValue == nil {
			return adapter.IBridgeResponse[adapter.IAcpGetModeData]{
				Success: true,
				Data: &adapter.IAcpGetModeData{
					Mode:        "default",
					Initialized: false,
				},
			}, nil
		}

		// Check task type and get mode
		switch t := taskValue.(type) {
		case *task.AcpAgentManager:
			mode := t.GetMode()
			return adapter.IBridgeResponse[adapter.IAcpGetModeData]{
				Success: true,
				Data: &adapter.IAcpGetModeData{
					Mode:        mode.Mode,
					Initialized: mode.Initialized,
				},
			}, nil
		case *task.GeminiAgentManager:
			mode := t.GetMode()
			return adapter.IBridgeResponse[adapter.IAcpGetModeData]{
				Success: true,
				Data: &adapter.IAcpGetModeData{
					Mode:        mode.Mode,
					Initialized: mode.Initialized,
				},
			}, nil
		case *task.AionrsManager:
			mode := t.GetMode()
			return adapter.IBridgeResponse[adapter.IAcpGetModeData]{
				Success: true,
				Data: &adapter.IAcpGetModeData{
					Mode:        mode.Mode,
					Initialized: mode.Initialized,
				},
			}, nil
		default:
			return adapter.IBridgeResponse[adapter.IAcpGetModeData]{
				Success: true,
				Data: &adapter.IAcpGetModeData{
					Mode:        "default",
					Initialized: false,
				},
			}, nil
		}
	})

	// getModelInfo - Get model info for ACP/Codex agents
	adapter.AcpConversation.GetModelInfo.Provider(func(req struct {
		ConversationID string `json:"conversationId"`
	}) (adapter.IBridgeResponse[adapter.IAcpModelInfoData], error) {
		taskValue := workerTaskManager.GetTask(req.ConversationID)
		if taskValue == nil {
			return adapter.IBridgeResponse[adapter.IAcpModelInfoData]{
				Success: true,
				Data:    &adapter.IAcpModelInfoData{},
			}, nil
		}

		// Only AcpAgentManager supports GetModelInfo
		switch t := taskValue.(type) {
		case *task.AcpAgentManager:
			modelInfo := t.GetModelInfo()
			return adapter.IBridgeResponse[adapter.IAcpModelInfoData]{
				Success: true,
				Data: &adapter.IAcpModelInfoData{
					ModelInfo: modelInfo,
				},
			}, nil
		default:
			return adapter.IBridgeResponse[adapter.IAcpModelInfoData]{
				Success: true,
				Data:    &adapter.IAcpModelInfoData{},
			}, nil
		}
	})

	// probeModelInfo - Probe model info by creating a temporary connection
	adapter.AcpConversation.ProbeModelInfo.Provider(func(req adapter.IAcpProbeModelInfoRequest) (adapter.IBridgeResponse[adapter.IAcpModelInfoData], error) {
		agents := acp.AcpDetectorInstance.GetDetectedAgents()

		var agent *acp.DetectedAgent
		for _, a := range agents {
			if a.Backend == req.Backend {
				agent = &a
				break
			}
		}

		if (agent == nil || agent.CLIPath == "") &&
			req.Backend != types.AcpBackendClaude &&
			req.Backend != types.AcpBackendCodeBuddy &&
			req.Backend != types.AcpBackendCodex {
			return adapter.IBridgeResponse[adapter.IAcpModelInfoData]{
				Success: false,
				Msg:     acpConversationStringPtr(string(req.Backend) + " CLI not found"),
			}, nil
		}

		connection := acp.NewAcpConnection()
		tempDir := os.TempDir()

		var cliPath string
		if agent != nil {
			cliPath = agent.CLIPath
		}
		var acpArgs []string
		if agent != nil {
			acpArgs = agent.ACPArgs
		}

		err := connection.Connect(req.Backend, cliPath, tempDir, acpArgs, nil)
		if err != nil {
			if req.Backend == types.AcpBackendCodex {
				utils.MainWarn("[ACP codex]", "probeModelInfo failed", err.Error())
			}
			return adapter.IBridgeResponse[adapter.IAcpModelInfoData]{
				Success: false,
				Msg:     acpConversationStringPtr(err.Error()),
			}, nil
		}

		_, err = connection.NewSession(tempDir, nil)
		if err != nil {
			_ = connection.Disconnect()
			if req.Backend == types.AcpBackendCodex {
				utils.MainWarn("[ACP codex]", "probeModelInfo failed", err.Error())
			}
			return adapter.IBridgeResponse[adapter.IAcpModelInfoData]{
				Success: false,
				Msg:     acpConversationStringPtr(err.Error()),
			}, nil
		}

		modelInfo := acp.BuildAcpModelInfo(connection.GetConfigOptions(), connection.GetModels())

		if req.Backend == types.AcpBackendCodex {
			initializeResult := connection.GetInitializeResponse()
			summary := acp.SummarizeAcpModelInfo(modelInfo)
			utils.MainLog("[ACP codex]", "probeModelInfo completed", map[string]any{
				"initializeAgentInfo": initializeResult,
				"modelInfo":           summary,
			})
		}

		_ = connection.Disconnect()

		return adapter.IBridgeResponse[adapter.IAcpModelInfoData]{
			Success: true,
			Data: &adapter.IAcpModelInfoData{
				ModelInfo: modelInfo,
			},
		}, nil
	})

	// setModel - Set model for ACP agents
	adapter.AcpConversation.SetModel.Provider(func(req adapter.IAcpSetModelRequest) (adapter.IBridgeResponse[adapter.IAcpModelInfoData], error) {
		t, err := workerTaskManager.GetOrBuildTask(req.ConversationID, nil)
		if err != nil {
			return adapter.IBridgeResponse[adapter.IAcpModelInfoData]{
				Success: false,
				Msg:     acpConversationStringPtr(err.Error()),
			}, nil
		}

		if t == nil {
			return adapter.IBridgeResponse[adapter.IAcpModelInfoData]{
				Success: false,
				Msg:     acpConversationStringPtr("Conversation not found or not an ACP agent"),
			}, nil
		}

		// Only AcpAgentManager supports SetModel
		switch agent := t.(type) {
		case *task.AcpAgentManager:
			newModelInfo := agent.SetModel(req.ModelID)
			if newModelInfo == nil {
				return adapter.IBridgeResponse[adapter.IAcpModelInfoData]{
					Success: false,
					Msg:     acpConversationStringPtr("Failed to set model"),
				}, nil
			}
			return adapter.IBridgeResponse[adapter.IAcpModelInfoData]{
				Success: true,
				Data: &adapter.IAcpModelInfoData{
					ModelInfo: newModelInfo,
				},
			}, nil
		default:
			return adapter.IBridgeResponse[adapter.IAcpModelInfoData]{
				Success: false,
				Msg:     acpConversationStringPtr("Conversation not found or not an ACP agent"),
			}, nil
		}
	})

	// setMode - Set session mode for ACP/Gemini agents
	adapter.AcpConversation.SetMode.Provider(func(req adapter.IAcpSetModeRequest) (adapter.IBridgeResponse[struct {
		Mode string `json:"mode"`
	}], error) {
		t, err := workerTaskManager.GetOrBuildTask(req.ConversationID, nil)
		if err != nil {
			return adapter.IBridgeResponse[struct {
				Mode string `json:"mode"`
			}]{
				Success: false,
				Msg:     acpConversationStringPtr(err.Error()),
			}, nil
		}

		if t == nil {
			return adapter.IBridgeResponse[struct {
				Mode string `json:"mode"`
			}]{
				Success: false,
				Msg:     acpConversationStringPtr("Conversation not found"),
			}, nil
		}

		// Check task type and set mode
		switch agent := t.(type) {
		case *task.AcpAgentManager:
			result := agent.SetMode(req.Mode)
			if !result.Success || result.Data == nil {
				return adapter.IBridgeResponse[struct {
					Mode string `json:"mode"`
				}]{
					Success: false,
					Msg:     acpConversationStringPtr(result.Msg),
				}, nil
			}
			return adapter.IBridgeResponse[struct {
				Mode string `json:"mode"`
			}]{
				Success: true,
				Data: &struct {
					Mode string `json:"mode"`
				}{Mode: result.Data.Mode},
			}, nil
		case *task.GeminiAgentManager:
			result := agent.SetMode(req.Mode)
			if !result.Success || result.Data == nil {
				return adapter.IBridgeResponse[struct {
					Mode string `json:"mode"`
				}]{
					Success: false,
					Msg:     acpConversationStringPtr(result.Msg),
				}, nil
			}
			return adapter.IBridgeResponse[struct {
				Mode string `json:"mode"`
			}]{
				Success: true,
				Data: &struct {
					Mode string `json:"mode"`
				}{Mode: result.Data.Mode},
			}, nil
		case *task.AionrsManager:
			result := agent.SetMode(req.Mode)
			if !result.Success || result.Data == nil {
				return adapter.IBridgeResponse[struct {
					Mode string `json:"mode"`
				}]{
					Success: false,
					Msg:     acpConversationStringPtr("Failed to set mode"),
				}, nil
			}
			return adapter.IBridgeResponse[struct {
				Mode string `json:"mode"`
			}]{
				Success: true,
				Data: &struct {
					Mode string `json:"mode"`
				}{Mode: result.Data.Mode},
			}, nil
		default:
			return adapter.IBridgeResponse[struct {
				Mode string `json:"mode"`
			}]{
				Success: false,
				Msg:     acpConversationStringPtr("Mode switching not supported for this agent type"),
			}, nil
		}
	})

	// getConfigOptions - Get non-model config options for ACP agents
	adapter.AcpConversation.GetConfigOptions.Provider(func(req struct {
		ConversationID string `json:"conversationId"`
	}) (adapter.IBridgeResponse[adapter.IAcpGetConfigOptionsData], error) {
		t := workerTaskManager.GetTask(req.ConversationID)
		if t == nil {
			return adapter.IBridgeResponse[adapter.IAcpGetConfigOptionsData]{
				Success: true,
				Data: &adapter.IAcpGetConfigOptionsData{
					ConfigOptions: []map[string]any{},
				},
			}, nil
		}

		// Only AcpAgentManager supports GetConfigOptions
		switch agent := t.(type) {
		case *task.AcpAgentManager:
			configOptions := agent.GetConfigOptions()
			return adapter.IBridgeResponse[adapter.IAcpGetConfigOptionsData]{
				Success: true,
				Data: &adapter.IAcpGetConfigOptionsData{
					ConfigOptions: acpSessionConfigOptionsToMapSlice(configOptions),
				},
			}, nil
		default:
			return adapter.IBridgeResponse[adapter.IAcpGetConfigOptionsData]{
				Success: true,
				Data: &adapter.IAcpGetConfigOptionsData{
					ConfigOptions: []map[string]any{},
				},
			}, nil
		}
	})

	// setConfigOption - Set a config option value for ACP agents
	adapter.AcpConversation.SetConfigOption.Provider(func(req adapter.IAcpSetConfigOptionRequest) (adapter.IBridgeResponse[adapter.IAcpGetConfigOptionsData], error) {
		t, err := workerTaskManager.GetOrBuildTask(req.ConversationID, nil)
		if err != nil {
			return adapter.IBridgeResponse[adapter.IAcpGetConfigOptionsData]{
				Success: false,
				Msg:     acpConversationStringPtr(err.Error()),
			}, nil
		}

		if t == nil {
			return adapter.IBridgeResponse[adapter.IAcpGetConfigOptionsData]{
				Success: false,
				Msg:     acpConversationStringPtr("Conversation not found or not an ACP agent"),
			}, nil
		}

		// Only AcpAgentManager supports SetConfigOption
		switch agent := t.(type) {
		case *task.AcpAgentManager:
			configOptions := agent.SetConfigOption(req.ConfigID, req.Value)
			return adapter.IBridgeResponse[adapter.IAcpGetConfigOptionsData]{
				Success: true,
				Data: &adapter.IAcpGetConfigOptionsData{
					ConfigOptions: acpSessionConfigOptionsToMapSlice(configOptions),
				},
			}, nil
		default:
			return adapter.IBridgeResponse[adapter.IAcpGetConfigOptionsData]{
				Success: false,
				Msg:     acpConversationStringPtr("Conversation not found or not an ACP agent"),
			}, nil
		}
	})
}

// Helper types and functions

// AionrsDetectionResult mirrors the result from detectAionrs()
type AionrsDetectionResult struct {
	Available bool
	Path      string
}

// detectAionrs detects aionrs binary (non-ACP, uses JSON Lines protocol)
// TODO(refactor-go): Implement aionrs binary detection once src/process/agent/aionrs/binaryResolver.ts is migrated
func detectAionrs() AionrsDetectionResult {
	// TODO(refactor-go): Implement proper aionrs detection
	return AionrsDetectionResult{
		Available: false,
		Path:      "",
	}
}

// getSupportedTransportsForAgent returns supported MCP transports for an agent
// TODO(refactor-go): Implement using McpService.GetSupportedTransportsForAgent once src/process/services/mcpServices/McpService.ts is migrated
func getSupportedTransportsForAgent(agent acp.DetectedAgent) []string {
	// TODO(refactor-go): Replace with actual MCP service call
	_ = agent
	return []string{}
}

// detectedAgentToIAcpAvailableAgent converts a DetectedAgent to IAcpAvailableAgent
func detectedAgentToIAcpAvailableAgent(agent acp.DetectedAgent, supportedTransports []string) adapter.IAcpAvailableAgent {
	var cliPath, customAgentID, context, avatar, presetAgentType *string
	var isPreset, isExtension *bool
	var extensionName *string

	if agent.CLIPath != "" {
		cliPath = &agent.CLIPath
	}
	if agent.CustomAgentID != "" {
		customAgentID = &agent.CustomAgentID
	}
	if agent.Context != "" {
		context = &agent.Context
	}
	if agent.Avatar != "" {
		avatar = &agent.Avatar
	}
	if agent.PresetAgentType != "" {
		presetAgentType = &agent.PresetAgentType
	}
	if agent.IsPreset {
		isPreset = &agent.IsPreset
	}
	if agent.IsExtension {
		isExtension = &agent.IsExtension
	}
	if agent.ExtensionName != "" {
		extensionName = &agent.ExtensionName
	}

	return adapter.IAcpAvailableAgent{
		Backend:             agent.Backend,
		Name:                agent.Name,
		CLIPath:             cliPath,
		CustomAgentID:       customAgentID,
		IsPreset:            isPreset,
		Context:             context,
		Avatar:              avatar,
		PresetAgentType:     presetAgentType,
		SupportedTransports: supportedTransports,
		IsExtension:         isExtension,
		ExtensionName:       extensionName,
	}
}

// buildHealthCheckErrorResponse builds an error response for agent health check
func buildHealthCheckErrorResponse(backend types.AcpBackend, err error) adapter.IBridgeResponse[adapter.IAcpCheckAgentHealthData] {
	errorMsg := err.Error()
	lowerError := strings.ToLower(errorMsg)

	// Check for authentication-related errors
	if strings.Contains(lowerError, "auth") ||
		strings.Contains(lowerError, "login") ||
		strings.Contains(lowerError, "credential") ||
		strings.Contains(lowerError, "api key") ||
		strings.Contains(lowerError, "unauthorized") ||
		strings.Contains(lowerError, "forbidden") {
		return adapter.IBridgeResponse[adapter.IAcpCheckAgentHealthData]{
			Success: false,
			Msg:     acpConversationStringPtr(string(backend) + " not authenticated"),
			Data: &adapter.IAcpCheckAgentHealthData{
				Available: false,
				Error:     acpConversationStringPtr("Not authenticated"),
			},
		}
	}

	return adapter.IBridgeResponse[adapter.IAcpCheckAgentHealthData]{
		Success: false,
		Msg:     acpConversationStringPtr(string(backend) + " health check failed: " + errorMsg),
		Data: &adapter.IAcpCheckAgentHealthData{
			Available: false,
			Error:     &errorMsg,
		},
	}
}

// Helper functions

func ternary(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

func acpConversationStringPtr(s string) *string {
	return &s
}

// acpSessionConfigOptionsToMapSlice converts []types.AcpSessionConfigOption to []map[string]any
func acpSessionConfigOptionsToMapSlice(options []types.AcpSessionConfigOption) []map[string]any {
	if len(options) == 0 {
		return []map[string]any{}
	}

	result := make([]map[string]any, 0, len(options))
	for _, opt := range options {
		optMap := map[string]any{
			"id":            opt.ID,
			"name":          opt.Name,
			"label":         opt.Label,
			"description":   opt.Description,
			"category":      opt.Category,
			"type":          opt.Type,
			"currentValue":  opt.CurrentValue,
			"selectedValue": opt.SelectedValue,
		}
		if len(opt.Options) > 0 {
			optMap["options"] = opt.Options
		}
		result = append(result, optMap)
	}

	return result
}
