package env

import (
	"math"
	"slices"
	"time"

	"github.com/zakuro9715/DvorakZ/keyboard"
)

type clockEntry struct {
	at     time.Duration
	seq    uint64
	fn     func()
	active bool
}

type fakeTimer struct {
	entry *clockEntry
}

func (t *fakeTimer) Stop() bool {
	if !t.entry.active {
		return false
	}
	t.entry.active = false
	return true
}

type fakeClock struct {
	now        time.Duration
	nextSeq    uint64
	entries    []*clockEntry
	onOverflow func(string)
}

func newFakeClock(onOverflow func(string)) *fakeClock {
	return &fakeClock{onOverflow: onOverflow}
}

func addDuration(base, delta time.Duration) (time.Duration, bool) {
	if delta > 0 && base > math.MaxInt64-delta {
		return 0, false
	}
	return base + delta, true
}

//nolint:ireturn // Matches keyboard.AfterFunc signature returning keyboard.Timer.
func (c *fakeClock) AfterFunc(d time.Duration, f func()) keyboard.Timer {
	at, ok := addDuration(c.now, d)
	if !ok {
		if c.onOverflow != nil {
			c.onOverflow("simulated clock overflow scheduling delay")
		}
		return &fakeTimer{entry: &clockEntry{}}
	}
	c.nextSeq++
	entry := &clockEntry{
		at:     at,
		seq:    c.nextSeq,
		fn:     f,
		active: true,
	}
	c.entries = append(c.entries, entry)
	return &fakeTimer{entry: entry}
}

func (c *fakeClock) Now() time.Time {
	return time.Time{}.Add(c.now)
}

func (c *fakeClock) Advance(d time.Duration) {
	if d <= 0 {
		return
	}
	target, ok := addDuration(c.now, d)
	if !ok {
		if c.onOverflow != nil {
			c.onOverflow("simulated clock overflow advancing time")
		}
		return
	}
	for {
		var next *clockEntry
		for _, entry := range c.entries {
			if !entry.active || entry.at > target {
				continue
			}
			if next == nil || entry.at < next.at || (entry.at == next.at && entry.seq < next.seq) {
				next = entry
			}
		}
		if next == nil {
			break
		}
		next.active = false
		c.now = next.at
		next.fn()
	}
	c.entries = slices.DeleteFunc(c.entries, func(e *clockEntry) bool { return !e.active })
	c.now = target
}

func (c *fakeClock) Reset() {
	for _, entry := range c.entries {
		entry.active = false
	}
	clear(c.entries)
	c.entries = c.entries[:0]
	c.now = 0
	c.nextSeq = 0
}
