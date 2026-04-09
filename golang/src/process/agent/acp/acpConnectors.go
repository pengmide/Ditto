/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package acp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	types "ditto-golang/src/common/types"
	processutils "ditto-golang/src/process/utils"
)

// TODO(refactor-go): This file intentionally keeps direct dependencies on the
// process utils layer to stay 1:1 with src/process/agent/acp/acpConnectors.ts.
// The following external functions are expected to be implemented in their
// mirrored Go files:
// - processutils.GetEnhancedEnv
// - processutils.FindSuitableNodeBin
// - processutils.GetNpxCacheDir
// - processutils.GetWindowsShellExecutionOptions
// - processutils.ResolveNpxPath
// - processutils.MainLog
// - processutils.MainWarn

const defaultGenericACPArg = "--experimental-acp"

var (
	codexPackageNotFoundPattern = regexp.MustCompile(`Cannot find package '(@zed-industries/codex-acp-[^']+)'`)
	codexBinaryMissingPattern   = regexp.MustCompile(`Failed to locate (@zed-industries/codex-acp-[^\s]+) binary`)
	nodeVersionPattern          = regexp.MustCompile(`^v(\d+)\.(\d+)\.`)
)

// ACPPerfLog enables ACP performance diagnostics via ACP_PERF=1.
var ACPPerfLog = os.Getenv("ACP_PERF") == "1"

// ChildProcess mirrors the subset of Node's ChildProcess that AcpConnection will need.
type ChildProcess struct {
	Cmd    *exec.Cmd
	Stdin  io.WriteCloser
	Stdout io.ReadCloser
	Stderr io.ReadCloser
}

type GenericSpawnOptions struct {
	Cwd   string
	Env   map[string]string
	Shell bool
}

type GenericSpawnConfig struct {
	Command string
	Args    []string
	Options GenericSpawnOptions
}

type SpawnResult struct {
	Child      *ChildProcess
	IsDetached bool
}

type NpxPrepareResult struct {
	CleanEnv   map[string]string
	NpxCommand string
	ExtraArgs  []string
}

type NpxConnectHooks struct {
	Setup   func(result SpawnResult) error
	Cleanup func() error
}

type npxSpawnOptions struct {
	ExtraArgs []string
	Detached  bool
}

type connectNpxBackendConfig struct {
	Backend    string
	NpxPackage string
	PrepareFn  func() (NpxPrepareResult, error)
	WorkingDir string
	Setup      func(result SpawnResult) error
	Cleanup    func() error
	ExtraArgs  []string
	Detached   bool
}

type codexRuntimeDiagnostics struct {
	BridgeVersion     string `json:"bridgeVersion"`
	BridgePackage     string `json:"bridgePackage"`
	CodexCLIVersion   string `json:"codexCliVersion"`
	LoginStatus       string `json:"loginStatus"`
	HasCodexAPIKey    bool   `json:"hasCodexApiKey"`
	HasOpenAIAPIKey   bool   `json:"hasOpenAiApiKey"`
	HasChatGPTSession bool   `json:"hasChatGptSession"`
}

type cachedCodexAcpBinary struct {
	BinaryPath       string
	PackageSpecifier string
}

func resolveCodexAcpPlatformPackage() *string {
	switch runtime.GOOS {
	case "windows":
		switch runtime.GOARCH {
		case "amd64":
			return acpConnectorStringPtr("@zed-industries/codex-acp-win32-x64")
		case "arm64":
			return acpConnectorStringPtr("@zed-industries/codex-acp-win32-arm64")
		}
	case "linux":
		switch runtime.GOARCH {
		case "amd64":
			return acpConnectorStringPtr("@zed-industries/codex-acp-linux-x64")
		case "arm64":
			return acpConnectorStringPtr("@zed-industries/codex-acp-linux-arm64")
		}
	case "darwin":
		switch runtime.GOARCH {
		case "amd64":
			return acpConnectorStringPtr("@zed-industries/codex-acp-darwin-x64")
		case "arm64":
			return acpConnectorStringPtr("@zed-industries/codex-acp-darwin-arm64")
		}
	}

	return nil
}

