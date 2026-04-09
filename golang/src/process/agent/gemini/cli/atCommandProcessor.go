/**
 * @license
 * Copyright 2025 Google LLC
 * SPDX-License-Identifier: Apache-2.0
 */

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

const (
	DEFAULT_MAX_LINES_TEXT_FILE = 2000
	MAX_LINE_LENGTH_TEXT_FILE   = 2000
)

// TODO(refactor-go): Replace the file-local placeholder types and hooks below
// with the direct Go mirrors of the corresponding @office-ai/aioncli-core
// exports and neighboring Gemini CLI files once they are available in this
// repository.

type PartUnion any
type PartListUnion []PartUnion

type TextPart struct {
	Text string `json:"text"`
}

type AbortSignal interface {
	Aborted() bool
}

type HandleAtCommandAddItem func(args ...any)

type HandleAtCommandParams struct {
	Query           string
	Config          AtCommandConfig
	AddItem         HandleAtCommandAddItem
	OnDebugMessage  func(message string)
	MessageID       int
	Signal          AbortSignal
	LazyFileLoading bool
}

type HandleAtCommandResult struct {
	ProcessedQuery PartListUnion `json:"processedQuery,omitempty"`
	ShouldProceed  bool          `json:"shouldProceed"`
}

type AtCommandPart struct {
	Type    string `json:"type"`
	Content string `json:"content"`
}

type IndividualToolCallDisplay struct {
	CallID              string `json:"callId"`
	Name                string `json:"name"`
	Description         string `json:"description"`
	Status              string `json:"status"`
	ResultDisplay       any    `json:"resultDisplay,omitempty"`
	ConfirmationDetails any    `json:"confirmationDetails,omitempty"`
}

type historyToolGroupItem struct {
	Type  string                      `json:"type"`
	Tools []IndividualToolCallDisplay `json:"tools"`
}

const (
	ToolCallStatusSuccess = "Success"
	ToolCallStatusError   = "Error"
)

type AtCommandIgnoreOptions struct {
	RespectGitIgnore    bool `json:"respectGitIgnore"`
	RespectGeminiIgnore bool `json:"respectGeminiIgnore"`
}

type AtCommandFileFilteringOptions struct {
	RespectGitIgnore    bool `json:"respectGitIgnore"`
	RespectGeminiIgnore bool `json:"respectGeminiIgnore"`
}

type AtCommandFileDiscoveryService interface {
	ShouldIgnoreFile(path string, options AtCommandIgnoreOptions) bool
}

type AtCommandWorkspaceContext interface {
	IsPathWithinWorkspace(path string) bool
	GetDirectories() []string
}

type AtCommandToolResult struct {
	LlmContent    any `json:"llmContent"`
	ReturnDisplay any `json:"returnDisplay,omitempty"`
}

type AtCommandToolInvocation interface {
	GetDescription() string
	Execute(signal AbortSignal) (AtCommandToolResult, error)
}

type AtCommandTool interface {
	DisplayName() string
	Build(args map[string]any) (AtCommandToolInvocation, error)
}

type AtCommandToolRegistry interface {
	GetTool(name string) AtCommandTool
}

type AtCommandConfig interface {
	GetFileService() AtCommandFileDiscoveryService
	GetFileFilteringOptions() AtCommandFileFilteringOptions
	GetToolRegistry() (AtCommandToolRegistry, error)
	GetWorkspaceContext() AtCommandWorkspaceContext
	GetEnableRecursiveFileSearch() bool
}

type atCommandNodeErrorLike interface {
	error
	Code() string
}

var atCommandGetErrorMessage = func(err any) string {
	switch value := err.(type) {
	case nil:
		return ""
	case error:
		return value.Error()
	case string:
		return value
	default:
		return fmt.Sprint(value)
	}
}

var atCommandIsNodeError = func(err error) bool {
	if err == nil {
		return false
	}
	var nodeErr atCommandNodeErrorLike
	return errors.As(err, &nodeErr)
}

