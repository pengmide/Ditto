/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package chat

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	config "ditto-golang/src/common/config"
)

const apiTimeoutMS = 120000

var (
	imageGenDataURLPrefixPattern    = regexp.MustCompile(`^data:image\/[^;]+;base64,`)
	imageGenDataURLMimeTypePattern  = regexp.MustCompile(`^data:image\/([^;]+);base64,`)
	imageGenMarkdownDataURLPattern  = regexp.MustCompile(`!\[[^\]]*\]\((data:image\/[^;]+;base64,[^)]+)\)`)
	imageGenMarkdownFilePathPattern = regexp.MustCompile(
		`(?i)!\[[^\]]*\]\(([^)]+\.(?:jpg|jpeg|png|gif|webp|bmp|tiff|svg))\)`,
	)
)

type ImageGenParams struct {
	Prompt    string `json:"prompt"`
	ImageURIs any    `json:"image_uris,omitempty"`
}

type ImageGenResult struct {
	Success           bool    `json:"success"`
	Text              string  `json:"text"`
	ImagePath         *string `json:"imagePath,omitempty"`
	RelativeImagePath *string `json:"relativeImagePath,omitempty"`
	Error             *string `json:"error,omitempty"`
}

type ImageContentImageURL struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"`
}

type ImageContent struct {
	Type     string               `json:"type"`
	ImageURL ImageContentImageURL `json:"image_url"`
}

type chatCompletionContentPart struct {
	Type     string                `json:"type"`
	Text     string                `json:"text,omitempty"`
	ImageURL *ImageContentImageURL `json:"image_url,omitempty"`
}

type chatCompletionMessageParam struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type imageGenRotatingOptions struct {
	MaxRetries int `json:"maxRetries"`
	RetryDelay int `json:"retryDelay"`
}

type imageGenClientOptions struct {
	Proxy           *string                 `json:"proxy,omitempty"`
	RotatingOptions imageGenRotatingOptions `json:"rotatingOptions"`
}

type imageGenChatCompletionParams struct {
	Model    string                       `json:"model"`
	Messages []chatCompletionMessageParam `json:"messages"`
}

type imageGenChatCompletionOptions struct {
	TimeoutMS int         `json:"timeoutMs"`
	Cancelled func() bool `json:"-"`
}

type unifiedChatCompletionImage struct {
	Type     string `json:"type"`
	ImageURL struct {
		URL string `json:"url"`
	} `json:"image_url"`
}

type unifiedChatCompletionMessage struct {
	Role    string                       `json:"role"`
	Content string                       `json:"content"`
	Images  []unifiedChatCompletionImage `json:"images,omitempty"`
}

type unifiedChatCompletionChoice struct {
	Index        int                          `json:"index"`
	Message      unifiedChatCompletionMessage `json:"message"`
	FinishReason string                       `json:"finish_reason"`
}

type unifiedChatCompletionResponse struct {
	ID      string                        `json:"id"`
	Object  string                        `json:"object"`
	Created int64                         `json:"created"`
	Model   string                        `json:"model"`
	Choices []unifiedChatCompletionChoice `json:"choices"`
	Usage   map[string]json.RawMessage    `json:"usage,omitempty"`
}

type imageGenRotatingClient interface {
	CreateChatCompletion(
		params imageGenChatCompletionParams,
		options imageGenChatCompletionOptions,
	) (unifiedChatCompletionResponse, error)
}

type imageGenClientFactoryRuntime interface {
	CreateRotatingClient(
		provider config.TProviderWithModel,
		options imageGenClientOptions,
	) (imageGenRotatingClient, error)
}

// TODO(refactor-go): Wire this runtime from golang/src/common/api/ClientFactory.go
// and golang/src/common/api/RotatingApiClient.go once the Go API layer stops
// being empty placeholder files. This file intentionally keeps only the direct
// call surface it needs and does not provide a local fallback implementation.
var imageGenClientFactory imageGenClientFactoryRuntime

type processImageURIResult struct {
	index   int
	content *ImageContent
	err     error
}

func SafeJSONParse[T any](jsonString string, fallbackValue T) T {
	if jsonString == "" {
		return fallbackValue
	}

	var parsed T
	if err := json.Unmarshal([]byte(jsonString), &parsed); err == nil {
		return parsed
	}

	// TODO(refactor-go): Wire the Go equivalent of jsonrepair used by
	// src/common/chat/imageGenCore.ts before retrying the JSON parse here.
	log.Printf("[ImageGen] JSON parse failed: %s", truncateForLog(jsonString, 50))
	return fallbackValue
}

