// Package config defines DvorakZ configuration values and bindings.
package config

import (
	"slices"
	"time"

	"github.com/zakuro9715/DvorakZ/keys"
)

// DefaultTapTimeout is the default timeout between consecutive taps in a multi-tap sequence.
const DefaultTapTimeout = 200 * time.Millisecond

// DefaultWheelDelta is the standard Windows WHEEL_DELTA for one wheel notch.
const DefaultWheelDelta int32 = 120

// Config contains the bindings and named actions for every configured layer.
type Config struct {
	DefaultLayer string
	Global       Layer
	Layers       map[string]Layer
	Apps         []App
}

// App selects the base layer while a window that matches one of Any and none of
// Not has the focus. Without Any, any window that does not match Not is accepted.
type App struct {
	Any   []Conditions
	Not   []Conditions
	Layer string
}

// Conditions matches a window that satisfies every condition.
type Conditions struct {
	Exe   Condition
	Class Condition
	Title Condition
}

// Condition matches one property of a window. An empty Pattern matches any window.
// Without Regex, Exe is a file name or an absolute path, Class is a whole class name,
// and Title is a part of the title. With Regex, the pattern matches any part of the property.
type Condition struct {
	Pattern    string
	Regex      bool
	IgnoreCase bool
}

// Window describes the focused window. Exe is the full executable path. Unknown fields are empty.
type Window struct {
	Exe   string
	Class string
	Title string
}

func newConfig(defaultLayer string, global Layer, layers map[string]Layer) Config {
	if layers == nil {
		layers = make(map[string]Layer)
	}
	return Config{
		DefaultLayer: defaultLayer,
		Global:       global,
		Layers:       layers,
	}
}

// Bindings associates input keys with their transformations in one stage.
type Bindings map[keys.Key]Binding

// ShiftedDefinitions associates shift conditions with alternative definitions.
type ShiftedDefinitions map[keys.Chord]Bindings

// Remaps associates input chords with their transformations in a remaps stage.
type Remaps map[keys.Chord]Binding

// TapBinding describes a multi-tap key sequence and its target binding.
type TapBinding struct {
	Sequence []keys.Chord
	Target   Binding
	Timeout  time.Duration
}

// Taps associates multi-tap sequences with their target bindings in one stage.
type Taps []TapBinding

func newTapBinding(sequence []keys.Chord, target Binding, timeout time.Duration) TapBinding {
	if timeout <= 0 {
		timeout = DefaultTapTimeout
	}
	return TapBinding{
		Sequence: sequence,
		Target:   target,
		Timeout:  timeout,
	}
}

// TapDanceBinding describes a tap-dance key sequence and its per-tap target bindings.
type TapDanceBinding struct {
	Sequence []keys.Chord
	Targets  []Binding
	Timeout  time.Duration
}

// TapDances associates tap-dance sequences with their per-tap target bindings in one stage.
type TapDances []TapDanceBinding

func newTapDanceBinding(sequence []keys.Chord, targets []Binding, timeout time.Duration) TapDanceBinding {
	if timeout <= 0 {
		timeout = DefaultTapTimeout
	}
	return TapDanceBinding{
		Sequence: sequence,
		Targets:  targets,
		Timeout:  timeout,
	}
}

// Layer contains a definition, shifted definitions, remaps, taps, tap-dances, and named actions.
type Layer struct {
	Actions            Actions
	Definition         Bindings
	ShiftedDefinitions ShiftedDefinitions
	Remaps             Remaps
	Taps               Taps
	TapDances          TapDances
}

func newLayer(actions Actions, definition Bindings, remaps Remaps, taps Taps, tapDances ...TapDances) Layer {
	var dances TapDances
	if len(tapDances) > 0 {
		dances = tapDances[0]
	}
	return Layer{
		Actions:    actions,
		Definition: definition,
		Remaps:     remaps,
		Taps:       taps,
		TapDances:  dances,
	}
}

// BindingKind identifies the payload of a binding.
type BindingKind uint8

// BindingKind values identify the type of binding.
const (
	_ BindingKind = iota
	RemapKey
	ActionReference
	InlineAction
)

// ActionKind identifies a named action operation.
type ActionKind uint8

