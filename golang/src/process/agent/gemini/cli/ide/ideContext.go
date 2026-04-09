/**
 * @license
 * Copyright 2025 Google LLC
 * SPDX-License-Identifier: Apache-2.0
 */

package ide

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

const (
	jsonRPCVersion         = "2.0"
	methodIdeContextUpdate = "ide/contextUpdate"
	methodIdeDiffAccepted  = "ide/diffAccepted"
	methodIdeDiffClosed    = "ide/diffClosed"
	contentTypeText        = "text"
)

// Cursor mirrors the optional file cursor payload from the IDE.
type Cursor struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// FileCursor preserves a named export equivalent for the nested cursor shape.
type FileCursor = Cursor

// File mirrors the IDE file context schema.
type File struct {
	Path         string  `json:"path"`
	Timestamp    int64   `json:"timestamp"`
	IsActive     *bool   `json:"isActive,omitempty"`
	SelectedText *string `json:"selectedText,omitempty"`
	Cursor       *Cursor `json:"cursor,omitempty"`
}

// Validate mirrors the zod constraints from FileSchema.
func (f *File) Validate() error {
	return ValidateFile(f)
}

// ValidateFile mirrors the zod constraints from FileSchema.
func ValidateFile(f *File) error {
	if f == nil {
		return errors.New("file is required")
	}

	if f.Path == "" {
		return errors.New("path is required")
	}

	return nil
}

// WorkspaceState mirrors the IDE workspace payload.
type WorkspaceState struct {
	OpenFiles []File `json:"openFiles,omitempty"`
}

// IdeWorkspaceState preserves a named export equivalent for the nested workspace shape.
type IdeWorkspaceState = WorkspaceState

// IdeContext mirrors the IDE context schema.
type IdeContext struct {
	WorkspaceState *WorkspaceState `json:"workspaceState,omitempty"`
}

// Validate mirrors the zod constraints from IdeContextSchema.
func (c *IdeContext) Validate() error {
	return ValidateIdeContext(c)
}

// ValidateIdeContext mirrors the zod constraints from IdeContextSchema.
func ValidateIdeContext(c *IdeContext) error {
	if c == nil {
		return errors.New("ide context is required")
	}

	if c.WorkspaceState == nil {
		return nil
	}

	for index := range c.WorkspaceState.OpenFiles {
		if err := c.WorkspaceState.OpenFiles[index].Validate(); err != nil {
			return fmt.Errorf("workspaceState.openFiles[%d]: %w", index, err)
		}
	}

	return nil
}

// IdeContextNotification mirrors the ide/contextUpdate notification payload.
type IdeContextNotification struct {
	JSONRPC string     `json:"jsonrpc"`
	Method  string     `json:"method"`
	Params  IdeContext `json:"params"`
}

// Validate mirrors the zod constraints from IdeContextNotificationSchema.
func (n *IdeContextNotification) Validate() error {
	return ValidateIdeContextNotification(n)
}

// ValidateIdeContextNotification mirrors the zod constraints from IdeContextNotificationSchema.
func ValidateIdeContextNotification(n *IdeContextNotification) error {
	if n == nil {
		return errors.New("ide context notification is required")
	}

	if n.JSONRPC != jsonRPCVersion {
		return fmt.Errorf("jsonrpc must be %q", jsonRPCVersion)
	}

	if n.Method != methodIdeContextUpdate {
		return fmt.Errorf("method must be %q", methodIdeContextUpdate)
	}

	if err := n.Params.Validate(); err != nil {
		return fmt.Errorf("params: %w", err)
	}

	return nil
}

// IdeDiffAcceptedParams mirrors the accepted diff params schema.
type IdeDiffAcceptedParams struct {
	FilePath string `json:"filePath"`
	Content  string `json:"content"`
}

// IdeDiffAcceptedNotification mirrors the ide/diffAccepted notification payload.
type IdeDiffAcceptedNotification struct {
	JSONRPC string                `json:"jsonrpc"`
	Method  string                `json:"method"`
	Params  IdeDiffAcceptedParams `json:"params"`
}

// Validate mirrors the zod constraints from IdeDiffAcceptedNotificationSchema.
func (n *IdeDiffAcceptedNotification) Validate() error {
	return ValidateIdeDiffAcceptedNotification(n)
}

