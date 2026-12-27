package keyboard_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestBasicRemapRepeatUnpressedAndUnknownEvents(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[global.remaps]
a = "b"
c = "c"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	a, b, c, d := key(keys.A), key(keys.B), key(keys.C), key(keys.D)

	steps := []struct {
		event keyboard.Event
		want  keyboard.Disposition
	}{
		{releaseEvent(a), keyboard.PassThrough},
		{pressEvent(a), keyboard.Consume},
		{pressEvent(a), keyboard.Consume}, // Repeat while held.
		{releaseEvent(a), keyboard.Consume},
		{pressEvent(c), keyboard.PassThrough}, // Identity remap passes through.
		{pressEvent(c), keyboard.PassThrough},
		{releaseEvent(c), keyboard.PassThrough},
		{pressEvent(d), keyboard.PassThrough}, // Unmapped key passes through.
		{pressEvent(d), keyboard.PassThrough},
		{releaseEvent(d), keyboard.PassThrough},
		{keyboard.Event{Key: keys.Key{}, Kind: keyboard.Press}, keyboard.PassThrough},
		{keyboard.Event{Key: keys.Key{}, Kind: keyboard.Release}, keyboard.PassThrough},
		{keyboard.Event{Key: a, Kind: keyboard.EventKind(99)}, keyboard.PassThrough},
	}

	for _, step := range steps {
		got, err := k.Handle(step.event, time.Time{})
		if got != step.want || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want (%t, nil)", step.event, got, err, step.want)
		}
	}

	want := []keyboard.Event{
		{Key: b, Kind: keyboard.Press},
		{Key: b, Kind: keyboard.Press},
		{Key: b, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
	if err := k.ReleaseAll(); err != nil || len(out.events) != len(want) {
		t.Errorf("ReleaseAll() = %v, events = %v, want no extra releases", err, out.events)
	}
}

type mockClipboard struct {
	text     string
	items    []keyboard.ClipboardItem
	readErr  error
	writeErr error
	onWrite  func() // Called while a write waits for the clipboard.
	sequence uint32
}

func newMockClipboard(text string) *mockClipboard {
	c := new(mockClipboard)
	c.set(text)
	return c
}

func (c *mockClipboard) set(text string) {
	c.sequence++
	c.text = text
	c.items = []keyboard.ClipboardItem{{Data: []byte(text)}}
}

func (c *mockClipboard) Read() ([]keyboard.ClipboardItem, error) {
	return c.items, c.readErr
}

func (c *mockClipboard) Write(items []keyboard.ClipboardItem, sequence uint32) error {
	if c.onWrite != nil {
		c.onWrite()
	}
	if c.writeErr != nil {
		return c.writeErr
	}
	if sequence != 0 && c.sequence != sequence {
		return keyboard.ErrClipboardChanged
	}
	if len(items) == 0 {
		c.sequence++
		c.text, c.items = "", nil
		return nil
	}
	c.set(string(items[0].Data))
	return nil
}

func (c *mockClipboard) EncodeText(text string) []keyboard.ClipboardItem {
	return []keyboard.ClipboardItem{{Data: []byte(text)}}
}

func (c *mockClipboard) Sequence() uint32 { return c.sequence }

func clipboardTestConfig() config.Config {
	a, b, c, d, e, f, g, h, i, j := key(keys.A), key(keys.B), key(keys.C), key(keys.D), key(keys.E), key(keys.F), key(keys.G), key(keys.H), key(keys.I), key(keys.J)
	return config.NewConfig("", config.NewLayer(
		nil,
		nil,
		config.Remaps{
			keys.NewChord(a): config.NewInlineActionBinding(config.NewClipboardAction("hello")),
			keys.NewChord(b): config.NewInlineActionBinding(config.NewClipboardAction("")),
			keys.NewChord(c): config.NewInlineActionBinding(config.NewClipboardClearAction()),
			keys.NewChord(d): config.NewInlineActionBinding(config.NewClipboardSaveAction()),
			keys.NewChord(e): config.NewInlineActionBinding(config.NewClipboardRestoreAction()),
			keys.NewChord(f): config.NewInlineActionBinding(config.NewClipboardSwapAction()),
			keys.NewChord(g): config.NewInlineActionBinding(config.NewClipboardSwapAction("s1", "s2")),
			keys.NewChord(h): config.NewInlineActionBinding(config.NewClipboardSaveAction("s1")),
			// Invalid clipboard IDs compile to passthrough.
			keys.NewChord(i):           config.NewInlineActionBinding(config.NewClipboardSaveAction("")),
			keys.NewChord(j):           config.NewInlineActionBinding(config.NewClipboardSwapAction("a", "b", "c")),
			keys.NewChord(key(keys.K)): config.NewInlineActionBinding(config.NewClipboardSwapAction("s1", "s1")),
			keys.NewChord(key(keys.L)): config.NewInlineActionBinding(config.NewClipboardRestoreAction("s1")),
		},
		nil,
		nil,
	), nil)
}

func TestClipboardNilAndInvalidIDs(t *testing.T) {
	t.Parallel()

	a, c, d, e, f, g, i, j := key(keys.A), key(keys.C), key(keys.D), key(keys.E), key(keys.F), key(keys.G), key(keys.I), key(keys.J)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(clipboardTestConfig(), out, nil)
	for _, kEvent := range []keys.Key{a, c, d, e, f, g} {
		if disp, err := k.Handle(pressEvent(kEvent), time.Time{}); disp != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v)", kEvent, disp, err)
		}
		_, _ = k.Handle(releaseEvent(kEvent), time.Time{})
	}
	for _, kEvent := range []keys.Key{i, j} {
		if disp, err := k.Handle(pressEvent(kEvent), time.Time{}); disp != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(invalid %v) = (%t, %v), want PassThrough", kEvent, disp, err)
		}
		_, _ = k.Handle(releaseEvent(kEvent), time.Time{})
	}
}

