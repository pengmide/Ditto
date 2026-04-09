/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package services

import database "ditto-golang/src/process/services/database"

/**
 * Singleton ConversationServiceImpl wired with a SqliteConversationRepository.
 * Extracted to a separate module to avoid circular dependencies.
 *
 * This file mirrors src/process/services/conversationServiceSingleton.ts.
 *
 * This file now wires the shared SqliteConversationRepository and
 * ConversationServiceImpl directly.
 */
var (
	// ConversationServiceSingleton mirrors the exported TS singleton
	// `conversationServiceSingleton`.
	ConversationServiceSingleton IConversationService

	// ConversationServiceSingletonInitError preserves singleton init failure
	// when a direct dependency is still unmigrated.
	ConversationServiceSingletonInitError error
)

func init() {
	ConversationServiceSingleton, ConversationServiceSingletonInitError = newConversationServiceSingleton()
}

func newConversationServiceSingleton() (IConversationService, error) {
	repo, err := newConversationServiceSingletonRepository()
	if err != nil {
		return nil, err
	}

	return NewConversationServiceImpl(repo), nil
}

func newConversationServiceSingletonRepository() (database.IConversationRepository, error) {
	return database.NewSqliteConversationRepository(), nil
}
