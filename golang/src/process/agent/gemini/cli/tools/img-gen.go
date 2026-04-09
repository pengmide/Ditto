/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package tools

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// This file mirrors src/process/agent/gemini/cli/tools/img-gen.ts.
//
// TODO(refactor-go): Replace the file-local placeholder types and hook
// variables below with direct Go mirrors of the corresponding
// @office-ai/aioncli-core and imageGenCore exports once they are available in
// this repository.

type TProviderWithModel map[string]any

type MessageBus any

type ToolResultDisplay any

type ToolCallConfirmationDetails any

type ToolLocation struct{}

type Kind string

const KindOther Kind = "Other"

type ToolErrorType string

const (
	ToolErrorTypeExecutionFailed ToolErrorType = "EXECUTION_FAILED"
)

type ToolResultError struct {
	Message string         `json:"message"`
	Type    *ToolErrorType `json:"type,omitempty"`
}

type ToolResult struct {
	LLMContent    string            `json:"llmContent"`
	ReturnDisplay ToolResultDisplay `json:"returnDisplay"`
	Error         *ToolResultError  `json:"error,omitempty"`
}

type Config interface {
	GetWorkingDir() string
	GetMessageBus() MessageBus
}

type AbortSignal interface {
	Aborted() bool
}

type BaseDeclarativeTool[TParams any, TResult any] struct {
	name             string
	displayName      string
	description      string
	kind             Kind
	parameterSchema  any
	messageBus       MessageBus
	isOutputMarkdown bool
	canUpdateOutput  bool
}

type BaseToolInvocation[TParams any, TResult any] struct {
	params          TParams
	messageBus      MessageBus
	toolName        *string
	toolDisplayName *string
}

type ImageGenerationExecutionResult struct {
	Success           bool    `json:"success"`
	Text              string  `json:"text"`
	Error             *string `json:"error,omitempty"`
	ImagePath         *string `json:"imagePath,omitempty"`
	RelativeImagePath *string `json:"relativeImagePath,omitempty"`
}

var imgGenExecuteImageGeneration = func(
	params ImageGenerationToolParams,
	imageGenerationModel TProviderWithModel,
	workspaceDir string,
	proxy *string,
	signal AbortSignal,
) (ImageGenerationExecutionResult, error) {
	_ = params
	_ = imageGenerationModel
	_ = workspaceDir
	_ = proxy
	_ = signal
	return ImageGenerationExecutionResult{
		Success: false,
		Text:    "TODO(refactor-go): executeImageGeneration is not wired yet.",
		Error:   stringPtr("TODO(refactor-go): executeImageGeneration is not wired yet."),
	}, nil
}

var imgGenSafeJSONParseStringArray = func(value string) ([]string, error) {
	var parsed []string
	if err := json.Unmarshal([]byte(value), &parsed); err != nil {
		return nil, err
	}
	return parsed, nil
}

var imgGenIsImageFile = func(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".tiff", ".tif", ".svg":
		return true
	default:
		return false
	}
}

var imgGenIsHTTPURL = func(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}
	return parsed.Scheme == "http" || parsed.Scheme == "https"
}

type ImageGenerationToolParams struct {
	Prompt    string `json:"prompt"`
	ImageURIs any    `json:"image_uris,omitempty"`
}

type ImageGenerationTool struct {
	BaseDeclarativeTool[ImageGenerationToolParams, ToolResult]
	config               Config
	imageGenerationModel TProviderWithModel
	proxy                *string
}

const ImageGenerationToolName = "aionui_image_generation"

