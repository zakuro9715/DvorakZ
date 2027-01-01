package gui

import (
	"context"
	"fmt"
	"os"

	"gioui.org/app"
	"gioui.org/io/event"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/unit"
)

type windowDriver struct {
	nextEvent  func() event.Event
	invalidate func()
	perform    func(system.Action)
}

var runWindowFunc = defaultRunWindow

func run(ctx context.Context, opts ...Option) error {
	var cfg runConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	var invalidateFn func()
	state, err := newState(cfg, func() {
		if invalidateFn != nil {
			invalidateFn()
		}
	})
	if err != nil {
		return err
	}
	return runWindowFunc(ctx, state, &invalidateFn)
}

func defaultRunWindow(ctx context.Context, state *guiState, invalidateRef *func()) error {
	go func() {
		w := new(app.Window)
		w.Option(
			app.Title("DvorakZ Simulator"),
			app.Size(unit.Dp(1100), unit.Dp(760)),
			app.MinSize(unit.Dp(640), unit.Dp(480)),
		)
		*invalidateRef = w.Invalidate
		drv := windowDriver{
			nextEvent:  w.Event,
			invalidate: w.Invalidate,
			perform:    w.Perform,
		}
		err := runWindowLoop(ctx, drv, state)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	app.Main()
	return nil
}

func runWindowLoop(ctx context.Context, drv windowDriver, state *guiState) error {
	defer state.closeSession()

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			drv.perform(system.ActionClose)
		case <-done:
		}
	}()

	var ops op.Ops
	for {
		switch ev := drv.nextEvent().(type) {
		case app.DestroyEvent:
			return ev.Err
		case *app.ClosingEvent:
			if ctx.Err() != nil {
				break
			}
			if !state.quitRequested {
				// This imports late external edits and allows the close when nothing is unsaved.
				state.requestQuit(state.nowFunc())
			}
			if !state.quitRequested {
				ev.Abort()
				drv.invalidate()
			}
		case app.ConfigEvent:
			if !ev.Config.Focused {
				state.releaseHeldKeys(state.nowFunc())
				drv.invalidate()
			}
		case app.FrameEvent:
			gtx := app.NewContext(&ops, ev)
			state.layout(gtx)
			if state.quitRequested {
				drv.perform(system.ActionClose)
			}
			ev.Frame(gtx.Ops)
		}
	}
}
