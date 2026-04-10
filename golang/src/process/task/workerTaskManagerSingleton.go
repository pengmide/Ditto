/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package task

import (
	"encoding/json"
	"fmt"
	"log"
	"reflect"

	commonconfig "ditto-golang/src/common/config"
	database "ditto-golang/src/process/services/database"
	processutils "ditto-golang/src/process/utils"
)

/**
 * Singleton WorkerTaskManager wired with all registered agent creators.
 * Extracted to a separate module to avoid circular dependencies with
 * initBridge.ts in the TypeScript source.
 *
 * TODO(refactor-go): Wire the remaining direct dependency once its Go mirror is
 * implemented:
 * - process/task/AionrsManager
 */

var (
	// WorkerTaskManagerSingleton mirrors the exported TS singleton
	// `workerTaskManager`.
	WorkerTaskManagerSingleton *WorkerTaskManager

	// WorkerTaskManagerSingletonInitError preserves singleton init failure when a
	// direct dependency is still unmigrated.
	WorkerTaskManagerSingletonInitError error
)

func init() {
	WorkerTaskManagerSingleton, WorkerTaskManagerSingletonInitError = newWorkerTaskManagerSingleton()
	processutils.RegisterInitBridgeStandaloneWorkerTaskManagerFactory(func() any {
		if WorkerTaskManagerSingletonInitError != nil {
			return nil
		}

		return WorkerTaskManagerSingleton
	})
}

func newWorkerTaskManagerSingleton() (*WorkerTaskManager, error) {
	agentFactory := NewAgentFactory()

	registerWorkerTaskManagerSingletonGemini(agentFactory)
	registerWorkerTaskManagerSingletonAcp(agentFactory)
	registerWorkerTaskManagerSingletonOpenClaw(agentFactory)
	registerWorkerTaskManagerSingletonNanoBot(agentFactory)
	registerWorkerTaskManagerSingletonRemote(agentFactory)
	registerWorkerTaskManagerSingletonAionrs(agentFactory)

	conversationRepo, err := newWorkerTaskManagerSingletonConversationRepository()
	if err != nil {
		return nil, err
	}

	return NewWorkerTaskManager(agentFactory, conversationRepo), nil
}

func registerWorkerTaskManagerSingletonGemini(factory *AgentFactory) {
	if factory == nil {
		return
	}

	factory.Register(AgentTypeGemini, func(conversation commonconfig.TChatConversation, options *BuildConversationOptions) IAgentManager {
		typed, ok := workerTaskManagerSingletonAsGeminiConversation(conversation)
		if !ok {
			log.Printf("[workerTaskManagerSingleton] Unexpected gemini conversation type: %T", conversation)
			return nil
		}

		data := GeminiAgentManagerConstructorData{
			Workspace:       typed.Extra.Workspace,
			ConversationID:  typed.ID,
			WebSearchEngine: workerTaskManagerSingletonWebSearchEngineValue(typed.Extra.WebSearchEngine),
			ContextFileName: workerTaskManagerSingletonStringValue(typed.Extra.ContextFileName),
			PresetRules:     workerTaskManagerSingletonStringValue(typed.Extra.PresetRules),
			ContextContent:  workerTaskManagerSingletonStringValue(typed.Extra.ContextContent),
			EnabledSkills:   append([]string(nil), typed.Extra.EnabledSkills...),
			YoloMode:        workerTaskManagerSingletonCloneBoolPtr(workerTaskManagerSingletonOptionsYoloMode(options)),
			SessionMode:     workerTaskManagerSingletonStringValue(typed.Extra.SessionMode),
		}

		return NewGeminiAgentManager(data, typed.Model)
	})
}