func NewImageGenerationTool(
	config Config,
	imageGenerationModel TProviderWithModel,
	proxy *string,
) *ImageGenerationTool {
	var messageBus MessageBus
	if config != nil {
		messageBus = config.GetMessageBus()
	}

	return &ImageGenerationTool{
		BaseDeclarativeTool: BaseDeclarativeTool[ImageGenerationToolParams, ToolResult]{
			name:        ImageGenerationToolName,
			displayName: "ImageGeneration",
			description: `REQUIRED tool for generating or editing images. You MUST use this tool for ANY image generation request.

⚠️ CRITICAL: You (the AI assistant) CANNOT generate images directly. You MUST call this tool for:
- Creating/generating any new images from text descriptions
- Drawing, painting, or making any visual content
- Editing or modifying existing images

Primary Functions:
- Generate new images from English text descriptions
- Edit/modify existing images with English text prompts
- Analyze and describe existing images (alternative to built-in vision)

IMPORTANT: All prompts must be in English for optimal results.

When to Use (MANDATORY):
- User asks to "generate", "create", "draw", "make", "paint" an image -> MUST use this tool
- User asks for any visual content creation -> MUST use this tool
- User asks to edit or modify an image -> MUST use this tool
- User mentions @filename with image extensions (.jpg, .jpeg, .png, .gif, .webp, .bmp, .tiff, .svg)

Input Support:
- Multiple local file paths in array format: ["img1.jpg", "img2.png"]
- Multiple HTTP/HTTPS image URLs in array format
- Single or multiple @filename references (pass ALL filenames to image_uris array)
- Text prompts for generation or analysis

Output:
- Saves generated/processed images to workspace with timestamp naming
- Returns image path and AI description/analysis

IMPORTANT: When user provides multiple images (like @img1.jpg @img2.png), ALWAYS pass ALL images to the image_uris parameter as an array: ["img1.jpg", "img2.png"]`,
			kind: KindOther,
			parameterSchema: map[string]any{
				"type": "OBJECT",
				"properties": map[string]any{
					"prompt": map[string]any{
						"type": "STRING",
						"description": "The text prompt in English that must clearly specify the operation type: " +
							`"Generate image: [English description]" for creating new images, ` +
							`"Analyze image: [what to analyze in English]" for image recognition/analysis, or ` +
							`"Edit image: [modifications in English]" for image editing. Always start with the operation type and use English for the entire prompt.`,
					},
					"image_uris": map[string]any{
						"type":        "ARRAY",
						"description": `Optional: Array of paths to existing local image files or HTTP/HTTPS URLs to edit/modify. Examples: ["test.jpg", "https://example.com/img.png"]. When user uses @filename.ext format, always pass the filename (without @) to this array. For single image, use array format: ["test.jpg"]. Local files must actually exist on disk.`,
						"items": map[string]any{
							"type": "STRING",
						},
					},
				},
				"required": []string{"prompt"},
			},
			messageBus:       messageBus,
			isOutputMarkdown: true,
			canUpdateOutput:  false,
		},
		config:               config,
		imageGenerationModel: imageGenerationModel,
		proxy:                proxy,
	}
}

func (tool *ImageGenerationTool) Name() string {
	if tool == nil {
		return ""
	}
	return tool.name
}

func (tool *ImageGenerationTool) ValidateToolParams(params ImageGenerationToolParams) string {
	if strings.TrimSpace(params.Prompt) == "" {
		return "The 'prompt' parameter cannot be empty."
	}

	imageUris, ok := normalizeImageURIs(params.ImageURIs)
	if !ok || len(imageUris) == 0 {
		return ""
	}

	workspaceDir := ""
	if tool != nil && tool.config != nil {
		workspaceDir = tool.config.GetWorkingDir()
	}

	for index, rawImageURI := range imageUris {
		imageURI := strings.TrimSpace(rawImageURI)
		if imageURI == "" {
			return "Empty image URI at index " + intToString(index)
		}

		if imgGenIsHTTPURL(imageURI) {
			continue
		}

		actualImagePath := imageURI
		if !filepath.IsAbs(imageURI) {
			actualImagePath = filepath.Clean(filepath.Join(workspaceDir, imageURI))
		}

		if _, err := os.Stat(actualImagePath); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return "Image file does not exist: " + actualImagePath
			}
			return "Image file does not exist: " + actualImagePath
		}

		if !imgGenIsImageFile(actualImagePath) {
			return "File is not a supported image type: " + actualImagePath
		}
	}

	return ""
}

func (tool *ImageGenerationTool) CreateInvocation(
	params ImageGenerationToolParams,
	messageBus MessageBus,
	toolName *string,
	toolDisplayName *string,
) *ImageGenerationInvocation {
	return &ImageGenerationInvocation{
		BaseToolInvocation: BaseToolInvocation[ImageGenerationToolParams, ToolResult]{
			params:          params,
			messageBus:      messageBus,
			toolName:        toolName,
			toolDisplayName: toolDisplayName,
		},
		config:               tool.config,
		imageGenerationModel: tool.imageGenerationModel,
		proxy:                tool.proxy,
	}
}

