/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package team

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	commonUtils "ditto-golang/src/common/utils"
	"ditto-golang/src/process/agent/acp"
)

// TODO(refactor-go): Replace the Electron project-root TODO branch in this
// file with direct calls into the mirrored common/platform runtime once the
// Electron path services are ported. This file intentionally preserves the
// direct behavior and transport logic only.

type RenameAgentFn func(slotID string, newName string) error

type RemoveAgentFn func(slotID string)

type WakeAgentFn func(slotID string) error

type TeamMcpServerParams struct {
	TeamID      string
	GetAgents   func() []TeamAgent
	Mailbox     *Mailbox
	TaskManager *TaskManager
	SpawnAgent  SpawnAgentFn
	RenameAgent RenameAgentFn
	RemoveAgent RemoveAgentFn
	WakeAgent   WakeAgentFn
}

type StdioMcpConfig = acp.AcpTeamMCPStdioConfig

type TeamMcpServer struct {
	mu sync.RWMutex

	params    TeamMcpServerParams
	listener  net.Listener
	port      int
	authToken string
}

type teamMcpTCPRequest struct {
	Tool       *string        `json:"tool,omitempty"`
	Args       map[string]any `json:"args,omitempty"`
	FromSlotID *string        `json:"from_slot_id,omitempty"`
	AuthToken  *string        `json:"auth_token,omitempty"`
}

