//go:build windows

package windows

import (
	"io"
	"runtime"
	"sync"
	"time"

	"github.com/zakuro9715/DvorakZ/keyboard"
)

// clipboardExitTimeout bounds the wait for a clipboard owner that does not respond. It covers
// a queued job and all tries of the final restore, which take about 500ms each.
const clipboardExitTimeout = 3 * time.Second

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

// close waits for the queued jobs, up to clipboardExitTimeout, and reports whether they finished.
func (w *clipboardWorker) close() bool {
	w.mu.Lock()
	w.closed = true
	w.wake.Signal()
	w.mu.Unlock()
	select {
	case <-w.done:
		return true
	case <-time.After(clipboardExitTimeout):
		return false
	}
}

// finishClipboardJobs closes w after simulated.ReleaseAll and logs errors of the final jobs.
func finishClipboardJobs(w *clipboardWorker, simulated *keyboard.SimulatedKeyboard, output io.Writer) {
	if !w.close() {
		debugf(output, "clipboard did not respond before exit")
	}
	if err := simulated.Tick(time.Now()); err != nil {
		debugf(output, "clipboard on exit: %v", err)
	}
}
