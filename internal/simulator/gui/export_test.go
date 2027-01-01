package gui

import "context"

// SetRunWindowForTest overrides the window runner during tests and returns a restore function.
func SetRunWindowForTest(fn func(context.Context) error) func() {
	prev := runWindowFunc
	runWindowFunc = func(ctx context.Context, state *guiState, _ *func()) error {
		defer state.closeSession()
		return fn(ctx)
	}
	return func() {
		runWindowFunc = prev
	}
}
