/**
 * @license
 * Copyright 2025 Google LLC
 * SPDX-License-Identifier: Apache-2.0
 */

package tools

import (
	"errors"
	"fmt"
	"strings"
)

// TODO(refactor-go): Replace the file-local placeholders below with the direct
// Go mirrors of the corresponding external dependencies once they are
// available in this repository.
type AbortSignal any
type PartListUnion any
type DiffUpdateResult any
type ToolResultDisplay any

type ToolErrorType string

const (
	ToolErrorTypeInvalidToolParams ToolErrorType = "INVALID_TOOL_PARAMS"
	ToolErrorTypeExecutionFailed   ToolErrorType = "EXECUTION_FAILED"
)

type FunctionDeclaration struct {
	Name                 string `json:"name"`
	Description          string `json:"description"`
	ParametersJSONSchema any    `json:"parametersJsonSchema,omitempty"`
}

type schemaValidatorContract interface {
	Validate(schema any, params any) string
}

type schemaValidatorPlaceholder struct{}

func (schemaValidatorPlaceholder) Validate(_ any, _ any) string {
	// TODO(refactor-go): Wire the direct schema validator implementation from
	// golang/src/process/agent/gemini/cli/utils/schemaValidator.go.
	return ""
}

var SchemaValidator schemaValidatorContract = schemaValidatorPlaceholder{}

type ToolResultProvider interface {
	AsToolResult() ToolResult
}

type ToolInvocation[TParams any, TResult ToolResultProvider] interface {
	Params() TParams
	GetDescription() string
	ToolLocations() []ToolLocation
	ShouldConfirmExecute(abortSignal AbortSignal) (ToolCallConfirmationDetails, bool, error)
	Execute(signal AbortSignal, updateOutput func(output string)) (TResult, error)
}

type BaseToolInvocation[TParams any, TResult ToolResultProvider] struct {
	ParamsValue TParams
}

func (i *BaseToolInvocation[TParams, TResult]) Params() TParams {
	return i.ParamsValue
}

func (i *BaseToolInvocation[TParams, TResult]) ToolLocations() []ToolLocation {
	return []ToolLocation{}
}

func (i *BaseToolInvocation[TParams, TResult]) ShouldConfirmExecute(_ AbortSignal) (ToolCallConfirmationDetails, bool, error) {
	return nil, false, nil
}

type AnyToolInvocation = ToolInvocation[any, ToolResult]

type ToolBuilder[TParams any, TResult ToolResultProvider] interface {
	Name() string
	DisplayName() string
	Description() string
	Kind() Kind
	Schema() FunctionDeclaration
	IsOutputMarkdown() bool
	CanUpdateOutput() bool
	Build(params TParams) (ToolInvocation[TParams, TResult], error)
}

type DeclarativeTool[TParams any, TResult ToolResultProvider] struct {
	name                   string
	displayName            string
	description            string
	kind                   Kind
	parameterSchema        any
	isOutputMarkdown       bool
	canUpdateOutput        bool
	validateToolParamsFunc func(params TParams) string
	buildFunc              func(params TParams) (ToolInvocation[TParams, TResult], error)
}

func NewDeclarativeTool[TParams any, TResult ToolResultProvider](
	name string,
	displayName string,
	description string,
	kind Kind,
	parameterSchema any,
	isOutputMarkdown bool,
	canUpdateOutput bool,
	validateToolParams func(params TParams) string,
	build func(params TParams) (ToolInvocation[TParams, TResult], error),
) *DeclarativeTool[TParams, TResult] {
	return &DeclarativeTool[TParams, TResult]{
		name:                   name,
		displayName:            displayName,
		description:            description,
		kind:                   kind,
		parameterSchema:        parameterSchema,
		isOutputMarkdown:       isOutputMarkdown,
		canUpdateOutput:        canUpdateOutput,
		validateToolParamsFunc: validateToolParams,
		buildFunc:              build,
	}
}

func (t *DeclarativeTool[TParams, TResult]) Name() string {
	if t == nil {
		return ""
	}

	return t.name
}

func (t *DeclarativeTool[TParams, TResult]) DisplayName() string {
	if t == nil {
		return ""
	}

	return t.displayName
}

func (t *DeclarativeTool[TParams, TResult]) Description() string {
	if t == nil {
		return ""
	}

	return t.description
}

func (t *DeclarativeTool[TParams, TResult]) Kind() Kind {
	if t == nil {
		return KindOther
	}

	return t.kind
}

