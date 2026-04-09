/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

/**
 * Shell environment utilities for the main process.
 *
 * Loads environment variables from the user's login shell so that child
 * processes spawned by Electron (e.g. npx, codex, goose ...) inherit the
 * correct PATH, SSL certificates, and authentication tokens — even when
 * the app is launched from Finder / launchd instead of a terminal.
 */

var shellEnvPerfLog = os.Getenv("ACP_PERF") == "1"

var shellInheritedEnvVars = []string{
	"PATH", // Required for finding CLI tools (e.g., ~/.npm-global/bin, ~/.nvm/...)
	"NODE_EXTRA_CA_CERTS",
	"SSL_CERT_FILE",
	"SSL_CERT_DIR",
	"REQUESTS_CA_BUNDLE",
	"CURL_CA_BUNDLE",
	"NODE_TLS_REJECT_UNAUTHORIZED",
	"ANTHROPIC_AUTH_TOKEN", // Claude authentication (#776)
	"ANTHROPIC_API_KEY",
	"ANTHROPIC_BASE_URL",
}

var shellInheritedEnvVarSet = func() map[string]struct{} {
	result := make(map[string]struct{}, len(shellInheritedEnvVars))
	for _, key := range shellInheritedEnvVars {
		result[key] = struct{}{}
	}
	return result
}()

