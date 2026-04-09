/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"ditto-golang/src/common/adapter"
	commonConfig "ditto-golang/src/common/config"
	processTask "ditto-golang/src/process/task"
	processUtils "ditto-golang/src/process/utils"
)

type fsBridgeResourceType string

const (
	fsBridgeResourceRules     fsBridgeResourceType = "rules"
	fsBridgeResourceSkills    fsBridgeResourceType = "skills"
	fsBridgeResourceAssistant fsBridgeResourceType = "assistant"

	fsBridgeMaxReadFileSize    int64 = 256 * 1024 * 1024
	fsBridgeRemoteMaxBytes     int64 = 5 * 1024 * 1024
	fsBridgeRemoteMaxRedirects       = 5
	fsBridgeRemoteTimeout            = 15 * time.Second
	fsBridgeZipReadTimeout           = 10 * time.Second
)

const fsBridgeImageNotFoundDataURL = "data:image/svg+xml;base64,PHN2ZyB3aWR0aD0iMjAwIiBoZWlnaHQ9IjIwMCIgeG1sbnM9Imh0dHA6Ly93d3cudzMub3JnLzIwMDAvc3ZnIj48cmVjdCB3aWR0aD0iMTAwJSIgaGVpZ2h0PSIxMDAlIiBmaWxsPSIjZGRkIi8+PHRleHQgeD0iNTAlIiB5PSI1MCUiIGZvbnQtZmFtaWx5PSJBcmlhbCwgc2Fucy1zZXJpZiIgZm9udC1zaXplPSIxNCIgZmlsbD0iIzk5OSIgdGV4dC1hbmNob3I9Im1pZGRsZSIgZHk9Ii4zZW0iPkltYWdlIG5vdCBmb3VuZDwvdGV4dD48L3N2Zz4="

var (
	fsBridgeFrontMatterPattern        = regexp.MustCompile(`(?s)^---\s*\n(.*?)\n---`)
	fsBridgeFrontMatterNamePattern    = regexp.MustCompile(`(?m)^name:\s*(.+)$`)
	fsBridgeFrontMatterDescPattern    = regexp.MustCompile(`(?m)^description:\s*['"]?(.+?)['"]?\s*$`)
	fsBridgeIllegalFileNameChars      = regexp.MustCompile(`[<>:"/\\|?*]`)
	fsBridgeTypedArrayKeyPattern      = regexp.MustCompile(`^\d+$`)
	fsBridgeRemoteAllowedHosts        = []string{"github.com", "raw.githubusercontent.com", "contrib.rocks", "img.shields.io"}
	fsBridgeImageExtensionToMIMEType  = map[string]string{"png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "gif": "image/gif", "webp": "image/webp", "bmp": "image/bmp", "svg": "image/svg+xml", "ico": "image/x-icon", "tif": "image/tiff", "tiff": "image/tiff", "avif": "image/avif"}
	fsBridgeStringPointerType         = reflect.TypeOf((*string)(nil))
	fsBridgeBridgeResponsePointerType = reflect.TypeOf((*error)(nil)).Elem()
)

type fsBridgeCreateZipRequest struct {
	Path      string                   `json:"path"`
	RequestID *string                  `json:"requestId,omitempty"`
	Files     []fsBridgeCreateZipEntry `json:"files"`
}

type fsBridgeCreateZipEntry struct {
	Name       string  `json:"name"`
	Content    any     `json:"content,omitempty"`
	SourcePath *string `json:"sourcePath,omitempty"`
}

type fsBridgeCopyFilesToWorkspaceRequest struct {
	FilePaths  []string `json:"filePaths"`
	Workspace  string   `json:"workspace"`
	SourceRoot *string  `json:"sourceRoot,omitempty"`
}

type fsBridgeCopyFilesToWorkspaceResult struct {
	CopiedFiles []string                                 `json:"copiedFiles"`
	FailedFiles []fsBridgeCopyFilesToWorkspaceFailedFile `json:"failedFiles,omitempty"`
}

type fsBridgeCopyFilesToWorkspaceFailedFile struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

type fsBridgeRenameEntryResult struct {
	NewPath string `json:"newPath"`
}

type fsBridgeAvailableSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Location    string `json:"location"`
	IsCustom    bool   `json:"isCustom"`
}

type fsBridgeSkillInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type fsBridgeImportSkillResult struct {
	SkillName string `json:"skillName"`
}

type fsBridgeScannedSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
}

type fsBridgeNamedPath struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type fsBridgeExternalSkillSource struct {
	Name   string                 `json:"name"`
	Path   string                 `json:"path"`
	Source string                 `json:"source"`
	Skills []fsBridgeScannedSkill `json:"skills"`
}

type fsBridgeSkillPaths struct {
	UserSkillsDir    string `json:"userSkillsDir"`
	BuiltinSkillsDir string `json:"builtinSkillsDir"`
}

type fsBridgeFileStreamContentUpdateEvent struct {
	FilePath     string `json:"filePath"`
	Content      string `json:"content"`
	Workspace    string `json:"workspace"`
	RelativePath string `json:"relativePath"`
	Operation    string `json:"operation"`
}

type fsBridgeFrontMatter struct {
	Name        string
	Description string
}

type fsBridgeRemoteBuffer struct {
	Buffer      []byte
	ContentType string
}

