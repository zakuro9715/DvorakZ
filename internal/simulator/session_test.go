package simulator

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

type fakeTimer struct {
	mu       *sync.Mutex
	canceled bool
	fn       func()
}

func (t *fakeTimer) Stop() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.canceled {
		return false
	}
	t.canceled = true
	return true
}

type fakeScheduler struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

func (s *fakeScheduler) Now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now
}

func (s *fakeScheduler) After(_ time.Duration, fn func()) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := &fakeTimer{mu: &s.mu, fn: fn}
	s.timers = append(s.timers, t)
	return func() { t.Stop() }
}

func (s *fakeScheduler) FireAll() {
	for {
		s.mu.Lock()
		var next *fakeTimer
		for _, t := range s.timers {
			if !t.canceled {
				t.canceled = true
				next = t
				break
			}
		}
		s.mu.Unlock()
		if next == nil {
			return
		}
		next.fn()
	}
}

func TestSessionSyncTimerRejectsStaleSync(t *testing.T) {
	sched := &fakeScheduler{}
	var asyncUpdates []Update
	var s *Session
	s = NewSession(
		WithClock(sched.Now, sched.After),
		WithOnUpdate(func() {
			asyncUpdates = append(asyncUpdates, s.Drain())
		}),
	)

	res := s.LoadConfig(`
default: base

global {
  actions {
    macro: (send-keys h, 100ms, send-keys i, layer-switch alt)
  }
  remaps {
    f1: @macro
  }
}

base {}
alt {}
`)
	require.True(t, res.OK, res.Error)

	// 1. Stale syncTimer for an old keyboard after Reset must not cancel the new keyboard's timer.
	oldKB := s.kb
	s.Reset()
	_, err := s.HandleKey("f1", keyboard.Press)
	require.NoError(t, err)
	_, err = s.HandleKey("f1", keyboard.Release)
	require.NoError(t, err)

	s.syncTimer(oldKB)
	sched.FireAll()
	require.Len(t, asyncUpdates, 1)
	assert.Equal(t, "alt", asyncUpdates[0].State.ActiveLayer)

	// 2. Stale deadline snapshot on the current keyboard must not cancel a newer armed timer.
	asyncUpdates = nil
	s.Reset()
	s.mu.Lock()
	staleGen := s.timerSyncGen
	s.mu.Unlock()

	_, err = s.HandleKey("f1", keyboard.Press)
	require.NoError(t, err)
	_, err = s.HandleKey("f1", keyboard.Release)
	require.NoError(t, err)

	s.applyTimerSnapshot(s.kb, staleGen, time.Time{}, false)
	sched.FireAll()
	require.Len(t, asyncUpdates, 1)
	assert.Equal(t, "alt", asyncUpdates[0].State.ActiveLayer)
}

func TestSessionLoadConfigAndDiagnostics(t *testing.T) {
	s := NewSession(nil)

	// Syntax error.
	res := s.LoadConfig("global {")
	require.False(t, res.OK)
	assert.Contains(t, res.Error, "[config.dvk:")
	require.NotEmpty(t, res.Diagnostics)
	assert.Equal(t, "config.dvk", res.Diagnostics[0].Path)

	// Validation error with multiple issues and tab indentation (TOML).
	res = s.LoadConfigAs("config.toml", formats.TOML, "[global]\nremaps = { \"\t\" = 2, \"badkey\" = \"a\" }\n")
	require.False(t, res.OK)
	assert.GreaterOrEqual(t, len(res.Diagnostics), 1)
	assert.Contains(t, res.Error, "|")

	// Tab-indented line diagnostic marker preserves tab alignment (TOML).
	res = s.LoadConfigAs("config.toml", formats.TOML, "[global]\n\tremaps = { \"1\" = 2 }\n")
	require.False(t, res.OK)
	assert.Contains(t, res.Error, "| \t                 ^")
	assert.Equal(t, "global.remaps.1", res.Diagnostics[0].Field)

	// Non-parser error fallback and non-located issue handling.
	msg, diags := formatConfigError(errors.New("plain failure"))
	assert.Equal(t, "plain failure", msg)
	assert.Nil(t, diags)
	msg, diags = formatLocatedIssues([]error{errors.New("no location")})
	assert.Empty(t, msg)
	assert.Empty(t, diags)

	// Valid config succeeds and preserves snapshot.
	res = s.LoadConfig("global { remaps { a: b } }\n")
	require.True(t, res.OK)
	require.NotNil(t, res.Update)

	snap := s.Snapshot()
	assert.Empty(t, snap.Events)
}