var shellEnvVarStartRe = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=(.*)`)

var shellEnvCacheMu sync.Mutex

// Cache for shell environment (loaded once per session)
var cachedShellEnv map[string]string

// Separate cache for full (unfiltered) shell environment
var cachedFullShellEnv map[string]string

type WindowsShellExecutionOptions struct {
	Shell       bool `json:"shell,omitempty"`
	WindowsHide bool `json:"windowsHide,omitempty"`
}

// Load environment variables from user's login shell.
// Captures variables set in .bashrc, .zshrc, .bash_profile, etc.
//
// 从用户的登录 shell 加载环境变量。
// 捕获 .bashrc、.zshrc、.bash_profile 等配置中设置的变量。
func loadShellEnvironment() map[string]string {
	shellEnvCacheMu.Lock()
	defer shellEnvCacheMu.Unlock()

	if cachedShellEnv != nil {
		return cachedShellEnv
	}

	startTime := time.Now()
	cachedShellEnv = map[string]string{}

	// Skip on Windows - shell config loading not needed
	if runtime.GOOS == "windows" {
		if shellEnvPerfLog {
			log.Printf("[ShellEnv] connect: shell env skipped (Windows) %dms", time.Since(startTime).Milliseconds())
		}
		return cachedShellEnv
	}

	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}
	if !filepath.IsAbs(shell) {
		log.Printf("[ShellEnv] SHELL is not an absolute path, skipping shell env loading: %s", shell)
		return cachedShellEnv
	}

	output, err := runShellEnvCommand(shell)
	if err != nil {
		// Silent fail - shell environment loading is best-effort
		log.Printf("[ShellEnv] Failed to load shell environment: %s", err.Error())
		if shellEnvPerfLog {
			log.Printf("[ShellEnv] connect: shell env loaded %dms", time.Since(startTime).Milliseconds())
		}
		return cachedShellEnv
	}

	// Parse and capture only the variables we need
	for _, line := range strings.Split(output, "\n") {
		eqIndex := strings.Index(line, "=")
		if eqIndex <= 0 {
			continue
		}

		key := line[:eqIndex]
		value := line[eqIndex+1:]
		if _, ok := shellInheritedEnvVarSet[key]; ok {
			cachedShellEnv[key] = value
		}
	}

	if shellEnvPerfLog {
		if pathValue, ok := cachedShellEnv["PATH"]; ok && pathValue != "" {
			log.Printf("[ShellEnv] Loaded PATH from shell: %s...", shellEnvPrefix(pathValue, 100))
		}
		log.Printf("[ShellEnv] connect: shell env loaded %dms", time.Since(startTime).Milliseconds())
	}

	return cachedShellEnv
}

// Async version of loadShellEnvironment() for preloading at app startup.
// Uses the same logic as the sync variant; Go callers can invoke it in a
// goroutine when they want the preload to happen off the critical path.
//
// 异步版本的 loadShellEnvironment()，用于应用启动时预加载。
// Go 调用方可以自行放入 goroutine 中，以避免阻塞主流程。
func LoadShellEnvironmentAsync() map[string]string {
	shellEnvCacheMu.Lock()
	defer shellEnvCacheMu.Unlock()

	if cachedShellEnv != nil {
		return cachedShellEnv
	}

	if runtime.GOOS == "windows" {
		cachedShellEnv = map[string]string{}
		return cachedShellEnv
	}

	startTime := time.Now()
	cachedShellEnv = map[string]string{}

	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}
	if !filepath.IsAbs(shell) {
		log.Printf("[ShellEnv] SHELL is not an absolute path, skipping async shell env loading: %s", shell)
		return cachedShellEnv
	}

	output, err := runShellEnvCommand(shell)
	if err != nil {
		log.Printf("[ShellEnv] Failed to async load shell environment: %s", err.Error())
		return cachedShellEnv
	}

	env := make(map[string]string)
	for _, line := range strings.Split(output, "\n") {
		eqIndex := strings.Index(line, "=")
		if eqIndex <= 0 {
			continue
		}

		key := line[:eqIndex]
		value := line[eqIndex+1:]
		if _, ok := shellInheritedEnvVarSet[key]; ok {
			env[key] = value
		}
	}

	cachedShellEnv = env

	if shellEnvPerfLog {
		if pathValue, ok := cachedShellEnv["PATH"]; ok && pathValue != "" {
			log.Printf("[ShellEnv] Preloaded PATH from shell: %s...", shellEnvPrefix(pathValue, 100))
		}
		log.Printf("[ShellEnv] preload: shell env async loaded %dms", time.Since(startTime).Milliseconds())
	}

	return cachedShellEnv
}

// Merge two PATH strings, removing duplicates while preserving order.
//
// 合并两个 PATH 字符串，去重并保持顺序。
func MergePaths(path1 string, path2 string) string {
	separator := string(os.PathListSeparator)
	paths1 := splitPathList(path1, separator)
	paths2 := splitPathList(path2, separator)

	seen := make(map[string]struct{})
	merged := make([]string, 0, len(paths1)+len(paths2))

	// Add paths from first source (process.env, typically from terminal)
	for _, item := range paths1 {
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		merged = append(merged, item)
	}

	// Add paths from second source (shell env, for Finder/launchd launches)
	for _, item := range paths2 {
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		merged = append(merged, item)
	}

	return strings.Join(merged, separator)
}

// Scan well-known Windows tool installation directories and return any that exist
// but are not already in the current PATH.
//
// 扫描 Windows 常见工具安装目录，返回当前 PATH 中缺少的路径。
func getWindowsExtraToolPaths() []string {
	if runtime.GOOS != "windows" {
		return []string{}
	}

	homeDir := shellEnvHomeDir()
	appData := os.Getenv("APPDATA")
	if appData == "" {
		appData = filepath.Join(homeDir, "AppData", "Roaming")
	}

	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		localAppData = filepath.Join(homeDir, "AppData", "Local")
	}

	programFiles := os.Getenv("ProgramFiles")
	if programFiles == "" {
		programFiles = `C:\Program Files`
	}

	programFilesX86 := os.Getenv("ProgramFiles(x86)")
	if programFilesX86 == "" {
		programFilesX86 = `C:\Program Files (x86)`
	}

	currentPath := os.Getenv("PATH")

	candidates := []string{
		filepath.Join(appData, "npm"),
		filepath.Join(programFiles, "nodejs"),
		firstNonEmptyString(os.Getenv("NVM_HOME"), filepath.Join(appData, "nvm")),
		firstNonEmptyString(os.Getenv("NVM_SYMLINK"), filepath.Join(programFiles, "nodejs")),
		filepath.Join(localAppData, "fnm_multishells"),
		filepath.Join(homeDir, ".volta", "bin"),
		firstNonEmptyString(
			func() string {
				scoop := os.Getenv("SCOOP")
				if scoop == "" {
					return ""
				}
				return filepath.Join(scoop, "shims")
			}(),
			filepath.Join(homeDir, "scoop", "shims"),
		),
		filepath.Join(localAppData, "pnpm"),
		filepath.Join(firstNonEmptyString(os.Getenv("ChocolateyInstall"), `C:\ProgramData\chocolatey`), "bin"),
		filepath.Join(programFiles, "Git", "cmd"),
		filepath.Join(programFiles, "Git", "bin"),
		filepath.Join(programFiles, "Git", "usr", "bin"),
		filepath.Join(programFilesX86, "Git", "cmd"),
		filepath.Join(programFilesX86, "Git", "bin"),
		filepath.Join(programFilesX86, "Git", "usr", "bin"),
		`C:\cygwin64\bin`,
		`C:\cygwin\bin`,
	}

	if fnmPath := os.Getenv("FNM_MULTISHELL_PATH"); fnmPath != "" {
		candidates = append(candidates, fnmPath)
	}

	result := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if !shellEnvPathExists(candidate) {
			continue
		}
		if strings.Contains(currentPath, candidate) {
			continue
		}
		result = append(result, candidate)
	}

	return result
}

// Get enhanced environment variables by merging shell env with process.env.
// For PATH, we merge both sources to ensure CLI tools are found regardless of
// how the app was started (terminal vs Finder/launchd).
//
// On Windows, also appends well-known tool paths (npm globals, nvm, volta, scoop)
// that may not be present when Electron starts from a shortcut.
//
// 获取增强的环境变量，合并 shell 环境变量和 process.env。
// 对于 PATH，合并两个来源以确保无论应用如何启动都能找到 CLI 工具。
// 在 Windows 上，还会追加常见工具路径（npm 全局包、nvm、volta、scoop 等）。
func GetEnhancedEnv(customEnv ...map[string]string) map[string]string {
	shellEnv := loadShellEnvironment()

	// Merge PATH from both sources (shell env may miss nvm/fnm paths in dev mode)
	// 合并两个来源的 PATH（开发模式下 shell 环境可能缺少 nvm/fnm 路径）
	mergedPath := MergePaths(os.Getenv("PATH"), shellEnv["PATH"])

	// On Windows, also append any discovered tool paths not already in PATH
	// 在 Windows 上，追加未在 PATH 中的常见工具路径
	winExtraPaths := getWindowsExtraToolPaths()
	if len(winExtraPaths) > 0 {
		mergedPath = MergePaths(mergedPath, strings.Join(winExtraPaths, string(os.PathListSeparator)))
	}

	result := shellEnvCurrentProcessEnv()
	for key, value := range shellEnv {
		result[key] = value
	}

	var effectiveCustomEnv map[string]string
	if len(customEnv) > 0 {
		effectiveCustomEnv = customEnv[0]
	}

	if effectiveCustomEnv != nil {
		for key, value := range effectiveCustomEnv {
			result[key] = value
		}
	}

	// PATH must be set after spreading to ensure merged value is used.
	// When customEnv.PATH exists, merge it with the already merged path (fix: don't override).
	if effectiveCustomEnv != nil {
		if customPath, exists := effectiveCustomEnv["PATH"]; exists && customPath != "" {
			result["PATH"] = MergePaths(mergedPath, customPath)
			return result
		}
	}

	result["PATH"] = mergedPath
	return result
}

// Scan well-known Node.js version manager directories to find a Node binary
// that satisfies the minimum version requirement.
// Supports nvm, fnm, and volta.
//
// @returns Absolute path to the bin directory containing a suitable `node`, or empty string.
func FindSuitableNodeBin(minMajor int, minMinor int) string {
	homeDir := shellEnvHomeDir()
	isWin := runtime.GOOS == "windows"
	isMac := runtime.GOOS == "darwin"

	type searchPath struct {
		Base      string
		BinSuffix string
	}

	searchPaths := make([]searchPath, 0, 3)

	// nvm: ~/.nvm/versions/node/v20.10.0/bin/
	nvmDir := os.Getenv("NVM_DIR")
	if nvmDir == "" {
		nvmDir = filepath.Join(homeDir, ".nvm")
	}
	searchPaths = append(searchPaths, searchPath{
		Base:      filepath.Join(nvmDir, "versions", "node"),
		BinSuffix: "bin",
	})

	// fnm (macOS): ~/Library/Application Support/fnm/node-versions/v20.10.0/installation/bin/
	// fnm (Linux): ~/.local/share/fnm/node-versions/v20.10.0/installation/bin/
	if isMac {
		searchPaths = append(searchPaths, searchPath{
			Base:      filepath.Join(homeDir, "Library", "Application Support", "fnm", "node-versions"),
			BinSuffix: filepath.Join("installation", "bin"),
		})
	} else if !isWin {
		searchPaths = append(searchPaths, searchPath{
			Base:      filepath.Join(homeDir, ".local", "share", "fnm", "node-versions"),
			BinSuffix: filepath.Join("installation", "bin"),
		})
	}

	// volta: ~/.volta/tools/image/node/20.10.0/bin/
	searchPaths = append(searchPaths, searchPath{
		Base:      filepath.Join(homeDir, ".volta", "tools", "image", "node"),
		BinSuffix: "bin",
	})

	type candidate struct {
		Major  int
		Minor  int
		Patch  int
		BinDir string
	}

	candidates := make([]candidate, 0)

	for _, searchPath := range searchPaths {
		entries, err := os.ReadDir(searchPath.Base)
		if err != nil {
			continue
		}

		for _, entry := range entries {
			versionString := strings.TrimPrefix(entry.Name(), "v")
			matches := regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)`).FindStringSubmatch(versionString)
			if len(matches) != 4 {
				continue
			}

			major, majorErr := strconv.Atoi(matches[1])
			minor, minorErr := strconv.Atoi(matches[2])
			patch, patchErr := strconv.Atoi(matches[3])
			if majorErr != nil || minorErr != nil || patchErr != nil {
				continue
			}
			if major < minMajor || (major == minMajor && minor < minMinor) {
				continue
			}

			binDir := filepath.Join(searchPath.Base, entry.Name(), searchPath.BinSuffix)
			nodeBinaryName := "node"
			if isWin {
				nodeBinaryName = "node.exe"
			}
			nodeBinary := filepath.Join(binDir, nodeBinaryName)
			if !shellEnvPathExists(nodeBinary) {
				continue
			}

			candidates = append(candidates, candidate{
				Major:  major,
				Minor:  minor,
				Patch:  patch,
				BinDir: binDir,
			})
		}
	}

	if len(candidates) == 0 {
		return ""
	}

	// Pick the latest suitable version
	sort.Slice(candidates, func(i int, j int) bool {
		left := candidates[i]
		right := candidates[j]
		if left.Major != right.Major {
			return left.Major > right.Major
		}
		if left.Minor != right.Minor {
			return left.Minor > right.Minor
		}
		return left.Patch > right.Patch
	})

	return candidates[0].BinDir
}