func registerWorkerTaskManagerSingletonAcp(factory *AgentFactory) {
	if factory == nil {
		return
	}

	factory.Register(AgentTypeAcp, func(conversation commonconfig.TChatConversation, options *BuildConversationOptions) IAgentManager {
		typed, ok := workerTaskManagerSingletonAsAcpConversation(conversation)
		if !ok {
			log.Printf("[workerTaskManagerSingleton] Unexpected acp conversation type: %T", conversation)
			return nil
		}

		data := AcpAgentManagerData{
			Workspace:           workerTaskManagerSingletonStringValue(typed.Extra.Workspace),
			Backend:             typed.Extra.Backend,
			CLIPath:             workerTaskManagerSingletonStringValue(typed.Extra.CliPath),
			CustomWorkspace:     workerTaskManagerSingletonBoolValue(typed.Extra.CustomWorkspace),
			ConversationID:      typed.ID,
			CustomAgentID:       workerTaskManagerSingletonStringValue(typed.Extra.CustomAgentID),
			AgentName:           workerTaskManagerSingletonStringValue(typed.Extra.AgentName),
			PresetContext:       workerTaskManagerSingletonStringValue(typed.Extra.PresetContext),
			EnabledSkills:       append([]string(nil), typed.Extra.EnabledSkills...),
			YoloMode:            workerTaskManagerSingletonCloneBoolPtr(workerTaskManagerSingletonOptionsYoloMode(options)),
			ACPSessionID:        workerTaskManagerSingletonStringValue(typed.Extra.AcpSessionID),
			ACPSessionUpdatedAt: workerTaskManagerSingletonInt64Value(typed.Extra.AcpSessionUpdatedAt),
			SessionMode:         workerTaskManagerSingletonStringValue(typed.Extra.SessionMode),
			CurrentModelID:      workerTaskManagerSingletonResolveAcpCurrentModelID(conversation, typed.Extra),
		}

		return NewAcpAgentManager(data)
	})
}

func registerWorkerTaskManagerSingletonOpenClaw(factory *AgentFactory) {
	if factory == nil {
		return
	}

	factory.Register(AgentTypeOpenClawGateway, func(conversation commonconfig.TChatConversation, options *BuildConversationOptions) IAgentManager {
		typed, ok := workerTaskManagerSingletonAsOpenClawConversation(conversation)
		if !ok {
			log.Printf("[workerTaskManagerSingleton] Unexpected openclaw conversation type: %T", conversation)
			return nil
		}

		data := OpenClawAgentManagerData{
			ConversationID: typed.ID,
			Workspace:      typed.Extra.Workspace,
			Backend:        typed.Extra.Backend,
			AgentName:      typed.Extra.AgentName,
			Gateway:        typed.Extra.Gateway,
			SessionKey:     typed.Extra.SessionKey,
			YoloMode:       workerTaskManagerSingletonCloneBoolPtr(workerTaskManagerSingletonOptionsYoloMode(options)),
		}

		return NewOpenClawAgentManager(data)
	})
}

func registerWorkerTaskManagerSingletonNanoBot(factory *AgentFactory) {
	if factory == nil {
		return
	}

	factory.Register(AgentTypeNanobot, func(conversation commonconfig.TChatConversation, options *BuildConversationOptions) IAgentManager {
		typed, ok := workerTaskManagerSingletonAsNanoBotConversation(conversation)
		if !ok {
			log.Printf("[workerTaskManagerSingleton] Unexpected nanobot conversation type: %T", conversation)
			return nil
		}

		data := NanoBotAgentManagerData{
			ConversationID:    typed.ID,
			Workspace:         typed.Extra.Workspace,
			CustomWorkspace:   typed.Extra.CustomWorkspace,
			EnabledSkills:     append([]string(nil), typed.Extra.EnabledSkills...),
			PresetAssistantID: typed.Extra.PresetAssistantID,
			YoloMode:          workerTaskManagerSingletonCloneBoolPtr(workerTaskManagerSingletonOptionsYoloMode(options)),
		}

		return NewNanoBotAgentManager(data)
	})
}

func registerWorkerTaskManagerSingletonRemote(factory *AgentFactory) {
	if factory == nil {
		return
	}

	factory.Register(AgentTypeRemote, func(conversation commonconfig.TChatConversation, options *BuildConversationOptions) IAgentManager {
		typed, ok := workerTaskManagerSingletonAsRemoteConversation(conversation)
		if !ok {
			log.Printf("[workerTaskManagerSingleton] Unexpected remote conversation type: %T", conversation)
			return nil
		}

		data := RemoteAgentManagerData{
			ConversationID: typed.ID,
			Workspace:      typed.Extra.Workspace,
			RemoteAgentID:  typed.Extra.RemoteAgentID,
			SessionKey:     typed.Extra.SessionKey,
			YoloMode:       workerTaskManagerSingletonCloneBoolPtr(workerTaskManagerSingletonOptionsYoloMode(options)),
		}

		return NewRemoteAgentManager(data)
	})
}