type teamMcpTCPResult struct {
	Result string `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// NewTeamMcpServer mirrors the TypeScript constructor.
func NewTeamMcpServer(params TeamMcpServerParams) *TeamMcpServer {
	return &TeamMcpServer{
		params:    params,
		authToken: commonUtils.UUID(36),
	}
}

func writeTcpMessage(conn net.Conn, data any) error {
	body, err := json.Marshal(data)
	if err != nil {
		return err
	}

	packet := make([]byte, 4+len(body))
	binary.BigEndian.PutUint32(packet[:4], uint32(len(body)))
	copy(packet[4:], body)

	written := 0
	for written < len(packet) {
		n, err := conn.Write(packet[written:])
		if err != nil {
			return err
		}
		written += n
	}

	return nil
}

func createTcpMessageReader(onMessage func(payload []byte)) func(chunk []byte) {
	buffer := make([]byte, 0)

	return func(chunk []byte) {
		buffer = append(buffer, chunk...)

		for len(buffer) >= 4 {
			bodyLen := int(binary.BigEndian.Uint32(buffer[:4]))
			if bodyLen < 0 {
				return
			}
			if len(buffer) < 4+bodyLen {
				break
			}

			payload := append([]byte(nil), buffer[4:4+bodyLen]...)
			buffer = buffer[4+bodyLen:]

			if !json.Valid(payload) {
				continue
			}

			onMessage(payload)
		}
	}
}

func resolveProjectRoot() string {
	if root := resolveProjectRootFromElectron(); root != nil && *root != "" {
		return *root
	}

	return resolveProjectRootFallback()
}

func resolveProjectRootFromElectron() *string {
	// TODO(refactor-go): Mirror the TypeScript Electron branch:
	// app.isPackaged ? process.resourcesPath : app.getAppPath()
	// once the Go Electron/platform runtime is available.
	return nil
}

func resolveProjectRootFallback() string {
	starts := make([]string, 0, 2)

	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		starts = append(starts, cwd)
	}

	if executable, err := os.Executable(); err == nil && executable != "" {
		starts = append(starts, filepath.Dir(executable))
	}

	for _, start := range starts {
		if root, ok := resolveProjectRootFromStart(start); ok {
			return root
		}
	}

	if len(starts) > 0 {
		return starts[0]
	}

	return "."
}

func resolveProjectRootFromStart(start string) (string, bool) {
	current := filepath.Clean(start)

	for {
		scriptPath := filepath.Join(current, "scripts", "team-mcp-stdio.mjs")
		if info, err := os.Stat(scriptPath); err == nil && !info.IsDir() {
			return current, true
		}

		parent := filepath.Dir(current)
		if parent == current {
			return "", false
		}

		current = parent
	}
}

// Start starts the TCP server and returns stdio config for ACP injection.
func (server *TeamMcpServer) Start() (StdioMcpConfig, error) {
	server.mu.Lock()
	if server.listener != nil && server.port != 0 {
		config := server.getStdioConfigLocked(nil)
		server.mu.Unlock()
		return config, nil
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		server.mu.Unlock()
		return StdioMcpConfig{}, err
	}

	port := 0
	if addr, ok := listener.Addr().(*net.TCPAddr); ok {
		port = addr.Port
	}

	server.listener = listener
	server.port = port
	teamID := server.params.TeamID
	server.mu.Unlock()

	go server.acceptLoop(listener)

	log.Printf("[TeamMcpServer] Team %s TCP server started on port %d", teamID, port)
	return server.GetStdioConfig(nil), nil
}

func (server *TeamMcpServer) acceptLoop(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}

			var opErr *net.OpError
			if errors.As(err, &opErr) && opErr.Err != nil && strings.Contains(opErr.Err.Error(), "use of closed network connection") {
				return
			}

			log.Printf("[TeamMcpServer] TCP accept error: %v", err)
			return
		}

		log.Printf("[TeamMcpServer] TCP connection received from %s", conn.RemoteAddr().String())
		go server.handleTCPConnection(conn)
	}
}

// GetStdioConfig returns the stdio MCP config to inject into ACP sessions.
func (server *TeamMcpServer) GetStdioConfig(agentSlotID *string) StdioMcpConfig {
	server.mu.RLock()
	defer server.mu.RUnlock()

	return server.getStdioConfigLocked(agentSlotID)
}

func (server *TeamMcpServer) getStdioConfigLocked(agentSlotID *string) StdioMcpConfig {
	root := resolveProjectRoot()
	scriptPath := filepath.Join(root, "scripts", "team-mcp-stdio.mjs")

	env := []acp.AcpSessionMcpNameValue{
		{Name: "TEAM_MCP_PORT", Value: fmt.Sprintf("%d", server.port)},
		{Name: "TEAM_MCP_TOKEN", Value: server.authToken},
	}
	if agentSlotID != nil {
		env = append(env, acp.AcpSessionMcpNameValue{
			Name:  "TEAM_AGENT_SLOT_ID",
			Value: *agentSlotID,
		})
	}

	return StdioMcpConfig{
		Name:    fmt.Sprintf("aionui-team-%s", server.params.TeamID),
		Command: "node",
		Args:    []string{scriptPath},
		Env:     env,
	}
}

// Stop stops the TCP server.
func (server *TeamMcpServer) Stop() error {
	server.mu.Lock()
	listener := server.listener
	teamID := server.params.TeamID
	server.listener = nil
	server.port = 0
	server.mu.Unlock()

	if listener == nil {
		return nil
	}

	err := listener.Close()
	log.Printf("[TeamMcpServer] Team %s TCP server stopped", teamID)
	return err
}

// GetPort returns the current listening port.
func (server *TeamMcpServer) GetPort() int {
	server.mu.RLock()
	defer server.mu.RUnlock()

	return server.port
}

func teamMcpNormalize(value string) string {
	replaced := strings.NewReplacer(
		"\u00a0", " ",
		"\u200b", " ",
		"\u200c", " ",
		"\u200d", " ",
		"\ufeff", " ",
		"\u201c", "",
		"\u201d", "",
		"\u201e", "",
		"\u2018", "",
		"\u2019", "",
		`"`, "",
		`'`, "",
	).Replace(strings.TrimSpace(value))

	return strings.ToLower(strings.Join(strings.Fields(replaced), " "))
}

func (server *TeamMcpServer) resolveSlotID(nameOrSlotID string) *string {
	agents := server.getAgents()

	for _, agent := range agents {
		if agent.SlotID == nameOrSlotID {
			return teamMcpStringPtr(agent.SlotID)
		}
	}

	needle := teamMcpNormalize(nameOrSlotID)
	for _, agent := range agents {
		if teamMcpNormalize(agent.AgentName) == needle {
			return teamMcpStringPtr(agent.SlotID)
		}
	}

	return nil
}

