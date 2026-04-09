/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package channelutils

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"

	channels "ditto-golang/src/process/channels"
)

var (
	channelSendBlockRe        = regexp.MustCompile(`\[AIONUI_CHANNEL_SEND\]\s*([\s\S]*?)\s*\[/AIONUI_CHANNEL_SEND\]`)
	channelSendMultiNewlineRe = regexp.MustCompile(`\n{3,}`)
)

const channelSendMaxMediaBytes int64 = 200 * 1024 * 1024

// RawChannelMediaAction mirrors the raw media action shape parsed from protocol blocks.
type RawChannelMediaAction struct {
	Type     channels.ChannelMediaActionType `json:"type"`
	Path     string                          `json:"path"`
	FileName *string                         `json:"fileName,omitempty"`
	Caption  *string                         `json:"caption,omitempty"`
}

// ExtractChannelSendProtocolResult mirrors the TS extraction result.
type ExtractChannelSendProtocolResult struct {
	VisibleText string                  `json:"visibleText"`
	Actions     []RawChannelMediaAction `json:"actions"`
}

// ResolveChannelSendProtocolResult mirrors the TS resolution result.
type ResolveChannelSendProtocolResult struct {
	VisibleText  string                        `json:"visibleText"`
	MediaActions []channels.ChannelMediaAction `json:"mediaActions"`
}

func normalizeVisibleText(content string) string {
	return strings.TrimSpace(channelSendMultiNewlineRe.ReplaceAllString(content, "\n\n"))
}

func parseRawChannelMediaAction(jsonText string) *RawChannelMediaAction {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(jsonText), &parsed); err != nil {
		return nil
	}

	typeValue, typeOK := parsed["type"].(string)
	pathValue, pathOK := parsed["path"].(string)
	pathValue = strings.TrimSpace(pathValue)
	if !typeOK || !pathOK || pathValue == "" {
		return nil
	}

	var actionType channels.ChannelMediaActionType
	switch typeValue {
	case string(channels.ChannelMediaActionTypeImage):
		actionType = channels.ChannelMediaActionTypeImage
	case string(channels.ChannelMediaActionTypeFile):
		actionType = channels.ChannelMediaActionTypeFile
	default:
		return nil
	}

	action := &RawChannelMediaAction{
		Type: actionType,
		Path: pathValue,
	}

	if fileName, ok := parsed["fileName"].(string); ok {
		fileName = strings.TrimSpace(fileName)
		if fileName != "" {
			action.FileName = channelSendProtocolStringPtr(fileName)
		}
	}

	if caption, ok := parsed["caption"].(string); ok {
		caption = strings.TrimSpace(caption)
		if caption != "" {
			action.Caption = channelSendProtocolStringPtr(caption)
		}
	}

	return action
}

func isPathInsideWorkspace(candidatePath string, workspace string) bool {
	relative, err := filepath.Rel(workspace, candidatePath)
	if err != nil {
		return false
	}

	return relative != "" &&
		relative != "." &&
		!strings.HasPrefix(relative, "..") &&
		!filepath.IsAbs(relative)
}

// ExtractChannelSendProtocol extracts visible text and raw media actions from channel send blocks.
func ExtractChannelSendProtocol(content string) ExtractChannelSendProtocolResult {
	actions := make([]RawChannelMediaAction, 0)

	visibleText := normalizeVisibleText(channelSendBlockRe.ReplaceAllStringFunc(content, func(fullMatch string) string {
		submatches := channelSendBlockRe.FindStringSubmatch(fullMatch)
		if len(submatches) < 2 {
			return fullMatch
		}

		parsed := parseRawChannelMediaAction(submatches[1])
		if parsed == nil {
			return fullMatch
		}

		actions = append(actions, *parsed)
		return ""
	}))

	return ExtractChannelSendProtocolResult{
		VisibleText: visibleText,
		Actions:     actions,
	}
}