func registerWorkerTaskManagerSingletonAionrs(factory *AgentFactory) {
	if factory == nil {
		return
	}

	factory.Register(AgentTypeAionrs, func(conversation commonconfig.TChatConversation, options *BuildConversationOptions) IAgentManager {
		typed, ok := workerTaskManagerSingletonAsAionrsConversation(conversation)
		if !ok {
			log.Printf("[workerTaskManagerSingleton] Unexpected aionrs conversation type: %T", conversation)
			return nil
		}

		data := map[string]any{
			"workspace":       typed.Extra.Workspace,
			"proxy":           typed.Extra.Proxy,
			"model":           typed.Model,
			"conversation_id": typed.ID,
			"yoloMode":        workerTaskManagerSingletonCloneBoolPtr(workerTaskManagerSingletonOptionsYoloMode(options)),
			"presetRules":     typed.Extra.PresetRules,
			"maxTokens":       typed.Extra.MaxTokens,
			"maxTurns":        typed.Extra.MaxTurns,
			"sessionMode":     typed.Extra.SessionMode,
		}
		_ = data

		// TODO(refactor-go): Replace the placeholder below with the direct call:
		// return NewAionrsManager(
		//   AionrsManagerData{...typed.Extra, ConversationID: typed.ID, YoloMode: opts?.YoloMode},
		//   typed.Model,
		// )
		log.Printf(
			"[workerTaskManagerSingleton] %v",
			workerTaskManagerSingletonTodo("wire process/task/AionrsManager.go constructor for conversation %q", typed.ID),
		)
		return nil
	})
}

func newWorkerTaskManagerSingletonConversationRepository() (workerTaskManagerConversationRepository, error) {
	return &workerTaskManagerSingletonConversationRepositoryAdapter{
		repo: database.NewSqliteConversationRepository(),
	}, nil
}

func workerTaskManagerSingletonResolveAcpCurrentModelID(
	conversation commonconfig.TChatConversation,
	extra commonconfig.AcpChatConversationExtra,
) string {
	if extra.CurrentModelID != nil && *extra.CurrentModelID != "" {
		return *extra.CurrentModelID
	}

	value := reflect.ValueOf(conversation)
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}

	if !value.IsValid() || value.Kind() != reflect.Struct {
		return ""
	}

	modelField := value.FieldByName("Model")
	if !modelField.IsValid() {
		return ""
	}

	for modelField.IsValid() && (modelField.Kind() == reflect.Pointer || modelField.Kind() == reflect.Interface) {
		if modelField.IsNil() {
			return ""
		}
		modelField = modelField.Elem()
	}

	if !modelField.IsValid() || modelField.Kind() != reflect.Struct {
		return ""
	}

	useModelField := modelField.FieldByName("UseModel")
	if !useModelField.IsValid() || useModelField.Kind() != reflect.String {
		return ""
	}

	return useModelField.String()
}

func workerTaskManagerSingletonAsGeminiConversation(
	conversation commonconfig.TChatConversation,
) (commonconfig.GeminiChatConversation, bool) {
	switch typed := conversation.(type) {
	case commonconfig.GeminiChatConversation:
		return typed, true
	case *commonconfig.GeminiChatConversation:
		if typed != nil {
			return *typed, true
		}
	}

	return commonconfig.GeminiChatConversation{}, false
}

func workerTaskManagerSingletonAsAcpConversation(
	conversation commonconfig.TChatConversation,
) (commonconfig.AcpChatConversation, bool) {
	switch typed := conversation.(type) {
	case commonconfig.AcpChatConversation:
		return typed, true
	case *commonconfig.AcpChatConversation:
		if typed != nil {
			return *typed, true
		}
	}

	return commonconfig.AcpChatConversation{}, false
}

func workerTaskManagerSingletonAsOpenClawConversation(
	conversation commonconfig.TChatConversation,
) (commonconfig.OpenClawGatewayChatConversation, bool) {
	switch typed := conversation.(type) {
	case commonconfig.OpenClawGatewayChatConversation:
		return typed, true
	case *commonconfig.OpenClawGatewayChatConversation:
		if typed != nil {
			return *typed, true
		}
	}

	return commonconfig.OpenClawGatewayChatConversation{}, false
}

func workerTaskManagerSingletonAsNanoBotConversation(
	conversation commonconfig.TChatConversation,
) (commonconfig.NanobotChatConversation, bool) {
	switch typed := conversation.(type) {
	case commonconfig.NanobotChatConversation:
		return typed, true
	case *commonconfig.NanobotChatConversation:
		if typed != nil {
			return *typed, true
		}
	}

	return commonconfig.NanobotChatConversation{}, false
}

func workerTaskManagerSingletonAsRemoteConversation(
	conversation commonconfig.TChatConversation,
) (commonconfig.RemoteChatConversation, bool) {
	switch typed := conversation.(type) {
	case commonconfig.RemoteChatConversation:
		return typed, true
	case *commonconfig.RemoteChatConversation:
		if typed != nil {
			return *typed, true
		}
	}

	return commonconfig.RemoteChatConversation{}, false
}

