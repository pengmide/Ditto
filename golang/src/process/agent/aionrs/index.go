/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package aionrs

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const AIONRS_PROJECT_CONFIG = ".aionrs.toml"

type StreamEvent struct {
	Type  string `json:"type"`
	Data  any    `json:"data"`
	MsgID string `json:"msg_id"`
}

type StreamEventHandler func(event StreamEvent)

type AionrsAgentOptions struct {
	Workspace     string             `json:"workspace"`
	Model         AionrsSpawnModel   `json:"model"`
	Proxy         *string            `json:"proxy,omitempty"`
	YoloMode      *bool              `json:"yoloMode,omitempty"`
	PresetRules   *string            `json:"presetRules,omitempty"`
	MaxTokens     *int               `json:"maxTokens,omitempty"`
	MaxTurns      *int               `json:"maxTurns,omitempty"`
	SessionID     *string            `json:"sessionId,omitempty"`
	Resume        *string            `json:"resume,omitempty"`
	OnStreamEvent StreamEventHandler `json:"-"`
}

type aionrsProjectConfigBackup struct {
	Path    string
	Content *string
}

type AionrsAgent struct {
	mu sync.Mutex

	childProcess  *exec.Cmd
	stdin         io.WriteCloser
	ready         bool
	readyDone     bool
	readyErr      error
	readyCh       chan struct{}
	onStreamEvent StreamEventHandler
	options       AionrsAgentOptions
	activeMsgID   *string
	configBackup  *aionrsProjectConfigBackup
	SessionID     *string
}

func NewAionrsAgent(options AionrsAgentOptions) *AionrsAgent {
	agent := &AionrsAgent{
		onStreamEvent: options.OnStreamEvent,
		options:       options,
	}
	agent.resetReadyState()
	return agent
}

func (agent *AionrsAgent) Bootstrap() error {
	return agent.waitReady(0)
}

func (agent *AionrsAgent) Start() error {
	binaryPath := ResolveAionrsBinary()
	if binaryPath == nil {
		return fmt.Errorf("aionrs binary not found")
	}

	spawnConfig := BuildSpawnConfig(agent.options.Model, BuildSpawnOptions{
		Workspace:   agent.options.Workspace,
		MaxTokens:   agent.options.MaxTokens,
		MaxTurns:    agent.options.MaxTurns,
		AutoApprove: agent.options.YoloMode,
		SessionID:   agent.options.SessionID,
		Resume:      agent.options.Resume,
	})

	if spawnConfig.ProjectConfig != "" {
		if err := agent.writeProjectConfig(spawnConfig.ProjectConfig); err != nil {
			return err
		}
	}

	command := exec.Command(*binaryPath, spawnConfig.Args...)
	command.Env = mergeEnvironment(os.Environ(), spawnConfig.Env)
	command.Dir = agent.options.Workspace

	stdin, err := command.StdinPipe()
	if err != nil {
		agent.restoreProjectConfig()
		return err
	}

	stdout, err := command.StdoutPipe()
	if err != nil {
		agent.restoreProjectConfig()
		return err
	}

	stderr, err := command.StderrPipe()
	if err != nil {
		agent.restoreProjectConfig()
		return err
	}

	agent.mu.Lock()
	agent.childProcess = command
	agent.stdin = stdin
	agent.mu.Unlock()

	if err := command.Start(); err != nil {
		agent.restoreProjectConfig()
		agent.clearChildProcess()
		return err
	}

	go agent.readStdout(stdout)
	go agent.readStderr(stderr)
	go agent.waitForExit(command)

	waitErr := agent.waitReady(30 * time.Second)
	if waitErr != nil {
		if agent.options.Resume != nil && *agent.options.Resume != "" {
			log.Printf("[AionrsAgent] Resume failed, falling back to new session: %v", waitErr)

			resumeValue := *agent.options.Resume
			agent.options.Resume = nil
			agent.options.SessionID = &resumeValue
			agent.resetReadyState()

			return agent.Start()
		}

		return waitErr
	}

	if agent.options.PresetRules != nil && *agent.options.PresetRules != "" && agent.options.Resume == nil {
		if err := agent.SendCommand(AionrsCommand{
			Type: AionrsCommandTypeInitHistory,
			Text: "[Assistant System Rules]\n" + *agent.options.PresetRules,
		}); err != nil {
			return err
		}
	}

	return nil
}

