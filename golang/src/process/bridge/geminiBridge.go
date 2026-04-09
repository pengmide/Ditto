/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"fmt"

	"ditto-golang/src/common/adapter"
	commonutils "ditto-golang/src/common/utils"
)

// InitGeminiBridge mirrors src/process/bridge/geminiBridge.ts.
func InitGeminiBridge() {
	adapter.Gemini.SubscriptionStatus.Provider(geminiBridgeHandleSubscriptionStatus)
}

func geminiBridgeHandleSubscriptionStatus[T any](request struct {
	Proxy *string `json:"proxy,omitempty"`
}) (adapter.IBridgeResponse[T], error) {
	status, err := geminiBridgeGetGeminiSubscriptionStatus[T](request.Proxy)
	if err != nil {
		msg := commonutils.ParseError(err)

		return adapter.IBridgeResponse[T]{
			Success: false,
			Msg:     &msg,
		}, nil
	}

	return adapter.IBridgeResponse[T]{
		Success: true,
		Data:    &status,
	}, nil
}

func geminiBridgeGetGeminiSubscriptionStatus[T any](proxy *string) (T, error) {
	var zero T

	_ = proxy

	// TODO(refactor-go): Replace the placeholder below with the direct Go mirror
	// of:
	//   return services.GetGeminiSubscriptionStatus(proxy)
	// once golang/src/process/services/geminiSubscription.go exposes the
	// mirrored function signature and adapter-compatible return type.
	return zero, geminiBridgeTodo(
		"wire process/services.GetGeminiSubscriptionStatus(proxy) from golang/src/process/services/geminiSubscription.go before using gemini.subscription-status",
	)
}

func geminiBridgeTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
