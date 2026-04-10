/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package services

import (
	"fmt"
	"log"
	"time"

	commonutils "ditto-golang/src/common/utils"
	"ditto-golang/src/process/services/database"
	processutils "ditto-golang/src/process/utils"
)

const conversationMigrationPageSize = 10000

func init() {
	processutils.RegisterInitBridgeStandaloneConversationServiceFactory(func(repo any) any {
		typed, ok := repo.(database.IConversationRepository)
		if !ok || typed == nil {
			return nil
		}

		return NewConversationServiceImpl(typed)
	})
}

// TODO(refactor-go): Move the CreateConversationParams / MigrateConversationParams
// definitions into golang/src/process/services/IConversationService.go once that
// file is migrated.
//
// TODO(refactor-go): Replace the map-backed ChatConversation placeholder with the
// concrete storage conversation type from golang/src/common/config/storage.go once
// that file exists.
//
// TODO(refactor-go): Replace the direct commonutils / processutils / cron package
// references below with the migrated implementations from:
// - golang/src/common/utils/
// - golang/src/process/utils/initAgent.go
// - golang/src/process/services/cron/cronServiceSingleton.go
type ConversationServiceImpl struct {
	repo database.IConversationRepository
}

func NewConversationServiceImpl(repo database.IConversationRepository) *ConversationServiceImpl {
	return &ConversationServiceImpl{
		repo: repo,
	}
}

func (service *ConversationServiceImpl) GetConversation(id string) (TChatConversation, error) {
	conversation, err := service.repo.GetConversation(id)
	if err != nil || conversation == nil {
		return nil, err
	}

	return TChatConversation(*conversation), nil
}

func (service *ConversationServiceImpl) ListAllConversations() ([]TChatConversation, error) {
	conversations, err := service.repo.ListAllConversations()
	if err != nil {
		return nil, err
	}

	result := make([]TChatConversation, 0, len(conversations))
	for _, conversation := range conversations {
		result = append(result, TChatConversation(conversation))
	}

	return result, nil
}

func (service *ConversationServiceImpl) GetConversationsByCronJob(cronJobID string) ([]TChatConversation, error) {
	conversations, err := service.repo.GetConversationsByCronJob(cronJobID)
	if err != nil {
		return nil, err
	}

	result := make([]TChatConversation, 0, len(conversations))
	for _, conversation := range conversations {
		result = append(result, TChatConversation(conversation))
	}

	return result, nil
}

func (service *ConversationServiceImpl) DeleteConversation(id string) error {
	return service.repo.DeleteConversation(id)
}

func (service *ConversationServiceImpl) UpdateConversation(id string, updates TChatConversation, mergeExtra bool) error {
	finalUpdates := cloneConversation(updates)

	if mergeExtra && hasDefinedKey(finalUpdates, "extra") {
		existing, err := service.repo.GetConversation(id)
		if err != nil {
			return err
		}

		if existing != nil {
			finalUpdates["extra"] = mergeStringAnyMaps(
				asStringAnyMap((*existing)["extra"]),
				asStringAnyMap(finalUpdates["extra"]),
			)
		}
	}

	return service.repo.UpdateConversation(id, database.TChatConversation(finalUpdates))
}

func (service *ConversationServiceImpl) CreateWithMigration(params MigrateConversationParams) (TChatConversation, error) {
	conversation := cloneConversation(params.Conversation)
	ensureConversationTimestamps(conversation)

	if err := service.repo.CreateConversation(database.TChatConversation(conversation)); err != nil {
		return nil, err
	}

	if params.SourceConversationID == "" {
		return conversation, nil
	}

	targetConversationID := stringValue(conversation["id"])
	targetConversationName := stringValue(conversation["name"])

	if err := service.copyMessagesToConversation(params.SourceConversationID, targetConversationID); err != nil {
		return nil, err
	}

	if err := service.handleMigrationCronJobs(
		params.SourceConversationID,
		targetConversationID,
		targetConversationName,
		params.MigrateCron,
	); err != nil {
		log.Printf("[ConversationServiceImpl] Failed to handle cron jobs during migration: %v", err)
	}

	sourceMessages, err := service.repo.GetMessages(params.SourceConversationID, 0, 1, nil)
	if err != nil {
		return nil, err
	}

	newMessages, err := service.repo.GetMessages(targetConversationID, 0, 1, nil)
	if err != nil {
		return nil, err
	}

	if sourceMessages.Total == newMessages.Total {
		if err := service.repo.DeleteConversation(params.SourceConversationID); err != nil {
			return nil, err
		}
	} else {
		log.Printf(
			"[ConversationServiceImpl] Migration integrity check failed: message counts do not match. source=%d new=%d",
			sourceMessages.Total,
			newMessages.Total,
		)
	}

	return conversation, nil
}

