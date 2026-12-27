package config

import (
	"time"

	"github.com/zakuro9715/DvorakZ/keys"
)

// NewConfig constructs a Config, initializing an empty Layers map if layers is nil.
func NewConfig(defaultLayer string, global Layer, layers map[string]Layer) Config {
	return newConfig(defaultLayer, global, layers)
}

// NewTapBinding constructs a TapBinding, defaulting non-positive timeouts to DefaultTapTimeout.
func NewTapBinding(sequence []keys.Chord, target Binding, timeout time.Duration) TapBinding {
	return newTapBinding(sequence, target, timeout)
}

// NewTapDanceBinding constructs a TapDanceBinding, defaulting non-positive timeouts to DefaultTapTimeout.
func NewTapDanceBinding(sequence []keys.Chord, targets []Binding, timeout time.Duration) TapDanceBinding {
	return newTapDanceBinding(sequence, targets, timeout)
}

// NewLayer constructs a Layer from actions, definition bindings, remaps, taps, and optional tap-dances.
func NewLayer(actions Actions, definition Bindings, remaps Remaps, taps Taps, tapDances ...TapDances) Layer {
	return newLayer(actions, definition, remaps, taps, tapDances...)
}

// NewKeyBinding constructs a remap binding targeting a single key.
func NewKeyBinding(destination keys.Key) Binding {
	return newKeyBinding(destination)
}

// NewChordBinding constructs a remap binding targeting a chord.
func NewChordBinding(destination keys.Chord) Binding {
	return newChordBinding(destination)
}

// NewActionBinding constructs a binding referencing a named action.
func NewActionBinding(actionName string) Binding {
	return newActionBinding(actionName)
}

// NewInlineActionBinding constructs a binding containing an inline action.
func NewInlineActionBinding(action Action) Binding {
	return newInlineActionBinding(action)
}

// NewNoopAction constructs a noop action.
func NewNoopAction() Action {
	return newNoopAction()
}

// NewExitAction constructs an action that requests application shutdown.
func NewExitAction() Action {
	return newExitAction()
}

// NewPauseAction constructs an action that suspends remapping.
func NewPauseAction() Action {
	return newPauseAction()
}

// NewResumeAction constructs an action that resumes remapping.
func NewResumeAction() Action {
	return newResumeAction()
}

// NewClipboardAction constructs an action that writes text to the clipboard.
func NewClipboardAction(text string) Action {
	return newClipboardAction(text)
}

// NewClipboardClearAction constructs an action that clears the clipboard.
func NewClipboardClearAction() Action {
	return newClipboardClearAction()
}

// NewClipboardSaveAction constructs an action that saves the clipboard text to an optional slot ID.
func NewClipboardSaveAction(id ...string) Action {
	return newClipboardSaveAction(id...)
}

// NewClipboardRestoreAction constructs an action that restores saved clipboard text from an optional slot ID.
func NewClipboardRestoreAction(id ...string) Action {
	return newClipboardRestoreAction(id...)
}

// NewClipboardSwapAction constructs an action that swaps clipboard text with a slot or swaps two slots.
func NewClipboardSwapAction(ids ...string) Action {
	return newClipboardSwapAction(ids...)
}

// NewPassthroughAction constructs a passthrough action.
func NewPassthroughAction() Action {
	return newPassthroughAction()
}

// NewDelayAction constructs a delay action.
func NewDelayAction(delay time.Duration) Action {
	return newDelayAction(delay)
}

// NewKeysAction constructs a keys hold action.
func NewKeysAction(target ...keys.Chord) Action {
	return newKeysAction(target...)
}

// NewSendKeysAction constructs a send-keys tap sequence action.
func NewSendKeysAction(target ...keys.Chord) Action {
	return newSendKeysAction(target...)
}

// NewUnicodeAction constructs an action that types text.
func NewUnicodeAction(text string) Action {
	return newUnicodeAction(text)
}

// NewWheelAction constructs a mouse wheel scroll action for direction and delta.
// Non-positive deltas default to DefaultWheelDelta.
func NewWheelAction(direction keys.Key, delta int32) Action {
	return newWheelAction(direction, delta)
}

// NewLayerSwitchAction constructs a layer-switch action.
func NewLayerSwitchAction(layer string) Action {
	return newLayerSwitchAction(layer)
}

// NewLayerToggleAction constructs a layer-toggle action.
func NewLayerToggleAction(layer string) Action {
	return newLayerToggleAction(layer)
}

// NewMultiAction constructs a multi-step action.
func NewMultiAction(actions ...Action) Action {
	return newMultiAction(actions...)
}

// NewActionScope constructs an ActionScope from local and global actions.
func NewActionScope(local, global Actions) ActionScope {
	return newActionScope(local, global)
}