func resolveCodexAcpPlatformPackageSpecifier(packageName string) string {
	if runtime.GOOS == "windows" {
		return packageName + "@" + types.CodexACPBridgeVersion
	}

	return packageName
}

func resolvePreferredCodexAcpPlatformPackage() *string {
	packageName := resolveCodexAcpPlatformPackage()
	if packageName == nil {
		return nil
	}

	return acpConnectorStringPtr(resolveCodexAcpPlatformPackageSpecifier(*packageName))
}

func shouldPreferDirectCodexAcpPackage() bool {
	return runtime.GOOS == "windows" || runtime.GOOS == "linux"
}

func extractCodexPlatformPackageFromError(errorMessage string) *string {
	if matches := codexPackageNotFoundPattern.FindStringSubmatch(errorMessage); len(matches) > 1 {
		return acpConnectorStringPtr(matches[1])
	}

	if matches := codexBinaryMissingPattern.FindStringSubmatch(errorMessage); len(matches) > 1 {
		return acpConnectorStringPtr(matches[1])
	}

	return nil
}

func isCodexMetaPackageOptionalDependencyError(errorMessage string) bool {
	if strings.Contains(errorMessage, "optional dependency was not installed") {
		return true
	}

	return strings.Contains(errorMessage, "@zed-industries/codex-acp") &&
		regexp.MustCompile(`ERR_MODULE_NOT_FOUND|Cannot find package|Failed to locate .* binary`).MatchString(errorMessage)
}

// PrepareCleanEnv prepares a clean environment for ACP backends.
func PrepareCleanEnv() map[string]string {
	cleanEnv := processutils.GetEnhancedEnv(nil)
	delete(cleanEnv, "NODE_OPTIONS")
	delete(cleanEnv, "NODE_INSPECT")
	delete(cleanEnv, "NODE_DEBUG")
	delete(cleanEnv, "CLAUDECODE")

	for key := range cleanEnv {
		if strings.HasPrefix(key, "npm_") {
			delete(cleanEnv, key)
		}
	}

	return cleanEnv
}

// EnsureMinNodeVersion pre-checks Node.js version and auto-corrects PATH if too old.
func EnsureMinNodeVersion(cleanEnv map[string]string, minMajor int, minMinor int, backendLabel string) error {
	nodeCommand := "node"
	if runtime.GOOS == "windows" {
		nodeCommand = "node.exe"
	}

	detectedVersion, err := runCommand(cleanEnv, 5*time.Second, nodeCommand, []string{"--version"})
	if err != nil {
		log.Printf("[ACP] Node.js version check skipped: node not found in PATH")
		return nil
	}

	detectedVersion = strings.TrimSpace(detectedVersion)
	versionTooOld := false

	if matches := nodeVersionPattern.FindStringSubmatch(detectedVersion); len(matches) == 3 {
		major, majorErr := strconv.Atoi(matches[1])
		minor, minorErr := strconv.Atoi(matches[2])
		if majorErr == nil && minorErr == nil {
			versionTooOld = major < minMajor || (major == minMajor && minor < minMinor)
		}
	}

	if !versionTooOld {
		return nil
	}

	suitableBinDir := processutils.FindSuitableNodeBin(minMajor, minMinor)
	if suitableBinDir == "" {
		return fmt.Errorf(
			"Node.js %s is too old for %s. Minimum required: v%d.%d.0. Please upgrade Node.js: https://nodejs.org/",
			detectedVersion,
			backendLabel,
			minMajor,
			minMinor,
		)
	}

	pathValue := cleanEnv["PATH"]
	cleanEnv["PATH"] = suitableBinDir + string(os.PathListSeparator) + pathValue

	correctedVersion, correctedErr := runCommand(cleanEnv, 5*time.Second, nodeCommand, []string{"--version"})
	if correctedErr != nil {
		log.Printf("[ACP] PATH corrected with %s but node verification failed, proceeding anyway", suitableBinDir)
		return nil
	}

	log.Printf(
		"[ACP] Node.js %s is below v%d.%d.0, auto-corrected to %s from: %s",
		detectedVersion,
		minMajor,
		minMinor,
		strings.TrimSpace(correctedVersion),
		suitableBinDir,
	)

	return nil
}