func (service *ConversationServiceImpl) CreateConversation(params CreateConversationParams) (TChatConversation, error) {
	conversation, err := service.createConversationByType(params)
	if err != nil {
		return nil, err
	}

	finalConversation := cloneConversation(conversation)

	if params.ID != "" {
		finalConversation["id"] = params.ID
	}

	if params.Name != "" {
		finalConversation["name"] = params.Name
	}

	if params.Source != "" {
		finalConversation["source"] = params.Source
	}

	if params.ChannelChatID != "" {
		finalConversation["channelChatId"] = params.ChannelChatID
	}

	mergeFactoryExtraWithParamsExtra(finalConversation, params.Extra)

	if err := service.repo.CreateConversation(database.TChatConversation(finalConversation)); err != nil {
		return nil, err
	}

	return finalConversation, nil
}

func (service *ConversationServiceImpl) createConversationByType(params CreateConversationParams) (TChatConversation, error) {
	switch params.Type {
	case "gemini":
		conversation, err := processutils.CreateGeminiAgent(
			params.Model,
			stringFromMap(params.Extra, "workspace"),
			stringSliceFromMap(params.Extra, "defaultFiles"),
			stringFromMap(params.Extra, "webSearchEngine"),
			boolFromMap(params.Extra, "customWorkspace"),
			stringFromMap(params.Extra, "contextFileName"),
			stringFromMap(params.Extra, "presetRules"),
			stringSliceFromMap(params.Extra, "enabledSkills"),
			stringFromMap(params.Extra, "presetAssistantId"),
			stringFromMap(params.Extra, "sessionMode"),
			boolFromMap(params.Extra, "isHealthCheck"),
			stringSliceFromMap(params.Extra, "extraSkillPaths"),
			stringSliceFromMap(params.Extra, "excludeBuiltinSkills"),
		)
		return TChatConversation(conversation), err
	case "acp":
		conversation, err := processutils.CreateAcpAgent(params)
		return TChatConversation(conversation), err
	case "openclaw-gateway":
		conversation, err := processutils.CreateOpenClawAgent(params)
		return TChatConversation(conversation), err
	case "nanobot":
		conversation, err := processutils.CreateNanobotAgent(params)
		return TChatConversation(conversation), err
	case "remote":
		conversation, err := processutils.CreateRemoteAgent(params)
		return TChatConversation(conversation), err
	case "aionrs":
		conversation, err := processutils.CreateAionrsAgent(params)
		return TChatConversation(conversation), err
	default:
		return nil, fmt.Errorf("Invalid conversation type: %v", params.Type)
	}
}

func (service *ConversationServiceImpl) copyMessagesToConversation(sourceConversationID string, targetConversationID string) error {
	page := 0
	hasMore := true

	for hasMore {
		messages, err := service.repo.GetMessages(sourceConversationID, page, conversationMigrationPageSize, nil)
		if err != nil {
			return err
		}

		for _, message := range messages.Data {
			if err := service.repo.InsertMessage(cloneMessageForConversation(message, targetConversationID)); err != nil {
				return err
			}
		}

		hasMore = messages.HasMore
		page++
	}

	return nil
}

func (service *ConversationServiceImpl) handleMigrationCronJobs(
	sourceConversationID string,
	targetConversationID string,
	targetConversationName string,
	migrateCron bool,
) error {
	jobs, err := conversationServiceListCronJobsByConversation(sourceConversationID)
	if err != nil {
		return err
	}

	if migrateCron {
		for _, job := range jobs {
			metadata := mergeStringAnyMaps(
				asStringAnyMap(job.Metadata),
				map[string]any{
					"conversationId":    targetConversationID,
					"conversationTitle": targetConversationName,
				},
			)

			if err := conversationServiceUpdateCronJob(job.ID, map[string]any{
				"metadata": metadata,
			}); err != nil {
				return err
			}
		}

		return nil
	}

	for _, job := range jobs {
		if err := conversationServiceRemoveCronJob(job.ID); err != nil {
			return err
		}
	}

	return nil
}