func TestClipboardErrorsAndSwapRollback(t *testing.T) {
	t.Parallel()

	a, b, d, e, f, g, h := key(keys.A), key(keys.B), key(keys.D), key(keys.E), key(keys.F), key(keys.G), key(keys.H)
	clip := newMockClipboard("orig")
	k := keyboard.NewSimulatedKeyboard(clipboardTestConfig(), new(recordingOutput), keyboard.WithClipboard(clip))
	tap := func(kEvent keys.Key) error {
		disp, err := k.Handle(pressEvent(kEvent), time.Time{})
		if disp != keyboard.Consume {
			t.Errorf("Handle(%v) passed the trigger key through", kEvent)
		}
		_, _ = k.Handle(releaseEvent(kEvent), time.Time{})
		return err
	}

	// Unsaved restore and swap two slots when map is nil are no-ops.
	if err := tap(e); err != nil {
		t.Fatalf("Handle(e) err = %v", err)
	}
	if err := tap(g); err != nil {
		t.Fatalf("Handle(g) err = %v", err)
	}

	// Save and swap fail when ReadText fails.
	clip.readErr = errors.New("read failed")
	if err := tap(d); !errors.Is(err, clip.readErr) {
		t.Fatal("expected read error on save")
	}
	if err := tap(f); err == nil {
		t.Fatal("expected read error on swap")
	}
	clip.readErr = nil

	// Swap s1<->s2 with only one slot populated, then back.
	for _, kEvent := range []keys.Key{h, g, g} {
		if err := tap(kEvent); err != nil {
			t.Fatalf("tap(%v) err = %v", kEvent, err)
		}
	}

	// Swapping a slot with itself preserves both the clipboard and the saved content.
	for _, kEvent := range []keys.Key{a, key(keys.K)} {
		if err := tap(kEvent); err != nil {
			t.Fatalf("tap(%v) err = %v", kEvent, err)
		}
	}
	if clip.text != "hello" {
		t.Fatalf("after same-slot swap: clipboard = %q, want hello", clip.text)
	}
	if err := tap(key(keys.L)); err != nil || clip.text != "orig" {
		t.Fatalf("after restoring same-slot swap: clipboard = %q, err = %v", clip.text, err)
	}

	// Swap fails on clearing without mutating saved slot.
	clip.writeErr = errors.New("clear failed")
	if err := tap(f); err == nil {
		t.Fatal("expected clear error on swap with empty slot")
	}
	clip.writeErr = nil

	// Save default slot, fail restore on Write, write/swap/clear, then ReleaseAll.
	if err := tap(d); err != nil {
		t.Fatalf("save err = %v", err)
	}
	clip.writeErr = errors.New("write failed")
	if err := tap(e); err == nil {
		t.Fatal("expected write error on restore")
	}
	clip.writeErr = nil
	if err := tap(a); err != nil {
		t.Fatalf("Handle(a) err = %v", err)
	}
	if err := tap(f); err != nil {
		t.Fatalf("Handle(f) err = %v", err)
	}
	if err := tap(b); err != nil {
		t.Fatalf("Handle(b) err = %v", err)
	}
	if err := k.ReleaseAll(); err != nil {
		t.Fatalf("ReleaseAll() = %v", err)
	}
}

