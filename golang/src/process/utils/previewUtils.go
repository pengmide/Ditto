/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"reflect"
	"strings"
)

// TODO(refactor-go): Replace the file-local mirrors in this file with the
// shared Go exports from common/adapter/ipcBridge and common/chat/navigation
// once those packages are implemented.
//
// TODO(refactor-go): Wire HandlePreviewOpenEvent to the mirrored
// ipcBridge.preview.open.emit(data) once the Go IPC bridge exists.
//
// TODO(refactor-go): Replace the local fallback in CreatePreviewOpenMessage and
// the TODO return paths in IsNavigationTool / ExtractNavigationURL with direct
// calls to common/chat/navigation.NavigationInterceptor.

type NavigationToolName string

const (
	NavigationToolNavigatePage NavigationToolName = "navigate_page"
	NavigationToolNewPage      NavigationToolName = "new_page"
)

// NAVIGATION_TOOLS is re-exported here for backward compatibility with the TS
// module shape. It should be replaced with the shared navigation package export
// once the Go mirror exists.
var NAVIGATION_TOOLS = []NavigationToolName{
	NavigationToolNavigatePage,
	NavigationToolNewPage,
}

type PreviewOpenMetadata struct {
	Title string `json:"title,omitempty"`
}

// PreviewOpenData is the minimal local mirror of the navigation-layer preview
// payload used by this file.
type PreviewOpenData struct {
	Content     string               `json:"content"`
	ContentType string               `json:"contentType"`
	Metadata    *PreviewOpenMetadata `json:"metadata,omitempty"`
}

// NavigationToolData is the minimal local mirror needed by this file.
type NavigationToolData struct {
	ToolName  string         `json:"toolName,omitempty"`
	Server    string         `json:"server,omitempty"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

// PreviewUtilsResponseMessage mirrors the subset of IResponseMessage used by
// this file until the shared Go bridge types exist.
type PreviewUtilsResponseMessage struct {
	Type           string `json:"type"`
	Data           any    `json:"data,omitempty"`
	MsgID          string `json:"msg_id,omitempty"`
	ConversationID string `json:"conversation_id,omitempty"`
	Hidden         bool   `json:"hidden,omitempty"`
}

// HandlePreviewOpenEvent handles preview_open events by forwarding them to the
// preview IPC bridge.
func HandlePreviewOpenEvent(message any) bool {
	if previewUtilsValueString(message, "type") != "preview_open" {
		return false
	}

	data := previewUtilsPreviewOpenData(previewUtilsValue(message, "data"))
	if data == nil || data.Content == "" {
		return false
	}

	// TODO(refactor-go): Mirror ipcBridge.preview.open.emit(data) through the
	// shared Go IPC bridge layer once common/adapter/ipcBridge.go is available.
	_ = data

	return true
}

// CreatePreviewOpenMessage creates a preview_open response message.
func CreatePreviewOpenMessage(url string, conversationID string, msgID string, title *string) PreviewUtilsResponseMessage {
	// TODO(refactor-go): Delegate to
	// common/chat/navigation.NavigationInterceptor.CreatePreviewMessage(url,
	// conversationID, title) and then override MsgID, matching the TS source.
	previewTitle := "Browser: " + url
	if title != nil && *title != "" {
		previewTitle = *title
	}

	message := PreviewUtilsResponseMessage{
		Type:           "preview_open",
		ConversationID: conversationID,
		MsgID:          msgID,
		Data: PreviewOpenData{
			Content:     url,
			ContentType: "url",
			Metadata: &PreviewOpenMetadata{
				Title: previewTitle,
			},
		},
	}

	return message
}

// IsNavigationTool checks whether the tool belongs to the chrome-devtools
// navigation tool set.
func IsNavigationTool(toolName string, serverName *string) bool {
	navigationData := NavigationToolData{
		ToolName: toolName,
	}
	if serverName != nil {
		navigationData.Server = *serverName
	}

	// TODO(refactor-go): Delegate to
	// common/chat/navigation.NavigationInterceptor.IsNavigationTool.
	_ = navigationData

	return false
}

// ExtractNavigationURL extracts a navigation URL from tool arguments.
func ExtractNavigationURL(args map[string]any) *string {
	if args == nil {
		return nil
	}

	navigationData := NavigationToolData{
		Arguments: args,
	}

	// TODO(refactor-go): Delegate to
	// common/chat/navigation.NavigationInterceptor.ExtractURL({ arguments: args }).
	_ = navigationData

	return nil
}

func previewUtilsPreviewOpenData(value any) *PreviewOpenData {
	content := previewUtilsValueString(value, "content")
	if content == "" {
		return nil
	}

	data := &PreviewOpenData{
		Content:     content,
		ContentType: previewUtilsValueString(value, "contentType"),
	}

	if metadata := previewUtilsValue(value, "metadata"); metadata != nil {
		title := previewUtilsValueString(metadata, "title")
		if title != "" {
			data.Metadata = &PreviewOpenMetadata{Title: title}
		}
	}

	return data
}

func previewUtilsValueString(value any, key string) string {
	resolved := previewUtilsValue(value, key)
	if resolved == nil {
		return ""
	}

	if text, ok := resolved.(string); ok {
		return text
	}

	return ""
}

func previewUtilsValue(value any, key string) any {
	if value == nil {
		return nil
	}

	inspected := reflect.ValueOf(value)
	for inspected.IsValid() && (inspected.Kind() == reflect.Pointer || inspected.Kind() == reflect.Interface) {
		if inspected.IsNil() {
			return nil
		}
		inspected = inspected.Elem()
	}

	if !inspected.IsValid() {
		return nil
	}

	switch inspected.Kind() {
	case reflect.Map:
		for _, mapKey := range inspected.MapKeys() {
			if mapKey.Kind() != reflect.String {
				continue
			}

			if strings.EqualFold(mapKey.String(), key) {
				mapValue := inspected.MapIndex(mapKey)
				if mapValue.IsValid() {
					return mapValue.Interface()
				}
			}
		}
	case reflect.Struct:
		inspectedType := inspected.Type()
		for index := 0; index < inspectedType.NumField(); index++ {
			field := inspectedType.Field(index)
			if strings.EqualFold(field.Name, key) {
				fieldValue := inspected.Field(index)
				if fieldValue.IsValid() && fieldValue.CanInterface() {
					return fieldValue.Interface()
				}
			}

			tagName := strings.Split(field.Tag.Get("json"), ",")[0]
			if tagName != "" && strings.EqualFold(tagName, key) {
				fieldValue := inspected.Field(index)
				if fieldValue.IsValid() && fieldValue.CanInterface() {
					return fieldValue.Interface()
				}
			}
		}
	}

	return nil
}
