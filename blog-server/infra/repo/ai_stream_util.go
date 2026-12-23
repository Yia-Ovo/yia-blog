package repo

import (
	"blog-server/common/consts"
	domainrepo "blog-server/domain/repo"
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

func newAIModelHTTPClient(firstByteTimeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if firstByteTimeout <= 0 {
		firstByteTimeout = consts.AIModelFirstByteTimeout
	}
	transport.ResponseHeaderTimeout = firstByteTimeout
	return &http.Client{
		Timeout:   consts.AIModelHTTPTimeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// streamIdleWatchdog 监控上游流式连接的首字节超时与帧间空闲超时：
// 只要持续收到上游帧（含思考块/心跳）就重置空闲定时器，既不误杀正常长回答，又能在上游假死时快速判超时。
type streamIdleWatchdog struct {
	mu          sync.Mutex
	idleTimeout time.Duration
	timer       *time.Timer
	cancel      context.CancelFunc
	stopped     bool
	timedOut    atomic.Bool
}

func newStreamIdleWatchdog(parent context.Context, firstByteTimeout, idleTimeout time.Duration) (*streamIdleWatchdog, context.Context) {
	if firstByteTimeout <= 0 {
		firstByteTimeout = consts.AIModelFirstByteTimeout
	}
	if idleTimeout <= 0 {
		idleTimeout = consts.AIModelStreamIdleTimeout
	}
	ctx, cancel := context.WithCancel(parent)
	w := &streamIdleWatchdog{
		idleTimeout: idleTimeout,
		cancel:      cancel,
	}
	w.timer = time.AfterFunc(firstByteTimeout, func() {
		w.mu.Lock()
		if w.stopped {
			w.mu.Unlock()
			return
		}
		w.timedOut.Store(true)
		w.mu.Unlock()
		cancel()
	})
	return w, ctx
}

func (w *streamIdleWatchdog) touch() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped || w.timer == nil {
		return
	}
	w.timer.Reset(w.idleTimeout)
}

func (w *streamIdleWatchdog) stop() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if !w.stopped {
		w.stopped = true
		if w.timer != nil {
			w.timer.Stop()
		}
	}
	cancel := w.cancel
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (w *streamIdleWatchdog) classifyTransportError(parent context.Context, err error) *domainrepo.AIModelError {
	if w != nil && w.timedOut.Load() {
		return aiModelFailure(domainrepo.AIModelErrorTimeout)
	}
	var existing *domainrepo.AIModelError
	if errors.As(err, &existing) && existing != nil {
		return existing
	}
	return aiModelTransportFailure(parent, err)
}

func (w *streamIdleWatchdog) classifyReadError(parent context.Context, err error) *domainrepo.AIModelError {
	if w != nil && w.timedOut.Load() {
		return aiModelFailure(domainrepo.AIModelErrorTimeout)
	}
	var existing *domainrepo.AIModelError
	if errors.As(err, &existing) && existing != nil {
		return existing
	}
	return aiModelReadFailure(parent, err)
}
