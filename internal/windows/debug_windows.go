//go:build windows

package windows

import (
	"io"
	"slices"
	"sync"
	"time"
)

const (
	debugBufferLines  = 256
	debugFlushTimeout = 500 * time.Millisecond
)

// debugWriter queues debug lines so that a stalled destination cannot block key handling.
// Lines are dropped while the queue is full.
type debugWriter struct {
	mu     sync.Mutex
	closed bool
	lines  chan []byte
	done   chan struct{}
}

func newDebugWriter(destination io.Writer) *debugWriter {
	w := &debugWriter{lines: make(chan []byte, debugBufferLines), done: make(chan struct{})}
	go func() {
		defer close(w.done)
		for line := range w.lines {
			_, _ = destination.Write(line)
		}
	}()
	return w
}

func (w *debugWriter) Write(line []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return len(line), nil
	}
	select {
	case w.lines <- slices.Clone(line):
	default:
	}
	return len(line), nil
}

// close flushes queued lines, giving up on a stalled destination after debugFlushTimeout.
// Later writes, such as from a clipboard job that outlives the hook, are dropped.
func (w *debugWriter) close() {
	w.mu.Lock()
	w.closed = true
	close(w.lines)
	w.mu.Unlock()
	select {
	case <-w.done:
	case <-time.After(debugFlushTimeout):
	}
}
