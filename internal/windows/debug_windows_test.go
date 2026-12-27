//go:build windows

package windows

import (
	"bytes"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// stalledWriter blocks every write until release is closed.
type stalledWriter struct {
	release chan struct{}
	log     bytes.Buffer
}

func (w *stalledWriter) Write(p []byte) (int, error) {
	<-w.release
	return w.log.Write(p)
}

func TestDebugWriterFlushesOnClose(t *testing.T) {
	var log bytes.Buffer
	w := newDebugWriter(&log)
	debugf(w, "first")
	debugf(w, "second")
	w.close()
	debugf(w, "after close")
	if got, want := log.String(), "dvorakz: debug: first\ndvorakz: debug: second\n"; got != want {
		t.Errorf("log = %q, want %q", got, want)
	}
}

func TestDebugWriterDoesNotBlockOnStalledDestination(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		destination := &stalledWriter{release: make(chan struct{})}
		w := newDebugWriter(destination)
		debugf(w, "in flight")
		synctest.Wait()
		for range debugBufferLines + 10 {
			debugf(w, "queued")
		}

		start := time.Now()
		w.close()
		if elapsed := time.Since(start); elapsed != debugFlushTimeout {
			t.Errorf("close took %v, want %v", elapsed, debugFlushTimeout)
		}

		close(destination.release)
		<-w.done
		if got, want := strings.Count(destination.log.String(), "\n"), debugBufferLines+1; got != want {
			t.Errorf("wrote %d lines, want %d", got, want)
		}
	})
}
