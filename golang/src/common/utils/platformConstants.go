/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

// NewAPIPlatformID mirrors src/common/utils/platformConstants.ts
// NEW_API_PLATFORM_ID.
const NewAPIPlatformID = "new-api"

// IsNewAPIPlatform mirrors src/common/utils/platformConstants.ts
// isNewApiPlatform().
func IsNewAPIPlatform(platform string) bool {
	return platform == NewAPIPlatformID
}
