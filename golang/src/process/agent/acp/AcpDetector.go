/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	types "ditto-golang/src/common/types"
	extensions "ditto-golang/src/process/extensions"
	processutils "ditto-golang/src/process/utils"
)

// TODO(refactor-go): This file intentionally keeps direct dependencies on the
// mirrored process config / extension registry / shell env layers to stay 1:1
// with src/process/agent/acp/AcpDetector.ts. The following external APIs are
// expected to be implemented outside this file:
// - processutils.ProcessConfig.Get("acp.customAgents")
// - processutils.GetEnhancedEnv()
// - extensions.GetExtensionRegistryInstance().GetAcpAdapters()

type DetectedAgent struct {
	Backend         types.AcpBackendAll `json:"backend"`
	Name            string              `json:"name"`
	CLIPath         string              `json:"cliPath,omitempty"`
	ACPArgs         []string            `json:"acpArgs,omitempty"`
	CustomAgentID   string              `json:"customAgentId,omitempty"`
	IsPreset        bool                `json:"isPreset,omitempty"`
	Context         string              `json:"context,omitempty"`
	Avatar          string              `json:"avatar,omitempty"`
	PresetAgentType string              `json:"presetAgentType,omitempty"`
	IsExtension     bool                `json:"isExtension,omitempty"`
	ExtensionName   string              `json:"extensionName,omitempty"`
}

func init() {
	processutils.RegisterInitBridgeStandaloneAcpDetectorInitializer(func() {
		AcpDetectorInstance.Initialize()
	})
}

// AcpDetector detects ACP-capable agents once during startup and caches them globally.
type AcpDetector struct {
	mu             sync.RWMutex
	detectedAgents []DetectedAgent
	isDetected     bool
}

func NewAcpDetector() *AcpDetector {
	return &AcpDetector{
		detectedAgents: make([]DetectedAgent, 0),
	}
}

// addExtensionAgentsToList hot-loads extension-contributed ACP adapters without persisting them.
func (d *AcpDetector) addExtensionAgentsToList(detected *[]DetectedAgent) {
	if detected == nil {
		return
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[AcpDetector] Failed to load extension ACP adapters: %v", recovered)
		}
	}()

	registry := extensions.GetExtensionRegistryInstance()
	if registry == nil {
		return
	}

	adaptersValue := registry.GetAcpAdapters()
	adapters, err := decodeJSONValue[[]map[string]any](adaptersValue)
	if err != nil {
		log.Printf("[AcpDetector] Failed to load extension ACP adapters: %v", err)
		return
	}

	if len(adapters) == 0 {
		return
	}

	extensionAgents := make([]DetectedAgent, 0, len(adapters))
	for _, adapter := range adapters {
		id := acpDetectorGetOptionalString(adapter, "id")
		name := acpDetectorGetOptionalString(adapter, "name")
		if name == "" {
			name = id
		}

		defaultCLIPath := acpDetectorGetOptionalString(adapter, "defaultCliPath")
		avatar := acpDetectorGetOptionalString(adapter, "avatar")
		acpArgs := getOptionalStringSlice(adapter, "acpArgs")
		extensionName := acpDetectorGetOptionalString(adapter, "_extensionName")
		if extensionName == "" {
			extensionName = "unknown-extension"
		}

		// The current ACP runtime only supports CLI/stdio adapters.
		if defaultCLIPath == "" {
			connectionType := acpDetectorGetOptionalString(adapter, "connectionType")
			if connectionType == "" {
				connectionType = "unknown"
			}

			log.Printf(
				`[AcpDetector] Skipping adapter "%s" (%s): only CLI/stdio adapters are supported at runtime`,
				name,
				connectionType,
			)
			continue
		}

		extensionAgents = append(extensionAgents, DetectedAgent{
			Backend:       types.AcpBackendCustom,
			Name:          name,
			CLIPath:       defaultCLIPath,
			ACPArgs:       cloneStringSlice(acpArgs),
			Avatar:        avatar,
			CustomAgentID: fmt.Sprintf("ext:%s:%s", extensionName, id),
			IsExtension:   true,
			ExtensionName: extensionName,
		})
	}

	if len(extensionAgents) > 0 {
		*detected = append(*detected, extensionAgents...)
	}
}