// ResolveChannelSendProtocol resolves extracted media actions against the conversation workspace.
func ResolveChannelSendProtocol(content string, conversationID string) (ResolveChannelSendProtocolResult, error) {
	extracted := ExtractChannelSendProtocol(content)
	result := ResolveChannelSendProtocolResult{
		VisibleText:  extracted.VisibleText,
		MediaActions: []channels.ChannelMediaAction{},
	}

	if len(extracted.Actions) == 0 {
		return result, nil
	}

	workspace, err := resolveChannelSendProtocolWorkspace(conversationID)
	if err != nil {
		return result, err
	}
	if workspace == "" {
		return result, nil
	}

	if _, err := os.Stat(workspace); err != nil {
		return result, nil
	}

	workspaceRoot, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return result, nil
	}

	mediaActions := make([]channels.ChannelMediaAction, 0, len(extracted.Actions))
	for _, action := range extracted.Actions {
		var resolvedPath string
		if filepath.IsAbs(action.Path) {
			resolvedPath, err = filepath.Abs(action.Path)
		} else {
			resolvedPath = filepath.Clean(filepath.Join(workspaceRoot, action.Path))
		}
		if err != nil || resolvedPath == "" {
			continue
		}

		pathInfo, err := os.Lstat(resolvedPath)
		if err != nil {
			continue
		}

		canonicalPath, err := filepath.EvalSymlinks(resolvedPath)
		if err != nil {
			continue
		}

		if !isPathInsideWorkspace(canonicalPath, workspaceRoot) {
			continue
		}

		stats := pathInfo
		if pathInfo.Mode()&os.ModeSymlink != 0 {
			stats, err = os.Stat(canonicalPath)
			if err != nil {
				continue
			}
		}

		if !stats.Mode().IsRegular() || stats.Size() > channelSendMaxMediaBytes {
			continue
		}

		mediaAction := channels.ChannelMediaAction{
			Type: action.Type,
			Path: canonicalPath,
		}
		if action.FileName != nil && *action.FileName != "" {
			mediaAction.FileName = channelSendProtocolStringPtr(*action.FileName)
		}
		if action.Caption != nil && *action.Caption != "" {
			mediaAction.Caption = channelSendProtocolStringPtr(*action.Caption)
		}

		mediaActions = append(mediaActions, mediaAction)
	}

	result.MediaActions = mediaActions
	return result, nil
}

func resolveChannelSendProtocolWorkspace(conversationID string) (string, error) {
	database, err := channelSendProtocolSafeGetDatabase()
	if err != nil {
		return "", err
	}

	result, err := channelSendProtocolCallMethod(database, "GetConversation", conversationID)
	if err != nil {
		return "", err
	}

	if !channelSendProtocolResultSuccess(result) {
		return "", nil
	}

	data := channelSendProtocolLookupValue(result, "data", "Data")
	extra := channelSendProtocolLookupValue(data, "extra", "Extra")
	return channelSendProtocolLookupString(extra, "workspace", "Workspace"), nil
}

func channelSendProtocolSafeGetDatabase() (_ any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = channelSendProtocolRecoveredError(recovered)
		}
	}()

	database := channelSendProtocolGetDatabase()
	if channelSendProtocolIsNil(database) {
		return nil, channelSendProtocolTodo("process/services/database.GetDatabase() returned <nil>")
	}

	return database, nil
}

func channelSendProtocolGetDatabase() any {
	panic(channelSendProtocolTodo("wire process/services/database.GetDatabase()"))
}