// CreateGenericSpawnConfig creates spawn configuration for ACP CLI commands.
func CreateGenericSpawnConfig(
	cliPath string,
	workingDir string,
	acpArgs []string,
	customEnv map[string]string,
	prebuiltEnv map[string]string,
) GenericSpawnConfig {
	env := prebuiltEnv
	if env == nil {
		env = processutils.GetEnhancedEnv(customEnv)
	}

	effectiveAcpArgs := acpArgs
	if acpArgs == nil {
		effectiveAcpArgs = []string{defaultGenericACPArg}
	}

	isWindows := runtime.GOOS == "windows"
	spawnCommand := ""
	spawnArgs := make([]string, 0)

	if strings.HasPrefix(cliPath, "npx ") {
		parts := splitCommandString(cliPath)
		spawnCommand = processutils.ResolveNpxPath(env)
		spawnArgs = append(spawnArgs, parts[1:]...)
		spawnArgs = append(spawnArgs, effectiveAcpArgs...)
	} else if isWindows {
		spawnCommand = `chcp 65001 >nul && "` + cliPath + `"`
		spawnArgs = append(spawnArgs, effectiveAcpArgs...)
	} else {
		parts := splitCommandString(cliPath)
		if len(parts) > 0 {
			spawnCommand = parts[0]
			spawnArgs = append(spawnArgs, parts[1:]...)
		}
		spawnArgs = append(spawnArgs, effectiveAcpArgs...)
	}

	return GenericSpawnConfig{
		Command: spawnCommand,
		Args:    spawnArgs,
		Options: GenericSpawnOptions{
			Cwd:   workingDir,
			Env:   env,
			Shell: isWindows,
		},
	}
}

func SpawnNpxBackend(
	backend string,
	npxPackage string,
	npxCommand string,
	cleanEnv map[string]string,
	workingDir string,
	isWindows bool,
	preferOffline bool,
	options *npxSpawnOptions,
) (SpawnResult, error) {
	extraArgs := []string{}
	detached := false
	if options != nil {
		extraArgs = options.ExtraArgs
		detached = options.Detached
	}

	spawnArgs := []string{"--yes"}
	if preferOffline {
		spawnArgs = append(spawnArgs, "--prefer-offline")
	}
	spawnArgs = append(spawnArgs, npxPackage)
	spawnArgs = append(spawnArgs, extraArgs...)

	spawnStart := time.Now()
	effectiveCommand := npxCommand
	if isWindows {
		effectiveCommand = `chcp 65001 >nul && "` + npxCommand + `"`
	}

	result, err := startManagedCommand(GenericSpawnConfig{
		Command: effectiveCommand,
		Args:    spawnArgs,
		Options: GenericSpawnOptions{
			Cwd:   workingDir,
			Env:   cleanEnv,
			Shell: isWindows,
		},
	}, detached)
	if err != nil {
		return SpawnResult{}, err
	}

	if ACPPerfLog {
		log.Printf(
			"[ACP-PERF] %s: process spawned %dms (preferOffline=%t)",
			backend,
			time.Since(spawnStart).Milliseconds(),
			preferOffline,
		)
	}

	return result, nil
}

func prepareClaude() (NpxPrepareResult, error) {
	cleanEnv := PrepareCleanEnv()
	if err := EnsureMinNodeVersion(cleanEnv, 20, 10, "Claude ACP bridge"); err != nil {
		return NpxPrepareResult{}, err
	}

	return NpxPrepareResult{
		CleanEnv:   cleanEnv,
		NpxCommand: processutils.ResolveNpxPath(cleanEnv),
	}, nil
}

