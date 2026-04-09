/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package fork

import (
	"errors"
	"fmt"
	"log"
	"os"
	"reflect"
	"strings"
)

// TODO(refactor-go): Replace the helper call sites below with direct imports of
// common/platform.getPlatformServices and process/utils.GetEnhancedEnv once the
// Go mirrors of those modules are importable without pulling in empty files.

type ForkTask[Data any] struct {
	*Pipe

	path       string
	data       Data
	fcp        any
	killFn     func()
	enableFork bool
}

type forkTaskMessage struct {
	Type   string `json:"type"`
	Data   any    `json:"data"`
	PipeID string `json:"pipeId,omitempty"`
}

func NewForkTask[Data any](path string, data Data, enableFork ...bool) *ForkTask[Data] {
	enabled := true
	if len(enableFork) > 0 {
		enabled = enableFork[0]
	}

	task := &ForkTask[Data]{
		Pipe:       NewPipe(true),
		path:       path,
		data:       data,
		enableFork: enabled,
	}
	task.killFn = func() {
		task.Kill()
	}

	forkTaskProcessOnExit(task.killFn)
	if task.enableFork {
		task.init()
	}

	return task
}

func (f *ForkTask[Data]) Kill() {
	if f == nil {
		return
	}

	if f.fcp != nil {
		forkTaskProcessKill(f.fcp)
	}

	forkTaskProcessOffExit(f.killFn)
}

func (f *ForkTask[Data]) init() {
	platform := forkTaskGetPlatformServices()
	workerCwd := forkTaskResolveWorkerCwd(platform)
	workerEnv := forkTaskGetEnhancedEnv()
	fcp := forkTaskWorkerFork(platform, f.path, []string{}, workerCwd, workerEnv)

	forkTaskProcessOn(fcp, "message", func(args ...any) {
		message, ok := normalizeForkTaskMessage(args...)
		if !ok {
			return
		}

		if message.Type == "complete" {
			forkTaskProcessKill(fcp)
			f.Emit("complete", message.Data, nil)
			return
		}

		if message.Type == "error" {
			forkTaskProcessKill(fcp)
			f.Emit("error", message.Data, nil)
			return
		}

		deferred := f.Deferred(message.PipeID)
		if message.PipeID != "" {
			deferred.Pipe(func(key string, result DeferredResult) {
				f.PostMessage(key, result, nil)
			}).Catch(func(data any) {
				log.Printf("Failed to pipe message: %v", data)
			})
		}

		f.Emit(message.Type, message.Data, deferred)
	})

	forkTaskProcessOn(fcp, "error", func(args ...any) {
		if len(args) == 0 {
			f.Emit("error", nil, nil)
			return
		}

		f.Emit("error", args[0], nil)
	})

	f.fcp = fcp
}

func (f *ForkTask[Data]) Start() *Deferred {
	if f == nil {
		promise := NewDeferred("")
		promise.Reject(errors.New("nil fork task"))
		return promise
	}

	if !f.enableFork {
		promise := NewDeferred("")
		promise.Resolve(nil)
		return promise
	}

	return f.postMessagePromise("start", f.data)
}

func (f *ForkTask[Data]) postMessagePromise(messageType string, data any) *Deferred {
	pipeID := uuid(8)
	promise := NewDeferred(pipeID)

	f.Once(callbackKey(pipeID), func(data any, _ *Deferred) {
		result := normalizeDeferredResult(data)
		if result.State == DeferredStateFulfilled {
			promise.Resolve(result.Data)
			return
		}

		promise.Reject(result.Data)
	})

	f.PostMessage(messageType, data, map[string]any{
		"pipeId": pipeID,
	})

	return promise
}

func (f *ForkTask[Data]) PostMessage(messageType string, data any, extParams map[string]any) {
	if f == nil || f.fcp == nil {
		panic(errors.New("fork task not enabled"))
	}

	message := map[string]any{
		"type": messageType,
		"data": data,
	}
	for key, value := range extParams {
		message[key] = value
	}

	forkTaskProcessPostMessage(f.fcp, message)
}

