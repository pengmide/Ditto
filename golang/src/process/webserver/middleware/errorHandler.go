/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package middleware

import (
	"errors"
	"sync"

	webtypes "ditto-golang/src/process/webserver/types"
)

const (
	errorHandlerDefaultStatusCode   = 500
	errorHandlerDefaultCode         = "internal_error"
	errorHandlerDefaultMessage      = "Internal server error"
	createAppErrorDefaultStatusCode = 400
	createAppErrorDefaultCode       = "bad_request"
	errorHandlerLogPrefix           = "[Error]"
)

// TODO(refactor-go): Wire this logger from the shared runtime logger instead of
// implementing local logging behavior in this file.
type errorHandlerLogger interface {
	Error(message string, err error)
}

var (
	errorHandlerLoggerMu sync.RWMutex
	errorHandlerLog      errorHandlerLogger
)

// AppError mirrors src/process/webserver/middleware/errorHandler.ts AppError.
type AppError struct {
	Message    string `json:"message"`
	StatusCode int    `json:"statusCode"`
	Code       string `json:"code"`
}

// NewAppError mirrors new AppError(message, statusCode = 500, code = 'internal_error').
func NewAppError(message string, args ...any) *AppError {
	statusCode, code := resolveAppErrorArgs(args, errorHandlerDefaultStatusCode, errorHandlerDefaultCode)

	return &AppError{
		Message:    message,
		StatusCode: statusCode,
		Code:       code,
	}
}

// Error mirrors the Error.message surface used by the TS AppError class.
func (err *AppError) Error() string {
	if err == nil {
		return ""
	}

	return err.Message
}

// errorCommand mirrors the TS ErrorCommand interface.
type errorCommand interface {
	Execute(res webtypes.Response)
}

// jsonErrorCommand mirrors the TS JsonErrorCommand class.
type jsonErrorCommand struct {
	statusCode int
	payload    map[string]any
}

func (command jsonErrorCommand) Execute(res webtypes.Response) {
	responsePayload := map[string]any{
		"success": false,
	}

	for key, value := range command.payload {
		responsePayload[key] = value
	}

	// TODO(refactor-go): Response.Status().JSON() must come from
	// golang/src/process/webserver/types/express.go.
	res.Status(command.statusCode).JSON(responsePayload)
}

// RegisterErrorHandlerLogger wires the external logger used by this file
// without implementing it locally here.
func RegisterErrorHandlerLogger(logger errorHandlerLogger) {
	errorHandlerLoggerMu.Lock()
	errorHandlerLog = logger
	errorHandlerLoggerMu.Unlock()
}

// ErrorHandler mirrors the exported errorHandler middleware from the TS source.
func ErrorHandler(err error, _req webtypes.Request, res webtypes.Response, _next webtypes.NextFunction) {
	appErr, isAppError := unwrapAppError(err)

	statusCode := errorHandlerDefaultStatusCode
	code := errorHandlerDefaultCode
	message := errorHandlerDefaultMessage

	if isAppError {
		statusCode = appErr.StatusCode
		code = appErr.Code
		message = appErr.Message
	} else if err != nil {
		errorHandlerLogError(errorHandlerLogPrefix, err)
	}

	var command errorCommand = jsonErrorCommand{
		statusCode: statusCode,
		payload: map[string]any{
			"error": message,
			"code":  code,
		},
	}

	command.Execute(res)
}

// CreateAppError mirrors createAppError(message, statusCode = 400, code = 'bad_request').
func CreateAppError(message string, args ...any) *AppError {
	resolvedStatusCode, resolvedCode := resolveAppErrorArgs(
		args,
		createAppErrorDefaultStatusCode,
		createAppErrorDefaultCode,
	)

	return &AppError{
		Message:    message,
		StatusCode: resolvedStatusCode,
		Code:       resolvedCode,
	}
}

func unwrapAppError(err error) (*AppError, bool) {
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr == nil {
		return nil, false
	}

	return appErr, true
}

func currentErrorHandlerLogger() errorHandlerLogger {
	errorHandlerLoggerMu.RLock()
	defer errorHandlerLoggerMu.RUnlock()

	return errorHandlerLog
}

func errorHandlerLogError(message string, err error) {
	logger := currentErrorHandlerLogger()
	if logger == nil {
		return
	}

	logger.Error(message, err)
}

func resolveAppErrorArgs(args []any, defaultStatusCode int, defaultCode string) (int, string) {
	resolvedStatusCode := defaultStatusCode
	if len(args) > 0 {
		if typedStatusCode, ok := args[0].(int); ok {
			resolvedStatusCode = typedStatusCode
		}
	}

	resolvedCode := defaultCode
	if len(args) > 1 {
		if typedCode, ok := args[1].(string); ok {
			resolvedCode = typedCode
		}
	}

	return resolvedStatusCode, resolvedCode
}
