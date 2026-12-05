//go:build cgo

package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
)

var (
	errArgument    = errors.New("参数错误")
	errUnsupported = errors.New("不支持的能力")
)

// callOptions 由各业务接口共用，不包含页码、格式等业务配置。
type callOptions struct {
	timeoutMS   uint64
	cancelToken uint64
}

type cancellation struct {
	ctx    context.Context //nolint:containedctx // 宿主令牌需持有上下文，供后续跨语言调用取得取消信号。
	cancel context.CancelFunc
}

// 只跨 ABI 传递单调递增的编号，不暴露 Go 指针。
var tokens = struct { //nolint:gochecknoglobals // 跨语言取消句柄注册表，访问由互斥锁保护。
	mu      sync.Mutex
	next    uint64
	entries map[uint64]cancellation
}{entries: make(map[uint64]cancellation)}

func newToken() uint64 {
	tokens.mu.Lock()
	defer tokens.mu.Unlock()
	if tokens.next == math.MaxUint64 {
		return 0
	}
	tokens.next++
	ctx, cancel := context.WithCancel(context.Background())
	tokens.entries[tokens.next] = cancellation{ctx: ctx, cancel: cancel}
	return tokens.next
}

func cancelToken(id uint64, release bool) {
	tokens.mu.Lock()
	entry, ok := tokens.entries[id]
	if release {
		delete(tokens.entries, id)
	}
	tokens.mu.Unlock()
	if ok {
		entry.cancel()
	}
}

func (o callOptions) context() (context.Context, context.CancelFunc, error) {
	ctx := context.Background()
	if o.cancelToken != 0 {
		tokens.mu.Lock()
		entry, ok := tokens.entries[o.cancelToken]
		tokens.mu.Unlock()
		if !ok {
			return nil, nil, fmt.Errorf("%w：无效的取消令牌", errArgument)
		}
		ctx = entry.ctx
	}
	if o.timeoutMS > uint64(math.MaxInt64/int64(time.Millisecond)) {
		return nil, nil, fmt.Errorf("%w：超时时间过大", errArgument)
	}
	if o.timeoutMS != 0 {
		ctx, cancel := context.WithTimeout(ctx, time.Duration(o.timeoutMS)*time.Millisecond)
		return ctx, cancel, nil
	}
	return ctx, func() {}, nil
}
