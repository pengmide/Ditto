/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package openclaw

import (
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	processutils "ditto-golang/src/process/utils"
)

const (
	openClawGatewayDefaultCLIPath     = "openclaw"
	openClawGatewayDefaultPort        = 18789
	openClawGatewayReadyTimeout       = 5 * time.Second
	openClawGatewayForceKillTimeout   = 5 * time.Second
	openClawGatewayOutputTailLimit    = 500
	openClawGatewayProbeReadByteLimit = 128
)

var openClawGatewayNodeVersionPattern = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)

type GatewayManagerConfig struct {
	CLIPath   *string           `json:"cliPath,omitempty"`
	Port      *int              `json:"port,omitempty"`
	CustomEnv map[string]string `json:"customEnv,omitempty"`
}

type GatewayExitInfo struct {
	Code   *int    `json:"code,omitempty"`
	Signal *string `json:"signal,omitempty"`
}

type openClawGatewayVersion struct {
	Major int
	Minor int
	Patch int
}

type openClawGatewayStartState struct {
	done chan struct{}
	err  error
}

type openClawGatewayReadyListener struct {
	fn   func(int)
	once bool
}

type openClawGatewayErrorListener struct {
	fn   func(error)
	once bool
}

type openClawGatewayExitListener struct {
	fn   func(GatewayExitInfo)
	once bool
}

type openClawGatewayStringListener struct {
	fn   func(string)
	once bool
}

type OpenClawGatewayManager struct {
	mu sync.Mutex

	process       *exec.Cmd
	processDone   chan struct{}
	processExited bool

	cliPath   string
	port      int
	customEnv map[string]string

	isStarting bool
	startState *openClawGatewayStartState

	readyListeners  []openClawGatewayReadyListener
	errorListeners  []openClawGatewayErrorListener
	exitListeners   []openClawGatewayExitListener
	stdoutListeners []openClawGatewayStringListener
	stderrListeners []openClawGatewayStringListener
}

var openClawGatewayMinNode = openClawGatewayVersion{
	Major: 22,
	Minor: 12,
	Patch: 0,
}

func init() {
	openClawGatewayManagerFactory = func(
		config openClawGatewayManagerFactoryConfig,
	) (openClawGatewayManagerRuntime, error) {
		return NewOpenClawGatewayManager(GatewayManagerConfig{
			CLIPath: stringPtr(config.CLIPath),
			Port:    intPtr(config.Port),
		}), nil
	}
}

func NewOpenClawGatewayManager(config GatewayManagerConfig) *OpenClawGatewayManager {
	cliPath := openClawGatewayDefaultCLIPath
	if config.CLIPath != nil && strings.TrimSpace(*config.CLIPath) != "" {
		cliPath = strings.TrimSpace(*config.CLIPath)
	}

	port := openClawGatewayDefaultPort
	if config.Port != nil && *config.Port != 0 {
		port = *config.Port
	}

	return &OpenClawGatewayManager{
		cliPath:   cliPath,
		port:      port,
		customEnv: openClawGatewayCloneStringMap(config.CustomEnv),
	}
}

func (manager *OpenClawGatewayManager) OnReady(listener func(port int)) {
	if manager == nil || listener == nil {
		return
	}

	manager.mu.Lock()
	manager.readyListeners = append(manager.readyListeners, openClawGatewayReadyListener{fn: listener})
	manager.mu.Unlock()
}

func (manager *OpenClawGatewayManager) OnceReady(listener func(port int)) {
	if manager == nil || listener == nil {
		return
	}

	manager.mu.Lock()
	manager.readyListeners = append(manager.readyListeners, openClawGatewayReadyListener{fn: listener, once: true})
	manager.mu.Unlock()
}

func (manager *OpenClawGatewayManager) OnError(listener func(err error)) {
	if manager == nil || listener == nil {
		return
	}

	manager.mu.Lock()
	manager.errorListeners = append(manager.errorListeners, openClawGatewayErrorListener{fn: listener})
	manager.mu.Unlock()
}

