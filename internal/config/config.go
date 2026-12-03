// Package config defines DvorakZ configuration values and bindings.
package config

import "github.com/zakuro9715/DvorakZ/internal/keys"

// Config contains the bindings and named actions for every configured layer.
type Config struct {
	DefaultLayer  string
	Global        Bindings
	GlobalActions Actions
	Layers        map[string]Layer
}

// Layer contains the definition and remap stages for a named layer.
type Layer struct {
	Actions    Actions
	Definition Bindings
	Remaps     Bindings
}

// Bindings associates input keys with their transformations in one stage.
type Bindings map[keys.Key]Binding

// BindingKind identifies the payload of a binding.
type BindingKind uint8

// BindingKind values identify the type of binding.
const (
	_ BindingKind = iota
	RemapKey
	ActionReference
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
	MultiAction
	PassthroughAction
)

// Binding describes a key transformation. Kind selects the applicable payload.
type Binding struct {
	Kind        BindingKind
	Destination keys.Key
	ActionName  string
}

// Action describes a named keyboard operation.
type Action struct {
	Kind    ActionKind
	Keys    []keys.Key
	Layer   string
	Actions []Action
}

// Actions associates names with definitions in one configuration scope.
type Actions map[string]Action

// ActionScope contains the definitions visible from one configuration table.
type ActionScope struct{ Local, Global Actions }

// Lookup finds a local action first, then searches the global scope.
func (scope ActionScope) Lookup(name string) (Action, bool) {
	if action, ok := scope.Local[name]; ok {
		return action, true
	}
	action, ok := scope.Global[name]
	return action, ok
}