func TestSessionPreviewAndBindings(t *testing.T) {
	s := NewSession()
	res := s.LoadConfig(`
default: base

global {
  actions {
    two-keys: keys a b
    tap-hi: send-keys H i
    wait-go: (100ms, send-keys x, layer-switch alt)
    wait-tog: (keys shift a, 50ms, layer-toggle alt)
    noop-act: noop
    go-alt: layer-switch alt
    hold-alt: layer-toggle alt
    do-pause: pause
    do-resume: resume
    do-exit: exit
  }
  remaps {
    a: b
    b: C-S-x
    c: @two-keys
    d: @tap-hi
    e: @wait-go
    f: @wait-tog
    g: @noop-act
    f1: @go-alt
    f2: @hold-alt
    f8: @do-pause
    f9: @do-resume
    f10: @do-exit
    m: RC-RS-RM-RW-z
  }
}

base {}
alt {}
`)
	require.True(t, res.OK, res.Error)

	update := s.SetPreviewKeys([]string{
		"z", "a", "b", "c", "d", "e", "f", "g", "f1", "f2", "f8", "f9", "f10", "m", "not-a-key",
	})

	assert.Equal(t, BindingInfo{Kind: "passthrough"}, update.Bindings["z"])
	assert.Equal(t, BindingInfo{Kind: "remap", Label: "b", Detail: "remap: b"}, update.Bindings["a"])
	assert.Equal(t, BindingInfo{Kind: "remap", Label: "C-S-x", Detail: "remap: C-S-x"}, update.Bindings["b"])
	assert.Equal(t, BindingInfo{Kind: "remap", Label: "a b", Detail: "remap: a b"}, update.Bindings["c"])
	assert.Equal(t, BindingInfo{Kind: "remap", Label: "RC-RS-RM-RW-z", Detail: "remap: RC-RS-RM-RW-z"}, update.Bindings["m"])
	assert.Equal(t, BindingInfo{Kind: "action", Label: "» S-h i", Detail: "send-keys: S-h i"}, update.Bindings["d"])
	assert.Equal(t, BindingInfo{Kind: "action", Label: "⏱ 100ms", Detail: "delay 100ms → send-keys: x → switch: alt"}, update.Bindings["e"])
	assert.Equal(t, BindingInfo{Kind: "action", Label: "S-a", Detail: "keys: shift a → delay 50ms → toggle: alt"}, update.Bindings["f"])
	assert.Equal(t, BindingInfo{Kind: "noop", Label: "∅", Detail: "noop"}, update.Bindings["g"])
	assert.Equal(t, BindingInfo{Kind: "layer-switch", Label: "→ alt", Detail: "layer-switch: alt"}, update.Bindings["f1"])
	assert.Equal(t, BindingInfo{Kind: "layer-toggle", Label: "⇅ alt", Detail: "layer-toggle: alt"}, update.Bindings["f2"])
	assert.Equal(t, BindingInfo{Kind: "control", Label: "pause", Detail: "pause"}, update.Bindings["f8"])
	assert.Equal(t, BindingInfo{Kind: "control", Label: "resume", Detail: "resume"}, update.Bindings["f9"])
	assert.Equal(t, BindingInfo{Kind: "control", Label: "exit", Detail: "exit"}, update.Bindings["f10"])
	assert.NotContains(t, update.Bindings, "not-a-key")

	// Cover additional helper edge cases directly.
	assert.Equal(t, BindingInfo{
		Kind:   "action",
		Label:  "→ alt",
		Detail: "switch: alt → toggle: base",
	}, formatBindingPreview(keyboard.BindingPreview{SwitchLayer: "alt", ToggleLayer: "base"}))
	assert.Equal(t, BindingInfo{
		Kind:   "action",
		Label:  "pause",
		Detail: "pause → toggle: alt",
	}, formatBindingPreview(keyboard.BindingPreview{
		Steps:       []keyboard.StepPreview{{Control: config.PauseAction}},
		ToggleLayer: "alt",
	}))
	assert.Equal(t, "control(99)", formatControlAction(config.ActionKind(99)))
	_, ok := modifierPrefix(keys.Key{ScanCode: keys.A})
	assert.False(t, ok)
	_, ok = modifierPrefix(keys.Key{})
	assert.False(t, ok)

	// Guard against synthetic modifierPrefix default branch with invalid modifier value.
	keyWinMod, ok := keys.Lookup("lmet")
	require.True(t, ok)
	prefix, ok := modifierPrefix(keyWinMod)
	assert.True(t, ok)
	assert.Equal(t, "W-", prefix)
}