type workerTaskManagerSingletonConversationRepositoryAdapter struct {
	repo database.IConversationRepository
}

var _ workerTaskManagerConversationRepository = (*workerTaskManagerSingletonConversationRepositoryAdapter)(nil)

func (adapter *workerTaskManagerSingletonConversationRepositoryAdapter) GetConversation(
	id string,
) (commonconfig.TChatConversation, error) {
	if adapter == nil || adapter.repo == nil {
		return nil, workerTaskManagerSingletonTodo("conversation repository is not initialized")
	}

	conversation, err := adapter.repo.GetConversation(id)
	if err != nil {
		return nil, err
	}
	if conversation == nil {
		return nil, nil
	}

	return workerTaskManagerSingletonDecodeConversation(*conversation)
}

func workerTaskManagerSingletonDecodeConversation(
	conversation database.TChatConversation,
) (commonconfig.TChatConversation, error) {
	switch workerTaskManagerSingletonConversationType(conversation) {
	case string(commonconfig.ChatConversationTypeGemini):
		return workerTaskManagerSingletonDecodeTypedConversation[commonconfig.GeminiChatConversation](conversation)
	case string(commonconfig.ChatConversationTypeAcp):
		return workerTaskManagerSingletonDecodeTypedConversation[commonconfig.AcpChatConversation](conversation)
	case string(commonconfig.ChatConversationTypeCodex):
		return workerTaskManagerSingletonDecodeTypedConversation[commonconfig.CodexChatConversation](conversation)
	case string(commonconfig.ChatConversationTypeOpenClawGateway):
		return workerTaskManagerSingletonDecodeTypedConversation[commonconfig.OpenClawGatewayChatConversation](conversation)
	case string(commonconfig.ChatConversationTypeNanobot):
		return workerTaskManagerSingletonDecodeTypedConversation[commonconfig.NanobotChatConversation](conversation)
	case string(commonconfig.ChatConversationTypeRemote):
		return workerTaskManagerSingletonDecodeTypedConversation[commonconfig.RemoteChatConversation](conversation)
	case string(commonconfig.ChatConversationTypeAionrs):
		return workerTaskManagerSingletonDecodeTypedConversation[commonconfig.AionrsChatConversation](conversation)
	default:
		return nil, fmt.Errorf(
			"unsupported conversation type for workerTaskManagerSingleton: %q",
			workerTaskManagerSingletonConversationType(conversation),
		)
	}
}

func workerTaskManagerSingletonDecodeTypedConversation[T commonconfig.TChatConversation](
	conversation database.TChatConversation,
) (T, error) {
	var decoded T

	bytes, err := json.Marshal(conversation)
	if err != nil {
		return decoded, fmt.Errorf("marshal conversation: %w", err)
	}
	if err := json.Unmarshal(bytes, &decoded); err != nil {
		return decoded, fmt.Errorf("unmarshal conversation: %w", err)
	}

	return decoded, nil
}

func workerTaskManagerSingletonConversationType(conversation database.TChatConversation) string {
	if conversation == nil {
		return ""
	}

	typeValue, exists := conversation["type"]
	if !exists {
		return ""
	}

	typeText, _ := typeValue.(string)
	return typeText
}

func workerTaskManagerSingletonAsAionrsConversation(
	conversation commonconfig.TChatConversation,
) (commonconfig.AionrsChatConversation, bool) {
	switch typed := conversation.(type) {
	case commonconfig.AionrsChatConversation:
		return typed, true
	case *commonconfig.AionrsChatConversation:
		if typed != nil {
			return *typed, true
		}
	}

	return commonconfig.AionrsChatConversation{}, false
}

func workerTaskManagerSingletonOptionsYoloMode(options *BuildConversationOptions) *bool {
	if options == nil {
		return nil
	}

	return options.YoloMode
}

func workerTaskManagerSingletonCloneBoolPtr(value *bool) *bool {
	if value == nil {
		return nil
	}

	cloned := *value
	return &cloned
}

func workerTaskManagerSingletonStringValue(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func workerTaskManagerSingletonWebSearchEngineValue(value *commonconfig.WebSearchEngine) string {
	if value == nil {
		return ""
	}

	return string(*value)
}

func workerTaskManagerSingletonBoolValue(value *bool) bool {
	return value != nil && *value
}

func workerTaskManagerSingletonInt64Value(value *int64) int64 {
	if value == nil {
		return 0
	}

	return *value
}

func workerTaskManagerSingletonTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