// Parse `env` command output into a key-value map.
// Handles multi-line values correctly by detecting new variable starts
// with the pattern: KEY=value (KEY must match [A-Za-z_][A-Za-z0-9_]*).
func parseEnvOutput(output string) map[string]string {
	result := make(map[string]string)
	var currentKey string
	var currentValue string
	hasCurrent := false

	for _, line := range strings.Split(output, "\n") {
		matches := shellEnvVarStartRe.FindStringSubmatch(line)
		if len(matches) == 3 {
			// Flush previous variable
			if hasCurrent {
				result[currentKey] = currentValue
			}
			currentKey = matches[1]
			currentValue = matches[2]
			hasCurrent = true
			continue
		}

		if hasCurrent {
			// Continuation of a multi-line value
			currentValue += "\n" + line
		}
	}

	// Flush last variable
	if hasCurrent {
		result[currentKey] = currentValue
	}

	return result
}

func GetWindowsShellExecutionOptions() WindowsShellExecutionOptions {
	if runtime.GOOS == "windows" {
		return WindowsShellExecutionOptions{
			Shell:       true,
			WindowsHide: true,
		}
	}

	return WindowsShellExecutionOptions{}
}

// Resolve a modern npx binary (npm >= 7) from the same directory as the
// active node binary. Old standalone npx packages (npm v5/v6 era) don't
// understand `@scope/package` syntax and fail with
// "ERROR: You must supply a command."
//
// @param env - Environment to use for locating node/npx (should include shell PATH)
// @returns Absolute path to a modern npx, or bare `npx`/`npx.cmd` as fallback
func ResolveNpxPath(env map[string]string) string {
	isWindows := runtime.GOOS == "windows"
	npxName := "npx"
	if isWindows {
		npxName = "npx.cmd"
	}

	whichCommand := "which"
	if isWindows {
		whichCommand = "where"
	}

	nodePathOutput, err := runFileCommandWithEnv(whichCommand, []string{"node"}, env, 5*time.Second)
	if err != nil {
		return npxName
	}

	nodePath := firstOutputLine(strings.TrimSpace(nodePathOutput))
	if nodePath == "" {
		return npxName
	}

	npxCandidate := filepath.Join(filepath.Dir(nodePath), npxName)
	versionOutput := ""

	if isWindows {
		// Packaged Windows builds may resolve a bundled node.exe whose sibling
		// npx.cmd exists, but its bundled npm JS files are missing. Probe the
		// npm entrypoint JS directly so we only trust a complete Node+npm install.
		npmBinDir := filepath.Join(filepath.Dir(nodePath), "node_modules", "npm", "bin")
		npmPrefixJS := filepath.Join(npmBinDir, "npm-prefix.js")
		npxCliJS := filepath.Join(npmBinDir, "npx-cli.js")
		if !shellEnvPathExists(npxCandidate) || !shellEnvPathExists(npmPrefixJS) || !shellEnvPathExists(npxCliJS) {
			return npxName
		}

		versionOutput, err = runFileCommandWithEnv(nodePath, []string{npxCliJS, "--version"}, env, 5*time.Second)
		if err != nil {
			return npxName
		}
		versionOutput = strings.TrimSpace(versionOutput)
	} else {
		// Verify the candidate exists AND is modern (npm >= 7 bundles npx >= 7)
		versionOutput, err = runFileCommandWithEnv(npxCandidate, []string{"--version"}, env, 5*time.Second)
		if err != nil {
			return npxName
		}
		versionOutput = strings.TrimSpace(versionOutput)
	}

	majorToken := firstOutputLine(versionOutput)
	if dotIndex := strings.Index(majorToken, "."); dotIndex > 0 {
		majorToken = majorToken[:dotIndex]
	}
	majorVersion, parseErr := strconv.Atoi(majorToken)
	if parseErr == nil && majorVersion >= 7 {
		return npxCandidate
	}

	log.Printf("[ShellEnv] npx at %s is v%s (too old), falling back to PATH lookup", npxCandidate, versionOutput)
	return npxName
}

