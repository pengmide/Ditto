/**
 * @license
 * Copyright 2025 Google LLC
 * SPDX-License-Identifier: Apache-2.0
 */

package cli

import (
	"encoding/json"
	"fmt"
	"log"
	"sync"
)

// TODO(refactor-go): Replace the file-local placeholders below with the direct
// Go mirrors of the corresponding @office-ai/aioncli-core types once they are
// available in this repository.

type AbortSignal any

type Config struct{}

type EditorType string

type CoreStatus string

const (
	CoreStatusScheduled        CoreStatus = "scheduled"
	CoreStatusValidating       CoreStatus = "validating"
	CoreStatusAwaitingApproval CoreStatus = "awaiting_approval"
	CoreStatusExecuting        CoreStatus = "executing"
	CoreStatusSuccess          CoreStatus = "success"
	CoreStatusCancelled        CoreStatus = "cancelled"
	CoreStatusError            CoreStatus = "error"
)

type ToolCallRequestInfo struct {
	CallID string         `json:"callId"`
	Name   string         `json:"name"`
	Args   map[string]any `json:"args"`
}

type ToolCallError struct {
	Message *string `json:"message,omitempty"`
}

type ToolCallResponse struct {
	ResultDisplay any            `json:"resultDisplay,omitempty"`
	Error         *ToolCallError `json:"error,omitempty"`
	ErrorType     *string        `json:"errorType,omitempty"`
}

type ToolDefinition struct {
	DisplayName      string `json:"displayName"`
	IsOutputMarkdown bool   `json:"isOutputMarkdown"`
}

type ToolInvocation interface {
	GetDescription() string
}

type ToolCall struct {
	Request             ToolCallRequestInfo `json:"request"`
	Status              CoreStatus          `json:"status"`
	Tool                *ToolDefinition     `json:"tool,omitempty"`
	Invocation          ToolInvocation      `json:"-"`
	Response            ToolCallResponse    `json:"response"`
	ConfirmationDetails any                 `json:"confirmationDetails,omitempty"`
	LiveOutput          any                 `json:"liveOutput,omitempty"`
}

type ScheduledToolCall = ToolCall
type ValidatingToolCall = ToolCall
type WaitingToolCall = ToolCall
type ExecutingToolCall = ToolCall
type CompletedToolCall = ToolCall
type CancelledToolCall = ToolCall

type OutputUpdateHandler func(toolCallID string, outputChunk any)
type AllToolCallsCompleteHandler func(completedToolCalls []CompletedToolCall) error
type ToolCallsUpdateHandler func(updatedCoreToolCalls []ToolCall)

type ToolSchedulerCore interface {
	Schedule(request any, signal AbortSignal) error
}

type PendingHistoryItemSetter func(update func(prev *HistoryItemWithoutId) *HistoryItemWithoutId)

type ScheduleFn func(request any, signal AbortSignal) error
type MarkToolsAsSubmittedFn func(callIDs []string)

type TrackedScheduledToolCall struct {
	ToolCall
	ResponseSubmittedToGemini bool `json:"responseSubmittedToGemini,omitempty"`
}

type TrackedValidatingToolCall struct {
	ToolCall
	ResponseSubmittedToGemini bool `json:"responseSubmittedToGemini,omitempty"`
}

type TrackedWaitingToolCall struct {
	ToolCall
	ResponseSubmittedToGemini bool `json:"responseSubmittedToGemini,omitempty"`
}

type TrackedExecutingToolCall struct {
	ToolCall
	ResponseSubmittedToGemini bool `json:"responseSubmittedToGemini,omitempty"`
}

type TrackedCompletedToolCall struct {
	ToolCall
	ResponseSubmittedToGemini bool `json:"responseSubmittedToGemini,omitempty"`
}

type TrackedCancelledToolCall struct {
	ToolCall
	ResponseSubmittedToGemini bool `json:"responseSubmittedToGemini,omitempty"`
}

type TrackedToolCall struct {
	ToolCall
	ResponseSubmittedToGemini bool `json:"responseSubmittedToGemini,omitempty"`
}