func (agent *AionrsAgent) handleEvent(event AionrsEvent) {
	switch event.Type {
	case AionrsEventTypeReady:
		agent.mu.Lock()
		agent.SessionID = cloneStringPointer(event.SessionID)
		agent.mu.Unlock()
		agent.resolveReady(nil)

	case AionrsEventTypeStreamStart:
		msgID := derefString(event.MsgID)
		agent.setActiveMsgID(event.MsgID)
		agent.emitStreamEvent(StreamEvent{
			Type:  "start",
			Data:  "",
			MsgID: msgID,
		})

	case AionrsEventTypeTextDelta:
		agent.emitStreamEvent(StreamEvent{
			Type:  "content",
			Data:  event.Text,
			MsgID: derefString(event.MsgID),
		})

	case AionrsEventTypeThinking:
		agent.emitStreamEvent(StreamEvent{
			Type:  "thought",
			Data:  event.Text,
			MsgID: derefString(event.MsgID),
		})

	case AionrsEventTypeToolRequest:
		toolName := ""
		toolDescription := ""
		if event.Tool != nil {
			toolName = event.Tool.Name
			toolDescription = event.Tool.Description
		}

		agent.emitStreamEvent(StreamEvent{
			Type: "tool_group",
			Data: []any{
				map[string]any{
					"callId":                 event.CallID,
					"name":                   toolName,
					"description":            toolDescription,
					"status":                 "Confirming",
					"renderOutputAsMarkdown": false,
					"confirmationDetails":    agent.mapConfirmationDetails(event),
				},
			},
			MsgID: derefString(event.MsgID),
		})

	case AionrsEventTypeToolRunning:
		agent.emitStreamEvent(StreamEvent{
			Type: "tool_group",
			Data: []any{
				map[string]any{
					"callId":                 event.CallID,
					"name":                   event.ToolName,
					"description":            "",
					"status":                 "Executing",
					"renderOutputAsMarkdown": false,
				},
			},
			MsgID: derefString(event.MsgID),
		})

	case AionrsEventTypeToolResult:
		resultDisplay := any(event.Output)
		if event.OutputType == ToolResultOutputTypeDiff {
			fileName := ""
			if event.Metadata != nil {
				if metadataPath, ok := event.Metadata["file_path"].(string); ok {
					fileName = metadataPath
				}
			}
			resultDisplay = map[string]any{
				"fileDiff": event.Output,
				"fileName": fileName,
			}
		}

		status := "Error"
		if event.Status == ToolResultStatusSuccess {
			status = "Success"
		}

		agent.emitStreamEvent(StreamEvent{
			Type: "tool_group",
			Data: []any{
				map[string]any{
					"callId":                 event.CallID,
					"name":                   event.ToolName,
					"description":            "",
					"status":                 status,
					"resultDisplay":          resultDisplay,
					"renderOutputAsMarkdown": event.OutputType == ToolResultOutputTypeText,
				},
			},
			MsgID: derefString(event.MsgID),
		})

	case AionrsEventTypeToolCancelled:
		agent.emitStreamEvent(StreamEvent{
			Type: "tool_group",
			Data: []any{
				map[string]any{
					"callId":                 event.CallID,
					"name":                   "",
					"description":            event.Reason,
					"status":                 "Canceled",
					"renderOutputAsMarkdown": false,
				},
			},
			MsgID: derefString(event.MsgID),
		})

	case AionrsEventTypeStreamEnd:
		var usage any = ""
		if event.Usage != nil {
			usage = event.Usage
		}
		agent.emitStreamEvent(StreamEvent{
			Type:  "finish",
			Data:  usage,
			MsgID: derefString(event.MsgID),
		})
		agent.setActiveMsgID(nil)

	case AionrsEventTypeError:
		msgID := derefString(event.MsgID)
		if msgID == "" {
			msgID = agent.currentActiveMsgID()
		}

		message := ""
		if event.Error != nil {
			message = event.Error.Message
		}

		agent.emitStreamEvent(StreamEvent{
			Type:  "error",
			Data:  message,
			MsgID: msgID,
		})

	case AionrsEventTypeInfo:
		agent.emitStreamEvent(StreamEvent{
			Type:  "info",
			Data:  event.Message,
			MsgID: derefString(event.MsgID),
		})
	}
}

