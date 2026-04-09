/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package types

import "time"

type ErrorCode string

const (
	ErrorCodeCloudflareBlocked    ErrorCode = "CLOUDFLARE_BLOCKED"
	ErrorCodeNetworkTimeout       ErrorCode = "NETWORK_TIMEOUT"
	ErrorCodeConnectionRefused    ErrorCode = "CONNECTION_REFUSED"
	ErrorCodeNetworkUnknown       ErrorCode = "NETWORK_UNKNOWN"
	ErrorCodeSystemInitFailed     ErrorCode = "SYSTEM_INIT_FAILED"
	ErrorCodeSessionTimeout       ErrorCode = "SESSION_TIMEOUT"
	ErrorCodePermissionDenied     ErrorCode = "PERMISSION_DENIED"
	ErrorCodeInvalidMessageFormat ErrorCode = "INVALID_MESSAGE_FORMAT"
	ErrorCodeInvalidInput         ErrorCode = "INVALID_INPUT"
	ErrorCodeUnknownError         ErrorCode = "UNKNOWN_ERROR"
)

type errorCodes struct {
	CLOUDFLARE_BLOCKED     ErrorCode
	NETWORK_TIMEOUT        ErrorCode
	NETWORK_REFUSED        ErrorCode
	NETWORK_UNKNOWN        ErrorCode
	SYSTEM_INIT_FAILED     ErrorCode
	SESSION_TIMEOUT        ErrorCode
	PERMISSION_DENIED      ErrorCode
	INVALID_MESSAGE_FORMAT ErrorCode
	INVALID_INPUT          ErrorCode
	UNKNOWN_ERROR          ErrorCode
}

var ERROR_CODES = errorCodes{
	CLOUDFLARE_BLOCKED:     ErrorCodeCloudflareBlocked,
	NETWORK_TIMEOUT:        ErrorCodeNetworkTimeout,
	NETWORK_REFUSED:        ErrorCodeConnectionRefused,
	NETWORK_UNKNOWN:        ErrorCodeNetworkUnknown,
	SYSTEM_INIT_FAILED:     ErrorCodeSystemInitFailed,
	SESSION_TIMEOUT:        ErrorCodeSessionTimeout,
	PERMISSION_DENIED:      ErrorCodePermissionDenied,
	INVALID_MESSAGE_FORMAT: ErrorCodeInvalidMessageFormat,
	INVALID_INPUT:          ErrorCodeInvalidInput,
	UNKNOWN_ERROR:          ErrorCodeUnknownError,
}

type CodexError struct {
	Code             ErrorCode      `json:"code"`
	Message          string         `json:"message"`
	OriginalError    any            `json:"originalError,omitempty"`
	Context          *string        `json:"context,omitempty"`
	RetryCount       *int           `json:"retryCount,omitempty"`
	Timestamp        *time.Time     `json:"timestamp,omitempty"`
	UserMessage      *string        `json:"userMessage,omitempty"`
	TechnicalDetails map[string]any `json:"technicalDetails,omitempty"`
}

func (err CodexError) Error() string {
	return err.Message
}