// ValidateIdeDiffAcceptedNotification mirrors the zod constraints from IdeDiffAcceptedNotificationSchema.
func ValidateIdeDiffAcceptedNotification(n *IdeDiffAcceptedNotification) error {
	if n == nil {
		return errors.New("ide diff accepted notification is required")
	}

	if n.JSONRPC != jsonRPCVersion {
		return fmt.Errorf("jsonrpc must be %q", jsonRPCVersion)
	}

	if n.Method != methodIdeDiffAccepted {
		return fmt.Errorf("method must be %q", methodIdeDiffAccepted)
	}

	if n.Params.FilePath == "" {
		return errors.New("params.filePath is required")
	}

	return nil
}

// IdeDiffClosedParams mirrors the closed diff params schema.
type IdeDiffClosedParams struct {
	FilePath string  `json:"filePath"`
	Content  *string `json:"content,omitempty"`
}

// IdeDiffClosedNotification mirrors the ide/diffClosed notification payload.
type IdeDiffClosedNotification struct {
	JSONRPC string              `json:"jsonrpc"`
	Method  string              `json:"method"`
	Params  IdeDiffClosedParams `json:"params"`
}

// Validate mirrors the zod constraints from IdeDiffClosedNotificationSchema.
func (n *IdeDiffClosedNotification) Validate() error {
	return ValidateIdeDiffClosedNotification(n)
}

// ValidateIdeDiffClosedNotification mirrors the zod constraints from IdeDiffClosedNotificationSchema.
func ValidateIdeDiffClosedNotification(n *IdeDiffClosedNotification) error {
	if n == nil {
		return errors.New("ide diff closed notification is required")
	}

	if n.JSONRPC != jsonRPCVersion {
		return fmt.Errorf("jsonrpc must be %q", jsonRPCVersion)
	}

	if n.Method != methodIdeDiffClosed {
		return fmt.Errorf("method must be %q", methodIdeDiffClosed)
	}

	if n.Params.FilePath == "" {
		return errors.New("params.filePath is required")
	}

	return nil
}

type closeDiffResponseEnvelope struct {
	Content []closeDiffResponseTextPart `json:"content"`
}

type closeDiffResponseTextPart struct {
	Text string `json:"text"`
	Type string `json:"type"`
}

// CloseDiffResponse mirrors the transformed output of CloseDiffResponseSchema.
type CloseDiffResponse struct {
	Content *string `json:"content,omitempty"`
}

// ParseCloseDiffResponse mirrors the CloseDiffResponseSchema transform logic.
func ParseCloseDiffResponse(data []byte) (*CloseDiffResponse, error) {
	var envelope closeDiffResponseEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, err
	}

	if len(envelope.Content) == 0 {
		return nil, errors.New("content must contain at least 1 item")
	}

	first := envelope.Content[0]
	if first.Type != contentTypeText {
		return nil, fmt.Errorf("content[0].type must be %q", contentTypeText)
	}

	trimmedText := strings.TrimSpace(first.Text)
	if trimmedText == "" {
		return nil, errors.New("invalid JSON in text content")
	}

	if trimmedText[0] != '{' {
		return nil, errors.New("invalid JSON in text content")
	}

	var inner CloseDiffResponse
	if err := json.Unmarshal([]byte(first.Text), &inner); err != nil {
		return nil, errors.New("invalid JSON in text content")
	}

	return &inner, nil
}

// DiffUpdateResult mirrors the TypeScript union type.
type DiffUpdateResult struct {
	Status  string  `json:"status"`
	Content *string `json:"content,omitempty"`
}

// NewAcceptedDiffUpdateResult creates the accepted union branch.
func NewAcceptedDiffUpdateResult(content *string) DiffUpdateResult {
	return DiffUpdateResult{
		Status:  "accepted",
		Content: content,
	}
}

// NewRejectedDiffUpdateResult creates the rejected union branch.
func NewRejectedDiffUpdateResult() DiffUpdateResult {
	return DiffUpdateResult{
		Status:  "rejected",
		Content: nil,
	}
}

// IdeContextSubscriber mirrors the subscriber callback signature.
type IdeContextSubscriber func(ideContext *IdeContext)