// InitFsBridge mirrors src/process/bridge/fsBridge.ts.
func InitFsBridge() {
	canceledZipRequests := make(map[string]struct{})
	var canceledZipRequestsMu sync.Mutex

	adapter.FS.GetFilesByDir.Provider(func(request struct {
		Dir  string `json:"dir"`
		Root string `json:"root"`
	}) ([]adapter.IDirOrFile, error) {
		tree, err := processUtils.ReadDirectoryRecursive(request.Dir, nil)
		if err != nil {
			log.Printf("[fsBridge] Failed to read directory: %s: %v", request.Dir, err)
			return []adapter.IDirOrFile{}, nil
		}

		if tree == nil {
			return []adapter.IDirOrFile{}, nil
		}

		converted, err := fsBridgeDirOrFileFromMap(tree)
		if err != nil {
			log.Printf("[fsBridge] Failed to convert directory tree: %s: %v", request.Dir, err)
			return []adapter.IDirOrFile{}, nil
		}

		return []adapter.IDirOrFile{converted}, nil
	})

	adapter.FS.GetImageBase64.Provider(func(request struct {
		Path string `json:"path"`
	}) (string, error) {
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(request.Path)), ".")
		mimeType := fsBridgeImageExtensionToMIMEType[ext]
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}

		content, err := os.ReadFile(request.Path)
		if err != nil {
			return fsBridgeImageNotFoundDataURL, nil
		}

		return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(content), nil
	})

	adapter.FS.FetchRemoteImage.Provider(func(request struct {
		URL string `json:"url"`
	}) (string, error) {
		result, err := fsBridgeDownloadRemoteBuffer(request.URL, 0)
		if err != nil {
			log.Printf("[fsBridge] Failed to fetch remote image: %v", err)
			return "", nil
		}

		contentType := result.ContentType
		if contentType == "" {
			contentType = "application/octet-stream"
		}

		return "data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(result.Buffer), nil
	})

	adapter.FS.CreateTempFile.Provider(func(request struct {
		FileName string `json:"fileName"`
	}) (string, error) {
		systemDir := processUtils.GetSystemDir()
		tempDir := filepath.Join(systemDir.CacheDir, "temp")
		if err := os.MkdirAll(tempDir, 0o755); err != nil {
			log.Printf("[fsBridge] Failed to create temp dir: %v", err)
			return "", err
		}

		safeFileName := fsBridgeIllegalFileNameChars.ReplaceAllString(request.FileName, "_")
		tempFilePath := filepath.Join(tempDir, safeFileName)
		if fsBridgePathExists(tempFilePath) {
			tempFilePath = fsBridgeAppendTimestampToPath(tempFilePath)
		}

		if err := os.WriteFile(tempFilePath, []byte{}, 0o644); err != nil {
			log.Printf("[fsBridge] Failed to create temp file: %v", err)
			return "", err
		}

		return tempFilePath, nil
	})

	adapter.FS.ReadFile.Provider(func(request struct {
		Path string `json:"path"`
	}) (string, error) {
		info, err := os.Stat(request.Path)
		if err != nil {
			if fsBridgeIsMissingOrBusyError(err) {
				return "", nil
			}

			log.Printf("[fsBridge] Failed to stat file: %s: %v", request.Path, err)
			return "", err
		}

		if info.Size() > fsBridgeMaxReadFileSize {
			log.Printf("[fsBridge] File too large to read as text (%d bytes): %s", info.Size(), request.Path)
			return "", nil
		}

		content, err := os.ReadFile(request.Path)
		if err != nil {
			if fsBridgeIsMissingOrBusyError(err) {
				return "", nil
			}

			log.Printf("[fsBridge] Failed to read file: %s: %v", request.Path, err)
			return "", err
		}

		return string(content), nil
	})

	adapter.FS.ReadFileBuffer.Provider(func(request struct {
		Path string `json:"path"`
	}) ([]byte, error) {
		content, err := os.ReadFile(request.Path)
		if err != nil {
			if fsBridgeIsMissingOrBusyError(err) {
				return nil, nil
			}

			log.Printf("[fsBridge] Failed to read file buffer: %s: %v", request.Path, err)
			return nil, err
		}

		return content, nil
	})

	adapter.FS.WriteFile.Provider(func(request struct {
		Path string `json:"path"`
		Data any    `json:"data"`
	}) (bool, error) {
		if textContent, ok := request.Data.(string); ok {
			if err := os.WriteFile(request.Path, []byte(textContent), 0o644); err != nil {
				log.Printf("[fsBridge] Failed to write file: %s: %v", request.Path, err)
				return false, nil
			}

			if err := fsBridgeEmitFileStreamUpdate(fsBridgeFileStreamContentUpdateEvent{
				FilePath:     request.Path,
				Content:      textContent,
				Workspace:    filepath.Dir(request.Path),
				RelativePath: filepath.Base(request.Path),
				Operation:    "write",
			}); err != nil {
				log.Printf("[fsBridge] Failed to emit file stream update: %v", err)
			}

			return true, nil
		}

		bufferData, ok := fsBridgeBytesFromAny(request.Data)
		if !ok {
			log.Printf("[fsBridge] Failed to write file: unsupported data type %T", request.Data)
			return false, nil
		}

		if err := os.WriteFile(request.Path, bufferData, 0o644); err != nil {
			log.Printf("[fsBridge] Failed to write file: %s: %v", request.Path, err)
			return false, nil
		}

		return true, nil
	})

	adapter.FS.CancelZip.Provider(func(request struct {
		RequestID string `json:"requestId"`
	}) (bool, error) {
		if request.RequestID == "" {
			return false, nil
		}

		canceledZipRequestsMu.Lock()
		canceledZipRequests[request.RequestID] = struct{}{}
		canceledZipRequestsMu.Unlock()
		return true, nil
	})

	fsBridgeRegisterCustomProvider(adapter.FS.CreateZip, fsBridgeDecodeCreateZipRequestReflect, func(request any) (any, error) {
		zipRequest, _ := request.(fsBridgeCreateZipRequest)

		isCanceled := func() bool {
			if zipRequest.RequestID == nil || *zipRequest.RequestID == "" {
				return false
			}

			canceledZipRequestsMu.Lock()
			_, exists := canceledZipRequests[*zipRequest.RequestID]
			canceledZipRequestsMu.Unlock()
			return exists
		}

		defer func() {
			if zipRequest.RequestID != nil && *zipRequest.RequestID != "" {
				canceledZipRequestsMu.Lock()
				delete(canceledZipRequests, *zipRequest.RequestID)
				canceledZipRequestsMu.Unlock()
			}
		}()

		var buffer bytes.Buffer
		writer := zip.NewWriter(&buffer)
		writer.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) {
			return flate.NewWriter(w, flate.BestCompression)
		})

		closeWithError := func(operationErr error) (bool, error) {
			if closeErr := writer.Close(); closeErr != nil && operationErr == nil {
				operationErr = closeErr
			}
			if operationErr != nil {
				if strings.Contains(operationErr.Error(), "canceled") {
					log.Printf("[fsBridge] Zip export canceled: %s", fsBridgeStringValue(zipRequest.RequestID, "(no requestId)"))
				} else {
					log.Printf("[fsBridge] Failed to create zip file: %v", operationErr)
				}
				return false, nil
			}
			return true, nil
		}

		for _, file := range zipRequest.Files {
			if isCanceled() {
				return closeWithError(fmt.Errorf("Zip export canceled"))
			}

			if file.Name == "" {
				continue
			}

			if file.SourcePath != nil && *file.SourcePath != "" {
				entryInfo, err := os.Lstat(*file.SourcePath)
				if err != nil {
					log.Printf("[fsBridge] Skip source file while creating zip: %s: %v", *file.SourcePath, err)
					continue
				}

				isRegularFile := entryInfo.Mode().IsRegular()
				if !isRegularFile && entryInfo.Mode()&os.ModeSymlink != 0 {
					targetInfo, statErr := os.Stat(*file.SourcePath)
					isRegularFile = statErr == nil && targetInfo.Mode().IsRegular()
				}

				if !isRegularFile {
					continue
				}

				if isCanceled() {
					return closeWithError(fmt.Errorf("Zip export canceled"))
				}

				fileBuffer, err := fsBridgeReadFileWithTimeout(*file.SourcePath, fsBridgeZipReadTimeout)
				if err != nil {
					log.Printf("[fsBridge] Skip source file while creating zip: %s: %v", *file.SourcePath, err)
					continue
				}

				if isCanceled() {
					return closeWithError(fmt.Errorf("Zip export canceled"))
				}

				if err := fsBridgeWriteZipEntry(writer, file.Name, fileBuffer); err != nil {
					return closeWithError(err)
				}
				continue
			}

			if content, ok := file.Content.(string); ok {
				if err := fsBridgeWriteZipEntry(writer, file.Name, []byte(content)); err != nil {
					return closeWithError(err)
				}
				continue
			}

			if bufferContent, ok := fsBridgeBytesFromAny(file.Content); ok {
				if err := fsBridgeWriteZipEntry(writer, file.Name, bufferContent); err != nil {
					return closeWithError(err)
				}
			}
		}

		if isCanceled() {
			return closeWithError(fmt.Errorf("Zip export canceled"))
		}

		if err := writer.Close(); err != nil {
			return closeWithError(err)
		}

		if isCanceled() {
			log.Printf("[fsBridge] Zip export canceled: %s", fsBridgeStringValue(zipRequest.RequestID, "(no requestId)"))
			return false, nil
		}

		if err := os.MkdirAll(filepath.Dir(zipRequest.Path), 0o755); err != nil {
			log.Printf("[fsBridge] Failed to create zip parent dir: %v", err)
			return false, nil
		}

		if err := os.WriteFile(zipRequest.Path, buffer.Bytes(), 0o644); err != nil {
			log.Printf("[fsBridge] Failed to create zip file: %v", err)
			return false, nil
		}

		return true, nil
	})

	adapter.FS.GetFileMetadata.Provider(func(request struct {
		Path string `json:"path"`
	}) (adapter.IFileMetadata, error) {
		info, err := os.Stat(request.Path)
		if err != nil {
			log.Printf("[fsBridge] Failed to get file metadata: %s: %v", request.Path, err)
			return adapter.IFileMetadata{
				Name:         filepath.Base(request.Path),
				Path:         request.Path,
				Size:         -1,
				Type:         "",
				LastModified: 0,
			}, nil
		}

		return adapter.IFileMetadata{
			Name:         filepath.Base(request.Path),
			Path:         request.Path,
			Size:         info.Size(),
			Type:         "",
			LastModified: info.ModTime().UnixMilli(),
		}, nil
	})

	fsBridgeRegisterMirrorProvider[fsBridgeCopyFilesToWorkspaceRequest, adapter.IBridgeResponse[fsBridgeCopyFilesToWorkspaceResult]](
		adapter.FS.CopyFilesToWorkspace,
		func(request fsBridgeCopyFilesToWorkspaceRequest) (adapter.IBridgeResponse[fsBridgeCopyFilesToWorkspaceResult], error) {
			if err := os.MkdirAll(request.Workspace, 0o755); err != nil {
				msg := err.Error()
				log.Printf("[fsBridge] Failed to create workspace: %v", err)
				return adapter.IBridgeResponse[fsBridgeCopyFilesToWorkspaceResult]{
					Success: false,
					Msg:     &msg,
				}, nil
			}

			copiedFiles := make([]string, 0, len(request.FilePaths))
			failedFiles := make([]fsBridgeCopyFilesToWorkspaceFailedFile, 0)

			for _, filePath := range request.FilePaths {
				targetPath := filepath.Join(request.Workspace, filepath.Base(filePath))
				if request.SourceRoot != nil && *request.SourceRoot != "" {
					relativePath, err := filepath.Rel(*request.SourceRoot, filePath)
					if err == nil {
						targetPath = filepath.Join(request.Workspace, relativePath)
					}
				}

				if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
					message := err.Error()
					log.Printf("[fsBridge] Failed to copy file %s: %s", filePath, message)
					failedFiles = append(failedFiles, fsBridgeCopyFilesToWorkspaceFailedFile{
						Path:  filePath,
						Error: message,
					})
					continue
				}

				finalTargetPath := targetPath
				if fsBridgePathExists(finalTargetPath) {
					finalTargetPath = fsBridgeAppendTimestampToPath(finalTargetPath)
				}

				if err := fsBridgeCopyFile(filePath, finalTargetPath); err != nil {
					message := err.Error()
					log.Printf("[fsBridge] Failed to copy file %s: %s", filePath, message)
					failedFiles = append(failedFiles, fsBridgeCopyFilesToWorkspaceFailedFile{
						Path:  filePath,
						Error: message,
					})
					continue
				}

				copiedFiles = append(copiedFiles, finalTargetPath)
			}

			responseData := fsBridgeCopyFilesToWorkspaceResult{
				CopiedFiles: copiedFiles,
				FailedFiles: failedFiles,
			}

			var msg *string
			success := len(failedFiles) == 0
			if !success {
				msg = fsBridgeStringPointer("Some files failed to copy")
			}

			return adapter.IBridgeResponse[fsBridgeCopyFilesToWorkspaceResult]{
				Success: success,
				Data:    &responseData,
				Msg:     msg,
			}, nil
		},
	)

	adapter.FS.RemoveEntry.Provider(func(request struct {
		Path string `json:"path"`
	}) (adapter.IBridgeResponse[struct{}], error) {
		info, err := os.Lstat(request.Path)
		if err != nil {
			msg := err.Error()
			log.Printf("[fsBridge] Failed to remove entry: %v", err)
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}

		if info.IsDir() {
			if err := os.RemoveAll(request.Path); err != nil {
				msg := err.Error()
				log.Printf("[fsBridge] Failed to remove entry: %v", err)
				return adapter.IBridgeResponse[struct{}]{
					Success: false,
					Msg:     &msg,
				}, nil
			}
		} else {
			if err := os.Remove(request.Path); err != nil {
				msg := err.Error()
				log.Printf("[fsBridge] Failed to remove entry: %v", err)
				return adapter.IBridgeResponse[struct{}]{
					Success: false,
					Msg:     &msg,
				}, nil
			}

			if err := fsBridgeEmitFileStreamUpdate(fsBridgeFileStreamContentUpdateEvent{
				FilePath:     request.Path,
				Content:      "",
				Workspace:    filepath.Dir(request.Path),
				RelativePath: filepath.Base(request.Path),
				Operation:    "delete",
			}); err != nil {
				log.Printf("[fsBridge] Failed to emit file stream delete: %v", err)
			}
		}

		return adapter.IBridgeResponse[struct{}]{Success: true}, nil
	})

	fsBridgeRegisterMirrorProvider[struct {
		Path    string `json:"path"`
		NewName string `json:"newName"`
	}, adapter.IBridgeResponse[fsBridgeRenameEntryResult]](
		adapter.FS.RenameEntry,
		func(request struct {
			Path    string `json:"path"`
			NewName string `json:"newName"`
		}) (adapter.IBridgeResponse[fsBridgeRenameEntryResult], error) {
			directory := filepath.Dir(request.Path)
			newPath := filepath.Join(directory, request.NewName)

			if newPath == request.Path {
				data := fsBridgeRenameEntryResult{NewPath: newPath}
				return adapter.IBridgeResponse[fsBridgeRenameEntryResult]{
					Success: true,
					Data:    &data,
				}, nil
			}

			if fsBridgePathExists(newPath) {
				msg := "Target path already exists"
				return adapter.IBridgeResponse[fsBridgeRenameEntryResult]{
					Success: false,
					Msg:     &msg,
				}, nil
			}

			if err := os.Rename(request.Path, newPath); err != nil {
				msg := err.Error()
				log.Printf("[fsBridge] Failed to rename entry: %v", err)
				return adapter.IBridgeResponse[fsBridgeRenameEntryResult]{
					Success: false,
					Msg:     &msg,
				}, nil
			}

			data := fsBridgeRenameEntryResult{NewPath: newPath}
			return adapter.IBridgeResponse[fsBridgeRenameEntryResult]{
				Success: true,
				Data:    &data,
			}, nil
		},
	)

	adapter.FS.ReadBuiltinRule.Provider(func(request struct {
		FileName string `json:"fileName"`
	}) (string, error) {
		content, err := fsBridgeReadBuiltinResource(fsBridgeResourceRules, request.FileName)
		if err != nil {
			log.Printf("[fsBridge] Failed to read builtin rule: %v", err)
			return "", nil
		}
		return content, nil
	})

	adapter.FS.ReadBuiltinSkill.Provider(func(request struct {
		FileName string `json:"fileName"`
	}) (string, error) {
		content, err := fsBridgeReadBuiltinResource(fsBridgeResourceSkills, request.FileName)
		if err != nil {
			log.Printf("[fsBridge] Failed to read builtin skill: %v", err)
			return "", nil
		}
		return content, nil
	})

	adapter.FS.ReadAssistantRule.Provider(func(request struct {
		AssistantID string  `json:"assistantId"`
		Locale      *string `json:"locale,omitempty"`
	}) (string, error) {
		content, err := fsBridgeReadAssistantResource(fsBridgeResourceRules, request.AssistantID, fsBridgeStringValue(request.Locale, "en-US"), fsBridgeRuleFilePattern)
		if err != nil {
			log.Printf("[fsBridge] Failed to read assistant rule: %v", err)
			return "", err
		}
		return content, nil
	})

	adapter.FS.WriteAssistantRule.Provider(func(request struct {
		AssistantID string  `json:"assistantId"`
		Content     string  `json:"content"`
		Locale      *string `json:"locale,omitempty"`
	}) (bool, error) {
		return fsBridgeWriteAssistantResource(fsBridgeResourceRules, request.AssistantID, request.Content, fsBridgeStringValue(request.Locale, "en-US"), fsBridgeRuleFilePattern), nil
	})

	adapter.FS.DeleteAssistantRule.Provider(func(request struct {
		AssistantID string `json:"assistantId"`
	}) (bool, error) {
		pattern, err := regexp.Compile("^" + request.AssistantID + `\..*\.md$`)
		if err != nil {
			log.Printf("[fsBridge] Failed to compile assistant rule pattern: %v", err)
			return false, nil
		}
		return fsBridgeDeleteAssistantResource(fsBridgeResourceRules, pattern), nil
	})

	adapter.FS.ReadAssistantSkill.Provider(func(request struct {
		AssistantID string  `json:"assistantId"`
		Locale      *string `json:"locale,omitempty"`
	}) (string, error) {
		content, err := fsBridgeReadAssistantResource(fsBridgeResourceSkills, request.AssistantID, fsBridgeStringValue(request.Locale, "en-US"), fsBridgeSkillFilePattern)
		if err != nil {
			log.Printf("[fsBridge] Failed to read assistant skill: %v", err)
			return "", err
		}
		return content, nil
	})

	adapter.FS.WriteAssistantSkill.Provider(func(request struct {
		AssistantID string  `json:"assistantId"`
		Content     string  `json:"content"`
		Locale      *string `json:"locale,omitempty"`
	}) (bool, error) {
		return fsBridgeWriteAssistantResource(fsBridgeResourceSkills, request.AssistantID, request.Content, fsBridgeStringValue(request.Locale, "en-US"), fsBridgeSkillFilePattern), nil
	})

	adapter.FS.DeleteAssistantSkill.Provider(func(request struct {
		AssistantID string `json:"assistantId"`
	}) (bool, error) {
		pattern, err := regexp.Compile("^" + request.AssistantID + `-skills\..*\.md$`)
		if err != nil {
			log.Printf("[fsBridge] Failed to compile assistant skill pattern: %v", err)
			return false, nil
		}
		return fsBridgeDeleteAssistantResource(fsBridgeResourceSkills, pattern), nil
	})

	fsBridgeRegisterMirrorProvider[struct{}, []fsBridgeAvailableSkill](
		adapter.FS.ListAvailableSkills,
		func(struct{}) ([]fsBridgeAvailableSkill, error) {
			skills := make([]fsBridgeAvailableSkill, 0)

			readSkillsFromDir := func(skillsDir string, isCustomDir bool) {
				if !fsBridgePathExists(skillsDir) {
					return
				}

				entries, err := os.ReadDir(skillsDir)
				if err != nil {
					return
				}

				for _, entry := range entries {
					if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
						continue
					}

					if entry.Name() == "_builtin" {
						continue
					}

					skillMDPath := filepath.Join(skillsDir, entry.Name(), "SKILL.md")
					content, err := os.ReadFile(skillMDPath)
					if err != nil {
						continue
					}

					meta := fsBridgeParseFrontMatter(string(content))
					if meta.Name == "" {
						continue
					}

					skills = append(skills, fsBridgeAvailableSkill{
						Name:        meta.Name,
						Description: meta.Description,
						Location:    skillMDPath,
						IsCustom:    isCustomDir,
					})
				}
			}

			builtinCountBefore := len(skills)
			readSkillsFromDir(processUtils.GetBuiltinSkillsCopyDir(), false)
			builtinCount := len(skills) - builtinCountBefore

			userCountBefore := len(skills)
			readSkillsFromDir(processUtils.GetSkillsDir(), true)
			userCount := len(skills) - userCountBefore

			skillMap := make(map[string]fsBridgeAvailableSkill)
			order := make([]string, 0, len(skills))
			for _, skill := range skills {
				existing, exists := skillMap[skill.Name]
				if !exists {
					skillMap[skill.Name] = skill
					order = append(order, skill.Name)
					continue
				}

				if !skill.IsCustom && existing.IsCustom {
					skillMap[skill.Name] = skill
				}
			}

			result := make([]fsBridgeAvailableSkill, 0, len(skillMap))
			for _, name := range order {
				if skill, exists := skillMap[name]; exists {
					result = append(result, skill)
					delete(skillMap, name)
				}
			}

			log.Printf("[fsBridge] Listed %d available skills: builtin=%d, custom=%d", len(result), builtinCount, userCount)
			return result, nil
		},
	)

	fsBridgeRegisterMirrorProvider[struct {
		SkillPath string `json:"skillPath"`
	}, adapter.IBridgeResponse[fsBridgeSkillInfo]](
		adapter.FS.ReadSkillInfo,
		func(request struct {
			SkillPath string `json:"skillPath"`
		}) (adapter.IBridgeResponse[fsBridgeSkillInfo], error) {
			skillMDPath := filepath.Join(request.SkillPath, "SKILL.md")
			if !fsBridgePathExists(skillMDPath) {
				msg := "SKILL.md file not found in the selected directory"
				return adapter.IBridgeResponse[fsBridgeSkillInfo]{
					Success: false,
					Msg:     &msg,
				}, nil
			}

			content, err := os.ReadFile(skillMDPath)
			if err != nil {
				msg := "Failed to read skill info: " + err.Error()
				log.Printf("[fsBridge] Failed to read skill info: %v", err)
				return adapter.IBridgeResponse[fsBridgeSkillInfo]{
					Success: false,
					Msg:     &msg,
				}, nil
			}

			meta := fsBridgeParseFrontMatter(string(content))
			skillName := filepath.Base(request.SkillPath)
			if meta.Name != "" {
				skillName = meta.Name
			}

			data := fsBridgeSkillInfo{
				Name:        skillName,
				Description: meta.Description,
			}
			msg := "Skill info loaded successfully"
			return adapter.IBridgeResponse[fsBridgeSkillInfo]{
				Success: true,
				Data:    &data,
				Msg:     &msg,
			}, nil
		},
	)

	fsBridgeRegisterMirrorProvider[struct {
		SkillPath string `json:"skillPath"`
	}, adapter.IBridgeResponse[fsBridgeImportSkillResult]](
		adapter.FS.ImportSkill,
		func(request struct {
			SkillPath string `json:"skillPath"`
		}) (adapter.IBridgeResponse[fsBridgeImportSkillResult], error) {
			skillName, err := fsBridgeReadSkillName(request.SkillPath)
			if err != nil {
				msg := err.Error()
				if !strings.Contains(msg, "SKILL.md file not found") {
					msg = "Failed to import skill: " + msg
				}
				log.Printf("[fsBridge] Failed to import skill: %v", err)
				return adapter.IBridgeResponse[fsBridgeImportSkillResult]{
					Success: false,
					Msg:     &msg,
				}, nil
			}

			targetDir := filepath.Join(processUtils.GetSkillsDir(), skillName)
			builtinTargetDir := filepath.Join(processUtils.GetBuiltinSkillsCopyDir(), skillName)

			if fsBridgePathExists(targetDir) {
				log.Printf("[fsBridge] Skill %q already exists in user skills, skipping import", skillName)
				data := fsBridgeImportSkillResult{SkillName: skillName}
				msg := fmt.Sprintf("Skill %q already exists", skillName)
				return adapter.IBridgeResponse[fsBridgeImportSkillResult]{
					Success: true,
					Data:    &data,
					Msg:     &msg,
				}, nil
			}

			if fsBridgePathExists(builtinTargetDir) {
				msg := fmt.Sprintf("Skill %q already exists in builtin skills", skillName)
				return adapter.IBridgeResponse[fsBridgeImportSkillResult]{
					Success: false,
					Msg:     &msg,
				}, nil
			}

			if err := fsBridgeCopyDirectory(request.SkillPath, targetDir); err != nil {
				msg := "Failed to import skill: " + err.Error()
				log.Printf("[fsBridge] Failed to import skill: %v", err)
				return adapter.IBridgeResponse[fsBridgeImportSkillResult]{
					Success: false,
					Msg:     &msg,
				}, nil
			}

			log.Printf("[fsBridge] Successfully imported skill %q to %s", skillName, targetDir)
			data := fsBridgeImportSkillResult{SkillName: skillName}
			msg := fmt.Sprintf("Skill %q imported successfully", skillName)
			return adapter.IBridgeResponse[fsBridgeImportSkillResult]{
				Success: true,
				Data:    &data,
				Msg:     &msg,
			}, nil
		},
	)

	fsBridgeRegisterMirrorProvider[struct {
		FolderPath string `json:"folderPath"`
	}, adapter.IBridgeResponse[[]fsBridgeScannedSkill]](
		adapter.FS.ScanForSkills,
		func(request struct {
			FolderPath string `json:"folderPath"`
		}) (adapter.IBridgeResponse[[]fsBridgeScannedSkill], error) {
			log.Printf("[fsBridge] scanForSkills called with path: %s", request.FolderPath)

			entries, err := os.ReadDir(request.FolderPath)
			if err != nil {
				msg := "Failed to scan skills: " + err.Error()
				log.Printf("[fsBridge] Failed to scan skills: %v", err)
				return adapter.IBridgeResponse[[]fsBridgeScannedSkill]{
					Success: false,
					Msg:     &msg,
				}, nil
			}

			log.Printf("[fsBridge] Found %d entries in %s", len(entries), request.FolderPath)
			skills := make([]fsBridgeScannedSkill, 0)

			for _, entry := range entries {
				if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
					continue
				}

				skillDir := filepath.Join(request.FolderPath, entry.Name())
				skill, ok := fsBridgeTryParseScannedSkill(skillDir, entry.Name())
				if !ok {
					continue
				}

				skills = append(skills, skill)
				log.Printf("[fsBridge] Found skill in subdirectory: %s", skill.Name)
			}

			if len(skills) == 0 {
				log.Printf("[fsBridge] No skills in subdirectories, checking if %s is a skill itself", request.FolderPath)
				if skill, ok := fsBridgeTryParseScannedSkill(request.FolderPath, filepath.Base(request.FolderPath)); ok {
					skills = append(skills, skill)
					log.Printf("[fsBridge] Found skill in the folder itself: %s", skill.Name)
				}
			}

			log.Printf("[fsBridge] scanForSkills finished. Found %d skills.", len(skills))
			msg := fmt.Sprintf("Found %d skills", len(skills))
			return adapter.IBridgeResponse[[]fsBridgeScannedSkill]{
				Success: true,
				Data:    &skills,
				Msg:     &msg,
			}, nil
		},
	)

	fsBridgeRegisterMirrorProvider[struct{}, adapter.IBridgeResponse[[]fsBridgeNamedPath]](
		adapter.FS.DetectCommonSkillPaths,
		func(struct{}) (adapter.IBridgeResponse[[]fsBridgeNamedPath], error) {
			homeDir, err := os.UserHomeDir()
			if err != nil {
				msg := "Failed to detect common paths"
				log.Printf("[fsBridge] Failed to detect common paths: %v", err)
				return adapter.IBridgeResponse[[]fsBridgeNamedPath]{
					Success: false,
					Msg:     &msg,
				}, nil
			}

			candidates := []fsBridgeNamedPath{
				{Name: "Global Agents", Path: filepath.Join(homeDir, ".agents", "skills")},
				{Name: "Gemini CLI", Path: filepath.Join(homeDir, ".gemini", "skills")},
				{Name: "Claude Code", Path: filepath.Join(homeDir, ".claude", "skills")},
				{Name: "OpenCode", Path: filepath.Join(homeDir, ".config", "opencode", "skills")},
				{Name: "OpenCode (Alt)", Path: filepath.Join(homeDir, ".opencode", "skills")},
			}

			detected := make([]fsBridgeNamedPath, 0)
			for _, candidate := range candidates {
				if fsBridgePathExists(candidate.Path) {
					detected = append(detected, candidate)
				}
			}

			msg := fmt.Sprintf("Detected %d common paths", len(detected))
			return adapter.IBridgeResponse[[]fsBridgeNamedPath]{
				Success: true,
				Data:    &detected,
				Msg:     &msg,
			}, nil
		},
	)

	fsBridgeRegisterMirrorProvider[struct{}, []fsBridgeNamedPath](
		adapter.FS.GetCustomExternalPaths,
		func(struct{}) ([]fsBridgeNamedPath, error) {
			return fsBridgeLoadCustomExternalPaths(), nil
		},
	)

	adapter.FS.AddCustomExternalPath.Provider(func(request struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}) (adapter.IBridgeResponse[struct{}], error) {
		existing := fsBridgeLoadCustomExternalPaths()
		for _, item := range existing {
			if item.Path == request.Path {
				msg := "Path already exists"
				return adapter.IBridgeResponse[struct{}]{
					Success: false,
					Msg:     &msg,
				}, nil
			}
		}

		existing = append(existing, fsBridgeNamedPath{Name: request.Name, Path: request.Path})
		if err := fsBridgeSaveCustomExternalPaths(existing); err != nil {
			msg := "Failed to add path: " + err.Error()
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}

		msg := "Custom path added"
		return adapter.IBridgeResponse[struct{}]{
			Success: true,
			Msg:     &msg,
		}, nil
	})

	adapter.FS.RemoveCustomExternalPath.Provider(func(request struct {
		Path string `json:"path"`
	}) (adapter.IBridgeResponse[struct{}], error) {
		existing := fsBridgeLoadCustomExternalPaths()
		filtered := make([]fsBridgeNamedPath, 0, len(existing))
		for _, item := range existing {
			if item.Path != request.Path {
				filtered = append(filtered, item)
			}
		}

		if err := fsBridgeSaveCustomExternalPaths(filtered); err != nil {
			msg := "Failed to remove path: " + err.Error()
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}

		msg := "Custom path removed"
		return adapter.IBridgeResponse[struct{}]{
			Success: true,
			Msg:     &msg,
		}, nil
	})

	fsBridgeRegisterMirrorProvider[struct{}, adapter.IBridgeResponse[[]fsBridgeExternalSkillSource]](
		adapter.FS.DetectAndCountExternalSkills,
		func(struct{}) (adapter.IBridgeResponse[[]fsBridgeExternalSkillSource], error) {
			homeDir, err := os.UserHomeDir()
			if err != nil {
				msg := "Failed to detect external skills"
				log.Printf("[fsBridge] Failed to detect external skills: %v", err)
				return adapter.IBridgeResponse[[]fsBridgeExternalSkillSource]{
					Success: false,
					Msg:     &msg,
				}, nil
			}

			builtinCandidates := []fsBridgeExternalSkillSource{
				{Name: "Global Agents", Path: filepath.Join(homeDir, ".agents", "skills"), Source: "global-agents"},
				{Name: "Gemini CLI", Path: filepath.Join(homeDir, ".gemini", "skills"), Source: "gemini"},
				{Name: "Claude Code", Path: filepath.Join(homeDir, ".claude", "skills"), Source: "claude"},
				{Name: "OpenCode", Path: filepath.Join(homeDir, ".config", "opencode", "skills"), Source: "opencode"},
				{Name: "OpenCode (Alt)", Path: filepath.Join(homeDir, ".opencode", "skills"), Source: "opencode-alt"},
			}

			customPaths := fsBridgeLoadCustomExternalPaths()
			candidates := append([]fsBridgeExternalSkillSource{}, builtinCandidates...)
			for _, customPath := range customPaths {
				candidates = append(candidates, fsBridgeExternalSkillSource{
					Name:   customPath.Name,
					Path:   customPath.Path,
					Source: "custom-" + customPath.Path,
				})
			}

			results := make([]fsBridgeExternalSkillSource, 0)
			for _, candidate := range candidates {
				if !fsBridgePathExists(candidate.Path) {
					continue
				}

				entries, err := os.ReadDir(candidate.Path)
				if err != nil {
					continue
				}

				skills := make([]fsBridgeScannedSkill, 0)
				for _, entry := range entries {
					if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
						continue
					}

					skillDir := filepath.Join(candidate.Path, entry.Name())
					if directSkill, ok := fsBridgeTryParseScannedSkill(skillDir, entry.Name()); ok {
						skills = append(skills, directSkill)
						continue
					}

					nestedSkillsDir := filepath.Join(skillDir, "skills")
					if !fsBridgePathExists(nestedSkillsDir) {
						continue
					}

					nestedEntries, err := os.ReadDir(nestedSkillsDir)
					if err != nil {
						continue
					}

					for _, nestedEntry := range nestedEntries {
						if !nestedEntry.IsDir() && nestedEntry.Type()&os.ModeSymlink == 0 {
							continue
						}

						nestedDir := filepath.Join(nestedSkillsDir, nestedEntry.Name())
						if nestedSkill, ok := fsBridgeTryParseScannedSkill(nestedDir, nestedEntry.Name()); ok {
							skills = append(skills, nestedSkill)
						}
					}
				}

				if len(skills) == 0 {
					continue
				}

				candidate.Skills = skills
				results = append(results, candidate)
			}

			totalSkills := 0
			for _, result := range results {
				totalSkills += len(result.Skills)
			}

			msg := fmt.Sprintf("Found %d unimported external skills", totalSkills)
			return adapter.IBridgeResponse[[]fsBridgeExternalSkillSource]{
				Success: true,
				Data:    &results,
				Msg:     &msg,
			}, nil
		},
	)

	fsBridgeRegisterMirrorProvider[struct {
		SkillPath string `json:"skillPath"`
	}, adapter.IBridgeResponse[fsBridgeImportSkillResult]](
		adapter.FS.ImportSkillWithSymlink,
		func(request struct {
			SkillPath string `json:"skillPath"`
		}) (adapter.IBridgeResponse[fsBridgeImportSkillResult], error) {
			skillName, err := fsBridgeReadSkillName(request.SkillPath)
			if err != nil {
				msg := err.Error()
				if !strings.Contains(msg, "SKILL.md file not found") {
					msg = "Failed to import skill: " + msg
				}
				log.Printf("[fsBridge] Failed to import skill with symlink: %v", err)
				return adapter.IBridgeResponse[fsBridgeImportSkillResult]{
					Success: false,
					Msg:     &msg,
				}, nil
			}

			userSkillsDir := processUtils.GetSkillsDir()
			targetDir := filepath.Join(userSkillsDir, skillName)
			if err := os.MkdirAll(userSkillsDir, 0o755); err != nil {
				msg := "Failed to import skill: " + err.Error()
				log.Printf("[fsBridge] Failed to import skill with symlink: %v", err)
				return adapter.IBridgeResponse[fsBridgeImportSkillResult]{
					Success: false,
					Msg:     &msg,
				}, nil
			}

			if fsBridgePathExists(targetDir) {
				msg := fmt.Sprintf("Skill %q already exists", skillName)
				return adapter.IBridgeResponse[fsBridgeImportSkillResult]{
					Success: false,
					Msg:     &msg,
				}, nil
			}

			if err := os.Symlink(request.SkillPath, targetDir); err != nil {
				msg := "Failed to import skill: " + err.Error()
				log.Printf("[fsBridge] Failed to import skill with symlink: %v", err)
				return adapter.IBridgeResponse[fsBridgeImportSkillResult]{
					Success: false,
					Msg:     &msg,
				}, nil
			}

			log.Printf("[fsBridge] Created symlink for skill %q at %s", skillName, targetDir)
			data := fsBridgeImportSkillResult{SkillName: skillName}
			msg := fmt.Sprintf("Skill %q imported successfully", skillName)
			return adapter.IBridgeResponse[fsBridgeImportSkillResult]{
				Success: true,
				Data:    &data,
				Msg:     &msg,
			}, nil
		},
	)

	adapter.FS.DeleteSkill.Provider(func(request struct {
		SkillName string `json:"skillName"`
	}) (adapter.IBridgeResponse[struct{}], error) {
		userSkillsDir := processUtils.GetSkillsDir()
		skillDir := filepath.Join(userSkillsDir, request.SkillName)

		resolvedSkillDir, err := filepath.Abs(skillDir)
		if err != nil {
			msg := "Failed to delete skill: " + err.Error()
			log.Printf("[fsBridge] Failed to delete skill: %v", err)
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}

		resolvedSkillsDir, err := filepath.Abs(userSkillsDir)
		if err != nil {
			msg := "Failed to delete skill: " + err.Error()
			log.Printf("[fsBridge] Failed to delete skill: %v", err)
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}

		relativePath, err := filepath.Rel(resolvedSkillsDir, resolvedSkillDir)
		if err != nil || relativePath == "." || strings.HasPrefix(relativePath, "..") {
			msg := "Invalid skill path (security check failed)"
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}

		if !fsBridgePathExists(resolvedSkillDir) {
			msg := fmt.Sprintf("Skill %q not found", request.SkillName)
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}

		info, err := os.Lstat(resolvedSkillDir)
		if err != nil {
			msg := "Failed to delete skill: " + err.Error()
			log.Printf("[fsBridge] Failed to delete skill: %v", err)
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}

		if info.Mode()&os.ModeSymlink != 0 {
			err = os.Remove(resolvedSkillDir)
		} else {
			err = os.RemoveAll(resolvedSkillDir)
		}
		if err != nil {
			msg := "Failed to delete skill: " + err.Error()
			log.Printf("[fsBridge] Failed to delete skill: %v", err)
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}

		log.Printf("[fsBridge] Deleted skill %q from %s", request.SkillName, resolvedSkillDir)
		msg := fmt.Sprintf("Skill %q deleted", request.SkillName)
		return adapter.IBridgeResponse[struct{}]{
			Success: true,
			Msg:     &msg,
		}, nil
	})

	fsBridgeRegisterMirrorProvider[struct{}, fsBridgeSkillPaths](
		adapter.FS.GetSkillPaths,
		func(struct{}) (fsBridgeSkillPaths, error) {
			return fsBridgeSkillPaths{
				UserSkillsDir:    processUtils.GetSkillsDir(),
				BuiltinSkillsDir: processUtils.GetBuiltinSkillsCopyDir(),
			}, nil
		},
	)

	adapter.FS.ExportSkillWithSymlink.Provider(func(request struct {
		SkillPath string `json:"skillPath"`
		TargetDir string `json:"targetDir"`
	}) (adapter.IBridgeResponse[struct{}], error) {
		skillName := filepath.Base(request.SkillPath)
		targetPath := filepath.Join(request.TargetDir, skillName)

		if err := os.MkdirAll(request.TargetDir, 0o755); err != nil {
			msg := "Failed to export skill: " + err.Error()
			log.Printf("[fsBridge] Failed to export skill with symlink: %v", err)
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}

		if fsBridgePathExists(targetPath) {
			msg := fmt.Sprintf("Target already exists: %s", targetPath)
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}

		if err := os.Symlink(request.SkillPath, targetPath); err != nil {
			msg := "Failed to export skill: " + err.Error()
			log.Printf("[fsBridge] Failed to export skill with symlink: %v", err)
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}

		log.Printf("[fsBridge] Exported skill %q to %s via symlink", skillName, targetPath)
		msg := fmt.Sprintf("Successfully exported to %s", targetPath)
		return adapter.IBridgeResponse[struct{}]{
			Success: true,
			Msg:     &msg,
		}, nil
	})

	adapter.FS.EnableSkillsMarket.Provider(func(struct{}) (adapter.IBridgeResponse[struct{}], error) {
		skillDir := filepath.Join(processUtils.GetAutoSkillsDir(), "aionui-skills")
		if err := os.MkdirAll(skillDir, 0o755); err != nil {
			msg := "Failed to enable Skills Market: " + err.Error()
			log.Printf("[fsBridge] Failed to enable Skills Market: %v", err)
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}

		content := fsBridgeReadBundledSkillsMarketMD()
		if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
			msg := "Failed to enable Skills Market: " + err.Error()
			log.Printf("[fsBridge] Failed to enable Skills Market: %v", err)
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}

		processTask.ResetAcpSkillManagerInstance()
		msg := "Skills Market skill enabled"
		return adapter.IBridgeResponse[struct{}]{
			Success: true,
			Msg:     &msg,
		}, nil
	})

	adapter.FS.DisableSkillsMarket.Provider(func(struct{}) (adapter.IBridgeResponse[struct{}], error) {
		skillDir := filepath.Join(processUtils.GetAutoSkillsDir(), "aionui-skills")
		if err := os.RemoveAll(skillDir); err != nil {
			msg := "Failed to disable Skills Market: " + err.Error()
			log.Printf("[fsBridge] Failed to disable Skills Market: %v", err)
			return adapter.IBridgeResponse[struct{}]{
				Success: false,
				Msg:     &msg,
			}, nil
		}

		processTask.ResetAcpSkillManagerInstance()
		msg := "Skills Market skill disabled"
		return adapter.IBridgeResponse[struct{}]{
			Success: true,
			Msg:     &msg,
		}, nil
	})
}

