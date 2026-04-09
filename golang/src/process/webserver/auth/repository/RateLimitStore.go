/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package repository

import (
	"strings"
	"time"
)

// RateLimitEntry mirrors src/process/webserver/auth/repository/RateLimitStore.ts.
type RateLimitEntry struct {
	Count     int   `json:"count"`
	ResetTime int64 `json:"resetTime"`
}

// RateLimitStore mirrors the TS in-memory rate limit store used by auth flows.
type RateLimitStore struct {
	store map[string]RateLimitEntry
}

// NewRateLimitStore creates a new in-memory rate limit store.
func NewRateLimitStore() *RateLimitStore {
	return &RateLimitStore{
		store: make(map[string]RateLimitEntry),
	}
}

// Get returns the rate limit entry for the given key.
func (s *RateLimitStore) Get(key string) (RateLimitEntry, bool) {
	if s == nil {
		return RateLimitEntry{}, false
	}

	entry, ok := s.store[key]
	return entry, ok
}

// Set stores the rate limit entry for the given key.
func (s *RateLimitStore) Set(key string, entry RateLimitEntry) {
	if s == nil {
		return
	}

	if s.store == nil {
		s.store = make(map[string]RateLimitEntry)
	}

	s.store[key] = entry
}

// Increment mirrors RateLimitStore.increment() from the TS source.
func (s *RateLimitStore) Increment(key string) {
	if s == nil {
		return
	}

	if s.store == nil {
		s.store = make(map[string]RateLimitEntry)
	}

	now := time.Now().UnixMilli()
	entry, ok := s.store[key]
	if !ok {
		s.store[key] = RateLimitEntry{
			Count:     1,
			ResetTime: now,
		}
		return
	}

	entry.Count++
	s.store[key] = entry
}

// GetCount mirrors RateLimitStore.getCount(). The windowMs parameter is kept
// for 1:1 parity with the TS signature and is intentionally unused here.
func (s *RateLimitStore) GetCount(key string, _windowMs int64) int {
	if s == nil {
		return 0
	}

	entry, ok := s.store[key]
	if !ok {
		return 0
	}

	now := time.Now().UnixMilli()
	if now > entry.ResetTime {
		delete(s.store, key)
		return 0
	}

	return entry.Count
}

// Reset removes the rate limit entry for the given key.
func (s *RateLimitStore) Reset(key string) {
	if s == nil {
		return
	}

	delete(s.store, key)
}

// ClearByIP mirrors RateLimitStore.clearByIp().
func (s *RateLimitStore) ClearByIP(ip string, action *string) {
	if s == nil {
		return
	}

	if action != nil {
		delete(s.store, "ratelimit:"+*action+":"+ip)
		return
	}

	for key := range s.store {
		if strings.HasSuffix(key, ":"+ip) {
			delete(s.store, key)
		}
	}
}

// Cleanup removes expired entries. The windowMs parameter is kept for 1:1
// parity with the TS signature and is intentionally unused here.
func (s *RateLimitStore) Cleanup(_windowMs int64) {
	if s == nil {
		return
	}

	now := time.Now().UnixMilli()
	for key, entry := range s.store {
		if now > entry.ResetTime {
			delete(s.store, key)
		}
	}
}
