package formats_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config/formats"
)

func TestCanonical(t *testing.T) {
	t.Parallel()

	assert.Equal(t, formats.DVK, formats.DVK.Canonical())
	assert.Equal(t, formats.DVK, formats.DvorakZ.Canonical())
	assert.Equal(t, formats.TOML, formats.TOML.Canonical())
	assert.Equal(t, formats.Auto, formats.Auto.Canonical())
}

func TestParse(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		want formats.Format
	}{
		{name: "dvk", want: formats.DVK},
		{name: "dvorakz", want: formats.DVK},
		{name: "toml", want: formats.TOML},
	} {
		got, err := formats.Parse(tt.name)
		require.NoError(t, err, tt.name)
		assert.Equal(t, tt.want, got, tt.name)
	}

	for _, name := range []string{"", "yaml", "DVK"} {
		_, err := formats.Parse(name)
		require.ErrorContains(t, err, "unsupported config format", name)
	}
}

func TestFromPath(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"config.toml", "CONFIG.TOML"} {
		got, err := formats.FromPath(path)
		require.NoError(t, err, path)
		assert.Equal(t, formats.TOML, got, path)
	}

	for _, path := range []string{"", "config.dvk", "config.dvorakz", "config.conf", "config.txt", "config.kbd", "config.keymap"} {
		got, err := formats.FromPath(path)
		require.NoError(t, err, path)
		assert.Equal(t, formats.DVK, got, path)
	}

	for _, path := range []string{"config.yaml", "CONFIG.YAML", "config.ini", "config.hcl", "config.ahk"} {
		_, err := formats.FromPath(path)
		require.ErrorContains(t, err, "unsupported config format", path)
	}
}

func TestResolve(t *testing.T) {
	t.Parallel()

	got, err := formats.Resolve("config.toml", formats.Auto)
	require.NoError(t, err)
	assert.Equal(t, formats.TOML, got)

	got, err = formats.Resolve("config.dvk", formats.Auto)
	require.NoError(t, err)
	assert.Equal(t, formats.DVK, got)

	_, err = formats.Resolve("config.yaml", formats.Auto)
	require.ErrorContains(t, err, "unsupported config format")

	got, err = formats.Resolve("config.yaml", formats.DvorakZ)
	require.NoError(t, err)
	assert.Equal(t, formats.DVK, got)

	got, err = formats.Resolve("config.dvk", formats.TOML)
	require.NoError(t, err)
	assert.Equal(t, formats.TOML, got)

	_, err = formats.Resolve("config.dvk", formats.Format("yaml"))
	require.ErrorContains(t, err, "unsupported config format")
}