func (manager *OpenClawGatewayManager) OnceError(listener func(err error)) {
	if manager == nil || listener == nil {
		return
	}

	manager.mu.Lock()
	manager.errorListeners = append(manager.errorListeners, openClawGatewayErrorListener{fn: listener, once: true})
	manager.mu.Unlock()
}

func (manager *OpenClawGatewayManager) OnExit(listener func(info GatewayExitInfo)) {
	if manager == nil || listener == nil {
		return
	}

	manager.mu.Lock()
	manager.exitListeners = append(manager.exitListeners, openClawGatewayExitListener{fn: listener})
	manager.mu.Unlock()
}

func (manager *OpenClawGatewayManager) OnceExit(listener func(info GatewayExitInfo)) {
	if manager == nil || listener == nil {
		return
	}

	manager.mu.Lock()
	manager.exitListeners = append(manager.exitListeners, openClawGatewayExitListener{fn: listener, once: true})
	manager.mu.Unlock()
}

func (manager *OpenClawGatewayManager) OnStdout(listener func(data string)) {
	if manager == nil || listener == nil {
		return
	}

	manager.mu.Lock()
	manager.stdoutListeners = append(manager.stdoutListeners, openClawGatewayStringListener{fn: listener})
	manager.mu.Unlock()
}

func (manager *OpenClawGatewayManager) OnceStdout(listener func(data string)) {
	if manager == nil || listener == nil {
		return
	}

	manager.mu.Lock()
	manager.stdoutListeners = append(manager.stdoutListeners, openClawGatewayStringListener{fn: listener, once: true})
	manager.mu.Unlock()
}

func (manager *OpenClawGatewayManager) OnStderr(listener func(data string)) {
	if manager == nil || listener == nil {
		return
	}

	manager.mu.Lock()
	manager.stderrListeners = append(manager.stderrListeners, openClawGatewayStringListener{fn: listener})
	manager.mu.Unlock()
}

func (manager *OpenClawGatewayManager) OnceStderr(listener func(data string)) {
	if manager == nil || listener == nil {
		return
	}

	manager.mu.Lock()
	manager.stderrListeners = append(manager.stderrListeners, openClawGatewayStringListener{fn: listener, once: true})
	manager.mu.Unlock()
}

func (manager *OpenClawGatewayManager) Start() error {
	if manager == nil {
		return nil
	}

	manager.mu.Lock()
	if manager.startState != nil {
		state := manager.startState
		manager.mu.Unlock()
		<-state.done
		return state.err
	}

	if manager.process != nil && !manager.processExited {
		manager.mu.Unlock()
		return nil
	}

	state := &openClawGatewayStartState{
		done: make(chan struct{}),
	}
	manager.isStarting = true
	manager.startState = state
	manager.mu.Unlock()

	err := manager.doStart()

	manager.mu.Lock()
	state.err = err
	close(state.done)
	manager.isStarting = false
	manager.startState = nil
	manager.mu.Unlock()

	return err
}

func (manager *OpenClawGatewayManager) Stop() error {
	if manager == nil {
		return nil
	}

	manager.mu.Lock()
	cmd := manager.process
	done := manager.processDone
	manager.mu.Unlock()

	if cmd == nil {
		return nil
	}

	log.Printf("[OpenClawGatewayManager] Stopping gateway...")

	openClawGatewayTerminateProcess(cmd)

	if done == nil {
		done = make(chan struct{})
		close(done)
	}

	timer := time.NewTimer(openClawGatewayForceKillTimeout)
	defer timer.Stop()

	select {
	case <-done:
	case <-timer.C:
		manager.mu.Lock()
		stillRunning := manager.process == cmd && !manager.processExited
		manager.mu.Unlock()

		if stillRunning {
			log.Printf("[OpenClawGatewayManager] Force killing gateway...")
			_ = cmd.Process.Kill()
		}

		<-done
	}

	manager.mu.Lock()
	manager.process = nil
	manager.processDone = nil
	manager.processExited = true
	manager.mu.Unlock()

	log.Printf("[OpenClawGatewayManager] Gateway stopped")
	return nil
}