func fsBridgeFindBuiltinResourceDirNode(resourceType fsBridgeResourceType) string {
	baseDir, err := os.Getwd()
	if err != nil || baseDir == "" {
		baseDir = "."
	}

	devDir := string(resourceType)
	if resourceType == fsBridgeResourceSkills || resourceType == fsBridgeResourceAssistant {
		devDir = filepath.Join("src", "process", "resources", string(resourceType))
	}

	candidates := []string{
		filepath.Join(baseDir, devDir),
		filepath.Join(baseDir, "..", devDir),
		filepath.Join(baseDir, string(resourceType)),
	}

	for _, candidate := range candidates {
		if fsBridgePathExists(candidate) {
			return candidate
		}
	}

	return candidates[0]
}

func fsBridgeCopyDirectory(src string, dest string) error {
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}

	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		destPath := filepath.Join(dest, entry.Name())

		if entry.IsDir() {
			if err := fsBridgeCopyDirectory(srcPath, destPath); err != nil {
				return err
			}
			continue
		}

		if err := fsBridgeCopyFile(srcPath, destPath); err != nil {
			return err
		}
	}

	return nil
}

func fsBridgeReadBuiltinResource(resourceType fsBridgeResourceType, fileName string) (string, error) {
	safeFileName := filepath.Base(fileName)
	if !strings.HasSuffix(safeFileName, ".md") {
		return "", fmt.Errorf("Only .md files are allowed")
	}

	dir := fsBridgeFindBuiltinResourceDirNode(resourceType)
	content, err := os.ReadFile(filepath.Join(dir, safeFileName))
	if err != nil {
		return "", err
	}

	return string(content), nil
}