func TestSessionKeyHandlingAsyncAndReset(t *testing.T) {
	sched := &fakeScheduler{}
	var asyncUpdates []Update
	var s *Session
	s = NewSession(
		WithClock(sched.Now, sched.After),
		WithOnUpdate(func() {
			asyncUpdates = append(asyncUpdates, s.Drain())
		}),
	)

	res := s.LoadConfig(`
default: base

global {
  actions {
    macro: (send-keys h, 100ms, send-keys i, layer-switch alt)
    delayed-exit: (50ms, exit)
  }
  remaps {
    a: b
    f1: @macro
    f2: @delayed-exit
    f8: pause
  }
}

base {}
alt {}
`)
	require.True(t, res.OK, res.Error)
	s.SetPreviewKeys([]string{"a", "c", "f1", "ctrl"})

	// Unknown key returns error.
	_, err := s.HandleKey("nonexistent", keyboard.Press)
	require.Error(t, err)

	// Passthrough press, repeat, release.
	u, err := s.HandleKey("c", keyboard.Press)
	require.NoError(t, err)
	assert.Equal(t, []string{"c"}, u.PhysicalPressed)
	assert.Equal(t, []string{"c"}, u.OutputPressed)
	require.Len(t, u.Events, 2)
	assert.Equal(t, SourceInput, u.Events[0].Source)
	assert.Equal(t, dispositionPassthrough, u.Events[0].Disposition)
	assert.False(t, u.Events[0].Repeat)
	assert.Equal(t, SourcePassthrough, u.Events[1].Source)

	u, err = s.HandleKey("c", keyboard.Press)
	require.NoError(t, err)
	assert.True(t, u.Events[0].Repeat)

	u, err = s.HandleKey("c", keyboard.Release)
	require.NoError(t, err)
	assert.Empty(t, u.PhysicalPressed)
	assert.Empty(t, u.OutputPressed)

	// Remapped key press and release.
	u, err = s.HandleKey("a", keyboard.Press)
	require.NoError(t, err)
	assert.Equal(t, []string{"a"}, u.PhysicalPressed)
	assert.Equal(t, []string{"b"}, u.OutputPressed)
	assert.Equal(t, dispositionConsume, u.Events[0].Disposition)
	assert.Equal(t, SourceSynthetic, u.Events[1].Source)

	// Modifier press populates ActiveModifiers in StateSnapshot.
	u, err = s.HandleKey("ctrl", keyboard.Press)
	require.NoError(t, err)
	assert.Equal(t, []string{"ctrl"}, u.State.ActiveModifiers)

	// ReleaseAll clears held keys.
	u = s.ReleaseAll()
	assert.Empty(t, u.PhysicalPressed)
	assert.Empty(t, u.OutputPressed)

	// Async delay macro emits leading step now and remaining steps on timer fire.
	u, err = s.HandleKey("f1", keyboard.Press)
	require.NoError(t, err)
	assert.Equal(t, "base", u.State.ActiveLayer)
	_, err = s.HandleKey("f1", keyboard.Release)
	require.NoError(t, err)

	sched.FireAll()
	require.Len(t, asyncUpdates, 1)
	assert.Equal(t, "alt", asyncUpdates[0].State.ActiveLayer)
	assert.NotEmpty(t, asyncUpdates[0].Events)

	// Stale timer after Reset is ignored cleanly.
	_, err = s.HandleKey("f1", keyboard.Press)
	require.NoError(t, err)
	u = s.Reset()
	assert.Equal(t, "base", u.State.ActiveLayer)
	prevLen := len(asyncUpdates)
	sched.FireAll()
	assert.Len(t, asyncUpdates, prevLen)

	// SetOnUpdate replaces callback; delayed exit fires and sets Exited.
	asyncUpdates = nil
	s.SetOnUpdate(func() {
		asyncUpdates = append(asyncUpdates, s.Drain())
	})
	_, err = s.HandleKey("f2", keyboard.Press)
	require.NoError(t, err)
	_, err = s.HandleKey("f2", keyboard.Release)
	require.NoError(t, err)
	sched.FireAll()
	require.Len(t, asyncUpdates, 1)
	assert.True(t, asyncUpdates[0].State.Exited)
	assert.Equal(t, SourceControl, asyncUpdates[0].Events[len(asyncUpdates[0].Events)-1].Source)
	assert.Equal(t, eventKindExit, asyncUpdates[0].Events[len(asyncUpdates[0].Events)-1].Kind)

	// Reloading config after exit recreates active engine.
	res = s.LoadConfig("global { remaps { a: b } }\n")
	require.True(t, res.OK)
	assert.False(t, res.Update.State.Exited)
}

