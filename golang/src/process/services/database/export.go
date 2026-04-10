/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package database

// Main database exports mirror src/process/services/database/export.ts.
//
// Go does not need a TypeScript-style re-export file for symbols that already
// live in the same package. Callers of package database can use the package-
// level exports provided by migrations.go, types.go, and index.go directly:
//
//   - RunMigrations, RollbackMigrations, GetMigrationHistory, IsMigrationApplied
//   - IMigration
//   - IUser, IQueryResult, IPaginatedResult
//   - TChatConversation, TMessage, IConfigStorageRefer
//   - IConversationRow, IMessageRow, IConfigRow
//   - ConversationToRow, RowToConversation, MessageToRow, RowToMessage
//   - AionUIDatabase
//   - GetDatabase
//   - CloseDatabase
