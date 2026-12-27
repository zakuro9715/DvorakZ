package keyboard_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

func keyMust(t *testing.T, name string) keys.Key {
	t.Helper()
	k, ok := keys.Lookup(name)
	require.True(t, ok, "unknown key %q", name)
	return k
}

func TestSimulatedKeyboardState(t *testing.T) {
	keyA := keyMust(t, "a")
	keyB := keyMust(t, "b")
	keyC := keyMust(t, "c")
	keyCtrl := keyMust(t, "ctrl")
	keyShift := keyMust(t, "shift")
	keyPause := keyMust(t, "f8")
	keyResume := keyMust(t, "f9")
	keyExit := keyMust(t, "f10")
	keySwitch := keyMust(t, "f1")
	keyToggle1 := keyMust(t, "f2")
	keyToggle2 := keyMust(t, "f3")

	cfg := config.NewConfig(
		"base",
		config.NewLayer(
			config.Actions{
				"go-alt":    config.NewLayerSwitchAction("altlayer"),
				"hold-nav":  config.NewLayerToggleAction("nav"),
				"hold-sym":  config.NewLayerToggleAction("sym"),
				"do-pause":  config.NewPauseAction(),
				"do-resume": config.NewResumeAction(),
				"do-exit":   config.NewExitAction(),
			},
			nil,
			config.Remaps{
				keys.NewChord(keySwitch):  config.NewActionBinding("go-alt"),
				keys.NewChord(keyToggle1): config.NewActionBinding("hold-nav"),
				keys.NewChord(keyToggle2): config.NewActionBinding("hold-sym"),
				keys.NewChord(keyPause):   config.NewActionBinding("do-pause"),
				keys.NewChord(keyResume):  config.NewActionBinding("do-resume"),
				keys.NewChord(keyExit):    config.NewActionBinding("do-exit"),
			},
			nil,
			nil,
		),
		map[string]config.Layer{
			"base":     config.NewLayer(nil, config.Bindings{keyA: config.NewKeyBinding(keyB)}, nil, nil, nil),
			"altlayer": config.NewLayer(nil, config.Bindings{keyA: config.NewKeyBinding(keyC)}, nil, nil, nil),
			"nav":      config.NewLayer(nil, nil, nil, nil, nil),
			"sym":      config.NewLayer(nil, nil, nil, nil, nil),
		},
	)

	kb := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))

	// Initial state.
	st := kb.State()
	assert.Equal(t, "base", st.DefaultLayer)
	assert.Equal(t, "base", st.BaseLayer)
	assert.Equal(t, "base", st.ActiveLayer)
	assert.Nil(t, st.ToggledLayers)
	assert.Equal(t, []string{"altlayer", "base", "nav", "sym"}, st.Layers)
	assert.False(t, st.Paused)
	assert.False(t, st.Exited)
	assert.Equal(t, keys.Modifiers(0), st.ActiveModifiers)

	// Switch base layer.
	_, err := kb.Handle(keyboard.Event{Key: keySwitch, Kind: keyboard.Press}, time.Time{})
	require.NoError(t, err)
	_, err = kb.Handle(keyboard.Event{Key: keySwitch, Kind: keyboard.Release}, time.Time{})
	require.NoError(t, err)
	st = kb.State()
	assert.Equal(t, "altlayer", st.BaseLayer)
	assert.Equal(t, "altlayer", st.ActiveLayer)

	// Stack two toggled layers and hold modifiers.
	_, err = kb.Handle(keyboard.Event{Key: keyToggle1, Kind: keyboard.Press}, time.Time{})
	require.NoError(t, err)
	_, err = kb.Handle(keyboard.Event{Key: keyToggle2, Kind: keyboard.Press}, time.Time{})
	require.NoError(t, err)
	_, err = kb.Handle(keyboard.Event{Key: keyCtrl, Kind: keyboard.Press}, time.Time{})
	require.NoError(t, err)
	_, err = kb.Handle(keyboard.Event{Key: keyShift, Kind: keyboard.Press}, time.Time{})
	require.NoError(t, err)

	st = kb.State()
	assert.Equal(t, "altlayer", st.BaseLayer)
	assert.Equal(t, "sym", st.ActiveLayer)
	assert.Equal(t, []string{"nav", "sym"}, st.ToggledLayers)
	assert.Equal(t, keys.ModLeftCtrl|keys.ModLeftShift, st.ActiveModifiers)

	// Pause and resume.
	_, err = kb.Handle(keyboard.Event{Key: keyPause, Kind: keyboard.Press}, time.Time{})
	require.NoError(t, err)
	_, err = kb.Handle(keyboard.Event{Key: keyPause, Kind: keyboard.Release}, time.Time{})
	require.NoError(t, err)
	assert.True(t, kb.State().Paused)

	_, err = kb.Handle(keyboard.Event{Key: keyResume, Kind: keyboard.Press}, time.Time{})
	require.NoError(t, err)
	_, err = kb.Handle(keyboard.Event{Key: keyResume, Kind: keyboard.Release}, time.Time{})
	require.NoError(t, err)
	assert.False(t, kb.State().Paused)

	// Exit.
	_, err = kb.Handle(keyboard.Event{Key: keyExit, Kind: keyboard.Press}, time.Time{})
	require.NoError(t, err)
	assert.True(t, kb.State().Exited)
}