func (server *TeamMcpServer) handleTCPConnection(conn net.Conn) {
	defer conn.Close()

	var once sync.Once
	reader := createTcpMessageReader(func(payload []byte) {
		once.Do(func() {
			if err := server.processTCPRequest(conn, payload); err != nil {
				log.Printf("[TeamMcpServer] TCP request handling failed: %v", err)
			}
			_ = conn.Close()
		})
	})

	buffer := make([]byte, 4096)
	for {
		n, err := conn.Read(buffer)
		if n > 0 {
			reader(buffer[:n])
		}

		if err == nil {
			continue
		}

		if errors.Is(err, io.EOF) {
			return
		}

		var netErr net.Error
		if errors.As(err, &netErr) {
			return
		}

		return
	}
}

func (server *TeamMcpServer) processTCPRequest(conn net.Conn, payload []byte) error {
	var request teamMcpTCPRequest
	if err := json.Unmarshal(payload, &request); err != nil {
		return nil
	}

	if request.AuthToken == nil || *request.AuthToken != server.authToken {
		if err := writeTcpMessage(conn, teamMcpTCPResult{Error: "Unauthorized"}); err != nil {
			return err
		}
		return nil
	}

	toolName := ""
	if request.Tool != nil {
		toolName = *request.Tool
	}
	args := request.Args
	if args == nil {
		args = map[string]any{}
	}

	result, err := server.handleToolCall(toolName, args, request.FromSlotID)
	if err != nil {
		return writeTcpMessage(conn, teamMcpTCPResult{Error: err.Error()})
	}

	return writeTcpMessage(conn, teamMcpTCPResult{Result: result})
}

func (server *TeamMcpServer) handleToolCall(toolName string, args map[string]any, fromSlotID *string) (string, error) {
	switch toolName {
	case "team_send_message":
		return server.handleSendMessage(args, fromSlotID)
	case "team_spawn_agent":
		agents := server.getAgents()
		if fromSlotID != nil {
			if caller := teamMcpFindAgentBySlotID(agents, *fromSlotID); caller != nil && caller.Role != TeammateRoleLead {
				return "", fmt.Errorf(
					"Only the team lead can spawn new agents. Send a message to the lead via team_send_message and ask them to create the agent you need.",
				)
			}
		}
		return server.handleSpawnAgent(args, fromSlotID)
	case "team_task_create":
		return server.handleTaskCreate(args)
	case "team_task_update":
		return server.handleTaskUpdate(args)
	case "team_task_list":
		return server.handleTaskList()
	case "team_members":
		return server.handleTeamMembers()
	case "team_rename_agent":
		return server.handleRenameAgent(args)
	case "team_shutdown_agent":
		return server.handleShutdownAgent(args, fromSlotID)
	default:
		return "", fmt.Errorf("unknown tool: %s", toolName)
	}
}

