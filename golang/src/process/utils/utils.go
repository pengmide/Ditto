/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf16"

	commonconfig "ditto-golang/src/common/config"
	"ditto-golang/src/common/platform"
)

// TODO(refactor-go): Replace the map-based directory tree payloads in this file
// with the concrete Go mirror of src/common/adapter/ipcBridge.ts IDirOrFile
// once that shared type is implemented.
//
// TODO(refactor-go): Replace HasElectronAppPath/getElectronPathOrFallback/
// getEnvAwareNameForUtils/needsCliSafeSymlinksForUtils with direct calls into
// the mirrored common/platform and common/config/appEnv Go packages once those
// files are implemented. These placeholders intentionally panic instead of
// introducing local fallback shims for missing external dependencies.

type DirOrFile = map[string]any

type ReadDirectoryRecursiveAbortController interface {
	IsAborted() bool
}

type ReadDirectoryRecursiveFileService interface {
	ShouldIgnoreFile(path string) bool
}

type ReadDirectoryRecursiveSearchProcess struct {
	File int `json:"file"`
	Dir  int `json:"dir"`
}

type ReadDirectoryRecursiveSearchResult struct {
	File  int       `json:"file"`
	Dir   int       `json:"dir"`
	Match DirOrFile `json:"match,omitempty"`
}

type ReadDirectoryRecursiveSearchOptions struct {
	Text      string
	OnProcess func(result ReadDirectoryRecursiveSearchResult)
	Process   *ReadDirectoryRecursiveSearchProcess
}

type ReadDirectoryRecursiveOptions struct {
	Root            *string
	AbortController ReadDirectoryRecursiveAbortController
	FileService     ReadDirectoryRecursiveFileService
	MaxDepth        *int
	Search          *ReadDirectoryRecursiveSearchOptions
}

type CopyOptions struct {
	Overwrite *bool `json:"overwrite,omitempty"`
}

func HasElectronAppPath() bool {
	return platform.IsElectronRuntime()
}

func getElectronPathOrFallback(name string) string {
	paths := platform.GetPlatformServices().Paths
	switch name {
	case "temp":
		return paths.GetTempDir()
	case "home":
		return paths.GetHomeDir()
	case "userData":
		return paths.GetDataDir()
	default:
		panic(utilsTodo("unsupported Electron path name %q", name))
	}
}

func GetTempPath() string {
	rootPath := getElectronPathOrFallback("temp")
	return filepath.Join(rootPath, "aionui")
}

// Ensure CLI-safe symlink exists and return the symlink path.
// On macOS, creates a symlink in home directory to avoid spaces in paths.
// CLI tools like Qwen can't handle spaces in paths properly.
//
// 确保 CLI 安全符号链接存在并返回符号链接路径。
// 在 macOS 上，在用户目录创建符号链接以避免路径中的空格。
// CLI 工具如 Qwen 无法正确处理路径中的空格。
func ensureCliSafeSymlink(targetPath string, symlinkName string) string {
	// Only needed when the platform explicitly requires CLI-safe symlinks
	// (Electron on macOS, where userData lives under "Application Support" which contains spaces)
	if !needsCliSafeSymlinksForUtils() {
		return targetPath
	}

	homePath := getElectronPathOrFallback("home")
	symlinkPath := filepath.Join(homePath, symlinkName)

	// Ensure symlink exists
	if stats, err := os.Lstat(symlinkPath); err == nil {
		if stats.Mode()&os.ModeSymlink != 0 {
			// Symlink exists, verify it points to the correct location
			target, readErr := os.Readlink(symlinkPath)
			if readErr == nil && target == targetPath {
				// Ensure the target directory still exists (broken symlink if deleted, #841)
				if !pathExists(targetPath) {
					if mkdirErr := os.MkdirAll(targetPath, 0o755); mkdirErr != nil {
						return targetPath
					}
				}
				return symlinkPath
			}

			// Wrong target, remove and recreate
			if removeErr := os.Remove(symlinkPath); removeErr != nil {
				return targetPath
			}
		} else if stats.IsDir() {
			// Real directory exists, don't touch it
			return targetPath
		} else {
			// Regular file blocking the symlink path (#841), remove it
			if removeErr := os.Remove(symlinkPath); removeErr != nil {
				return targetPath
			}
		}
	}

	// Create the symlink if missing.
	if !pathExists(targetPath) {
		if err := os.MkdirAll(targetPath, 0o755); err != nil {
			return targetPath
		}
	}

	if err := os.Symlink(targetPath, symlinkPath); err != nil {
		return targetPath
	}

	return symlinkPath
}