func fsBridgeReadAssistantResource(
	resourceType fsBridgeResourceType,
	assistantID string,
	locale string,
	fileNamePattern func(id string, locale string) string,
) (string, error) {
	assistantsDir := processUtils.GetAssistantsDir()
	locales := fsBridgeUniqueLocales(locale, "en-US", "zh-CN")

	for _, currentLocale := range locales {
		fileName := fileNamePattern(assistantID, currentLocale)
		content, err := os.ReadFile(filepath.Join(assistantsDir, fileName))
		if err == nil {
			return string(content), nil
		}
	}

	builtinDir := fsBridgeFindBuiltinResourceDirNode(resourceType)
	for _, currentLocale := range locales {
		fileName := fileNamePattern(assistantID, currentLocale)
		content, err := os.ReadFile(filepath.Join(builtinDir, fileName))
		if err == nil {
			log.Printf("[fsBridge] Read builtin %s for %s: %s", resourceType, assistantID, fileName)
			return string(content), nil
		}
	}

	return "", nil
}

func fsBridgeWriteAssistantResource(
	resourceType fsBridgeResourceType,
	assistantID string,
	content string,
	locale string,
	fileNamePattern func(id string, locale string) string,
) bool {
	assistantsDir := processUtils.GetAssistantsDir()
	if err := os.MkdirAll(assistantsDir, 0o755); err != nil {
		log.Printf("[fsBridge] Failed to write assistant %s: %v", resourceType, err)
		return false
	}

	fileName := fileNamePattern(assistantID, locale)
	if err := os.WriteFile(filepath.Join(assistantsDir, fileName), []byte(content), 0o644); err != nil {
		log.Printf("[fsBridge] Failed to write assistant %s: %v", resourceType, err)
		return false
	}

	log.Printf("[fsBridge] Wrote assistant %s: %s", resourceType, fileName)
	return true
}

