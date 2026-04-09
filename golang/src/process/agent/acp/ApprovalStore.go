/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package acp

import (
	"encoding/json"

	types "ditto-golang/src/common/types"
)

const acpApprovalOptionAllowAlways = "allow_always"

// AcpApprovalRawInput is the approval request payload subset relevant to cache keys.
type AcpApprovalRawInput struct {
	Command     string `json:"command,omitempty"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path,omitempty"`
	FilePath    string `json:"file_path,omitempty"`
}

// AcpApprovalKey is the normalized approval cache key.
type AcpApprovalKey struct {
	Kind     string               `json:"kind"`
	Title    string               `json:"title"`
	RawInput *AcpApprovalRawInput `json:"rawInput,omitempty"`
}

type serializedAcpApprovalRawInput struct {
	Command  string `json:"command,omitempty"`
	Path     string `json:"path,omitempty"`
	FilePath string `json:"file_path,omitempty"`
}

type serializedAcpApprovalKey struct {
	Kind     string                        `json:"kind"`
	Title    string                        `json:"title"`
	RawInput serializedAcpApprovalRawInput `json:"rawInput"`
}

// AcpApprovalStore caches ACP session approval decisions.
type AcpApprovalStore struct {
	approvals map[string]string
}

// Get returns the cached option id for a key, if present.
func (s *AcpApprovalStore) Get(key AcpApprovalKey) (string, bool) {
	if s == nil || s.approvals == nil {
		return "", false
	}

	serialized := serializeKey(key)
	value, ok := s.approvals[serialized]
	return value, ok
}

// Put stores allow_always approval decisions for the current session.
func (s *AcpApprovalStore) Put(key AcpApprovalKey, optionID string) {
	if s == nil || optionID != acpApprovalOptionAllowAlways {
		return
	}

	s.ensureMap()
	serialized := serializeKey(key)
	s.approvals[serialized] = optionID
}

// IsApprovedForSession reports whether the key is cached as allow_always.
func (s *AcpApprovalStore) IsApprovedForSession(key AcpApprovalKey) bool {
	value, ok := s.Get(key)
	return ok && value == acpApprovalOptionAllowAlways
}

// Clear removes all cached approvals.
func (s *AcpApprovalStore) Clear() {
	if s == nil || s.approvals == nil {
		return
	}

	s.approvals = make(map[string]string)
}

// Size returns the number of cached approvals.
func (s *AcpApprovalStore) Size() int {
	if s == nil || s.approvals == nil {
		return 0
	}

	return len(s.approvals)
}

// CreateAcpApprovalKey converts an ACP permission tool call into a cache key.
func CreateAcpApprovalKey(toolCall types.AcpPermissionToolCall) AcpApprovalKey {
	var rawInput *AcpApprovalRawInput
	if toolCall.RawInput != nil {
		rawInput = &AcpApprovalRawInput{
			Command:     approvalStoreGetOptionalString(toolCall.RawInput, "command"),
			Description: approvalStoreGetOptionalString(toolCall.RawInput, "description"),
			Path:        approvalStoreGetOptionalString(toolCall.RawInput, "path"),
			FilePath:    approvalStoreGetOptionalString(toolCall.RawInput, "file_path"),
		}
	}

	return AcpApprovalKey{
		Kind:     defaultString(toolCall.Kind, "unknown"),
		Title:    defaultString(toolCall.Title, ""),
		RawInput: rawInput,
	}
}

func serializeKey(key AcpApprovalKey) string {
	normalizedInput := serializedAcpApprovalRawInput{}
	if key.RawInput != nil {
		// Only include operation-identifying fields so descriptions/metadata do not affect cache hits.
		if key.RawInput.Command != "" {
			normalizedInput.Command = key.RawInput.Command
		}
		if key.RawInput.Path != "" {
			normalizedInput.Path = key.RawInput.Path
		}
		if key.RawInput.FilePath != "" {
			normalizedInput.FilePath = key.RawInput.FilePath
		}
	}

	payload := serializedAcpApprovalKey{
		Kind:     defaultString(key.Kind, "unknown"),
		Title:    defaultString(key.Title, ""),
		RawInput: normalizedInput,
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return ""
	}

	return string(data)
}

func (s *AcpApprovalStore) ensureMap() {
	if s.approvals == nil {
		s.approvals = make(map[string]string)
	}
}

func approvalStoreGetOptionalString(input map[string]any, key string) string {
	value, ok := input[key]
	if !ok {
		return ""
	}

	stringValue, ok := value.(string)
	if !ok {
		return ""
	}

	return stringValue
}

func defaultString(value string, fallback string) string {
	if value == "" {
		return fallback
	}

	return value
}