func (t *DeclarativeTool[TParams, TResult]) Schema() FunctionDeclaration {
	if t == nil {
		return FunctionDeclaration{}
	}

	return FunctionDeclaration{
		Name:                 t.name,
		Description:          t.description,
		ParametersJSONSchema: t.parameterSchema,
	}
}

func (t *DeclarativeTool[TParams, TResult]) IsOutputMarkdown() bool {
	if t == nil {
		return true
	}

	return t.isOutputMarkdown
}

func (t *DeclarativeTool[TParams, TResult]) CanUpdateOutput() bool {
	if t == nil {
		return false
	}

	return t.canUpdateOutput
}

func (t *DeclarativeTool[TParams, TResult]) ValidateToolParams(params TParams) string {
	if t == nil || t.validateToolParamsFunc == nil {
		return ""
	}

	return t.validateToolParamsFunc(params)
}

func (t *DeclarativeTool[TParams, TResult]) Build(params TParams) (ToolInvocation[TParams, TResult], error) {
	if t == nil || t.buildFunc == nil {
		return nil, declarativeToolTODO("build function is not configured")
	}

	return t.buildFunc(params)
}

func (t *DeclarativeTool[TParams, TResult]) BuildAndExecute(
	params TParams,
	signal AbortSignal,
	updateOutput func(output string),
) (TResult, error) {
	return buildAndExecute(t.Build, params, signal, updateOutput)
}

func (t *DeclarativeTool[TParams, TResult]) ValidateBuildAndExecute(
	params TParams,
	abortSignal AbortSignal,
) ToolResult {
	return validateBuildAndExecute(t.Build, params, abortSignal)
}

func (t *DeclarativeTool[TParams, TResult]) silentBuild(
	params TParams,
) (ToolInvocation[TParams, TResult], error) {
	return t.Build(params)
}

type BaseDeclarativeTool[TParams any, TResult ToolResultProvider] struct {
	name                        string
	displayName                 string
	description                 string
	kind                        Kind
	parameterSchema             any
	isOutputMarkdown            bool
	canUpdateOutput             bool
	validateToolParamValuesFunc func(params TParams) string
	createInvocationFunc        func(params TParams) (ToolInvocation[TParams, TResult], error)
}

func NewBaseDeclarativeTool[TParams any, TResult ToolResultProvider](
	name string,
	displayName string,
	description string,
	kind Kind,
	parameterSchema any,
	isOutputMarkdown bool,
	canUpdateOutput bool,
	validateToolParamValues func(params TParams) string,
	createInvocation func(params TParams) (ToolInvocation[TParams, TResult], error),
) *BaseDeclarativeTool[TParams, TResult] {
	return &BaseDeclarativeTool[TParams, TResult]{
		name:                        name,
		displayName:                 displayName,
		description:                 description,
		kind:                        kind,
		parameterSchema:             parameterSchema,
		isOutputMarkdown:            isOutputMarkdown,
		canUpdateOutput:             canUpdateOutput,
		validateToolParamValuesFunc: validateToolParamValues,
		createInvocationFunc:        createInvocation,
	}
}

func (t *BaseDeclarativeTool[TParams, TResult]) Name() string {
	if t == nil {
		return ""
	}

	return t.name
}

func (t *BaseDeclarativeTool[TParams, TResult]) DisplayName() string {
	if t == nil {
		return ""
	}

	return t.displayName
}

func (t *BaseDeclarativeTool[TParams, TResult]) Description() string {
	if t == nil {
		return ""
	}

	return t.description
}

func (t *BaseDeclarativeTool[TParams, TResult]) Kind() Kind {
	if t == nil {
		return KindOther
	}

	return t.kind
}

func (t *BaseDeclarativeTool[TParams, TResult]) Schema() FunctionDeclaration {
	if t == nil {
		return FunctionDeclaration{}
	}

	return FunctionDeclaration{
		Name:                 t.name,
		Description:          t.description,
		ParametersJSONSchema: t.parameterSchema,
	}
}

func (t *BaseDeclarativeTool[TParams, TResult]) IsOutputMarkdown() bool {
	if t == nil {
		return true
	}

	return t.isOutputMarkdown
}

func (t *BaseDeclarativeTool[TParams, TResult]) CanUpdateOutput() bool {
	if t == nil {
		return false
	}

	return t.canUpdateOutput
}

func (t *BaseDeclarativeTool[TParams, TResult]) ValidateToolParams(params TParams) string {
	if t == nil {
		return ""
	}

	if validationError := SchemaValidator.Validate(t.Schema().ParametersJSONSchema, params); validationError != "" {
		return validationError
	}

	return t.ValidateToolParamValues(params)
}

