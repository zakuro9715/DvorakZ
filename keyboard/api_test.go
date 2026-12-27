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
	text     string
	has      bool
	readErr  error
	writeErr error
	clearErr error
	ops      []string
}

func (c *mockClipboard) ReadText() (string, bool, error) {
	c.ops = append(c.ops, "read")
	if c.readErr != nil {
		return "", false, c.readErr
	}
	return c.text, c.has, nil
}

func (c *mockClipboard) WriteText(text string) error {
	c.ops = append(c.ops, "write:"+text)
	if c.writeErr != nil {
		return c.writeErr
	}
	c.text = text
	c.has = true
	return nil
}

func (c *mockClipboard) Clear() error {
	c.ops = append(c.ops, "clear")
	if c.clearErr != nil {
		return c.clearErr
	}
	c.text = ""
	c.has = false
	return nil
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
	clip := &mockClipboard{text: "orig", has: true}
	k := keyboard.NewSimulatedKeyboard(clipboardTestConfig(), new(recordingOutput), keyboard.WithClipboard(clip))
	tap := func(kEvent keys.Key) error {
		_, err := k.Handle(pressEvent(kEvent), time.Time{})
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
	if err := tap(d); err == nil {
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