const pasteDelay = 100 * time.Millisecond

func newPasteKeyboard(clip keyboard.Clipboard, out keyboard.Output, opts ...keyboard.Option) *keyboard.SimulatedKeyboard {
	paste := func(text string) config.Binding {
		return config.NewInlineActionBinding(config.NewMultiAction(
			config.NewClipboardSaveAction(),
			config.NewClipboardAction(text),
			config.NewSendKeysAction(keys.NewChord(key(keys.V))),
			config.NewDelayAction(pasteDelay),
			config.NewClipboardRestoreAction(),
		))
	}
	cfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(key(keys.P)):                paste("temp"),
		keys.NewChord(key(keys.P), keys.ModShift): paste("shifted"),
		keys.NewChord(key(keys.W)):                config.NewInlineActionBinding(config.NewClipboardAction("written")),
		keys.NewChord(key(keys.S)):                config.NewInlineActionBinding(config.NewClipboardSwapAction()),
		keys.NewChord(key(keys.C)):                config.NewInlineActionBinding(config.NewClipboardSaveAction()),
		keys.NewChord(key(keys.R)):                config.NewInlineActionBinding(config.NewClipboardRestoreAction()),
	}, nil, nil), nil)
	return keyboard.NewSimulatedKeyboard(cfg, out, append(opts, keyboard.WithClipboard(clip))...)
}

func tapKey(t *testing.T, k *keyboard.SimulatedKeyboard, code uint16, now time.Time) {
	t.Helper()
	for _, event := range []keyboard.Event{pressEvent(key(code)), releaseEvent(key(code))} {
		if _, err := k.Handle(event, now); err != nil {
			t.Fatalf("Handle(%v) = %v", event, err)
		}
	}
}

// jobQueue runs clipboard jobs only on request, as a slow clipboard would.
type jobQueue struct {
	jobs []func()
}

func (q *jobQueue) enqueue(job func()) { q.jobs = append(q.jobs, job) }

func (q *jobQueue) run(k *keyboard.SimulatedKeyboard, now time.Time) error {
	var result error
	for len(q.jobs) > 0 {
		job := q.jobs[0]
		q.jobs = q.jobs[1:]
		job()
		result = errors.Join(result, k.Tick(now))
	}
	return result
}

// failingClipboard loses the content on the first write, like a failed SetClipboardData.
type failingClipboard struct {
	mockClipboard
	failures int
	onBusy   func() // If set, failures keep the content and call it.
}

func (c *failingClipboard) Write(items []keyboard.ClipboardItem, sequence uint32) error {
	if c.failures > 0 {
		c.failures--
		if c.onBusy != nil {
			c.onBusy()
			return errors.New("clipboard is busy")
		}
		c.sequence++
		c.text, c.items = "", nil
		return fmt.Errorf("write failed: %w", keyboard.ErrClipboardCleared)
	}
	return c.mockClipboard.Write(items, sequence)
}

