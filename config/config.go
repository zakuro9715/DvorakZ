// Package config defines DvorakZ configuration values and bindings.
package config

import (
	"strings"
	"time"

	"github.com/zakuro9715/DvorakZ/keys"
)

// DefaultTapTimeout is the default timeout between consecutive taps in a multi-tap sequence.
const DefaultTapTimeout = 200 * time.Millisecond

// Config contains the bindings and named actions for every configured layer.
type Config struct {
	DefaultLayer string
	Global       Layer
	Layers       map[string]Layer
	Apps         []App
}

// App selects the base layer while a matching window has the focus.
// Exe is an executable file name or an absolute Windows path, Class is a window class name,
// and Title is a regular expression. Empty conditions match any window.
type App struct {
	Exe   string
	Class string
	Title string
	Layer string
}

// Window describes a window, or the conditions of an App that match one.
type Window struct {
	Exe   string
	Class string
	Title string
}

// Window returns the conditions of the entry in normalized form.
func (app App) Window() Window {
	return Window{Exe: app.Exe, Class: app.Class, Title: app.Title}.Normalize()
}

// Normalize returns the form used for comparison, ignoring letter case and the
// direction of slashes in Exe and letter case in Class.
func (window Window) Normalize() Window {
	window.Exe = strings.ToLower(strings.ReplaceAll(window.Exe, "/", `\`))
	window.Class = strings.ToLower(window.Class)
	return window
}

// NewConfig constructs a Config, initializing an empty Layers map if layers is nil.
func NewConfig(defaultLayer string, global Layer, layers map[string]Layer) Config {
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

// NewTapBinding constructs a TapBinding, defaulting non-positive timeouts to DefaultTapTimeout.
func NewTapBinding(sequence []keys.Chord, target Binding, timeout time.Duration) TapBinding {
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

// NewTapDanceBinding constructs a TapDanceBinding, defaulting non-positive timeouts to DefaultTapTimeout.
func NewTapDanceBinding(sequence []keys.Chord, targets []Binding, timeout time.Duration) TapDanceBinding {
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

// NewLayer constructs a Layer from actions, definition bindings, remaps, taps, and optional tap-dances.
func NewLayer(actions Actions, definition Bindings, remaps Remaps, taps Taps, tapDances ...TapDances) Layer {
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
	LayerSwitchAction
	LayerToggleAction
	MultiAction
	PassthroughAction
	DelayAction
	ExitAction
	PauseAction
	ResumeAction
)

// Binding describes a key transformation. Kind selects the applicable payload.
type Binding struct {
	Kind        BindingKind
	Destination keys.Chord
	ActionName  string
	Action      Action
}

// NewKeyBinding constructs a remap binding targeting a single key.
func NewKeyBinding(destination keys.Key) Binding {
	return NewChordBinding(keys.NewChord(destination))
}

// NewChordBinding constructs a remap binding targeting a chord.
func NewChordBinding(destination keys.Chord) Binding {
	return Binding{Kind: RemapKey, Destination: destination}
}

// NewActionBinding constructs a binding referencing a named action.
func NewActionBinding(actionName string) Binding {
	return Binding{Kind: ActionReference, ActionName: actionName}
}

// NewInlineActionBinding constructs a binding containing an inline action.
func NewInlineActionBinding(action Action) Binding {
	return Binding{Kind: InlineAction, Action: action}
}

// Action describes a named keyboard operation.
type Action struct {
	Kind    ActionKind
	Keys    []keys.Chord
	Layer   string
	Delay   time.Duration
	Actions []Action
}

// NewNoopAction constructs a noop action.
func NewNoopAction() Action {
	return Action{Kind: NoopAction}
}

// NewExitAction constructs an action that requests application shutdown.
func NewExitAction() Action {
	return Action{Kind: ExitAction}
}

// NewPauseAction constructs an action that suspends remapping.
func NewPauseAction() Action {
	return Action{Kind: PauseAction}
}

// NewResumeAction constructs an action that resumes remapping.
func NewResumeAction() Action {
	return Action{Kind: ResumeAction}
}

// NewPassthroughAction constructs a passthrough action.
func NewPassthroughAction() Action {
	return Action{Kind: PassthroughAction}
}

// NewDelayAction constructs a delay action.
func NewDelayAction(delay time.Duration) Action {
	return Action{Kind: DelayAction, Delay: delay}
}

// NewKeysAction constructs a keys hold action.
func NewKeysAction(target ...keys.Chord) Action {
	return Action{Kind: KeysAction, Keys: target}
}

// NewSendKeysAction constructs a send-keys tap sequence action.
func NewSendKeysAction(target ...keys.Chord) Action {
	return Action{Kind: SendKeysAction, Keys: target}
}

// NewLayerSwitchAction constructs a layer-switch action.
func NewLayerSwitchAction(layer string) Action {
	return Action{Kind: LayerSwitchAction, Layer: layer}
}

// NewLayerToggleAction constructs a layer-toggle action.
func NewLayerToggleAction(layer string) Action {
	return Action{Kind: LayerToggleAction, Layer: layer}
}

// NewMultiAction constructs a multi-step action.
func NewMultiAction(actions ...Action) Action {
	return Action{Kind: MultiAction, Actions: actions}
}

// Actions associates names with definitions in one configuration scope.
type Actions map[string]Action

// ActionScope contains the definitions visible from one configuration table.
type ActionScope struct{ Local, Global Actions }

// NewActionScope constructs an ActionScope from local and global actions.
func NewActionScope(local, global Actions) ActionScope {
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