func ensureConversationTimestamps(conversation TChatConversation) {
	if conversation == nil {
		return
	}

	now := time.Now().UnixMilli()

	if _, exists := conversation["createTime"]; !exists || conversation["createTime"] == nil {
		conversation["createTime"] = now
	}

	if _, exists := conversation["modifyTime"]; !exists || conversation["modifyTime"] == nil {
		conversation["modifyTime"] = now
	}
}

func cloneConversation(conversation TChatConversation) TChatConversation {
	if conversation == nil {
		return TChatConversation{}
	}

	cloned := make(TChatConversation, len(conversation))
	for key, value := range conversation {
		cloned[key] = value
	}

	return cloned
}

func cloneMessageForConversation(message database.TMessage, conversationID string) database.TMessage {
	if message == nil || message.GetBase() == nil {
		return nil
	}

	clonedBase := *message.GetBase()
	clonedBase.ID = commonutils.UUID()
	clonedBase.ConversationID = conversationID

	return &database.IMessage[any]{
		IMessageBase: clonedBase,
		Content:      message.GetContentAny(),
	}
}

func mergeFactoryExtraWithParamsExtra(conversation TChatConversation, paramsExtra map[string]any) {
	if conversation == nil || paramsExtra == nil {
		return
	}

	factoryExtraValue, exists := conversation["extra"]
	if !exists || factoryExtraValue == nil {
		return
	}

	factoryExtra := asStringAnyMap(factoryExtraValue)
	if factoryExtra == nil {
		return
	}

	for key, value := range paramsExtra {
		if value == nil {
			continue
		}

		if _, exists := factoryExtra[key]; exists {
			continue
		}

		factoryExtra[key] = value
	}

	conversation["extra"] = factoryExtra
}

func mergeStringAnyMaps(left map[string]any, right map[string]any) map[string]any {
	merged := map[string]any{}

	for key, value := range left {
		merged[key] = value
	}

	for key, value := range right {
		merged[key] = value
	}

	return merged
}

func asStringAnyMap(value any) map[string]any {
	switch typed := value.(type) {
	case nil:
		return nil
	case map[string]any:
		return typed
	case TChatConversation:
		return map[string]any(typed)
	case database.TChatConversation:
		return map[string]any(typed)
	default:
		return nil
	}
}

func hasDefinedKey(source map[string]any, key string) bool {
	if source == nil {
		return false
	}

	value, exists := source[key]
	return exists && value != nil
}

func stringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	default:
		return ""
	}
}

func stringFromMap(source map[string]any, key string) string {
	if source == nil {
		return ""
	}

	return stringValue(source[key])
}

func boolFromMap(source map[string]any, key string) bool {
	if source == nil {
		return false
	}

	value, exists := source[key]
	if !exists || value == nil {
		return false
	}

	boolValue, ok := value.(bool)
	if !ok {
		return false
	}

	return boolValue
}

func stringSliceFromMap(source map[string]any, key string) []string {
	if source == nil {
		return nil
	}

	value, exists := source[key]
	if !exists || value == nil {
		return nil
	}

	switch typed := value.(type) {
	case []string:
		return typed
	case []any:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			itemString, ok := item.(string)
			if !ok {
				continue
			}

			result = append(result, itemString)
		}

		return result
	default:
		return nil
	}
}

type conversationServiceCronJob struct {
	ID       string
	Metadata any
}

type conversationServiceCronRuntime interface {
	ListJobsByConversation(conversationID string) ([]conversationServiceCronJob, error)
	UpdateJob(id string, updates map[string]any) error
	RemoveJob(id string) error
}

var conversationServiceCronRuntimeRef conversationServiceCronRuntime

func RegisterConversationServiceCronRuntime(runtime conversationServiceCronRuntime) {
	conversationServiceCronRuntimeRef = runtime
}

func conversationServiceListCronJobsByConversation(conversationID string) ([]conversationServiceCronJob, error) {
	if conversationServiceCronRuntimeRef == nil {
		return nil, nil
	}

	return conversationServiceCronRuntimeRef.ListJobsByConversation(conversationID)
}

func conversationServiceUpdateCronJob(id string, updates map[string]any) error {
	if conversationServiceCronRuntimeRef == nil {
		return nil
	}

	return conversationServiceCronRuntimeRef.UpdateJob(id, updates)
}

func conversationServiceRemoveCronJob(id string) error {
	if conversationServiceCronRuntimeRef == nil {
		return nil
	}

	return conversationServiceCronRuntimeRef.RemoveJob(id)
}
