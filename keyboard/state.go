package keyboard

import (
	"slices"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

// State captures a read-only snapshot of a SimulatedKeyboard's runtime state.
type State struct {
	DefaultLayer    string
	BaseLayer       string
	ActiveLayer     string
	ToggledLayers   []string
	Layers          []string
	Paused          bool
	Exited          bool
	ActiveModifiers keys.Modifiers
}

// StepPreview summarizes one compiled step in a resolved key binding.
type StepPreview struct {
	Keys  []keys.Key
	Taps  []keys.Chord
	Text  string
	Wheel keys.Key
	// WheelDelta is the scroll amount in Windows wheel units.
	WheelDelta    int32
	Delay         time.Duration
	Control       config.ActionKind
	Clipboard     config.ActionKind
	ClipboardText string
	ClipboardIDs  []string
}

// BindingPreview describes what pressing a key would do in the current state.
type BindingPreview struct {
	Passthrough bool
	Steps       []StepPreview
	SwitchLayer string
	ToggleLayer string
}

// State returns a read-only snapshot of the keyboard's current runtime state.
func (k *SimulatedKeyboard) State() State {
	k.mu.Lock()
	defer k.mu.Unlock()

	var layers []string
	if len(k.config.layers) > 0 {
		layers = make([]string, 0, len(k.config.layers))
		for name := range k.config.layers {
			layers = append(layers, name)
		}
		slices.Sort(layers)
	}

	return State{
		DefaultLayer:    k.config.defaultLayer,
		BaseLayer:       k.layers.baseName(k.config.defaultLayer),
		ActiveLayer:     k.activeLayerName(),
		ToggledLayers:   k.layers.toggledNames(),
		Layers:          layers,
		Paused:          k.paused,
		Exited:          k.exiting(),
		ActiveModifiers: k.activeModifiers(),
	}
}

// Preview resolves what pressing key would do under the current layer, modifiers, and pause state.
func (k *SimulatedKeyboard) Preview(key keys.Key) BindingPreview {
	k.mu.Lock()
	defer k.mu.Unlock()

	if k.exiting() {
		return BindingPreview{Passthrough: true}
	}
	if k.paused {
		action := pausedAction(k.config.global, key, k.physicalModifiers())
		if action == 0 {
			return BindingPreview{Passthrough: true}
		}
		return BindingPreview{Steps: []StepPreview{{Control: action}}}
	}

	plan := resolvePlan(k.config, k.activeLayerName(), key, k.activeModifiers(), k.activeShiftKeys())
	if plan.passthrough {
		return BindingPreview{Passthrough: true}
	}

	var steps []StepPreview
	if len(plan.steps) > 0 {
		steps = make([]StepPreview, len(plan.steps))
		for i, step := range plan.steps {
			steps[i] = StepPreview{
				Keys:          slices.Clone(step.keys),
				Taps:          slices.Clone(step.taps),
				Text:          step.text,
				Wheel:         step.wheelKey,
				WheelDelta:    step.wheelDelta,
				Delay:         step.delay,
				Control:       step.control,
				Clipboard:     step.clipboard,
				ClipboardText: step.clipboardText,
				ClipboardIDs:  slices.Clone(step.clipboardIDs),
			}
		}
	}

	return BindingPreview{
		Steps:       steps,
		SwitchLayer: plan.switchLayer,
		ToggleLayer: plan.toggleLayer,
	}
}