func channelSendProtocolCallMethod(target any, methodName string, args ...any) (any, error) {
	if channelSendProtocolIsNil(target) {
		return nil, channelSendProtocolTodo("cannot call database.%s() on <nil>", methodName)
	}

	targetValue := reflect.ValueOf(target)
	method := targetValue.MethodByName(methodName)
	if !method.IsValid() {
		return nil, channelSendProtocolTodo("wire database.%s()", methodName)
	}

	if method.Type().NumIn() != len(args) {
		return nil, channelSendProtocolTodo(
			"database.%s expects %d args, got %d",
			methodName,
			method.Type().NumIn(),
			len(args),
		)
	}

	callArgs := make([]reflect.Value, len(args))
	for index, arg := range args {
		paramType := method.Type().In(index)
		if arg == nil {
			callArgs[index] = reflect.Zero(paramType)
			continue
		}

		argValue := reflect.ValueOf(arg)
		if argValue.Type().AssignableTo(paramType) {
			callArgs[index] = argValue
			continue
		}
		if argValue.Type().ConvertibleTo(paramType) {
			callArgs[index] = argValue.Convert(paramType)
			continue
		}

		return nil, channelSendProtocolTodo(
			"cannot pass %T to database.%s arg %d (%s)",
			arg,
			methodName,
			index,
			paramType,
		)
	}

	results := method.Call(callArgs)
	if len(results) == 0 {
		return nil, nil
	}

	errorType := reflect.TypeOf((*error)(nil)).Elem()
	lastResult := results[len(results)-1]
	if lastResult.IsValid() && lastResult.Type().Implements(errorType) {
		if !lastResult.IsNil() {
			return nil, lastResult.Interface().(error)
		}
		if len(results) == 1 {
			return nil, nil
		}
		return results[0].Interface(), nil
	}

	return results[0].Interface(), nil
}

func channelSendProtocolResultSuccess(value any) bool {
	success := channelSendProtocolLookupValue(value, "success", "Success")
	switch typed := success.(type) {
	case bool:
		return typed
	default:
		return false
	}
}

func channelSendProtocolLookupString(value any, keys ...string) string {
	lookup := channelSendProtocolLookupValue(value, keys...)
	lookupValue := channelSendProtocolIndirect(reflect.ValueOf(lookup))
	if !lookupValue.IsValid() || lookupValue.Kind() != reflect.String {
		return ""
	}

	return lookupValue.String()
}

func channelSendProtocolLookupValue(value any, keys ...string) any {
	lookupValue := channelSendProtocolIndirect(reflect.ValueOf(value))
	if !lookupValue.IsValid() {
		return nil
	}

	switch lookupValue.Kind() {
	case reflect.Map:
		for _, key := range keys {
			mapValue := lookupValue.MapIndex(reflect.ValueOf(key))
			if mapValue.IsValid() && mapValue.CanInterface() {
				return mapValue.Interface()
			}
		}
	case reflect.Struct:
		lookupType := lookupValue.Type()
		for _, key := range keys {
			if field := lookupValue.FieldByName(key); field.IsValid() && field.CanInterface() {
				return field.Interface()
			}

			for index := 0; index < lookupType.NumField(); index++ {
				structField := lookupType.Field(index)
				tag := strings.Split(structField.Tag.Get("json"), ",")[0]
				if tag == key {
					field := lookupValue.Field(index)
					if field.IsValid() && field.CanInterface() {
						return field.Interface()
					}
				}
			}
		}
	}

	return nil
}

func channelSendProtocolRecoveredError(recovered any) error {
	if err, ok := recovered.(error); ok {
		return err
	}

	return fmt.Errorf("%v", recovered)
}

func channelSendProtocolIsNil(value any) bool {
	if value == nil {
		return true
	}

	reflectValue := reflect.ValueOf(value)
	switch reflectValue.Kind() {
	case reflect.Interface, reflect.Ptr, reflect.Map, reflect.Slice, reflect.Func:
		return reflectValue.IsNil()
	default:
		return false
	}
}

func channelSendProtocolIndirect(value reflect.Value) reflect.Value {
	for value.IsValid() && (value.Kind() == reflect.Interface || value.Kind() == reflect.Ptr) {
		if value.IsNil() {
			return reflect.Value{}
		}
		value = value.Elem()
	}

	return value
}

func channelSendProtocolTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}

func channelSendProtocolStringPtr(value string) *string {
	cloned := value
	return &cloned
}