var atCommandNodeErrorCode = func(err error) string {
	if err == nil {
		return ""
	}
	var nodeErr atCommandNodeErrorLike
	if errors.As(err, &nodeErr) {
		return nodeErr.Code()
	}
	return ""
}

var atCommandUnescapePath = func(raw string) string {
	if raw == "" {
		return raw
	}

	var builder strings.Builder
	builder.Grow(len(raw))
	for index := 0; index < len(raw); index++ {
		char := raw[index]
		if char == '\\' && index+1 < len(raw) {
			index++
			builder.WriteByte(raw[index])
			continue
		}
		builder.WriteByte(char)
	}
	return builder.String()
}

func truncateFileContent(content string) (string, bool) {
	lines := strings.Split(content, "\n")
	truncated := false

	truncatedLines := make([]string, 0, len(lines))
	for _, line := range lines {
		if len(line) > MAX_LINE_LENGTH_TEXT_FILE {
			truncated = true
			truncatedLines = append(truncatedLines, line[:MAX_LINE_LENGTH_TEXT_FILE]+"... [truncated]")
			continue
		}
		truncatedLines = append(truncatedLines, line)
	}

	if len(truncatedLines) > DEFAULT_MAX_LINES_TEXT_FILE {
		truncated = true
		result := append([]string{}, truncatedLines[:DEFAULT_MAX_LINES_TEXT_FILE]...)
		result = append(result, fmt.Sprintf("\n... [%d more lines truncated]", len(truncatedLines)-DEFAULT_MAX_LINES_TEXT_FILE))
		return strings.Join(result, "\n"), truncated
	}

	return strings.Join(truncatedLines, "\n"), truncated
}

func parseAllAtCommands(query string) []AtCommandPart {
	parts := make([]AtCommandPart, 0)
	currentIndex := 0

	for currentIndex < len(query) {
		atIndex := -1
		nextSearchIndex := currentIndex

		for nextSearchIndex < len(query) {
			if query[nextSearchIndex] == '@' && (nextSearchIndex == 0 || query[nextSearchIndex-1] != '\\') {
				atIndex = nextSearchIndex
				break
			}
			nextSearchIndex++
		}

		if atIndex == -1 {
			if currentIndex < len(query) {
				parts = append(parts, AtCommandPart{
					Type:    "text",
					Content: query[currentIndex:],
				})
			}
			break
		}

		if atIndex > currentIndex {
			parts = append(parts, AtCommandPart{
				Type:    "text",
				Content: query[currentIndex:atIndex],
			})
		}

		pathEndIndex := atIndex + 1
		inEscape := false
		for pathEndIndex < len(query) {
			char := query[pathEndIndex]
			if inEscape {
				inEscape = false
			} else if char == '\\' {
				inEscape = true
			} else if isAtPathTerminator(char) {
				break
			} else if char == '.' {
				nextChar := byte(0)
				if pathEndIndex+1 < len(query) {
					nextChar = query[pathEndIndex+1]
				}
				if nextChar == 0 || isWhitespace(nextChar) {
					break
				}
			}
			pathEndIndex++
		}

		rawAtPath := query[atIndex:pathEndIndex]
		atPath := atCommandUnescapePath(rawAtPath)
		parts = append(parts, AtCommandPart{
			Type:    "atPath",
			Content: atPath,
		})
		currentIndex = pathEndIndex
	}

	filtered := make([]AtCommandPart, 0, len(parts))
	for _, part := range parts {
		if part.Type == "text" && strings.TrimSpace(part.Content) == "" {
			continue
		}
		filtered = append(filtered, part)
	}
	return filtered
}