func TestClipboardFailuresKeepContent(t *testing.T) {
	t.Parallel()

	clip := &failingClipboard{mockClipboard: *newMockClipboard("alpha")}
	out := new(recordingOutput)
	k := newPasteKeyboard(clip, out)
	tapKey(t, k, keys.C, time.Time{})
	clip.set("cur")
	clip.failures = 1
	if disp, err := k.Handle(pressEvent(key(keys.S)), time.Time{}); disp != keyboard.Consume || err == nil {
		t.Fatalf("Handle(swap) = (%t, %v), want consumed error", disp, err)
	}
	if clip.text != "cur" {
		t.Fatalf("content after failed swap = %+v", clip.text)
	}

	clip.failures = 1
	if disp, err := k.Handle(pressEvent(key(keys.P)), time.Time{}); disp != keyboard.Consume || err == nil {
		t.Fatalf("Handle(paste) = (%t, %v), want consumed error", disp, err)
	}
	if err := k.Tick(time.Time{}); err != nil || clip.text != "cur" || len(out.events) != 0 {
		t.Fatalf("after failed paste: content = %q, events = %v", clip.text, out.events)
	}
}

func TestClipboardQueue(t *testing.T) {
	t.Parallel()

	v := key(keys.V)
	clip := newMockClipboard("orig")
	out := new(recordingOutput)
	queue := new(jobQueue)
	k := newPasteKeyboard(clip, out, keyboard.WithClipboardQueue(queue.enqueue))
	now := time.Time{}

	// The paste waits for the clipboard, without a deadline.
	tapKey(t, k, keys.P, now)
	if _, ok := k.NextDeadline(); ok || len(out.events) != 0 || len(queue.jobs) != 1 {
		t.Fatalf("deadline = %t, events = %v, jobs = %d", ok, out.events, len(queue.jobs))
	}
	if err := queue.run(k, now); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(out.events, []keyboard.Event{pressEvent(v), releaseEvent(v)}) || clip.text != "temp" {
		t.Fatalf("events = %v, content = %q", out.events, clip.text)
	}
	now = now.Add(pasteDelay)
	if err := errors.Join(k.Tick(now), queue.run(k, now)); err != nil || clip.text != "orig" {
		t.Fatalf("restored content = %q, err = %v", clip.text, err)
	}

	// An error while waiting stops the macro.
	out.events = nil
	clip.readErr = errors.New("read failed")
	tapKey(t, k, keys.P, now)
	if err := queue.run(k, now); !errors.Is(err, clip.readErr) || len(out.events) != 0 || clip.text != "orig" {
		t.Fatalf("err = %v, events = %v, content = %q", err, out.events, clip.text)
	}
	clip.readErr = nil

	// ReleaseAll restores content from a macro that is still waiting.
	tapKey(t, k, keys.P, now)
	queue.jobs[0]()
	queue.jobs = nil
	if err := k.Tick(now); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(k.ReleaseAll(), queue.run(k, now)); err != nil || clip.text != "orig" || len(out.events) != 0 {
		t.Fatalf("after ReleaseAll: content = %q, events = %v, err = %v", clip.text, out.events, err)
	}
}

func TestClipboardQueueContinuesWhenTypingWhileWaiting(t *testing.T) {
	t.Parallel()

	shift, v := key(keys.LeftShift), key(keys.V)
	clip := newMockClipboard("orig")
	out := new(recordingOutput)
	queue := new(jobQueue)
	k := newPasteKeyboard(clip, out, keyboard.WithClipboardQueue(queue.enqueue))
	if _, err := k.Handle(pressEvent(shift), time.Time{}); err != nil {
		t.Fatal(err)
	}
	tapKey(t, k, keys.P, time.Time{})
	tapKey(t, k, keys.A, time.Time{})
	if err := errors.Join(queue.run(k, time.Time{}), k.Tick(time.Time{}.Add(pasteDelay)), queue.run(k, time.Time{}.Add(pasteDelay))); err != nil {
		t.Fatal(err)
	}
	want := []keyboard.Event{releaseEvent(shift), pressEvent(v), releaseEvent(v), pressEvent(shift)}
	if clip.text != "orig" || !slices.Equal(out.events, want) {
		t.Fatalf("content = %q, events = %v, want %v", clip.text, out.events, want)
	}
}

// restoreTest runs the paste macro of newPasteKeyboard with a failing clipboard.
type restoreTest struct {
	clip  *failingClipboard
	queue *jobQueue
	k     *keyboard.SimulatedKeyboard
	now   time.Time
}

