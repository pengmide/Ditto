/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package worker

import "fmt"

// register-node MUST be the first dependency edge in the TS source. It
// registers NodePlatformServices before any module-level code in the ACP agent
// dependency tree touches getPlatformServices(). The Go mirror keeps that
// requirement as the earliest package side effect here.

func init() {
	initAcpWorkerRegisterNodePlatform()
}

type acpWorkerStartInput struct {
	Data any `json:"data"`
}

type acpWorkerTaskHandler func(input acpWorkerStartInput, pipe any) any

// InitAcpWorker mirrors src/process/worker/acp.ts.
func InitAcpWorker() any {
	return initAcpWorkerForkTask(initAcpWorkerHandleStart)
}

func initAcpWorkerHandleStart(input acpWorkerStartInput, pipe any) any {
	agent := initAcpWorkerNewAgent(input.Data, func(data any) {
		initAcpWorkerPipeCall(pipe, "acp.message", data)
	})

	// The TS worker only listens to send.message. Do not add extra handlers here.
	initAcpWorkerPipeOn(pipe, "send.message", func(data any, deferred any) {
		initAcpWorkerDeferredWith(deferred, initAcpWorkerAgentSendMessage(agent, data))
	})

	return initAcpWorkerAgentStart(agent)
}

func initAcpWorkerRegisterNodePlatform() {
	// TODO(refactor-go): Wire the Go mirror of
	// src/common/platform/register-node here and keep it as the earliest worker
	// dependency edge before ACP agent construction/import usage.
}

func initAcpWorkerForkTask(handler acpWorkerTaskHandler) any {
	_ = handler
	panic(initAcpWorkerTodo(
		"wire process/worker/utils.forkTask(handler) from golang/src/process/worker/utils.go",
	))
}

func initAcpWorkerNewAgent(data any, onStreamEvent func(data any)) any {
	_, _ = data, onStreamEvent
	panic(initAcpWorkerTodo(
		"wire process/agent/acp.NewAcpAgent(...) from golang/src/process/agent/acp/index.go and spread the worker start payload onto AcpAgentConfig with OnStreamEvent -> pipe.call('acp.message', data)",
	))
}

func initAcpWorkerPipeCall(pipe any, name string, data any) {
	_, _, _ = pipe, name, data
	panic(initAcpWorkerTodo(
		"wire pipe.Call(name, data, nil) against the Go fork pipe runtime from golang/src/process/worker/fork/pipe.go",
	))
}

func initAcpWorkerPipeOn(pipe any, name string, handler func(data any, deferred any)) {
	_, _, _ = pipe, name, handler
	panic(initAcpWorkerTodo(
		"wire pipe.On(name, handler) against the Go fork pipe runtime from golang/src/process/worker/fork/pipe.go",
	))
}

func initAcpWorkerDeferredWith(deferred any, value any) {
	_, _ = deferred, value
	panic(initAcpWorkerTodo(
		"wire deferred.With(value) against the Go fork deferred runtime from golang/src/process/worker/fork/pipe.go",
	))
}

func initAcpWorkerAgentSendMessage(agent any, data any) any {
	_, _ = agent, data
	panic(initAcpWorkerTodo(
		"wire (*acp.AcpAgent).SendMessage(data) from golang/src/process/agent/acp/index.go",
	))
}

func initAcpWorkerAgentStart(agent any) any {
	_ = agent
	panic(initAcpWorkerTodo(
		"wire (*acp.AcpAgent).Start() from golang/src/process/agent/acp/index.go",
	))
}

func initAcpWorkerTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
