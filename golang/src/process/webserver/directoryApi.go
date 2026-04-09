/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package webserver

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// TODO(refactor-go): Replace the runtime abstractions below with the concrete
// Go mirrors of the following files once they are migrated:
// - src/process/webserver/middleware/security.ts (fileOperationLimiter)
//
// This file intentionally mirrors the TS control flow and keeps only the
// direct dependency edges. Missing external behavior is wired through the
// runtime registration point below instead of being shimmed locally here.

const (
	// maxDirectoryItems is the maximum number of items to return per directory listing
	maxDirectoryItems = 500
	// windowsRootMarker is used to indicate Windows root/drive list
	windowsRootMarker = "__ROOT__"
)

// DirectoryItem represents a single directory entry.
type DirectoryItem struct {
	Name        string    `json:"name"`
	Path        string    `json:"path"`
	IsDirectory bool      `json:"isDirectory"`
	IsFile      bool      `json:"isFile"`
	Size        int64     `json:"size,omitempty"`
	Modified    time.Time `json:"modified,omitempty"`
}

// DirectoryListing represents the response for directory browse endpoint.
type DirectoryListing struct {
	CurrentPath string          `json:"currentPath"`
	ParentPath  string          `json:"parentPath,omitempty"`
	Items       []DirectoryItem `json:"items"`
	CanGoUp     bool            `json:"canGoUp"`
	IsRoot      bool            `json:"isRoot,omitempty"`
	Truncated   bool            `json:"truncated,omitempty"`
}

// Shortcut represents a directory shortcut.
type Shortcut struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Icon string `json:"icon"`
}

// ValidationResponse represents the response for path validation endpoint.
type ValidationResponse struct {
	Valid bool   `json:"valid"`
	Path  string `json:"path"`
	Name  string `json:"name"`
}

// defaultAllowedDirectories is computed once and cached.
var (
	defaultAllowedDirectories     []string
	defaultAllowedDirectoriesOnce sync.Once
)

// GetDefaultAllowedDirectories returns the list of allowed directories.
// Allow browsing within the running workspace, current user's home directory,
// the filesystem root (/) on Unix-like systems, and all drive letters on Windows.
// Mirrors DEFAULT_ALLOWED_DIRECTORIES from the TS source.
func GetDefaultAllowedDirectories() []string {
	defaultAllowedDirectoriesOnce.Do(func() {
		baseDirs := []string{getWorkingDir(), getHomeDir()}

		// On Windows, add all available drive letters (C:, D:, E:, etc.)
		if runtime.GOOS == "windows" {
			for charCode := 'A'; charCode <= 'Z'; charCode++ {
				drivePath := string(charCode) + ":\\"
				if info, err := os.Stat(drivePath); err == nil && info.IsDir() {
					baseDirs = append(baseDirs, drivePath)
				}
			}
		}

		// On Unix-like systems (macOS, Linux, WSL), add root to allow browsing the entire filesystem
		if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
			baseDirs = append(baseDirs, "/")
		}

		// Resolve and deduplicate
		seen := make(map[string]bool)
		result := make([]string, 0, len(baseDirs))
		for _, dir := range baseDirs {
			resolved := resolvePath(dir)
			if resolved != "" && !seen[resolved] {
				seen[resolved] = true
				result = append(result, resolved)
			}
		}

		defaultAllowedDirectories = result
	})

	return defaultAllowedDirectories
}

// getWorkingDir returns the current working directory.
func getWorkingDir() string {
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	return wd
}

// getHomeDir returns the user's home directory.
func getHomeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return home
}

// resolvePath resolves a path to its absolute form.
func resolvePath(inputPath string) string {
	if inputPath == "" {
		return ""
	}

	// Try to get real path (resolves symlinks)
	if realPath, err := filepath.EvalSymlinks(inputPath); err == nil {
		inputPath = realPath
	}

	// Get absolute path
	absPath, err := filepath.Abs(inputPath)
	if err != nil {
		return inputPath
	}

	return absPath
}

// isWindowsStylePath checks if a path is Windows-style (e.g., C:\ or C:/).
func isWindowsStylePath(value string) bool {
	if len(value) < 3 {
		return false
	}
	return (value[0] >= 'A' && value[0] <= 'Z' || value[0] >= 'a' && value[0] <= 'z') && value[1] == ':'
}

// shouldUseWin32PathOps determines if Windows path operations should be used.
func shouldUseWin32PathOps(targetPath string, basePaths []string) bool {
	if runtime.GOOS == "windows" {
		return true
	}
	if isWindowsStylePath(targetPath) {
		return true
	}
	for _, basePath := range basePaths {
		if isWindowsStylePath(basePath) {
			return true
		}
	}
	return false
}

