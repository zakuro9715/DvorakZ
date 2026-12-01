//go:build amd64 || arm64

package linux

import (
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/config/parser"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

type keyEvent struct {
	code  uint16
	value int32
}

func TestHeldMappings(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
a="b"`)
	var events []keyEvent
	r := newRemapper(cfg, func(code uint16, value int32) error {
		events = append(events, keyEvent{code, value})
		return nil
	})
	// Hold two inputs that both emit B, then reload while they are held.
	require.NoError(t, r.handle(keys.A, 1))
	require.NoError(t, r.handle(keys.B, 1))
	r.keyboard.ReplaceConfig(parseConfig(t, `[global.remaps]
a="c"
b="c"`))
	require.NoError(t, r.handle(keys.A, 2))
	require.NoError(t, r.handle(keys.A, 0))
	require.NoError(t, r.handle(keys.B, 0))
	// The next press uses the newly loaded destination.
	require.NoError(t, r.handle(keys.A, 1))
	require.NoError(t, r.handle(keys.A, 0))
	require.Equal(t, []keyEvent{{keys.B, 1}, {keys.B, 2}, {keys.B, 0}, {keys.C, 1}, {keys.C, 0}}, events)
}

func TestRecoverAndRepeatActions(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
a="@copy"
b="@ignore"
[global.actions]
copy={send-keys="ctrl c"}
ignore={noop=[]}`)
	var events []keyEvent
	r := newRemapper(cfg, func(code uint16, value int32) error {
		events = append(events, keyEvent{code, value})
		return nil
	})
	// Recover a missed action press while releasing an unknown passthrough key.
	const unknown = 120 // KEY_SCALE
	require.NoError(t, r.handle(unknown, 1))
	var state keyBits
	state[keys.A/8] = 1 << (keys.A % 8)
	require.NoError(t, r.sync(state))
	require.Equal(t, []keyEvent{{unknown, 1}, {unknown, 0}}, events)
	events = nil
	// A real repeat runs the action, while a noop press and release stay silent.
	require.NoError(t, r.handle(keys.A, 2))
	require.NoError(t, r.handle(keys.A, 0))
	require.NoError(t, r.handle(keys.B, 1))
	require.NoError(t, r.handle(keys.B, 0))
	require.Equal(t, []keyEvent{{keys.LeftCtrl, 1}, {keys.C, 1}, {keys.C, 0}, {keys.LeftCtrl, 0}}, events)
}

func TestSpecialCodesRoundTrip(t *testing.T) {
	for name, code := range specialCodes {
		key, ok := keys.Lookup(name)
		require.True(t, ok, name)
		require.Equal(t, code, keyToCode[key], name)
		require.Equal(t, key, codeToKey[code], name)
	}
}

func TestDisconnectAndReconnect(t *testing.T) {
	cfg := config.Config{}
	devices := make(map[string]*device)
	const path = "/dev/input/event0"
	for range 2 {
		// Reuse the same event path after the old device disconnects.
		var input [2]int
		var output [2]int
		require.NoError(t, unix.Pipe(input[:]))
		require.NoError(t, unix.Pipe(output[:]))
		r := newRemapper(cfg, func(code uint16, value int32) error {
			return writeKey(output[1], code, value)
		})
		devices[path] = &device{input: input[0], output: output[1], remap: r, grabbed: true}
		// Unplug while a key is held and verify its release is emitted.
		require.NoError(t, r.handle(keys.A, 1))
		require.NoError(t, unix.Close(input[1]))
		require.NoError(t, pollDevices(devices, nil))
		require.Empty(t, devices)
		var events [4 * eventSize]byte
		n, err := unix.Read(output[0], events[:])
		require.NoError(t, err)
		require.Equal(t, len(events), n)
		require.Zero(t, events[2*eventSize+20])
		require.NoError(t, unix.Close(output[0]))
	}
}

func parseConfig(t *testing.T, text string) config.Config {
	t.Helper()
	cfg, err := parser.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}