func HandleAtCommand(params HandleAtCommandParams) (HandleAtCommandResult, error) {
	commandParts := parseAllAtCommands(params.Query)
	atPathCommandParts := make([]AtCommandPart, 0)
	for _, part := range commandParts {
		if part.Type == "atPath" {
			atPathCommandParts = append(atPathCommandParts, part)
		}
	}

	if len(atPathCommandParts) == 0 {
		addItemIfPresent(params.AddItem, TextPart{Text: params.Query}, params.MessageID, "user")
		return HandleAtCommandResult{
			ProcessedQuery: PartListUnion{TextPart{Text: params.Query}},
			ShouldProceed:  true,
		}, nil
	}

	addItemIfPresent(params.AddItem, TextPart{Text: params.Query}, params.MessageID, "user")

	if params.Config == nil {
		addItemIfPresent(params.AddItem, TextPart{Text: "Error: Config is not available."}, params.MessageID, "error")
		return HandleAtCommandResult{ProcessedQuery: nil, ShouldProceed: false}, nil
	}

	fileDiscovery := params.Config.GetFileService()
	respectFileIgnore := params.Config.GetFileFilteringOptions()
	workspaceContext := params.Config.GetWorkspaceContext()
	if workspaceContext == nil {
		addItemIfPresent(params.AddItem, TextPart{Text: "Error: Workspace context is not available."}, params.MessageID, "error")
		return HandleAtCommandResult{ProcessedQuery: nil, ShouldProceed: false}, nil
	}

	pathSpecsToRead := make([]string, 0)
	atPathToResolvedSpecMap := map[string]string{}
	contentLabelsForDisplay := make([]string, 0)
	ignoredByReason := map[string][]string{
		"git":    {},
		"gemini": {},
		"both":   {},
	}

	toolRegistry, toolRegistryErr := params.Config.GetToolRegistry()
	if toolRegistryErr != nil {
		debugMessage(params.OnDebugMessage, "Failed to get tool registry: "+atCommandGetErrorMessage(toolRegistryErr))
	}

	var readManyFilesTool AtCommandTool
	var globTool AtCommandTool
	if toolRegistry != nil {
		readManyFilesTool = toolRegistry.GetTool("read_many_files")
		globTool = toolRegistry.GetTool("glob")
	}

	useFallbackFileReading := readManyFilesTool == nil
	if useFallbackFileReading {
		debugMessage(params.OnDebugMessage, "read_many_files tool not found, using fallback direct file reading")
	}

	for _, atPathPart := range atPathCommandParts {
		originalAtPath := atPathPart.Content
		if originalAtPath == "@" {
			debugMessage(params.OnDebugMessage, "Lone @ detected, will be treated as text in the modified query.")
			continue
		}

		pathName := ""
		if len(originalAtPath) > 1 {
			pathName = originalAtPath[1:]
		}

		if pathName == "" {
			addItemIfPresent(
				params.AddItem,
				TextPart{Text: fmt.Sprintf("Error: Invalid @ command '%s'. No path specified.", originalAtPath)},
				params.MessageID,
				"error",
			)
			return HandleAtCommandResult{ProcessedQuery: nil, ShouldProceed: false}, nil
		}

		if !workspaceContext.IsPathWithinWorkspace(pathName) {
			debugMessage(params.OnDebugMessage, fmt.Sprintf("Path %s is not in the workspace and will be skipped.", pathName))
			continue
		}

		gitIgnored := respectFileIgnore.RespectGitIgnore && shouldIgnoreFile(fileDiscovery, pathName, AtCommandIgnoreOptions{
			RespectGitIgnore:    true,
			RespectGeminiIgnore: false,
		})
		geminiIgnored := respectFileIgnore.RespectGeminiIgnore && shouldIgnoreFile(fileDiscovery, pathName, AtCommandIgnoreOptions{
			RespectGitIgnore:    false,
			RespectGeminiIgnore: true,
		})

		if gitIgnored || geminiIgnored {
			reason := "gemini"
			if gitIgnored && geminiIgnored {
				reason = "both"
			} else if gitIgnored {
				reason = "git"
			}
			ignoredByReason[reason] = append(ignoredByReason[reason], pathName)

			reasonText := "gemini-ignored"
			if reason == "both" {
				reasonText = "ignored by both git and gemini"
			} else if reason == "git" {
				reasonText = "git-ignored"
			}
			debugMessage(params.OnDebugMessage, fmt.Sprintf("Path %s is %s and will be skipped.", pathName, reasonText))
			continue
		}

		for _, dir := range workspaceContext.GetDirectories() {
			currentPathSpec := pathName
			resolvedSuccessfully := false

			absolutePath := filepath.Clean(filepath.Join(dir, pathName))
			stats, statErr := os.Stat(absolutePath)
			if statErr == nil {
				if stats.IsDir() {
					if hasTrailingPathSeparator(pathName) {
						currentPathSpec = pathName + "**"
					} else {
						currentPathSpec = pathName + "/**"
					}
					debugMessage(params.OnDebugMessage, fmt.Sprintf("Path %s resolved to directory, using glob: %s", pathName, currentPathSpec))
				} else {
					debugMessage(params.OnDebugMessage, fmt.Sprintf("Path %s resolved to file: %s", pathName, absolutePath))
				}
				resolvedSuccessfully = true
			} else {
				if (atCommandIsNodeError(statErr) && atCommandNodeErrorCode(statErr) == "ENOENT") || errors.Is(statErr, fs.ErrNotExist) || os.IsNotExist(statErr) {
					if params.Config.GetEnableRecursiveFileSearch() && globTool != nil {
						debugMessage(params.OnDebugMessage, fmt.Sprintf("Path %s not found directly, attempting glob search.", pathName))
						globInvocation, buildErr := globTool.Build(map[string]any{
							"pattern": "**/*" + pathName + "*",
							"path":    dir,
						})
						if buildErr == nil && globInvocation != nil {
							globResult, globErr := globInvocation.Execute(params.Signal)
							if globErr == nil {
								if text, ok := globResult.LlmContent.(string); ok &&
									!strings.HasPrefix(text, "No files found") &&
									!strings.HasPrefix(text, "Error:") {
									lines := strings.Split(text, "\n")
									if len(lines) > 1 && strings.TrimSpace(lines[1]) != "" {
										firstMatchAbsolute := strings.TrimSpace(lines[1])
										relativePath, relErr := filepath.Rel(dir, firstMatchAbsolute)
										if relErr == nil {
											currentPathSpec = relativePath
											debugMessage(params.OnDebugMessage, fmt.Sprintf(
												"Glob search for %s found %s, using relative path: %s",
												pathName,
												firstMatchAbsolute,
												currentPathSpec,
											))
											resolvedSuccessfully = true
										} else {
											debugMessage(params.OnDebugMessage, fmt.Sprintf(
												"Glob search for '**/*%s*' did not return a usable path. Path %s will be skipped.",
												pathName,
												pathName,
											))
										}
									} else {
										debugMessage(params.OnDebugMessage, fmt.Sprintf(
											"Glob search for '**/*%s*' did not return a usable path. Path %s will be skipped.",
											pathName,
											pathName,
										))
									}
								} else {
									debugMessage(params.OnDebugMessage, fmt.Sprintf(
										"Glob search for '**/*%s*' found no files or an error. Path %s will be skipped.",
										pathName,
										pathName,
									))
								}
							} else {
								debugMessage(params.OnDebugMessage, fmt.Sprintf("Error during glob search for %s. Path %s will be skipped.", pathName, pathName))
							}
						} else {
							if buildErr != nil {
								debugMessage(params.OnDebugMessage, fmt.Sprintf("Error during glob search for %s. Path %s will be skipped.", pathName, pathName))
							} else {
								debugMessage(params.OnDebugMessage, fmt.Sprintf("Glob tool not found. Path %s will be skipped.", pathName))
							}
						}
					} else {
						debugMessage(params.OnDebugMessage, fmt.Sprintf("Glob tool not found. Path %s will be skipped.", pathName))
					}
				} else {
					debugMessage(params.OnDebugMessage, fmt.Sprintf("Error stating path %s. Path %s will be skipped.", pathName, pathName))
				}
			}

			if resolvedSuccessfully {
				pathSpecsToRead = append(pathSpecsToRead, currentPathSpec)
				atPathToResolvedSpecMap[originalAtPath] = currentPathSpec
				contentLabelsForDisplay = append(contentLabelsForDisplay, pathName)
				break
			}
		}
	}

	initialQueryText := buildInitialQueryText(commandParts, atPathToResolvedSpecMap)

	totalIgnored := len(ignoredByReason["git"]) + len(ignoredByReason["gemini"]) + len(ignoredByReason["both"])
	if totalIgnored > 0 {
		messages := make([]string, 0, 3)
		if len(ignoredByReason["git"]) > 0 {
			messages = append(messages, "Git-ignored: "+strings.Join(ignoredByReason["git"], ", "))
		}
		if len(ignoredByReason["gemini"]) > 0 {
			messages = append(messages, "Gemini-ignored: "+strings.Join(ignoredByReason["gemini"], ", "))
		}
		if len(ignoredByReason["both"]) > 0 {
			messages = append(messages, "Ignored by both: "+strings.Join(ignoredByReason["both"], ", "))
		}
		debugMessage(params.OnDebugMessage, fmt.Sprintf("Ignored %d files:\n%s", totalIgnored, strings.Join(messages, "\n")))
	}

	if len(pathSpecsToRead) == 0 {
		debugMessage(params.OnDebugMessage, "No valid file paths found in @ commands to read.")

		if initialQueryText == "@" && strings.TrimSpace(params.Query) == "@" {
			return HandleAtCommandResult{
				ProcessedQuery: PartListUnion{TextPart{Text: params.Query}},
				ShouldProceed:  true,
			}, nil
		}

		if initialQueryText == "" && params.Query != "" {
			return HandleAtCommandResult{
				ProcessedQuery: PartListUnion{TextPart{Text: params.Query}},
				ShouldProceed:  true,
			}, nil
		}

		resultText := initialQueryText
		if resultText == "" {
			resultText = params.Query
		}
		return HandleAtCommandResult{
			ProcessedQuery: PartListUnion{TextPart{Text: resultText}},
			ShouldProceed:  true,
		}, nil
	}

	processedQueryParts := PartListUnion{TextPart{Text: initialQueryText}}

	if params.LazyFileLoading {
		workspaceDirs := workspaceContext.GetDirectories()
		workspaceDir := firstWorkspaceDirectory(workspaceDirs)

		processedQueryParts = append(processedQueryParts, TextPart{
			Text: "\n\n[Files referenced in workspace - use read_file tool to access when needed]:",
		})

		for _, pathSpec := range pathSpecsToRead {
			absolutePath := filepath.Clean(filepath.Join(workspaceDir, pathSpec))
			processedQueryParts = append(processedQueryParts, TextPart{
				Text: fmt.Sprintf("\n- %s (path: %s)", pathSpec, absolutePath),
			})
			debugMessage(params.OnDebugMessage, fmt.Sprintf("File reference added (lazy mode): %s", pathSpec))
		}

		processedQueryParts = append(processedQueryParts, TextPart{
			Text: "\n\nNote: File contents are not loaded. Use read_file or read_many_files tool to read file content when you need it.",
		})

		return HandleAtCommandResult{
			ProcessedQuery: processedQueryParts,
			ShouldProceed:  true,
		}, nil
	}

	if useFallbackFileReading {
		workspaceDirs := workspaceContext.GetDirectories()
		workspaceDir := firstWorkspaceDirectory(workspaceDirs)

		processedQueryParts = append(processedQueryParts, TextPart{
			Text: "\n--- Content from referenced files ---",
		})

		for _, pathSpec := range pathSpecsToRead {
			absolutePath := filepath.Clean(filepath.Join(workspaceDir, pathSpec))
			rawContent, readErr := os.ReadFile(absolutePath)
			if readErr != nil {
				debugMessage(params.OnDebugMessage, fmt.Sprintf("Failed to read file %s: %s", pathSpec, atCommandGetErrorMessage(readErr)))
				continue
			}

			fileContent, truncated := truncateFileContent(string(rawContent))
			label := fmt.Sprintf("\nContent from @%s", pathSpec)
			if truncated {
				label += " (truncated)"
			}
			label += ":\n"

			processedQueryParts = append(processedQueryParts, TextPart{Text: label})
			processedQueryParts = append(processedQueryParts, TextPart{Text: fileContent})
			if truncated {
				debugMessage(params.OnDebugMessage, fmt.Sprintf("Successfully read file: %s (content truncated to prevent token overflow)", pathSpec))
			} else {
				debugMessage(params.OnDebugMessage, fmt.Sprintf("Successfully read file: %s", pathSpec))
			}
		}

		processedQueryParts = append(processedQueryParts, TextPart{
			Text: "\n--- End of content ---",
		})

		return HandleAtCommandResult{
			ProcessedQuery: processedQueryParts,
			ShouldProceed:  true,
		}, nil
	}

	toolArgs := map[string]any{
		"paths": pathSpecsToRead,
		"file_filtering_options": map[string]any{
			"respect_git_ignore":    respectFileIgnore.RespectGitIgnore,
			"respect_gemini_ignore": respectFileIgnore.RespectGeminiIgnore,
		},
	}

	var invocation AtCommandToolInvocation
	invocation, buildErr := readManyFilesTool.Build(toolArgs)
	if buildErr != nil {
		toolCallDisplay := IndividualToolCallDisplay{
			CallID:              "client-read-" + strconv.Itoa(params.MessageID),
			Name:                readManyFilesTool.DisplayName(),
			Description:         "Error attempting to execute tool to read files",
			Status:              ToolCallStatusError,
			ResultDisplay:       fmt.Sprintf("Error reading files (%s): %s", strings.Join(contentLabelsForDisplay, ", "), atCommandGetErrorMessage(buildErr)),
			ConfirmationDetails: nil,
		}
		addToolGroupItem(params.AddItem, toolCallDisplay, params.MessageID)
		return HandleAtCommandResult{ProcessedQuery: nil, ShouldProceed: false}, nil
	}

	result, execErr := invocation.Execute(params.Signal)
	if execErr != nil {
		toolCallDisplay := IndividualToolCallDisplay{
			CallID:              "client-read-" + strconv.Itoa(params.MessageID),
			Name:                readManyFilesTool.DisplayName(),
			Description:         invocation.GetDescription(),
			Status:              ToolCallStatusError,
			ResultDisplay:       fmt.Sprintf("Error reading files (%s): %s", strings.Join(contentLabelsForDisplay, ", "), atCommandGetErrorMessage(execErr)),
			ConfirmationDetails: nil,
		}
		addToolGroupItem(params.AddItem, toolCallDisplay, params.MessageID)
		return HandleAtCommandResult{ProcessedQuery: nil, ShouldProceed: false}, nil
	}

	toolCallDisplay := IndividualToolCallDisplay{
		CallID:              "client-read-" + strconv.Itoa(params.MessageID),
		Name:                readManyFilesTool.DisplayName(),
		Description:         invocation.GetDescription(),
		Status:              ToolCallStatusSuccess,
		ResultDisplay:       result.ReturnDisplay,
		ConfirmationDetails: nil,
	}
	if toolCallDisplay.ResultDisplay == nil {
		toolCallDisplay.ResultDisplay = "Successfully read: " + strings.Join(contentLabelsForDisplay, ", ")
	}

	appendToolResultContent(&processedQueryParts, result.LlmContent)
	addToolGroupItem(params.AddItem, toolCallDisplay, params.MessageID)

	return HandleAtCommandResult{
		ProcessedQuery: processedQueryParts,
		ShouldProceed:  true,
	}, nil
}

