//go:build windows

package windows

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestClipboardWorkerRunsQueuedJobsBeforeClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var events []string
		w := startClipboardWorker(func() { events = append(events, "notify") })
		synctest.Wait()
		w.enqueue(func() { events = append(events, "a") })
		w.enqueue(func() { events = append(events, "b") })
		w.close()
		if want := []string{"a", "notify", "b", "notify"}; !slices.Equal(events, want) {
			t.Errorf("events = %v, want %v", events, want)
		}
	})
}

func TestClipboardWorkerCloseGivesUpOnStalledJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		w := startClipboardWorker(func() {})
		w.enqueue(func() { <-release })
		start := time.Now()
		w.close()
		if elapsed := time.Since(start); elapsed != clipboardExitTimeout {
			t.Errorf("close took %v, want %v", elapsed, clipboardExitTimeout)
		}
		close(release)
		<-w.done
	})
}

func TestHookTimerPost(t *testing.T) {
	posts := 0
	stubProcedure(t, &procPostThreadMessageW, func(thread, msg, _, _ uintptr) uintptr {
		if thread != threadID || msg != wmTimerCallback {
			t.Errorf("unexpected message %#x to thread %d", msg, thread)
		}
		posts++
		return 1
	})
	timer := &hookTimer{threadID: threadID}
	timer.post()
	timer.stop()
	timer.post()
	if posts != 1 {
		t.Errorf("posts = %d, want 1", posts)
	}
}