// Load ALL environment variables from user's login shell (no whitelist).
// Used by agents (e.g. Codex) that need the complete shell env.
// Shares the same shell invocation approach as loadShellEnvironment()
// but caches separately and does not filter.
func LoadFullShellEnvironment() map[string]string {
	shellEnvCacheMu.Lock()
	defer shellEnvCacheMu.Unlock()

	if cachedFullShellEnv != nil {
		return cachedFullShellEnv
	}

	cachedFullShellEnv = map[string]string{}
	if runtime.GOOS == "windows" {
		return cachedFullShellEnv
	}

	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}
	if !filepath.IsAbs(shell) {
		return cachedFullShellEnv
	}

	output, err := runShellEnvCommand(shell)
	if err != nil {
		log.Printf("[ShellEnv] Failed to load full shell env: %s", err.Error())
		return cachedFullShellEnv
	}

	cachedFullShellEnv = parseEnvOutput(output)
	varCount := len(cachedFullShellEnv)
	shellPath := cachedFullShellEnv["PATH"]
	if shellPath == "" {
		shellPath = "(empty)"
	}

	log.Printf("[ShellEnv] Full shell env loaded: %d vars, shell=%s", varCount, shell)
	log.Printf("[ShellEnv] Shell PATH (first 200 chars): %s", shellEnvPrefix(shellPath, 200))

	return cachedFullShellEnv
}