// IdeContextStore mirrors createIdeContextStore().
type IdeContextStore struct {
	mu            sync.RWMutex
	ideContext    *IdeContext
	subscribers   map[int]IdeContextSubscriber
	nextSubscript int
}

// NewIdeContextStore creates a new isolated IDE context store.
func NewIdeContextStore() *IdeContextStore {
	return &IdeContextStore{
		subscribers: make(map[int]IdeContextSubscriber),
	}
}

// CreateIdeContextStore mirrors createIdeContextStore() from the TS source.
func CreateIdeContextStore() *IdeContextStore {
	return NewIdeContextStore()
}

// SetIdeContext stores the latest IDE context and notifies subscribers.
func (s *IdeContextStore) SetIdeContext(newIdeContext IdeContext) {
	if s == nil {
		return
	}

	s.mu.Lock()
	s.ideContext = cloneIdeContext(&newIdeContext)
	state := cloneIdeContext(s.ideContext)
	subscribers := s.copySubscribersLocked()
	s.mu.Unlock()

	notifyIdeContextSubscribers(subscribers, state)
}

// GetIdeContext returns the latest IDE context, or nil when absent.
func (s *IdeContextStore) GetIdeContext() *IdeContext {
	if s == nil {
		return nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	return cloneIdeContext(s.ideContext)
}

// SubscribeToIdeContext registers a subscriber and returns an unsubscribe func.
func (s *IdeContextStore) SubscribeToIdeContext(subscriber IdeContextSubscriber) func() {
	if s == nil || subscriber == nil {
		return func() {}
	}

	s.mu.Lock()
	subscriptionID := s.nextSubscript
	s.nextSubscript++
	s.subscribers[subscriptionID] = subscriber
	s.mu.Unlock()

	return func() {
		s.mu.Lock()
		delete(s.subscribers, subscriptionID)
		s.mu.Unlock()
	}
}

// ClearIdeContext removes the IDE context and notifies subscribers.
func (s *IdeContextStore) ClearIdeContext() {
	if s == nil {
		return
	}

	s.mu.Lock()
	s.ideContext = nil
	subscribers := s.copySubscribersLocked()
	s.mu.Unlock()

	notifyIdeContextSubscribers(subscribers, nil)
}

func (s *IdeContextStore) copySubscribersLocked() []IdeContextSubscriber {
	subscribers := make([]IdeContextSubscriber, 0, len(s.subscribers))
	for _, subscriber := range s.subscribers {
		subscribers = append(subscribers, subscriber)
	}

	return subscribers
}

func notifyIdeContextSubscribers(subscribers []IdeContextSubscriber, ideContext *IdeContext) {
	for _, subscriber := range subscribers {
		subscriber(cloneIdeContext(ideContext))
	}
}

func cloneIdeContext(source *IdeContext) *IdeContext {
	if source == nil {
		return nil
	}

	cloned := &IdeContext{}
	if source.WorkspaceState == nil {
		return cloned
	}

	clonedWorkspaceState := &WorkspaceState{}
	if len(source.WorkspaceState.OpenFiles) > 0 {
		clonedWorkspaceState.OpenFiles = make([]File, len(source.WorkspaceState.OpenFiles))
		for index := range source.WorkspaceState.OpenFiles {
			clonedWorkspaceState.OpenFiles[index] = cloneFile(source.WorkspaceState.OpenFiles[index])
		}
	}

	cloned.WorkspaceState = clonedWorkspaceState
	return cloned
}

func cloneFile(source File) File {
	cloned := File{
		Path:      source.Path,
		Timestamp: source.Timestamp,
	}

	if source.IsActive != nil {
		value := *source.IsActive
		cloned.IsActive = &value
	}

	if source.SelectedText != nil {
		value := *source.SelectedText
		cloned.SelectedText = &value
	}

	if source.Cursor != nil {
		cloned.Cursor = &Cursor{
			Line:      source.Cursor.Line,
			Character: source.Cursor.Character,
		}
	}

	return cloned
}

// DefaultIdeContext is the default shared IDE context store instance.
//
// The TS source exports this store as `ideContext`, but Go cannot export a
// package-level variable with the same identifier as the IdeContext type.
var DefaultIdeContext = CreateIdeContextStore()
