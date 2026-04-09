/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package acp

import (
	"reflect"
	"sort"

	types "ditto-golang/src/common/types"
)

// TODO(refactor-go): Replace the dynamic MCP config decoding in this file with
// direct typed access to the mirrored src/common/config/storage.ts Go model once
// golang/src/common/config/storage.go defines the concrete MCP server types.
// This file intentionally avoids re-declaring IMcpServer locally so the future
// integration point stays at the real shared config layer.

// AcpSessionMcpNameValue mirrors a name/value entry in ACP session MCP config.
type AcpSessionMcpNameValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// AcpSessionMcpServer mirrors the TS discriminated union payload used by ACP
// session/new and session/load.
type AcpSessionMcpServer interface {
	isAcpSessionMcpServer()
	toMap() map[string]any
}

// AcpSessionMcpServerStdio mirrors AcpSessionMcpServerStdio in TS.
type AcpSessionMcpServerStdio struct {
	Type    string                   `json:"type,omitempty"`
	Name    string                   `json:"name"`
	Command string                   `json:"command"`
	Args    []string                 `json:"args"`
	Env     []AcpSessionMcpNameValue `json:"env"`
}

// AcpSessionMcpServerHttpLike mirrors the HTTP/SSE ACP session MCP payload.
type AcpSessionMcpServerHttpLike struct {
	Type    string                   `json:"type"`
	Name    string                   `json:"name"`
	URL     string                   `json:"url"`
	Headers []AcpSessionMcpNameValue `json:"headers,omitempty"`
}

func (AcpSessionMcpServerStdio) isAcpSessionMcpServer()    {}
func (AcpSessionMcpServerHttpLike) isAcpSessionMcpServer() {}

func (server AcpSessionMcpServerStdio) toMap() map[string]any {
	args := acpCloneStringSlice(server.Args)
	if args == nil {
		args = []string{}
	}

	env := acpCloneNameValueEntries(server.Env)
	if env == nil {
		env = []AcpSessionMcpNameValue{}
	}

	result := map[string]any{
		"name":    server.Name,
		"command": server.Command,
		"args":    args,
		"env":     env,
	}

	if server.Type != "" {
		result["type"] = server.Type
	}

	return result
}

func (server AcpSessionMcpServerHttpLike) toMap() map[string]any {
	result := map[string]any{
		"type": server.Type,
		"name": server.Name,
		"url":  server.URL,
	}

	if len(server.Headers) > 0 {
		result["headers"] = acpCloneNameValueEntries(server.Headers)
	}

	return result
}

// AcpMcpCapabilities mirrors ACP MCP transport capability flags.
type AcpMcpCapabilities struct {
	Stdio bool `json:"stdio"`
	HTTP  bool `json:"http"`
	SSE   bool `json:"sse"`
}

var defaultAcpMcpCapabilities = AcpMcpCapabilities{
	Stdio: true,
	HTTP:  true,
	SSE:   true,
}

type acpInitializeResultEnvelope struct {
	AgentCapabilities *acpAgentCapabilities `json:"agentCapabilities,omitempty"`
}

type acpAgentCapabilities struct {
	MCPCapabilities *acpMcpCapabilitiesPayload `json:"mcpCapabilities,omitempty"`
}

type acpMcpCapabilitiesPayload struct {
	Stdio *bool `json:"stdio,omitempty"`
	HTTP  *bool `json:"http,omitempty"`
	SSE   *bool `json:"sse,omitempty"`
}

// ParseAcpMcpCapabilities extracts MCP transport capabilities from either the
// mirrored AcpResponse shape or the current Go ACPResult payload.
func ParseAcpMcpCapabilities(response any) AcpMcpCapabilities {
	result := defaultAcpMcpCapabilities
	payload := acpExtractResultPayload(response)
	if payload == nil {
		return result
	}

	var envelope acpInitializeResultEnvelope
	if err := decodeViaJSON(payload, &envelope); err != nil {
		return result
	}

	mcpCapabilities := envelope.AgentCapabilities
	if mcpCapabilities == nil || mcpCapabilities.MCPCapabilities == nil {
		return result
	}

	if mcpCapabilities.MCPCapabilities.Stdio != nil {
		result.Stdio = *mcpCapabilities.MCPCapabilities.Stdio
	}
	if mcpCapabilities.MCPCapabilities.HTTP != nil {
		result.HTTP = *mcpCapabilities.MCPCapabilities.HTTP
	}
	if mcpCapabilities.MCPCapabilities.SSE != nil {
		result.SSE = *mcpCapabilities.MCPCapabilities.SSE
	}

	return result
}