func prepareCodex(codexAcpPackage string) (NpxPrepareResult, error) {
	if codexAcpPackage == "" {
		codexAcpPackage = types.CodexACPNPXPackage
	}

	cleanEnv := PrepareCleanEnv()
	if err := EnsureMinNodeVersion(cleanEnv, 20, 10, "Codex ACP bridge"); err != nil {
		return NpxPrepareResult{}, err
	}

	codexCommand := "codex"
	if runtime.GOOS == "windows" {
		codexCommand = "codex.cmd"
	}

	// TODO(refactor-go): Thread processutils.GetWindowsShellExecutionOptions into
	// the concrete exec layer once golang/src/process/utils/shellEnv.go is ported.
	_ = processutils.GetWindowsShellExecutionOptions()

	diagnostics := codexRuntimeDiagnostics{
		BridgeVersion:     types.CodexACPBridgeVersion,
		BridgePackage:     codexAcpPackage,
		CodexCLIVersion:   "unknown",
		LoginStatus:       "unknown",
		HasCodexAPIKey:    cleanEnv["CODEX_API_KEY"] != "",
		HasOpenAIAPIKey:   cleanEnv["OPENAI_API_KEY"] != "",
		HasChatGPTSession: false,
	}

	if stdout, err := runCommand(cleanEnv, 5*time.Second, codexCommand, []string{"--version"}); err == nil {
		trimmed := strings.TrimSpace(stdout)
		if trimmed != "" {
			diagnostics.CodexCLIVersion = trimmed
		}
	} else {
		processutils.MainWarn("[ACP codex]", "Failed to read codex CLI version", err)
	}

	if stdout, err := runCommand(cleanEnv, 5*time.Second, codexCommand, []string{"login", "status"}); err == nil {
		trimmed := strings.TrimSpace(stdout)
		if trimmed != "" {
			diagnostics.LoginStatus = trimmed
		}
		diagnostics.HasChatGPTSession = strings.Contains(strings.ToLower(diagnostics.LoginStatus), "chatgpt")
	} else {
		processutils.MainWarn("[ACP codex]", "Failed to read codex login status", err)
	}

	processutils.MainLog("[ACP codex]", "Runtime diagnostics", diagnostics)

	return NpxPrepareResult{
		CleanEnv:   cleanEnv,
		NpxCommand: processutils.ResolveNpxPath(cleanEnv),
	}, nil
}

func resolveCachedCodexAcpBinary() (*cachedCodexAcpBinary, error) {
	packageName := resolveCodexAcpPlatformPackage()
	if packageName == nil {
		return nil, nil
	}

	packageDirName := strings.Replace(*packageName, "@zed-industries/", "", 1)
	binaryName := "codex-acp"
	if runtime.GOOS == "windows" {
		binaryName = "codex-acp.exe"
	}

	npxCacheDir := processutils.GetNpxCacheDir()
	entries, err := os.ReadDir(npxCacheDir)
	if err != nil {
		return nil, nil
	}

	var selectedBinaryPath string
	selectedMtime := int64(-1)

	for _, entry := range entries {
		candidatePath := filepath.Join(
			npxCacheDir,
			entry.Name(),
			"node_modules",
			"@zed-industries",
			packageDirName,
			"bin",
			binaryName,
		)

		stat, statErr := os.Stat(candidatePath)
		if statErr != nil || stat.IsDir() {
			continue
		}

		mtime := stat.ModTime().UnixMilli()
		if mtime > selectedMtime {
			selectedBinaryPath = candidatePath
			selectedMtime = mtime
		}
	}

	if selectedBinaryPath == "" {
		return nil, nil
	}

	return &cachedCodexAcpBinary{
		BinaryPath:       selectedBinaryPath,
		PackageSpecifier: resolveCodexAcpPlatformPackageSpecifier(*packageName),
	}, nil
}

