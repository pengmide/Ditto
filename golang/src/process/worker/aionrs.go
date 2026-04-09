/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package worker

import (
	"fmt"
	"sync"

	fork "ditto-golang/src/process/worker/fork"
)

type aionrsWorkerStartInput struct {
	Data any `json:"data"`
}

type aionrsWorkerInitHistoryInput struct {
	Text string `json:"text"`
}

type aionrsWorkerSendMessageInput struct {
	Input string   `json:"input"`
	MsgID string   `json:"msg_id"`
	Files []string `json:"files,omitempty"`
}

type aionrsWorkerToolApprovalScope string

const (
	aionrsWorkerToolApprovalScopeOnce   aionrsWorkerToolApprovalScope = "once"
	aionrsWorkerToolApprovalScopeAlways aionrsWorkerToolApprovalScope = "always"
)

// InitAionrsWorker mirrors src/process/worker/aionrs.ts.
func InitAionrsWorker() any {
	return forkTask(func(data any, pipe *fork.Pipe) any {
		return initAionrsWorkerHandleStart(normalizeAionrsWorkerStartInput(data), pipe)
	})
}

func initAionrsWorkerHandleStart(input aionrsWorkerStartInput, pipe *fork.Pipe) any {
	pipe.Log("aionrs.init", input.Data)

	// Track registered confirmation listeners to prevent duplicate pipe.Once registrations.
	// Same deduplication pattern as the TS gemini worker.
	registeredConfirmCallIDs := map[string]struct{}{}
	confirmCallbacks := map[string]func(key string){}
	var confirmMu sync.Mutex

	var agent any
	agent = initAionrsWorkerNewAgent(input.Data, func(event map[string]any) {
		if normalizeAionrsWorkerString(event["type"]) == "tool_group" {
			event["data"] = initAionrsWorkerTransformToolGroup(
				event["data"],
				agent,
				pipe,
				registeredConfirmCallIDs,
				confirmCallbacks,
				&confirmMu,
			)
		}

		pipe.Call("aionrs.message", event, nil)
	})

	pipe.On(string(MainToWorkerMessageTypeStopStream), func(_ any, deferred *fork.Deferred) {
		initAionrsWorkerAgentStop(agent)
		deferred.Resolve(nil)
	})

	pipe.On("init.history", func(data any, deferred *fork.Deferred) {
		event := normalizeAionrsWorkerInitHistoryInput(data)
		deferred.With(initAionrsWorkerAgentInjectConversationHistory(agent, event.Text))
	})

	pipe.On(string(MainToWorkerMessageTypeSendMessage), func(data any, deferred *fork.Deferred) {
		event := normalizeAionrsWorkerSendMessageInput(data)
		deferred.With(initAionrsWorkerAgentSend(agent, event.Input, event.MsgID, event.Files))
	})

	return initAionrsWorkerAgentStart(agent)
}

func initAionrsWorkerTransformToolGroup(
	data any,
	agent any,
	pipe *fork.Pipe,
	registeredConfirmCallIDs map[string]struct{},
	confirmCallbacks map[string]func(key string),
	confirmMu *sync.Mutex,
) []any {
	tools := normalizeAionrsWorkerToolSlice(data)
	if len(tools) == 0 {
		return []any{}
	}

	transformed := make([]any, 0, len(tools))
	for _, tool := range tools {
		confirmationDetails, hasConfirmationDetails := tool["confirmationDetails"]
		other := cloneAionrsWorkerMapExcept(tool, "confirmationDetails")

		callID := normalizeAionrsWorkerString(tool["callId"])
		status := normalizeAionrsWorkerString(tool["status"])

		if hasConfirmationDetails && confirmationDetails != nil && status == "Confirming" {
			onConfirm := func(confirmKey string) {
				if confirmKey == "cancel" {
					initAionrsWorkerAgentDenyTool(agent, callID, "User cancelled")
					return
				}

				scope := string(aionrsWorkerToolApprovalScopeOnce)
				if confirmKey == "proceed_always" {
					scope = string(aionrsWorkerToolApprovalScopeAlways)
				}

				initAionrsWorkerAgentApproveTool(agent, callID, scope)
			}

			confirmMu.Lock()
			confirmCallbacks[callID] = onConfirm
			_, exists := registeredConfirmCallIDs[callID]
			if !exists {
				registeredConfirmCallIDs[callID] = struct{}{}
			}
			confirmMu.Unlock()

			if !exists {
				currentCallID := callID
				pipe.Once(currentCallID, func(confirmKey any, deferred *fork.Deferred) {
					var latestOnConfirm func(key string)

					confirmMu.Lock()
					latestOnConfirm = confirmCallbacks[currentCallID]
					delete(registeredConfirmCallIDs, currentCallID)
					delete(confirmCallbacks, currentCallID)
					confirmMu.Unlock()

					if latestOnConfirm != nil {
						latestOnConfirm(normalizeAionrsWorkerString(confirmKey))
					}

					// Resolve the deferred so postMessagePromise in the main process
					// gets its callback and can clean up its once(callbackKey) listener.
					deferred.Resolve(nil)
				})
			}

			other["confirmationDetails"] = confirmationDetails
		}

		transformed = append(transformed, other)
	}

	return transformed
}

