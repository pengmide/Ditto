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

// TODO(refactor-go): Replace the local BuildConversationOptions,
// IAgentManager, and AgentCreator mirrors below with direct imports from:
// - src/process/task/agentTypes.ts
// - src/process/task/IAgentManager.ts
// - src/process/task/IAgentFactory.ts
// once those Go files are implemented.

// AgentType mirrors src/process/task/agentTypes.ts AgentType.
// Reuse the already-migrated shared conversation type discriminator.
type AgentType = commonconfig.ChatConversationType

// BuildConversationOptions mirrors src/process/task/agentTypes.ts BuildConversationOptions.
type BuildConversationOptions struct {
	YoloMode  *bool `json:"yoloMode,omitempty"`
	SkipCache *bool `json:"skipCache,omitempty"`
}

// IAgentManager is the minimal local placeholder used by this factory.
type IAgentManager interface{}

// AgentCreator mirrors src/process/task/IAgentFactory.ts AgentCreator.
type AgentCreator func(conversation commonconfig.TChatConversation, options *BuildConversationOptions) IAgentManager

// UnknownAgentTypeError mirrors src/process/task/IAgentFactory.ts UnknownAgentTypeError.
type UnknownAgentTypeError struct {
	Type string
}

func (err UnknownAgentTypeError) Error() string {
	return fmt.Sprintf("No agent creator registered for type: %s", err.Type)
}

// AgentFactory mirrors src/process/task/AgentFactory.ts AgentFactory.
type AgentFactory struct {
	creators map[AgentType]AgentCreator
}

// NewAgentFactory constructs an AgentFactory with an initialized creator registry.
func NewAgentFactory() *AgentFactory {
	return &AgentFactory{
		creators: make(map[AgentType]AgentCreator),
	}
}

// Register mirrors AgentFactory.register().
func (factory *AgentFactory) Register(agentType AgentType, creator AgentCreator) {
	if factory.creators == nil {
		factory.creators = make(map[AgentType]AgentCreator)
	}

	factory.creators[agentType] = creator
}

// Create mirrors AgentFactory.create().
func (factory *AgentFactory) Create(
	conversation commonconfig.TChatConversation,
	options *BuildConversationOptions,
) (IAgentManager, error) {
	conversationType := agentFactoryConversationType(conversation)
	creator, exists := factory.creators[conversationType]
	if !exists {
		return nil, UnknownAgentTypeError{Type: string(conversationType)}
	}

	return creator(conversation, options), nil
}

func agentFactoryConversationType(conversation commonconfig.TChatConversation) AgentType {
	switch typedConversation := conversation.(type) {
	case commonconfig.GeminiChatConversation:
		return typedConversation.Type
	case *commonconfig.GeminiChatConversation:
		if typedConversation != nil {
			return typedConversation.Type
		}
	case commonconfig.AcpChatConversation:
		return typedConversation.Type
	case *commonconfig.AcpChatConversation:
		if typedConversation != nil {
			return typedConversation.Type
		}
	case commonconfig.CodexChatConversation:
		return typedConversation.Type
	case *commonconfig.CodexChatConversation:
		if typedConversation != nil {
			return typedConversation.Type
		}
	case commonconfig.OpenClawGatewayChatConversation:
		return typedConversation.Type
	case *commonconfig.OpenClawGatewayChatConversation:
		if typedConversation != nil {
			return typedConversation.Type
		}
	case commonconfig.NanobotChatConversation:
		return typedConversation.Type
	case *commonconfig.NanobotChatConversation:
		if typedConversation != nil {
			return typedConversation.Type
		}
	case commonconfig.RemoteChatConversation:
		return typedConversation.Type
	case *commonconfig.RemoteChatConversation:
		if typedConversation != nil {
			return typedConversation.Type
		}
	case commonconfig.AionrsChatConversation:
		return typedConversation.Type
	case *commonconfig.AionrsChatConversation:
		if typedConversation != nil {
			return typedConversation.Type
		}
	}

	return AgentType("")
}
