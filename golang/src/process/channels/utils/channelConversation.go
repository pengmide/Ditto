/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package channelutils

import (
	"strings"

	commontypes "ditto-golang/src/common/types"
	channels "ditto-golang/src/process/channels"
)

// WeixinFileSendSkill mirrors the TS weixin file send skill constant.
const WeixinFileSendSkill = "weixin-file-send"

// BuildChannelConversationExtraArgs mirrors the TS function arguments.
type BuildChannelConversationExtraArgs struct {
	Platform      channels.PluginType `json:"platform"`
	Backend       string              `json:"backend"`
	CustomAgentID *string             `json:"customAgentId,omitempty"`
	AgentName     *string             `json:"agentName,omitempty"`
}

// GetChannelEnabledSkills returns channel-enabled skills for the given platform.
func GetChannelEnabledSkills(platform channels.PluginType) []string {
	if platform == channels.PluginTypeWeixin {
		return []string{WeixinFileSendSkill}
	}

	return nil
}

// BuildChannelConversationExtra builds the conversation extra payload for channels.
func BuildChannelConversationExtra(args BuildChannelConversationExtraArgs) map[string]any {
	enabledSkills := GetChannelEnabledSkills(args.Platform)

	if args.Backend == string(commontypes.AcpBackendGemini) ||
		args.Backend == string(commontypes.AcpBackendCodex) ||
		args.Backend == string(commontypes.AcpBackendOpenClawGateway) {
		if enabledSkills != nil {
			return map[string]any{
				"enabledSkills": enabledSkills,
			}
		}

		return map[string]any{}
	}

	result := map[string]any{
		"backend": commontypes.AcpBackend(args.Backend),
	}

	if args.CustomAgentID != nil && strings.TrimSpace(*args.CustomAgentID) != "" {
		result["customAgentId"] = *args.CustomAgentID
	}

	if args.AgentName != nil && strings.TrimSpace(*args.AgentName) != "" {
		result["agentName"] = *args.AgentName
	}

	if enabledSkills != nil {
		result["enabledSkills"] = enabledSkills
	}

	return result
}