// Get data path, using CLI-safe symlink on macOS.
// Release builds use ~/.aionui; dev builds use ~/.aionui-dev.
// 获取数据目录路径，macOS 上使用符号链接。
// Release 使用 ~/.aionui，Dev 模式使用 ~/.aionui-dev。
func GetDataPath() string {
	rootPath := getElectronPathOrFallback("userData")
	dataPath := filepath.Join(rootPath, "aionui")
	return ensureCliSafeSymlink(dataPath, getEnvAwareNameForUtils(".aionui"))
}

// Get config path, using CLI-safe symlink on macOS.
// Release builds use ~/.aionui-config; dev builds use ~/.aionui-config-dev.
// 获取配置目录路径，macOS 上使用符号链接。
// Release 使用 ~/.aionui-config，Dev 模式使用 ~/.aionui-config-dev。
func GetConfigPath() string {
	rootPath := getElectronPathOrFallback("userData")
	configPath := filepath.Join(rootPath, "config")
	return ensureCliSafeSymlink(configPath, getEnvAwareNameForUtils(".aionui-config"))
}

func GenerateHashWithFullName(fullName string) string {
	var hash int32
	for _, char := range utf16.Encode([]rune(fullName)) {
		hash = (hash << 5) - hash + int32(char)
	}

	// 取绝对值并转换为16进制，然后取前8位
	value := int64(hash)
	if value < 0 {
		value = -value
	}

	return fmt.Sprintf("%08x", value)
}