func IsImageFile(filePath string) bool {
	ext := strings.ToLower(filepath.Ext(filePath))
	return slices.Contains(config.ImageExtensions, ext)
}

func IsHTTPURL(value string) bool {
	return strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://")
}

func FileToBase64(filePath string) (string, error) {
	fileBuffer, err := os.ReadFile(filePath)
	if err != nil {
		errorMessage := err.Error()
		if os.IsNotExist(err) || strings.Contains(errorMessage, "no such file") {
			return "", fmt.Errorf("Image file not found: %s", filePath)
		}

		return "", fmt.Errorf("Failed to read image file: %s", errorMessage)
	}

	return base64.StdEncoding.EncodeToString(fileBuffer), nil
}

func GetImageMimeType(filePath string) string {
	ext := strings.ToLower(filepath.Ext(filePath))
	if mimeType, ok := config.MIMETypeMap[ext]; ok {
		return mimeType
	}

	return config.MIMETypeMap[config.DefaultImageExtension]
}

func GetFileExtensionFromDataURL(dataURL string) string {
	match := imageGenDataURLMimeTypePattern.FindStringSubmatch(dataURL)
	if len(match) > 1 && match[1] != "" {
		mimeType := strings.ToLower(match[1])
		if ext, ok := config.MIMEToExtMap[mimeType]; ok {
			return ext
		}
	}

	return config.DefaultImageExtension
}

func SaveGeneratedImage(base64Data string, workspaceDir string) (string, error) {
	timestamp := time.Now().UnixMilli()
	fileExtension := GetFileExtensionFromDataURL(base64Data)
	fileName := fmt.Sprintf("img-%d%s", timestamp, fileExtension)
	filePath := filepath.Join(workspaceDir, fileName)

	base64WithoutPrefix := imageGenDataURLPrefixPattern.ReplaceAllString(base64Data, "")
	imageBuffer, err := base64.StdEncoding.DecodeString(base64WithoutPrefix)
	if err != nil {
		saveErr := fmt.Errorf("Failed to save image: %s", err.Error())
		log.Printf("[ImageGen] Failed to save image file: %v", err)
		return "", saveErr
	}

	if err := os.WriteFile(filePath, imageBuffer, 0o644); err != nil {
		saveErr := fmt.Errorf("Failed to save image: %s", err.Error())
		log.Printf("[ImageGen] Failed to save image file: %v", err)
		return "", saveErr
	}

	return filePath, nil
}

func ProcessImageURI(imageURI string, workspaceDir string) (*ImageContent, error) {
	if IsHTTPURL(imageURI) {
		return &ImageContent{
			Type: "image_url",
			ImageURL: ImageContentImageURL{
				URL:    imageURI,
				Detail: "auto",
			},
		}, nil
	}

	processedURI := imageURI
	if strings.HasPrefix(imageURI, "@") {
		processedURI = imageURI[1:]
	}

	fullPath := processedURI
	if !filepath.IsAbs(processedURI) {
		fullPath = filepath.Join(workspaceDir, processedURI)
	}

	content, err := processLocalImageURI(fullPath)
	if err == nil {
		return content, nil
	}

	possiblePaths := uniqueStrings([]string{
		imageURI,
		filepath.Join(workspaceDir, imageURI),
	})
	errorMessage := err.Error()

	if strings.Contains(errorMessage, "Image file not found") ||
		strings.Contains(errorMessage, "not a supported image type") {
		return nil, err
	}

	return nil, fmt.Errorf(
		"Image file not found. Searched paths:\n%s\n\nPlease ensure the image file exists and has a valid image extension (.jpg, .png, .gif, .webp, etc.)",
		formatSearchedPaths(possiblePaths),
	)
}

