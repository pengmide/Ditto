/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package fork

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

func uuid(length int) string {
	if length <= 0 {
		length = 4
	}

	bytes := make([]byte, (length+1)/2)
	if _, err := rand.Read(bytes); err == nil {
		return hex.EncodeToString(bytes)[:length]
	}

	ts := strconv.FormatInt(time.Now().UnixMilli(), 16)
	if len(ts) >= length {
		return ts[len(ts)-length:]
	}

	return strings.Repeat("0", length-len(ts)) + ts
}

func callbackKey(key string) string {
	return key + ".callback"
}

type DeferredState string

const (
	DeferredStateFulfilled DeferredState = "fulfilled"
	DeferredStateRejected  DeferredState = "rejected"
)

type DeferredResult struct {
	Data  any           `json:"data"`
	State DeferredState `json:"state"`
}

type Deferred struct {
	key    string
	done   chan struct{}
	once   sync.Once
	result DeferredResult
	mu     sync.RWMutex
}

func NewDeferred(key string) *Deferred {
	return &Deferred{
		key:  key,
		done: make(chan struct{}),
	}
}

func (d *Deferred) Resolve(data any) {
	d.complete(DeferredResult{
		Data:  data,
		State: DeferredStateFulfilled,
	})
}

func (d *Deferred) Reject(data any) {
	d.complete(DeferredResult{
		Data:  data,
		State: DeferredStateRejected,
	})
}

func (d *Deferred) Promise() <-chan DeferredResult {
	ch := make(chan DeferredResult, 1)

	go func() {
		ch <- d.Await()
		close(ch)
	}()

	return ch
}

func (d *Deferred) Await() DeferredResult {
	if d == nil {
		return DeferredResult{
			Data:  errors.New("nil deferred"),
			State: DeferredStateRejected,
		}
	}

	<-d.done

	d.mu.RLock()
	defer d.mu.RUnlock()

	return d.result
}

func (d *Deferred) AwaitValue() (any, error) {
	result := d.Await()
	if result.State == DeferredStateFulfilled {
		return result.Data, nil
	}

	if err, ok := result.Data.(error); ok {
		return nil, err
	}

	if result.Data == nil {
		return nil, errors.New("deferred rejected")
	}

	return nil, fmt.Errorf("%v", result.Data)
}

func (d *Deferred) Then(onfulfilled func(data any), onrejected ...func(data any)) *Deferred {
	if d == nil {
		return nil
	}

	go func() {
		result := d.Await()
		switch result.State {
		case DeferredStateFulfilled:
			if onfulfilled != nil {
				onfulfilled(result.Data)
			}
		case DeferredStateRejected:
			if len(onrejected) > 0 && onrejected[0] != nil {
				onrejected[0](result.Data)
			}
		}
	}()

	return d
}

func (d *Deferred) Catch(onrejected func(data any)) *Deferred {
	if d == nil {
		return nil
	}

	go func() {
		result := d.Await()
		if result.State == DeferredStateRejected && onrejected != nil {
			onrejected(result.Data)
		}
	}()

	return d
}

func (d *Deferred) Finally(onfinally func()) *Deferred {
	if d == nil {
		return nil
	}

	go func() {
		_ = d.Await()
		if onfinally != nil {
			onfinally()
		}
	}()

	return d
}

func (d *Deferred) With(value any) {
	if d == nil {
		return
	}

	switch typed := value.(type) {
	case nil:
		d.Resolve(nil)
	case error:
		if typed != nil {
			d.Reject(typed)
		} else {
			d.Resolve(nil)
		}
	case *Deferred:
		go d.adoptDeferred(typed)
	case interface{ Await() DeferredResult }:
		go func() {
			result := typed.Await()
			if result.State == DeferredStateFulfilled {
				d.Resolve(result.Data)
				return
			}
			d.Reject(result.Data)
		}()
	case func() (any, error):
		go func() {
			data, err := typed()
			if err != nil {
				d.Reject(err)
				return
			}
			d.Resolve(data)
		}()
	case func() error:
		go func() {
			if err := typed(); err != nil {
				d.Reject(err)
				return
			}
			d.Resolve(nil)
		}()
	case func() any:
		go func() {
			d.Resolve(typed())
		}()
	case <-chan DeferredResult:
		go func() {
			result, ok := <-typed
			if !ok {
				d.Reject(errors.New("deferred source closed"))
				return
			}

			if result.State == DeferredStateFulfilled {
				d.Resolve(result.Data)
				return
			}

			d.Reject(result.Data)
		}()
	default:
		d.Resolve(typed)
	}
}

