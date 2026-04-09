/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package chat

import (
	config "ditto-golang/src/common/config"
	commonTypes "ditto-golang/src/common/types"
)

type SideQuestionConversationType = config.ChatConversationType

type SideQuestionEligibilityTarget struct {
	Backend *commonTypes.AcpBackend      `json:"backend,omitempty"`
	Type    SideQuestionConversationType `json:"type"`
}

func IsSideQuestionSupported(target SideQuestionEligibilityTarget) bool {
	return target.Type == config.ChatConversationTypeAcp &&
		target.Backend != nil &&
		*target.Backend == commonTypes.AcpBackendClaude
}