// addCustomAgentsToList appends enabled custom agents from config to the detected list.
func (d *AcpDetector) addCustomAgentsToList(detected *[]DetectedAgent) {
	if detected == nil {
		return
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[AcpDetector] Unexpected error loading custom agents: %v", recovered)
		}
	}()

	customAgentsValue, err := processutils.ProcessConfig.Get("acp.customAgents")
	if err != nil {
		if isExpectedConfigReadError(err) {
			return
		}

		log.Printf("[AcpDetector] Unexpected error loading custom agents: %v", err)
		return
	}

	customAgents, err := decodeJSONValue[[]map[string]any](customAgentsValue)
	if err != nil {
		log.Printf("[AcpDetector] Unexpected error loading custom agents: %v", err)
		return
	}

	if len(customAgents) == 0 {
		return
	}

	customDetectedAgents := make([]DetectedAgent, 0, len(customAgents))
	for _, agent := range customAgents {
		enabled := getOptionalBool(agent, "enabled")
		defaultCLIPath := acpDetectorGetOptionalString(agent, "defaultCliPath")
		isPreset := getOptionalBool(agent, "isPreset")
		if !enabled || (defaultCLIPath == "" && !isPreset) {
			continue
		}

		name := acpDetectorGetOptionalString(agent, "name")
		if name == "" {
			name = "Custom Agent"
		}

		customDetectedAgents = append(customDetectedAgents, DetectedAgent{
			Backend:         types.AcpBackendCustom,
			Name:            name,
			CLIPath:         defaultCLIPath,
			ACPArgs:         cloneStringSlice(getOptionalStringSlice(agent, "acpArgs")),
			CustomAgentID:   acpDetectorGetOptionalString(agent, "id"),
			IsPreset:        isPreset,
			Context:         acpDetectorGetOptionalString(agent, "context"),
			Avatar:          acpDetectorGetOptionalString(agent, "avatar"),
			PresetAgentType: acpDetectorGetOptionalString(agent, "presetAgentType"),
		})
	}

	if len(customDetectedAgents) > 0 {
		*detected = append(*detected, customDetectedAgents...)
	}
}

// Initialize runs one-time ACP agent detection using the potential CLI list.
func (d *AcpDetector) Initialize() {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.isDetected {
		return
	}

	log.Printf("[ACP] Starting agent detection...")
	startTime := time.Now()

	isWindows := runtime.GOOS == "windows"
	whichCommand := "which"
	if isWindows {
		whichCommand = "where"
	}

	// Get the enhanced environment with the user's shell PATH.
	enhancedEnv := processutils.GetEnhancedEnv()

	potentialCLIs := types.GetPotentialAcpClis()
	results := make([]*DetectedAgent, len(potentialCLIs))

	var wg sync.WaitGroup
	for index, cli := range potentialCLIs {
		index := index
		cli := cli

		wg.Add(1)
		go func() {
			defer wg.Done()

			if !isCLIAvailable(cli.Cmd, whichCommand, isWindows, enhancedEnv) {
				return
			}

			results[index] = &DetectedAgent{
				Backend: cli.BackendID,
				Name:    cli.Name,
				CLIPath: cli.Cmd,
				ACPArgs: cloneStringSlice(cli.Args),
			}
		}()
	}

	wg.Wait()

	detected := make([]DetectedAgent, 0, len(potentialCLIs)+1)

	// Always add the built-in Gemini entry as the default option.
	detected = append(detected, DetectedAgent{
		Backend: types.AcpBackendGemini,
		Name:    "Gemini CLI",
	})

	for _, result := range results {
		if result == nil {
			continue
		}

		detected = append(detected, cloneDetectedAgent(*result))
	}

	d.addExtensionAgentsToList(&detected)
	d.addCustomAgentsToList(&detected)

	d.detectedAgents = detected
	d.isDetected = true

	log.Printf("[ACP] Detection completed in %dms, found %d agents", time.Since(startTime).Milliseconds(), len(detected))
}