func prepareCodebuddy() (NpxPrepareResult, error) {
	cleanEnv := PrepareCleanEnv()
	if err := EnsureMinNodeVersion(cleanEnv, 20, 10, "CodeBuddy ACP"); err != nil {
		return NpxPrepareResult{}, err
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = ""
	}

	mcpConfigPath := filepath.Join(homeDir, ".codebuddy", "mcp.json")
	extraArgs := make([]string, 0, 2)

	if _, statErr := os.Stat(mcpConfigPath); statErr == nil {
		extraArgs = append(extraArgs, "--mcp-config", mcpConfigPath)
		processutils.MainLog("[ACP]", fmt.Sprintf("Loading CodeBuddy MCP config from %s", mcpConfigPath), nil)
	} else {
		processutils.MainWarn("[ACP]", "No CodeBuddy MCP config found, starting without MCP servers", nil)
	}

	return NpxPrepareResult{
		CleanEnv:   cleanEnv,
		NpxCommand: processutils.ResolveNpxPath(cleanEnv),
		ExtraArgs:  extraArgs,
	}, nil
}

// SpawnGenericBackend spawns a generic ACP backend with clean env and Node version checks.
func SpawnGenericBackend(
	backend string,
	cliPath string,
	workingDir string,
	acpArgs []string,
	customEnv map[string]string,
) (SpawnResult, error) {
	if err := os.MkdirAll(workingDir, 0o755); err != nil {
		// Best-effort: if mkdir fails, let spawn report the actual error.
	}

	cleanEnv := PrepareCleanEnv()
	for key, value := range customEnv {
		cleanEnv[key] = value
	}

	if err := EnsureMinNodeVersion(cleanEnv, 18, 17, backend+" ACP"); err != nil {
		return SpawnResult{}, err
	}

	spawnStart := time.Now()
	detached := runtime.GOOS != "windows"
	config := CreateGenericSpawnConfig(cliPath, workingDir, acpArgs, nil, cleanEnv)
	result, err := startManagedCommand(config, detached)
	if err != nil {
		return SpawnResult{}, err
	}

	if ACPPerfLog {
		log.Printf("[ACP-PERF] connect: %s process spawned %dms", backend, time.Since(spawnStart).Milliseconds())
	}

	return result, nil
}

func connectNpxBackend(config connectNpxBackendConfig) error {
	envStart := time.Now()
	prepared, err := config.PrepareFn()
	if err != nil {
		return err
	}

	if ACPPerfLog {
		log.Printf("[ACP-PERF] %s: env prepared %dms", config.Backend, time.Since(envStart).Milliseconds())
	}

	isWindows := runtime.GOOS == "windows"
	options := &npxSpawnOptions{
		ExtraArgs: append(append([]string{}, config.ExtraArgs...), prepared.ExtraArgs...),
		Detached:  config.Detached,
	}

	firstResult, err := SpawnNpxBackend(
		config.Backend,
		config.NpxPackage,
		prepared.NpxCommand,
		prepared.CleanEnv,
		config.WorkingDir,
		isWindows,
		true,
		options,
	)
	if err == nil {
		err = config.Setup(firstResult)
	}
	if err == nil {
		return nil
	}

	log.Printf("[ACP] %s --prefer-offline failed, retrying with fresh registry lookup: %s", config.Backend, err.Error())

	if cleanupErr := config.Cleanup(); cleanupErr != nil {
		log.Printf("[ACP] %s cleanup before retry failed: %v", config.Backend, cleanupErr)
	}

	secondResult, secondErr := SpawnNpxBackend(
		config.Backend,
		config.NpxPackage,
		prepared.NpxCommand,
		prepared.CleanEnv,
		config.WorkingDir,
		isWindows,
		false,
		options,
	)
	if secondErr != nil {
		return secondErr
	}

	return config.Setup(secondResult)
}