// resolveForComparison resolves a path for comparison purposes.
func resolveForComparison(inputPath string, useWin32PathOps bool) string {
	// Resolve symlinks first
	realInput := inputPath
	if resolved, err := filepath.EvalSymlinks(inputPath); err == nil {
		realInput = resolved
	}

	// Resolve to absolute path
	resolved := filepath.Clean(realInput)

	if useWin32PathOps {
		// Windows: convert to lowercase for case-insensitive comparison
		return strings.ToLower(resolved)
	}
	return resolved
}

// isSubPath checks if targetPath is a sub-path of basePath.
func isSubPath(targetPath string, basePath string, useWin32PathOps bool) bool {
	relative, err := filepath.Rel(basePath, targetPath)
	if err != nil {
		return false
	}
	return relative == "." || (!strings.HasPrefix(relative, "..") && !filepath.IsAbs(relative))
}

// IsPathAllowed checks if a path falls within the allowed directory trees.
// Exported for testing.
func IsPathAllowed(targetPath string, allowedBasePaths []string) bool {
	if len(allowedBasePaths) == 0 {
		allowedBasePaths = GetDefaultAllowedDirectories()
	}

	useWin32PathOps := shouldUseWin32PathOps(targetPath, allowedBasePaths)
	resolved := resolveForComparison(targetPath, useWin32PathOps)

	for _, basePath := range allowedBasePaths {
		resolvedBasePath := resolveForComparison(basePath, useWin32PathOps)
		if isSubPath(resolved, resolvedBasePath, useWin32PathOps) {
			return true
		}
	}

	return false
}

// ValidatePath validates and sanitizes user-provided file paths to prevent directory traversal attacks.
// This function serves as a path sanitizer for CodeQL security analysis.
func ValidatePath(userPath string, allowedBasePaths []string) (string, error) {
	if userPath == "" {
		return "", errors.New("Invalid path: path must be a non-empty string")
	}

	trimmedPath := strings.TrimSpace(userPath)

	// Expand ~ to home directory
	expandedPath := trimmedPath
	if strings.HasPrefix(trimmedPath, "~") {
		expandedPath = filepath.Join(getHomeDir(), trimmedPath[1:])
	}

	// First normalize to remove any .., ., and redundant separators
	normalizedPath := filepath.Clean(expandedPath)

	if len(allowedBasePaths) == 0 {
		allowedBasePaths = GetDefaultAllowedDirectories()
	}

	useWin32PathOps := shouldUseWin32PathOps(normalizedPath, allowedBasePaths)

	// Then resolve to absolute path (resolves symbolic links and relative paths)
	resolvedPath := resolveForComparison(normalizedPath, useWin32PathOps)

	// Check for null bytes (prevents null byte injection attacks)
	if strings.Contains(resolvedPath, "\x00") {
		return "", errors.New("Invalid path: null bytes detected")
	}

	// If no allowed base paths specified, allow any valid absolute path
	sanitizedBasePaths := make([]string, 0, len(allowedBasePaths))
	seen := make(map[string]bool)
	for _, basePath := range allowedBasePaths {
		if basePath == "" {
			continue
		}
		trimmed := strings.TrimSpace(basePath)
		if trimmed == "" {
			continue
		}
		resolved := resolveForComparison(trimmed, useWin32PathOps)
		if !seen[resolved] {
			seen[resolved] = true
			sanitizedBasePaths = append(sanitizedBasePaths, resolved)
		}
	}

	if len(sanitizedBasePaths) == 0 {
		return "", errors.New("Invalid configuration: no allowed base directories defined")
	}

	// Ensure resolved path is within one of the allowed base directories
	isAllowed := false
	for _, basePath := range sanitizedBasePaths {
		if isSubPath(resolvedPath, basePath, useWin32PathOps) {
			isAllowed = true
			break
		}
	}

	if !isAllowed {
		return "", errors.New("Invalid path: access denied to directory outside allowed paths")
	}

	return resolvedPath, nil
}

// GetWindowsDrives returns available Windows drive letters.
func GetWindowsDrives() []DirectoryItem {
	drives := make([]DirectoryItem, 0, 26)
	for charCode := 'A'; charCode <= 'Z'; charCode++ {
		drivePath := string(charCode) + ":\\"
		if info, err := os.Stat(drivePath); err == nil && info.IsDir() {
			drives = append(drives, DirectoryItem{
				Name:        string(charCode) + ":",
				Path:        drivePath,
				IsDirectory: true,
				IsFile:      false,
			})
		}
	}
	return drives
}

// DirectoryAPIRequest represents the request interface for directory API.
type DirectoryAPIRequest interface {
	QueryValue(name string) string
	BodyValue(name string) any
}

// DirectoryAPIResponse represents the response interface for directory API.
type DirectoryAPIResponse interface {
	Status(code int) DirectoryAPIResponse
	JSON(payload any)
}