func (manager *OpenClawGatewayManager) IsRunning() bool {
	if manager == nil {
		return false
	}

	manager.mu.Lock()
	defer manager.mu.Unlock()

	return manager.process != nil && !manager.processExited
}

func (manager *OpenClawGatewayManager) CurrentPort() int {
	if manager == nil {
		return openClawGatewayDefaultPort
	}

	return manager.port
}

func (manager *OpenClawGatewayManager) GatewayURL() string {
	if manager == nil {
		return fmt.Sprintf("ws://127.0.0.1:%d", openClawGatewayDefaultPort)
	}

	return fmt.Sprintf("ws://127.0.0.1:%d", manager.port)
}

func (manager *OpenClawGatewayManager) doStart() error {
	args := []string{"gateway", "--port", strconv.Itoa(manager.port)}
	env := processutils.GetEnhancedEnv(manager.customEnv)
	isWindows := runtime.GOOS == "windows"

	resolvedCLI := manager.resolveCommandPath(manager.cliPath, env["PATH"])
	if resolvedCLI == "" {
		return fmt.Errorf(
			`[OpenClawGatewayManager] CLI not found: "%s". Please install openclaw or set the correct cliPath.`,
			manager.cliPath,
		)
	}

	bestNode := manager.findBestNodeBinary(env)
	runViaNode := bestNode != "" && manager.shouldRunCliViaNode(resolvedCLI)

	spawnCommand := resolvedCLI
	spawnArgs := args
	if runViaNode {
		spawnCommand = bestNode
		spawnArgs = append([]string{resolvedCLI}, args...)
	}

	log.Printf("[OpenClawGatewayManager] Starting: %s %s", spawnCommand, strings.Join(spawnArgs, " "))

	cmd := openClawGatewayBuildCommand(spawnCommand, spawnArgs, isWindows)
	cmd.Env = openClawGatewayEnvMapToSlice(env)

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		manager.emitError(err)
		return err
	}

	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		manager.emitError(err)
		return err
	}

	if _, err := cmd.StdinPipe(); err != nil {
		manager.emitError(err)
		return err
	}

	if err := cmd.Start(); err != nil {
		manager.emitError(err)
		return err
	}

	done := make(chan struct{})
	manager.mu.Lock()
	manager.process = cmd
	manager.processDone = done
	manager.processExited = false
	manager.mu.Unlock()

	var (
		resolveOnce sync.Once
		resultCh    = make(chan error, 1)
		tailsMu     sync.Mutex
		stdoutTail  string
		stderrTail  string
	)

	resolve := func(err error) {
		resolveOnce.Do(func() {
			resultCh <- err
		})
	}

	resolveReady := func() {
		resolveOnce.Do(func() {
			log.Printf("[OpenClawGatewayManager] Gateway ready on port %d", manager.port)
			manager.emitReady(manager.port)
			resultCh <- nil
		})
	}

	go manager.readProcessOutput(
		stdoutPipe,
		func(output string) {
			tailsMu.Lock()
			stdoutTail = openClawGatewayAppendTail(stdoutTail, output, openClawGatewayOutputTailLimit)
			tailsMu.Unlock()

			manager.emitStdout(output)
			if openClawGatewayLooksReady(output, manager.port) {
				resolveReady()
			}
		},
	)

	go manager.readProcessOutput(
		stderrPipe,
		func(output string) {
			tailsMu.Lock()
			stderrTail = openClawGatewayAppendTail(stderrTail, output, openClawGatewayOutputTailLimit)
			tailsMu.Unlock()

			manager.emitStderr(output)
			if openClawGatewayLooksReady(output, manager.port) {
				resolveReady()
			}
		},
	)

	go func() {
		waitErr := cmd.Wait()
		exitInfo := openClawGatewayExitInfo(cmd, waitErr)

		manager.mu.Lock()
		if manager.process == cmd {
			manager.process = nil
			manager.processExited = true
		}
		manager.processDone = nil
		manager.mu.Unlock()

		close(done)

		log.Printf(
			"[OpenClawGatewayManager] Process exited: code=%s, signal=%s",
			openClawGatewayOptionalIntString(exitInfo.Code),
			openClawGatewayOptionalString(exitInfo.Signal),
		)
		manager.emitExit(exitInfo)

		tailsMu.Lock()
		stdoutSnapshot := stdoutTail
		stderrSnapshot := stderrTail
		tailsMu.Unlock()

		resolve(fmt.Errorf(
			"Gateway exited with code %s.\nStdout: %s\nStderr: %s",
			openClawGatewayOptionalIntString(exitInfo.Code),
			stdoutSnapshot,
			stderrSnapshot,
		))
	}()

	go func() {
		timer := time.NewTimer(openClawGatewayReadyTimeout)
		defer timer.Stop()

		<-timer.C

		manager.mu.Lock()
		shouldResolve := manager.process == cmd && !manager.processExited
		manager.mu.Unlock()
		if !shouldResolve {
			return
		}

		resolveOnce.Do(func() {
			log.Printf(
				"[OpenClawGatewayManager] Gateway assumed ready (timeout fallback) on port %d",
				manager.port,
			)
			manager.emitReady(manager.port)
			resultCh <- nil
		})
	}()

	result := <-resultCh
	if result != nil {
		manager.emitError(result)
		return result
	}

	return nil
}