func normalizeForkTaskMessage(args ...any) (forkTaskMessage, bool) {
	if len(args) == 0 {
		return forkTaskMessage{}, false
	}

	switch typed := args[0].(type) {
	case forkTaskMessage:
		return typed, typed.Type != ""
	case *forkTaskMessage:
		if typed == nil {
			return forkTaskMessage{}, false
		}
		return *typed, typed.Type != ""
	case pipeMessage:
		return forkTaskMessage{
			Type:   typed.Type,
			Data:   typed.Data,
			PipeID: typed.PipeID,
		}, typed.Type != ""
	case *pipeMessage:
		if typed == nil {
			return forkTaskMessage{}, false
		}
		return forkTaskMessage{
			Type:   typed.Type,
			Data:   typed.Data,
			PipeID: typed.PipeID,
		}, typed.Type != ""
	case map[string]any:
		messageType, _ := typed["type"].(string)
		if messageType == "" {
			return forkTaskMessage{}, false
		}

		pipeID, _ := typed["pipeId"].(string)
		return forkTaskMessage{
			Type:   messageType,
			Data:   typed["data"],
			PipeID: pipeID,
		}, true
	default:
		value := reflect.ValueOf(args[0])
		if !value.IsValid() {
			return forkTaskMessage{}, false
		}
		if value.Kind() == reflect.Pointer {
			if value.IsNil() {
				return forkTaskMessage{}, false
			}
			value = value.Elem()
		}
		if value.Kind() != reflect.Struct {
			return forkTaskMessage{}, false
		}

		typeField := value.FieldByName("Type")
		if !typeField.IsValid() || typeField.Kind() != reflect.String || typeField.String() == "" {
			return forkTaskMessage{}, false
		}

		result := forkTaskMessage{
			Type: typeField.String(),
		}
		dataField := value.FieldByName("Data")
		if dataField.IsValid() && dataField.CanInterface() {
			result.Data = dataField.Interface()
		}
		pipeIDField := value.FieldByName("PipeID")
		if !pipeIDField.IsValid() {
			pipeIDField = value.FieldByName("PipeId")
		}
		if pipeIDField.IsValid() && pipeIDField.Kind() == reflect.String {
			result.PipeID = pipeIDField.String()
		}

		return result, true
	}
}

func forkTaskProcessOnExit(handler func()) {
	_ = handler

	// TODO(refactor-go): Wire this to the Go main-process runtime's exit hook so
	// ForkTask keeps the same cleanup semantics as:
	//   process.on('exit', this.killFn)
}

func forkTaskProcessOffExit(handler func()) {
	_ = handler

	// TODO(refactor-go): Wire this to the Go main-process runtime's exit-hook
	// removal API so ForkTask mirrors:
	//   process.off('exit', this.killFn)
}

func forkTaskGetPlatformServices() any {
	panic(forkTaskTodo(
		"wire common/platform.getPlatformServices() from golang/src/common/platform/index.go",
	))
}

func forkTaskGetEnhancedEnv() map[string]string {
	panic(forkTaskTodo(
		"wire process/utils.GetEnhancedEnv() from golang/src/process/utils/shellEnv.go",
	))
}

func forkTaskResolveWorkerCwd(platform any) string {
	cwd := forkTaskCurrentWorkingDir()
	if !forkTaskPlatformIsPackaged(platform) {
		return cwd
	}

	appPath := forkTaskPlatformGetAppPath(platform)
	if appPath != nil && *appPath != "" {
		cwd = *appPath
	}

	return strings.Replace(cwd, "app.asar", "app.asar.unpacked", 1)
}

func forkTaskWorkerFork(platform any, modulePath string, args []string, cwd string, env map[string]string) any {
	worker := forkTaskReflectMember(platform, "Worker")
	method := worker.MethodByName("Fork")
	if !method.IsValid() {
		panic(forkTaskTodo(
			"wire platform.Worker.Fork(modulePath, args, options) via golang/src/common/platform/IPlatformServices.go",
		))
	}

	optionsValue := forkTaskBuildForkOptions(method.Type().In(2), cwd, env)
	results := method.Call([]reflect.Value{
		reflect.ValueOf(modulePath),
		reflect.ValueOf(args),
		optionsValue,
	})
	if len(results) == 0 {
		return nil
	}

	return results[0].Interface()
}

func forkTaskProcessOn(process any, event string, handler func(args ...any)) {
	method := reflect.ValueOf(process).MethodByName("On")
	if !method.IsValid() {
		panic(forkTaskTodo(
			"wire worker process On(event, handler) via golang/src/common/platform/IPlatformServices.go",
		))
	}

	method.Call([]reflect.Value{
		reflect.ValueOf(event),
		reflect.ValueOf(handler),
	})
}