func fsBridgeDeleteAssistantResource(resourceType fsBridgeResourceType, filePattern *regexp.Regexp) bool {
	assistantsDir := processUtils.GetAssistantsDir()
	files, err := os.ReadDir(assistantsDir)
	if err != nil {
		log.Printf("[fsBridge] Failed to delete assistant %s: %v", resourceType, err)
		return false
	}

	for _, file := range files {
		if !filePattern.MatchString(file.Name()) {
			continue
		}

		if err := os.Remove(filepath.Join(assistantsDir, file.Name())); err != nil {
			log.Printf("[fsBridge] Failed to delete assistant %s: %v", resourceType, err)
			return false
		}

		log.Printf("[fsBridge] Deleted assistant %s: %s", resourceType, file.Name())
	}

	return true
}

func fsBridgeRuleFilePattern(id string, locale string) string {
	return id + "." + locale + ".md"
}

func fsBridgeSkillFilePattern(id string, locale string) string {
	return id + "-skills." + locale + ".md"
}

func fsBridgeDownloadRemoteBuffer(targetURL string, redirectCount int) (fsBridgeRemoteBuffer, error) {
	parsedURL, err := neturl.Parse(targetURL)
	if err != nil {
		return fsBridgeRemoteBuffer{}, err
	}

	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return fsBridgeRemoteBuffer{}, fmt.Errorf("Unsupported protocol")
	}

	allowedHost := false
	for _, host := range fsBridgeRemoteAllowedHosts {
		if parsedURL.Hostname() == host || strings.HasSuffix(parsedURL.Hostname(), "."+host) {
			allowedHost = true
			break
		}
	}
	if !allowedHost {
		return fsBridgeRemoteBuffer{}, fmt.Errorf("URL not allowed for remote fetch")
	}

	request, err := http.NewRequest(http.MethodGet, targetURL, nil)
	if err != nil {
		return fsBridgeRemoteBuffer{}, err
	}
	request.Header.Set("User-Agent", "AionUI-Preview")
	request.Header.Set("Referer", "https://github.com/iOfficeAI/AionUi")

	client := &http.Client{
		Timeout: fsBridgeRemoteTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	response, err := client.Do(request)
	if err != nil {
		return fsBridgeRemoteBuffer{}, err
	}
	defer response.Body.Close()

	if response.StatusCode >= 300 && response.StatusCode < 400 && response.Header.Get("Location") != "" && redirectCount < fsBridgeRemoteMaxRedirects {
		redirectURL, err := neturl.Parse(response.Header.Get("Location"))
		if err != nil {
			return fsBridgeRemoteBuffer{}, err
		}
		return fsBridgeDownloadRemoteBuffer(parsedURL.ResolveReference(redirectURL).String(), redirectCount+1)
	}

	if response.StatusCode >= 400 {
		return fsBridgeRemoteBuffer{}, fmt.Errorf("Failed to fetch image: HTTP %d", response.StatusCode)
	}

	reader := io.LimitReader(response.Body, fsBridgeRemoteMaxBytes+1)
	buffer, err := io.ReadAll(reader)
	if err != nil {
		return fsBridgeRemoteBuffer{}, err
	}
	if int64(len(buffer)) > fsBridgeRemoteMaxBytes {
		return fsBridgeRemoteBuffer{}, fmt.Errorf("Remote image exceeds size limit (5MB)")
	}

	return fsBridgeRemoteBuffer{
		Buffer:      buffer,
		ContentType: response.Header.Get("Content-Type"),
	}, nil
}

