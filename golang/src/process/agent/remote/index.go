/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package remote

// This file mirrors src/process/agent/remote/index.ts.
//
// The TS source is a barrel file that re-exports:
// - RemoteAgentCore
// - RemoteAgentCoreConfig
// - RemoteAgentConfig
// - RemoteAgentInput
// - RemoteAgentProtocol
// - RemoteAgentAuthType
// - RemoteAgentStatus
//
// In Go, exported identifiers are package-scoped rather than file-scoped, so
// the corresponding public symbols are already exposed directly by
// RemoteAgentCore.go and types.go. The blank-identifier references below keep
// the same aggregation intent explicit without adding wrappers or changing the
// public API surface of package remote.
var (
	_ *RemoteAgentCore
	_ RemoteAgentCoreConfig
	_ RemoteAgentConfig
	_ RemoteAgentInput
	_ RemoteAgentProtocol
	_ RemoteAgentAuthType
	_ RemoteAgentStatus
)

// TODO(refactor-go): Keep this mapping aligned with
// src/process/agent/remote/index.ts if the TS barrel starts exporting
// additional remote package symbols.
