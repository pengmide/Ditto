/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package acp

import types "ditto-golang/src/common/types"

type AcpModelInfoSummary struct {
	Source              *types.AcpModelInfoSource `json:"source"`
	CurrentModelID      *string                   `json:"currentModelId"`
	CurrentModelLabel   *string                   `json:"currentModelLabel"`
	AvailableModelCount int                       `json:"availableModelCount"`
	CanSwitch           bool                      `json:"canSwitch"`
	SampleModelIDs      []string                  `json:"sampleModelIds"`
}

func BuildAcpModelInfo(configOptions []types.AcpSessionConfigOption, models *types.AcpSessionModels) *types.AcpModelInfo {
	modelOption := findModelConfigOption(configOptions)
	if modelOption != nil && modelOption.Type == types.AcpSessionConfigOptionTypeSelect && modelOption.Options != nil {
		activeValue := firstNonEmptyStringPtr(modelOption.CurrentValue, modelOption.SelectedValue)
		return &types.AcpModelInfo{
			CurrentModelID:    activeValue,
			CurrentModelLabel: findConfigOptionLabel(modelOption.Options, activeValue),
			AvailableModels:   buildConfigOptionModels(modelOption.Options),
			CanSwitch:         len(modelOption.Options) > 1,
			Source:            types.AcpModelInfoSourceConfigOption,
			ConfigOptionID:    modelOption.ID,
		}
	}

	if models != nil {
		available := models.AvailableModels
		return &types.AcpModelInfo{
			CurrentModelID:    modelInfoStringPtrOrNil(models.CurrentModelID),
			CurrentModelLabel: findModelNameLabel(available, models.CurrentModelID),
			AvailableModels:   buildAvailableModels(available),
			CanSwitch:         len(available) > 1,
			Source:            types.AcpModelInfoSourceModels,
		}
	}

	return nil
}

func SummarizeAcpModelInfo(modelInfo *types.AcpModelInfo) AcpModelInfoSummary {
	if modelInfo == nil {
		return AcpModelInfoSummary{
			SampleModelIDs: []string{},
		}
	}

	return AcpModelInfoSummary{
		Source:              modelInfoSourcePtrOrNil(modelInfo.Source),
		CurrentModelID:      modelInfoStringPtrOrNil(modelInfoDerefString(modelInfo.CurrentModelID)),
		CurrentModelLabel:   modelInfoStringPtrOrNil(modelInfoDerefString(modelInfo.CurrentModelLabel)),
		AvailableModelCount: len(modelInfo.AvailableModels),
		CanSwitch:           modelInfo.CanSwitch,
		SampleModelIDs:      sampleModelIDs(modelInfo.AvailableModels, 8),
	}
}

func findModelConfigOption(configOptions []types.AcpSessionConfigOption) *types.AcpSessionConfigOption {
	for index := range configOptions {
		if configOptions[index].Category == "model" {
			return &configOptions[index]
		}
	}

	return nil
}

func firstNonEmptyStringPtr(values ...string) *string {
	for _, value := range values {
		if value != "" {
			return modelInfoStringPtr(value)
		}
	}

	return nil
}

func findConfigOptionLabel(options []types.AcpConfigSelectOption, activeValue *string) *string {
	if activeValue == nil {
		return nil
	}

	for _, option := range options {
		if option.Value != *activeValue {
			continue
		}

		if option.Name != "" {
			return modelInfoStringPtr(option.Name)
		}

		if option.Label != "" {
			return modelInfoStringPtr(option.Label)
		}
	}

	return modelInfoStringPtr(*activeValue)
}

func buildConfigOptionModels(options []types.AcpConfigSelectOption) []types.AcpModelOption {
	models := make([]types.AcpModelOption, 0, len(options))

	for _, option := range options {
		models = append(models, types.AcpModelOption{
			ID:    option.Value,
			Label: firstNonEmptyString(option.Name, option.Label, option.Value),
		})
	}

	return models
}

func findModelNameLabel(models []types.AcpAvailableModel, currentModelID string) *string {
	for _, model := range models {
		if getAvailableModelID(model) != currentModelID {
			continue
		}

		if model.Name != "" {
			return modelInfoStringPtr(model.Name)
		}

		break
	}

	return modelInfoStringPtrOrNil(currentModelID)
}

func buildAvailableModels(models []types.AcpAvailableModel) []types.AcpModelOption {
	available := make([]types.AcpModelOption, 0, len(models))

	for _, model := range models {
		modelID := getAvailableModelID(model)
		available = append(available, types.AcpModelOption{
			ID:    modelID,
			Label: firstNonEmptyString(model.Name, modelID),
		})
	}

	return available
}

func getAvailableModelID(model types.AcpAvailableModel) string {
	return firstNonEmptyString(model.ID, model.ModelID)
}

func sampleModelIDs(models []types.AcpModelOption, limit int) []string {
	if limit <= 0 || len(models) == 0 {
		return []string{}
	}

	if len(models) < limit {
		limit = len(models)
	}

	sample := make([]string, 0, limit)
	for _, model := range models[:limit] {
		sample = append(sample, model.ID)
	}

	return sample
}

func modelInfoSourcePtrOrNil(source types.AcpModelInfoSource) *types.AcpModelInfoSource {
	if source == "" {
		return nil
	}

	return &source
}

func modelInfoStringPtrOrNil(value string) *string {
	if value == "" {
		return nil
	}

	return modelInfoStringPtr(value)
}

func modelInfoStringPtr(value string) *string {
	return &value
}

func modelInfoDerefString(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}

	return ""
}