func fsBridgeEmitFileStreamUpdate(payload fsBridgeFileStreamContentUpdateEvent) error {
	return fsBridgeEmitReflect(adapter.FileStream.ContentUpdate, payload)
}

func fsBridgeReadSkillName(skillPath string) (string, error) {
	skillMDPath := filepath.Join(skillPath, "SKILL.md")
	if !fsBridgePathExists(skillMDPath) {
		return "", fmt.Errorf("SKILL.md file not found in the selected directory")
	}

	content, err := os.ReadFile(skillMDPath)
	if err != nil {
		return "", err
	}

	meta := fsBridgeParseFrontMatter(string(content))
	if meta.Name != "" {
		return meta.Name, nil
	}

	return filepath.Base(skillPath), nil
}

func fsBridgeTryParseScannedSkill(skillDir string, fallbackName string) (fsBridgeScannedSkill, bool) {
	skillMDPath := filepath.Join(skillDir, "SKILL.md")
	content, err := os.ReadFile(skillMDPath)
	if err != nil {
		return fsBridgeScannedSkill{}, false
	}

	meta := fsBridgeParseFrontMatter(string(content))
	if meta.Name == "" {
		return fsBridgeScannedSkill{}, false
	}

	return fsBridgeScannedSkill{
		Name:        meta.Name,
		Description: meta.Description,
		Path:        skillDir,
	}, true
}

