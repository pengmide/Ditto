/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package aionrs

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// TODO(refactor-go): Wire ResourcesPath() to the real standalone/Electron
// runtime equivalent of process.resourcesPath once that environment mirror is
// available as a stable Go import.
type binaryResolverRuntime interface {
	ResourcesPath() string
}

var (
	binaryResolverRuntimeMu  sync.RWMutex
	binaryResolverRuntimeRef binaryResolverRuntime
)

// AionrsDetectionResult mirrors detectAionrs() return shape from TypeScript.
type AionrsDetectionResult struct {
	Available bool    `json:"available"`
	Version   *string `json:"version,omitempty"`
	Path      *string `json:"path,omitempty"`
}

// RegisterBinaryResolverRuntime wires the external runtime used to resolve the
// bundled binary location.
func RegisterBinaryResolverRuntime(runtime binaryResolverRuntime) {
	binaryResolverRuntimeMu.Lock()
	binaryResolverRuntimeRef = runtime
	binaryResolverRuntimeMu.Unlock()
}

func currentBinaryResolverRuntime() binaryResolverRuntime {
	binaryResolverRuntimeMu.RLock()
	defer binaryResolverRuntimeMu.RUnlock()

	return binaryResolverRuntimeRef
}

func getBinaryName() string {
	if runtime.GOOS == "windows" {
		return "aionrs.exe"
	}

	return "aionrs"
}

// ResolveAionrsBinary mirrors resolveAionrsBinary() from TypeScript.
func ResolveAionrsBinary() *string {
	runtimeRef := currentBinaryResolverRuntime()
	if runtimeRef != nil {
		resourcesPath := runtimeRef.ResourcesPath()
		if resourcesPath != "" {
			runtimeKey := runtime.GOOS + "-" + runtime.GOARCH
			bundled := filepath.Join(resourcesPath, "bundled-aionrs", runtimeKey, getBinaryName())
			if fileExists(bundled) {
				return stringPtr(bundled)
			}
		}
	}

	resolved, err := exec.LookPath("aionrs")
	if err == nil && resolved != "" && fileExists(resolved) {
		return stringPtr(resolved)
	}

	return nil
}

// IsAionrsAvailable mirrors isAionrsAvailable() from TypeScript.
func IsAionrsAvailable() bool {
	return ResolveAionrsBinary() != nil
}

// DetectAionrs mirrors detectAionrs() from TypeScript.
func DetectAionrs() AionrsDetectionResult {
	binaryPath := ResolveAionrsBinary()
	if binaryPath == nil {
		return AionrsDetectionResult{Available: false}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	output, err := exec.CommandContext(ctx, *binaryPath, "--version").Output()
	if err != nil {
		return AionrsDetectionResult{
			Available: true,
			Path:      binaryPath,
		}
	}

	version := strings.TrimSpace(string(output))
	if version == "" {
		return AionrsDetectionResult{
			Available: true,
			Path:      binaryPath,
		}
	}

	return AionrsDetectionResult{
		Available: true,
		Version:   stringPtr(version),
		Path:      binaryPath,
	}
}

func fileExists(path string) bool {
	if path == "" {
		return false
	}

	info, err := os.Stat(path)
	if err != nil {
		return false
	}

	return !info.IsDir()
}

func stringPtr(value string) *string {
	return &value
}