func (t *BaseDeclarativeTool[TParams, TResult]) ValidateToolParamValues(params TParams) string {
	if t == nil || t.validateToolParamValuesFunc == nil {
		return ""
	}

	return t.validateToolParamValuesFunc(params)
}

func (t *BaseDeclarativeTool[TParams, TResult]) Build(params TParams) (ToolInvocation[TParams, TResult], error) {
	if validationError := t.ValidateToolParams(params); validationError != "" {
		return nil, errors.New(validationError)
	}

	return t.CreateInvocation(params)
}

func (t *BaseDeclarativeTool[TParams, TResult]) CreateInvocation(
	params TParams,
) (ToolInvocation[TParams, TResult], error) {
	if t == nil || t.createInvocationFunc == nil {
		return nil, declarativeToolTODO("createInvocation function is not configured")
	}

	return t.createInvocationFunc(params)
}

func (t *BaseDeclarativeTool[TParams, TResult]) BuildAndExecute(
	params TParams,
	signal AbortSignal,
	updateOutput func(output string),
) (TResult, error) {
	return buildAndExecute(t.Build, params, signal, updateOutput)
}

func (t *BaseDeclarativeTool[TParams, TResult]) ValidateBuildAndExecute(
	params TParams,
	abortSignal AbortSignal,
) ToolResult {
	return validateBuildAndExecute(t.Build, params, abortSignal)
}

func (t *BaseDeclarativeTool[TParams, TResult]) silentBuild(
	params TParams,
) (ToolInvocation[TParams, TResult], error) {
	return t.Build(params)
}

type AnyDeclarativeTool = ToolBuilder[any, ToolResult]

type ToolResult struct {
	Summary       *string           `json:"summary,omitempty"`
	LlmContent    PartListUnion     `json:"llmContent"`
	ReturnDisplay ToolResultDisplay `json:"returnDisplay"`
	Error         *ToolResultError  `json:"error,omitempty"`
}

func (r ToolResult) AsToolResult() ToolResult {
	return r
}

type ToolResultError struct {
	Message string         `json:"message"`
	Type    *ToolErrorType `json:"type,omitempty"`
}

func HasCycleInSchema(schema any) bool {
	resolveRef := func(ref string) any {
		if !strings.HasPrefix(ref, "#/") {
			return nil
		}

		path := strings.Split(ref[2:], "/")
		current := schema
		for _, segment := range path {
			node, ok := current.(map[string]any)
			if !ok {
				return nil
			}

			next, exists := node[segment]
			if !exists {
				return nil
			}

			current = next
		}

		return current
	}

	var traverse func(node any, visitedRefs map[string]struct{}, pathRefs map[string]struct{}) bool
	traverse = func(node any, visitedRefs map[string]struct{}, pathRefs map[string]struct{}) bool {
		switch typed := node.(type) {
		case nil:
			return false
		case []any:
			for _, item := range typed {
				if traverse(item, visitedRefs, pathRefs) {
					return true
				}
			}
			return false
		case map[string]any:
			if ref, ok := typed["$ref"].(string); ok {
				if ref == "#/" {
					return true
				}
				if _, exists := pathRefs[ref]; exists {
					return true
				}
				if _, visited := visitedRefs[ref]; visited {
					return false
				}

				if resolvedNode := resolveRef(ref); resolvedNode != nil {
					visitedRefs[ref] = struct{}{}
					pathRefs[ref] = struct{}{}
					hasCycle := traverse(resolvedNode, visitedRefs, pathRefs)
					delete(pathRefs, ref)
					return hasCycle
				}
			}

			for key, value := range typed {
				if key == "" {
					continue
				}
				if traverse(value, visitedRefs, pathRefs) {
					return true
				}
			}
			return false
		default:
			return false
		}
	}

	return traverse(schema, map[string]struct{}{}, map[string]struct{}{})
}

type FileDiff struct {
	FileDiff        string    `json:"fileDiff"`
	FileName        string    `json:"fileName"`
	OriginalContent *string   `json:"originalContent,omitempty"`
	NewContent      string    `json:"newContent"`
	DiffStat        *DiffStat `json:"diffStat,omitempty"`
}

type DiffStat struct {
	AIRemovedLines   int `json:"ai_removed_lines"`
	AIAddedLines     int `json:"ai_added_lines"`
	UserAddedLines   int `json:"user_added_lines"`
	UserRemovedLines int `json:"user_removed_lines"`
}