func normalizeAionrsWorkerStartInput(data any) aionrsWorkerStartInput {
	switch typed := data.(type) {
	case aionrsWorkerStartInput:
		return typed
	case *aionrsWorkerStartInput:
		if typed == nil {
			return aionrsWorkerStartInput{}
		}
		return *typed
	case map[string]any:
		return aionrsWorkerStartInput{
			Data: typed["data"],
		}
	default:
		return aionrsWorkerStartInput{}
	}
}

func normalizeAionrsWorkerInitHistoryInput(data any) aionrsWorkerInitHistoryInput {
	switch typed := data.(type) {
	case aionrsWorkerInitHistoryInput:
		return typed
	case *aionrsWorkerInitHistoryInput:
		if typed == nil {
			return aionrsWorkerInitHistoryInput{}
		}
		return *typed
	case map[string]any:
		return aionrsWorkerInitHistoryInput{
			Text: normalizeAionrsWorkerString(typed["text"]),
		}
	default:
		return aionrsWorkerInitHistoryInput{}
	}
}

func normalizeAionrsWorkerSendMessageInput(data any) aionrsWorkerSendMessageInput {
	switch typed := data.(type) {
	case aionrsWorkerSendMessageInput:
		return typed
	case *aionrsWorkerSendMessageInput:
		if typed == nil {
			return aionrsWorkerSendMessageInput{}
		}
		return *typed
	case map[string]any:
		return aionrsWorkerSendMessageInput{
			Input: normalizeAionrsWorkerString(typed["input"]),
			MsgID: normalizeAionrsWorkerString(typed["msg_id"]),
			Files: normalizeAionrsWorkerStringSlice(typed["files"]),
		}
	default:
		return aionrsWorkerSendMessageInput{}
	}
}

func normalizeAionrsWorkerToolSlice(data any) []map[string]any {
	switch typed := data.(type) {
	case []map[string]any:
		return typed
	case []any:
		tools := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			tool, ok := item.(map[string]any)
			if !ok {
				continue
			}
			tools = append(tools, tool)
		}
		return tools
	default:
		return nil
	}
}

func cloneAionrsWorkerMapExcept(source map[string]any, excludedKey string) map[string]any {
	if source == nil {
		return map[string]any{}
	}

	cloned := make(map[string]any, len(source))
	for key, value := range source {
		if key == excludedKey {
			continue
		}
		cloned[key] = value
	}

	return cloned
}

func normalizeAionrsWorkerString(value any) string {
	if typed, ok := value.(string); ok {
		return typed
	}

	return ""
}

func normalizeAionrsWorkerStringSlice(value any) []string {
	switch typed := value.(type) {
	case nil:
		return nil
	case []string:
		return append([]string(nil), typed...)
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			text, ok := item.(string)
			if !ok {
				continue
			}
			items = append(items, text)
		}
		return items
	default:
		return nil
	}
}

func initAionrsWorkerNewAgent(data any, onStreamEvent func(event map[string]any)) any {
	_, _ = data, onStreamEvent
	panic(initAionrsWorkerTodo(
		"wire process/agent/aionrs.NewAionrsAgent(...) from golang/src/process/agent/aionrs/index.go and spread the worker start payload onto AionrsAgentOptions with OnStreamEvent -> mutable map[string]any event payload",
	))
}

func initAionrsWorkerAgentStart(agent any) any {
	_ = agent
	panic(initAionrsWorkerTodo(
		"wire (*aionrs.AionrsAgent).Start() from golang/src/process/agent/aionrs/index.go",
	))
}

func initAionrsWorkerAgentStop(agent any) {
	_ = agent
	panic(initAionrsWorkerTodo(
		"wire (*aionrs.AionrsAgent).Stop() from golang/src/process/agent/aionrs/index.go",
	))
}

func initAionrsWorkerAgentInjectConversationHistory(agent any, text string) any {
	_, _ = agent, text
	panic(initAionrsWorkerTodo(
		"wire (*aionrs.AionrsAgent).InjectConversationHistory(text) from golang/src/process/agent/aionrs/index.go",
	))
}

func initAionrsWorkerAgentSend(agent any, input string, msgID string, files []string) any {
	_, _, _, _ = agent, input, msgID, files
	panic(initAionrsWorkerTodo(
		"wire (*aionrs.AionrsAgent).Send(input, msgID, files) from golang/src/process/agent/aionrs/index.go",
	))
}

func initAionrsWorkerAgentApproveTool(agent any, callID string, scope string) {
	_, _, _ = agent, callID, scope
	panic(initAionrsWorkerTodo(
		"wire (*aionrs.AionrsAgent).ApproveTool(callID, scope) from golang/src/process/agent/aionrs/index.go",
	))
}

func initAionrsWorkerAgentDenyTool(agent any, callID string, reason string) {
	_, _, _ = agent, callID, reason
	panic(initAionrsWorkerTodo(
		"wire (*aionrs.AionrsAgent).DenyTool(callID, reason) from golang/src/process/agent/aionrs/index.go",
	))
}

func initAionrsWorkerTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