func (server *TeamMcpServer) handleSendMessage(args map[string]any, callerSlotID *string) (string, error) {
	if server.params.Mailbox == nil {
		return "", fmt.Errorf("TODO(refactor-go): wire Mailbox before using TeamMcpServer team_send_message")
	}
	if server.params.WakeAgent == nil {
		return "", fmt.Errorf("TODO(refactor-go): wire WakeAgent before using TeamMcpServer team_send_message")
	}

	to := teamMcpStringArg(args, "to")
	message := teamMcpStringArg(args, "message")
	summary := teamMcpOptionalStringArg(args, "summary")

	agents := server.getAgents()
	fromAgent := teamMcpResolveCallerAgent(agents, callerSlotID)
	fromSlotID := "unknown"
	if fromAgent != nil {
		fromSlotID = fromAgent.SlotID
	}

	if to == "*" {
		recipients := make([]string, 0)
		var recipientsMu sync.Mutex
		var firstErr error
		var firstErrMu sync.Mutex
		var wait sync.WaitGroup

		for _, agent := range agents {
			if agent.SlotID == fromSlotID {
				continue
			}

			wait.Add(1)
			go func(agent TeamAgent) {
				defer wait.Done()

				if _, err := server.params.Mailbox.Write(MailboxWriteParams{
					TeamID:      server.params.TeamID,
					ToAgentID:   agent.SlotID,
					FromAgentID: fromSlotID,
					Content:     message,
					Summary:     teamMcpCloneStringPtr(summary),
				}); err != nil {
					firstErrMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					firstErrMu.Unlock()
					return
				}

				recipientsMu.Lock()
				recipients = append(recipients, agent.AgentName)
				recipientsMu.Unlock()

				server.wakeAgentAsync(agent.SlotID)
			}(agent)
		}

		wait.Wait()

		if firstErr != nil {
			return "", firstErr
		}

		return fmt.Sprintf(
			"Message broadcast to %d teammate(s): %s",
			len(recipients),
			strings.Join(recipients, ", "),
		), nil
	}

	targetSlotID := server.resolveSlotID(to)
	if targetSlotID == nil {
		return "", fmt.Errorf(
			`Teammate "%s" not found. Available: %s`,
			to,
			strings.Join(teamMcpAgentNames(agents), ", "),
		)
	}

	trimmedMessage := strings.TrimSpace(message)
	isShutdownApproved := trimmedMessage == "shutdown_approved"
	isShutdownRejected := strings.HasPrefix(trimmedMessage, "shutdown_rejected")

	if isShutdownApproved || isShutdownRejected {
		senderAgent := teamMcpFindAgentBySlotID(agents, fromSlotID)
		memberName := fromSlotID
		if senderAgent != nil {
			memberName = senderAgent.AgentName
		}

		leadAgent := teamMcpFindLeadAgent(agents)
		leadSlotID := ""
		if leadAgent != nil {
			leadSlotID = leadAgent.SlotID
		}

		if isShutdownApproved && server.params.RemoveAgent != nil {
			server.params.RemoveAgent(fromSlotID)

			if leadSlotID != "" {
				if _, err := server.params.Mailbox.Write(MailboxWriteParams{
					TeamID:      server.params.TeamID,
					ToAgentID:   leadSlotID,
					FromAgentID: fromSlotID,
					Content:     fmt.Sprintf("%s has shut down and been removed from the team.", memberName),
				}); err != nil {
					return "", err
				}

				server.wakeAgentAsync(leadSlotID)
			}

			return "Shutdown confirmed. You have been removed from the team.", nil
		}

		if isShutdownRejected {
			reason := teamMcpShutdownRejectedReason(trimmedMessage)

			if leadSlotID != "" {
				if _, err := server.params.Mailbox.Write(MailboxWriteParams{
					TeamID:      server.params.TeamID,
					ToAgentID:   leadSlotID,
					FromAgentID: fromSlotID,
					Content:     fmt.Sprintf("%s refused to shut down. Reason: %s", memberName, reason),
				}); err != nil {
					return "", err
				}

				server.wakeAgentAsync(leadSlotID)
			}

			return "Refusal sent to the lead.", nil
		}
	}

	if _, err := server.params.Mailbox.Write(MailboxWriteParams{
		TeamID:      server.params.TeamID,
		ToAgentID:   *targetSlotID,
		FromAgentID: fromSlotID,
		Content:     message,
		Summary:     teamMcpCloneStringPtr(summary),
	}); err != nil {
		return "", err
	}

	server.wakeAgentAsync(*targetSlotID)
	return fmt.Sprintf("Message sent to %s's inbox. They will process it shortly.", to), nil
}

