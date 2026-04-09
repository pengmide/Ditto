/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 *
 * Two-step connection test for custom ACP agents:
 * 1. Verify CLI command exists (which/where)
 * 2. Spawn CLI and send ACP initialize request
 */

package bridge

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// TODO(refactor-go): Replace the package-level connection factory below with a
// direct construction of process/agent/acp/AcpConnection once that package can
// be imported safely in single-file validation mode.

type customAgentConnectionRuntime interface {
	Connect(backend string, command string, workingDir string, acpArgs []string, env map[string]string) error
	Disconnect() error
}

// TODO(refactor-go): Wire this to acp.NewAcpConnection or equivalent.
var testCustomAgentConnectionFactory func() customAgentConnectionRuntime

type TestResultData struct {
	Step  string  `json:"step"`
	Error *string `json:"error,omitempty"`
}

type TestResult struct {
	Success bool            `json:"success"`
	Msg     *string         `json:"msg,omitempty"`
	Data    *TestResultData `json:"data,omitempty"`
}

type TestCustomAgentConnectionParams struct {
	Command string            `json:"command"`
	AcpArgs []string          `json:"acpArgs,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// TestCustomAgentConnection mirrors testCustomAgentConnection().
func TestCustomAgentConnection(params TestCustomAgentConnectionParams) TestResult {
	command := params.Command
	acpArgs := params.AcpArgs
	env := params.Env

	// Step 1: Check if CLI command exists.
	whichCmd := "which"
	if runtime.GOOS == "windows" {
		whichCmd = "where"
	}

	baseCommand := ""
	commandParts := strings.Split(command, " ")
	if len(commandParts) > 0 {
		baseCommand = commandParts[0]
	}

	checkCmd := exec.Command(whichCmd, baseCommand)
	checkCmd.Stdin = nil
	checkCmd.Stdout = nil
	checkCmd.Stderr = nil

	timer := time.AfterFunc(5*time.Second, func() {
		if checkCmd.Process != nil {
			_ = checkCmd.Process.Kill()
		}
	})
	err := checkCmd.Run()
	timer.Stop()
	if err != nil {
		msg := fmt.Sprintf(`Command "%s" not found. Make sure it is installed and in your PATH.`, baseCommand)
		errorText := fmt.Sprintf("Command not found: %s", baseCommand)
		return TestResult{
			Success: false,
			Msg:     stringPtr(msg),
			Data: &TestResultData{
				Step:  "cli_check",
				Error: stringPtr(errorText),
			},
		}
	}

	// Step 2: Spawn CLI and send ACP initialize.
	if testCustomAgentConnectionFactory == nil {
		todoErr := testCustomAgentConnectionTodo(
			"wire process/agent/acp/AcpConnection into testCustomAgentConnectionFactory",
		)
		errorMsg := todoErr.Error()
		return TestResult{
			Success: false,
			Msg:     stringPtr("ACP initialize failed: " + errorMsg),
			Data: &TestResultData{
				Step:  "acp_initialize",
				Error: &errorMsg,
			},
		}
	}

	connection := testCustomAgentConnectionFactory()
	tempDir := os.TempDir()

	if err := connection.Connect("custom", command, tempDir, acpArgs, env); err != nil {
		_ = connection.Disconnect()

		errorMsg := err.Error()
		return TestResult{
			Success: false,
			Msg:     stringPtr("ACP initialize failed: " + errorMsg),
			Data: &TestResultData{
				Step:  "acp_initialize",
				Error: &errorMsg,
			},
		}
	}

	if err := connection.Disconnect(); err != nil {
		errorMsg := err.Error()
		return TestResult{
			Success: false,
			Msg:     stringPtr("ACP initialize failed: " + errorMsg),
			Data: &TestResultData{
				Step:  "acp_initialize",
				Error: &errorMsg,
			},
		}
	}

	successMsg := "Connection successful"
	return TestResult{
		Success: true,
		Msg:     &successMsg,
		Data: &TestResultData{
			Step: "acp_initialize",
		},
	}
}

func stringPtr(value string) *string {
	return &value
}

func testCustomAgentConnectionTodo(message string) error {
	return fmt.Errorf("TODO(refactor-go): %s", message)
}
