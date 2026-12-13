package env

import (
	"slices"
	"time"

	"github.com/zakuro9715/DvorakZ/internal/keyboard"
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
	now     time.Duration
	nextSeq uint64
	entries []*clockEntry
}

func newFakeClock() *fakeClock {
	return &fakeClock{}
}

//nolint:ireturn // Matches keyboard.AfterFunc signature returning keyboard.Timer.
func (c *fakeClock) AfterFunc(d time.Duration, f func()) keyboard.Timer {
	c.nextSeq++
	entry := &clockEntry{
		at:     c.now + d,
		seq:    c.nextSeq,
		fn:     f,
		active: true,
	}
	c.entries = append(c.entries, entry)
	return &fakeTimer{entry: entry}
}

func (c *fakeClock) Advance(d time.Duration) {
	if d <= 0 {
		return
	}
	target := c.now + d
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