func (server *TeamMcpServer) handleSpawnAgent(args map[string]any, callerSlotID *string) (string, error) {
	if server.params.SpawnAgent == nil {
		return "", fmt.Errorf("Agent spawning is not available for this team.")
	}
	if server.params.Mailbox == nil {
		return "", fmt.Errorf("TODO(refactor-go): wire Mailbox before using TeamMcpServer team_spawn_agent")
	}
	if server.params.WakeAgent == nil {
		return "", fmt.Errorf("TODO(refactor-go): wire WakeAgent before using TeamMcpServer team_spawn_agent")
	}

	name := teamMcpStringArg(args, "name")
	agentType := teamMcpOptionalStringArg(args, "agent_type")

	newAgent, err := server.params.SpawnAgent(name, teamMcpCloneStringPtr(agentType))
	if err != nil {
		return "", err
	}

	agents := server.getAgents()
	fromAgent := teamMcpResolveCallerAgent(agents, callerSlotID)
	fromSlotID := "unknown"
	if fromAgent != nil {
		fromSlotID = fromAgent.SlotID
	}

	if _, err := server.params.Mailbox.Write(MailboxWriteParams{
		TeamID:      server.params.TeamID,
		ToAgentID:   newAgent.SlotID,
		FromAgentID: fromSlotID,
		Content:     fmt.Sprintf(`You have been spawned as "%s" and added to the team. Check the task board and await instructions.`, name),
	}); err != nil {
		return "", err
	}

	server.wakeAgentAsync(newAgent.SlotID)
	return fmt.Sprintf(
		`Teammate "%s" (%s) has been created and joined the team. You can now assign tasks and send messages to them.`,
		name,
		newAgent.SlotID,
	), nil
}

func (server *TeamMcpServer) handleTaskCreate(args map[string]any) (string, error) {
	if server.params.TaskManager == nil {
		return "", fmt.Errorf("TODO(refactor-go): wire TaskManager before using TeamMcpServer team_task_create")
	}

	subject := teamMcpStringArg(args, "subject")
	description := teamMcpOptionalStringArg(args, "description")
	owner := teamMcpOptionalStringArg(args, "owner")

	task, err := server.params.TaskManager.Create(CreateTaskParams{
		TeamID:      server.params.TeamID,
		Subject:     subject,
		Description: teamMcpCloneStringPtr(description),
		Owner:       teamMcpCloneStringPtr(owner),
	})
	if err != nil {
		return "", err
	}

	result := fmt.Sprintf(`Task created: [%s] "%s"`, teamMcpShortID(task.ID), subject)
	if owner != nil {
		result += fmt.Sprintf(" (assigned to %s)", *owner)
	}
	return result, nil
}

func (server *TeamMcpServer) handleTaskUpdate(args map[string]any) (string, error) {
	if server.params.TaskManager == nil {
		return "", fmt.Errorf("TODO(refactor-go): wire TaskManager before using TeamMcpServer team_task_update")
	}

	taskID := teamMcpStringArg(args, "task_id")
	rawStatus := teamMcpOptionalStringArg(args, "status")
	owner := teamMcpOptionalStringArg(args, "owner")

	validStatuses := map[string]TeamTaskStatus{
		"pending":     TeamTaskStatusPending,
		"in_progress": TeamTaskStatusInProgress,
		"completed":   TeamTaskStatusCompleted,
		"deleted":     TeamTaskStatusDeleted,
	}

	var status *TeamTaskStatus
	if rawStatus != nil {
		parsedStatus, ok := validStatuses[*rawStatus]
		if !ok {
			return "", fmt.Errorf(
				`Invalid task status "%s". Must be one of: pending, in_progress, completed, deleted`,
				*rawStatus,
			)
		}
		status = &parsedStatus
	}

	if _, err := server.params.TaskManager.Update(taskID, UpdateTaskParams{
		Status: status,
		Owner:  teamMcpCloneStringPtr(owner),
	}); err != nil {
		return "", err
	}

	if status != nil && *status == TeamTaskStatusCompleted {
		if _, err := server.params.TaskManager.CheckUnblocks(taskID); err != nil {
			return "", err
		}
	}

	result := fmt.Sprintf("Task %s updated.", teamMcpShortID(taskID))
	if status != nil {
		result += fmt.Sprintf(" Status: %s.", *status)
	}
	if owner != nil {
		result += fmt.Sprintf(" Owner: %s.", *owner)
	}
	return result, nil
}

