/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package api

// ProtocolConverter mirrors src/common/api/ProtocolConverter.ts
// ProtocolConverter<TInput, TOutput, TResponse>.
//
// It defines a generic request/response converter between AI service
// protocols.
type ProtocolConverter[TInput any, TOutput any, TResponse any] interface {
	// ConvertRequest converts the input request into the target protocol format.
	ConvertRequest(input TInput) TOutput

	// ConvertResponse converts the target protocol response back into the
	// standard format.
	ConvertResponse(response any, originalModel string) TResponse
}

// ConverterConfig mirrors src/common/api/ProtocolConverter.ts ConverterConfig.
type ConverterConfig struct {
	// Default model to use when not specified.
	DefaultModel string `json:"defaultModel,omitempty"`
	// Custom model mapping rules.
	ModelMapping map[string]string `json:"modelMapping,omitempty"`
	// Additional converter-specific options.
	Options map[string]any `json:"options,omitempty"`
}