func TestSessionErrors(t *testing.T) {
	sched := &fakeScheduler{}
	var asyncUpdates []Update
	var s *Session
	s = NewSession(
		WithClock(sched.Now, sched.After),
		WithOnUpdate(func() {
			asyncUpdates = append(asyncUpdates, s.Drain())
		}),
	)

	res := s.LoadConfig(`
global {
  actions {
    delayed: (50ms, send-keys x)
  }
  remaps {
    a: b
    f1: @delayed
  }
}
`)
	require.True(t, res.OK, res.Error)

	// Trigger output error on HandleKey and ReleaseAll via sessionOutput.sendErr.
	out := &sessionOutput{session: s, sendErr: errors.New("send failed")}
	s.kb = s.newKeyboardWithOutput(s.cfg, out)

	u, err := s.HandleKey("a", keyboard.Press)
	require.NoError(t, err)
	assert.Equal(t, eventKindError, u.Events[1].Kind)
	assert.Contains(t, u.Events[1].Message, "send failed")

	// Inject error on async timer completion.
	out.sendErr = nil
	_, err = s.HandleKey("f1", keyboard.Press)
	require.NoError(t, err)
	out.sendErr = errors.New("async send failed")
	sched.FireAll()
	require.NotEmpty(t, asyncUpdates)
	foundErr := false
	for _, u := range asyncUpdates {
		for _, ev := range u.Events {
			if ev.Kind == eventKindError && ev.Message == "async send failed" {
				foundErr = true
			}
		}
	}
	assert.True(t, foundErr)

	// Inject error on ReleaseAll.
	out.sendErr = nil
	_, err = s.HandleKey("a", keyboard.Release)
	require.NoError(t, err)
	_, err = s.HandleKey("a", keyboard.Press)
	require.NoError(t, err)
	out.sendErr = errors.New("release failed")
	u = s.ReleaseAll()
	assert.Equal(t, eventKindError, u.Events[0].Kind)

	// Test Exit ReleaseAll error + stale callbacks + default AfterFunc timer.
	s.recordSynthetic(nil, keyboard.Event{})
	s.onTimer(nil, time.Time{}, 0)

	// Stale stop after keyboard replaced while afterFunc ran.
	staleSess := NewSession(WithClock(nil, func(_ time.Duration, _ func()) func() {
		return func() {}
	}))
	staleSess.syncTimer(staleSess.kb)

	defaultSess := NewSession()
	done := make(chan Update, 1)
	defaultSess.SetOnUpdate(func() {
		done <- defaultSess.Drain()
	})
	res = defaultSess.LoadConfig("global { remaps { f1: (1ms, send-keys x) } }\n")
	require.True(t, res.OK)
	_, err = defaultSess.HandleKey("f1", keyboard.Press)
	require.NoError(t, err)
	select {
	case u := <-done:
		assert.NotEmpty(t, u.Events)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for default timer")
	}

	res = s.LoadConfig("global { remaps { a: b, z: exit } }\n")
	require.True(t, res.OK)
	out2 := &sessionOutput{session: s}
	kb2 := keyboard.NewSimulatedKeyboard(s.cfg, out2)
	out2.owner = kb2
	s.kb = kb2
	s.exitRecorded = false

	_, err = s.HandleKey("a", keyboard.Press)
	require.NoError(t, err)
	out2.sendErr = errors.New("exit release failed")
	u, err = s.HandleKey("z", keyboard.Press)
	require.NoError(t, err)
	assert.Contains(t, u.Events[1].Message, "exit release failed")
	// Calling handleExitIfNeeded again is a no-op because exitRecorded is true.
	s.handleExitIfNeeded(kb2)
}