// BuildBuiltinAcpSessionMcpServers converts built-in MCP config entries to ACP
// session payloads. The input currently accepts any slice/array because the
// mirrored IMcpServer Go types are not in place yet.
func BuildBuiltinAcpSessionMcpServers(mcpServers any, capabilities *AcpMcpCapabilities) []AcpSessionMcpServer {
	items := acpSliceItems(mcpServers)
	if len(items) == 0 {
		return []AcpSessionMcpServer{}
	}

	effectiveCapabilities := acpEffectiveMcpCapabilities(capabilities)
	servers := make([]AcpSessionMcpServer, 0, len(items))

	for _, item := range items {
		server := acpMapFromValue(item)
		if !acpShouldInjectBuiltinServer(server) {
			continue
		}

		transport := acpMapFromValue(server["transport"])
		if len(transport) == 0 {
			continue
		}

		name := acpMapString(server, "name")
		switch acpMapString(transport, "type") {
		case "stdio":
			if !effectiveCapabilities.Stdio {
				continue
			}

			args := acpStringSlice(transport["args"])
			if args == nil {
				args = []string{}
			}

			envEntries := acpToNameValueEntries(transport["env"])
			if envEntries == nil {
				envEntries = []AcpSessionMcpNameValue{}
			}

			servers = append(servers, AcpSessionMcpServerStdio{
				Type:    "stdio",
				Name:    name,
				Command: acpMapString(transport, "command"),
				Args:    args,
				Env:     envEntries,
			})
		case "http", "streamable_http":
			if !effectiveCapabilities.HTTP {
				continue
			}

			servers = append(servers, AcpSessionMcpServerHttpLike{
				Type:    "http",
				Name:    name,
				URL:     acpMapString(transport, "url"),
				Headers: acpToNameValueEntries(transport["headers"]),
			})
		case "sse":
			if !effectiveCapabilities.SSE {
				continue
			}

			servers = append(servers, AcpSessionMcpServerHttpLike{
				Type:    "sse",
				Name:    name,
				URL:     acpMapString(transport, "url"),
				Headers: acpToNameValueEntries(transport["headers"]),
			})
		}
	}

	return servers
}

func acpEffectiveMcpCapabilities(capabilities *AcpMcpCapabilities) AcpMcpCapabilities {
	if capabilities == nil {
		return defaultAcpMcpCapabilities
	}

	return *capabilities
}

func acpExtractResultPayload(response any) any {
	switch typed := response.(type) {
	case nil:
		return nil
	case types.AcpResponse:
		return typed.Result
	case *types.AcpResponse:
		if typed == nil {
			return nil
		}
		return typed.Result
	case ACPResult:
		if result, exists := typed["result"]; exists {
			return result
		}
		return map[string]any(typed)
	case map[string]any:
		if result, exists := typed["result"]; exists {
			return result
		}
		return typed
	default:
		return response
	}
}

func acpShouldInjectBuiltinServer(server map[string]any) bool {
	if len(server) == 0 {
		return false
	}

	builtin, builtinOK := acpBoolValue(server["builtin"])
	enabled, enabledOK := acpBoolValue(server["enabled"])
	if !builtinOK || !builtin || !enabledOK || !enabled {
		return false
	}

	status, statusOK := acpStringValue(server["status"])
	if !statusOK {
		return true
	}

	return status == "" || status == "connected"
}

func acpToNameValueEntries(source any) []AcpSessionMcpNameValue {
	sourceMap := acpMapFromValue(source)
	if len(sourceMap) == 0 {
		return nil
	}

	keys := make([]string, 0, len(sourceMap))
	for key, value := range sourceMap {
		if _, ok := value.(string); ok {
			keys = append(keys, key)
		}
	}

	if len(keys) == 0 {
		return nil
	}

	sort.Strings(keys)

	entries := make([]AcpSessionMcpNameValue, 0, len(keys))
	for _, key := range keys {
		value, _ := sourceMap[key].(string)
		entries = append(entries, AcpSessionMcpNameValue{
			Name:  key,
			Value: value,
		})
	}

	return entries
}

func acpSliceItems(value any) []any {
	if value == nil {
		return nil
	}

	reflected := reflect.ValueOf(value)
	for reflected.Kind() == reflect.Pointer || reflected.Kind() == reflect.Interface {
		if reflected.IsNil() {
			return nil
		}
		reflected = reflected.Elem()
	}

	if reflected.Kind() != reflect.Slice && reflected.Kind() != reflect.Array {
		return nil
	}

	items := make([]any, 0, reflected.Len())
	for index := 0; index < reflected.Len(); index++ {
		items = append(items, reflected.Index(index).Interface())
	}

	return items
}

func acpMapFromValue(value any) map[string]any {
	if value == nil {
		return nil
	}

	switch typed := value.(type) {
	case map[string]any:
		return typed
	case ACPResult:
		return map[string]any(typed)
	}

	var decoded map[string]any
	if err := decodeViaJSON(value, &decoded); err != nil {
		return nil
	}

	return decoded
}

func acpStringSlice(value any) []string {
	items := acpSliceItems(value)
	if len(items) == 0 {
		return nil
	}

	result := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := acpStringValue(item)
		if ok {
			result = append(result, text)
		}
	}

	return result
}

func acpMapString(input map[string]any, key string) string {
	if len(input) == 0 {
		return ""
	}

	value, exists := input[key]
	if !exists {
		return ""
	}

	text, _ := acpStringValue(value)
	return text
}

func acpStringValue(value any) (string, bool) {
	text, ok := value.(string)
	return text, ok
}

func acpBoolValue(value any) (bool, bool) {
	flag, ok := value.(bool)
	return flag, ok
}

func acpCloneStringSlice(values []string) []string {
	if values == nil {
		return nil
	}

	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func acpCloneNameValueEntries(values []AcpSessionMcpNameValue) []AcpSessionMcpNameValue {
	if values == nil {
		return nil
	}

	cloned := make([]AcpSessionMcpNameValue, len(values))
	copy(cloned, values)
	return cloned
}