// DirectoryAPINextFunction is the next function type.
type DirectoryAPINextFunction func(error)

// DirectoryAPIHandler is the handler function type.
type DirectoryAPIHandler func(DirectoryAPIRequest, DirectoryAPIResponse, DirectoryAPINextFunction)

// DirectoryAPIApp is the app interface for registering routes.
type DirectoryAPIApp interface {
	Get(path string, handlers ...DirectoryAPIHandler)
	Post(path string, handlers ...DirectoryAPIHandler)
}

// getFileOperationLimiter returns the file operation rate limiter.
// TODO(refactor-go): This should use webmiddleware.FileOperationLimiter from
// golang/src/process/webserver/middleware/security.go.
func getFileOperationLimiter() DirectoryAPIHandler {
	return func(_ DirectoryAPIRequest, _ DirectoryAPIResponse, next DirectoryAPINextFunction) {
		next(nil)
	}
}

// queryStringValue extracts a string value from query/body.
func queryStringValue(value any) string {
	if value == nil {
		return ""
	}
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

// RegisterDirectoryAPI registers the directory API routes.
func RegisterDirectoryAPI(app DirectoryAPIApp) {
	fileOperationLimiter := getFileOperationLimiter()

	/**
	 * 获取目录列表
	 * GET /api/directory/browse
	 */
	// Rate limit directory browsing to mitigate brute-force scanning
	app.Get("/api/directory/browse", fileOperationLimiter, func(req DirectoryAPIRequest, res DirectoryAPIResponse, _ DirectoryAPINextFunction) {
		queryPath := req.QueryValue("path")

		// On Windows, when path is empty or '__ROOT__', return drive list
		if runtime.GOOS == "windows" && (queryPath == "" || queryPath == windowsRootMarker) {
			drives := GetWindowsDrives()
			res.JSON(DirectoryListing{
				CurrentPath: "",
				Items:       drives,
				CanGoUp:     false,
				IsRoot:      true,
			})
			return
		}

		// 默认打开 AionUi 运行目录，而不是用户 home 目录
		rawPath := queryPath
		if rawPath == "" {
			rawPath = getWorkingDir()
		}

		// Validate path to prevent directory traversal / 验证路径以防止目录遍历
		validatedPath, err := ValidatePath(rawPath, nil)
		if err != nil {
			res.Status(403).JSON(map[string]string{"error": err.Error()})
			return
		}

		// Use filepath.EvalSymlinks to resolve all symbolic links and get canonical path
		// This breaks the taint flow for CodeQL analysis
		var dirPath string
		canonicalPath, err := filepath.EvalSymlinks(validatedPath)
		if err != nil {
			res.Status(404).JSON(map[string]string{"error": "Directory not found or inaccessible"})
			return
		}
		dirPath, err = ValidatePath(canonicalPath, []string{validatedPath})
		if err != nil {
			res.Status(403).JSON(map[string]string{"error": err.Error()})
			return
		}

		// Break taint flow by creating a new sanitized string
		safeDir := dirPath

		// 安全检查：确保路径是目录
		info, err := os.Stat(safeDir)
		if err != nil {
			res.Status(404).JSON(map[string]string{"error": "Unable to access directory"})
			return
		}
		if !info.IsDir() {
			res.Status(400).JSON(map[string]string{"error": "Path is not a directory"})
			return
		}

		// 获取查询参数，确定是否显示文件
		showFiles := req.QueryValue("showFiles") == "true"

		// 读取目录内容，过滤隐藏文件/目录
		entries, err := os.ReadDir(safeDir)
		if err != nil {
			res.Status(500).JSON(map[string]string{"error": "Failed to read directory"})
			return
		}

		items := make([]DirectoryItem, 0, len(entries))
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue // 过滤隐藏文件/目录
			}

			itemPath := filepath.Join(safeDir, name)
			// Validate item path
			_, err := ValidatePath(itemPath, []string{safeDir})
			if err != nil {
				// Skip inaccessible or unresolvable items (e.g. symlinks outside allowed paths)
				continue
			}

			info, err := entry.Info()
			if err != nil {
				continue
			}

			isDirectory := info.IsDir()
			isFile := !isDirectory

			// 根据模式过滤：如果不显示文件，则只显示目录
			if !showFiles && !isDirectory {
				continue
			}

			items = append(items, DirectoryItem{
				Name:        name,
				Path:        itemPath,
				IsDirectory: isDirectory,
				IsFile:      isFile,
				Size:        info.Size(),
				Modified:    info.ModTime(),
			})
		}

		// 按类型和名称排序（目录在前）
		// Sort function
		for i := 0; i < len(items)-1; i++ {
			for j := i + 1; j < len(items); j++ {
				shouldSwap := false
				if items[i].IsDirectory && !items[j].IsDirectory {
					shouldSwap = false
				} else if !items[i].IsDirectory && items[j].IsDirectory {
					shouldSwap = true
				} else {
					shouldSwap = strings.Compare(strings.ToLower(items[i].Name), strings.ToLower(items[j].Name)) > 0
				}
				if shouldSwap {
					items[i], items[j] = items[j], items[i]
				}
			}
		}

		// Limit items to prevent browser freeze with very large directories
		truncated := len(items) > maxDirectoryItems
		limitedItems := items
		if truncated {
			limitedItems = items[:maxDirectoryItems]
		}

		// On Windows, check if we're at a drive root (e.g., C:\)
		parentDir := filepath.Dir(safeDir)
		isAtDriveRoot := runtime.GOOS == "windows" && parentDir == safeDir
		canGoUp := !isAtDriveRoot && IsPathAllowed(parentDir, nil)

		parentPath := parentDir
		if isAtDriveRoot {
			parentPath = windowsRootMarker
		}

		res.JSON(DirectoryListing{
			CurrentPath: safeDir,
			ParentPath:  parentPath,
			Items:       limitedItems,
			CanGoUp:     canGoUp,
			Truncated:   truncated,
		})
	})

	/**
	 * 验证路径是否有效
	 * POST /api/directory/validate
	 */
	// Rate limit directory validation endpoint as well
	app.Post("/api/directory/validate", fileOperationLimiter, func(req DirectoryAPIRequest, res DirectoryAPIResponse, _ DirectoryAPINextFunction) {
		rawPath := queryStringValue(req.BodyValue("path"))

		if rawPath == "" {
			res.Status(400).JSON(map[string]string{"error": "Path is required"})
			return
		}

		// Validate path to prevent directory traversal / 验证路径以防止目录遍历
		validatedPath, err := ValidatePath(rawPath, nil)
		if err != nil {
			res.Status(403).JSON(map[string]string{"error": err.Error()})
			return
		}

		// Use filepath.EvalSymlinks to get canonical path (acts as sanitizer for CodeQL)
		var dirPath string
		canonicalPath, err := filepath.EvalSymlinks(validatedPath)
		if err != nil {
			res.Status(404).JSON(map[string]string{"error": "Path does not exist"})
			return
		}
		dirPath, err = ValidatePath(canonicalPath, []string{validatedPath})
		if err != nil {
			res.Status(403).JSON(map[string]string{"error": err.Error()})
			return
		}

		// Break taint flow by creating a new sanitized string
		safeValidatedPath := dirPath

		// 检查是否为目录
		info, err := os.Stat(safeValidatedPath)
		if err != nil {
			res.Status(404).JSON(map[string]string{"error": "Unable to access path"})
			return
		}
		if !info.IsDir() {
			res.Status(400).JSON(map[string]string{"error": "Path is not a directory"})
			return
		}

		// 检查是否可读
		// In Go, we can't directly check read permission like fs.accessSync in Node.js
		// We try to open the directory for reading
		f, err := os.Open(safeValidatedPath)
		if err != nil {
			res.Status(403).JSON(map[string]string{"error": "Directory is not readable"})
			return
		}
		f.Close()

		res.JSON(ValidationResponse{
			Valid: true,
			Path:  safeValidatedPath,
			Name:  filepath.Base(safeValidatedPath),
		})
	})

	/**
	 * 获取常用目录快捷方式
	 * GET /api/directory/shortcuts
	 */
	// Rate limit shortcut fetching to keep behavior consistent
	app.Get("/api/directory/shortcuts", fileOperationLimiter, func(_ DirectoryAPIRequest, res DirectoryAPIResponse, _ DirectoryAPINextFunction) {
		shortcuts := []Shortcut{
			{
				Name: "AionUi Directory",
				Path: getWorkingDir(),
				Icon: "🤖",
			},
			{
				Name: "Home",
				Path: getHomeDir(),
				Icon: "🏠",
			},
			{
				Name: "Desktop",
				Path: filepath.Join(getHomeDir(), "Desktop"),
				Icon: "🖥️",
			},
			{
				Name: "Documents",
				Path: filepath.Join(getHomeDir(), "Documents"),
				Icon: "📄",
			},
			{
				Name: "Downloads",
				Path: filepath.Join(getHomeDir(), "Downloads"),
				Icon: "📥",
			},
		}

		// Filter to only existing shortcuts
		filtered := make([]Shortcut, 0, len(shortcuts))
		for _, shortcut := range shortcuts {
			if _, err := os.Stat(shortcut.Path); err == nil {
				filtered = append(filtered, shortcut)
			}
		}

		res.JSON(filtered)
	})
}