// GetDetectedAgents returns the cached detection result.
func (d *AcpDetector) GetDetectedAgents() []DetectedAgent {
	d.mu.RLock()
	defer d.mu.RUnlock()

	return cloneDetectedAgents(d.detectedAgents)
}

// HasAgents reports whether any ACP agent is currently available.
func (d *AcpDetector) HasAgents() bool {
	d.mu.RLock()
	defer d.mu.RUnlock()

	return len(d.detectedAgents) > 0
}

// RefreshCustomAgents updates only the configured custom-agent subset.
func (d *AcpDetector) RefreshCustomAgents() {
	d.mu.Lock()
	defer d.mu.Unlock()

	filtered := make([]DetectedAgent, 0, len(d.detectedAgents))
	for _, agent := range d.detectedAgents {
		if agent.Backend == types.AcpBackendCustom && !agent.IsExtension {
			continue
		}

		filtered = append(filtered, cloneDetectedAgent(agent))
	}

	d.detectedAgents = filtered
	d.addCustomAgentsToList(&d.detectedAgents)
}

var AcpDetectorInstance = NewAcpDetector()

func isCLIAvailable(cliCommand string, whichCommand string, isWindows bool, env map[string]string) bool {
	if cliCommand == "" {
		return false
	}

	if err := runCommandWithTimeout(whichCommand, []string{cliCommand}, env, time.Second); err == nil {
		return true
	}

	if !isWindows {
		return false
	}

	powerShellCommand := fmt.Sprintf(
		"Get-Command -All %s | Select-Object -First 1 | Out-Null",
		cliCommand,
	)

	return runCommandWithTimeout(
		"powershell",
		[]string{"-NoProfile", "-NonInteractive", "-Command", powerShellCommand},
		env,
		time.Second,
	) == nil
}

func runCommandWithTimeout(name string, args []string, env map[string]string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if env != nil {
		cmd.Env = acpDetectorEnvMapToSlice(env)
	}

	return cmd.Run()
}

func acpDetectorEnvMapToSlice(env map[string]string) []string {
	if len(env) == 0 {
		return nil
	}

	envSlice := make([]string, 0, len(env))
	for key, value := range env {
		envSlice = append(envSlice, key+"="+value)
	}

	return envSlice
}

func isExpectedConfigReadError(err error) bool {
	if err == nil {
		return false
	}

	message := err.Error()
	return strings.Contains(message, "ENOENT") || strings.Contains(message, "not found")
}

func decodeJSONValue[T any](value any) (T, error) {
	var decoded T
	if value == nil {
		return decoded, nil
	}

	bytes, err := json.Marshal(value)
	if err != nil {
		return decoded, err
	}

	if err := json.Unmarshal(bytes, &decoded); err != nil {
		return decoded, err
	}

	return decoded, nil
}

func cloneDetectedAgent(agent DetectedAgent) DetectedAgent {
	cloned := agent
	cloned.ACPArgs = cloneStringSlice(agent.ACPArgs)
	return cloned
}

func cloneDetectedAgents(agents []DetectedAgent) []DetectedAgent {
	if len(agents) == 0 {
		return []DetectedAgent{}
	}

	cloned := make([]DetectedAgent, len(agents))
	for index, agent := range agents {
		cloned[index] = cloneDetectedAgent(agent)
	}

	return cloned
}

func cloneStringSlice(values []string) []string {
	if len(values) == 0 {
		return nil
	}

	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func acpDetectorGetOptionalString(input map[string]any, key string) string {
	value, ok := input[key]
	if !ok {
		return ""
	}

	stringValue, ok := value.(string)
	if !ok {
		return ""
	}

	return stringValue
}

func getOptionalBool(input map[string]any, key string) bool {
	value, ok := input[key]
	if !ok {
		return false
	}

	boolValue, ok := value.(bool)
	if !ok {
		return false
	}

	return boolValue
}

func getOptionalStringSlice(input map[string]any, key string) []string {
	value, ok := input[key]
	if !ok || value == nil {
		return nil
	}

	switch typed := value.(type) {
	case []string:
		return cloneStringSlice(typed)
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			stringValue, ok := item.(string)
			if ok {
				values = append(values, stringValue)
			}
		}
		return cloneStringSlice(values)
	default:
		return nil
	}
}