// Log a one-time environment diagnostics snapshot.
// Called once at app startup; output goes to the configured process logger,
// so users can share the relevant logs for debugging (#1157).
func LogEnvironmentDiagnostics() {
	isWindows := runtime.GOOS == "windows"
	tag := "[ShellEnv-Diag]"

	// Go has no process.version equivalent; use the current Go runtime version
	// as the closest runtime identifier in this standalone refactor.
	log.Printf("%s platform=%s, arch=%s, node=%s", tag, runtime.GOOS, runtime.GOARCH, runtime.Version())

	pathValue := os.Getenv("PATH")
	if pathValue == "" {
		pathValue = "(empty)"
	}
	log.Printf("%s process.env.PATH (first 300): %s", tag, shellEnvPrefix(pathValue, 300))

	if !isWindows {
		return
	}

	// Windows-specific diagnostics for cygpath / Git / tool discovery
	programFiles := os.Getenv("ProgramFiles")
	if programFiles == "" {
		programFiles = `C:\Program Files`
	}
	gitUsrBin := filepath.Join(programFiles, "Git", "usr", "bin")
	cygpathPath := filepath.Join(gitUsrBin, "cygpath.exe")

	log.Printf("%s APPDATA=%s", tag, firstNonEmptyString(os.Getenv("APPDATA"), "(unset)"))
	log.Printf("%s LOCALAPPDATA=%s", tag, firstNonEmptyString(os.Getenv("LOCALAPPDATA"), "(unset)"))
	log.Printf("%s ProgramFiles=%s", tag, programFiles)
	log.Printf("%s Git usr/bin dir: %s (%s)", tag, shellEnvExistsLabel(gitUsrBin), gitUsrBin)
	log.Printf("%s cygpath.exe: %s (%s)", tag, shellEnvExistsLabel(cygpathPath), cygpathPath)

	// Report which extra paths will be appended
	enhanced := GetEnhancedEnv()
	log.Printf("%s Enhanced PATH (first 500): %s", tag, shellEnvPrefix(enhanced["PATH"], 500))
}

