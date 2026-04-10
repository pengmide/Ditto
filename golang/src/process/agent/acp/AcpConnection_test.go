/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package acp

import (
	"strings"
	"testing"
)

func TestAcpRuntimeStderrErrorUsageLimit(t *testing.T) {
	err := acpRuntimeStderrError(
		"2026-04-10T13:05:03.342096Z ERROR codex_acp::thread: Unhandled error during turn: You've hit your usage limit. Upgrade to Pro, or try again later. Some(UsageLimitExceeded)",
	)
	if err == nil {
		t.Fatal("expected usage-limit runtime error")
	}

	if !strings.Contains(err.Error(), "usage limit") {
		t.Fatalf("err = %q, want usage-limit message", err.Error())
	}

	if strings.Contains(err.Error(), "Unhandled error during turn:") {
		t.Fatalf("err = %q, want cleaned message", err.Error())
	}
}

func TestHandleRuntimeStderrChunkFailsPendingPromptRequests(t *testing.T) {
	connection := NewAcpConnection()
	request := &PendingRequest{
		doneCh: make(chan pendingRequestResult, 1),
		method: "session/prompt",
	}
	connection.pendingRequests[1] = request

	connection.handleRuntimeStderrChunk(
		"2026-04-10T13:05:03.342096Z ERROR codex_acp::thread: Unhandled error during turn: You've hit your usage limit. Upgrade to Pro, or try again later. Some(UsageLimitExceeded)",
	)

	select {
	case result := <-request.doneCh:
		if result.err == nil {
			t.Fatal("expected pending prompt request to fail")
		}
		if !strings.Contains(result.err.Error(), "usage limit") {
			t.Fatalf("result.err = %q, want usage-limit message", result.err.Error())
		}
	default:
		t.Fatal("expected pending prompt request result")
	}

	if len(connection.pendingRequests) != 0 {
		t.Fatalf("len(connection.pendingRequests) = %d, want 0", len(connection.pendingRequests))
	}
}