func TestSessionClipboardAndPreview(t *testing.T) {
	s := NewSession()
	res := s.LoadConfig(`
global {
  actions {
    paste-hi: (clipboard-save, clipboard hi, keys ctrl v, clipboard-restore)
  }
  remaps {
    a: @paste-hi
    b: clipboard-clear
    c: clipboard-save s1
    d: clipboard-swap s1 s2
    e: clipboard orig
  }
}
`)
	require.True(t, res.OK, res.Error)

	u := s.SetPreviewKeys([]string{"a", "b", "c", "d"})
	assert.Equal(t, BindingInfo{
		Kind:   "action",
		Label:  "📋 clipboard-save",
		Detail: `clipboard-save → clipboard: "hi" → keys: ctrl v → clipboard-restore`,
	}, u.Bindings["a"])
	assert.Equal(t, BindingInfo{
		Kind:   "action",
		Label:  "📋 clear",
		Detail: "clipboard-clear",
	}, u.Bindings["b"])
	assert.Equal(t, BindingInfo{
		Kind:   "action",
		Label:  `📋 clipboard-save("s1")`,
		Detail: `clipboard-save("s1")`,
	}, u.Bindings["c"])
	assert.Equal(t, BindingInfo{
		Kind:   "action",
		Label:  `📋 clipboard-swap("s1", "s2")`,
		Detail: `clipboard-swap("s1", "s2")`,
	}, u.Bindings["d"])

	// Execute paste-hi on empty clipboard: save -> write "hi" -> ctrl v -> restore (clear).
	u, err := s.HandleKey("a", keyboard.Press)
	require.NoError(t, err)
	_, err = s.HandleKey("a", keyboard.Release)
	require.NoError(t, err)

	var clipMessages []string
	for _, ev := range u.Events {
		if ev.Kind == eventKindClipboard {
			clipMessages = append(clipMessages, ev.Message)
		}
	}
	assert.Equal(t, []string{`clipboard: "hi"`, "clipboard-clear"}, clipMessages)

	// Execute paste-hi on existing text: the restore writes it back.
	_, err = s.HandleKey("e", keyboard.Press)
	require.NoError(t, err)
	u, err = s.HandleKey("a", keyboard.Press)
	require.NoError(t, err)
	assert.Equal(t, `clipboard: "orig"`, u.Events[len(u.Events)-1].Message)

	assert.Zero(t, new(sessionClipboard).Sequence())

	// Stale recordClipboard guard.
	s.recordClipboard(nil, "ignored")
}