func ExecuteImageGeneration(
	params ImageGenParams,
	provider config.TProviderWithModel,
	workspaceDir string,
	proxy *string,
	cancelled func() bool,
) ImageGenResult {
	if isCancelled(cancelled) {
		return cancelledImageGenResult()
	}

	imageUris := parseImageURIs(params.ImageURIs)
	hasImages := len(imageUris) > 0

	enhancedPrompt := fmt.Sprintf("Generate image: %s", params.Prompt)
	if hasImages {
		enhancedPrompt = fmt.Sprintf("Analyze/Edit image: %s", params.Prompt)
	}

	contentParts := []chatCompletionContentPart{
		{
			Type: "text",
			Text: enhancedPrompt,
		},
	}

	if hasImages {
		imageResults := processImageURIs(imageUris, workspaceDir)

		successful := make([]ImageContent, 0, len(imageResults))
		errors := make([]string, 0)

		for _, result := range imageResults {
			if result.err == nil && result.content != nil {
				successful = append(successful, *result.content)
				continue
			}

			errorMessage := "Unknown error"
			if result.err != nil {
				errorMessage = result.err.Error()
			}

			errors = append(errors, fmt.Sprintf("Image %d (%s): %s", result.index+1, imageUris[result.index], errorMessage))
		}

		for _, imageResult := range successful {
			imageCopy := imageResult
			contentParts = append(contentParts, chatCompletionContentPart{
				Type:     imageCopy.Type,
				ImageURL: &imageCopy.ImageURL,
			})
		}

		if len(successful) == 0 {
			errorMessage := strings.Join(errors, "\n")
			return ImageGenResult{
				Success: false,
				Text:    fmt.Sprintf("Error: Failed to process any images. Errors:\n%s", errorMessage),
				Error:   imageGenStringPtr(errorMessage),
			}
		}
	}

	messages := []chatCompletionMessageParam{
		{
			Role:    "user",
			Content: contentParts,
		},
	}

	if imageGenClientFactory == nil {
		err := fmt.Errorf(
			"TODO(refactor-go): wire common/api ClientFactory.CreateRotatingClient for src/common/chat/imageGenCore.ts",
		)
		log.Printf("[ImageGen] API call failed: %v", err)
		return errorImageGenResult(err)
	}

	rotatingClient, err := imageGenClientFactory.CreateRotatingClient(provider, imageGenClientOptions{
		Proxy: proxy,
		RotatingOptions: imageGenRotatingOptions{
			MaxRetries: 3,
			RetryDelay: 1000,
		},
	})
	if err != nil {
		if isCancelled(cancelled) {
			return cancelledImageGenResult()
		}

		log.Printf("[ImageGen] API call failed: %v", err)
		return errorImageGenResult(err)
	}

	completion, err := rotatingClient.CreateChatCompletion(
		imageGenChatCompletionParams{
			Model:    provider.UseModel,
			Messages: messages,
		},
		imageGenChatCompletionOptions{
			TimeoutMS: apiTimeoutMS,
			Cancelled: cancelled,
		},
	)
	if err != nil {
		if isCancelled(cancelled) {
			return cancelledImageGenResult()
		}

		log.Printf("[ImageGen] API call failed: %v", err)
		return errorImageGenResult(err)
	}

	if len(completion.Choices) == 0 {
		errorMessage := "No response"
		return ImageGenResult{
			Success: false,
			Text:    "No response from image generation API",
			Error:   &errorMessage,
		}
	}

	choice := completion.Choices[0]
	responseText := choice.Message.Content
	if responseText == "" {
		responseText = "Image generated successfully."
	}

	images := responseImagesToImageContents(choice.Message.Images)

	if len(images) == 0 && responseText != "" {
		images = extractImagesFromResponseText(responseText, workspaceDir)
	}

	if len(images) == 0 {
		warningMessage := fmt.Sprintf(
			"Image generation did not produce any images.\n\nModel response: %s\n\nTip: Make sure your image generation model supports this type of request. Current model: %s",
			responseText,
			provider.UseModel,
		)
		return ImageGenResult{
			Success: true,
			Text:    warningMessage,
		}
	}

	firstImage := images[0]
	if firstImage.Type == "image_url" && firstImage.ImageURL.URL != "" {
		imagePath, saveErr := SaveGeneratedImage(firstImage.ImageURL.URL, workspaceDir)
		if saveErr != nil {
			if isCancelled(cancelled) {
				return cancelledImageGenResult()
			}

			log.Printf("[ImageGen] API call failed: %v", saveErr)
			return errorImageGenResult(saveErr)
		}

		relativeImagePath, relErr := filepath.Rel(workspaceDir, imagePath)
		if relErr != nil {
			relativeImagePath = imagePath
		}

		return ImageGenResult{
			Success:           true,
			Text:              fmt.Sprintf("%s\n\nGenerated image saved to: %s", responseText, imagePath),
			ImagePath:         imageGenStringPtr(imagePath),
			RelativeImagePath: imageGenStringPtr(relativeImagePath),
		}
	}

	return ImageGenResult{
		Success: true,
		Text:    responseText,
	}
}

func parseImageURIs(rawImageURIs any) []string {
	switch value := rawImageURIs.(type) {
	case nil:
		return nil
	case string:
		parsed := SafeJSONParse[[]string](value, nil)
		if parsed != nil {
			return parsed
		}

		return []string{value}
	case []string:
		return slices.Clone(value)
	case []any:
		imageURIs := make([]string, 0, len(value))
		for _, item := range value {
			if uri, ok := item.(string); ok {
				imageURIs = append(imageURIs, uri)
			}
		}

		return imageURIs
	default:
		return nil
	}
}

