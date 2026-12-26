//go:build windows

package windows

import (
	"io"
	"slices"
	"time"
)

const (
	debugBufferLines  = 256
	debugFlushTimeout = 500 * time.Millisecond
)

// debugWriter queues debug lines so that a stalled destination cannot block key handling.
// Lines are dropped while the queue is full.
type debugWriter struct {
	lines chan []byte
	done  chan struct{}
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
	select {
	case w.lines <- slices.Clone(line):
	default:
	}
	return len(line), nil
}

// close flushes queued lines, giving up on a stalled destination after debugFlushTimeout.
// Write must not be called after close.
func (w *debugWriter) close() {
	close(w.lines)
	select {
	case <-w.done:
	case <-time.After(debugFlushTimeout):
	}
}
