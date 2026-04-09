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

type geminiWorkerStartInput struct {
	Data any `json:"data"`
}

type geminiWorkerInitHistoryInput struct {
	Text string `json:"text"`
}

type geminiWorkerSendMessageInput struct {
	Input string   `json:"input"`
	MsgID string   `json:"msg_id"`
	Files []string `json:"files,omitempty"`
}

// InitGeminiWorker mirrors src/process/worker/gemini.ts.
func InitGeminiWorker() any {
	return forkTask(func(data any, pipe *fork.Pipe) any {
		return initGeminiWorkerHandleStart(normalizeGeminiWorkerStartInput(data), pipe)
	})
}

func initGeminiWorkerHandleStart(input geminiWorkerStartInput, pipe *fork.Pipe) any {
	pipe.Log("gemini.init", input.Data)

	presetRules := normalizeGeminiWorkerPresetRules(input.Data)
	fmt.Printf("[GeminiWorker] presetRules length: %d\n", geminiWorkerStringLength(presetRules))
	fmt.Printf("[GeminiWorker] presetRules preview: %s\n", geminiWorkerPreviewString(presetRules, 200))

	// Track registered confirmation listeners to prevent duplicate pipe.Once registrations.
	// onToolCallsUpdate fires for every state change across all tools, so tools still
	// awaiting approval re-emit confirmationDetails each time.
	registeredConfirmCallIDs := map[string]struct{}{}
	confirmCallbacks := map[string]any{}
	var confirmMu sync.Mutex

	var agent any
	agent = initGeminiWorkerNewAgent(input.Data, func(event map[string]any) {
		if normalizeGeminiWorkerString(event["type"]) == "tool_group" {
			event["data"] = initGeminiWorkerTransformToolGroup(
				event["data"],
				pipe,
				registeredConfirmCallIDs,
				confirmCallbacks,
				&confirmMu,
			)
		}

		pipe.Call("gemini.message", event, nil)
	})

	pipe.On(string(MainToWorkerMessageTypeStopStream), func(_ any, deferred *fork.Deferred) {
		initGeminiWorkerAgentStop(agent)
		deferred.Resolve(nil)
	})

	pipe.On("init.history", func(data any, deferred *fork.Deferred) {
		event := normalizeGeminiWorkerInitHistoryInput(data)
		deferred.With(initGeminiWorkerAgentInjectConversationHistory(agent, event.Text))
	})

	pipe.On(string(MainToWorkerMessageTypeSendMessage), func(data any, deferred *fork.Deferred) {
		event := normalizeGeminiWorkerSendMessageInput(data)
		deferred.With(initGeminiWorkerAgentSend(agent, event.Input, event.MsgID, event.Files))
	})

	return initGeminiWorkerAgentBootstrap(agent)
}

func initGeminiWorkerTransformToolGroup(
	data any,
	pipe *fork.Pipe,
	registeredConfirmCallIDs map[string]struct{},
	confirmCallbacks map[string]any,
	confirmMu *sync.Mutex,
) []any {
	tools := normalizeGeminiWorkerToolSlice(data)
	if len(tools) == 0 {
		return []any{}
	}

	transformed := make([]any, 0, len(tools))
	for _, tool := range tools {
		confirmationDetails, hasConfirmationDetails := tool["confirmationDetails"]
		other := cloneGeminiWorkerMapExcept(tool, "confirmationDetails")

		if hasConfirmationDetails && confirmationDetails != nil {
			details, onConfirm := initGeminiWorkerSplitConfirmationDetails(confirmationDetails)
			callID := normalizeGeminiWorkerString(tool["callId"])

			// Always keep the latest onConfirm reference.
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
					var latestOnConfirm any

					confirmMu.Lock()
					latestOnConfirm = confirmCallbacks[currentCallID]
					delete(registeredConfirmCallIDs, currentCallID)
					delete(confirmCallbacks, currentCallID)
					confirmMu.Unlock()

					if latestOnConfirm != nil {
						initGeminiWorkerInvokeOnConfirm(latestOnConfirm, normalizeGeminiWorkerString(confirmKey))
					}

					// Resolve the deferred so postMessagePromise in the main process
					// gets its callback and can clean up its once(callbackKey) listener.
					deferred.Resolve(nil)
				})
			}

			other["confirmationDetails"] = details
		}

		transformed = append(transformed, other)
	}

	return transformed
}

func normalizeGeminiWorkerStartInput(data any) geminiWorkerStartInput {
	switch typed := data.(type) {
	case geminiWorkerStartInput:
		return typed
	case *geminiWorkerStartInput:
		if typed == nil {
			return geminiWorkerStartInput{}
		}
		return *typed
	case map[string]any:
		return geminiWorkerStartInput{
			Data: typed["data"],
		}
	default:
		return geminiWorkerStartInput{}
	}
}

