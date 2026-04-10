/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package main

import (
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// Standalone entry point — runs the WebServer without Electron.
//
// IMPORTANT: The TS source relies on import order side effects:
//  1. common/platform/register-node
//  2. common/adapter/standalone
//
// This Go mirror keeps those dependency edges explicit through runtime
// registration instead of importing package-incomplete external files here.

type serverWebServerInstance interface {
	WebSocketClients() []interface{ Terminate() }
	CloseWebSocket()
	CloseHTTP(done func())
	ActualPort() int
}

type serverRuntime interface {
	RegisterNodePlatform() error
	InitStandaloneAdapter() error
	InitBridgeStandalone() error
	StartWebServerWithInstance(port int, allowRemote bool) (serverWebServerInstance, error)
	CleanupWebAdapter()
	InitStorage() error
	InitializeExtensionRegistry() error
	InitializeChannelManager() error
	ShutdownChannelManager() error
	CloseDatabase()
	ResetPasswordCLI(username string) error
	ResolveResetPasswordUsername(argv []string) string
}

type serverExit struct {
	code int
}

func (exit serverExit) Error() string {
	return fmt.Sprintf("exit with code %d", exit.code)
}

var (
	port                = serverEnvInt("PORT", 3000)
	allowRemote         = os.Getenv("ALLOW_REMOTE") == "true"
	isResetPasswordMode = serverHasArg(os.Args, "--resetpass")

	serverInstance serverWebServerInstance

	serverRuntimeMu  sync.RWMutex
	serverRuntimeRef serverRuntime

	serverShutdownMu sync.Mutex
	isShuttingDown   bool
)

// RegisterServerRuntime wires the external dependencies consumed by this entry
// point without implementing them locally.
func RegisterServerRuntime(runtime serverRuntime) {
	serverRuntimeMu.Lock()
	serverRuntimeRef = runtime
	serverRuntimeMu.Unlock()
}

func currentServerRuntime() serverRuntime {
	serverRuntimeMu.RLock()
	defer serverRuntimeMu.RUnlock()

	return serverRuntimeRef
}

func currentServerRuntimeOrError() (serverRuntime, error) {
	runtime := currentServerRuntime()
	if runtime == nil {
		return nil, serverTodo("wire standalone runtime dependencies for src/server.ts")
	}

	return runtime, nil
}

func main() {
	runtime, err := currentServerRuntimeOrError()
	if err != nil {
		log.Printf("[server] Fatal error: %v", err)
		os.Exit(1)
	}

	if err := runtime.RegisterNodePlatform(); err != nil {
		log.Printf("[server] Fatal error: %v", err)
		os.Exit(1)
	}

	if err := runtime.InitStandaloneAdapter(); err != nil {
		log.Printf("[server] Fatal error: %v", err)
		os.Exit(1)
	}

	signals := make(chan os.Signal, 2)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(signals)

	go func() {
		for received := range signals {
			shutdown(received.String())
		}
	}()

	if err := runMain(runtime); err != nil {
		if exit, ok := err.(serverExit); ok {
			serverSafeCloseDatabase()
			os.Exit(exit.code)
		}

		log.Printf("[server] Fatal error: %v", err)
		serverSafeCloseDatabase()
		os.Exit(1)
	}

	select {}
}

func runMain(runtime serverRuntime) error {
	defer func() {
		// Node's process.on('exit') has no exact Go equivalent. Keep the same
		// final safety net intent for normal returns from main().
		if isResetPasswordMode {
			serverSafeCloseDatabase()
		}
	}()

	if isResetPasswordMode {
		username := runtime.ResolveResetPasswordUsername(os.Args)
		if err := runtime.ResetPasswordCLI(username); err != nil {
			return err
		}

		return serverExit{code: 0}
	}

	if err := runtime.InitStorage(); err != nil {
		return err
	}

	if err := runtime.InitializeExtensionRegistry(); err != nil {
		log.Printf("[server] Failed to initialize ExtensionRegistry: %v", err)
	}

	if err := runtime.InitializeChannelManager(); err != nil {
		log.Printf("[server] Failed to initialize ChannelManager: %v", err)
	}

	if err := runtime.InitBridgeStandalone(); err != nil {
		return err
	}

	instance, err := runtime.StartWebServerWithInstance(port, allowRemote)
	if err != nil {
		return err
	}

	serverInstance = instance
	actualPort := port
	if instance != nil && instance.ActualPort() > 0 {
		actualPort = instance.ActualPort()
	}
	log.Printf(
		"[server] WebUI running on http://%s:%d",
		serverHostLabel(allowRemote),
		actualPort,
	)

	return nil
}

func shutdown(signalName string) {
	serverShutdownMu.Lock()
	if isShuttingDown {
		serverShutdownMu.Unlock()
		log.Printf("[server] Received second %s, forcing exit...", signalName)
		serverSafeCloseDatabase()
		os.Exit(0)
		return
	}

	isShuttingDown = true
	serverShutdownMu.Unlock()

	log.Printf("[server] Received %s, shutting down...", signalName)

	go func() {
		runtime := currentServerRuntime()
		if runtime != nil {
			if err := runtime.ShutdownChannelManager(); err != nil {
				log.Printf("[server] ChannelManager shutdown error: %v", err)
			}
		}

		exitOnce := sync.Once{}
		exitNow := func() {
			exitOnce.Do(func() {
				os.Exit(0)
			})
		}

		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					log.Printf("[server] Shutdown error: %v", recovered)
				}
			}()

			if runtime != nil {
				runtime.CleanupWebAdapter()
			}

			serverSafeCloseDatabase()

			if serverInstance != nil {
				for _, client := range serverInstance.WebSocketClients() {
					if client != nil {
						client.Terminate()
					}
				}

				serverInstance.CloseWebSocket()
				serverInstance.CloseHTTP(func() {
					exitNow()
				})
			}
		}()

		time.AfterFunc(time.Second, func() {
			exitNow()
		})
	}()
}

func serverSafeCloseDatabase() {
	runtime := currentServerRuntime()
	if runtime == nil {
		return
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("[server] CloseDatabase error: %v", recovered)
		}
	}()

	runtime.CloseDatabase()
}

func serverEnvInt(key string, fallback int) int {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}

	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}

	return value
}

func serverHasArg(argv []string, needle string) bool {
	for _, argument := range argv {
		if argument == needle {
			return true
		}
	}

	return false
}

func serverHostLabel(remote bool) string {
	if remote {
		return "0.0.0.0"
	}

	return "localhost"
}

func serverTodo(message string) error {
	return fmt.Errorf("TODO(refactor-go): %s", message)
}
