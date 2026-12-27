package simulator_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/simulator"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

func TestNewSessionWithClockAndUpdateCallback(t *testing.T) {
	now := time.Unix(0, 0)
	var fire func()
	var updates []simulator.Update
	var session *simulator.Session
	session = simulator.NewSession(
		simulator.WithClock(func() time.Time { return now }, func(delay time.Duration, fn func()) func() {
			fire = func() {
				now = now.Add(delay)
				fn()
			}
			return func() {}
		}),
		simulator.WithOnUpdate(func() { updates = append(updates, session.Drain()) }),
	)

	result := session.LoadConfig(`
[global.remaps]
a = ["10ms", "exit"]
`)
	require.True(t, result.OK, result.Error)
	_, err := session.HandleKey("a", keyboard.Press)
	require.NoError(t, err)
	require.NotNil(t, fire)
	require.Empty(t, updates)

	fire()
	require.Len(t, updates, 1)
	require.True(t, updates[0].State.Exited)
}

func TestLoadConfigWithPath(t *testing.T) {
	dir := t.TempDir()
	incPath := filepath.Join(dir, "extra.toml")
	require.NoError(t, os.WriteFile(incPath, []byte("[global.remaps]\na = 'b'\n"), 0o600))

	mainPath := filepath.Join(dir, "main.toml")
	s := simulator.NewSession()
	s.SetPreviewKeys([]string{"a"})

	res := s.LoadConfigWithPath(mainPath, "include = ['extra.toml']\n")
	require.True(t, res.OK, res.Error)
	require.NotNil(t, res.Update)
	assert.Equal(t, "b", res.Update.Bindings["a"].Label)

	// Invalid config reports the supplied file path.
	res = s.LoadConfigWithPath(mainPath, "[global]\nunknown = true\n")
	assert.False(t, res.OK)
	assert.Contains(t, res.Error, mainPath)
	require.Len(t, res.Diagnostics, 1)
	assert.Equal(t, mainPath, res.Diagnostics[0].Path)

	// Empty path falls back to config.toml.
	res = s.LoadConfigWithPath("", "[global]\nunknown = true\n")
	assert.False(t, res.OK)
	assert.Contains(t, res.Error, "config.toml")
}

func TestLoadConfigAs(t *testing.T) {
	s := simulator.NewSession()
	s.SetPreviewKeys([]string{"a"})
	for _, tt := range []struct {
		path   string
		format formats.Format
		source string
	}{
		{"", formats.DVK, "global { remaps { a: b } }"},
		{"", formats.TOML, "[global.remaps]\na = 'b'\n"},
		{"config.dvk", formats.Auto, "global { remaps { a: b } }"},
		{"config.dvk", formats.TOML, "[global.remaps]\na = 'b'\n"},
	} {
		res := s.LoadConfigAs(tt.path, tt.format, tt.source)
		require.True(t, res.OK, res.Error)
		assert.Equal(t, "b", res.Update.Bindings["a"].Label)
	}

	res := s.LoadConfigAs("", formats.DVK, "global { unknown: 1 }")
	assert.False(t, res.OK)
	assert.Contains(t, res.Error, "config.dvk")
}

func TestDefaultConfigName(t *testing.T) {
	assert.Equal(t, "config.toml", simulator.DefaultConfigName(formats.Auto))
	assert.Equal(t, "config.toml", simulator.DefaultConfigName(formats.TOML))
	assert.Equal(t, "config.dvk", simulator.DefaultConfigName(formats.DVK))
	assert.Equal(t, "config.dvk", simulator.DefaultConfigName(formats.DvorakZ))
}