// ConnectClaude connects to the Claude ACP bridge via npx.
func ConnectClaude(workingDir string, hooks NpxConnectHooks) error {
	return connectNpxBackend(connectNpxBackendConfig{
		Backend:    "claude",
		NpxPackage: types.ClaudeACPNPXPackage,
		PrepareFn:  prepareClaude,
		WorkingDir: workingDir,
		Setup:      hooks.Setup,
		Cleanup:    hooks.Cleanup,
		Detached:   runtime.GOOS != "windows",
	})
}

// ConnectCodex connects to the Codex ACP bridge via npx.
func ConnectCodex(workingDir string, hooks NpxConnectHooks) error {
	cachedBinary, _ := resolveCachedCodexAcpBinary()
	if cachedBinary != nil {
		cachedPrepared, err := prepareCodex(cachedBinary.PackageSpecifier)
		if err == nil {
			config := CreateGenericSpawnConfig(
				cachedBinary.BinaryPath,
				workingDir,
				[]string{},
				nil,
				cachedPrepared.CleanEnv,
			)
			result, spawnErr := startManagedCommand(config, false)
			if spawnErr == nil {
				processutils.MainLog("[ACP codex]", "Using cached platform binary", map[string]string{
					"binaryPath":    cachedBinary.BinaryPath,
					"bridgePackage": cachedBinary.PackageSpecifier,
				})
				if setupErr := hooks.Setup(result); setupErr == nil {
					return nil
				} else {
					err = setupErr
				}
			} else {
				err = spawnErr
			}
		}

		if err != nil {
			_ = hooks.Cleanup()
			processutils.MainWarn(
				"[ACP codex]",
				fmt.Sprintf(
					"Cached platform binary failed, falling back to package resolution: %s",
					cachedBinary.PackageSpecifier,
				),
				err.Error(),
			)
		}
	}

	codexPlatformPackage := resolvePreferredCodexAcpPlatformPackage()
	preferDirectPackage := codexPlatformPackage != nil && shouldPreferDirectCodexAcpPackage()
	codexPackageCandidates := make([]string, 0, 2)

	if preferDirectPackage {
		codexPackageCandidates = append(codexPackageCandidates, *codexPlatformPackage, types.CodexACPNPXPackage)
	} else {
		codexPackageCandidates = append(codexPackageCandidates, types.CodexACPNPXPackage)
		if codexPlatformPackage != nil {
			codexPackageCandidates = append(codexPackageCandidates, *codexPlatformPackage)
		}
	}

	var lastErr error

	for index, npxPackage := range codexPackageCandidates {
		err := connectNpxBackend(connectNpxBackendConfig{
			Backend:    "codex",
			NpxPackage: npxPackage,
			PrepareFn: func() (NpxPrepareResult, error) {
				return prepareCodex(npxPackage)
			},
			WorkingDir: workingDir,
			Setup:      hooks.Setup,
			Cleanup:    hooks.Cleanup,
		})
		if err == nil {
			return nil
		}

		lastErr = err
		fallbackPackageName := extractCodexPlatformPackageFromError(lastErr.Error())
		var fallbackPackage string
		if fallbackPackageName != nil {
			fallbackPackage = resolveCodexAcpPlatformPackageSpecifier(*fallbackPackageName)
		}

		canRetryWithPlatformPackage := index == 0 &&
			!preferDirectPackage &&
			codexPlatformPackage != nil &&
			npxPackage == types.CodexACPNPXPackage &&
			isCodexMetaPackageOptionalDependencyError(lastErr.Error())
		hasRemainingCandidates := index < len(codexPackageCandidates)-1

		_ = hooks.Cleanup()

		if canRetryWithPlatformPackage {
			if fallbackPackage != "" && !containsString(codexPackageCandidates, fallbackPackage) {
				codexPackageCandidates = append(codexPackageCandidates, fallbackPackage)
			}

			processutils.MainWarn(
				"[ACP codex]",
				fmt.Sprintf(
					"Meta bridge package failed to install its platform binary, retrying with direct package: %s",
					*codexPlatformPackage,
				),
				lastErr.Error(),
			)
			continue
		}

		if hasRemainingCandidates {
			processutils.MainWarn(
				"[ACP codex]",
				fmt.Sprintf("Bridge package failed, retrying alternate package: %s", npxPackage),
				lastErr.Error(),
			)
			continue
		}

		return lastErr
	}

	if lastErr == nil {
		lastErr = errors.New("failed to start codex ACP bridge")
	}

	return lastErr
}

