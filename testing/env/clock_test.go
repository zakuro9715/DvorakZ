package env

import (
	"testing"
	"time"
)

func TestFakeClockPreventsOverflowAndHandlesEdges(t *testing.T) {
	// 1. Scheduling overflow in Environment reports fatal and does not emit timer output.
	t.Run("schedule overflow", func(t *testing.T) {
		tester := new(mockTestingT)
		tester.On("Helper").Maybe()
		tester.On("Fatalf", "%s", []any{"simulated clock overflow scheduling delay"}).Once()

		environment := New(tester).Config(`
[global.actions]
late = ["1h", { send-keys = "b" }]

[global.remaps]
x = "@late"
`)
		environment.Simulate("2562047h x 1s")
		tester.AssertExpectations(t)
		if len(environment.output.events) != 0 {
			t.Fatalf("overflowed schedule emitted %v, want none", environment.output.events)
		}
	})

	// 2. Advancing past math.MaxInt64 reports fatal without wrapping clock or firing timers.
	t.Run("advance overflow", func(t *testing.T) {
		tester := new(mockTestingT)
		tester.On("Helper").Maybe()
		tester.On("Fatalf", "%s", []any{"simulated clock overflow advancing time"}).Once()

		environment := New(tester)
		environment.Simulate("2562047h 1h")
		tester.AssertExpectations(t)
	})

	// 3. Direct fakeClock edge behaviors: Stop twice, Advance(0), Reset, and preserved state on overflow.
	t.Run("clock unit edges", func(t *testing.T) {
		var overflows []string
		clock := newFakeClock(func(msg string) {
			overflows = append(overflows, msg)
		})
		fired := false
		timer := clock.AfterFunc(10*time.Millisecond, func() { fired = true })
		clock.Advance(0)
		if !timer.Stop() || timer.Stop() {
			t.Fatal("Stop() should return true once, then false")
		}
		clock.Advance(20 * time.Millisecond)
		if fired {
			t.Fatal("stopped timer fired")
		}

		clock.Advance(2562047 * time.Hour)
		before := clock.now
		overflowTimer := clock.AfterFunc(1*time.Hour, func() { fired = true })
		if overflowTimer.Stop() {
			t.Fatal("overflowed timer should not be active")
		}
		clock.Advance(1 * time.Hour)
		if clock.now != before || fired || len(overflows) != 2 {
			t.Fatalf("after overflow: now=%v want=%v, fired=%t, overflows=%v", clock.now, before, fired, overflows)
		}

		clock.Reset()
		if got, want := clock.Now(), (time.Time{}); !got.Equal(want) {
			t.Fatalf("after Reset(): Now() = %v, want %v", got, want)
		}
		clock.AfterFunc(10*time.Millisecond, func() { fired = true })
		clock.Reset()
		clock.Advance(20 * time.Millisecond)
		if fired || clock.now != 20*time.Millisecond || clock.nextSeq != 0 {
			t.Fatalf("after Reset(): fired=%t now=%v nextSeq=%d", fired, clock.now, clock.nextSeq)
		}
		if got, want := clock.Now(), (time.Time{}).Add(20*time.Millisecond); !got.Equal(want) {
			t.Fatalf("after Advance(20ms): Now() = %v, want %v", got, want)
		}
	})
}
