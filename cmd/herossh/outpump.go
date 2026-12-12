package main

import (
	"encoding/base64"
	"sync"
	"time"
)

// outPump feeds terminal output to the window with flow control.
//
// The old code pushed every 4 ms whatever had piled up, with no limit and no feedback: `cat` on a big
// file or a noisy build queued megabytes of scripts inside WebView2 and the window froze for seconds
// (and Ctrl+C seemed to do nothing, because the screen was still catching up).
//
// Now one chunk is in flight at a time. The window acknowledges a chunk once xterm.js has parsed it;
// everything that arrived meanwhile goes out as the next chunk. An idle terminal sends at once (no
// timer, so typing echoes without delay); a busy one batches by itself. When the backlog reaches
// highWater, Write blocks, which stops reading from the ssh connection and lets TCP slow the
// remote program down - like a real terminal.
type outPump struct {
	mu       sync.Mutex
	cond     *sync.Cond
	pend     []byte
	ready    bool // the page has loaded and can take hsWrite calls
	inflight bool
	seq      int
	send     func(seq int, b64 string) // hands one chunk to the window; must not block

	maxChunk  int
	highWater int
	lostAfter time.Duration // a chunk never acknowledged for this long is treated as lost
}

func newOutPump(send func(seq int, b64 string)) *outPump {
	o := &outPump{send: send, maxChunk: 96 << 10, highWater: 1 << 20, lostAfter: 3 * time.Second}
	o.cond = sync.NewCond(&o.mu)
	return o
}

// next takes the next chunk if one can go out now. o.mu held.
func (o *outPump) next() (seq int, payload string, ok bool) {
	if !o.ready || o.inflight || len(o.pend) == 0 {
		return 0, "", false
	}
	n := min(len(o.pend), o.maxChunk)
	payload = base64.StdEncoding.EncodeToString(o.pend[:n])
	o.pend = o.pend[n:]
	if len(o.pend) == 0 {
		o.pend = nil // let a big backlog's memory go
	}
	o.inflight = true
	o.seq++
	seq = o.seq
	time.AfterFunc(o.lostAfter, func() { o.lost(seq) })
	o.cond.Broadcast() // room again for a blocked writer
	return seq, payload, true
}

// Write implements io.Writer (the ssh output goroutine calls it).
func (o *outPump) Write(p []byte) (int, error) {
	o.mu.Lock()
	for len(o.pend) >= o.highWater {
		o.cond.Wait()
	}
	o.pend = append(o.pend, p...)
	seq, payload, ok := o.next()
	o.mu.Unlock()
	if ok {
		o.send(seq, payload)
	}
	return len(p), nil
}

// setReady: the page can take output now; whatever was written before goes out.
func (o *outPump) setReady() {
	o.mu.Lock()
	o.ready = true
	seq, payload, ok := o.next()
	o.mu.Unlock()
	if ok {
		o.send(seq, payload)
	}
}

// ack: the window has processed chunk seq.
func (o *outPump) ack(seq int) {
	o.mu.Lock()
	if !o.inflight || seq != o.seq {
		o.mu.Unlock()
		return // late or duplicate
	}
	o.inflight = false
	s, payload, ok := o.next()
	o.cond.Broadcast()
	o.mu.Unlock()
	if ok {
		o.send(s, payload)
	}
}

// lost: chunk seq was never acknowledged; carry on rather than stalling the session for good.
func (o *outPump) lost(seq int) { o.ack(seq) }

// drain waits until everything written so far has been handed over and acknowledged.
func (o *outPump) drain(timeout time.Duration) bool {
	end := time.Now().Add(timeout)
	for time.Now().Before(end) {
		o.mu.Lock()
		idle := len(o.pend) == 0 && !o.inflight
		o.mu.Unlock()
		if idle {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}
