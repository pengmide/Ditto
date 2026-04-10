/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package mcpServices

import (
	"fmt"
	"log"
)

// TODO(refactor-go): Replace the file-local placeholders in this file with the
// direct Go mirrors of:
// - @office-ai/aioncli-core/dist/src/mcp/oauth-provider.js
// - @office-ai/aioncli-core/dist/src/mcp/oauth-token-storage.js
// - node:events EventEmitter
// - common/config/storage IMcpServer
//
// This file keeps those dependencies as explicit TODO call sites and does not
// locally shim their missing runtime behavior.

const OAUTHDisplayMessageEvent = "OAUTH_DISPLAY_MESSAGE_EVENT"

type MCPOAuthConfig struct {
	Enabled bool `json:"enabled"`
}

type MCPOAuthCredentials struct {
	Token *string `json:"token,omitempty"`
}

type MCPOAuthProvider interface {
	Authenticate(serverName string, config MCPOAuthConfig, url string) error
	GetValidToken(serverName string, config MCPOAuthConfig) (*string, error)
}

type MCPOAuthTokenStorage interface {
	GetCredentials(serverName string) (*MCPOAuthCredentials, error)
	IsTokenExpired(token string) bool
	DeleteCredentials(serverName string) error
	ListServers() ([]string, error)
}

type OAuthEventEmitter interface {
	On(event string, handler func(message string))
}

type mcpOAuthFetchOptions struct {
	Method  string
	Headers map[string]string
}

type mcpOAuthHTTPResponse interface {
	StatusCode() int
	Header(name string) *string
}

type mcpOAuthServerTransport struct {
	Type string  `json:"type"`
	URL  *string `json:"url,omitempty"`
}

type mcpOAuthServer struct {
	Name      string                  `json:"name"`
	Transport mcpOAuthServerTransport `json:"transport"`
}

type OAuthStatus struct {
	IsAuthenticated bool    `json:"isAuthenticated"`
	NeedsLogin      bool    `json:"needsLogin"`
	Error           *string `json:"error,omitempty"`
}

