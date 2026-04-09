/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"fmt"

	codextypes "ditto-golang/src/common/types/codex/types"
)

/**
 * 基础权限选项配置
 * 提供四种标准的权限决策选项
 */
var basePermissionOptions = []codextypes.CodexPermissionOption{
	{
		OptionID:    "allow_once",
		Name:        "codex.permissions.allow_once",
		Kind:        codextypes.CodexPermissionOptionKindAllowOnce,
		Description: permissionUtilsStringPtr("codex.permissions.allow_once_desc"),
		Severity:    permissionUtilsSeverityPtr(codextypes.PermissionSeverityLow),
	},
	{
		OptionID:    "allow_always",
		Name:        "codex.permissions.allow_always",
		Kind:        codextypes.CodexPermissionOptionKindAllowAlways,
		Description: permissionUtilsStringPtr("codex.permissions.allow_always_desc"),
		Severity:    permissionUtilsSeverityPtr(codextypes.PermissionSeverityMedium),
	},
	{
		OptionID:    "reject_once",
		Name:        "codex.permissions.reject_once",
		Kind:        codextypes.CodexPermissionOptionKindRejectOnce,
		Description: permissionUtilsStringPtr("codex.permissions.reject_once_desc"),
		Severity:    permissionUtilsSeverityPtr(codextypes.PermissionSeverityLow),
	},
	{
		OptionID:    "reject_always",
		Name:        "codex.permissions.reject_always",
		Kind:        codextypes.CodexPermissionOptionKindRejectAlways,
		Description: permissionUtilsStringPtr("codex.permissions.reject_always_desc"),
		Severity:    permissionUtilsSeverityPtr(codextypes.PermissionSeverityHigh),
	},
}

/**
 * 权限配置接口
 */
type permissionConfig struct {
	TitleKey       string
	DescriptionKey string
	Icon           string
	Severity       codextypes.PermissionSeverity
	Options        []codextypes.CodexPermissionOption
}

type PermissionDisplayInfo struct {
	TitleKey       string                        `json:"titleKey"`
	DescriptionKey string                        `json:"descriptionKey"`
	Icon           string                        `json:"icon"`
	Severity       codextypes.PermissionSeverity `json:"severity"`
}

/**
 * 预定义的权限配置
 * 为不同类型的权限请求提供标准化配置
 */
var permissionConfigs = map[codextypes.PermissionType]permissionConfig{
	codextypes.PermissionTypeCommandExecution: {
		TitleKey:       "codex.permissions.titles.command_execution",
		DescriptionKey: "codex.permissions.descriptions.command_execution",
		Icon:           "⚡",
		Severity:       codextypes.PermissionSeverityHigh,
		Options:        createPermissionOptions(codextypes.PermissionTypeCommandExecution),
	},
	codextypes.PermissionTypeFileWrite: {
		TitleKey:       "codex.permissions.titles.file_write",
		DescriptionKey: "codex.permissions.descriptions.file_write",
		Icon:           "📝",
		Severity:       codextypes.PermissionSeverityMedium,
		Options:        createPermissionOptions(codextypes.PermissionTypeFileWrite),
	},
	codextypes.PermissionTypeFileRead: {
		TitleKey:       "codex.permissions.titles.file_read",
		DescriptionKey: "codex.permissions.descriptions.file_read",
		Icon:           "📖",
		Severity:       codextypes.PermissionSeverityLow,
		Options:        createPermissionOptions(codextypes.PermissionTypeFileRead),
	},
}

/**
 * 创建特定权限类型的选项
 * 为每个选项生成类型特定的描述键
 */
func createPermissionOptions(permissionType codextypes.PermissionType) []codextypes.CodexPermissionOption {
	options := make([]codextypes.CodexPermissionOption, 0, len(basePermissionOptions))

	for _, option := range basePermissionOptions {
		cloned := option
		cloned.Description = permissionUtilsStringPtr(
			fmt.Sprintf("codex.permissions.%s.%s_desc", permissionType, option.OptionID),
		)
		options = append(options, cloned)
	}

	return options
}

/**
 * 获取权限配置
 */
func getPermissionConfig(permissionType codextypes.PermissionType) permissionConfig {
	return permissionConfigs[permissionType]
}

/**
 * 根据权限类型创建选项
 * 工厂函数，简化权限选项的创建
 */
func CreatePermissionOptionsForType(permissionType codextypes.PermissionType) []codextypes.CodexPermissionOption {
	config := getPermissionConfig(permissionType)

	options := make([]codextypes.CodexPermissionOption, len(config.Options))
	copy(options, config.Options)
	return options
}

/**
 * 将UI选项决策转换为后端决策
 */
func MapPermissionDecision(optionID codextypes.CodexPermissionOptionKind) string {
	if decision, exists := codextypes.PERMISSION_DECISION_MAP[optionID]; exists {
		return string(decision)
	}

	return "denied"
}

/**
 * 获取权限类型的显示信息
 */
func GetPermissionDisplayInfo(permissionType codextypes.PermissionType) PermissionDisplayInfo {
	config := getPermissionConfig(permissionType)

	return PermissionDisplayInfo{
		TitleKey:       config.TitleKey,
		DescriptionKey: config.DescriptionKey,
		Icon:           config.Icon,
		Severity:       config.Severity,
	}
}

func permissionUtilsStringPtr(value string) *string {
	return &value
}

func permissionUtilsSeverityPtr(value codextypes.PermissionSeverity) *codextypes.PermissionSeverity {
	return &value
}
