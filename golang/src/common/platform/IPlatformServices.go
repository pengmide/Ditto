/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package platform

// SystemPathName mirrors the TS string-literal union used by getSystemPath().
type SystemPathName string

const (
	SystemPathDesktop   SystemPathName = "desktop"
	SystemPathHome      SystemPathName = "home"
	SystemPathDownloads SystemPathName = "downloads"
)

// WorkerForkOptions mirrors the fork() options object.
type WorkerForkOptions struct {
	Cwd *string           `json:"cwd,omitempty"`
	Env map[string]string `json:"env,omitempty"`
}

// NotificationOptions mirrors the notification payload object.
type NotificationOptions struct {
	Title string  `json:"title"`
	Body  string  `json:"body"`
	Icon  *string `json:"icon,omitempty"`
}

// IPlatformPaths provides path resolution and app metadata.
// It replaces app.getPath(), app.getAppPath(), app.getName(), and
// app.getVersion() usage from the TS implementation.
type IPlatformPaths interface {
	// Persistent user data directory. Equivalent to app.getPath("userData").
	GetDataDir() string

	// OS temp directory.
	GetTempDir() string

	// User home directory.
	GetHomeDir() string

	// Application log directory.
	// In standalone mode this respects LOGS_DIR and falls back to
	// <tmpdir>/aionui-logs.
	GetLogsDir() string

	// Root path of the application bundle.
	// Returns nil in standalone mode because there is no bundle concept.
	GetAppPath() *string

	// True when running from a packaged Electron build.
	// In standalone mode this is controlled by IS_PACKAGED, default false.
	IsPackaged() bool

	// Well-known system paths such as desktop, home, and downloads.
	// Returns nil in standalone mode.
	GetSystemPath(name SystemPathName) *string

	// Application name used for MCP client identification.
	GetName() string

	// Application version string used for MCP client identification.
	GetVersion() string

	// Whether CLI-safe symlinks should be created in the home directory.
	// This is only true for Electron on macOS, where userData lives under
	// "Application Support" and contains spaces. Standalone mode returns false.
	NeedsCliSafeSymlinks() bool
}

// IWorkerProcess represents a running worker child process.
// It mirrors the subset of Electron.UtilityProcess / Node.js ChildProcess APIs
// consumed by the TS code.
type IWorkerProcess interface {
	PostMessage(message any)
	On(event string, handler func(args ...any)) IWorkerProcess
	Kill()
}

// IWorkerProcessFactory creates worker child processes.
// It replaces utilityProcess.fork() in Electron and child_process.fork() in
// standalone Node.js mode.
type IWorkerProcessFactory interface {
	Fork(modulePath string, args []string, options WorkerForkOptions) IWorkerProcess
}

// IPowerManager controls system sleep or suspension state.
// Callers must guard nil before passing the handle back to AllowSleep():
//
//	id := power.PreventSleep()
//	if id != nil {
//		power.AllowSleep(id)
//	}
type IPowerManager interface {
	// Returns a handle ID, or nil when not supported.
	PreventSleep() *int

	// id may be nil; implementations must treat that as a safe no-op.
	AllowSleep(id *int)

	// Prevent the display, and therefore the system, from sleeping.
	// This is stronger than PreventSleep() and may also return nil when the
	// platform does not support it.
	PreventDisplaySleep() *int
}

// INotificationService sends a system notification.
// In standalone mode this intentionally degrades to a silent no-op.
// Lifecycle events such as click, failed, and close are Electron-only and are
// not modelled by this contract.
type INotificationService interface {
	Send(options NotificationOptions)
}

// IPlatformServices is the top-level platform service aggregate injected at
// process startup.
//
// TODO(refactor-go): Concrete Electron and standalone implementations belong in
// sibling files. This file intentionally defines the contract only.
type IPlatformServices struct {
	Paths        IPlatformPaths
	Worker       IWorkerProcessFactory
	Power        IPowerManager
	Notification INotificationService
}
