/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package team

// index.go mirrors src/process/team/index.ts.
//
// TypeScript uses this file as a barrel export for selected symbols from
// ./types, ./TeamSession, ./TeamSessionService, and
// ./repository/SqliteTeamRepository.
//
// In Go, files in the same package already share one namespace, so there is no
// separate re-export syntax to preserve for same-package symbols. The
// blank-identifier references below keep the same aggregation intent explicit
// without adding wrappers or changing the public API surface of package team.
//
// TODO(refactor-go): Do not re-export repository.SqliteTeamRepository from
// package team here yet. The current Go port has repository -> team imports;
// importing repository back into team/index.go would create an import cycle.
var (
	_ TTeam
	_ TeamAgent
	_ TeammateRole
	_ TeammateStatus
	_ WorkspaceMode
	_ MailboxMessage
	_ TeamTask
	_ ParsedAction
	_ ITeamMessageEvent
	_ ITeamAgentStatusEvent

	_ = NewTeamSession
	_ = NewTeamSessionService
)