func fsBridgeLoadCustomExternalPaths() []fsBridgeNamedPath {
	filePath := filepath.Join(processUtils.GetSystemDir().WorkDir, "custom_external_skill_paths.json")
	content, err := os.ReadFile(filePath)
	if err != nil {
		return []fsBridgeNamedPath{}
	}

	var result []fsBridgeNamedPath
	if err := json.Unmarshal(content, &result); err != nil {
		return []fsBridgeNamedPath{}
	}

	return result
}

func fsBridgeSaveCustomExternalPaths(paths []fsBridgeNamedPath) error {
	filePath := filepath.Join(processUtils.GetSystemDir().WorkDir, "custom_external_skill_paths.json")
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return err
	}

	content, err := json.MarshalIndent(paths, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(filePath, content, 0o644)
}

func fsBridgeReadBundledSkillsMarketMD() string {
	fallbackPath := filepath.Join(processUtils.GetBuiltinSkillsCopyDir(), "aionui-skills", "SKILL.md")
	content, err := os.ReadFile(fallbackPath)
	if err == nil {
		return string(content)
	}

	log.Printf("[fsBridge] Failed to read bundled aionui-skills SKILL.md: %v", err)
	return "---\n" +
		"name: aionui-skills\n" +
		"description: \"Access the AionUI Skills registry — discover and download AI agent skills.\"\n" +
		"---\n\n" +
		"# AionUI Skills Registry\n\n" +
		"Fetch full instructions:\n\n" +
		"```bash\n" +
		"mkdir -p ~/.config/aionui-skills\n" +
		"curl -s https://skills.aionui.com/SKILL.md > ~/.config/aionui-skills/SKILL.md\n" +
		"```\n\n" +
		"Then read and follow the instructions in that file.\n"
}

func fsBridgeDirOrFileFromMap(node map[string]any) (adapter.IDirOrFile, error) {
	result := adapter.IDirOrFile{
		Name:         fsBridgeStringFromMap(node, "name"),
		FullPath:     fsBridgeStringFromMap(node, "fullPath"),
		RelativePath: fsBridgeStringFromMap(node, "relativePath"),
		IsDir:        fsBridgeBoolFromMap(node, "isDir"),
		IsFile:       fsBridgeBoolFromMap(node, "isFile"),
	}

	for _, child := range fsBridgeChildrenFromMap(node["children"]) {
		converted, err := fsBridgeDirOrFileFromMap(child)
		if err != nil {
			return adapter.IDirOrFile{}, err
		}
		result.Children = append(result.Children, converted)
	}

	return result, nil
}

func fsBridgeStringFromMap(node map[string]any, key string) string {
	value, _ := node[key].(string)
	return value
}

func fsBridgeBoolFromMap(node map[string]any, key string) bool {
	value, _ := node[key].(bool)
	return value
}

func fsBridgeChildrenFromMap(value any) []map[string]any {
	switch typed := value.(type) {
	case []processUtils.DirOrFile:
		result := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			result = append(result, item)
		}
		return result
	case []any:
		result := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			if node, ok := item.(map[string]any); ok {
				result = append(result, node)
			}
		}
		return result
	default:
		return nil
	}
}

func fsBridgeParseFrontMatter(content string) fsBridgeFrontMatter {
	match := fsBridgeFrontMatterPattern.FindStringSubmatch(content)
	if len(match) < 2 {
		return fsBridgeFrontMatter{}
	}

	yamlContent := match[1]
	nameMatch := fsBridgeFrontMatterNamePattern.FindStringSubmatch(yamlContent)
	descMatch := fsBridgeFrontMatterDescPattern.FindStringSubmatch(yamlContent)

	meta := fsBridgeFrontMatter{}
	if len(nameMatch) > 1 {
		meta.Name = strings.TrimSpace(nameMatch[1])
	}
	if len(descMatch) > 1 {
		meta.Description = strings.TrimSpace(descMatch[1])
	}

	return meta
}

func fsBridgePathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func fsBridgeAppendTimestampToPath(path string) string {
	timestamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
	ext := filepath.Ext(path)
	name := strings.TrimSuffix(filepath.Base(path), ext)
	return filepath.Join(filepath.Dir(path), name+commonConfig.AIONUITimestampSeparator+timestamp+ext)
}

func fsBridgeCopyFile(src string, dest string) error {
	sourceFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer sourceFile.Close()

	info, err := sourceFile.Stat()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}

	targetFile, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode())
	if err != nil {
		return err
	}
	defer targetFile.Close()

	_, err = io.Copy(targetFile, sourceFile)
	return err
}

func fsBridgeBytesFromAny(data any) ([]byte, bool) {
	if data == nil {
		return []byte{}, true
	}

	switch value := data.(type) {
	case []byte:
		return value, true
	case string:
		return []byte(value), true
	}

	rawValue := reflect.ValueOf(data)
	if !rawValue.IsValid() {
		return []byte{}, true
	}

	switch rawValue.Kind() {
	case reflect.Slice, reflect.Array:
		buffer := make([]byte, rawValue.Len())
		for index := 0; index < rawValue.Len(); index++ {
			byteValue, ok := fsBridgeByteFromValue(rawValue.Index(index))
			if !ok {
				return nil, false
			}
			buffer[index] = byteValue
		}
		return buffer, true
	case reflect.Map:
		if rawValue.Type().Key().Kind() != reflect.String {
			return nil, false
		}

		keys := rawValue.MapKeys()
		if len(keys) == 0 {
			return nil, false
		}

		indexes := make([]int, 0, len(keys))
		indexToByte := make(map[int]byte, len(keys))
		for _, key := range keys {
			keyValue := key.String()
			if !fsBridgeTypedArrayKeyPattern.MatchString(keyValue) {
				return nil, false
			}

			index, err := strconv.Atoi(keyValue)
			if err != nil {
				return nil, false
			}

			byteValue, ok := fsBridgeByteFromValue(rawValue.MapIndex(key))
			if !ok {
				return nil, false
			}

			indexes = append(indexes, index)
			indexToByte[index] = byteValue
		}

		sort.Ints(indexes)
		buffer := make([]byte, len(indexes))
		for idx, index := range indexes {
			buffer[idx] = indexToByte[index]
		}
		return buffer, true
	default:
		return nil, false
	}
}