// ConnectCodebuddy connects to CodeBuddy ACP via npx.
func ConnectCodebuddy(workingDir string, hooks NpxConnectHooks) error {
	return connectNpxBackend(connectNpxBackendConfig{
		Backend:    "codebuddy",
		NpxPackage: types.CodeBuddyACPNPXPackage,
		PrepareFn:  prepareCodebuddy,
		WorkingDir: workingDir,
		Setup:      hooks.Setup,
		Cleanup:    hooks.Cleanup,
		ExtraArgs:  []string{"--acp"},
		Detached:   runtime.GOOS != "windows",
	})
}

func startManagedCommand(config GenericSpawnConfig, detached bool) (SpawnResult, error) {
	cmd := buildExecCommand(config)
	cmd.Dir = config.Options.Cwd
	cmd.Env = acpConnectorEnvMapToSlice(config.Options.Env)

	// TODO(refactor-go): Mirror child_process detached/session semantics with
	// platform-specific SysProcAttr once process lifecycle helpers are ported.
	_ = detached

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return SpawnResult{}, err
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return SpawnResult{}, err
	}

	stderr, err := cmd.StderrPipe()
	if err != nil {
		return SpawnResult{}, err
	}

	if err := cmd.Start(); err != nil {
		return SpawnResult{}, err
	}

	return SpawnResult{
		Child: &ChildProcess{
			Cmd:    cmd,
			Stdin:  stdin,
			Stdout: stdout,
			Stderr: stderr,
		},
		IsDetached: detached,
	}, nil
}

func buildExecCommand(config GenericSpawnConfig) *exec.Cmd {
	if config.Options.Shell {
		fullCommand := config.Command
		if len(config.Args) > 0 {
			fullCommand = fullCommand + " " + joinShellArgs(config.Args)
		}

		if runtime.GOOS == "windows" {
			return exec.Command("cmd", "/C", fullCommand)
		}

		return exec.Command("sh", "-c", fullCommand)
	}

	return exec.Command(config.Command, config.Args...)
}

func runCommand(env map[string]string, timeout time.Duration, name string, args []string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = acpConnectorEnvMapToSlice(env)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return stdout.String(), fmt.Errorf("command timed out: %s %s", name, strings.Join(args, " "))
	}
	if err != nil {
		trimmedStderr := strings.TrimSpace(stderr.String())
		if trimmedStderr != "" {
			return stdout.String(), fmt.Errorf("%w: %s", err, trimmedStderr)
		}
		return stdout.String(), err
	}

	return stdout.String(), nil
}

func acpConnectorEnvMapToSlice(env map[string]string) []string {
	if env == nil {
		return nil
	}

	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	values := make([]string, 0, len(keys))
	for _, key := range keys {
		values = append(values, key+"="+env[key])
	}

	return values
}

func splitCommandString(command string) []string {
	return strings.Fields(command)
}

func joinShellArgs(args []string) string {
	quoted := make([]string, 0, len(args))
	for _, arg := range args {
		quoted = append(quoted, quoteShellArg(arg))
	}

	return strings.Join(quoted, " ")
}

func quoteShellArg(arg string) string {
	if arg == "" {
		return `""`
	}

	if runtime.GOOS == "windows" {
		replaced := strings.ReplaceAll(arg, `"`, `\"`)
		if strings.ContainsAny(replaced, " \t") {
			return `"` + replaced + `"`
		}
		return replaced
	}

	if strings.ContainsAny(arg, " \t'\"\\$&;|<>*?()[]{}") {
		return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
	}

	return arg
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}

	return false
}

func acpConnectorStringPtr(value string) *string {
	return &value
}
