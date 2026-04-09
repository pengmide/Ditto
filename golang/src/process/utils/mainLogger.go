/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"fmt"
	"os"
	"reflect"

	adapter "ditto-golang/src/common/adapter"
)

type mainLoggerLevel string

const (
	mainLoggerLevelLog   mainLoggerLevel = "log"
	mainLoggerLevelWarn  mainLoggerLevel = "warn"
	mainLoggerLevelError mainLoggerLevel = "error"
)

// Main Process -> Renderer log bridge.
//
// Sends log entries to the Renderer F12 Console via app.logStream emitter,
// so that logs from the invisible Main Process are visible in DevTools.
func emit(level mainLoggerLevel, tag string, message string, data any) {
	formatted := tag + " " + message

	switch level {
	case mainLoggerLevelError:
		if data != nil {
			fmt.Fprintln(os.Stderr, formatted, data)
		} else {
			fmt.Fprintln(os.Stderr, formatted)
		}
	case mainLoggerLevelWarn:
		if data != nil {
			fmt.Fprintln(os.Stderr, formatted, data)
		} else {
			fmt.Fprintln(os.Stderr, formatted)
		}
	default:
		if data != nil {
			fmt.Fprintln(os.Stdout, formatted, data)
		} else {
			fmt.Fprintln(os.Stdout, formatted)
		}
	}

	// Bridge to Renderer F12 Console (best-effort, never throws).
	func() {
		defer func() {
			if recover() != nil {
				// Renderer may not be ready yet; silently ignore.
			}
		}()

		mainLoggerEmitToRenderer(string(level), tag, message, data)
	}()
}

func MainLog(tag string, message string, data ...any) {
	emit(mainLoggerLevelLog, tag, message, mainLoggerOptionalData(data))
}

func MainWarn(tag string, message string, data ...any) {
	emit(mainLoggerLevelWarn, tag, message, mainLoggerOptionalData(data))
}

func MainError(tag string, message string, data ...any) {
	emit(mainLoggerLevelError, tag, message, mainLoggerOptionalData(data))
}

func mainLoggerEmitToRenderer(level string, tag string, message string, data any) {
	emitterValue := reflect.ValueOf(adapter.Application.LogStream)
	emitMethod := emitterValue.MethodByName("Emit")
	if !emitMethod.IsValid() {
		panic(fmt.Errorf("TODO(refactor-go): wire Application.LogStream.Emit"))
	}

	emitMethodType := emitMethod.Type()
	if emitMethodType.NumIn() != 1 {
		panic(fmt.Errorf("TODO(refactor-go): unexpected Application.LogStream.Emit signature"))
	}

	payloadType := emitMethodType.In(0)
	payload := reflect.New(payloadType).Elem()

	mainLoggerSetField(payload, "Level", level)
	mainLoggerSetField(payload, "Tag", tag)
	mainLoggerSetField(payload, "Message", message)
	mainLoggerSetField(payload, "Data", data)

	results := emitMethod.Call([]reflect.Value{payload})
	if len(results) == 1 && !results[0].IsNil() {
		// Emit is best-effort. Ignore runtime/renderer readiness failures.
		return
	}
}

func mainLoggerSetField(target reflect.Value, fieldName string, value any) {
	field := target.FieldByName(fieldName)
	if !field.IsValid() || !field.CanSet() {
		return
	}

	if value == nil {
		field.Set(reflect.Zero(field.Type()))
		return
	}

	input := reflect.ValueOf(value)
	if input.Type().AssignableTo(field.Type()) {
		field.Set(input)
		return
	}

	if input.Type().ConvertibleTo(field.Type()) {
		field.Set(input.Convert(field.Type()))
		return
	}

	if field.Kind() == reflect.Interface && input.Type().AssignableTo(field.Type()) {
		field.Set(input)
	}
}

func mainLoggerOptionalData(values []any) any {
	if len(values) == 0 {
		return nil
	}
	return values[0]
}
