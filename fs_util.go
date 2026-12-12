package main

import (
	"sync"
	"sync/atomic"
)

func atomicAdd(p *int64, n int64) { atomic.AddInt64(p, n) }

// progressState is shared between the transfer goroutine and the UI.
type progressState struct {
	mu        sync.Mutex
	file      string
	total     int64 // bytes of current file
	done      int64 // atomic: bytes of current file
	sum       int64 // atomic: bytes of the whole transfer so far
	files     int
	plan      int64 // bytes of the whole transfer when known up front (0 = unknown)
	planFiles int
}

func (p *progressState) setFile(name string, total int64) {
	p.mu.Lock()
	p.file, p.total = name, total
	p.mu.Unlock()
	atomic.StoreInt64(&p.done, 0)
}

func (p *progressState) fileDone() {
	p.mu.Lock()
	p.files++
	p.mu.Unlock()
}

func (p *progressState) setPlan(bytes int64, files int) {
	p.mu.Lock()
	p.plan, p.planFiles = bytes, files
	p.mu.Unlock()
}

// progress is one consistent reading of a progressState.
type progress struct {
	file       string
	done, size int64 // current file
	sum, plan  int64 // whole transfer (plan 0 = unknown)
	files      int   // finished files
	planFiles  int
}

func (p *progressState) snap() progress {
	p.mu.Lock()
	defer p.mu.Unlock()
	return progress{p.file, atomic.LoadInt64(&p.done), p.total, atomic.LoadInt64(&p.sum), p.plan, p.files, p.planFiles}
}