func handleAtCommand(params HandleAtCommandParams) (HandleAtCommandResult, error) {
	return HandleAtCommand(params)
}

func buildInitialQueryText(commandParts []AtCommandPart, resolved map[string]string) string {
	var initialQueryText strings.Builder

	for index, part := range commandParts {
		if part.Type == "text" {
			initialQueryText.WriteString(part.Content)
			continue
		}

		if resolvedSpec, ok := resolved[part.Content]; ok {
			if index > 0 && initialQueryText.Len() > 0 && !strings.HasSuffix(initialQueryText.String(), " ") {
				prevPart := commandParts[index-1]
				if prevPart.Type == "text" || (prevPart.Type == "atPath" && resolved[prevPart.Content] != "") {
					initialQueryText.WriteString(" ")
				}
			}
			initialQueryText.WriteString("@")
			initialQueryText.WriteString(resolvedSpec)
			continue
		}

		if index > 0 && initialQueryText.Len() > 0 && !strings.HasSuffix(initialQueryText.String(), " ") && !strings.HasPrefix(part.Content, " ") {
			initialQueryText.WriteString(" ")
		}
		initialQueryText.WriteString(part.Content)
	}

	return strings.TrimSpace(initialQueryText.String())
}

func appendToolResultContent(processedQueryParts *PartListUnion, llmContent any) {
	if processedQueryParts == nil {
		return
	}

	value := reflect.ValueOf(llmContent)
	if !value.IsValid() {
		debugNoContent(processedQueryParts)
		return
	}

	if value.Kind() != reflect.Slice && value.Kind() != reflect.Array {
		debugNoContent(processedQueryParts)
		return
	}

	fileContentRegex := regexp.MustCompile(`^--- (.*?) ---\n\n([\s\S]*?)\n\n$`)
	*processedQueryParts = append(*processedQueryParts, TextPart{
		Text: "\n--- Content from referenced files ---",
	})

	for index := 0; index < value.Len(); index++ {
		part := value.Index(index).Interface()
		if text, ok := part.(string); ok {
			match := fileContentRegex.FindStringSubmatch(text)
			if len(match) == 3 {
				filePathSpecInContent := match[1]
				fileActualContent := strings.TrimSpace(match[2])
				*processedQueryParts = append(*processedQueryParts, TextPart{
					Text: fmt.Sprintf("\nContent from @%s:\n", filePathSpecInContent),
				})
				*processedQueryParts = append(*processedQueryParts, TextPart{
					Text: fileActualContent,
				})
			} else {
				*processedQueryParts = append(*processedQueryParts, TextPart{Text: text})
			}
			continue
		}
		*processedQueryParts = append(*processedQueryParts, part)
	}

	*processedQueryParts = append(*processedQueryParts, TextPart{
		Text: "\n--- End of content ---",
	})
}