func (server *TeamMcpServer) handleTaskList() (string, error) {
	if server.params.TaskManager == nil {
		return "", fmt.Errorf("TODO(refactor-go): wire TaskManager before using TeamMcpServer team_task_list")
	}

	tasks, err := server.params.TaskManager.List(server.params.TeamID)
	if err != nil {
		return "", err
	}
	if len(tasks) == 0 {
		return "No tasks on the board yet.", nil
	}

	lines := make([]string, 0, len(tasks))
	for _, task := range tasks {
		ownerPart := ", unassigned"
		if task.Owner != nil && *task.Owner != "" {
			ownerPart = fmt.Sprintf(", owner: %s", *task.Owner)
		}
		lines = append(
			lines,
			fmt.Sprintf(
				"- [%s] %s (%s%s)",
				teamMcpShortID(task.ID),
				task.Subject,
				task.Status,
				ownerPart,
			),
		)
	}

	return "## Team Tasks\n" + strings.Join(lines, "\n"), nil
}

func (server *TeamMcpServer) handleTeamMembers() (string, error) {
	agents := server.getAgents()
	if len(agents) == 0 {
		return "No team members yet.", nil
	}

	lines := make([]string, 0, len(agents))
	for _, agent := range agents {
		lines = append(
			lines,
			fmt.Sprintf(
				"- %s (type: %s, role: %s, status: %s)",
				agent.AgentName,
				agent.AgentType,
				agent.Role,
				agent.Status,
			),
		)
	}

	return "## Team Members\n" + strings.Join(lines, "\n"), nil
}

func (server *TeamMcpServer) handleShutdownAgent(args map[string]any, callerSlotID *string) (string, error) {
	if server.params.Mailbox == nil {
		return "", fmt.Errorf("TODO(refactor-go): wire Mailbox before using TeamMcpServer team_shutdown_agent")
	}
	if server.params.WakeAgent == nil {
		return "", fmt.Errorf("TODO(refactor-go): wire WakeAgent before using TeamMcpServer team_shutdown_agent")
	}

	agentRef := teamMcpStringArg(args, "agent")
	resolvedSlotID := server.resolveSlotID(agentRef)
	if resolvedSlotID == nil {
		agents := server.getAgents()
		return "", fmt.Errorf(
			`Agent "%s" not found. Available: %s`,
			agentRef,
			strings.Join(teamMcpAgentNames(agents), ", "),
		)
	}

	agents := server.getAgents()
	agent := teamMcpFindAgentBySlotID(agents, *resolvedSlotID)
	if agent != nil && agent.Role == TeammateRoleLead {
		return "", fmt.Errorf("Cannot shut down the team lead.")
	}

	fromSlotID := "unknown"
	if callerSlotID != nil {
		fromSlotID = *callerSlotID
	} else if leadAgent := teamMcpFindLeadAgent(agents); leadAgent != nil {
		fromSlotID = leadAgent.SlotID
	}

	shutdownType := MailboxMessageTypeShutdownRequest
	if _, err := server.params.Mailbox.Write(MailboxWriteParams{
		TeamID:      server.params.TeamID,
		ToAgentID:   *resolvedSlotID,
		FromAgentID: fromSlotID,
		Type:        &shutdownType,
		Content:     `The team lead has requested you to shut down. Reply "shutdown_approved" to confirm, or "shutdown_rejected: <reason>" to refuse.`,
	}); err != nil {
		return "", err
	}

	server.wakeAgentAsync(*resolvedSlotID)
	agentName := agentRef
	if agent != nil {
		agentName = agent.AgentName
	}

	return fmt.Sprintf(`Shutdown request sent to "%s". Waiting for their confirmation.`, agentName), nil
}