func fsBridgeByteFromValue(value reflect.Value) (byte, bool) {
	for value.IsValid() && (value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer) {
		if value.IsNil() {
			return 0, false
		}
		value = value.Elem()
	}

	if !value.IsValid() {
		return 0, false
	}

	switch value.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return byte(value.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return byte(value.Uint()), true
	case reflect.Float32, reflect.Float64:
		return byte(value.Float()), true
	case reflect.String:
		number, err := strconv.Atoi(value.String())
		if err != nil {
			return 0, false
		}
		return byte(number), true
	default:
		return 0, false
	}
}

func fsBridgeReadFileWithTimeout(path string, timeout time.Duration) ([]byte, error) {
	type fsBridgeReadFileResult struct {
		Data []byte
		Err  error
	}

	resultChannel := make(chan fsBridgeReadFileResult, 1)
	go func() {
		data, err := os.ReadFile(path)
		resultChannel <- fsBridgeReadFileResult{Data: data, Err: err}
	}()

	select {
	case result := <-resultChannel:
		return result.Data, result.Err
	case <-time.After(timeout):
		return nil, fmt.Errorf("read timed out")
	}
}

func fsBridgeWriteZipEntry(writer *zip.Writer, name string, content []byte) error {
	entryWriter, err := writer.Create(name)
	if err != nil {
		return err
	}

	_, err = entryWriter.Write(content)
	return err
}

func fsBridgeIsMissingOrBusyError(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.EBUSY)
}

func fsBridgeUniqueLocales(locales ...string) []string {
	seen := make(map[string]struct{}, len(locales))
	result := make([]string, 0, len(locales))
	for _, locale := range locales {
		if locale == "" {
			continue
		}
		if _, exists := seen[locale]; exists {
			continue
		}
		seen[locale] = struct{}{}
		result = append(result, locale)
	}
	return result
}

func fsBridgeStringPointer(value string) *string {
	return &value
}

func fsBridgeStringValue(value *string, fallback string) string {
	if value == nil {
		return fallback
	}
	return *value
}

func fsBridgeRegisterMirrorProvider[Request any, Response any](
	provider any,
	handler func(request Request) (Response, error),
) {
	fsBridgeRegisterCustomProvider(provider, func(requestValue reflect.Value) (any, error) {
		return fsBridgeDecodeReflectValue[Request](requestValue)
	}, func(request any) (any, error) {
		typedRequest, _ := request.(Request)
		return handler(typedRequest)
	})
}

func fsBridgeRegisterCustomProvider(
	provider any,
	decode func(requestValue reflect.Value) (any, error),
	handler func(request any) (any, error),
) {
	providerValue := reflect.ValueOf(provider)
	providerMethod := providerValue.MethodByName("Provider")
	if !providerMethod.IsValid() {
		panic(fsBridgeTodo("wire provider registration on %T", provider))
	}

	providerMethodType := providerMethod.Type()
	if providerMethodType.NumIn() != 1 {
		panic(fsBridgeTodo("unexpected Provider signature on %T", provider))
	}

	handlerType := providerMethodType.In(0)
	if handlerType.Kind() != reflect.Func || handlerType.NumIn() != 1 || handlerType.NumOut() != 2 {
		panic(fsBridgeTodo("unexpected provider handler shape on %T", provider))
	}

	bridgedHandler := reflect.MakeFunc(handlerType, func(arguments []reflect.Value) []reflect.Value {
		var request any
		var err error

		if len(arguments) > 0 && decode != nil {
			request, err = decode(arguments[0])
		}

		var response any
		if err == nil {
			response, err = handler(request)
		}

		outputValue := reflect.Zero(handlerType.Out(0))
		if err == nil {
			outputValue, err = fsBridgeConvertToReflectValue(response, handlerType.Out(0))
		}

		errorValue := reflect.Zero(handlerType.Out(1))
		if err != nil {
			errorValue = reflect.ValueOf(err).Convert(handlerType.Out(1))
		}

		return []reflect.Value{outputValue, errorValue}
	})

	providerMethod.Call([]reflect.Value{bridgedHandler})
}

func fsBridgeDecodeReflectValue[T any](value reflect.Value) (T, error) {
	var result T

	for value.IsValid() && value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return result, nil
		}
		value = value.Elem()
	}

	if !value.IsValid() {
		return result, nil
	}

	content, err := json.Marshal(value.Interface())
	if err != nil {
		return result, err
	}

	if string(content) == "null" {
		return result, nil
	}

	if err := json.Unmarshal(content, &result); err != nil {
		return result, err
	}

	return result, nil
}

func fsBridgeDecodeCreateZipRequestReflect(value reflect.Value) (any, error) {
	for value.IsValid() && value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return fsBridgeCreateZipRequest{}, nil
		}
		value = value.Elem()
	}

	if !value.IsValid() || value.Kind() != reflect.Struct {
		return fsBridgeCreateZipRequest{}, fmt.Errorf("unexpected createZip request type: %s", value.Kind())
	}

	result := fsBridgeCreateZipRequest{
		Path:      fsBridgeExtractStringField(value, "Path"),
		RequestID: fsBridgeExtractStringPointerField(value, "RequestID"),
	}

	filesField := value.FieldByName("Files")
	if filesField.IsValid() && filesField.Kind() == reflect.Slice {
		result.Files = make([]fsBridgeCreateZipEntry, 0, filesField.Len())
		for index := 0; index < filesField.Len(); index++ {
			entryValue := filesField.Index(index)
			for entryValue.IsValid() && entryValue.Kind() == reflect.Pointer {
				if entryValue.IsNil() {
					break
				}
				entryValue = entryValue.Elem()
			}

			if !entryValue.IsValid() || entryValue.Kind() != reflect.Struct {
				continue
			}

			entry := fsBridgeCreateZipEntry{
				Name:       fsBridgeExtractStringField(entryValue, "Name"),
				SourcePath: fsBridgeExtractStringPointerField(entryValue, "SourcePath"),
			}

			contentField := entryValue.FieldByName("Content")
			if contentField.IsValid() && contentField.CanInterface() {
				entry.Content = contentField.Interface()
			}

			result.Files = append(result.Files, entry)
		}
	}

	return result, nil
}

func fsBridgeExtractStringField(value reflect.Value, fieldName string) string {
	field := value.FieldByName(fieldName)
	if !field.IsValid() || field.Kind() != reflect.String {
		return ""
	}
	return field.String()
}

func fsBridgeExtractStringPointerField(value reflect.Value, fieldName string) *string {
	field := value.FieldByName(fieldName)
	if !field.IsValid() || field.Type() != fsBridgeStringPointerType || field.IsNil() {
		return nil
	}

	result, ok := field.Interface().(*string)
	if !ok {
		return nil
	}
	return result
}

func fsBridgeConvertToReflectValue(source any, targetType reflect.Type) (reflect.Value, error) {
	if source == nil {
		return reflect.Zero(targetType), nil
	}

	sourceValue := reflect.ValueOf(source)
	if sourceValue.IsValid() && sourceValue.Type().AssignableTo(targetType) {
		return sourceValue, nil
	}

	if sourceValue.IsValid() && sourceValue.Type().ConvertibleTo(targetType) && targetType.Kind() != reflect.Struct && targetType.Kind() != reflect.Slice {
		return sourceValue.Convert(targetType), nil
	}

	content, err := json.Marshal(source)
	if err != nil {
		return reflect.Zero(targetType), err
	}

	targetPointer := reflect.New(targetType)
	if !targetPointer.CanInterface() {
		return reflect.Zero(targetType), fmt.Errorf("target type %s cannot be interfaced", targetType.String())
	}

	if err := json.Unmarshal(content, targetPointer.Interface()); err != nil {
		return reflect.Zero(targetType), err
	}

	return targetPointer.Elem(), nil
}

func fsBridgeEmitReflect(emitter any, payload any) error {
	emitterValue := reflect.ValueOf(emitter)
	emitMethod := emitterValue.MethodByName("Emit")
	if !emitMethod.IsValid() {
		return fsBridgeTodo("wire emitter emit on %T", emitter)
	}

	if emitMethod.Type().NumIn() != 1 || emitMethod.Type().NumOut() != 1 || emitMethod.Type().Out(0) != fsBridgeBridgeResponsePointerType {
		return fsBridgeTodo("unexpected emitter signature on %T", emitter)
	}

	converted, err := fsBridgeConvertToReflectValue(payload, emitMethod.Type().In(0))
	if err != nil {
		return err
	}

	results := emitMethod.Call([]reflect.Value{converted})
	if len(results) == 0 || results[0].IsNil() {
		return nil
	}

	calledErr, ok := results[0].Interface().(error)
	if !ok {
		return fmt.Errorf("unexpected emitter error type: %T", results[0].Interface())
	}

	return calledErr
}

func fsBridgeTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