// ActionKind values identify the type of action.
const (
	_ ActionKind = iota
	NoopAction
	KeysAction
	SendKeysAction
	WheelAction
	LayerSwitchAction
	LayerToggleAction
	MultiAction
	PassthroughAction
	DelayAction
	ExitAction
	PauseAction
	ResumeAction
	UnicodeAction
	ClipboardAction
	ClipboardClearAction
	ClipboardSaveAction
	ClipboardRestoreAction
	ClipboardSwapAction
)

// Binding describes a key transformation. Kind selects the applicable payload.
type Binding struct {
	Kind        BindingKind
	Destination keys.Chord
	ActionName  string
	Action      Action
}

func newKeyBinding(destination keys.Key) Binding {
	return NewChordBinding(keys.NewChord(destination))
}

func newChordBinding(destination keys.Chord) Binding {
	return Binding{Kind: RemapKey, Destination: destination}
}

func newActionBinding(actionName string) Binding {
	return Binding{Kind: ActionReference, ActionName: actionName}
}

func newInlineActionBinding(action Action) Binding {
	return Binding{Kind: InlineAction, Action: action}
}

// Action describes a named keyboard operation.
type Action struct {
	Kind         ActionKind
	Keys         []keys.Chord
	Wheel        keys.Key
	WheelDelta   int32
	Layer        string
	Delay        time.Duration
	Text         string
	ClipboardIDs []string
	Actions      []Action
}

func newNoopAction() Action {
	return Action{Kind: NoopAction}
}

func newExitAction() Action {
	return Action{Kind: ExitAction}
}

func newPauseAction() Action {
	return Action{Kind: PauseAction}
}

func newResumeAction() Action {
	return Action{Kind: ResumeAction}
}

func newClipboardAction(text string) Action {
	return Action{Kind: ClipboardAction, Text: text}
}

func newClipboardClearAction() Action {
	return Action{Kind: ClipboardClearAction}
}

func cloneNonEmpty(ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	return slices.Clone(ids)
}

func newClipboardSaveAction(id ...string) Action {
	return Action{Kind: ClipboardSaveAction, ClipboardIDs: cloneNonEmpty(id)}
}

func newClipboardRestoreAction(id ...string) Action {
	return Action{Kind: ClipboardRestoreAction, ClipboardIDs: cloneNonEmpty(id)}
}

func newClipboardSwapAction(ids ...string) Action {
	return Action{Kind: ClipboardSwapAction, ClipboardIDs: cloneNonEmpty(ids)}
}

func newPassthroughAction() Action {
	return Action{Kind: PassthroughAction}
}

func newDelayAction(delay time.Duration) Action {
	return Action{Kind: DelayAction, Delay: delay}
}

func newKeysAction(target ...keys.Chord) Action {
	return Action{Kind: KeysAction, Keys: target}
}

func newSendKeysAction(target ...keys.Chord) Action {
	return Action{Kind: SendKeysAction, Keys: target}
}

func newUnicodeAction(text string) Action {
	return Action{Kind: UnicodeAction, Text: text}
}

func newWheelAction(direction keys.Key, delta int32) Action {
	if delta <= 0 {
		delta = DefaultWheelDelta
	}
	return Action{Kind: WheelAction, Wheel: direction, WheelDelta: delta}
}

func newLayerSwitchAction(layer string) Action {
	return Action{Kind: LayerSwitchAction, Layer: layer}
}

func newLayerToggleAction(layer string) Action {
	return Action{Kind: LayerToggleAction, Layer: layer}
}

func newMultiAction(actions ...Action) Action {
	return Action{Kind: MultiAction, Actions: actions}
}

// Actions associates names with definitions in one configuration scope.
type Actions map[string]Action

// ActionScope contains the definitions visible from one configuration table.
type ActionScope struct{ Local, Global Actions }

func newActionScope(local, global Actions) ActionScope {
	return ActionScope{Local: local, Global: global}
}

// Lookup finds a local action first, then searches the global scope.
func (scope ActionScope) Lookup(name string) (Action, bool) {
	if action, ok := scope.Local[name]; ok {
		return action, true
	}
	action, ok := scope.Global[name]
	return action, ok
}
