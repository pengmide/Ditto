/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package main

import "fmt"

// src/types.d.ts contains ambient TypeScript module declarations. Go has no
// direct equivalent for `declare module`, so this file preserves only the
// parts that can be represented as compile-time-safe Go placeholders.
//
// TODO(refactor-go): wire concrete Go equivalents for:
// - @xterm/headless/lib-headless/xterm-headless.js
// - diff

// CookieParseOptions mirrors the `cookie` module augmentation declared in
// src/types.d.ts.
type CookieParseOptions struct {
	Decode func(value string) string `json:"-"`
}

// ParseCookie mirrors cookie.parse(cookieHeader, options?) from src/types.d.ts.
// The concrete cookie parser is intentionally left external to this file.
func ParseCookie(cookieHeader string, options *CookieParseOptions) (map[string]string, error) {
	_ = cookieHeader
	_ = options

	return nil, fmt.Errorf("TODO(refactor-go): wire cookie.Parse equivalent for golang/src/types.go")
}
