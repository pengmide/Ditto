/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package types

// This file mirrors src/common/types/turndown-plugin-gfm.d.ts.
//
// The TS source is a declaration-only module augmentation for the external
// `turndown-plugin-gfm` package. The Go mirror keeps only the minimal type
// boundary and exported function names without implementing plugin behavior.

type TurndownService interface{}

// TODO(refactor-go): Wire the real turndown-plugin-gfm binding once a Go-side
// integration exists.
func GFM(service TurndownService) {
	_ = service
}

// TODO(refactor-go): Wire the real turndown-plugin-gfm binding once a Go-side
// integration exists.
func Strikethrough(service TurndownService) {
	_ = service
}

// TODO(refactor-go): Wire the real turndown-plugin-gfm binding once a Go-side
// integration exists.
func Tables(service TurndownService) {
	_ = service
}

// TODO(refactor-go): Wire the real turndown-plugin-gfm binding once a Go-side
// integration exists.
func TaskListItems(service TurndownService) {
	_ = service
}
