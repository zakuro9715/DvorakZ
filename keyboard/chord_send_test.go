package keyboard_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

type dispositionStep struct {
	ev   keyboard.Event
	want keyboard.Disposition
}

func runDispositionSteps(t *testing.T, k *keyboard.SimulatedKeyboard, steps []dispositionStep) {
	t.Helper()
	for _, step := range steps {
		if got, err := k.Handle(step.ev, time.Time{}); got != step.want || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want (%t, nil)", step.ev, got, err, step.want)
		}
	}
}

func TestSendKeysUppercaseFailures(t *testing.T) {
	t.Parallel()

	sendErr := errors.New("send failed")
	cfg := parseConfig(t, `
[global.actions]
emit = { send-keys = "A" }
[global.remaps]
x = "@emit"
`)
	x, a, shift := key(keys.X), key(keys.A), key(keys.LeftShift)

	tests := []struct {
		name     string
		failAt   int
		want     []keyboard.Event
		wantLast keyboard.Event
	}{
		{
			name:   "shift press",
			failAt: 1,
			want:   []keyboard.Event{{Key: shift, Kind: keyboard.Press}},
		},
		{
			name:   "key press releases shift",
			failAt: 2,
			want: []keyboard.Event{
				{Key: shift, Kind: keyboard.Press},
				{Key: a, Kind: keyboard.Press},
				{Key: shift, Kind: keyboard.Release},
			},
		},
		{
			name:     "key release recovers on ReleaseAll",
			failAt:   3,
			wantLast: keyboard.Event{Key: a, Kind: keyboard.Release},
		},
		{
			name:     "shift release recovers on ReleaseAll",
			failAt:   4,
			wantLast: keyboard.Event{Key: shift, Kind: keyboard.Release},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			out := &recordingOutput{failures: map[int]error{test.failAt: sendErr}}
			k := keyboard.NewSimulatedKeyboard(cfg, out)
			if got, err := k.Handle(pressEvent(x), time.Time{}); got != keyboard.PassThrough || !errors.Is(err, sendErr) {
				t.Fatalf("Handle(x down) = (%t, %v), want PassThrough with %v", got, err, sendErr)
			}
			if test.want != nil && !slices.Equal(out.events, test.want) {
				t.Errorf("events = %v, want %v", out.events, test.want)
			}
			out.failures = nil
			if err := k.ReleaseAll(); err != nil {
				t.Fatal(err)
			}
			if test.wantLast != (keyboard.Event{}) && out.events[len(out.events)-1] != test.wantLast {
				t.Errorf("last event = %v, want %v", out.events[len(out.events)-1], test.wantLast)
			}
		})
	}
}

