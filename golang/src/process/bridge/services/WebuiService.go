/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package services

import (
	"errors"
	"fmt"
	"log"
	"net"
	"strings"
	"sync"

	commontypes "ditto-golang/src/common/types"
	authrepository "ditto-golang/src/process/webserver/auth/repository"
	authservice "ditto-golang/src/process/webserver/auth/service"
	webconfig "ditto-golang/src/process/webserver/config"
)

var (
	webuiServiceWebServerFunctionsLoaded  bool
	webuiServiceGetInitialAdminPassword   func() *string
	webuiServiceClearInitialAdminPassword func()

	webuiServiceFunctionsMu sync.Mutex

	webuiServiceRuntimeMu sync.RWMutex
	webuiServiceRuntime   WebuiServiceRuntime
)

type webuiServiceNamespace struct{}

// WebuiService mirrors src/process/bridge/services/WebuiService.ts.
var WebuiService = webuiServiceNamespace{}

// WebuiServerInstance mirrors the inline webServerInstance shape used by the TS
// service. Server and WSS stay as direct dependency placeholders.
type WebuiServerInstance struct {
	Server      any
	WSS         any
	Port        int
	AllowRemote bool
}

// WebuiServiceRuntime wires the Go mirrors of:
// - src/process/webserver/index.ts getInitialAdminPassword()
// - src/process/webserver/index.ts clearInitialAdminPassword()
type WebuiServiceRuntime interface {
	GetInitialAdminPassword() *string
	ClearInitialAdminPassword()
}

// WebuiServiceResponse mirrors the TS handleAsync return shape.
type WebuiServiceResponse[T any] struct {
	Success bool    `json:"success"`
	Data    *T      `json:"data,omitempty"`
	Msg     *string `json:"msg,omitempty"`
}

// RegisterWebuiServiceRuntime wires the external webserver functions required
// by WebuiService without implementing them locally here.
func RegisterWebuiServiceRuntime(runtime WebuiServiceRuntime) {
	webuiServiceRuntimeMu.Lock()
	webuiServiceRuntime = runtime
	webuiServiceRuntimeMu.Unlock()

	webuiServiceFunctionsMu.Lock()
	webuiServiceWebServerFunctionsLoaded = false
	webuiServiceGetInitialAdminPassword = nil
	webuiServiceClearInitialAdminPassword = nil
	webuiServiceFunctionsMu.Unlock()
}

func currentWebuiServiceRuntime() WebuiServiceRuntime {
	webuiServiceRuntimeMu.RLock()
	defer webuiServiceRuntimeMu.RUnlock()

	return webuiServiceRuntime
}

// HandleAsync mirrors WebuiService.handleAsync().
//
// Go does not support generic methods on a zero-value namespace object, so this
// mirror is exposed as a package-level generic function instead of
// WebuiService.HandleAsync(...).
func HandleAsync[T any](
	handler func() (WebuiServiceResponse[T], error),
	context string,
) (result WebuiServiceResponse[T]) {
	normalizedContext := strings.TrimSpace(context)
	if normalizedContext == "" {
		normalizedContext = "Operation"
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[WebUI Service] %s error: %v", normalizedContext, recovered)
			message := webuiServiceRecoveredMessage(recovered, normalizedContext)
			result = WebuiServiceResponse[T]{
				Success: false,
				Msg:     &message,
			}
		}
	}()

	response, err := handler()
	if err != nil {
		log.Printf("[WebUI Service] %s error: %v", normalizedContext, err)
		message := err.Error()
		return WebuiServiceResponse[T]{
			Success: false,
			Msg:     &message,
		}
	}

	return response
}

// GetLanIP mirrors WebuiService.getLanIP().
func GetLanIP() *string {
	return WebuiService.GetLanIP()
}

// GetLanIP mirrors WebuiService.getLanIP().
func (webuiServiceNamespace) GetLanIP() *string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}

	for _, iface := range interfaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}

		for _, addr := range addrs {
			ip := webuiServiceExtractIP(addr)
			if ip == nil || ip.IsLoopback() {
				continue
			}

			ipv4 := ip.To4()
			if ipv4 == nil {
				continue
			}

			value := ipv4.String()
			return &value
		}
	}

	return nil
}

// GetAdminUser mirrors WebuiService.getAdminUser().
func GetAdminUser() (*authrepository.AuthUser, error) {
	return WebuiService.GetAdminUser()
}

// GetAdminUser mirrors WebuiService.getAdminUser().
func (service webuiServiceNamespace) GetAdminUser() (*authrepository.AuthUser, error) {
	if err := service.loadWebServerFunctions(); err != nil {
		return nil, err
	}

	adminUser, err := authrepository.UserRepository.GetSystemUser()
	if err != nil {
		return nil, err
	}
	if adminUser == nil {
		return nil, errors.New("WebUI user not found")
	}

	return adminUser, nil
}

// GetStatus mirrors WebuiService.getStatus().
func GetStatus(webServerInstance *WebuiServerInstance) (commontypes.WebUIStatus, error) {
	return WebuiService.GetStatus(webServerInstance)
}

