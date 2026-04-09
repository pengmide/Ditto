/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package database

// Main database exports mirror src/process/services/database/export.ts.
//
// Go does not need a TypeScript-style re-export file for symbols that already
// live in the same package. The package-level exports provided by migrations.go
// and types.go remain directly available to callers of package database:
//
//   - RunMigrations, RollbackMigrations, GetMigrationHistory, IsMigrationApplied
//   - IMigration
//   - IUser, IQueryResult, IPaginatedResult
//   - TChatConversation, TMessage, IConfigStorageRefer
//   - IConversationRow, IMessageRow, IConfigRow
//   - ConversationToRow, RowToConversation, MessageToRow, RowToMessage
//
// TODO(refactor-go): index.go should provide the database entry points mirrored
// from export.ts / index.ts once that file is migrated:
//
//   - AionUIDatabase
//   - GetDatabase
//   - CloseDatabase