func (agent *AionrsAgent) mapConfirmationDetails(event AionrsEvent) any {
	tool := event.Tool
	if tool == nil {
		return map[string]any{
			"type":   "info",
			"title":  "",
			"prompt": "{}",
		}
	}

	command, _ := tool.Args["command"].(string)

	switch tool.Category {
	case ToolCategoryEdit:
		filePath, _ := tool.Args["file_path"].(string)
		return map[string]any{
			"type":     "edit",
			"title":    tool.Description,
			"fileName": filePath,
			"fileDiff": "",
		}
	case ToolCategoryExec:
		rootCommand := tool.Name
		if command != "" {
			parts := strings.Split(command, " ")
			if len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
				rootCommand = strings.TrimSpace(parts[0])
			}
		}
		commandText := command
		if commandText == "" {
			commandText = mustJSON(tool.Args, false)
		}
		return map[string]any{
			"type":        "exec",
			"title":       tool.Description,
			"rootCommand": rootCommand,
			"command":     commandText,
		}
	case ToolCategoryMCP:
		return map[string]any{
			"type":            "mcp",
			"title":           tool.Description,
			"toolName":        tool.Name,
			"toolDisplayName": tool.Name,
			"serverName":      "",
		}
	case ToolCategoryInfo:
		fallthrough
	default:
		return map[string]any{
			"type":   "info",
			"title":  tool.Description,
			"prompt": mustJSON(tool.Args, true),
		}
	}
}

func (agent *AionrsAgent) SendCommand(cmd AionrsCommand) error {
	agent.mu.Lock()
	stdin := agent.stdin
	agent.mu.Unlock()

	if stdin == nil {
		return nil
	}

	payload, err := json.Marshal(cmd)
	if err != nil {
		return err
	}

	_, err = stdin.Write(append(payload, '\n'))
	return err
}

func (agent *AionrsAgent) Send(input string, msgID string, files []string) error {
	if err := agent.waitReady(0); err != nil {
		return err
	}

	return agent.SendCommand(AionrsCommand{
		Type:  AionrsCommandTypeMessage,
		MsgID: msgID,
		Input: input,
		Files: files,
	})
}

func (agent *AionrsAgent) InjectConversationHistory(text string) error {
	return agent.SendCommand(AionrsCommand{
		Type: AionrsCommandTypeInitHistory,
		Text: text,
	})
}

func (agent *AionrsAgent) Stop() {
	_ = agent.SendCommand(AionrsCommand{Type: AionrsCommandTypeStop})
}

func (agent *AionrsAgent) ApproveTool(callID string, scope ToolApprovalScope) {
	if scope == "" {
		scope = ToolApprovalScopeOnce
	}
	_ = agent.SendCommand(AionrsCommand{
		Type:   AionrsCommandTypeToolApprove,
		CallID: callID,
		Scope:  scope,
	})
}

func (agent *AionrsAgent) DenyTool(callID string, reason string) {
	_ = agent.SendCommand(AionrsCommand{
		Type:   AionrsCommandTypeToolDeny,
		CallID: callID,
		Reason: reason,
	})
}

func (agent *AionrsAgent) Kill() {
	agent.restoreProjectConfig()

	agent.mu.Lock()
	child := agent.childProcess
	agent.mu.Unlock()

	if child != nil && child.Process != nil {
		_ = child.Process.Signal(os.Interrupt)
	}

	agent.clearChildProcess()
}

func (agent *AionrsAgent) writeProjectConfig(content string) error {
	configPath := filepath.Join(agent.options.Workspace, AIONRS_PROJECT_CONFIG)

	var existing *string
	if data, err := os.ReadFile(configPath); err == nil {
		text := string(data)
		existing = &text
	}

	agent.configBackup = &aionrsProjectConfigBackup{
		Path:    configPath,
		Content: cloneStringPointer(existing),
	}

	if existing != nil {
		missingLines := []string{}
		for _, line := range strings.Split(content, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			if !strings.Contains(*existing, trimmed) {
				missingLines = append(missingLines, line)
			}
		}

		if len(missingLines) > 0 {
			updated := *existing + "\n" + strings.Join(missingLines, "\n") + "\n"
			return os.WriteFile(configPath, []byte(updated), 0644)
		}

		return nil
	}

	return os.WriteFile(configPath, []byte(content), 0644)
}

func (agent *AionrsAgent) restoreProjectConfig() {
	if agent.configBackup == nil {
		return
	}

	backup := agent.configBackup
	agent.configBackup = nil

	defer func() {
		if recovered := recover(); recovered != nil {
			// Best-effort cleanup; file may already be removed.
		}
	}()

	if backup.Content == nil {
		_ = os.Remove(backup.Path)
		return
	}

	_ = os.WriteFile(backup.Path, []byte(*backup.Content), 0644)
}

