/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"fmt"

	"ditto-golang/src/common/adapter"
)

var _ = adapter.SpeechToText

// speechToTextBridgeService mirrors ./services/SpeechToTextService.ts.
//
// TODO(refactor-go): Wire the Go mirror of
// process/bridge/services/SpeechToTextService.transcribe into this variable
// once golang/src/process/bridge/services/SpeechToTextService.go exposes a
// stable exported entry point. This file intentionally keeps only the direct
// provider registration and external call edge, without adding a local shim for
// the missing service implementation.
var speechToTextBridgeService struct {
	Transcribe func(request adapter.SpeechToTextRequest) (adapter.SpeechToTextResult, error)
}

// InitSpeechToTextBridge mirrors src/process/bridge/speechToTextBridge.ts.
func InitSpeechToTextBridge() {
	adapter.SpeechToText.Transcribe.Provider(func(request adapter.SpeechToTextRequest) (adapter.SpeechToTextResult, error) {
		if speechToTextBridgeService.Transcribe == nil {
			return adapter.SpeechToTextResult{}, fmt.Errorf(
				"TODO(refactor-go): wire process/bridge/services/SpeechToTextService.transcribe before using speech-to-text.transcribe",
			)
		}

		return speechToTextBridgeService.Transcribe(request)
	})
}
