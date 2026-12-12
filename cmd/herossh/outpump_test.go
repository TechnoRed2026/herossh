package main

import (
	"bytes"
	"encoding/base64"
	"sync"
	"testing"
	"time"
)

type sink struct {
	mu   sync.Mutex
	got  []byte
	seqs []int
	n    int
}

func (s *sink) send(seq int, b64 string) {
	b, _ := base64.StdEncoding.DecodeString(b64)
	s.mu.Lock()
	s.got = append(s.got, b...)
	s.seqs = append(s.seqs, seq)
	s.n++
	s.mu.Unlock()
}
func (s *sink) count() int   { s.mu.Lock(); defer s.mu.Unlock(); return s.n }
func (s *sink) data() []byte { s.mu.Lock(); defer s.mu.Unlock(); return append([]byte(nil), s.got...) }
func (s *sink) last() int    { s.mu.Lock(); defer s.mu.Unlock(); return s.seqs[len(s.seqs)-1] }

func TestPumpHoldsUntilReadyThenSendsOneChunk(t *testing.T) {
	s := &sink{}
	o := newOutPump(s.send)
	o.Write([]byte("hello "))
	o.Write([]byte("world"))
	if s.count() != 0 {
		t.Fatal("sent before the page was ready")
	}
	o.setReady()
	if s.count() != 1 || string(s.data()) != "hello world" {
		t.Fatalf("got %d chunks %q", s.count(), s.data())
	}
}

func TestPumpOneInFlightAndBatches(t *testing.T) {
	s := &sink{}
	o := newOutPump(s.send)
	o.setReady()
	o.Write([]byte("a")) // goes out immediately: nothing in flight
	if s.count() != 1 {
		t.Fatal("idle write should go out at once")
	}
	o.Write([]byte("b"))
	o.Write([]byte("c"))
	if s.count() != 1 {
		t.Fatal("must wait for the ack while a chunk is in flight")
	}
	o.ack(s.last())
	if s.count() != 2 || string(s.data()) != "abc" {
		t.Fatalf("pending bytes should go out together: %d %q", s.count(), s.data())
	}
	o.ack(s.last())
	if !o.drain(50 * time.Millisecond) {
		t.Fatal("drain should be done")
	}
}

func TestPumpChunkSizeAndOrder(t *testing.T) {
	s := &sink{}
	o := newOutPump(s.send)
	o.maxChunk = 10
	o.setReady()
	data := bytes.Repeat([]byte("0123456789"), 5)
	o.Write(data)
	for i := 0; i < 20 && s.count() < 5; i++ {
		o.ack(s.last())
	}
	if !bytes.Equal(s.data(), data) || s.count() != 5 {
		t.Fatalf("chunks=%d data ok=%v", s.count(), bytes.Equal(s.data(), data))
	}
}

func TestPumpBackpressureBlocksWriter(t *testing.T) {
	s := &sink{}
	o := newOutPump(s.send)
	o.maxChunk, o.highWater = 4, 8
	o.setReady()
	o.Write([]byte("12345678")) // 4 in flight, 4 pending... fills towards the high-water mark
	o.Write([]byte("abcd"))
	done := make(chan struct{})
	go func() { o.Write([]byte("zzzz")); close(done) }()
	select {
	case <-done:
		t.Fatal("writer should block at the high-water mark")
	case <-time.After(50 * time.Millisecond):
	}
	for i := 0; i < 10; i++ {
		o.ack(s.last())
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("writer should resume as acks free room")
	}
}

func TestPumpStaleAckIgnored(t *testing.T) {
	s := &sink{}
	o := newOutPump(s.send)
	o.setReady()
	o.Write([]byte("a"))
	o.Write([]byte("b"))
	o.ack(999) // wrong sequence number
	if s.count() != 1 {
		t.Fatal("a stale ack must not release the next chunk")
	}
}

func TestPumpLostChunkDoesNotStall(t *testing.T) {
	s := &sink{}
	o := newOutPump(s.send)
	o.lostAfter = 30 * time.Millisecond
	o.setReady()
	o.Write([]byte("a"))
	o.Write([]byte("b")) // queued behind the first chunk, which is never acknowledged
	time.Sleep(150 * time.Millisecond)
	if string(s.data()) != "ab" {
		t.Fatalf("watchdog should release the queue, got %q", s.data())
	}
}
