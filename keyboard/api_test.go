package keyboard_test

import (
	"errors"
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
	content  keyboard.ClipboardContent
	readErr  error
	writeErr error
	clearErr error
}

func (c *mockClipboard) Read() (keyboard.ClipboardContent, error) {
	return c.content, c.readErr
}

func (c *mockClipboard) Write(content keyboard.ClipboardContent) error {
	if c.writeErr != nil {
		return c.writeErr
	}
	c.content = content
	return nil
}

func (c *mockClipboard) Clear() error {
	if c.clearErr != nil {
		return c.clearErr
	}
	c.content = keyboard.ClipboardContent{}
	return nil
}

func textContent(text string) keyboard.ClipboardContent {
	return keyboard.ClipboardContent{Format: keyboard.ClipboardText, Text: text}
}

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
			keys.NewChord(i): config.NewInlineActionBinding(config.NewClipboardSaveAction("")),
			keys.NewChord(j): config.NewInlineActionBinding(config.NewClipboardSwapAction("a", "b", "c")),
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
	clip := &mockClipboard{content: textContent("orig")}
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

	// Swap fails on Clear without mutating saved slot.
	clip.clearErr = errors.New("clear failed")
	if err := tap(f); err == nil {
		t.Fatal("expected clear error on swap with empty slot")
	}
	clip.clearErr = nil

	// Save default slot, fail restore on WriteText, write/swap/clear, then ReleaseAll.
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

func TestClipboardPreservesNonTextAndPrivateContent(t *testing.T) {
	t.Parallel()

	other := keyboard.ClipboardContent{Format: keyboard.ClipboardOther}
	clip := &mockClipboard{content: other}
	k := newPasteKeyboard(clip, new(recordingOutput))
	for _, code := range []uint16{keys.S, keys.C, keys.R} {
		tapKey(t, k, code, time.Time{})
		if clip.content != other {
			t.Fatalf("content after %v = %+v, want non-text content", key(code), clip.content)
		}
	}
	// A slot that holds non-text content cannot be swapped in.
	clip.content = textContent("text")
	tapKey(t, k, keys.S, time.Time{})
	if clip.content != textContent("text") {
		t.Fatalf("content after swap = %+v", clip.content)
	}

	private := keyboard.ClipboardContent{Format: keyboard.ClipboardText, Text: "secret", Private: true}
	clip.content = private
	tapKey(t, k, keys.P, time.Time{})
	if err := k.Tick(time.Time{}.Add(pasteDelay)); err != nil || clip.content != private {
		t.Fatalf("restored content = %+v, err = %v", clip.content, err)
	}
}

// failingClipboard loses the content on the first write, like a failed SetClipboardData.
type failingClipboard struct {
	mockClipboard
	failures int
}

func (c *failingClipboard) Write(content keyboard.ClipboardContent) error {
	if c.failures > 0 {
		c.failures--
		c.content = keyboard.ClipboardContent{}
		return errors.New("write failed")
	}
	return c.mockClipboard.Write(content)
}

func TestClipboardFailuresKeepContent(t *testing.T) {
	t.Parallel()

	clip := &failingClipboard{content: textContent("alpha")}
	out := new(recordingOutput)
	k := newPasteKeyboard(clip, out)
	tapKey(t, k, keys.C, time.Time{})
	clip.content = textContent("cur")
	clip.failures = 1
	if disp, err := k.Handle(pressEvent(key(keys.S)), time.Time{}); disp != keyboard.Consume || err == nil {
		t.Fatalf("Handle(swap) = (%t, %v), want consumed error", disp, err)
	}
	if clip.content != textContent("cur") {
		t.Fatalf("content after failed swap = %+v", clip.content)
	}

	clip.failures = 1
	if disp, err := k.Handle(pressEvent(key(keys.P)), time.Time{}); disp != keyboard.Consume || err == nil {
		t.Fatalf("Handle(paste) = (%t, %v), want consumed error", disp, err)
	}
	if clip.content != textContent("cur") || len(out.events) != 0 {
		t.Fatalf("after failed paste: content = %+v, events = %v", clip.content, out.events)
	}
}

func TestClipboardQueue(t *testing.T) {
	t.Parallel()

	v := key(keys.V)
	clip := &mockClipboard{content: textContent("orig")}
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
	if !slices.Equal(out.events, []keyboard.Event{pressEvent(v), releaseEvent(v)}) || clip.content != textContent("temp") {
		t.Fatalf("events = %v, content = %+v", out.events, clip.content)
	}
	now = now.Add(pasteDelay)
	if err := errors.Join(k.Tick(now), queue.run(k, now)); err != nil || clip.content != textContent("orig") {
		t.Fatalf("restored content = %+v, err = %v", clip.content, err)
	}

	// An error while waiting stops the macro.
	out.events = nil
	clip.readErr = errors.New("read failed")
	tapKey(t, k, keys.P, now)
	if err := queue.run(k, now); !errors.Is(err, clip.readErr) || len(out.events) != 0 || clip.content != textContent("orig") {
		t.Fatalf("err = %v, events = %v, content = %+v", err, out.events, clip.content)
	}
	clip.readErr = nil

	// ReleaseAll restores content from a macro that is still waiting.
	tapKey(t, k, keys.P, now)
	queue.jobs[0]()
	queue.jobs = nil
	if err := k.Tick(now); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(k.ReleaseAll(), queue.run(k, now)); err != nil || clip.content != textContent("orig") || len(out.events) != 0 {
		t.Fatalf("after ReleaseAll: content = %+v, events = %v, err = %v", clip.content, out.events, err)
	}
}

func TestClipboardQueueCancelledWhileWaiting(t *testing.T) {
	t.Parallel()

	shift := key(keys.LeftShift)
	clip := &mockClipboard{content: textContent("orig")}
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
	if clip.content != textContent("orig") || len(out.events) != 0 {
		t.Fatalf("content = %+v, events = %v", clip.content, out.events)
	}
}
