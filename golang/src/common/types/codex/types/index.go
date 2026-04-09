/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package types

// This file mirrors src/common/types/codex/types/index.ts.
// In Go, exported symbols from files in the same package are already available
// at the package level, so this index file only documents the aggregation role
// and exposes compatibility aliases where TS re-export naming differs.

// PERMISSION_DECISION_MAP preserves the TS index export name while delegating to
// the canonical Go variable declared in permissionTypes.go.
var PERMISSION_DECISION_MAP = PermissionDecisionMap
