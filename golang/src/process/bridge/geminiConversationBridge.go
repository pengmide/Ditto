/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"ditto-golang/src/common/adapter"
	processTask "ditto-golang/src/process/task"
)

type geminiConversationBridgeWorkerTaskManager interface {
	GetTask(id string) processTask.IAgentManager
}

// InitGeminiConversationBridge mirrors src/process/bridge/geminiConversationBridge.ts.
func InitGeminiConversationBridge(workerTaskManager geminiConversationBridgeWorkerTaskManager) {
	adapter.GeminiConversation.ConfirmMessage.Provider(func(
		request adapter.IConfirmMessageParams,
	) (adapter.IBridgeResponse[struct{}], error) {
		task := workerTaskManager.GetTask(request.ConversationID)
		if task == nil {
			return geminiConversationBridgeFailureResponse("conversation not found"), nil
		}

		geminiTask, ok := task.(*processTask.GeminiAgentManager)
		if !ok {
			return geminiConversationBridgeFailureResponse("only supported for gemini"), nil
		}

		_, _ = geminiTask.Confirm(
			request.MsgID,
			request.CallID,
			processTask.GeminiToolConfirmationOutcome(request.ConfirmKey),
		)

		return geminiConversationBridgeSuccessResponse(), nil
	})
}

func geminiConversationBridgeSuccessResponse() adapter.IBridgeResponse[struct{}] {
	return adapter.IBridgeResponse[struct{}]{
		Success: true,
	}
}

func geminiConversationBridgeFailureResponse(msg string) adapter.IBridgeResponse[struct{}] {
	return adapter.IBridgeResponse[struct{}]{
		Success: false,
		Msg:     &msg,
	}
}