func TestSendKeysLazyModifierSuppressionSequences(t *testing.T) {
	t.Parallel()

	shift := key(keys.LeftShift)
	a, c, d := key(keys.A), key(keys.C), key(keys.D)
	e, x, y, z := key(keys.E), key(keys.X), key(keys.Y), key(keys.Z)

	tests := []struct {
		name   string
		config string
		steps  []dispositionStep
		want   []keyboard.Event
	}{
		{
			name:   "same shift single chord keeps shift held across repeat",
			config: "[global.remaps]\nY = { send-keys = [\"X\"] }",
			steps: []dispositionStep{
				{pressEvent(shift), keyboard.PassThrough},
				{pressEvent(y), keyboard.Consume},
				{pressEvent(y), keyboard.Consume},
				{releaseEvent(y), keyboard.Consume},
				{releaseEvent(shift), keyboard.PassThrough},
			},
			want: []keyboard.Event{
				{Key: x, Kind: keyboard.Press},
				{Key: x, Kind: keyboard.Release},
				{Key: x, Kind: keyboard.Press},
				{Key: x, Kind: keyboard.Release},
			},
		},
		{
			name:   "mixed upper then lower lazily suppresses shift and replays on repeat",
			config: "[global.remaps]\nA = { send-keys = \"C d\" }",
			steps: []dispositionStep{
				{pressEvent(shift), keyboard.PassThrough},
				{pressEvent(a), keyboard.Consume},
				{pressEvent(a), keyboard.Consume},
				{releaseEvent(a), keyboard.Consume},
				{releaseEvent(shift), keyboard.PassThrough},
			},
			want: []keyboard.Event{
				{Key: c, Kind: keyboard.Press},
				{Key: c, Kind: keyboard.Release},
				{Key: shift, Kind: keyboard.Release},
				{Key: d, Kind: keyboard.Press},
				{Key: d, Kind: keyboard.Release},
				{Key: shift, Kind: keyboard.Press},
				{Key: c, Kind: keyboard.Press},
				{Key: c, Kind: keyboard.Release},
				{Key: shift, Kind: keyboard.Release},
				{Key: d, Kind: keyboard.Press},
				{Key: d, Kind: keyboard.Release},
				{Key: shift, Kind: keyboard.Press},
			},
		},
		{
			name:   "upper lower upper restores shift and repeats cleanly",
			config: "[global.remaps]\nY = { send-keys = [\"X\", \"y\", \"Z\"] }",
			steps: []dispositionStep{
				{pressEvent(shift), keyboard.PassThrough},
				{pressEvent(y), keyboard.Consume},
				{pressEvent(y), keyboard.Consume},
				{releaseEvent(y), keyboard.Consume},
				{releaseEvent(shift), keyboard.PassThrough},
			},
			want: []keyboard.Event{
				{Key: x, Kind: keyboard.Press},
				{Key: x, Kind: keyboard.Release},
				{Key: shift, Kind: keyboard.Release},
				{Key: y, Kind: keyboard.Press},
				{Key: y, Kind: keyboard.Release},
				{Key: shift, Kind: keyboard.Press},
				{Key: z, Kind: keyboard.Press},
				{Key: z, Kind: keyboard.Release},
				{Key: x, Kind: keyboard.Press},
				{Key: x, Kind: keyboard.Release},
				{Key: shift, Kind: keyboard.Release},
				{Key: y, Kind: keyboard.Press},
				{Key: y, Kind: keyboard.Release},
				{Key: shift, Kind: keyboard.Press},
				{Key: z, Kind: keyboard.Press},
				{Key: z, Kind: keyboard.Release},
			},
		},
		{
			name:   "requeued shift is suppressed before initial and repeated hold output",
			config: "[global.actions]\ncombo = [{ send-keys = \"c D\" }, \"e\"]\n[global.remaps]\nS-a = \"@combo\"",
			steps: []dispositionStep{
				{pressEvent(shift), keyboard.PassThrough},
				{pressEvent(a), keyboard.Consume},
				{pressEvent(a), keyboard.Consume},
				{releaseEvent(a), keyboard.Consume},
				{releaseEvent(shift), keyboard.PassThrough},
			},
			want: []keyboard.Event{
				{Key: shift, Kind: keyboard.Release},
				{Key: c, Kind: keyboard.Press},
				{Key: c, Kind: keyboard.Release},
				{Key: shift, Kind: keyboard.Press},
				{Key: d, Kind: keyboard.Press},
				{Key: d, Kind: keyboard.Release},
				{Key: shift, Kind: keyboard.Release},
				{Key: e, Kind: keyboard.Press},
				{Key: c, Kind: keyboard.Press},
				{Key: c, Kind: keyboard.Release},
				{Key: shift, Kind: keyboard.Press},
				{Key: d, Kind: keyboard.Press},
				{Key: d, Kind: keyboard.Release},
				{Key: shift, Kind: keyboard.Release},
				{Key: e, Kind: keyboard.Press},
				{Key: e, Kind: keyboard.Release},
				{Key: shift, Kind: keyboard.Press},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			out := new(recordingOutput)
			k := keyboard.NewSimulatedKeyboard(parseConfig(t, test.config), out)
			runDispositionSteps(t, k, test.steps)
			if !slices.Equal(out.events, test.want) {
				t.Errorf("events = %v, want %v", out.events, test.want)
			}
		})
	}
}

func TestSendKeysLazyModifierSuppressionFailures(t *testing.T) {
	t.Parallel()

	ctrl, shift := key(keys.LeftCtrl), key(keys.LeftShift)
	a, c := key(keys.A), key(keys.C)
	sendErr := errors.New("send failed")

	tests := []struct {
		name    string
		config  string
		mods    []keys.Key
		failAt  int
		wantErr error
		want    []keyboard.Event
	}{
		{
			name:    "lazy suppress failure inside tap step rolls back",
			config:  "[global.remaps]\nA = { send-keys = \"C d\" }",
			mods:    []keys.Key{shift},
			failAt:  3,
			wantErr: sendErr,
			want: []keyboard.Event{
				{Key: c, Kind: keyboard.Press},
				{Key: c, Kind: keyboard.Release},
				{Key: shift, Kind: keyboard.Release},
			},
		},
		{
			name:    "unsuppress failure inside tap step rolls back remaining suppressed",
			config:  "[global.remaps]\nC-S-a = { send-keys = \"c D\" }",
			mods:    []keys.Key{ctrl, shift},
			failAt:  5,
			wantErr: sendErr,
			want: []keyboard.Event{
				{Key: ctrl, Kind: keyboard.Release},
				{Key: shift, Kind: keyboard.Release},
				{Key: c, Kind: keyboard.Press},
				{Key: c, Kind: keyboard.Release},
				{Key: shift, Kind: keyboard.Press},
				{Key: ctrl, Kind: keyboard.Press},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			out := &recordingOutput{failures: map[int]error{test.failAt: test.wantErr}}
			k := keyboard.NewSimulatedKeyboard(parseConfig(t, test.config), out)
			for _, mod := range test.mods {
				if got, err := k.Handle(pressEvent(mod), time.Time{}); got != keyboard.PassThrough || err != nil {
					t.Fatalf("Handle(%v) = (%t, %v)", mod, got, err)
				}
			}
			if got, err := k.Handle(pressEvent(a), time.Time{}); got != keyboard.PassThrough || !errors.Is(err, test.wantErr) {
				t.Fatalf("Handle(a down) = (%t, %v), want PassThrough with %v", got, err, test.wantErr)
			}
			if !slices.Equal(out.events, test.want) {
				t.Errorf("events = %v, want %v", out.events, test.want)
			}
			out.failures = nil
			if err := k.ReleaseAll(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