// 递归读取目录内容，返回树状结构
func ReadDirectoryRecursive(dirPath string, options *ReadDirectoryRecursiveOptions) (DirOrFile, error) {
	root := dirPath
	maxDepth := 1
	var abortController ReadDirectoryRecursiveAbortController
	var fileService ReadDirectoryRecursiveFileService
	var search *ReadDirectoryRecursiveSearchOptions

	if options != nil {
		if options.Root != nil {
			root = *options.Root
		}
		if options.MaxDepth != nil {
			maxDepth = *options.MaxDepth
		}
		abortController = options.AbortController
		fileService = options.FileService
		search = options.Search
	}

	searchText := ""
	onSearchProcess := func(ReadDirectoryRecursiveSearchResult) {}
	process := &ReadDirectoryRecursiveSearchProcess{File: 0, Dir: 1}

	if search != nil {
		searchText = search.Text
		if search.OnProcess != nil {
			onSearchProcess = search.OnProcess
		}
		if search.Process != nil {
			process = search.Process
		}
	}

	matchSearch := func(fullPath string) bool {
		if searchText == "" {
			return false
		}
		return strings.Contains(fullPath, searchText)
	}

	checkStatus := func() error {
		if abortController != nil && abortController.IsAborted() {
			return fmt.Errorf("readDirectoryRecursive aborted!")
		}
		return nil
	}

	stats, err := os.Stat(dirPath)
	if err != nil {
		// Directory may have been deleted (e.g. cleaned-up temp workspace)
		return nil, nil
	}
	if !stats.IsDir() {
		return nil, nil
	}

	result := DirOrFile{
		"name":         filepath.Base(dirPath),
		"fullPath":     dirPath,
		"relativePath": relativePath(root, dirPath),
		"isDir":        true,
		"isFile":       false,
		"children":     []DirOrFile{},
	}

	searchResult := matchSearch(dirOrFileName(result))
	var match DirOrFile
	if searchResult {
		match = result
	}

	onSearchProcess(ReadDirectoryRecursiveSearchResult{
		File:  process.File,
		Dir:   process.Dir,
		Match: match,
	})

	if maxDepth == 0 || searchResult {
		return result, nil
	}

	if err := checkStatus(); err != nil {
		return nil, err
	}

	items, err := os.ReadDir(dirPath)
	if err != nil {
		// Permission denied (EPERM/EACCES) or other fs errors — skip this directory
		return result, nil
	}

	if err := checkStatus(); err != nil {
		return nil, err
	}

	for _, item := range items {
		if err := checkStatus(); err != nil {
			return nil, err
		}

		if item.Name() == "node_modules" {
			continue
		}

		itemPath := filepath.Join(dirPath, item.Name())
		if fileService != nil && fileService.ShouldIgnoreFile(itemPath) {
			continue
		}

		itemStats, statErr := os.Stat(itemPath)
		if statErr != nil {
			// File may have been deleted between readdir and stat (race condition)
			continue
		}

		if itemStats.IsDir() {
			process.Dir++
			nextMaxDepth := maxDepth
			if searchText == "" {
				nextMaxDepth = maxDepth - 1
			}

			child, childErr := ReadDirectoryRecursive(itemPath, &ReadDirectoryRecursiveOptions{
				Root:            &root,
				AbortController: abortController,
				FileService:     fileService,
				MaxDepth:        &nextMaxDepth,
				Search: &ReadDirectoryRecursiveSearchOptions{
					Text:    searchText,
					Process: process,
					OnProcess: func(searchResult ReadDirectoryRecursiveSearchResult) {
						if searchResult.Match != nil {
							children := dirOrFileChildren(result)
							if !containsDirOrFileFullPath(children, dirOrFileFullPath(searchResult.Match)) {
								children = append(children, searchResult.Match)
								setDirOrFileChildren(result, children)
							}
							onSearchProcess(ReadDirectoryRecursiveSearchResult{
								File:  process.File,
								Dir:   process.Dir,
								Match: result,
							})
						}
					},
				},
			})
			if childErr != nil {
				return nil, childErr
			}

			if child != nil && searchText == "" {
				children := dirOrFileChildren(result)
				children = append(children, child)
				setDirOrFileChildren(result, children)
			}
			continue
		}

		child := DirOrFile{
			"name":         item.Name(),
			"relativePath": relativePath(root, itemPath),
			"fullPath":     itemPath,
			"isDir":        false,
			"isFile":       true,
		}

		if searchText == "" {
			children := dirOrFileChildren(result)
			children = append(children, child)
			setDirOrFileChildren(result, children)
			continue
		}

		searchResult = matchSearch(dirOrFileName(child))
		if searchResult {
			children := dirOrFileChildren(result)
			children = append(children, child)
			setDirOrFileChildren(result, children)
		}

		process.File++
		match = nil
		if searchResult {
			match = result
		}

		onSearchProcess(ReadDirectoryRecursiveSearchResult{
			File:  process.File,
			Dir:   process.Dir,
			Match: match,
		})
	}

	sortDirOrFileChildren(result)
	return result, nil
}

// 递归复制目录
// 注意：包含路径验证，防止复制到自身或子目录导致无限递归（修复 Windows 下 cache 目录循环创建的 bug）
func CopyDirectoryRecursively(src string, dest string, options *CopyOptions) error {
	overwrite := true
	if options != nil && options.Overwrite != nil {
		overwrite = *options.Overwrite
	}

	// 标准化路径：Windows 转小写（不区分大小写），Unix/macOS 保持原样（区分大小写）
	isWindows := runtime.GOOS == "windows"
	normalizedSrc := normalizedComparisonPath(src, isWindows)
	normalizedDest := normalizedComparisonPath(dest, isWindows)

	// 防止复制到自身 (F:\code -> F:\code)
	if normalizedSrc == normalizedDest {
		return fmt.Errorf("Cannot copy directory into itself: %s", src)
	}

	// 防止复制到子目录 (F:\code -> F:\code\cache) - 会导致无限递归
	if strings.HasPrefix(normalizedDest, normalizedSrc+string(os.PathSeparator)) {
		return fmt.Errorf("Cannot copy directory into its subdirectory: %s -> %s", src, dest)
	}

	// 防止复制到父目录 (F:\code\cache -> F:\code)
	if strings.HasPrefix(normalizedSrc, normalizedDest+string(os.PathSeparator)) {
		return fmt.Errorf("Cannot copy parent directory into child directory: %s -> %s", src, dest)
	}

	if !pathExists(dest) {
		if err := os.MkdirAll(dest, 0o755); err != nil {
			return err
		}
	}

	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		destPath := filepath.Join(dest, entry.Name())

		if entry.IsDir() {
			if !pathExists(destPath) {
				if err := os.MkdirAll(destPath, 0o755); err != nil {
					return err
				}
			}
			if err := CopyDirectoryRecursively(srcPath, destPath, options); err != nil {
				return err
			}
			continue
		}

		// 如果不覆盖且目标文件已存在，跳过
		if !overwrite && pathExists(destPath) {
			continue
		}
		if err := copyFile(srcPath, destPath); err != nil {
			return err
		}
	}

	return nil
}

