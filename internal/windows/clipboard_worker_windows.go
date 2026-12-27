//go:build windows

package windows

import (
	"runtime"
	"sync"
	"time"
)

// clipboardExitTimeout bounds the wait for a clipboard owner that does not respond.
const clipboardExitTimeout = 2 * time.Second

// clipboardWorker runs clipboard jobs in order, off the hook thread. Clipboard calls can wait for
// other applications, and waiting on the hook thread would stall or re-enter the keyboard hook.
type clipboardWorker struct {
	mu     sync.Mutex
	wake   *sync.Cond
	jobs   []func()
	closed bool
	done   chan struct{}
}

// startClipboardWorker starts a worker that calls notify after each job.
func startClipboardWorker(notify func()) *clipboardWorker {
	w := &clipboardWorker{done: make(chan struct{})}
	w.wake = sync.NewCond(&w.mu)
	go func() {
		defer close(w.done)
		// An open clipboard belongs to the thread that opened it.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		for job := w.next(); job != nil; job = w.next() {
			job()
			notify()
		}
	}()
	return w
}

func (w *clipboardWorker) next() func() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for len(w.jobs) == 0 {
		if w.closed {
			return nil
		}
		w.wake.Wait()
	}
	job := w.jobs[0]
	w.jobs = w.jobs[1:]
	return job
}

func (w *clipboardWorker) enqueue(job func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.jobs = append(w.jobs, job)
	w.wake.Signal()
}

// close waits for the queued jobs, up to clipboardExitTimeout.
func (w *clipboardWorker) close() {
	w.mu.Lock()
	w.closed = true
	w.wake.Signal()
	w.mu.Unlock()
	select {
	case <-w.done:
	case <-time.After(clipboardExitTimeout):
	}
}