// aioncli-core v0.18.4: onEditorClose 回调已从 CoreToolSchedulerOptions 中移除
// aioncli-core v0.18.4: onEditorClose callback was removed from CoreToolSchedulerOptions
type ReactToolScheduler struct {
	mu                     sync.RWMutex
	toolCallsForDisplay    []TrackedToolCall
	onComplete             func(tools []CompletedToolCall) error
	config                 Config
	setPendingHistoryItem  PendingHistoryItemSetter
	getPreferredEditor     func() *EditorType
	scheduler              ToolSchedulerCore
	schedulerInitError     error
	outputUpdateHandler    OutputUpdateHandler
	allToolCallsComplete   AllToolCallsCompleteHandler
	toolCallsUpdateHandler ToolCallsUpdateHandler
}

func UseReactToolScheduler(
	onComplete func(tools []CompletedToolCall) error,
	config Config,
	setPendingHistoryItem PendingHistoryItemSetter,
	getPreferredEditor func() *EditorType,
) (*ReactToolScheduler, error) {
	scheduler := &ReactToolScheduler{
		toolCallsForDisplay:   make([]TrackedToolCall, 0),
		onComplete:            onComplete,
		config:                config,
		setPendingHistoryItem: setPendingHistoryItem,
		getPreferredEditor:    getPreferredEditor,
	}

	scheduler.outputUpdateHandler = scheduler.handleOutputUpdate
	scheduler.allToolCallsComplete = scheduler.handleAllToolCallsComplete
	scheduler.toolCallsUpdateHandler = scheduler.handleToolCallsUpdate

	coreScheduler, err := newReactToolSchedulerCore(
		config,
		scheduler.outputUpdateHandler,
		scheduler.allToolCallsComplete,
		scheduler.toolCallsUpdateHandler,
		getPreferredEditor,
	)
	scheduler.scheduler = coreScheduler
	scheduler.schedulerInitError = err

	return scheduler, err
}

