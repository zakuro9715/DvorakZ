package keyboard

import "time"

// Timer represents a scheduled delayed callback that can be canceled.
type Timer interface {
	Stop() bool
}

// AfterFunc schedules f to run after d and returns a Timer that can cancel it.
// Implementations must not invoke f synchronously before AfterFunc returns.
type AfterFunc func(d time.Duration, f func()) Timer

// OptionFunc configures a SimulatedKeyboard.
type OptionFunc func(*SimulatedKeyboard)

// WithAfterFunc overrides the timer scheduler used for delay actions.
func WithAfterFunc(fn AfterFunc) OptionFunc {
	return func(k *SimulatedKeyboard) {
		if fn != nil {
			k.afterFunc = fn
		}
	}
}

// WithErrorHandler registers a callback invoked when delayed step execution fails.
func WithErrorHandler(fn func(error)) OptionFunc {
	return func(k *SimulatedKeyboard) {
		k.onError = fn
	}
}
