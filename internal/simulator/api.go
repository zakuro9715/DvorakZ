package simulator

import (
	"time"
)

// WithClock overrides the clock and timer scheduler used by the simulator session.
func WithClock(now func() time.Time, after func(time.Duration, func()) func()) Option {
	return withClock(now, after)
}

// WithOnUpdate registers a callback invoked after asynchronous timer completions.
func WithOnUpdate(fn func(Update)) Option {
	return withOnUpdate(fn)
}

// NewSession creates a simulator session initialized with an empty configuration.
func NewSession(opts ...Option) *Session {
	return newSession(opts...)
}