func forkTaskProcessPostMessage(process any, message any) {
	method := reflect.ValueOf(process).MethodByName("PostMessage")
	if !method.IsValid() {
		panic(forkTaskTodo(
			"wire worker process PostMessage(message) via golang/src/common/platform/IPlatformServices.go",
		))
	}

	method.Call([]reflect.Value{reflect.ValueOf(message)})
}

func forkTaskProcessKill(process any) {
	method := reflect.ValueOf(process).MethodByName("Kill")
	if !method.IsValid() {
		panic(forkTaskTodo(
			"wire worker process Kill() via golang/src/common/platform/IPlatformServices.go",
		))
	}

	method.Call(nil)
}

func forkTaskPlatformIsPackaged(platform any) bool {
	paths := forkTaskReflectMember(platform, "Paths")
	method := paths.MethodByName("IsPackaged")
	if !method.IsValid() {
		panic(forkTaskTodo(
			"wire platform.Paths.IsPackaged() via golang/src/common/platform/IPlatformServices.go",
		))
	}

	results := method.Call(nil)
	return len(results) > 0 && results[0].Bool()
}

func forkTaskPlatformGetAppPath(platform any) *string {
	paths := forkTaskReflectMember(platform, "Paths")
	method := paths.MethodByName("GetAppPath")
	if !method.IsValid() {
		panic(forkTaskTodo(
			"wire platform.Paths.GetAppPath() via golang/src/common/platform/IPlatformServices.go",
		))
	}

	results := method.Call(nil)
	if len(results) == 0 || !results[0].IsValid() {
		return nil
	}

	result := results[0]
	switch result.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func:
		if result.IsNil() {
			return nil
		}
	}

	if appPath, ok := result.Interface().(*string); ok {
		return appPath
	}

	if appPath, ok := result.Interface().(string); ok {
		return &appPath
	}

	return nil
}

func forkTaskBuildForkOptions(optionType reflect.Type, cwd string, env map[string]string) reflect.Value {
	cwdCopy := cwd

	switch optionType.Kind() {
	case reflect.Pointer:
		value := reflect.New(optionType.Elem())
		forkTaskPopulateForkOptions(value.Elem(), &cwdCopy, env)
		return value
	case reflect.Struct:
		value := reflect.New(optionType).Elem()
		forkTaskPopulateForkOptions(value, &cwdCopy, env)
		return value
	default:
		panic(forkTaskTodo(
			"unsupported Worker.Fork options type %s while wiring golang/src/common/platform/IPlatformServices.go",
			optionType.String(),
		))
	}
}

func forkTaskPopulateForkOptions(target reflect.Value, cwd *string, env map[string]string) {
	if !target.IsValid() {
		return
	}

	cwdField := target.FieldByName("Cwd")
	if cwdField.IsValid() && cwdField.CanSet() {
		switch cwdField.Kind() {
		case reflect.Pointer:
			if cwdField.Type().Elem().Kind() == reflect.String {
				cwdField.Set(reflect.ValueOf(cwd))
			}
		case reflect.String:
			if cwd != nil {
				cwdField.SetString(*cwd)
			}
		}
	}

	envField := target.FieldByName("Env")
	if envField.IsValid() && envField.CanSet() && reflect.TypeOf(env).AssignableTo(envField.Type()) {
		envField.Set(reflect.ValueOf(env))
	}
}

func forkTaskReflectMember(root any, name string) reflect.Value {
	value := reflect.ValueOf(root)
	if !value.IsValid() {
		panic(forkTaskTodo("received nil platform/runtime object while resolving member %q", name))
	}

	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			panic(forkTaskTodo("received nil platform/runtime pointer while resolving member %q", name))
		}
		value = value.Elem()
	}

	field := value.FieldByName(name)
	if field.IsValid() {
		if field.Kind() == reflect.Interface && !field.IsNil() {
			return field.Elem()
		}
		return field
	}

	method := reflect.ValueOf(root).MethodByName(name)
	if method.IsValid() {
		results := method.Call(nil)
		if len(results) > 0 {
			return results[0]
		}
	}

	panic(forkTaskTodo("missing required member %q on platform/runtime object", name))
}

func forkTaskCurrentWorkingDir() string {
	cwd, err := os.Getwd()
	if err != nil || cwd == "" {
		return "."
	}

	return cwd
}

func forkTaskTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