func TestSimulatedKeyboardPreview(t *testing.T) {
	keyA := keyMust(t, "a")
	keyB := keyMust(t, "b")
	keyC := keyMust(t, "c")
	keyD := keyMust(t, "d")
	keyE := keyMust(t, "e")
	keyF := keyMust(t, "f")
	keyG := keyMust(t, "g")
	keyH := keyMust(t, "h")
	keyI := keyMust(t, "i")
	keyZ := keyMust(t, "z")
	keyCtrl := keyMust(t, "ctrl")
	keyF1 := keyMust(t, "f1")
	keyF2 := keyMust(t, "f2")
	keyF8 := keyMust(t, "f8")
	keyF9 := keyMust(t, "f9")
	keyF10 := keyMust(t, "f10")

	cfg := config.NewConfig(
		"base",
		config.NewLayer(
			config.Actions{
				"tap-hi":    config.NewSendKeysAction(keys.NewChord(keyH, keys.ModShift), keys.NewChord(keyI)),
				"wait-tap":  config.NewMultiAction(config.NewSendKeysAction(keys.NewChord(keyA)), config.NewDelayAction(50*time.Millisecond), config.NewKeysAction(keys.NewChord(keyB))),
				"noop":      config.NewNoopAction(),
				"go-nav":    config.NewLayerSwitchAction("nav"),
				"hold-nav":  config.NewLayerToggleAction("nav"),
				"do-pause":  config.NewPauseAction(),
				"do-resume": config.NewResumeAction(),
				"do-exit":   config.NewExitAction(),
				"clip-set":  config.NewClipboardAction("hi"),
				"clip-save": config.NewClipboardSaveAction("s1"),
			},
			nil,
			config.Remaps{
				keys.NewChord(keyA):                  config.NewKeyBinding(keyB),
				keys.NewChord(keyA, keys.ModCtrl):    config.NewKeyBinding(keyC),
				keys.NewChord(keyD):                  config.NewActionBinding("tap-hi"),
				keys.NewChord(keyE):                  config.NewActionBinding("wait-tap"),
				keys.NewChord(keyF):                  config.NewActionBinding("noop"),
				keys.NewChord(keyF1):                 config.NewActionBinding("go-nav"),
				keys.NewChord(keyF2):                 config.NewActionBinding("hold-nav"),
				keys.NewChord(keyF8):                 config.NewActionBinding("do-pause"),
				keys.NewChord(keyF9):                 config.NewActionBinding("do-resume"),
				keys.NewChord(keyF10):                config.NewActionBinding("do-exit"),
				keys.NewChord(keyG, keys.ModLeftWin): config.NewKeyBinding(keyH),
				keys.NewChord(keyH):                  config.NewActionBinding("clip-set"),
				keys.NewChord(keyI):                  config.NewActionBinding("clip-save"),
			},
			nil,
			nil,
		),
		map[string]config.Layer{
			"base": config.NewLayer(nil, nil, nil, nil, nil),
			"nav":  config.NewLayer(nil, config.Bindings{keyZ: config.NewKeyBinding(keyA)}, nil, nil, nil),
		},
	)

	kb := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))

	// Passthrough key.
	assert.Equal(t, keyboard.BindingPreview{Passthrough: true}, kb.Preview(keyZ))

	// Simple remap and defensive copy check.
	previewA := kb.Preview(keyA)
	require.False(t, previewA.Passthrough)
	require.Len(t, previewA.Steps, 1)
	assert.Equal(t, []keys.Key{keyB}, previewA.Steps[0].Keys)
	previewA.Steps[0].Keys[0] = keyZ
	assert.Equal(t, []keys.Key{keyB}, kb.Preview(keyA).Steps[0].Keys)

	// Chord remap when modifier is held.
	_, err := kb.Handle(keyboard.Event{Key: keyCtrl, Kind: keyboard.Press}, time.Time{})
	require.NoError(t, err)
	previewCtrlA := kb.Preview(keyA)
	require.Len(t, previewCtrlA.Steps, 1)
	assert.Equal(t, []keys.Key{keyC}, previewCtrlA.Steps[0].Keys)
	_, err = kb.Handle(keyboard.Event{Key: keyCtrl, Kind: keyboard.Release}, time.Time{})
	require.NoError(t, err)

	// Send-keys tap action.
	previewD := kb.Preview(keyD)
	assert.Equal(t, keyboard.BindingPreview{
		Steps: []keyboard.StepPreview{{Taps: []keys.Chord{keys.NewChord(keyH, keys.ModShift), keys.NewChord(keyI)}}},
	}, previewD)
	previewD.Steps[0].Taps[0] = keys.NewChord(keyZ)
	assert.Equal(t, keys.NewChord(keyH, keys.ModShift), kb.Preview(keyD).Steps[0].Taps[0])

	// Multi action with delay.
	previewE := kb.Preview(keyE)
	assert.Equal(t, keyboard.BindingPreview{
		Steps: []keyboard.StepPreview{
			{Taps: []keys.Chord{keys.NewChord(keyA)}},
			{Delay: 50 * time.Millisecond},
			{Keys: []keys.Key{keyB}},
		},
	}, previewE)

	// Noop action has no passthrough and no steps.
	previewF := kb.Preview(keyF)
	assert.Equal(t, keyboard.BindingPreview{}, previewF)

	// Layer switch & toggle.
	assert.Equal(t, keyboard.BindingPreview{SwitchLayer: "nav"}, kb.Preview(keyF1))
	assert.Equal(t, keyboard.BindingPreview{ToggleLayer: "nav"}, kb.Preview(keyF2))

	// Control actions while unpaused.
	assert.Equal(t, keyboard.BindingPreview{
		Steps: []keyboard.StepPreview{{Control: config.PauseAction}},
	}, kb.Preview(keyF8))

	// Clipboard actions preview and defensive copy of ClipboardIDs.
	assert.Equal(t, keyboard.BindingPreview{
		Steps: []keyboard.StepPreview{{Clipboard: config.ClipboardAction, ClipboardText: "hi"}},
	}, kb.Preview(keyH))
	previewI := kb.Preview(keyI)
	assert.Equal(t, keyboard.BindingPreview{
		Steps: []keyboard.StepPreview{{Clipboard: config.ClipboardSaveAction, ClipboardIDs: []string{"s1"}}},
	}, previewI)
	previewI.Steps[0].ClipboardIDs[0] = "mutated"
	assert.Equal(t, []string{"s1"}, kb.Preview(keyI).Steps[0].ClipboardIDs)

	// Pause keyboard: ordinary bindings become passthrough, control actions still resolve.
	_, err = kb.Handle(keyboard.Event{Key: keyF8, Kind: keyboard.Press}, time.Time{})
	require.NoError(t, err)
	_, err = kb.Handle(keyboard.Event{Key: keyF8, Kind: keyboard.Release}, time.Time{})
	require.NoError(t, err)

	assert.Equal(t, keyboard.BindingPreview{Passthrough: true}, kb.Preview(keyA))
	assert.Equal(t, keyboard.BindingPreview{
		Steps: []keyboard.StepPreview{{Control: config.ResumeAction}},
	}, kb.Preview(keyF9))
	assert.Equal(t, keyboard.BindingPreview{
		Steps: []keyboard.StepPreview{{Control: config.ExitAction}},
	}, kb.Preview(keyF10))

	// Exit keyboard: all keys become passthrough.
	_, err = kb.Handle(keyboard.Event{Key: keyF10, Kind: keyboard.Press}, time.Time{})
	require.NoError(t, err)
	assert.Equal(t, keyboard.BindingPreview{Passthrough: true}, kb.Preview(keyF9))
}

func TestPreviewWheelAction(t *testing.T) {
	keyA := keyMust(t, "a")
	wheelUp := keyMust(t, "wheelup")
	global := config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(keyA): config.NewInlineActionBinding(config.NewWheelAction(wheelUp, 360)),
	}, nil)
	k := keyboard.NewSimulatedKeyboard(config.NewConfig("", global, nil), nil)

	assert.Equal(t, keyboard.BindingPreview{Steps: []keyboard.StepPreview{{Wheel: wheelUp, WheelDelta: 360}}}, k.Preview(keyA))
}

func TestPreviewUnicodeAction(t *testing.T) {
	keyA := keyMust(t, "a")
	global := config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(keyA): config.NewInlineActionBinding(config.NewUnicodeAction("é")),
	}, nil)
	k := keyboard.NewSimulatedKeyboard(config.NewConfig("", global, nil), nil)

	assert.Equal(t, keyboard.BindingPreview{Steps: []keyboard.StepPreview{{Text: "é"}}}, k.Preview(keyA))
}