// clipboardAtKeys records the clipboard text at each key press.
type clipboardAtKeys struct {
	clip  *mockClipboard
	texts []string
}

func (o *clipboardAtKeys) Send(event keyboard.Event) error {
	if event.Kind == keyboard.Press {
		o.texts = append(o.texts, o.clip.text)
	}
	return nil
}

func newOverlapKeyboard(clip *mockClipboard, out keyboard.Output, queue *jobQueue) *keyboard.SimulatedKeyboard {
	paste := func(text string) config.Binding {
		return config.NewInlineActionBinding(config.NewMultiAction(
			config.NewClipboardAction(text),
			config.NewClipboardSaveAction(text),
			config.NewSendKeysAction(keys.NewChord(key(keys.V))),
		))
	}
	cfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(key(keys.A)): paste("a"),
		keys.NewChord(key(keys.B)): paste("b"),
	}, nil, nil), nil)
	return keyboard.NewSimulatedKeyboard(cfg, out, keyboard.WithClipboard(clip), keyboard.WithClipboardQueue(queue.enqueue))
}

func TestClipboardQueueSendsKeysBeforeNextWrite(t *testing.T) {
	t.Parallel()

	clip := newMockClipboard("orig")
	out := &clipboardAtKeys{clip: clip}
	queue := new(jobQueue)
	k := newOverlapKeyboard(clip, out, queue)
	tapKey(t, k, keys.A, time.Time{})
	tapKey(t, k, keys.B, time.Time{})
	for len(queue.jobs) > 0 {
		// The worker finishes everything it has before the completions are handled.
		jobs := queue.jobs
		queue.jobs = nil
		for _, job := range jobs {
			job()
		}
		if err := k.Tick(time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"a", "b"}; !slices.Equal(out.texts, want) {
		t.Fatalf("clipboard at key presses = %q, want %q", out.texts, want)
	}
}

func TestClipboardQueueDropsWaitingJobsOnRelease(t *testing.T) {
	t.Parallel()

	clip := newMockClipboard("orig")
	out := &clipboardAtKeys{clip: clip}
	queue := new(jobQueue)
	k := newOverlapKeyboard(clip, out, queue)
	tapKey(t, k, keys.A, time.Time{})
	tapKey(t, k, keys.B, time.Time{})
	if err := k.ReleaseAll(); err != nil {
		t.Fatal(err)
	}
	if len(queue.jobs) != 2 {
		t.Fatalf("queued jobs = %d, want the active job and the final restore", len(queue.jobs))
	}
	if err := queue.run(k, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if clip.text != "a" || len(out.texts) != 0 {
		t.Fatalf("content = %q, key presses = %q", clip.text, out.texts)
	}
	tapKey(t, k, keys.B, time.Time{})
	if err := queue.run(k, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"b"}; !slices.Equal(out.texts, want) {
		t.Fatalf("clipboard at key presses = %q, want %q", out.texts, want)
	}
}

func TestClipboardQueueReleaseDuringRestoreRetry(t *testing.T) {
	t.Parallel()

	clip := newMockClipboard("orig")
	queue := new(jobQueue)
	k := newPasteKeyboard(clip, new(recordingOutput), keyboard.WithClipboardQueue(queue.enqueue))
	tapKey(t, k, keys.P, time.Time{})
	if err := queue.run(k, time.Time{}); err != nil {
		t.Fatal(err)
	}
	now := time.Time{}.Add(pasteDelay)
	clip.writeErr = errors.New("busy")
	if err := errors.Join(k.Tick(now), queue.run(k, now)); !errors.Is(err, clip.writeErr) {
		t.Fatalf("restore error = %v, want %v", err, clip.writeErr)
	}
	clip.writeErr = nil
	now = now.Add(time.Second)
	if err := k.Tick(now); err != nil || len(queue.jobs) != 1 {
		t.Fatalf("err = %v, jobs = %d, want a queued retry", err, len(queue.jobs))
	}
	if err := errors.Join(k.ReleaseAll(), queue.run(k, now)); err != nil {
		t.Fatal(err)
	}
	if clip.text != "orig" {
		t.Fatalf("content = %q, want the restored content", clip.text)
	}
}

func forEachClipboardMode(t *testing.T, run func(t *testing.T, r *restoreTest)) {
	t.Helper()
	for _, queued := range []bool{false, true} {
		t.Run(fmt.Sprintf("queued=%t", queued), func(t *testing.T) {
			r := &restoreTest{clip: &failingClipboard{mockClipboard: *newMockClipboard("orig")}, queue: new(jobQueue)}
			var opts []keyboard.Option
			if queued {
				opts = append(opts, keyboard.WithClipboardQueue(r.queue.enqueue))
			}
			r.k = newPasteKeyboard(r.clip, new(recordingOutput), opts...)
			tapKey(t, r.k, keys.P, r.now)
			if err := r.advance(0); err != nil || r.clip.text != "temp" {
				t.Fatalf("err = %v, content = %q", err, r.clip.text)
			}
			run(t, r)
		})
	}
}

func (r *restoreTest) advance(d time.Duration) error {
	r.now = r.now.Add(d)
	return errors.Join(r.k.Tick(r.now), r.queue.run(r.k, r.now))
}

func (r *restoreTest) exit() error {
	return errors.Join(r.k.ReleaseAll(), r.queue.run(r.k, r.now))
}

// failRestore makes the restore and its immediate retry fail.
func (r *restoreTest) failRestore(t *testing.T) {
	t.Helper()
	r.clip.failures = 2
	if err := r.advance(pasteDelay); err == nil || r.clip.failures != 0 {
		t.Fatalf("err = %v, failures left = %d", err, r.clip.failures)
	}
}

func (r *restoreTest) check(t *testing.T, err error, want string) {
	t.Helper()
	if err != nil || r.clip.text != want {
		t.Fatalf("err = %v, content = %q, want %q", err, r.clip.text, want)
	}
}

func TestClipboardRestoreRetriesUntilSuccess(t *testing.T) {
	t.Parallel()
	forEachClipboardMode(t, func(t *testing.T, r *restoreTest) {
		t.Helper()
		r.failRestore(t)
		r.clip.failures = 1
		if err := r.advance(time.Second); err == nil {
			t.Fatal("expected retry error")
		}
		r.check(t, r.advance(time.Second), "orig")
		if deadline, ok := r.k.NextDeadline(); ok {
			t.Fatalf("unexpected deadline %v", deadline)
		}
	})
}

func TestClipboardRestoresOnExitAfterFailure(t *testing.T) {
	t.Parallel()
	forEachClipboardMode(t, func(t *testing.T, r *restoreTest) {
		t.Helper()
		r.failRestore(t)
		r.clip.failures = 3
		r.check(t, r.exit(), "orig")
	})
}

func TestClipboardReportsFailedRestoreOnExit(t *testing.T) {
	t.Parallel()
	forEachClipboardMode(t, func(t *testing.T, r *restoreTest) {
		t.Helper()
		r.clip.failures = 4
		if err := r.exit(); err == nil {
			t.Fatal("expected restore error")
		}
	})
}

func TestClipboardRetryKeepsNewContent(t *testing.T) {
	t.Parallel()
	forEachClipboardMode(t, func(t *testing.T, r *restoreTest) {
		t.Helper()
		r.failRestore(t)
		r.clip.set("copied")
		r.check(t, r.advance(time.Second), "copied")
	})
	forEachClipboardMode(t, func(t *testing.T, r *restoreTest) {
		t.Helper()
		r.failRestore(t)
		r.clip.set("copied")
		r.check(t, r.exit(), "copied")
	})
}

func TestClipboardRetryKeepsContentCopiedWhileWaiting(t *testing.T) {
	t.Parallel()
	for name, retry := range map[string]func(*restoreTest) error{
		"tick": func(r *restoreTest) error { return r.advance(time.Second) },
		"exit": (*restoreTest).exit,
	} {
		t.Run(name, func(t *testing.T) {
			forEachClipboardMode(t, func(t *testing.T, r *restoreTest) {
				t.Helper()
				r.failRestore(t)
				r.clip.onWrite = func() {
					r.clip.set("copied")
					r.clip.onWrite = nil
				}
				r.check(t, retry(r), "copied")
				r.check(t, r.advance(time.Minute), "copied")
			})
		})
	}
}

func TestClipboardFailuresDuringPendingRestore(t *testing.T) {
	t.Parallel()

	slot := key(keys.D)
	paste := func(steps ...config.Action) config.Binding {
		return config.NewInlineActionBinding(config.NewMultiAction(append(steps, config.NewSendKeysAction(keys.NewChord(key(keys.V))))...))
	}
	cfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(key(keys.P)): config.NewInlineActionBinding(config.NewMultiAction(
			config.NewClipboardSaveAction(),
			config.NewClipboardAction("temp"),
			config.NewDelayAction(pasteDelay),
			config.NewClipboardRestoreAction(),
		)),
		keys.NewChord(slot):        paste(config.NewClipboardSwapAction("slot")),
		keys.NewChord(key(keys.C)): config.NewInlineActionBinding(config.NewClipboardSaveAction("slot")),
	}, nil, nil), nil)
	clip := &failingClipboard{mockClipboard: *newMockClipboard("slot")}
	k := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput), keyboard.WithClipboard(clip))
	tapKey(t, k, keys.C, time.Time{})
	clip.set("orig")
	tapKey(t, k, keys.P, time.Time{})

	// A failed swap changes neither the slot nor the pending restore.
	clip.failures = 1
	if _, err := k.Handle(pressEvent(slot), time.Time{}); err == nil {
		t.Fatal("expected swap error")
	}
	if err := k.Tick(time.Time{}.Add(pasteDelay)); err != nil || clip.text != "orig" {
		t.Fatalf("err = %v, content = %q", err, clip.text)
	}
}