type ToolEditConfirmationDetails struct {
	Type            string                                                                        `json:"type"`
	Title           string                                                                        `json:"title"`
	OnConfirm       func(outcome ToolConfirmationOutcome, payload *ToolConfirmationPayload) error `json:"-"`
	FileName        string                                                                        `json:"fileName"`
	FilePath        string                                                                        `json:"filePath"`
	FileDiff        string                                                                        `json:"fileDiff"`
	OriginalContent *string                                                                       `json:"originalContent,omitempty"`
	NewContent      string                                                                        `json:"newContent"`
	IsModifying     *bool                                                                         `json:"isModifying,omitempty"`
	IdeConfirmation any                                                                           `json:"ideConfirmation,omitempty"`
}

type ToolConfirmationPayload struct {
	NewContent string `json:"newContent"`
}

type ToolExecuteConfirmationDetails struct {
	Type        string                                      `json:"type"`
	Title       string                                      `json:"title"`
	OnConfirm   func(outcome ToolConfirmationOutcome) error `json:"-"`
	Command     string                                      `json:"command"`
	RootCommand string                                      `json:"rootCommand"`
}

type ToolMcpConfirmationDetails struct {
	Type            string                                      `json:"type"`
	Title           string                                      `json:"title"`
	ServerName      string                                      `json:"serverName"`
	ToolName        string                                      `json:"toolName"`
	ToolDisplayName string                                      `json:"toolDisplayName"`
	OnConfirm       func(outcome ToolConfirmationOutcome) error `json:"-"`
}

type ToolInfoConfirmationDetails struct {
	Type      string                                      `json:"type"`
	Title     string                                      `json:"title"`
	OnConfirm func(outcome ToolConfirmationOutcome) error `json:"-"`
	Prompt    string                                      `json:"prompt"`
	URLs      []string                                    `json:"urls,omitempty"`
}

type ToolCallConfirmationDetails any

type ToolConfirmationOutcome string

const (
	ToolConfirmationOutcomeProceedOnce         ToolConfirmationOutcome = "proceed_once"
	ToolConfirmationOutcomeProceedAlways       ToolConfirmationOutcome = "proceed_always"
	ToolConfirmationOutcomeProceedAlwaysServer ToolConfirmationOutcome = "proceed_always_server"
	ToolConfirmationOutcomeProceedAlwaysTool   ToolConfirmationOutcome = "proceed_always_tool"
	ToolConfirmationOutcomeModifyWithEditor    ToolConfirmationOutcome = "modify_with_editor"
	ToolConfirmationOutcomeCancel              ToolConfirmationOutcome = "cancel"
)

type Kind string

const (
	KindRead    Kind = "read"
	KindEdit    Kind = "edit"
	KindDelete  Kind = "delete"
	KindMove    Kind = "move"
	KindSearch  Kind = "search"
	KindExecute Kind = "execute"
	KindThink   Kind = "think"
	KindFetch   Kind = "fetch"
	KindOther   Kind = "other"
)

type ToolLocation struct {
	Path string `json:"path"`
	Line *int   `json:"line,omitempty"`
}

func buildAndExecute[TParams any, TResult ToolResultProvider](
	build func(params TParams) (ToolInvocation[TParams, TResult], error),
	params TParams,
	signal AbortSignal,
	updateOutput func(output string),
) (TResult, error) {
	invocation, err := build(params)
	if err != nil {
		var zero TResult
		return zero, err
	}

	return invocation.Execute(signal, updateOutput)
}

func validateBuildAndExecute[TParams any, TResult ToolResultProvider](
	build func(params TParams) (ToolInvocation[TParams, TResult], error),
	params TParams,
	abortSignal AbortSignal,
) ToolResult {
	invocation, err := build(params)
	if err != nil {
		errorMessage := err.Error()
		return ToolResult{
			LlmContent:    fmt.Sprintf("Error: Invalid parameters provided. Reason: %s", errorMessage),
			ReturnDisplay: errorMessage,
			Error: &ToolResultError{
				Message: errorMessage,
				Type:    toolErrorTypePtr(ToolErrorTypeInvalidToolParams),
			},
		}
	}

	result, execErr := invocation.Execute(abortSignal, nil)
	if execErr != nil {
		errorMessage := execErr.Error()
		return ToolResult{
			LlmContent:    fmt.Sprintf("Error: Tool call execution failed. Reason: %s", errorMessage),
			ReturnDisplay: errorMessage,
			Error: &ToolResultError{
				Message: errorMessage,
				Type:    toolErrorTypePtr(ToolErrorTypeExecutionFailed),
			},
		}
	}

	return result.AsToolResult()
}

func declarativeToolTODO(message string) error {
	return fmt.Errorf("TODO(refactor-go): %s", message)
}

func toolErrorTypePtr(value ToolErrorType) *ToolErrorType {
	return &value
}