func processImageURIs(imageURIs []string, workspaceDir string) []processImageURIResult {
	results := make([]processImageURIResult, len(imageURIs))
	var waitGroup sync.WaitGroup

	for index, uri := range imageURIs {
		waitGroup.Add(1)

		go func(index int, uri string) {
			defer waitGroup.Done()

			content, err := ProcessImageURI(uri, workspaceDir)
			results[index] = processImageURIResult{
				index:   index,
				content: content,
				err:     err,
			}
		}(index, uri)
	}

	waitGroup.Wait()
	return results
}

func processLocalImageURI(fullPath string) (*ImageContent, error) {
	if _, err := os.Stat(fullPath); err != nil {
		return nil, err
	}

	if !IsImageFile(fullPath) {
		return nil, fmt.Errorf("File is not a supported image type: %s", fullPath)
	}

	base64Data, err := FileToBase64(fullPath)
	if err != nil {
		return nil, err
	}

	mimeType := GetImageMimeType(fullPath)
	return &ImageContent{
		Type: "image_url",
		ImageURL: ImageContentImageURL{
			URL:    fmt.Sprintf("data:%s;base64,%s", mimeType, base64Data),
			Detail: "auto",
		},
	}, nil
}

func extractImagesFromResponseText(responseText string, workspaceDir string) []ImageContent {
	dataURLMatches := imageGenMarkdownDataURLPattern.FindAllStringSubmatch(responseText, -1)
	if len(dataURLMatches) > 0 {
		images := make([]ImageContent, 0, len(dataURLMatches))
		for _, match := range dataURLMatches {
			if len(match) < 2 || match[1] == "" {
				continue
			}

			images = append(images, ImageContent{
				Type: "image_url",
				ImageURL: ImageContentImageURL{
					URL: match[1],
				},
			})
		}

		return images
	}

	filePathMatches := imageGenMarkdownFilePathPattern.FindAllStringSubmatch(responseText, -1)
	if len(filePathMatches) == 0 {
		return nil
	}

	processedImages := make([]ImageContent, 0, len(filePathMatches))
	for _, match := range filePathMatches {
		if len(match) < 2 || match[1] == "" {
			continue
		}

		filePath := match[1]
		fullPath := filePath
		if !filepath.IsAbs(filePath) {
			fullPath = filepath.Join(workspaceDir, filePath)
		}

		if _, err := os.Stat(fullPath); err != nil {
			log.Printf("[ImageGen] Could not load image file: %s", filePath)
			continue
		}

		base64Data, err := FileToBase64(fullPath)
		if err != nil {
			log.Printf("[ImageGen] Could not load image file: %s", filePath)
			continue
		}

		mimeType := GetImageMimeType(fullPath)
		processedImages = append(processedImages, ImageContent{
			Type: "image_url",
			ImageURL: ImageContentImageURL{
				URL: fmt.Sprintf("data:%s;base64,%s", mimeType, base64Data),
			},
		})
	}

	if len(processedImages) == 0 {
		return nil
	}

	return processedImages
}

func responseImagesToImageContents(images []unifiedChatCompletionImage) []ImageContent {
	if len(images) == 0 {
		return nil
	}

	result := make([]ImageContent, 0, len(images))
	for _, image := range images {
		if image.Type != "image_url" || image.ImageURL.URL == "" {
			continue
		}

		result = append(result, ImageContent{
			Type: "image_url",
			ImageURL: ImageContentImageURL{
				URL: image.ImageURL.URL,
			},
		})
	}

	return result
}

func cancelledImageGenResult() ImageGenResult {
	errorMessage := "cancelled"
	return ImageGenResult{
		Success: false,
		Text:    "Image generation was cancelled.",
		Error:   &errorMessage,
	}
}

func errorImageGenResult(err error) ImageGenResult {
	errorMessage := err.Error()
	return ImageGenResult{
		Success: false,
		Text:    fmt.Sprintf("Error generating image: %s", errorMessage),
		Error:   &errorMessage,
	}
}

func isCancelled(cancelled func() bool) bool {
	return cancelled != nil && cancelled()
}

func truncateForLog(value string, maxLength int) string {
	if len(value) <= maxLength {
		return value
	}

	return value[:maxLength]
}

func uniqueStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))

	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}

		seen[value] = struct{}{}
		result = append(result, value)
	}

	return result
}

func formatSearchedPaths(paths []string) string {
	lines := make([]string, 0, len(paths))
	for _, path := range paths {
		lines = append(lines, fmt.Sprintf("- %s", path))
	}

	return strings.Join(lines, "\n")
}

func imageGenStringPtr(value string) *string {
	return &value
}