func debugNoContent(processedQueryParts *PartListUnion) {
	_ = processedQueryParts
}

func addItemIfPresent(addItem HandleAtCommandAddItem, item TextPart, messageID int, itemType string) {
	if addItem == nil {
		return
	}
	addItem(map[string]any{
		"type": itemType,
		"text": item.Text,
	}, messageID)
}

func addToolGroupItem(addItem HandleAtCommandAddItem, toolCallDisplay IndividualToolCallDisplay, messageID int) {
	if addItem == nil {
		return
	}
	addItem(historyToolGroupItem{
		Type:  "tool_group",
		Tools: []IndividualToolCallDisplay{toolCallDisplay},
	}, messageID)
}

func debugMessage(onDebugMessage func(message string), message string) {
	if onDebugMessage != nil {
		onDebugMessage(message)
	}
}

func shouldIgnoreFile(fileDiscovery AtCommandFileDiscoveryService, path string, options AtCommandIgnoreOptions) bool {
	if fileDiscovery == nil {
		return false
	}
	return fileDiscovery.ShouldIgnoreFile(path, options)
}

func firstWorkspaceDirectory(directories []string) string {
	if len(directories) > 0 && directories[0] != "" {
		return directories[0]
	}

	cwd, err := os.Getwd()
	if err != nil {
		return "."
	}
	return cwd
}

func hasTrailingPathSeparator(path string) bool {
	return strings.HasSuffix(path, "/") || strings.HasSuffix(path, "\\") || strings.HasSuffix(path, string(os.PathSeparator))
}

func isAtPathTerminator(char byte) bool {
	switch char {
	case ',', ';', '!', '?', '(', ')', '[', ']', '{', '}':
		return true
	default:
		return isWhitespace(char)
	}
}

func isWhitespace(char byte) bool {
	switch char {
	case ' ', '\t', '\n', '\r', '\f', '\v':
		return true
	default:
		return false
	}
}