func (d *Deferred) Pipe(handler func(key string, data DeferredResult)) *Deferred {
	piped := NewDeferred("")

	go func() {
		if d == nil {
			piped.Reject(errors.New("nil deferred"))
			return
		}

		if handler == nil {
			piped.Reject(errors.New("nil pipe handler"))
			return
		}

		defer func() {
			if recovered := recover(); recovered != nil {
				piped.Reject(fmt.Errorf("panic in deferred pipe: %v", recovered))
				return
			}

			piped.Resolve(nil)
		}()

		handler(callbackKey(d.key), d.Await())
	}()

	return piped
}

func (d *Deferred) complete(result DeferredResult) {
	if d == nil {
		return
	}

	d.once.Do(func() {
		d.mu.Lock()
		d.result = result
		d.mu.Unlock()
		close(d.done)
	})
}

func (d *Deferred) adoptDeferred(source *Deferred) {
	if source == nil {
		d.Reject(errors.New("nil deferred source"))
		return
	}

	result := source.Await()
	if result.State == DeferredStateFulfilled {
		d.Resolve(result.Data)
		return
	}

	d.Reject(result.Data)
}

type HandlerFunc func(data any, deferred *Deferred)

type pipeListener struct {
	id      uint64
	handler HandlerFunc
	once    bool
}

type pipeMessage struct {
	Type   string `json:"type"`
	Data   any    `json:"data"`
	PipeID string `json:"pipeId,omitempty"`
}

type Pipe struct {
	mu             sync.RWMutex
	listener       map[string][]pipeListener
	isClose        bool
	nextListenerID atomic.Uint64
}

func NewPipe(master bool) *Pipe {
	pipe := &Pipe{
		listener: make(map[string][]pipeListener),
	}

	if !master {
		pipe.initParentProcessTransport()
	}

	return pipe
}

func (p *Pipe) Emit(name string, data any, deferred *Deferred) {
	if p == nil {
		return
	}

	p.mu.RLock()
	listeners := append([]pipeListener(nil), p.listener[name]...)
	p.mu.RUnlock()

	for _, listener := range listeners {
		if listener.once {
			p.offByID(name, listener.id)
		}

		if listener.handler != nil {
			listener.handler(data, deferred)
		}
	}
}

func (p *Pipe) On(name string, handler HandlerFunc) func() {
	if p == nil || handler == nil {
		return func() {}
	}

	entry := pipeListener{
		id:      p.nextListenerID.Add(1),
		handler: handler,
	}

	p.mu.Lock()
	if p.listener == nil {
		p.listener = make(map[string][]pipeListener)
	}
	p.listener[name] = append(p.listener[name], entry)
	p.mu.Unlock()

	return func() {
		p.offByID(name, entry.id)
	}
}

func (p *Pipe) Once(name string, handler HandlerFunc) {
	if p == nil || handler == nil {
		return
	}

	entry := pipeListener{
		id:      p.nextListenerID.Add(1),
		handler: handler,
		once:    true,
	}

	p.mu.Lock()
	if p.listener == nil {
		p.listener = make(map[string][]pipeListener)
	}
	p.listener[name] = append(p.listener[name], entry)
	p.mu.Unlock()
}

func (p *Pipe) Deferred(key ...string) *Deferred {
	if len(key) == 0 {
		return NewDeferred("")
	}

	return NewDeferred(key[0])
}

func (p *Pipe) CallbackKey(key string) string {
	return callbackKey(key)
}