type OAuthLoginResult struct {
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`
}

/**
 * MCP OAuth 服务
 *
 * 负责管理 MCP 服务器的 OAuth 认证流程
 * 使用 @office-ai/aioncli-core 的 OAuth 功能
 */
type McpOAuthService struct {
	oauthProvider MCPOAuthProvider
	tokenStorage  MCPOAuthTokenStorage
	eventEmitter  OAuthEventEmitter
}

func NewMcpOAuthService() *McpOAuthService {
	tokenStorage := newMcpOAuthTokenStorage()
	oauthProvider := newMcpOAuthProvider(tokenStorage)
	eventEmitter := newMcpOAuthEventEmitter()

	service := &McpOAuthService{
		oauthProvider: oauthProvider,
		tokenStorage:  tokenStorage,
		eventEmitter:  eventEmitter,
	}

	// 监听 OAuth 显示消息事件
	if service.eventEmitter != nil {
		service.eventEmitter.On(OAUTHDisplayMessageEvent, func(message string) {
			log.Printf("[McpOAuthService] OAuth Message: %s", message)
			// TODO(refactor-go): Forward OAuth display messages to the renderer once
			// the mirrored bridge or websocket runtime exists.
		})
	}

	return service
}

func (s *McpOAuthService) CheckOAuthStatus(server mcpOAuthServer) OAuthStatus {
	tryAuthenticated := OAuthStatus{
		IsAuthenticated: true,
		NeedsLogin:      false,
	}

	tryUnauthenticated := func(err error) OAuthStatus {
		if err == nil {
			return OAuthStatus{
				IsAuthenticated: false,
				NeedsLogin:      false,
			}
		}

		log.Printf("[McpOAuthService] Error checking OAuth status: %v", err)
		errorText := err.Error()
		return OAuthStatus{
			IsAuthenticated: false,
			NeedsLogin:      false,
			Error:           &errorText,
		}
	}

	if server.Transport.Type != "http" && server.Transport.Type != "sse" {
		return tryAuthenticated
	}

	url := mcpOAuthServiceStringValue(server.Transport.URL)
	if url == "" {
		errorText := "No URL provided"
		return OAuthStatus{
			IsAuthenticated: false,
			NeedsLogin:      false,
			Error:           &errorText,
		}
	}

	response, err := mcpOAuthServiceFetch(url, mcpOAuthFetchOptions{
		Method: "GET",
		Headers: map[string]string{
			"Accept": "application/json",
		},
	})
	if err != nil {
		return tryUnauthenticated(err)
	}

	if response != nil && response.StatusCode() == 401 {
		wwwAuthenticate := response.Header("WWW-Authenticate")
		if mcpOAuthServiceStringValue(wwwAuthenticate) != "" {
			tokenStorage, err := s.requireTokenStorage()
			if err != nil {
				return tryUnauthenticated(err)
			}

			credentials, err := tokenStorage.GetCredentials(server.Name)
			if err != nil {
				return tryUnauthenticated(err)
			}

			if credentials != nil && credentials.Token != nil && *credentials.Token != "" {
				isExpired := tokenStorage.IsTokenExpired(*credentials.Token)
				if isExpired {
					errorText := "Token expired"
					return OAuthStatus{
						IsAuthenticated: false,
						NeedsLogin:      true,
						Error:           &errorText,
					}
				}

				return tryAuthenticated
			}

			return OAuthStatus{
				IsAuthenticated: false,
				NeedsLogin:      true,
			}
		}
	}

	return tryAuthenticated
}

func (s *McpOAuthService) Login(server mcpOAuthServer, oauthConfig *MCPOAuthConfig) OAuthLoginResult {
	if server.Transport.Type != "http" && server.Transport.Type != "sse" {
		errorText := "OAuth only supported for HTTP/SSE transport"
		return OAuthLoginResult{
			Success: false,
			Error:   &errorText,
		}
	}

	url := mcpOAuthServiceStringValue(server.Transport.URL)
	if url == "" {
		errorText := "No URL provided"
		return OAuthLoginResult{
			Success: false,
			Error:   &errorText,
		}
	}

	config := MCPOAuthConfig{
		Enabled: true,
	}
	if oauthConfig != nil {
		config = *oauthConfig
	}

	oauthProvider, err := s.requireOAuthProvider()
	if err != nil {
		log.Printf("[McpOAuthService] OAuth login failed: %v", err)
		errorText := err.Error()
		return OAuthLoginResult{
			Success: false,
			Error:   &errorText,
		}
	}

	if err := oauthProvider.Authenticate(server.Name, config, url); err != nil {
		log.Printf("[McpOAuthService] OAuth login failed: %v", err)
		errorText := err.Error()
		return OAuthLoginResult{
			Success: false,
			Error:   &errorText,
		}
	}

	log.Printf("[McpOAuthService] OAuth login successful for %s", server.Name)
	return OAuthLoginResult{Success: true}
}

func (s *McpOAuthService) GetValidToken(server mcpOAuthServer, oauthConfig *MCPOAuthConfig) *string {
	config := MCPOAuthConfig{
		Enabled: true,
	}
	if oauthConfig != nil {
		config = *oauthConfig
	}

	oauthProvider, err := s.requireOAuthProvider()
	if err != nil {
		log.Printf("[McpOAuthService] Failed to get valid token: %v", err)
		return nil
	}

	token, err := oauthProvider.GetValidToken(server.Name, config)
	if err != nil {
		log.Printf("[McpOAuthService] Failed to get valid token: %v", err)
		return nil
	}

	return token
}

func (s *McpOAuthService) Logout(serverName string) error {
	tokenStorage, err := s.requireTokenStorage()
	if err != nil {
		log.Printf("[McpOAuthService] Failed to logout: %v", err)
		return err
	}

	if err := tokenStorage.DeleteCredentials(serverName); err != nil {
		log.Printf("[McpOAuthService] Failed to logout: %v", err)
		return err
	}

	log.Printf("[McpOAuthService] Logged out from %s", serverName)
	return nil
}

func (s *McpOAuthService) GetAuthenticatedServers() []string {
	tokenStorage, err := s.requireTokenStorage()
	if err != nil {
		log.Printf("[McpOAuthService] Failed to list servers: %v", err)
		return []string{}
	}

	servers, err := tokenStorage.ListServers()
	if err != nil {
		log.Printf("[McpOAuthService] Failed to list servers: %v", err)
		return []string{}
	}

	return servers
}

func (s *McpOAuthService) GetEventEmitter() OAuthEventEmitter {
	return s.eventEmitter
}

func (s *McpOAuthService) requireOAuthProvider() (MCPOAuthProvider, error) {
	if s.oauthProvider == nil {
		return nil, mcpOAuthServiceTodo(
			"wire @office-ai/aioncli-core MCPOAuthProvider into process/services/mcpServices/McpOAuthService.go",
		)
	}

	return s.oauthProvider, nil
}

func (s *McpOAuthService) requireTokenStorage() (MCPOAuthTokenStorage, error) {
	if s.tokenStorage == nil {
		return nil, mcpOAuthServiceTodo(
			"wire @office-ai/aioncli-core MCPOAuthTokenStorage into process/services/mcpServices/McpOAuthService.go",
		)
	}

	return s.tokenStorage, nil
}

func newMcpOAuthTokenStorage() MCPOAuthTokenStorage {
	// TODO(refactor-go): Replace the placeholder below with the direct call:
	// return aioncoremcp.NewMCPOAuthTokenStorage()
	return nil
}

func newMcpOAuthProvider(tokenStorage MCPOAuthTokenStorage) MCPOAuthProvider {
	_ = tokenStorage

	// TODO(refactor-go): Replace the placeholder below with the direct call:
	// return aioncoremcp.NewMCPOAuthProvider(tokenStorage)
	return nil
}

func newMcpOAuthEventEmitter() OAuthEventEmitter {
	// TODO(refactor-go): Replace the placeholder below with the direct Go mirror
	// of node:events EventEmitter once that package exists.
	return nil
}

func mcpOAuthServiceFetch(url string, options mcpOAuthFetchOptions) (mcpOAuthHTTPResponse, error) {
	_, _ = url, options

	// TODO(refactor-go): Replace the placeholder below with the direct Go HTTP
	// runtime used by MCP OAuth status checks.
	return nil, mcpOAuthServiceTodo(
		"wire MCP OAuth HTTP fetch runtime in process/services/mcpServices/McpOAuthService.go",
	)
}

func mcpOAuthServiceStringValue(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func mcpOAuthServiceTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}

// McpOAuthServiceInstance mirrors the exported TS singleton `mcpOAuthService`.
var McpOAuthServiceInstance = NewMcpOAuthService()