func (tool *ImageGenerationTool) Build(params ImageGenerationToolParams) (*ImageGenerationInvocation, error) {
	if validationError := tool.ValidateToolParams(params); validationError != "" {
		return nil, errors.New(validationError)
	}
	return tool.CreateInvocation(params, tool.messageBus, nil, nil), nil
}

type ImageGenerationInvocation struct {
	BaseToolInvocation[ImageGenerationToolParams, ToolResult]
	config               Config
	imageGenerationModel TProviderWithModel
	proxy                *string
}

func (invocation *ImageGenerationInvocation) getImageUris() []string {
	if invocation == nil {
		return []string{}
	}
	imageUris, _ := normalizeImageURIs(invocation.params.ImageURIs)
	return imageUris
}

func (invocation *ImageGenerationInvocation) GetDescription() string {
	if invocation == nil {
		return ""
	}

	displayPrompt := invocation.params.Prompt
	if len(displayPrompt) > 100 {
		displayPrompt = displayPrompt[:97] + "..."
	}

	imageUris := invocation.getImageUris()
	if len(imageUris) > 0 {
		imageDisplay := ""
		if len(imageUris) == 1 {
			imageDisplay = `"` + imageUris[0] + `"`
		} else {
			imageDisplay = intToString(len(imageUris)) + " images"
		}
		return `Modifying ` + imageDisplay + ` with prompt: "` + displayPrompt + `"`
	}

	return `Generating image with prompt: "` + displayPrompt + `"`
}

func (invocation *ImageGenerationInvocation) ToolLocations() []ToolLocation {
	return []ToolLocation{}
}

func (invocation *ImageGenerationInvocation) ShouldConfirmExecute() (ToolCallConfirmationDetails, bool) {
	return nil, false
}

func (invocation *ImageGenerationInvocation) Execute(
	signal AbortSignal,
	updateOutput func(output string),
) (ToolResult, error) {
	if signal != nil && signal.Aborted() {
		return ToolResult{
			LLMContent:    "Image generation was cancelled by user before it could start.",
			ReturnDisplay: "Operation cancelled by user.",
		}, nil
	}

	if updateOutput != nil {
		updateOutput("Generating image...")
	}

	workspaceDir := ""
	if invocation != nil && invocation.config != nil {
		workspaceDir = invocation.config.GetWorkingDir()
	}

	result, err := imgGenExecuteImageGeneration(
		invocation.params,
		invocation.imageGenerationModel,
		workspaceDir,
		invocation.proxy,
		signal,
	)
	if err != nil {
		errorType := ToolErrorTypeExecutionFailed
		return ToolResult{
			LLMContent:    err.Error(),
			ReturnDisplay: err.Error(),
			Error: &ToolResultError{
				Message: err.Error(),
				Type:    &errorType,
			},
		}, nil
	}

	if !result.Success {
		message := result.Text
		if result.Error != nil && *result.Error != "" {
			message = *result.Error
		}
		errorType := ToolErrorTypeExecutionFailed
		return ToolResult{
			LLMContent:    result.Text,
			ReturnDisplay: result.Text,
			Error: &ToolResultError{
				Message: message,
				Type:    &errorType,
			},
		}, nil
	}

	if result.ImagePath != nil && result.RelativeImagePath != nil {
		return ToolResult{
			LLMContent: result.Text,
			ReturnDisplay: map[string]any{
				"img_url":       *result.ImagePath,
				"relative_path": *result.RelativeImagePath,
			},
		}, nil
	}

	return ToolResult{
		LLMContent:    result.Text,
		ReturnDisplay: result.Text,
	}, nil
}

func normalizeImageURIs(value any) ([]string, bool) {
	if value == nil {
		return []string{}, false
	}

	switch typed := value.(type) {
	case string:
		parsed, err := imgGenSafeJSONParseStringArray(typed)
		if err == nil && parsed != nil {
			return parsed, true
		}
		return []string{typed}, true
	case []string:
		return append([]string{}, typed...), true
	case []any:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			text, ok := item.(string)
			if !ok {
				return []string{}, false
			}
			result = append(result, text)
		}
		return result, true
	default:
		return []string{}, false
	}
}

func stringPtr(value string) *string {
	return &value
}

func intToString(value int) string {
	return strconv.Itoa(value)
}