func normalizeGeminiWorkerInitHistoryInput(data any) geminiWorkerInitHistoryInput {
	switch typed := data.(type) {
	case geminiWorkerInitHistoryInput:
		return typed
	case *geminiWorkerInitHistoryInput:
		if typed == nil {
			return geminiWorkerInitHistoryInput{}
		}
		return *typed
	case map[string]any:
		return geminiWorkerInitHistoryInput{
			Text: normalizeGeminiWorkerString(typed["text"]),
		}
	default:
		return geminiWorkerInitHistoryInput{}
	}
}

func normalizeGeminiWorkerSendMessageInput(data any) geminiWorkerSendMessageInput {
	switch typed := data.(type) {
	case geminiWorkerSendMessageInput:
		return typed
	case *geminiWorkerSendMessageInput:
		if typed == nil {
			return geminiWorkerSendMessageInput{}
		}
		return *typed
	case map[string]any:
		return geminiWorkerSendMessageInput{
			Input: normalizeGeminiWorkerString(typed["input"]),
			MsgID: normalizeGeminiWorkerString(typed["msg_id"]),
			Files: normalizeGeminiWorkerStringSlice(typed["files"]),
		}
	default:
		return geminiWorkerSendMessageInput{}
	}
}

func normalizeGeminiWorkerToolSlice(data any) []map[string]any {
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

func cloneGeminiWorkerMapExcept(source map[string]any, excludedKey string) map[string]any {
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

func normalizeGeminiWorkerString(value any) string {
	if typed, ok := value.(string); ok {
		return typed
	}

	return ""
}

func normalizeGeminiWorkerStringSlice(value any) []string {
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

func normalizeGeminiWorkerPresetRules(data any) string {
	if typed, ok := data.(map[string]any); ok {
		return normalizeGeminiWorkerString(typed["presetRules"])
	}

	return ""
}

func geminiWorkerStringLength(value string) int {
	return len([]rune(value))
}

func geminiWorkerPreviewString(value string, maxLen int) string {
	if value == "" {
		return "empty"
	}

	runes := []rune(value)
	if maxLen <= 0 || len(runes) <= maxLen {
		return value
	}

	return string(runes[:maxLen])
}

func initGeminiWorkerSplitConfirmationDetails(confirmationDetails any) (any, any) {
	typed, ok := confirmationDetails.(map[string]any)
	if !ok {
		return confirmationDetails, nil
	}

	details := cloneGeminiWorkerMapExcept(typed, "onConfirm")
	return details, typed["onConfirm"]
}

func initGeminiWorkerNewAgent(data any, onStreamEvent func(event map[string]any)) any {
	_, _ = data, onStreamEvent
	panic(initGeminiWorkerTodo(
		"wire process/agent/gemini.NewGeminiAgent(...) from golang/src/process/agent/gemini/index.go and spread the worker start payload onto GeminiAgent2Options with OnStreamEvent -> mutable map[string]any event payload",
	))
}

func initGeminiWorkerAgentBootstrap(agent any) any {
	_ = agent
	panic(initGeminiWorkerTodo(
		"wire (*gemini.GeminiAgent).Bootstrap promise/result from golang/src/process/agent/gemini/index.go",
	))
}

func initGeminiWorkerAgentStop(agent any) {
	_ = agent
	panic(initGeminiWorkerTodo(
		"wire (*gemini.GeminiAgent).Stop() from golang/src/process/agent/gemini/index.go",
	))
}

func initGeminiWorkerAgentInjectConversationHistory(agent any, text string) any {
	_, _ = agent, text
	panic(initGeminiWorkerTodo(
		"wire (*gemini.GeminiAgent).InjectConversationHistory(text) from golang/src/process/agent/gemini/index.go",
	))
}

func initGeminiWorkerAgentSend(agent any, input string, msgID string, files []string) any {
	_, _, _, _ = agent, input, msgID, files
	panic(initGeminiWorkerTodo(
		"wire (*gemini.GeminiAgent).Send(input, msgID, files) from golang/src/process/agent/gemini/index.go",
	))
}

func initGeminiWorkerInvokeOnConfirm(callback any, confirmKey string) {
	_, _ = callback, confirmKey
	panic(initGeminiWorkerTodo(
		"wire confirmationDetails.onConfirm(confirmKey) from the Gemini worker stream event payload emitted by golang/src/process/agent/gemini/index.go",
	))
}

func initGeminiWorkerTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