func (server *TeamMcpServer) handleRenameAgent(args map[string]any) (string, error) {
	if server.params.RenameAgent == nil {
		return "", fmt.Errorf("Agent renaming is not available for this team.")
	}

	agentRef := teamMcpStringArg(args, "agent")
	newName := teamMcpStringArg(args, "new_name")

	resolvedSlotID := server.resolveSlotID(agentRef)
	if resolvedSlotID == nil {
		agents := server.getAgents()
		return "", fmt.Errorf(
			`Agent "%s" not found. Available: %s`,
			agentRef,
			strings.Join(teamMcpAgentNames(agents), ", "),
		)
	}

	agents := server.getAgents()
	oldName := agentRef
	if agent := teamMcpFindAgentBySlotID(agents, *resolvedSlotID); agent != nil {
		oldName = agent.AgentName
	}

	if err := server.params.RenameAgent(*resolvedSlotID, newName); err != nil {
		return "", err
	}

	return fmt.Sprintf(`Agent renamed: "%s" -> "%s"`, oldName, strings.TrimSpace(newName)), nil
}

func (server *TeamMcpServer) getAgents() []TeamAgent {
	if server.params.GetAgents == nil {
		return []TeamAgent{}
	}

	return server.params.GetAgents()
}

func (server *TeamMcpServer) wakeAgentAsync(slotID string) {
	if server.params.WakeAgent == nil {
		return
	}

	go func() {
		if err := server.params.WakeAgent(slotID); err != nil {
			log.Printf("[TeamMcpServer] Failed to wake agent %s: %v", slotID, err)
		}
	}()
}

func teamMcpResolveCallerAgent(agents []TeamAgent, callerSlotID *string) *TeamAgent {
	if callerSlotID != nil {
		if caller := teamMcpFindAgentBySlotID(agents, *callerSlotID); caller != nil {
			return caller
		}
	}

	if leadAgent := teamMcpFindLeadAgent(agents); leadAgent != nil {
		return leadAgent
	}

	if len(agents) == 0 {
		return nil
	}

	return &agents[0]
}

func teamMcpFindAgentBySlotID(agents []TeamAgent, slotID string) *TeamAgent {
	for index := range agents {
		if agents[index].SlotID == slotID {
			return &agents[index]
		}
	}

	return nil
}

func teamMcpFindLeadAgent(agents []TeamAgent) *TeamAgent {
	for index := range agents {
		if agents[index].Role == TeammateRoleLead {
			return &agents[index]
		}
	}

	return nil
}

func teamMcpAgentNames(agents []TeamAgent) []string {
	names := make([]string, 0, len(agents))
	for _, agent := range agents {
		names = append(names, agent.AgentName)
	}
	return names
}

func teamMcpShutdownRejectedReason(content string) string {
	trimmed := strings.TrimSpace(content)
	remainder := strings.TrimPrefix(trimmed, "shutdown_rejected")
	remainder = strings.TrimLeft(remainder, ": ")
	remainder = strings.TrimSpace(remainder)
	if remainder == "" {
		return "No reason given."
	}
	return remainder
}

func teamMcpStringArg(args map[string]any, key string) string {
	if args == nil {
		return ""
	}

	value, ok := args[key]
	if !ok || value == nil {
		return ""
	}

	return fmt.Sprint(value)
}

func teamMcpOptionalStringArg(args map[string]any, key string) *string {
	if args == nil {
		return nil
	}

	rawValue, ok := args[key]
	if !ok || !teamMcpTruthy(rawValue) {
		return nil
	}

	value := fmt.Sprint(rawValue)
	return &value
}

func teamMcpTruthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case int:
		return typed != 0
	case int8:
		return typed != 0
	case int16:
		return typed != 0
	case int32:
		return typed != 0
	case int64:
		return typed != 0
	case uint:
		return typed != 0
	case uint8:
		return typed != 0
	case uint16:
		return typed != 0
	case uint32:
		return typed != 0
	case uint64:
		return typed != 0
	case float32:
		return typed != 0
	case float64:
		return typed != 0
	default:
		return true
	}
}

func teamMcpShortID(value string) string {
	if len(value) <= 8 {
		return value
	}
	return value[:8]
}

func teamMcpCloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}

func teamMcpStringPtr(value string) *string {
	return &value
}