func (p *Pipe) Off(name string, handler HandlerFunc) {
	if p == nil {
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.listener == nil {
		p.listener = make(map[string][]pipeListener)
	}

	if handler == nil || len(p.listener[name]) == 0 {
		p.listener[name] = []pipeListener{}
		return
	}

	targetID := handlerIdentity(handler)
	filtered := make([]pipeListener, 0, len(p.listener[name]))

	for _, entry := range p.listener[name] {
		if handlerIdentity(entry.handler) == targetID {
			continue
		}
		filtered = append(filtered, entry)
	}

	p.listener[name] = filtered
}

func (p *Pipe) Call(name string, data any, extParams map[string]any) {
	if p == nil {
		return
	}

	p.mu.RLock()
	closed := p.isClose
	p.mu.RUnlock()

	if closed {
		log.Printf("---主进程已关闭 %s 执行失败！!", name)
		return
	}

	msg := map[string]any{
		"type": name,
		"data": data,
	}
	for key, value := range extParams {
		msg[key] = value
	}

	if !p.postToParentProcess(msg) {
		log.Printf("---非子线程，无法使用主线程事件机制")
	}
}

func (p *Pipe) CallPromise(name string, data any) *Deferred {
	pipeID := uuid(8)
	promise := NewDeferred(pipeID)

	p.Call(name, data, map[string]any{
		"pipeId": pipeID,
	})

	p.Once(callbackKey(pipeID), func(data any, _ *Deferred) {
		result := normalizeDeferredResult(data)
		if result.State == DeferredStateFulfilled {
			promise.Resolve(result.Data)
			return
		}
		promise.Reject(result.Data)
	})

	return promise
}

func (p *Pipe) Log(args ...any) {
	p.Call("log", args, nil)
}

func (p *Pipe) Clear() {
	if p == nil {
		return
	}

	p.mu.Lock()
	p.listener = make(map[string][]pipeListener)
	p.mu.Unlock()
}

func (p *Pipe) handleMessage(msgData any) {
	message, ok := normalizePipeMessage(msgData)
	if !ok || message.Type == "" {
		return
	}

	deferred := p.Deferred(message.PipeID)
	if message.PipeID != "" {
		deferred.Pipe(func(key string, result DeferredResult) {
			p.Call(key, result, nil)
		}).Catch(func(data any) {
			log.Printf("Failed to pipe deferred call: %v", data)
		})
	}

	p.Emit(message.Type, message.Data, deferred)
}

func (p *Pipe) offByID(name string, id uint64) {
	if p == nil {
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if len(p.listener[name]) == 0 {
		p.listener[name] = []pipeListener{}
		return
	}

	filtered := make([]pipeListener, 0, len(p.listener[name]))
	for _, entry := range p.listener[name] {
		if entry.id == id {
			continue
		}
		filtered = append(filtered, entry)
	}

	p.listener[name] = filtered
}

func handlerIdentity(handler HandlerFunc) uintptr {
	if handler == nil {
		return 0
	}

	return reflect.ValueOf(handler).Pointer()
}

func normalizePipeMessage(msgData any) (pipeMessage, bool) {
	switch typed := msgData.(type) {
	case pipeMessage:
		return typed, typed.Type != ""
	case *pipeMessage:
		if typed == nil {
			return pipeMessage{}, false
		}
		return *typed, typed.Type != ""
	case map[string]any:
		messageType, _ := typed["type"].(string)
		if messageType == "" {
			return pipeMessage{}, false
		}

		pipeID, _ := typed["pipeId"].(string)
		return pipeMessage{
			Type:   messageType,
			Data:   typed["data"],
			PipeID: pipeID,
		}, true
	default:
		return pipeMessage{}, false
	}
}

func normalizeDeferredResult(data any) DeferredResult {
	switch typed := data.(type) {
	case DeferredResult:
		return typed
	case *DeferredResult:
		if typed == nil {
			return DeferredResult{State: DeferredStateRejected}
		}
		return *typed
	case map[string]any:
		state := DeferredStateRejected
		if rawState, ok := typed["state"].(string); ok {
			state = DeferredState(rawState)
		} else if rawType, ok := typed["type"].(string); ok {
			state = DeferredState(rawType)
		}

		return DeferredResult{
			Data:  typed["data"],
			State: state,
		}
	default:
		return DeferredResult{
			Data:  data,
			State: DeferredStateRejected,
		}
	}
}

func (p *Pipe) initParentProcessTransport() {
	_ = p

	// TODO(refactor-go): Wire this to the Go worker runtime's incoming parent
	// process message source. It must mirror:
	//   process.parentPort.on('message', event => handleMessage(event.data))
	//   process.on('message', message => handleMessage(message))
	// and route payloads into (*Pipe).handleMessage(...).
}

func (p *Pipe) postToParentProcess(msg map[string]any) bool {
	_ = p
	_ = msg

	// TODO(refactor-go): Wire this to the Go worker runtime's outgoing parent
	// process transport. It must mirror:
	//   process.parentPort.postMessage(msg)
	//   process.send(msg)
	// Return true once either transport succeeds.
	return false
}

// DefaultPipe mirrors the TS default export `new Pipe()`.
var DefaultPipe = NewPipe(false)