func TestClipboardFailedRestoreWithOtherActions(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		run  func(t *testing.T, r *restoreTest)
		want string
	}{
		"another macro finishes before the retry": {func(t *testing.T, r *restoreTest) {
			t.Helper()
			tapKey(t, r.k, keys.P, r.now)
			if err := errors.Join(r.advance(0), r.advance(pasteDelay)); err != nil || r.clip.text != "temp" {
				t.Fatalf("err = %v, content = %q", err, r.clip.text)
			}
		}, "orig"},
		"write after a copy": {func(t *testing.T, r *restoreTest) {
			t.Helper()
			r.clip.set("copied")
			tapKey(t, r.k, keys.W, r.now)
		}, "written"},
		"save after a copy": {func(t *testing.T, r *restoreTest) {
			t.Helper()
			r.clip.set("copied")
			tapKey(t, r.k, keys.C, r.now)
			if err := r.advance(0); err != nil {
				t.Fatal(err)
			}
			r.clip.set("other")
			tapKey(t, r.k, keys.R, r.now)
		}, "copied"},
		"swap after a copy": {func(t *testing.T, r *restoreTest) {
			t.Helper()
			r.clip.set("copied")
			tapKey(t, r.k, keys.S, r.now)
			tapKey(t, r.k, keys.S, r.now)
		}, "copied"},
	} {
		t.Run(name, func(t *testing.T) {
			forEachClipboardMode(t, func(t *testing.T, r *restoreTest) {
				t.Helper()
				r.failRestore(t)
				test.run(t, r)
				r.check(t, errors.Join(r.advance(0), r.advance(time.Second)), test.want)
			})
		})
	}
}

func TestClipboardKeepsContentCopiedDuringFailedWrite(t *testing.T) {
	t.Parallel()
	forEachClipboardMode(t, func(t *testing.T, r *restoreTest) {
		t.Helper()
		r.clip.failures = 1
		r.clip.onBusy = func() { r.clip.set("copied") }
		if err := r.exit(); err == nil || r.clip.text != "copied" {
			t.Fatalf("exit: err = %v, content = %q", err, r.clip.text)
		}
	})

	clip := &failingClipboard{mockClipboard: *newMockClipboard("old"), failures: 1}
	clip.onBusy = func() { clip.set("copied") }
	k := newPasteKeyboard(clip, new(recordingOutput))
	tapKey(t, k, keys.C, time.Time{})
	if _, err := k.Handle(pressEvent(key(keys.S)), time.Time{}); err == nil || clip.text != "copied" {
		t.Fatalf("swap: err = %v, content = %q", err, clip.text)
	}
}
