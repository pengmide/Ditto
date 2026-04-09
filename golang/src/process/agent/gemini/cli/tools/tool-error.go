/**
 * @license
 * Copyright 2025 Google LLC
 * SPDX-License-Identifier: Apache-2.0
 */

package tools

// ToolErrorType is a type-safe enum for tool-related errors.
type ToolErrorType string

const (
	// General Errors
	ToolErrorTypeInvalidToolParams  ToolErrorType = "invalid_tool_params"
	ToolErrorTypeUnknown            ToolErrorType = "unknown"
	ToolErrorTypeUnhandledException ToolErrorType = "unhandled_exception"
	ToolErrorTypeToolNotRegistered  ToolErrorType = "tool_not_registered"
	ToolErrorTypeExecutionFailed    ToolErrorType = "execution_failed"

	// File System Errors
	ToolErrorTypeFileNotFound                ToolErrorType = "file_not_found"
	ToolErrorTypeFileWriteFailure            ToolErrorType = "file_write_failure"
	ToolErrorTypeReadContentFailure          ToolErrorType = "read_content_failure"
	ToolErrorTypeAttemptToCreateExistingFile ToolErrorType = "attempt_to_create_existing_file"
	ToolErrorTypeFileTooLarge                ToolErrorType = "file_too_large"
	ToolErrorTypePermissionDenied            ToolErrorType = "permission_denied"
	ToolErrorTypeNoSpaceLeft                 ToolErrorType = "no_space_left"
	ToolErrorTypeTargetIsDirectory           ToolErrorType = "target_is_directory"

	// Edit-specific Errors
	ToolErrorTypeEditPreparationFailure         ToolErrorType = "edit_preparation_failure"
	ToolErrorTypeEditNoOccurrenceFound          ToolErrorType = "edit_no_occurrence_found"
	ToolErrorTypeEditExpectedOccurrenceMismatch ToolErrorType = "edit_expected_occurrence_mismatch"
	ToolErrorTypeEditNoChange                   ToolErrorType = "edit_no_change"
)