func (s *ReactToolScheduler) ToolCallsForDisplay() []TrackedToolCall {
	if s == nil {
		return nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	cloned := make([]TrackedToolCall, len(s.toolCallsForDisplay))
	copy(cloned, s.toolCallsForDisplay)
	return cloned
}

func (s *ReactToolScheduler) Schedule(request any, signal AbortSignal) error {
	if s == nil {
		return reactToolSchedulerTodo("react tool scheduler is nil")
	}

	if s.scheduler == nil {
		if s.schedulerInitError != nil {
			return s.schedulerInitError
		}
		return reactToolSchedulerTodo(
			"wire @office-ai/aioncli-core CoreToolScheduler in process/agent/gemini/cli/useReactToolScheduler.go",
		)
	}

	return s.scheduler.Schedule(request, signal)
}

func (s *ReactToolScheduler) MarkToolsAsSubmitted(callIDs []string) {
	if s == nil || len(callIDs) == 0 {
		return
	}

	callIDSet := make(map[string]struct{}, len(callIDs))
	for _, callID := range callIDs {
		callIDSet[callID] = struct{}{}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for index, toolCall := range s.toolCallsForDisplay {
		if _, exists := callIDSet[toolCall.Request.CallID]; !exists {
			continue
		}

		updated := toolCall
		updated.ResponseSubmittedToGemini = true
		s.toolCallsForDisplay[index] = updated
	}
}

func (s *ReactToolScheduler) handleOutputUpdate(toolCallID string, outputChunk any) {
	if s == nil {
		return
	}

	if s.setPendingHistoryItem != nil {
		s.setPendingHistoryItem(func(prevItem *HistoryItemWithoutId) *HistoryItemWithoutId {
			if prevItem == nil || prevItem.Type != "tool_group" {
				return prevItem
			}

			nextItem := *prevItem
			nextItem.Tools = make([]IndividualToolCallDisplay, len(prevItem.Tools))
			copy(nextItem.Tools, prevItem.Tools)

			for index, toolDisplay := range nextItem.Tools {
				if toolDisplay.CallID == toolCallID && toolDisplay.Status == ToolCallStatusExecuting {
					updatedDisplay := toolDisplay
					updatedDisplay.ResultDisplay = outputChunk
					nextItem.Tools[index] = updatedDisplay
				}
			}

			return &nextItem
		})
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for index, trackedCall := range s.toolCallsForDisplay {
		if trackedCall.Request.CallID != toolCallID || trackedCall.Status != CoreStatusExecuting {
			continue
		}

		updatedCall := trackedCall
		updatedCall.LiveOutput = outputChunk
		s.toolCallsForDisplay[index] = updatedCall
	}
}

func (s *ReactToolScheduler) handleAllToolCallsComplete(completedToolCalls []CompletedToolCall) error {
	if s == nil || s.onComplete == nil {
		return nil
	}

	return s.onComplete(completedToolCalls)
}

func (s *ReactToolScheduler) handleToolCallsUpdate(updatedCoreToolCalls []ToolCall) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	previousTrackedCalls := s.toolCallsForDisplay
	nextTrackedCalls := make([]TrackedToolCall, 0, len(updatedCoreToolCalls))

	for _, coreToolCall := range updatedCoreToolCalls {
		responseSubmitted := false
		for _, previousTrackedCall := range previousTrackedCalls {
			if previousTrackedCall.Request.CallID == coreToolCall.Request.CallID {
				responseSubmitted = previousTrackedCall.ResponseSubmittedToGemini
				break
			}
		}

		nextTrackedCalls = append(nextTrackedCalls, TrackedToolCall{
			ToolCall:                  coreToolCall,
			ResponseSubmittedToGemini: responseSubmitted,
		})
	}

	s.toolCallsForDisplay = nextTrackedCalls
}

/**
 * Maps a CoreToolScheduler status to the UI's ToolCallStatus enum.
 */
func mapCoreStatusToDisplayStatus(coreStatus CoreStatus) ToolCallStatus {
	switch coreStatus {
	case CoreStatusValidating:
		return ToolCallStatusExecuting
	case CoreStatusAwaitingApproval:
		return ToolCallStatusConfirming
	case CoreStatusExecuting:
		return ToolCallStatusExecuting
	case CoreStatusSuccess:
		return ToolCallStatusSuccess
	case CoreStatusCancelled:
		return ToolCallStatusCanceled
	case CoreStatusError:
		return ToolCallStatusError
	case CoreStatusScheduled:
		return ToolCallStatusPending
	default:
		log.Printf("Unknown core status encountered: %s", coreStatus)
		return ToolCallStatusError
	}
}

/**
 * Transforms `TrackedToolCall` objects into `HistoryItemToolGroup` objects for UI display.
 */
func MapToDisplay(toolOrTools any) HistoryItemWithoutId {
	var toolCalls []TrackedToolCall

	switch typed := toolOrTools.(type) {
	case TrackedToolCall:
		toolCalls = []TrackedToolCall{typed}
	case *TrackedToolCall:
		if typed != nil {
			toolCalls = []TrackedToolCall{*typed}
		}
	case []TrackedToolCall:
		toolCalls = typed
	default:
		toolCalls = []TrackedToolCall{}
	}

	toolDisplays := make([]IndividualToolCallDisplay, 0, len(toolCalls))
	for _, trackedCall := range toolCalls {
		toolDisplays = append(toolDisplays, mapTrackedToolCallToDisplay(trackedCall))
	}

	return HistoryItemWithoutId{
		Type:  "tool_group",
		Tools: toolDisplays,
	}
}

func mapTrackedToolCallToDisplay(trackedCall TrackedToolCall) IndividualToolCallDisplay {
	var displayName string
	var description string
	renderOutputAsMarkdown := false

	if trackedCall.Status == CoreStatusError {
		if trackedCall.Tool == nil {
			displayName = trackedCall.Request.Name
		} else {
			displayName = trackedCall.Tool.DisplayName
		}

		errorMessage := reactToolSchedulerStringValue(trackedCall.Response.Error)
		argsString := reactToolSchedulerJSONString(trackedCall.Request.Args)
		if errorMessage != "" {
			description = fmt.Sprintf("%s\n%s", errorMessage, argsString)
		} else {
			description = argsString
		}
	} else {
		if trackedCall.Tool != nil {
			displayName = trackedCall.Tool.DisplayName
			renderOutputAsMarkdown = trackedCall.Tool.IsOutputMarkdown
		} else {
			displayName = trackedCall.Request.Name
		}

		description = reactToolSchedulerDescription(trackedCall.Invocation)
	}

	baseDisplay := IndividualToolCallDisplay{
		CallID:                 trackedCall.Request.CallID,
		Name:                   displayName,
		Description:            description,
		RenderOutputAsMarkdown: reactToolSchedulerBoolPtr(renderOutputAsMarkdown),
	}

	switch trackedCall.Status {
	case CoreStatusSuccess:
		baseDisplay.Status = mapCoreStatusToDisplayStatus(trackedCall.Status)
		baseDisplay.ResultDisplay = trackedCall.Response.ResultDisplay
		baseDisplay.ConfirmationDetails = nil
		return baseDisplay
	case CoreStatusError:
		errorResultDisplay := trackedCall.Response.ResultDisplay
		if errorResultDisplay == nil {
			errorMessage := reactToolSchedulerStringValue(trackedCall.Response.Error)
			errorType := reactToolSchedulerStringPtrValue(trackedCall.Response.ErrorType)
			if errorMessage != "" || errorType != "" {
				errorResultDisplay = stringsJoinNonEmpty(" ", errorTypeBracket(errorType), errorMessage)
			}
		}
		baseDisplay.Status = mapCoreStatusToDisplayStatus(trackedCall.Status)
		baseDisplay.ResultDisplay = errorResultDisplay
		baseDisplay.ConfirmationDetails = nil
		return baseDisplay
	case CoreStatusCancelled:
		baseDisplay.Status = mapCoreStatusToDisplayStatus(trackedCall.Status)
		baseDisplay.ResultDisplay = trackedCall.Response.ResultDisplay
		baseDisplay.ConfirmationDetails = nil
		return baseDisplay
	case CoreStatusAwaitingApproval:
		baseDisplay.Status = mapCoreStatusToDisplayStatus(trackedCall.Status)
		baseDisplay.ResultDisplay = nil
		baseDisplay.ConfirmationDetails = trackedCall.ConfirmationDetails
		return baseDisplay
	case CoreStatusExecuting:
		baseDisplay.Status = mapCoreStatusToDisplayStatus(trackedCall.Status)
		baseDisplay.ResultDisplay = trackedCall.LiveOutput
		baseDisplay.ConfirmationDetails = nil
		return baseDisplay
	case CoreStatusValidating, CoreStatusScheduled:
		baseDisplay.Status = mapCoreStatusToDisplayStatus(trackedCall.Status)
		baseDisplay.ResultDisplay = nil
		baseDisplay.ConfirmationDetails = nil
		return baseDisplay
	default:
		return IndividualToolCallDisplay{
			CallID:                 trackedCall.Request.CallID,
			Name:                   "Unknown Tool",
			Description:            "Encountered an unknown tool call state.",
			Status:                 ToolCallStatusError,
			ResultDisplay:          "Unknown tool call state",
			ConfirmationDetails:    nil,
			RenderOutputAsMarkdown: reactToolSchedulerBoolPtr(false),
		}
	}
}

func newReactToolSchedulerCore(
	config Config,
	outputUpdateHandler OutputUpdateHandler,
	onAllToolCallsComplete AllToolCallsCompleteHandler,
	onToolCallsUpdate ToolCallsUpdateHandler,
	getPreferredEditor func() *EditorType,
) (ToolSchedulerCore, error) {
	_, _, _, _, _ = config, outputUpdateHandler, onAllToolCallsComplete, onToolCallsUpdate, getPreferredEditor

	// TODO(refactor-go): Replace the placeholder below with the direct call:
	// return aioncli.NewCoreToolScheduler(...)
	return nil, reactToolSchedulerTodo(
		"wire @office-ai/aioncli-core CoreToolScheduler in process/agent/gemini/cli/useReactToolScheduler.go",
	)
}

func reactToolSchedulerDescription(invocation ToolInvocation) string {
	if invocation == nil {
		return ""
	}

	return invocation.GetDescription()
}

func reactToolSchedulerJSONString(value any) string {
	payload, err := json.Marshal(value)
	if err != nil {
		return "{}"
	}

	return string(payload)
}

func reactToolSchedulerStringValue(err *ToolCallError) string {
	if err == nil || err.Message == nil {
		return ""
	}

	return *err.Message
}

func reactToolSchedulerStringPtrValue(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func reactToolSchedulerBoolPtr(value bool) *bool {
	return &value
}

func errorTypeBracket(value string) string {
	if value == "" {
		return ""
	}

	return "[" + value + "]"
}

func stringsJoinNonEmpty(separator string, values ...string) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		parts = append(parts, value)
	}

	result := ""
	for index, part := range parts {
		if index == 0 {
			result = part
			continue
		}
		result += separator + part
	}

	return result
}

func reactToolSchedulerTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