func (agent *AionrsAgent) resetReadyState() {
	agent.mu.Lock()
	agent.ready = false
	agent.readyDone = false
	agent.readyErr = nil
	agent.readyCh = make(chan struct{})
	agent.mu.Unlock()
}

func (agent *AionrsAgent) resolveReady(err error) {
	agent.mu.Lock()
	if agent.readyDone {
		agent.mu.Unlock()
		return
	}

	agent.ready = err == nil
	agent.readyDone = true
	agent.readyErr = err
	readyCh := agent.readyCh
	agent.mu.Unlock()

	close(readyCh)
}

func (agent *AionrsAgent) waitReady(timeout time.Duration) error {
	agent.mu.Lock()
	readyCh := agent.readyCh
	agent.mu.Unlock()

	if timeout <= 0 {
		<-readyCh
	} else {
		timer := time.NewTimer(timeout)
		defer timer.Stop()

		select {
		case <-readyCh:
		case <-timer.C:
			return fmt.Errorf("aionrs ready timeout (30s)")
		}
	}

	agent.mu.Lock()
	defer agent.mu.Unlock()
	return agent.readyErr
}

func (agent *AionrsAgent) emitStreamEvent(event StreamEvent) {
	if agent.onStreamEvent != nil {
		agent.onStreamEvent(event)
	}
}

func (agent *AionrsAgent) setActiveMsgID(msgID *string) {
	agent.mu.Lock()
	agent.activeMsgID = cloneStringPointer(msgID)
	agent.mu.Unlock()
}

func (agent *AionrsAgent) currentActiveMsgID() string {
	agent.mu.Lock()
	defer agent.mu.Unlock()

	return derefString(agent.activeMsgID)
}

func (agent *AionrsAgent) clearChildProcess() {
	agent.mu.Lock()
	agent.childProcess = nil
	agent.stdin = nil
	agent.mu.Unlock()
}

func (agent *AionrsAgent) readStdout(stdout io.ReadCloser) {
	if stdout == nil {
		return
	}

	scanner := bufio.NewScanner(stdout)
	buffer := make([]byte, 0, 64*1024)
	scanner.Buffer(buffer, 1024*1024)

	for scanner.Scan() {
		line := scanner.Text()

		var event AionrsEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			log.Printf("[AionrsAgent] Failed to parse event: %s", line)
			continue
		}

		agent.handleEvent(event)
	}

	if err := scanner.Err(); err != nil {
		log.Printf("[AionrsAgent] Failed reading stdout: %v", err)
	}
}

func (agent *AionrsAgent) readStderr(stderr io.ReadCloser) {
	if stderr == nil {
		return
	}

	scanner := bufio.NewScanner(stderr)
	buffer := make([]byte, 0, 64*1024)
	scanner.Buffer(buffer, 1024*1024)

	for scanner.Scan() {
		log.Printf("[aionrs] %s", scanner.Text())
	}
}

func (agent *AionrsAgent) waitForExit(command *exec.Cmd) {
	err := command.Wait()
	agent.restoreProjectConfig()

	exitCode := 0
	if command.ProcessState != nil {
		exitCode = command.ProcessState.ExitCode()
	} else if err != nil {
		exitCode = -1
	}

	agent.mu.Lock()
	ready := agent.ready
	agent.mu.Unlock()

	if !ready {
		agent.resolveReady(fmt.Errorf("aionrs exited with code %d during init", exitCode))
	}

	agent.clearChildProcess()
}

func mergeEnvironment(base []string, overrides map[string]string) []string {
	envMap := map[string]string{}
	order := []string{}

	for _, entry := range base {
		parts := strings.SplitN(entry, "=", 2)
		key := parts[0]
		value := ""
		if len(parts) == 2 {
			value = parts[1]
		}
		if _, exists := envMap[key]; !exists {
			order = append(order, key)
		}
		envMap[key] = value
	}

	for key, value := range overrides {
		if _, exists := envMap[key]; !exists {
			order = append(order, key)
		}
		envMap[key] = value
	}

	merged := make([]string, 0, len(order))
	for _, key := range order {
		merged = append(merged, key+"="+envMap[key])
	}

	return merged
}

func cloneStringPointer(value *string) *string {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func mustJSON(value any, pretty bool) string {
	var (
		data []byte
		err  error
	)

	if pretty {
		data, err = json.MarshalIndent(value, "", "  ")
	} else {
		data, err = json.Marshal(value)
	}
	if err != nil {
		return "{}"
	}

	return string(data)
}