func TestSessionUnicodeAction(t *testing.T) {
	s := NewSession()
	s.SetPreviewKeys([]string{"a"})
	result := s.LoadConfig(`global { remaps { a: unicode é } }`)
	require.True(t, result.OK)
	assert.Equal(t, BindingInfo{Kind: "action", Label: "é", Detail: "unicode: é"}, result.Update.Bindings["a"])

	update, err := s.HandleKey("a", keyboard.Press)
	require.NoError(t, err)
	require.Len(t, update.Events, 2)
	assert.Equal(t, LogEvent{Seq: 2, Source: SourceSynthetic, Kind: "text", Text: "é"}, update.Events[1])
	assert.Empty(t, update.OutputPressed)
}

func TestSessionWheelActionPreview(t *testing.T) {
	s := NewSession()
	s.SetPreviewKeys([]string{"a", "b", "c", "d"})
	result := s.LoadConfig(`global {
  remaps {
    a: wheel up 3
    b: wheel left 0.5
    c: (keys x, wheel down)
    d: wheelup
  }
}
`)
	require.True(t, result.OK)
	assert.Equal(t, map[string]BindingInfo{
		"a": {Kind: "action", Label: "wheelup 3", Detail: "wheel: up 3"},
		"b": {Kind: "action", Label: "wheelleft 0.5", Detail: "wheel: left 0.5"},
		"c": {Kind: "action", Label: "x", Detail: "keys: x → wheel: down 1"},
		"d": {Kind: "remap", Label: "wheelup", Detail: "remap: wheelup"},
	}, result.Update.Bindings)
}

func TestSessionWheelOutputIsNotHeld(t *testing.T) {
	s := NewSession()
	result := s.LoadConfig(`global {
  remaps {
    a: wheel up 3
    b: wheeldown
  }
}
`)
	require.True(t, result.OK)

	steps := []struct {
		key  string
		kind keyboard.EventKind
		want []string
	}{
		{"a", keyboard.Press, []string{"wheelup 3 press"}},
		{"a", keyboard.Press, []string{"wheelup 3 press"}},
		{"a", keyboard.Release, nil},
		{"b", keyboard.Press, []string{"wheeldown press"}},
		{"b", keyboard.Release, []string{"wheeldown release"}},
		{"wheelleft", keyboard.Press, []string{"wheelleft press"}},
		{"wheelleft", keyboard.Release, []string{"wheelleft release"}},
	}
	for _, step := range steps {
		update, err := s.HandleKey(step.key, step.kind)
		require.NoError(t, err)
		var got []string
		for _, event := range update.Events {
			if event.Source == SourceSynthetic || event.Source == SourcePassthrough {
				got = append(got, event.Key+" "+event.Kind)
			}
		}
		assert.Equal(t, step.want, got)
		assert.Empty(t, update.OutputPressed)
	}
}

func TestSessionTimerCancelsStaleStop(t *testing.T) {
	now := time.Unix(0, 0)
	canceled := false
	var s *Session
	s = NewSession(
		WithClock(
			func() time.Time { return now },
			func(time.Duration, func()) func() {
				// Replace the keyboard before afterFunc returns its stop handle.
				s.Reset()
				return func() { canceled = true }
			},
		),
	)
	res := s.LoadConfig("global { remaps { a: (10ms, b) } }\n")
	require.True(t, res.OK, res.Error)

	_, err := s.HandleKey("a", keyboard.Press)
	require.NoError(t, err)
	assert.True(t, canceled)
}
