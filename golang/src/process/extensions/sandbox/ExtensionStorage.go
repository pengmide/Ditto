/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package sandbox

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	extensions "ditto-golang/src/process/extensions"
	processutils "ditto-golang/src/process/utils"
)

const extensionStorageDirName = "extension-storage"

// ExtensionStorage mirrors src/process/extensions/sandbox/ExtensionStorage.ts.
//
// Each extension gets an isolated JSON file under:
//
//	<getDataPath()>/extension-storage/<extensionName>.json
type ExtensionStorage struct {
	storageDir string

	mu    sync.RWMutex
	cache map[string]map[string]any
}

var (
	extensionStorageInstanceMu sync.Mutex
	extensionStorageInstance   *ExtensionStorage
)

// NewExtensionStorage mirrors `new ExtensionStorage(storageDir?)`.
func NewExtensionStorage(storageDir *string) *ExtensionStorage {
	resolvedStorageDir := filepath.Join(processutils.GetDataPath(), extensionStorageDirName)
	if storageDir != nil {
		resolvedStorageDir = *storageDir
	}

	return &ExtensionStorage{
		storageDir: resolvedStorageDir,
		cache:      make(map[string]map[string]any),
	}
}

// Get mirrors async get(extensionName, key).
func (storage *ExtensionStorage) Get(extensionName string, key string) (any, error) {
	data, err := storage.loadData(extensionName)
	if err != nil {
		return nil, err
	}

	if value, exists := data[key]; exists {
		return value, nil
	}

	return nil, nil
}

// Set mirrors async set(extensionName, key, value).
func (storage *ExtensionStorage) Set(extensionName string, key string, value any) error {
	data, err := storage.loadData(extensionName)
	if err != nil {
		return err
	}

	updated := extensionStorageCloneData(data)
	updated[key] = value
	return storage.saveData(extensionName, updated)
}

// Delete mirrors async delete(extensionName, key).
func (storage *ExtensionStorage) Delete(extensionName string, key string) error {
	data, err := storage.loadData(extensionName)
	if err != nil {
		return err
	}

	rest := extensionStorageCloneData(data)
	delete(rest, key)
	return storage.saveData(extensionName, rest)
}

// CreateAPIHandlers mirrors createApiHandlers(extensionName).
func (storage *ExtensionStorage) CreateAPIHandlers(
	extensionName string,
) map[string]extensions.SandboxApiHandler {
	return map[string]extensions.SandboxApiHandler{
		"storage.get": func(args ...any) (any, error) {
			return storage.Get(extensionName, extensionStorageStringArg(args, 0))
		},
		"storage.set": func(args ...any) (any, error) {
			value := any(nil)
			if len(args) > 1 {
				value = args[1]
			}

			if err := storage.Set(extensionName, extensionStorageStringArg(args, 0), value); err != nil {
				return nil, err
			}

			return nil, nil
		},
		"storage.delete": func(args ...any) (any, error) {
			if err := storage.Delete(extensionName, extensionStorageStringArg(args, 0)); err != nil {
				return nil, err
			}

			return nil, nil
		},
	}
}

// GetExtensionStorage mirrors the lazy singleton getter from the TS source.
func GetExtensionStorage() *ExtensionStorage {
	extensionStorageInstanceMu.Lock()
	defer extensionStorageInstanceMu.Unlock()

	if extensionStorageInstance == nil {
		extensionStorageInstance = NewExtensionStorage(nil)
	}

	return extensionStorageInstance
}

func (storage *ExtensionStorage) getFilePath(extensionName string) (string, error) {
	filePath := filepath.Join(storage.storageDir, extensionName+".json")
	if !extensionStorageIsPathWithinDirectory(filePath, storage.storageDir) {
		return "", fmt.Errorf("[ExtensionStorage] Invalid extension name: %q", extensionName)
	}

	return filePath, nil
}

func (storage *ExtensionStorage) loadData(extensionName string) (map[string]any, error) {
	storage.mu.RLock()
	cached := storage.cache[extensionName]
	storage.mu.RUnlock()
	if cached != nil {
		return extensionStorageCloneData(cached), nil
	}

	filePath, err := storage.getFilePath(extensionName)
	if err != nil {
		return nil, err
	}

	raw, err := os.ReadFile(filePath)
	if err != nil {
		empty := map[string]any{}
		storage.mu.Lock()
		storage.cache[extensionName] = empty
		storage.mu.Unlock()
		return extensionStorageCloneData(empty), nil
	}

	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		empty := map[string]any{}
		storage.mu.Lock()
		storage.cache[extensionName] = empty
		storage.mu.Unlock()
		return extensionStorageCloneData(empty), nil
	}
	if data == nil {
		data = map[string]any{}
	}

	storage.mu.Lock()
	storage.cache[extensionName] = extensionStorageCloneData(data)
	storage.mu.Unlock()

	return extensionStorageCloneData(data), nil
}

func (storage *ExtensionStorage) saveData(extensionName string, data map[string]any) error {
	if err := os.MkdirAll(storage.storageDir, 0o755); err != nil {
		return err
	}

	filePath, err := storage.getFilePath(extensionName)
	if err != nil {
		return err
	}

	content, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}

	if err := os.WriteFile(filePath, content, 0o644); err != nil {
		return err
	}

	storage.mu.Lock()
	storage.cache[extensionName] = extensionStorageCloneData(data)
	storage.mu.Unlock()
	return nil
}

func extensionStorageCloneData(data map[string]any) map[string]any {
	if data == nil {
		return map[string]any{}
	}

	cloned := make(map[string]any, len(data))
	for key, value := range data {
		cloned[key] = value
	}

	return cloned
}

func extensionStorageStringArg(args []any, index int) string {
	if index < 0 || index >= len(args) {
		return "undefined"
	}

	value := args[index]
	if value == nil {
		return "undefined"
	}

	if text, ok := value.(string); ok {
		return text
	}

	return fmt.Sprint(value)
}

func extensionStorageIsPathWithinDirectory(targetPath string, baseDir string) bool {
	normalizedTarget, targetErr := filepath.Abs(targetPath)
	normalizedBase, baseErr := filepath.Abs(baseDir)
	if targetErr != nil || baseErr != nil {
		return false
	}

	normalizedTarget = filepath.Clean(normalizedTarget)
	normalizedBase = filepath.Clean(normalizedBase)
	if normalizedTarget == normalizedBase {
		return true
	}

	baseDirWithSep := normalizedBase
	if !strings.HasSuffix(baseDirWithSep, string(filepath.Separator)) {
		baseDirWithSep += string(filepath.Separator)
	}

	return strings.HasPrefix(normalizedTarget, baseDirWithSep)
}
