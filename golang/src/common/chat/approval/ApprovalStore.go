/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package approval

import "encoding/json"

// IApprovalKey is the common approval key shape for permission memory.
// It is shared by Gemini, ACP, and Codex-style approval flows.
type IApprovalKey struct {
	// Action is the operation type: exec, edit, read, info, etc.
	Action string `json:"action"`
	// Identifier is an optional sub-type identifier, such as a command name or tool name.
	Identifier *string `json:"identifier,omitempty"`
}

// GetAction returns the operation type for the approval key.
func (key IApprovalKey) GetAction() string {
	return key.Action
}

// GetIdentifier returns the optional approval sub-identifier.
func (key IApprovalKey) GetIdentifier() *string {
	return key.Identifier
}

// ApprovalKey is the generic constraint used by BaseApprovalStore.
// Custom approval keys in other packages should implement these accessors.
type ApprovalKey interface {
	GetAction() string
	GetIdentifier() *string
}

// IApprovalStore is the common approval store interface.
// It keeps session-level "always allow" decisions in memory.
type IApprovalStore[K ApprovalKey] interface {
	IsApproved(key K) bool
	Approve(key K)
	Clear()
	Size() int
}

type serializedApprovalKey struct {
	Action     string `json:"action"`
	Identifier string `json:"identifier"`
}

// BaseApprovalStore is the default approval store implementation.
// It uses a serialized key string as the map key for approval memory.
type BaseApprovalStore[K ApprovalKey] struct {
	approvals map[string]bool
}

// SerializeKey serializes a key for map storage.
// The default implementation mirrors the TS JSON.stringify payload:
// { action, identifier: key.identifier || ” }.
func (store *BaseApprovalStore[K]) SerializeKey(key K) string {
	return serializeApprovalKey(key)
}

func serializeApprovalKey(key ApprovalKey) string {
	payload := serializedApprovalKey{
		Action: key.GetAction(),
	}

	if identifier := key.GetIdentifier(); identifier != nil {
		payload.Identifier = *identifier
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return ""
	}

	return string(data)
}

// IsApproved reports whether the given key has already been approved.
func (store *BaseApprovalStore[K]) IsApproved(key K) bool {
	if store == nil || store.approvals == nil {
		return false
	}

	return store.approvals[store.SerializeKey(key)]
}

// Approve stores an approval decision for the given key.
func (store *BaseApprovalStore[K]) Approve(key K) {
	if store == nil {
		return
	}

	store.ensureMap()
	store.approvals[store.SerializeKey(key)] = true
}

// Clear removes all cached approvals.
func (store *BaseApprovalStore[K]) Clear() {
	if store == nil || store.approvals == nil {
		return
	}

	clear(store.approvals)
}

// Size returns the number of cached approvals.
func (store *BaseApprovalStore[K]) Size() int {
	if store == nil || store.approvals == nil {
		return 0
	}

	return len(store.approvals)
}

// AllApproved reports whether every provided key has already been approved.
// It accepts the base IApprovalKey shape for parity with IPC-facing callers.
func (store *BaseApprovalStore[K]) AllApproved(keys []IApprovalKey) bool {
	if len(keys) == 0 || store == nil || store.approvals == nil {
		return false
	}

	for _, key := range keys {
		if !store.approvals[serializeApprovalKey(key)] {
			return false
		}
	}

	return true
}

// ApproveAll stores approval decisions for all provided keys.
// It accepts the base IApprovalKey shape for parity with IPC-facing callers.
func (store *BaseApprovalStore[K]) ApproveAll(keys []IApprovalKey) {
	if store == nil {
		return
	}

	store.ensureMap()

	for _, key := range keys {
		store.approvals[serializeApprovalKey(key)] = true
	}
}

func (store *BaseApprovalStore[K]) ensureMap() {
	if store.approvals == nil {
		store.approvals = make(map[string]bool)
	}
}
