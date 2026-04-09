/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import (
	"fmt"

	commonconfig "ditto-golang/src/common/config"
)

// This file mirrors src/process/task/IAgentFactory.ts.
//
// TODO(refactor-go): Do not redeclare the package-level names AgentCreator,
// IAgentFactory, or UnknownAgentTypeError here yet. They are still occupied by
// temporary local placeholders in golang/src/process/task/AgentFactory.go.
//
// Once AgentFactory.go is migrated away from those placeholders, promote the
// canonical contracts below to the package-level names from the TypeScript
// source.

// AgentCreatorContract is the canonical Go mirror of
// src/process/task/IAgentFactory.ts AgentCreator.
//
// The current package still reuses BuildConversationOptions from AgentFactory.go
// until that placeholder definition is moved to its canonical home.
type AgentCreatorContract func(
	conversation commonconfig.TChatConversation,
	options *BuildConversationOptions,
) IAgentManagerContract

// IAgentFactoryContract is the canonical Go mirror of
// src/process/task/IAgentFactory.ts IAgentFactory.
//
// TypeScript create() returns IAgentManager and may throw
// UnknownAgentTypeError. In Go, that behavior is represented as a returned
// manager plus error.
type IAgentFactoryContract interface {
	Register(agentType AgentType, creator AgentCreatorContract)
	Create(
		conversation commonconfig.TChatConversation,
		options *BuildConversationOptions,
	) (IAgentManagerContract, error)
}

// CanonicalUnknownAgentTypeError is the canonical Go mirror of
// src/process/task/IAgentFactory.ts UnknownAgentTypeError.
//
// TODO(refactor-go): Rename this back to UnknownAgentTypeError after removing
// the temporary duplicate definition in AgentFactory.go.
type CanonicalUnknownAgentTypeError struct {
	Type string
}

func (err CanonicalUnknownAgentTypeError) Error() string {
	return fmt.Sprintf("No agent creator registered for type: %s", err.Type)
}