// Return the platform-specific path to the npm _npx cache directory.
//
// - Windows: %LOCALAPPDATA%\npm-cache\_npx
// - POSIX:   ~/.npm/_npx
func GetNpxCacheDir() string {
	explicitCacheDir := firstNonEmptyString(os.Getenv("npm_config_cache"), os.Getenv("NPM_CONFIG_CACHE"))
	if explicitCacheDir != "" {
		return filepath.Join(explicitCacheDir, "_npx")
	}

	if runtime.GOOS == "windows" {
		localAppData := os.Getenv("LOCALAPPDATA")
		if localAppData == "" {
			localAppData = filepath.Join(shellEnvHomeDir(), "AppData", "Local")
		}
		npmCacheBase := filepath.Join(localAppData, "npm-cache")
		return filepath.Join(npmCacheBase, "_npx")
	}

	homeDir := shellEnvHomeDir()
	posixCacheCandidates := []string{
		filepath.Join(homeDir, ".npm-cache"),
		filepath.Join(homeDir, ".npm"),
	}

	npmCacheBase := posixCacheCandidates[0]
	for _, candidate := range posixCacheCandidates {
		if shellEnvPathExists(candidate) {
			npmCacheBase = candidate
			break
		}
	}

	return filepath.Join(npmCacheBase, "_npx")
}

func runShellEnvCommand(shell string) (string, error) {
	env := shellEnvCurrentProcessEnv()
	env["HOME"] = shellEnvHomeDir()
	return runFileCommandWithEnv(shell, []string{"-l", "-c", "env"}, env, 5*time.Second)
}

func runFileCommandWithEnv(file string, args []string, env map[string]string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, file, args...)
	cmd.Env = shellEnvMapToSlice(env)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		message := strings.TrimSpace(stderr.String())
		if message != "" {
			return "", fmt.Errorf("%w: %s", err, message)
		}
		return "", err
	}

	return string(output), nil
}

func splitPathList(input string, separator string) []string {
	if input == "" {
		return []string{}
	}

	raw := strings.Split(input, separator)
	result := make([]string, 0, len(raw))
	for _, item := range raw {
		if item == "" {
			continue
		}
		result = append(result, item)
	}
	return result
}

func shellEnvCurrentProcessEnv() map[string]string {
	result := make(map[string]string)
	for _, item := range os.Environ() {
		eqIndex := strings.Index(item, "=")
		if eqIndex <= 0 {
			continue
		}
		result[item[:eqIndex]] = item[eqIndex+1:]
	}
	return result
}

func shellEnvMapToSlice(env map[string]string) []string {
	if env == nil {
		return nil
	}

	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	result := make([]string, 0, len(keys))
	for _, key := range keys {
		result = append(result, key+"="+env[key])
	}
	return result
}

func shellEnvHomeDir() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return homeDir
}

func shellEnvPathExists(target string) bool {
	if _, err := os.Stat(target); err != nil {
		return false
	}
	return true
}

func shellEnvPrefix(value string, limit int) string {
	if value == "" {
		return value
	}
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}

func shellEnvExistsLabel(target string) string {
	if shellEnvPathExists(target) {
		return "EXISTS"
	}
	return "MISSING"
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func firstOutputLine(output string) string {
	lines := strings.FieldsFunc(output, func(r rune) bool {
		return r == '\r' || r == '\n'
	})
	if len(lines) == 0 {
		return ""
	}
	return strings.TrimSpace(lines[0])
}