// 验证两个目录的文件名结构是否相同
func VerifyDirectoryFiles(dir1 string, dir2 string) bool {
	if !pathExists(dir1) || !pathExists(dir2) {
		return false
	}

	entries1, err := os.ReadDir(dir1)
	if err != nil {
		log.Printf("[AionUi] Error verifying directory files: %v", err)
		return false
	}

	entries2, err := os.ReadDir(dir2)
	if err != nil {
		log.Printf("[AionUi] Error verifying directory files: %v", err)
		return false
	}

	if len(entries1) != len(entries2) {
		return false
	}

	sort.Slice(entries1, func(i int, j int) bool {
		return entries1[i].Name() < entries1[j].Name()
	})
	sort.Slice(entries2, func(i int, j int) bool {
		return entries2[i].Name() < entries2[j].Name()
	})

	for i := 0; i < len(entries1); i++ {
		entry1 := entries1[i]
		entry2 := entries2[i]

		if entry1.Name() != entry2.Name() || entry1.IsDir() != entry2.IsDir() {
			return false
		}

		if entry1.IsDir() {
			path1 := filepath.Join(dir1, entry1.Name())
			path2 := filepath.Join(dir2, entry2.Name())
			if !VerifyDirectoryFiles(path1, path2) {
				return false
			}
		}
	}

	return true
}

func CopyFilesToDirectory(dir string, files []string, skipCleanup bool, cacheDir *string) []string {
	if files == nil {
		return []string{}
	}

	tempDir := ""
	if cacheDir != nil {
		tempDir = filepath.Join(*cacheDir, "temp")
	}

	copiedFiles := make([]string, 0, len(files))
	resolvedDir := resolveAbsolutePath(dir)

	for _, file := range files {
		// 确保文件路径是绝对路径
		absoluteFilePath := file
		if !filepath.IsAbs(file) {
			absoluteFilePath = resolveAbsolutePath(file)
		}

		// 检查源文件是否存在
		if _, err := os.Stat(absoluteFilePath); err != nil {
			log.Printf("[AionUi] Source file does not exist, skipping: %s", absoluteFilePath)
			log.Printf("[AionUi] Original path: %s", file)
			// 跳过不存在的文件，而不是抛出错误
			continue
		}

		// Skip files that are already inside the target directory to avoid duplicates
		// 跳过已在目标目录中的文件，避免创建重复副本
		resolvedFile := resolveAbsolutePath(absoluteFilePath)
		if strings.HasPrefix(resolvedFile, resolvedDir+string(os.PathSeparator)) {
			copiedFiles = append(copiedFiles, absoluteFilePath)
			continue
		}

		// 使用原始文件名，只在目标文件已存在时才添加唯一后缀
		// Use original filename, only add unique suffix when destination exists
		fileName := filepath.Base(absoluteFilePath)
		destPath := filepath.Join(dir, fileName)

		// 如果目标文件已存在，添加时间戳后缀避免覆盖
		// If destination exists, add timestamp suffix to avoid overwriting
		if pathExists(destPath) {
			ext := filepath.Ext(fileName)
			baseName := strings.TrimSuffix(fileName, ext)
			fileName = fmt.Sprintf("%s_%d%s", baseName, time.Now().UnixMilli(), ext)
			destPath = filepath.Join(dir, fileName)
		}

		if err := copyFile(absoluteFilePath, destPath); err != nil {
			log.Printf("[AionUi] Failed to copy file from %s to %s: %v", absoluteFilePath, destPath, err)
		} else {
			copiedFiles = append(copiedFiles, destPath)
		}

		// 如果是临时文件，复制完成后删除
		if tempDir != "" && strings.HasPrefix(absoluteFilePath, tempDir) && !skipCleanup {
			if err := os.Remove(absoluteFilePath); err != nil {
				log.Printf("Failed to cleanup temp file %s: %v", absoluteFilePath, err)
			}
		}
	}

	return copiedFiles
}