// GetStatus mirrors WebuiService.getStatus().
func (service webuiServiceNamespace) GetStatus(
	webServerInstance *WebuiServerInstance,
) (commontypes.WebUIStatus, error) {
	if err := service.loadWebServerFunctions(); err != nil {
		return commontypes.WebUIStatus{}, err
	}

	adminUser, err := authrepository.UserRepository.GetSystemUser()
	if err != nil {
		return commontypes.WebUIStatus{}, err
	}

	running := webServerInstance != nil
	port := webconfig.SERVER_CONFIG.DEFAULT_PORT
	allowRemote := false
	if webServerInstance != nil {
		port = webServerInstance.Port
		allowRemote = webServerInstance.AllowRemote
	}

	localURL := fmt.Sprintf("http://localhost:%d", port)
	lanIP := service.GetLanIP()

	var networkURL *string
	if allowRemote && lanIP != nil {
		networkURL = webuiServiceStringPointer(
			fmt.Sprintf("http://%s:%d", *lanIP, port),
		)
	}

	adminUsername := webconfig.AUTH_CONFIG.DEFAULT_USER.USERNAME
	if adminUser != nil && adminUser.Username != "" {
		adminUsername = adminUser.Username
	}

	return commontypes.WebUIStatus{
		Running:         running,
		Port:            port,
		AllowRemote:     allowRemote,
		LocalURL:        localURL,
		NetworkURL:      networkURL,
		LANIP:           lanIP,
		AdminUsername:   adminUsername,
		InitialPassword: service.getInitialAdminPassword(),
	}, nil
}

// ChangePassword mirrors WebuiService.changePassword().
func ChangePassword(newPassword string) error {
	return WebuiService.ChangePassword(newPassword)
}

// ChangePassword mirrors WebuiService.changePassword().
func (service webuiServiceNamespace) ChangePassword(newPassword string) error {
	adminUser, err := service.GetAdminUser()
	if err != nil {
		return err
	}

	passwordValidation := authservice.ValidatePasswordStrength(newPassword)
	if !passwordValidation.IsValid {
		return errors.New(strings.Join(passwordValidation.Errors, "; "))
	}

	newPasswordHash := authservice.HashPassword(newPassword)
	if err := authrepository.UserRepository.UpdatePassword(adminUser.ID, newPasswordHash); err != nil {
		return err
	}

	authservice.InvalidateAllTokens()
	service.clearInitialAdminPassword()
	return nil
}

// ChangeUsername mirrors WebuiService.changeUsername().
func ChangeUsername(newUsername string) (string, error) {
	return WebuiService.ChangeUsername(newUsername)
}

// ChangeUsername mirrors WebuiService.changeUsername().
func (service webuiServiceNamespace) ChangeUsername(newUsername string) (string, error) {
	adminUser, err := service.GetAdminUser()
	if err != nil {
		return "", err
	}

	normalizedUsername := strings.TrimSpace(newUsername)

	usernameValidation := authservice.ValidateUsername(normalizedUsername)
	if !usernameValidation.IsValid {
		return "", errors.New(strings.Join(usernameValidation.Errors, "; "))
	}

	existingUser := authrepository.UserRepository.FindByUsername(normalizedUsername)
	if existingUser != nil && existingUser.ID != adminUser.ID {
		return "", errors.New("Username already exists")
	}

	if normalizedUsername == adminUser.Username {
		return adminUser.Username, nil
	}

	if err := authrepository.UserRepository.UpdateUsername(adminUser.ID, normalizedUsername); err != nil {
		return "", err
	}

	authservice.InvalidateAllTokens()
	return normalizedUsername, nil
}

// ResetPassword mirrors WebuiService.resetPassword().
func ResetPassword() (string, error) {
	return WebuiService.ResetPassword()
}

// ResetPassword mirrors WebuiService.resetPassword().
func (service webuiServiceNamespace) ResetPassword() (string, error) {
	adminUser, err := service.GetAdminUser()
	if err != nil {
		return "", err
	}

	newPassword := authservice.GenerateRandomPassword()
	newPasswordHash := authservice.HashPassword(newPassword)

	if err := authrepository.UserRepository.UpdatePassword(adminUser.ID, newPasswordHash); err != nil {
		return "", err
	}

	authservice.InvalidateAllTokens()
	service.clearInitialAdminPassword()
	return newPassword, nil
}

func (service webuiServiceNamespace) loadWebServerFunctions() error {
	webuiServiceFunctionsMu.Lock()
	defer webuiServiceFunctionsMu.Unlock()

	if webuiServiceWebServerFunctionsLoaded {
		return nil
	}

	runtime := currentWebuiServiceRuntime()
	if runtime == nil {
		return webuiServiceTodo(
			"wire process/webserver/index.getInitialAdminPassword() and clearInitialAdminPassword() before using WebuiService",
		)
	}

	webuiServiceGetInitialAdminPassword = runtime.GetInitialAdminPassword
	webuiServiceClearInitialAdminPassword = runtime.ClearInitialAdminPassword
	webuiServiceWebServerFunctionsLoaded = true
	return nil
}

func (webuiServiceNamespace) getInitialAdminPassword() *string {
	if webuiServiceGetInitialAdminPassword == nil {
		return nil
	}

	return webuiServiceGetInitialAdminPassword()
}

func (webuiServiceNamespace) clearInitialAdminPassword() {
	if webuiServiceClearInitialAdminPassword == nil {
		return
	}

	webuiServiceClearInitialAdminPassword()
}

func webuiServiceExtractIP(addr net.Addr) net.IP {
	switch value := addr.(type) {
	case *net.IPNet:
		return value.IP
	case *net.IPAddr:
		return value.IP
	default:
		return nil
	}
}

func webuiServiceStringPointer(value string) *string {
	return &value
}

func webuiServiceRecoveredMessage(recovered any, context string) string {
	if err, ok := recovered.(error); ok && err != nil {
		return err.Error()
	}

	return context + " failed"
}

func webuiServiceTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