func (manager *OpenClawGatewayManager) resolveCommandPath(cmd string, envPath string) string {
	if strings.Contains(cmd, "/") || strings.Contains(cmd, `\`) {
		if openClawGatewayIsExecutableFile(cmd) {
			return cmd
		}
		return ""
	}

	searchPath := envPath
	if strings.TrimSpace(searchPath) == "" {
		searchPath = os.Getenv("PATH")
	}

	for _, dir := range strings.Split(searchPath, string(os.PathListSeparator)) {
		if dir == "" {
			continue
		}

		candidate := filepath.Join(dir, cmd)
		if openClawGatewayIsExecutableFile(candidate) {
			return candidate
		}
	}

	return ""
}

func (manager *OpenClawGatewayManager) parseNodeVersion(raw string) *openClawGatewayVersion {
	matches := openClawGatewayNodeVersionPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if len(matches) != 4 {
		return nil
	}

	major, err := strconv.Atoi(matches[1])
	if err != nil {
		return nil
	}
	minor, err := strconv.Atoi(matches[2])
	if err != nil {
		return nil
	}
	patch, err := strconv.Atoi(matches[3])
	if err != nil {
		return nil
	}

	return &openClawGatewayVersion{
		Major: major,
		Minor: minor,
		Patch: patch,
	}
}

func (manager *OpenClawGatewayManager) isNodeVersionAtLeast(
	a *openClawGatewayVersion,
	b openClawGatewayVersion,
) bool {
	if a == nil {
		return false
	}
	if a.Major != b.Major {
		return a.Major > b.Major
	}
	if a.Minor != b.Minor {
		return a.Minor > b.Minor
	}
	return a.Patch >= b.Patch
}

func (manager *OpenClawGatewayManager) findBestNodeBinary(env map[string]string) string {
	envPath := env["PATH"]
	nodeName := "node"
	if runtime.GOOS == "windows" {
		nodeName = "node.exe"
	}

	var bestFile string
	var bestVersion *openClawGatewayVersion

	for _, dir := range strings.Split(envPath, string(os.PathListSeparator)) {
		if dir == "" {
			continue
		}

		candidate := filepath.Join(dir, nodeName)
		if !openClawGatewayIsExecutableFile(candidate) {
			continue
		}

		command := exec.Command(candidate, "-v")
		command.Env = openClawGatewayEnvMapToSlice(env)
		output, err := command.Output()
		if err != nil {
			continue
		}

		version := manager.parseNodeVersion(string(output))
		if !manager.isNodeVersionAtLeast(version, openClawGatewayMinNode) {
			continue
		}

		if bestVersion == nil || manager.isNodeVersionAtLeast(version, *bestVersion) {
			bestFile = candidate
			bestVersion = version
		}
	}

	return bestFile
}

func (manager *OpenClawGatewayManager) shouldRunCliViaNode(resolvedCLIPath string) bool {
	if matched, _ := regexp.MatchString(`\.(mjs|cjs|js)$`, resolvedCLIPath); matched {
		return true
	}

	file, err := os.Open(resolvedCLIPath)
	if err != nil {
		return false
	}
	defer file.Close()

	buffer := make([]byte, openClawGatewayProbeReadByteLimit)
	n, err := file.Read(buffer)
	if err != nil && err != io.EOF {
		return false
	}

	head := string(buffer[:n])
	return strings.HasPrefix(head, "#!") && strings.Contains(head, "node")
}

func (manager *OpenClawGatewayManager) readProcessOutput(reader io.Reader, onChunk func(output string)) {
	if reader == nil || onChunk == nil {
		return
	}

	buffer := make([]byte, 4096)
	for {
		n, err := reader.Read(buffer)
		if n > 0 {
			onChunk(string(buffer[:n]))
		}

		if err != nil {
			if err == io.EOF {
				return
			}
			return
		}
	}
}

func (manager *OpenClawGatewayManager) emitReady(port int) {
	manager.mu.Lock()
	listeners := append([]openClawGatewayReadyListener(nil), manager.readyListeners...)
	manager.readyListeners = openClawGatewayFilterReadyListeners(manager.readyListeners)
	manager.mu.Unlock()

	for _, listener := range listeners {
		listener.fn(port)
	}
}

func (manager *OpenClawGatewayManager) emitError(err error) {
	manager.mu.Lock()
	listeners := append([]openClawGatewayErrorListener(nil), manager.errorListeners...)
	manager.errorListeners = openClawGatewayFilterErrorListeners(manager.errorListeners)
	manager.mu.Unlock()

	for _, listener := range listeners {
		listener.fn(err)
	}
}

func (manager *OpenClawGatewayManager) emitExit(info GatewayExitInfo) {
	manager.mu.Lock()
	listeners := append([]openClawGatewayExitListener(nil), manager.exitListeners...)
	manager.exitListeners = openClawGatewayFilterExitListeners(manager.exitListeners)
	manager.mu.Unlock()

	for _, listener := range listeners {
		listener.fn(info)
	}
}

func (manager *OpenClawGatewayManager) emitStdout(output string) {
	manager.mu.Lock()
	listeners := append([]openClawGatewayStringListener(nil), manager.stdoutListeners...)
	manager.stdoutListeners = openClawGatewayFilterStringListeners(manager.stdoutListeners)
	manager.mu.Unlock()

	for _, listener := range listeners {
		listener.fn(output)
	}
}

func (manager *OpenClawGatewayManager) emitStderr(output string) {
	manager.mu.Lock()
	listeners := append([]openClawGatewayStringListener(nil), manager.stderrListeners...)
	manager.stderrListeners = openClawGatewayFilterStringListeners(manager.stderrListeners)
	manager.mu.Unlock()

	for _, listener := range listeners {
		listener.fn(output)
	}
}

func openClawGatewayFilterReadyListeners(
	listeners []openClawGatewayReadyListener,
) []openClawGatewayReadyListener {
	filtered := listeners[:0]
	for _, listener := range listeners {
		if listener.once {
			continue
		}
		filtered = append(filtered, listener)
	}
	return filtered
}

func openClawGatewayFilterErrorListeners(
	listeners []openClawGatewayErrorListener,
) []openClawGatewayErrorListener {
	filtered := listeners[:0]
	for _, listener := range listeners {
		if listener.once {
			continue
		}
		filtered = append(filtered, listener)
	}
	return filtered
}

func openClawGatewayFilterExitListeners(
	listeners []openClawGatewayExitListener,
) []openClawGatewayExitListener {
	filtered := listeners[:0]
	for _, listener := range listeners {
		if listener.once {
			continue
		}
		filtered = append(filtered, listener)
	}
	return filtered
}

func openClawGatewayFilterStringListeners(
	listeners []openClawGatewayStringListener,
) []openClawGatewayStringListener {
	filtered := listeners[:0]
	for _, listener := range listeners {
		if listener.once {
			continue
		}
		filtered = append(filtered, listener)
	}
	return filtered
}

func openClawGatewayBuildCommand(command string, args []string, isWindows bool) *exec.Cmd {
	if isWindows {
		commandArgs := append([]string{"/C", command}, args...)
		return exec.Command("cmd", commandArgs...)
	}

	return exec.Command(command, args...)
}

func openClawGatewayIsExecutableFile(target string) bool {
	info, err := os.Stat(target)
	if err != nil || info.IsDir() {
		return false
	}

	if runtime.GOOS == "windows" {
		return true
	}

	return info.Mode()&0o111 != 0
}

func openClawGatewayTerminateProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}

	if runtime.GOOS == "windows" {
		// TODO(refactor-go): Mirror Node's process.kill('SIGTERM') semantics on
		// Windows more precisely if needed.
		_ = cmd.Process.Kill()
		return
	}

	_ = cmd.Process.Signal(syscall.SIGTERM)
}

func openClawGatewayEnvMapToSlice(env map[string]string) []string {
	if len(env) == 0 {
		return nil
	}

	result := make([]string, 0, len(env))
	for key, value := range env {
		result = append(result, key+"="+value)
	}
	return result
}

func openClawGatewayLooksReady(output string, port int) bool {
	return strings.Contains(output, "Gateway listening") ||
		strings.Contains(output, fmt.Sprintf("port %d", port)) ||
		strings.Contains(output, "WebSocket server started") ||
		strings.Contains(output, "gateway ready") ||
		strings.Contains(output, "listening on")
}

func openClawGatewayAppendTail(existing string, chunk string, limit int) string {
	if limit <= 0 {
		return ""
	}

	combined := existing + chunk
	runes := []rune(combined)
	if len(runes) <= limit {
		return combined
	}
	return string(runes[len(runes)-limit:])
}

func openClawGatewayExitInfo(cmd *exec.Cmd, waitErr error) GatewayExitInfo {
	var info GatewayExitInfo

	if cmd == nil || cmd.ProcessState == nil {
		return info
	}

	code := cmd.ProcessState.ExitCode()
	info.Code = &code

	if status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		signal := status.Signal().String()
		info.Signal = &signal
	}

	if exitErr, ok := waitErr.(*exec.ExitError); ok {
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			signal := status.Signal().String()
			info.Signal = &signal
		}
	}

	return info
}

func openClawGatewayOptionalIntString(value *int) string {
	if value == nil {
		return "null"
	}
	return strconv.Itoa(*value)
}

func openClawGatewayOptionalString(value *string) string {
	if value == nil {
		return "null"
	}
	return *value
}

func openClawGatewayCloneStringMap(input map[string]string) map[string]string {
	if len(input) == 0 {
		return nil
	}

	cloned := make(map[string]string, len(input))
	for key, value := range input {
		cloned[key] = value
	}
	return cloned
}

func intPtr(value int) *int {
	return &value
}
