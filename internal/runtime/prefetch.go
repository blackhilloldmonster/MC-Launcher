package runtime

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// ErrPrefetchUnavailable means there is no managed runtime yet and no
// user-configured OSS source to fetch it from. Background prefetch treats it
// as a no-op; foreground launch still falls back to system Java.
var ErrPrefetchUnavailable = errors.New("prefetch unavailable: no managed runtime and no OSS source")

type prefetchCall struct {
	done chan struct{}
	res  *Resolved
	err  error
}

// Prefetcher deduplicates concurrent runtime downloads for the same component.
// The first caller performs the install; other callers wait for its result.
type Prefetcher struct {
	mu       sync.Mutex
	inflight map[string]*prefetchCall
}

// NewPrefetcher creates an empty prefetch coordinator.
func NewPrefetcher() *Prefetcher {
	return &Prefetcher{inflight: map[string]*prefetchCall{}}
}

// Prefetch ensures one runtime package is present locally. It never invokes
// system Java as a background download; when no OSS source is configured it
// returns ErrPrefetchUnavailable.
func (p *Prefetcher) Prefetch(ctx context.Context, opts ResolveOptions) (*Resolved, error) {
	platform := opts.Platform
	if platform == "" {
		platform = "macos-x86_64"
	}
	if opts.Component == "" {
		return nil, fmt.Errorf("runtime component is empty")
	}
	if opts.RuntimesRoot != "" {
		local := LocalJavaPath(opts.RuntimesRoot, opts.Component, platform, "jre.bundle/Contents/Home/bin/java")
		if IsExecutable(local) {
			return &Resolved{Path: local, Source: "managed", Component: opts.Component, Major: opts.Major}, nil
		}
	}
	if opts.OSSBaseURL == "" {
		return nil, ErrPrefetchUnavailable
	}

	key := fmt.Sprintf("%s|%s|%d", opts.Component, platform, opts.Major)
	p.mu.Lock()
	if call, ok := p.inflight[key]; ok {
		p.mu.Unlock()
		select {
		case <-call.done:
			return call.res, call.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	call := &prefetchCall{done: make(chan struct{})}
	p.inflight[key] = call
	p.mu.Unlock()

	res, err := Resolve(ctx, opts)
	call.res, call.err = res, err
	close(call.done)
	p.mu.Lock()
	delete(p.inflight, key)
	p.mu.Unlock()
	return res, err
}