func EnsureDirectory(dirPath string) {
	if stats, err := os.Lstat(dirPath); err == nil {
		if stats.IsDir() {
			return
		}

		if stats.Mode()&os.ModeSymlink != 0 {
			// Verify symlink target actually exists (#841 - broken symlink)
			if pathExists(dirPath) {
				return
			}

			// Broken symlink, remove so MkdirAll can work on the real path
			_ = os.Remove(dirPath)
		} else {
			// Regular file blocking the directory path (#841), remove it
			_ = os.Remove(dirPath)
		}
	}

	_ = os.MkdirAll(dirPath, 0o755)
}

func utilsTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}

func needsCliSafeSymlinksForUtils() bool {
	return platform.GetPlatformServices().Paths.NeedsCliSafeSymlinks()
}

func getEnvAwareNameForUtils(baseName string) string {
	return commonconfig.GetEnvAwareName(baseName)
}

func relativePath(root string, target string) string {
	relative, err := filepath.Rel(root, target)
	if err != nil {
		return target
	}
	return relative
}

func dirOrFileName(node DirOrFile) string {
	name, _ := node["name"].(string)
	return name
}

func dirOrFileFullPath(node DirOrFile) string {
	fullPath, _ := node["fullPath"].(string)
	return fullPath
}

func dirOrFileIsDir(node DirOrFile) bool {
	isDir, _ := node["isDir"].(bool)
	return isDir
}

func dirOrFileChildren(node DirOrFile) []DirOrFile {
	if node == nil {
		return []DirOrFile{}
	}

	children, ok := node["children"].([]DirOrFile)
	if !ok || children == nil {
		return []DirOrFile{}
	}
	return children
}

func setDirOrFileChildren(node DirOrFile, children []DirOrFile) {
	if node == nil {
		return
	}
	node["children"] = children
}

func containsDirOrFileFullPath(children []DirOrFile, fullPath string) bool {
	for _, child := range children {
		if dirOrFileFullPath(child) == fullPath {
			return true
		}
	}
	return false
}

func sortDirOrFileChildren(node DirOrFile) {
	children := dirOrFileChildren(node)
	sort.Slice(children, func(i int, j int) bool {
		left := children[i]
		right := children[j]
		if dirOrFileIsDir(left) && !dirOrFileIsDir(right) {
			return true
		}
		if !dirOrFileIsDir(left) && dirOrFileIsDir(right) {
			return false
		}
		return dirOrFileName(left) < dirOrFileName(right)
	})
	setDirOrFileChildren(node, children)
}

func normalizedComparisonPath(input string, isWindows bool) string {
	resolved := resolveAbsolutePath(input)
	if isWindows {
		return strings.ToLower(resolved)
	}
	return resolved
}

func resolveAbsolutePath(input string) string {
	resolved, err := filepath.Abs(input)
	if err != nil {
		return filepath.Clean(input)
	}
	return resolved
}

func pathExists(target string) bool {
	if _, err := os.Stat(target); err != nil {
		return false
	}
	return true
}

func copyFile(src string, dest string) error {
	source, err := os.Open(src)
	if err != nil {
		return err
	}
	defer source.Close()

	info, err := source.Stat()
	if err != nil {
		return err
	}

	destination, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode())
	if err != nil {
		return err
	}

	_, copyErr := io.Copy(destination, source)
	closeErr := destination.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return nil
}
