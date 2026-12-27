//go:build windows

package windows

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestClipboardWorkerRunsQueuedJobsBeforeClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var events []string
		w := startClipboardWorker(func() { events = append(events, "notify") })
		synctest.Wait()
		w.enqueue(func() { events = append(events, "a") })
		w.enqueue(func() { events = append(events, "b") })
		if !w.close() {
			t.Error("close() = false")
		}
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
		if w.close() {
			t.Error("close() = true")
		}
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

type brokenClipboard struct {
	keyboard.Clipboard
	release chan struct{}
}

func (c brokenClipboard) EncodeText(string) []keyboard.ClipboardItem {
	return []keyboard.ClipboardItem{{}}
}

func (c brokenClipboard) Sequence() uint32 { return 0 }

func (c brokenClipboard) Write([]keyboard.ClipboardItem, uint32) error {
	<-c.release
	return errors.New("write failed")
}

func TestFinishClipboardJobsLogsFailures(t *testing.T) {
	for _, stalled := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			release := make(chan struct{})
			w := startClipboardWorker(func() {})
			a := keys.Key{ScanCode: keys.A}
			cfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
				keys.NewChord(a): config.NewInlineActionBinding(config.NewClipboardAction("a")),
			}, nil, nil), nil)
			simulated := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput),
				keyboard.WithClipboard(brokenClipboard{release: release}), keyboard.WithClipboardQueue(w.enqueue))
			if _, err := simulated.Handle(keyboard.Event{Key: a}, time.Now()); err != nil {
				t.Fatal(err)
			}
			if err := simulated.ReleaseAll(); err != nil {
				t.Fatal(err)
			}
			want := "clipboard did not respond before exit"
			if !stalled {
				want = "write failed"
				close(release)
			}
			var log bytes.Buffer
			finishClipboardJobs(w, simulated, &log)
			if !strings.Contains(log.String(), want) {
				t.Errorf("log = %q, want %q", log.String(), want)
			}
			if stalled {
				close(release)
			}
			<-w.done
		})
	}
}
