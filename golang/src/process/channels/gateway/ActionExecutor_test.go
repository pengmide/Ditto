/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package gateway

import (
	"errors"
	"testing"

	services "ditto-golang/src/process/services"
)

type actionExecutorTestConversationService struct {
	conversation services.TChatConversation
	getErr       error
}

func (service actionExecutorTestConversationService) CreateConversation(
	services.CreateConversationParams,
) (services.TChatConversation, error) {
	panic("unexpected CreateConversation call")
}

func (service actionExecutorTestConversationService) DeleteConversation(string) error {
	panic("unexpected DeleteConversation call")
}

func (service actionExecutorTestConversationService) UpdateConversation(
	string,
	services.TChatConversation,
	bool,
) error {
	panic("unexpected UpdateConversation call")
}

func (service actionExecutorTestConversationService) GetConversation(string) (services.TChatConversation, error) {
	if service.getErr != nil {
		return nil, service.getErr
	}

	return service.conversation, nil
}

func (service actionExecutorTestConversationService) CreateWithMigration(
	services.MigrateConversationParams,
) (services.TChatConversation, error) {
	panic("unexpected CreateWithMigration call")
}

func (service actionExecutorTestConversationService) ListAllConversations() ([]services.TChatConversation, error) {
	panic("unexpected ListAllConversations call")
}

func (service actionExecutorTestConversationService) GetConversationsByCronJob(
	string,
) ([]services.TChatConversation, error) {
	panic("unexpected GetConversationsByCronJob call")
}

func TestActionExecutorResolveConversationWorkspaceReadsConversationExtra(t *testing.T) {
	previousService := services.ConversationServiceSingleton
	previousErr := services.ConversationServiceSingletonInitError
	t.Cleanup(func() {
		services.ConversationServiceSingleton = previousService
		services.ConversationServiceSingletonInitError = previousErr
	})

	services.ConversationServiceSingleton = actionExecutorTestConversationService{
		conversation: services.TChatConversation{
			"extra": map[string]any{
				"workspace": "/tmp/action-executor-workspace",
			},
		},
	}
	services.ConversationServiceSingletonInitError = nil

	workspace, err := actionExecutorResolveConversationWorkspace("conv-1")
	if err != nil {
		t.Fatalf("actionExecutorResolveConversationWorkspace returned error: %v", err)
	}
	if workspace != "/tmp/action-executor-workspace" {
		t.Fatalf("unexpected workspace: %q", workspace)
	}
}

func TestActionExecutorResolveConversationWorkspaceReturnsInitError(t *testing.T) {
	previousService := services.ConversationServiceSingleton
	previousErr := services.ConversationServiceSingletonInitError
	t.Cleanup(func() {
		services.ConversationServiceSingleton = previousService
		services.ConversationServiceSingletonInitError = previousErr
	})

	expectedErr := errors.New("conversation service init failed")
	services.ConversationServiceSingleton = nil
	services.ConversationServiceSingletonInitError = expectedErr

	_, err := actionExecutorResolveConversationWorkspace("conv-2")
	if !errors.Is(err, expectedErr) {
		t.Fatalf("expected init error %v, got %v", expectedErr, err)
	}
}
